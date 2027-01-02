package languages_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/languages"
	"github.com/mjun0812/github-metrics/internal/templates"
)

// repos is a small octocat-shaped fixture: 3 repos covering Go,
// JavaScript, TypeScript with deliberately uneven byte totals so sort
// order, Other aggregation, and the alias collapse can all be asserted.
func octocatRepos() []plugins.Repository {
	return []plugins.Repository{
		{
			NameWithOwner: "octocat/alpha",
			Languages: []plugins.LanguageStat{
				{Name: "Go", Color: "#00ADD8", Size: 6000},
				{Name: "JavaScript", Color: "#f1e05a", Size: 2000},
			},
		},
		{
			NameWithOwner: "octocat/beta",
			Languages: []plugins.LanguageStat{
				{Name: "TypeScript", Color: "#3178c6", Size: 4500},
				{Name: "JavaScript", Color: "#f1e05a", Size: 1000},
				{Name: "Markdown", Color: "#083fa1", Size: 800},
			},
		},
		{
			NameWithOwner: "octocat/gamma",
			Languages: []plugins.LanguageStat{
				{Name: "Go", Color: "#00ADD8", Size: 4000},
				{Name: "Shell", Color: "#89e051", Size: 300},
			},
		},
	}
}

func runWith(t *testing.T, repos []plugins.Repository, inputs map[string]any) *languages.Result {
	t.Helper()
	data := plugins.NewData()
	data.Computed.RepositoryList = repos
	pc := &plugins.PluginContext{
		Inputs:   inputs,
		Data:     data,
		Provider: dataprovidertest.FromData(data),
		Now:      time.Now,
	}
	out, err := languages.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r, ok := out.(*languages.Result)
	if !ok {
		t.Fatalf("Run returned %T, want *languages.Result", out)
	}
	return r
}

// TestRun_RepositoriesErrorRecorded verifies the #781 error-visibility
// fix: a Provider.Repositories failure is recorded on the shared Data
// accumulator (so engine.collectPluginErrors logs it and honours
// plugins_errors_fatal) instead of being silently swallowed into an empty
// card.
func TestRun_RepositoriesErrorRecorded(t *testing.T) {
	sentinel := errors.New("resource limit")
	mock := dataprovidertest.NewCountingMock()
	mock.RepositoriesFn = func(context.Context) ([]plugins.Repository, error) {
		return nil, sentinel
	}
	data := plugins.NewData()
	pc := &plugins.PluginContext{
		Inputs:   map[string]any{"plugin_languages": true, "user": "octocat"},
		Data:     data,
		Provider: mock,
		Now:      time.Now,
	}
	if _, err := languages.Plugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("Run: %v", err)
	}
	errs := data.SnapshotErrors()
	if len(errs) == 0 {
		t.Fatalf("Data.SnapshotErrors() empty; want the languages repositories error recorded")
	}
	found := false
	for _, e := range errs {
		if errors.Is(e, sentinel) {
			found = true
		}
	}
	if !found {
		t.Errorf("Data.SnapshotErrors() = %v, want one wrapping the repositories error", errs)
	}
}

// TestRun_Normal covers the octocat 正常系: top 3 favorites in
// descending byte order, Mostly = Favorites[0], non-zero Value.
func TestRun_Normal(t *testing.T) {
	t.Parallel()
	r := runWith(t, octocatRepos(), map[string]any{"plugin_languages": true})
	if r.Skipped {
		t.Fatalf("expected Skipped=false, got Skipped=%v reason=%q", r.Skipped, r.SkippedReason)
	}
	// Bytes: Go 10000, TS 4500, JS 3000, MD 800, Shell 300 → Go top.
	if got := r.Mostly.Name; got != "Go" {
		t.Errorf("Mostly.Name = %q, want Go", got)
	}
	if len(r.Favorites) == 0 || r.Favorites[0].Name != "Go" {
		t.Errorf("Favorites[0] not Go: %+v", r.Favorites)
	}
	// Favorites[0..2] = Go, TypeScript, JavaScript
	want := []string{"Go", "TypeScript", "JavaScript"}
	for i, name := range want {
		if i >= len(r.Favorites) {
			t.Fatalf("Favorites short: %+v", r.Favorites)
		}
		if r.Favorites[i].Name != name {
			t.Errorf("Favorites[%d] = %q, want %q", i, r.Favorites[i].Name, name)
		}
	}
	if r.Favorites[0].Value <= r.Favorites[1].Value {
		t.Errorf("Favorites not byte-descending: %+v", r.Favorites)
	}
}

// TestRun_LimitZero — plugin_languages_limit 0 lists every language, as
// upstream, leaving nothing for "Other".
func TestRun_LimitZero(t *testing.T) {
	t.Parallel()
	all := runWith(t, octocatRepos(), map[string]any{"plugin_languages": true, "plugin_languages_limit": 100})
	result := runWith(t, octocatRepos(), map[string]any{"plugin_languages": true, "plugin_languages_limit": 0})
	if len(result.Favorites) == 0 || len(result.Favorites) != len(all.Favorites) || result.Other.Size != 0 {
		t.Errorf("Favorites len = %d, Other.Size = %d; want all %d languages and no Other", len(result.Favorites), result.Other.Size, len(all.Favorites))
	}
}

// TestRun_LimitOtherAggregation forces limit=3 and asserts the 4th+
// languages collapse into "Other" with the correct cumulative size.
func TestRun_LimitOtherAggregation(t *testing.T) {
	t.Parallel()
	r := runWith(t, octocatRepos(), map[string]any{
		"plugin_languages":       true,
		"plugin_languages_limit": 3,
		"plugin_languages_other": true,
	})
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %+v", r)
	}
	if len(r.Favorites) != 3 {
		t.Fatalf("Favorites len = %d, want 3", len(r.Favorites))
	}
	// Markdown (800) + Shell (300) should land in Other.
	if r.Other.Size != 1100 {
		t.Errorf("Other.Size = %d, want 1100", r.Other.Size)
	}
	if r.Other.Name != "Other" {
		t.Errorf("Other.Name = %q, want Other", r.Other.Name)
	}
}

// TestRun_Alias merges TypeScript into JavaScript via alias and asserts
// the combined Size + Count match expectations.
func TestRun_Alias(t *testing.T) {
	t.Parallel()
	r := runWith(t, octocatRepos(), map[string]any{
		"plugin_languages":         true,
		"plugin_languages_aliases": "TypeScript:JavaScript",
	})
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %+v", r)
	}
	var js *plugins.LanguageStat
	for i := range r.Favorites {
		if r.Favorites[i].Name == "JavaScript" {
			js = &r.Favorites[i]
			break
		}
	}
	if js == nil {
		t.Fatalf("JavaScript missing after alias: %+v", r.Favorites)
	}
	// JS direct 3000 + TS-aliased 4500 = 7500
	if js.Size != 7500 {
		t.Errorf("JavaScript.Size = %d, want 7500", js.Size)
	}
	// Count: 2 repos contributed JS directly, beta also produced TS so
	// JavaScript appears in 3 distinct (alpha, beta-direct, beta-aliased)
	// — but the per-repo seen set collapses beta's TS+JS into a single
	// JavaScript counted once. Expected: alpha + beta = 2.
	if js.Count != 2 {
		t.Errorf("JavaScript.Count = %d, want 2", js.Count)
	}
	for _, f := range r.Favorites {
		if f.Name == "TypeScript" {
			t.Errorf("TypeScript should have been collapsed: %+v", r.Favorites)
		}
	}
}

// TestRun_EmptyRepositories asserts the no-repository path skips.
func TestRun_EmptyRepositories(t *testing.T) {
	t.Parallel()
	r := runWith(t, nil, map[string]any{"plugin_languages": true})
	if !r.Skipped {
		t.Errorf("Skipped = false, want true; result=%+v", r)
	}
	if r.SkippedReason != "no repositories" {
		t.Errorf("SkippedReason = %q, want %q", r.SkippedReason, "no repositories")
	}
}

// TestRun_PluginDisabled asserts the upstream-parity plugin gate
// (#537): with `plugin_languages` absent from the inputs map, Run
// returns a Skipped Result whose reason names the toggle, and the
// per-language fields are left in their zero state so the JSON
// envelope stays small. Mirrors the gating pattern used by notable /
// sponsors / topics / starlists / projects.
func TestRun_PluginDisabled(t *testing.T) {
	t.Parallel()
	r := runWith(t, octocatRepos(), map[string]any{})
	if !r.Skipped {
		t.Errorf("Skipped = false, want true; result=%+v", r)
	}
	if r.SkippedReason != plugins.SkipReasonDisabled {
		t.Errorf("SkippedReason = %q, want %q", r.SkippedReason, plugins.SkipReasonDisabled)
	}
	if len(r.Favorites) != 0 {
		t.Errorf("Favorites len = %d, want 0", len(r.Favorites))
	}
}

// TestRun_Ignored excludes "Markdown" via _ignored and asserts it
// disappears from Favorites and Other.
func TestRun_Ignored(t *testing.T) {
	t.Parallel()
	r := runWith(t, octocatRepos(), map[string]any{
		"plugin_languages":         true,
		"plugin_languages_ignored": "Markdown",
		"plugin_languages_limit":   3,
		"plugin_languages_other":   true,
	})
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %+v", r)
	}
	for _, f := range r.Favorites {
		if f.Name == "Markdown" {
			t.Errorf("Markdown should have been filtered out")
		}
	}
	// Now Other only holds Shell (300).
	if r.Other.Size != 300 {
		t.Errorf("Other.Size = %d, want 300 (Shell only)", r.Other.Size)
	}
}

// TestRun_SkippedRepositories asserts plugin_languages_skipped, and the
// global repositories_skipped it inherits, drop repositories from the
// totals.
func TestRun_SkippedRepositories(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		inputs map[string]any
	}{
		{"plugin list", map[string]any{"plugin_languages_skipped": "beta, octocat/gamma"}},
		{"global list", map[string]any{"plugin_languages_skipped": "beta", "repositories_skipped": "octocat/gamma"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.inputs["plugin_languages"] = true
			r := runWith(t, octocatRepos(), tc.inputs)
			got := map[string]int{}
			for _, f := range r.Favorites {
				got[f.Name] = f.Size
			}
			want := map[string]int{"Go": 6000, "JavaScript": 2000}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("favorites = %v, want %v (octocat/alpha only)", got, want)
			}
		})
	}
}

// TestRun_CountsForksInList — languages uses the repository list as the
// provider leaves it, which keeps forks only when repositories_forks is
// set; plugin_repositories_forks does not change it.
func TestRun_CountsForksInList(t *testing.T) {
	t.Parallel()
	repos := []plugins.Repository{
		{NameWithOwner: "octocat/own", Languages: []plugins.LanguageStat{{Name: "Go", Size: 100}}},
		{NameWithOwner: "octocat/fork", IsFork: true, Languages: []plugins.LanguageStat{{Name: "Rust", Size: 50}}},
	}
	for _, in := range []map[string]any{
		{"plugin_languages": true},
		{"plugin_languages": true, "plugin_repositories_forks": false},
	} {
		r := runWith(t, repos, in)
		names := make([]string, 0, len(r.Favorites))
		for _, f := range r.Favorites {
			names = append(names, f.Name)
		}
		if !slices.Contains(names, "Rust") {
			t.Errorf("inputs %v: favorites %v, want the fork's Rust counted", in, names)
		}
	}
}

func TestIndepthRun_OrganizationDefaultKeepsBarsWithoutLines(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.Organization = &plugins.Organization{Login: "octo-org"}
	data.Computed.RepositoryList = octocatRepos()
	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"user":                     "octo-org",
			"plugin_languages":         true,
			"plugin_languages_indepth": true,
			"plugin_languages_details": "lines,percentage",
			"commits_authoring":        ".user.login",
		},
		Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now,
	}
	standard, err := languages.Plugin.Run(t.Context(), pc)
	if err != nil {
		t.Fatal(err)
	}
	out, err := languages.IndepthPlugin.Run(t.Context(), pc)
	if err != nil {
		t.Fatal(err)
	}
	result := out.(*languages.IndepthResult)
	if !result.Skipped || result.SkippedReason != plugins.SkipReasonOrganization || len(result.Analyzed) != 0 {
		t.Fatalf("expected skipped organization analysis, got %+v", result)
	}
	data.SetPlugin(languages.Name, standard)
	data.SetPlugin(languages.IndepthName, result)
	svg, _, err := languages.Partial(t.Context(), &templates.PartialContext{Data: data})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(svg, `class="languages-progress"`) || !strings.Contains(svg, "%<") || strings.Contains(svg, " lines") {
		t.Errorf("expected language bars with percentages and no line counts, got %s", svg)
	}
}
