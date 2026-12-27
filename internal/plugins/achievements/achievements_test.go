package achievements_test

import (
	"context"
	"errors"
	"flag"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/achievements"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/golden"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// The -update flag is read by golden.Compare via flag.Lookup.
var _ = flag.Bool("update", false, "update golden files in tests/golden/...")

func run(t *testing.T, data *plugins.Data, inputs map[string]any) *achievements.Result {
	t.Helper()
	in := map[string]any{"plugin_achievements": true}
	for k, v := range inputs {
		in[k] = v
	}
	pc := &plugins.PluginContext{Inputs: in, Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now}
	out, err := achievements.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.(*achievements.Result)
}

// octocatData mimics a populated Data with values that put each
// achievement on a known tier. Thresholds mirror upstream users.mjs.
func octocatData() *plugins.Data {
	d := plugins.NewData()
	d.User = &plugins.User{
		Login:                "octocat",
		CreatedAt:            time.Now().AddDate(-7, 0, 0), // member: A (3..5..10 → 7 = A)
		Followers:            6000,                         // influencer: S
		Following:            300,                          // follower: B (200..500)
		Sponsoring:           4,                            // sponsor: B (3..5)
		Starred:              700,                          // stargazer: A (500..1000)
		Organizations:        3,                            // worker: A (2..4)
		Gists:                25,                           // gister: B (20..50)
		DiscussionsStarted:   100,                          // chatter: 100+150=250 → B (200..500)
		DiscussionsComments:  150,
		DiscussionAnswers:    30,  // helper: B (20..50)
		PullRequestsOpened:   600, // contributor: A (500..1000)
		PullRequestsReviewed: 220, // reviewer: B (200..500)
	}
	d.Computed = plugins.Computed{
		TotalCommits: 6000,
		Repositories: plugins.ComputedRepositories{
			Count:       80,  // developer: B (50..100)
			Packages:    7,   // packager: B (5..10)
			Deployments: 250, // deployer: B (200..500)
		},
		RepositoryList: []plugins.Repository{
			{NameWithOwner: "octocat/alpha", Stars: 1200, Forks: 120, IsFork: false, Languages: []plugins.LanguageStat{{Name: "Go"}, {Name: "Ruby"}}},
			{NameWithOwner: "octocat/beta", Stars: 300, Forks: 30, IsFork: true, Languages: []plugins.LanguageStat{{Name: "Python"}}},
			{NameWithOwner: "octocat/gamma", Stars: 80, Forks: 10, IsFork: true, Languages: []plugins.LanguageStat{{Name: "JavaScript"}, {Name: "TypeScript"}, {Name: "Go"}}},
			{NameWithOwner: "octocat/delta", Stars: 40, Forks: 5, IsFork: true, Languages: []plugins.LanguageStat{{Name: "Rust"}}},
			{NameWithOwner: "octocat/epsilon", Stars: 20, Forks: 1, IsFork: true, Languages: []plugins.LanguageStat{{Name: "C"}}},
			// 5 IsFork → forker: C (5..10)
			// max stars 1200 → maintainer: B (1000..5000)
			// max forks 120 → inspirer: B (100..500)
			// distinct languages: Go, Ruby, Python, JavaScript, TypeScript, Rust, C = 7 → polyglot: B (4..8)
		},
	}
	d.Computed.AllRepositoryList = d.Computed.RepositoryList
	return d
}

// TestRun_ForkerCountsAllRepositories — Forker counts the forks that
// repositories_forks leaves out of RepositoryList, as upstream counts
// them with its own query.
func TestRun_ForkerCountsAllRepositories(t *testing.T) {
	t.Parallel()
	d := octocatData()
	d.Computed.RepositoryList = d.Computed.RepositoryList[:1]
	r := run(t, d, nil)
	for _, a := range r.List {
		if a.ID == "forker" {
			if a.Value != 4 {
				t.Errorf("forker value = %d, want the 4 forks in AllRepositoryList", a.Value)
			}
			return
		}
	}
	t.Errorf("forker missing from %+v", r.List)
}

// TestRun_Normal_ThresholdC — default threshold "C" lists 18 achievements
// (the seed data was tuned so every entry lands at C or better).
func TestRun_Normal_ThresholdC(t *testing.T) {
	t.Parallel()
	r := run(t, octocatData(), nil)
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %+v", r)
	}
	if r.Display != "detailed" {
		t.Errorf("Display = %q, want detailed", r.Display)
	}
	if len(r.Ranks) != 18 {
		t.Errorf("Ranks len = %d, want 18; got %+v", len(r.Ranks), r.Ranks)
	}
	for _, a := range r.List {
		if a.Rank == "X" {
			t.Errorf("X-rank should not appear with threshold C: %+v", a)
		}
	}
}

// TestRun_ValueAndRank — polyglot is the distinct language count; member is
// floor((now - CreatedAt) / year).
func TestRun_ValueAndRank(t *testing.T) {
	t.Parallel()
	d := octocatData()
	d.User.CreatedAt = time.Now().AddDate(-10, -6, 0) // 10.5 years
	r := run(t, d, nil)
	for _, tc := range []struct {
		id        string
		wantValue int
		wantRank  string
	}{
		{"polyglot", 7, "B"},
		{"member", 10, "S"},
	} {
		found := false
		for _, achievement := range r.List {
			if achievement.ID != tc.id {
				continue
			}
			found = true
			if achievement.Value != tc.wantValue || achievement.Rank != tc.wantRank {
				t.Errorf("%s = (value %d, rank %q), want (%d, %q)", tc.id, achievement.Value, achievement.Rank, tc.wantValue, tc.wantRank)
			}
		}
		if !found {
			t.Errorf("%s not in list", tc.id)
		}
	}
}

// TestRun_DisplayCompact — display=compact normalises to compact.
func TestRun_DisplayCompact(t *testing.T) {
	t.Parallel()
	r := run(t, octocatData(), map[string]any{
		"plugin_achievements_display": " compact ",
	})
	if r.Display != "compact" {
		t.Errorf("Display = %q, want compact", r.Display)
	}
}

// TestRun_ThresholdS — only S-rank entries survive.
func TestRun_ThresholdS(t *testing.T) {
	t.Parallel()
	r := run(t, octocatData(), map[string]any{
		"plugin_achievements_threshold": "S",
	})
	if len(r.List) == 0 {
		t.Fatalf("expected S-rank entries to survive")
	}
	for _, a := range r.List {
		if a.Rank != "S" {
			t.Errorf("expected S-only, got %+v", a)
		}
	}
}

// TestRun_OnlyFilter — limits to developer + stargazer only.
func TestRun_OnlyFilter(t *testing.T) {
	t.Parallel()
	r := run(t, octocatData(), map[string]any{
		"plugin_achievements_only": "developer,stargazer",
	})
	ids := map[string]bool{}
	for _, a := range r.List {
		ids[a.ID] = true
	}
	if !ids["developer"] || !ids["stargazer"] {
		t.Errorf("expected developer+stargazer; got %+v", ids)
	}
	for id := range ids {
		if id != "developer" && id != "stargazer" {
			t.Errorf("unexpected achievement id %q", id)
		}
	}
}

// TestRun_IgnoredFilter — drops the "stargazer" achievement explicitly.
func TestRun_IgnoredFilter(t *testing.T) {
	t.Parallel()
	r := run(t, octocatData(), map[string]any{
		"plugin_achievements_ignored": "stargazer",
	})
	for _, a := range r.List {
		if a.ID == "stargazer" {
			t.Errorf("stargazer should be ignored: %+v", a)
		}
	}
}

// TestRun_BaseUnavailable — empty data → Skipped.
func TestRun_BaseUnavailable(t *testing.T) {
	t.Parallel()
	r := run(t, plugins.NewData(), nil)
	if !r.Skipped {
		t.Errorf("expected Skipped=true; got %+v", r)
	}
}

// TestRun_PluralizationY — repositor-y/-ies switches with value.
func TestRun_PluralizationY(t *testing.T) {
	t.Parallel()
	d := plugins.NewData()
	d.User = &plugins.User{Login: "u"}
	d.Computed.Repositories.Count = 1
	d.Computed.RepositoryList = []plugins.Repository{{NameWithOwner: "u/a"}}
	r := run(t, d, map[string]any{"plugin_achievements_only": "developer"})
	if len(r.List) != 1 || !strings.Contains(r.List[0].Description, "repository") {
		t.Errorf("want 'repository' (singular), got %q", r.List[0].Description)
	}

	d.Computed.Repositories.Count = 5
	r = run(t, d, map[string]any{"plugin_achievements_only": "developer"})
	if len(r.List) != 1 || !strings.Contains(r.List[0].Description, "repositories") {
		t.Errorf("want 'repositories' (plural), got %q", r.List[0].Description)
	}
}

// Golden tests.
func TestPartial_Achievements_Golden(t *testing.T) {
	r := &achievements.Result{
		Display: "detailed",
		List: []achievements.Achievement{
			{ID: "developer", Rank: "S", Title: "Developer", Description: "Published 120 public repositories", Icon: "repo", Value: 120},
			{ID: "stargazer", Rank: "A", Title: "Stargazer", Description: "Starred 700 repositories", Icon: "star", Value: 700},
			{ID: "worker", Rank: "A", Title: "Worker", Description: "Member of 3 organizations", Icon: "organization", Value: 3},
		},
		Ranks: map[string]string{
			"developer": "S", "stargazer": "A", "worker": "A",
		},
	}
	data := plugins.NewData()
	data.SetPlugin(achievements.Name, r)
	pc := &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now}
	got, _, err := achievements.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	golden.Compare(t, []byte(got), "classic/m4/achievements.svg")
}

func TestPartial_AchievementsCompact_Golden(t *testing.T) {
	r := &achievements.Result{
		Display: "compact",
		List: []achievements.Achievement{
			{ID: "developer", Rank: "S", Title: "Developer", Description: "Published 120 public repositories", Icon: "repo", Value: 120},
			{ID: "stargazer", Rank: "A", Title: "Stargazer", Description: "Starred 700 repositories", Icon: "star", Value: 700},
			{ID: "worker", Rank: "A", Title: "Worker", Description: "Member of 3 organizations", Icon: "organization", Value: 3},
		},
		Ranks: map[string]string{
			"developer": "S", "stargazer": "A", "worker": "A",
		},
	}
	data := plugins.NewData()
	data.SetPlugin(achievements.Name, r)
	pc := &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now}
	got, _, err := achievements.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	golden.Compare(t, []byte(got), "classic/m4/achievements_compact.svg")
}

// TestPartial_IconResolution — confirms that the per-achievement icon
// pulled from iconsByID lands in the rendered output (not the trophy
// fallback) and that the rank's hex pair has replaced the
// `#primary` / `#secondary` placeholders.
func TestPartial_IconResolution(t *testing.T) {
	t.Parallel()
	r := &achievements.Result{
		Display: "detailed",
		List: []achievements.Achievement{
			// Polyglot's icon has a unique path opener — use it as
			// the discriminating substring so we don't pin the full
			// ~500-char icon string.
			{ID: "polyglot", Rank: "S", Title: "Polyglot", Description: "x", Icon: "code-square", Value: 16},
		},
		Ranks: map[string]string{"polyglot": "S"},
	}
	data := plugins.NewData()
	data.SetPlugin(achievements.Name, r)
	pc := &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now}
	got, _, err := achievements.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	// (a) The icon must be the upstream polyglot SVG, not the trophy
	// placeholder.
	if !strings.Contains(got, `d="M17.135 7.988`) {
		t.Errorf("missing polyglot icon path in:\n%s", got)
	}
	// (b) The rank S color pair must replace the placeholders — no
	// raw "#primary" / "#secondary" tokens should survive.
	if strings.Contains(got, "#primary") || strings.Contains(got, "#secondary") {
		t.Errorf("unresolved placeholder in:\n%s", got)
	}
	if !strings.Contains(got, "#EB355E") || !strings.Contains(got, "#731237") {
		t.Errorf("missing S-rank color pair (#EB355E / #731237) in:\n%s", got)
	}
}

// TestPartial_RankPrefixLabels — the detailed title carries the
// "Master/Super/Great" prefix (rank S/A/B) prepended to a lowercased
// title, and renders the title verbatim (no prefix) for rank C entries.
func TestPartial_RankPrefixLabels(t *testing.T) {
	t.Parallel()
	cases := []struct {
		rank      string
		wantTitle string
	}{
		{"S", "Master developer"},
		{"A", "Super developer"},
		{"B", "Great developer"},
		{"C", "Developer"},
	}
	for _, tc := range cases {
		r := &achievements.Result{
			Display: "detailed",
			List: []achievements.Achievement{
				{ID: "developer", Rank: tc.rank, Title: "Developer", Description: "x", Icon: "repo", Value: 1},
			},
			Ranks: map[string]string{"developer": tc.rank},
		}
		data := plugins.NewData()
		data.SetPlugin(achievements.Name, r)
		pc := &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now}
		got, _, err := achievements.Partial(context.Background(), pc)
		if err != nil {
			t.Fatalf("rank %s Partial: %v", tc.rank, err)
		}
		marker := `>` + tc.wantTitle + `</text>`
		if !strings.Contains(got, marker) {
			t.Errorf("rank %s missing title %q in:\n%s", tc.rank, marker, got)
		}
	}
}

// TestPartial_UnknownIDFallsBackToTrophy — an id not registered in
// iconsByID falls back to the trophy octicon path so the slot is
// never empty.
func TestPartial_UnknownIDFallsBackToTrophy(t *testing.T) {
	t.Parallel()
	r := &achievements.Result{
		Display: "detailed",
		List: []achievements.Achievement{
			{ID: "unknown-id", Rank: "C", Title: "Unknown", Description: "x", Icon: "trophy", Value: 1},
		},
		Ranks: map[string]string{"unknown-id": "C"},
	}
	data := plugins.NewData()
	data.SetPlugin(achievements.Name, r)
	pc := &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now}
	got, _, err := achievements.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	// The trophy octicon has a distinctive opening "M3.217 6.962" segment.
	if !strings.Contains(got, "M3.217 6.962") {
		t.Errorf("expected trophy fallback path in:\n%s", got)
	}
}

func TestRun_PluginDisabled_Skipped(t *testing.T) {
	t.Parallel()
	result := mocks.RunDisabledPlugin(t, achievements.Plugin).(*achievements.Result)
	if !result.Skipped || result.SkippedReason != "plugin disabled" {
		t.Errorf("Skipped = %v, reason = %q, want plugin disabled", result.Skipped, result.SkippedReason)
	}
}

// orgData mimics an organization with values that put each
// organization achievement on a known tier. Thresholds mirror upstream
// organizations.mjs.
func orgData() *plugins.Data {
	data := plugins.NewData()
	data.Account = plugins.AccountOrganization
	data.Organization = &plugins.Organization{
		Login:        "octo-org",
		CreatedAt:    time.Now().AddDate(-4, 0, 0), // member: B (3..5)
		Packages:     25,                           // packagers: B (20..50)
		Sponsoring:   12,                           // sponsors: A (10..20)
		MembersCount: 150,                          // organization: B (100..500)
	}
	data.Computed = plugins.Computed{
		Repositories: plugins.ComputedRepositories{Count: 60}, // developers: B (50..100)
		RepositoryList: []plugins.Repository{
			{NameWithOwner: "octo-org/alpha", Stars: 6000, Forks: 700, Languages: []plugins.LanguageStat{{Name: "Go"}}},
			{NameWithOwner: "octo-org/beta", Stars: 10, Forks: 2, IsFork: true, Languages: []plugins.LanguageStat{{Name: "C"}}},
			// max stars 6000 → maintainers: B (5000..10000)
			// max forks 700 → inspirers: B (500..1000)
			// 2 languages → polyglots: C (1..8)
			// 1 fork → forkers: C (1..10)
		},
	}
	data.Computed.AllRepositoryList = data.Computed.RepositoryList
	return data
}

// TestRun_Organization_UsesOrganizationList — an organization ranks
// against upstream's organization list, not the user list.
func TestRun_Organization_UsesOrganizationList(t *testing.T) {
	res := run(t, orgData(), map[string]any{"plugin_achievements_threshold": "X"})
	want := map[string]string{
		"developers":   "B",
		"forkers":      "C",
		"packagers":    "B",
		"maintainers":  "B",
		"inspirers":    "B",
		"polyglots":    "C",
		"sponsors":     "A",
		"organization": "B",
		"member":       "B",
	}
	if len(res.Ranks) != len(want) {
		t.Errorf("ranks = %v, want the %d organization achievements", res.Ranks, len(want))
	}
	for id, rank := range want {
		if got := res.Ranks[id]; got != rank {
			t.Errorf("rank[%s] = %q, want %q", id, got, rank)
		}
	}
	for _, ach := range res.List {
		if ach.ID == "organization" && ach.Description != "Has 150 members" {
			t.Errorf("organization description = %q", ach.Description)
		}
	}
}

// TestRun_Organization_FiltersMatchUserAliases — plugin_achievements_only
// and plugin_achievements_ignored select an organization achievement by
// its plural id or by the singular user id of the same metric.
func TestRun_Organization_FiltersMatchUserAliases(t *testing.T) {
	ids := func(res *achievements.Result) []string {
		out := make([]string, 0, len(res.List))
		for _, ach := range res.List {
			out = append(out, ach.ID)
		}
		sort.Strings(out)
		return out
	}

	res := run(t, orgData(), map[string]any{
		"plugin_achievements_threshold": "X",
		"plugin_achievements_only":      "developer,sponsors,organization",
	})
	if got, want := ids(res), []string{"developers", "organization", "sponsors"}; !slices.Equal(got, want) {
		t.Errorf("only: ids = %v, want %v", got, want)
	}

	res = run(t, orgData(), map[string]any{
		"plugin_achievements_threshold": "X",
		"plugin_achievements_ignored":   "developer,forkers,polyglot",
	})
	for _, ach := range res.List {
		switch ach.ID {
		case "developers", "forkers", "polyglots":
			t.Errorf("ignored: %s still listed", ach.ID)
		}
	}
	if len(res.List) != 6 {
		t.Errorf("ignored: ids = %v, want the 6 remaining organization achievements", ids(res))
	}
}

// orgProvider answers the lookups achievements makes for an
// organization; the embedded Provider is nil, so any other method
// panics.
type orgProvider struct {
	plugins.Provider
	data *plugins.Data
}

func (stub orgProvider) Profile(context.Context) (*plugins.Profile, error) {
	return &plugins.Profile{Kind: plugins.ProfileKindOrganization, Organization: stub.data.Organization}, nil
}

func (stub orgProvider) Organization(context.Context) (*plugins.Organization, error) {
	return stub.data.Organization, nil
}

func (stub orgProvider) RepositorySummary(context.Context) (*plugins.ComputedRepositories, error) {
	return &stub.data.Computed.Repositories, nil
}

func (stub orgProvider) Repositories(context.Context) ([]plugins.Repository, error) {
	return stub.data.Computed.RepositoryList, nil
}

func (stub orgProvider) AllRepositories(context.Context) ([]plugins.Repository, error) {
	return stub.data.Computed.AllRepositoryList, nil
}

// TestRun_Organization_FromProvider — the organization list is chosen
// from the provider's profile, and its values come from the provider's
// Organization payload, without calling UserContributions.
func TestRun_Organization_FromProvider(t *testing.T) {
	pc := &plugins.PluginContext{
		Inputs:   map[string]any{"plugin_achievements": true, "plugin_achievements_only": "organization,sponsors"},
		Data:     plugins.NewData(),
		Provider: orgProvider{data: orgData()},
		Now:      time.Now,
	}
	out, err := achievements.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	res := out.(*achievements.Result)
	if res.Skipped {
		t.Fatalf("skipped: %s", res.SkippedReason)
	}
	got := make([]string, 0, len(res.List))
	for _, ach := range res.List {
		got = append(got, ach.ID+"="+ach.Rank)
	}
	if strings.Join(got, ",") != "sponsors=A,organization=B" {
		t.Errorf("list = %v, want [sponsors=A organization=B]", got)
	}
}

// TestPartial_OrganizationIcons — every organization achievement
// renders its upstream icon rather than the trophy fallback.
func TestPartial_OrganizationIcons(t *testing.T) {
	t.Parallel()
	ids := map[string]string{
		"developers":   `d="M20 24l-3.397`,
		"polyglots":    `d="M17.135 7.988`,
		"organization": `d="M6 42c.45-3.415`,
	}
	for id, path := range ids {
		res := &achievements.Result{
			Display: "detailed",
			List:    []achievements.Achievement{{ID: id, Rank: "B", Title: id, Description: "x", Value: 1}},
			Ranks:   map[string]string{id: "B"},
		}
		data := plugins.NewData()
		data.SetPlugin(achievements.Name, res)
		got, _, err := achievements.Partial(context.Background(), &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now})
		if err != nil {
			t.Fatalf("Partial(%s): %v", id, err)
		}
		if !strings.Contains(got, path) {
			t.Errorf("%s: missing upstream icon path %q", id, path)
		}
	}
}

// TestRun_ContributionsErrorKeepsBadges checks a failed contribution query
// leaves out only the badges that rank its totals, even at threshold X,
// and is recorded on Data.
func TestRun_ContributionsErrorKeepsBadges(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("RESOURCE_LIMITS_EXCEEDED")
	data := octocatData()
	provider := dataprovidertest.FromData(data)
	provider.UserContributionsFn = func(context.Context) (*plugins.User, error) { return nil, sentinel }
	pc := &plugins.PluginContext{
		Inputs:   map[string]any{"plugin_achievements": true, "plugin_achievements_threshold": "X"},
		Data:     data,
		Provider: provider,
		Now:      time.Now,
	}
	out, err := achievements.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	ranks := out.(*achievements.Result).Ranks
	for _, id := range []string{"contributor", "reviewer"} {
		if rank, ok := ranks[id]; ok {
			t.Errorf("%s ranked %s without contribution totals", id, rank)
		}
	}
	if len(ranks) != 16 || ranks["gister"] != "B" || ranks["influencer"] != "S" {
		t.Errorf("ranks = %v, want the other 16 badges unchanged", ranks)
	}
	if errs := data.SnapshotErrors(); len(errs) != 1 || !errors.Is(errs[0], sentinel) {
		t.Errorf("Data.SnapshotErrors() = %v, want one entry wrapping sentinel", errs)
	}
}

// TestRun_ProfileErrorLeavesContributionBadgesOut checks a failed profile
// lookup is recorded and does not rank the badges read from it as 0 while
// the repository badges still render.
func TestRun_ProfileErrorLeavesContributionBadgesOut(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("profile failed")
	data := octocatData()
	provider := dataprovidertest.FromData(data)
	provider.ProfileFn = func(context.Context) (*plugins.Profile, error) { return nil, sentinel }
	pc := &plugins.PluginContext{
		Inputs:   map[string]any{"plugin_achievements": true, "plugin_achievements_threshold": "X"},
		Data:     data,
		Provider: provider,
		Now:      time.Now,
	}
	out, err := achievements.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	ranks := out.(*achievements.Result).Ranks
	for _, id := range []string{"contributor", "reviewer", "gister", "influencer", "member"} {
		if rank, ok := ranks[id]; ok {
			t.Errorf("%s ranked %s without a profile", id, rank)
		}
	}
	if ranks["maintainer"] != "B" {
		t.Errorf("ranks = %v, want the repository badges kept", ranks)
	}
	if errs := data.SnapshotErrors(); len(errs) != 1 || !errors.Is(errs[0], sentinel) {
		t.Errorf("Data.SnapshotErrors() = %v, want one entry wrapping sentinel", errs)
	}
}

// TestRun_RepositoriesErrorLeavesRepositoryBadgesOut checks a failure of
// any of the repository lookups is recorded once and leaves out only the
// badges that rank their data.
func TestRun_RepositoriesErrorLeavesRepositoryBadgesOut(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("repositories failed")
	failList := func(context.Context) ([]plugins.Repository, error) { return nil, sentinel }
	for name, fail := range map[string]func(*dataprovidertest.CountingMock){
		"RepositorySummary": func(provider *dataprovidertest.CountingMock) {
			provider.RepositorySummaryFn = func(context.Context) (*plugins.ComputedRepositories, error) { return nil, sentinel }
		},
		"Repositories":    func(provider *dataprovidertest.CountingMock) { provider.RepositoriesFn = failList },
		"AllRepositories": func(provider *dataprovidertest.CountingMock) { provider.AllRepositoriesFn = failList },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			data := octocatData()
			provider := dataprovidertest.FromData(data)
			fail(provider)
			pc := &plugins.PluginContext{
				Inputs:   map[string]any{"plugin_achievements": true, "plugin_achievements_threshold": "X"},
				Data:     data,
				Provider: provider,
				Now:      time.Now,
			}
			out, err := achievements.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			ranks := out.(*achievements.Result).Ranks
			for _, id := range []string{"developer", "forker", "packager", "maintainer", "inspirer", "polyglot", "deployer"} {
				if rank, ok := ranks[id]; ok {
					t.Errorf("%s ranked %s without repositories", id, rank)
				}
			}
			if len(ranks) != 11 || ranks["contributor"] != "A" || ranks["gister"] != "B" {
				t.Errorf("ranks = %v, want the other 11 badges unchanged", ranks)
			}
			errs := data.SnapshotErrors()
			var retryable *xerrors.RetryableError
			if len(errs) != 1 || !errors.Is(errs[0], sentinel) || !errors.As(errs[0], &retryable) || !strings.Contains(errs[0].Error(), "achievements: ") {
				t.Errorf("Data.SnapshotErrors() = %v, want one retryable entry wrapping sentinel and naming the plugin", errs)
			}
		})
	}
}

// TestRun_SharedErrorRecordedOnce checks an error that fails both the
// profile and the repositories is recorded once.
func TestRun_SharedErrorRecordedOnce(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("profile failed")
	data := octocatData()
	provider := dataprovidertest.FromData(data)
	provider.ProfileFn = func(context.Context) (*plugins.Profile, error) { return nil, sentinel }
	provider.RepositorySummaryFn = func(context.Context) (*plugins.ComputedRepositories, error) { return nil, sentinel }
	pc := &plugins.PluginContext{
		Inputs:   map[string]any{"plugin_achievements": true},
		Data:     data,
		Provider: provider,
		Now:      time.Now,
	}
	if _, err := achievements.Plugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if errs := data.SnapshotErrors(); len(errs) != 1 || !errors.Is(errs[0], sentinel) {
		t.Errorf("Data.SnapshotErrors() = %v, want one entry wrapping sentinel", errs)
	}
}
