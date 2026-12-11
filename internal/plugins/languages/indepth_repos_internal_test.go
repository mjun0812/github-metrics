package languages

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// contributedBody answers UserContributedRepositories with a public
// repository, one the skipped list names and a private one.
const contributedBody = `{"data":{"user":{"repositoriesContributedTo":{"nodes":[
{"fullDatabaseId":"11","nameWithOwner":"other/lib","url":"https://github.com/other/lib","isPrivate":false,
 "languages":{"edges":[{"size":10,"node":{"name":"Rust","color":"#dea584"}}]}},
{"fullDatabaseId":"12","nameWithOwner":"other/skipme","url":"https://github.com/other/skipme","isPrivate":false,"languages":{"edges":[]}},
{"fullDatabaseId":"13","nameWithOwner":"corp/secret","url":"https://github.com/corp/secret","isPrivate":true,"languages":null}
]}}}}`

// targetsFor runs indepthTargets over the owned repositories
// octocat/alpha and octocat/hidden with inputs added to a user login,
// GraphQL answering contributedBody. Unless configure sets its own, the
// provider is built from inputs as the engine builds it.
func targetsFor(t *testing.T, inputs map[string]any, configure func(*plugins.PluginContext)) ([]indepthTarget, *mocks.GraphQLMux, error) {
	t.Helper()
	gql := mocks.NewGraphQLMux(t)
	gql.OnBody("User", 200, `{"data":{"user":{"login":"octocat"}}}`)
	gql.OnBody("UserContributedRepositories", 200, contributedBody)
	all := map[string]any{"user": "octocat"}
	for key, value := range inputs {
		all[key] = value
	}
	pc := mocks.NewPluginContext(t, mocks.WithGraphQL(gql), mocks.WithInputs(all))
	defaultProvider := pc.Provider
	if configure != nil {
		configure(pc)
	}
	if pc.Provider == defaultProvider {
		mode, err := pluginutil.ReadPrivateMode(all)
		if err != nil {
			t.Fatal(err)
		}
		pc.Provider = dataprovider.New("octocat", "", pc.GraphQL, pc.REST, pc.Logger, dataprovider.Options{
			SkipPrivate: mode == pluginutil.PrivateExclude,
			HidePrivate: mode != pluginutil.PrivateShow,
			SkippedBy:   func(nameWithOwner string) []string { return pluginutil.SkippedBy(all, nameWithOwner) },
		})
	}
	owned := []plugins.Repository{{NameWithOwner: "octocat/alpha"}, {NameWithOwner: "octocat/hidden"}}
	targets, err := indepthTargets(context.Background(), pc, owned, slog.New(slog.DiscardHandler))
	return targets, gql, err
}

func targetNames(targets []indepthTarget) []string {
	names := make([]string, 0, len(targets))
	for _, target := range targets {
		names = append(names, target.repo.NameWithOwner)
	}
	return names
}

// TestIndepthTargets pins upstream's repository list: the owned
// repositories, then the contributed ones, both filtered by
// plugin_languages_skipped and repositories_skipped, then the custom
// ones, which are not, each once. A private contributed repository
// comes hidden, by its ID, and a custom URL is cloned as given, less
// its @branch:commits suffix.
func TestIndepthTargets(t *testing.T) {
	t.Parallel()
	targets, _, err := targetsFor(t, map[string]any{
		"plugin_languages_skipped":        "hidden",
		"repositories_skipped":            "other/skipme",
		"plugin_languages_indepth_custom": "octocat/hidden, octocat/alpha, https://github.com/Octocat/alpha.git, https://git.example/x/y@dev:v1..v2",
	}, nil)
	if err != nil {
		t.Fatalf("indepthTargets: %v", err)
	}
	want := []string{"octocat/alpha", "other/lib", "", "octocat/hidden", "https://git.example/x/y"}
	if got := targetNames(targets); !reflect.DeepEqual(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
	if hidden := targets[2].repo.Hidden; hidden == nil || hidden.ID != "13" || targets[2].repo.URL != "" {
		t.Errorf("private contributed repository = %+v, want hidden with ID 13 and no URL", targets[2].repo)
	}
	if got := targets[4].cloneURL; got != "https://git.example/x/y" {
		t.Errorf("custom URL clone URL = %q, want it as given", got)
	}
	if targets[3].cloneURL != "" {
		t.Errorf("custom owner/name clone URL = %q, want derived", targets[3].cloneURL)
	}
	if langs := targets[1].repo.Languages; len(langs) != 1 || langs[0].Name != "Rust" || langs[0].Color != "#dea584" {
		t.Errorf("contributed languages = %+v, want Rust with its color", langs)
	}
}

// TestIndepthTargets_PrivateShown asserts repositories_private show
// names a private contributed repository, cloned from its URL.
func TestIndepthTargets_PrivateShown(t *testing.T) {
	t.Parallel()
	targets, _, err := targetsFor(t, map[string]any{"repositories_private": "show"}, nil)
	if err != nil {
		t.Fatalf("indepthTargets: %v", err)
	}
	want := []string{"octocat/alpha", "octocat/hidden", "other/lib", "other/skipme", "corp/secret"}
	if got := targetNames(targets); !reflect.DeepEqual(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
	if repo := targets[4].repo; repo.Hidden != nil || repo.CloneURL() != "https://github.com/corp/secret.git" {
		t.Errorf("private contributed repository = %+v, want named, cloned from its URL", repo)
	}
}

// TestIndepthTargets_HiddenSkipped asserts a hidden contributed
// repository is still skipped by the name the skipped lists give.
func TestIndepthTargets_HiddenSkipped(t *testing.T) {
	t.Parallel()
	targets, _, err := targetsFor(t, map[string]any{"plugin_languages_skipped": "corp/secret"}, nil)
	if err != nil {
		t.Fatalf("indepthTargets: %v", err)
	}
	want := []string{"octocat/alpha", "octocat/hidden", "other/lib", "other/skipme"}
	if got := targetNames(targets); !reflect.DeepEqual(got, want) {
		t.Errorf("targets = %v, want %v", got, want)
	}
}

// TestIndepthTargets_PrivateExcluded asserts repositories_private
// exclude leaves a private contributed repository out.
func TestIndepthTargets_PrivateExcluded(t *testing.T) {
	t.Parallel()
	targets, _, err := targetsFor(t, map[string]any{"repositories_private": "exclude"}, nil)
	if err != nil {
		t.Fatalf("indepthTargets: %v", err)
	}
	want := []string{"octocat/alpha", "octocat/hidden", "other/lib", "other/skipme"}
	if got := targetNames(targets); !reflect.DeepEqual(got, want) {
		t.Errorf("targets = %v, want %v", got, want)
	}
}

// TestIndepthTargets_NoContributedOutsideUserMode asserts contributed
// repositories are listed for a user only: not for an organization,
// nor for a single repository.
func TestIndepthTargets_NoContributedOutsideUserMode(t *testing.T) {
	t.Parallel()
	organization := func(pc *plugins.PluginContext) {
		mock := dataprovidertest.NewCountingMock()
		mock.ProfileFn = func(context.Context) (*plugins.Profile, error) {
			return &plugins.Profile{Kind: plugins.ProfileKindOrganization, Organization: &plugins.Organization{Login: "octo-org"}}, nil
		}
		mock.ContributedRepositoriesFn = func(context.Context, int) ([]plugins.Repository, error) {
			return nil, errors.New("contributed repositories listed for an organization")
		}
		pc.Provider = mock
	}
	for _, tc := range []struct {
		name      string
		inputs    map[string]any
		configure func(*plugins.PluginContext)
	}{
		{name: "organization", configure: organization},
		{name: "repository", inputs: map[string]any{"repo": "hello-world"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			targets, gql, err := targetsFor(t, tc.inputs, tc.configure)
			if err != nil {
				t.Fatalf("indepthTargets: %v", err)
			}
			if got := gql.Calls("UserContributedRepositories"); got != 0 {
				t.Errorf("UserContributedRepositories calls = %d, want 0", got)
			}
			if got := targetNames(targets); !reflect.DeepEqual(got, []string{"octocat/alpha", "octocat/hidden"}) {
				t.Errorf("targets = %v, want the owned repositories", got)
			}
		})
	}
}

// TestIndepthTargets_ContributedFailure asserts a failed contributed
// listing is returned while the other repositories are still listed.
func TestIndepthTargets_ContributedFailure(t *testing.T) {
	t.Parallel()
	targets, _, err := targetsFor(t, nil, func(pc *plugins.PluginContext) {
		gql := mocks.NewGraphQLMux(t)
		gql.OnBody("User", 200, `{"data":{"user":{"login":"octocat"}}}`)
		gql.OnBody("UserContributedRepositories", 200, `{"data":null,"errors":[{"message":"boom"}]}`)
		pc.GraphQL = mocks.NewPluginContext(t, mocks.WithGraphQL(gql)).GraphQL
	})
	if err == nil || !strings.Contains(err.Error(), "contributed repositories") {
		t.Errorf("err = %v, want the contributed listing failure", err)
	}
	if got := targetNames(targets); !reflect.DeepEqual(got, []string{"octocat/alpha", "octocat/hidden"}) {
		t.Errorf("targets = %v, want the owned repositories", got)
	}
}

// TestCustomTarget asserts an entry that is not owner/name is skipped,
// and that an entry's @branch is dropped and its :commits range kept.
func TestCustomTarget(t *testing.T) {
	t.Parallel()
	if _, ok := customTarget("no-slash", 1, slog.New(slog.DiscardHandler)); ok {
		t.Error("customTarget(no-slash) accepted")
	}
	target, ok := customTarget("octocat/alpha@main", 1, slog.New(slog.DiscardHandler))
	if !ok || target.repo.NameWithOwner != "octocat/alpha" || target.cloneURL != "" || target.commits != "" {
		t.Errorf("customTarget(octocat/alpha@main) = %+v, %v", target, ok)
	}
	target, ok = customTarget("https://gitlab.com/owner/repo@main:v1.0..v1.1", 1, slog.New(slog.DiscardHandler))
	if !ok || target.cloneURL != "https://gitlab.com/owner/repo" || target.commits != "v1.0..v1.1" {
		t.Errorf("customTarget(URL@main:v1.0..v1.1) = %+v, %v", target, ok)
	}
	// A scheme is recognized whatever its case, and the URL kept as
	// given.
	target, ok = customTarget("HTTPS://example.org/Team/Repo.git", 1, slog.New(slog.DiscardHandler))
	if !ok || target.cloneURL != "HTTPS://example.org/Team/Repo.git" {
		t.Errorf("customTarget(HTTPS URL) = %+v, %v; want cloned as given", target, ok)
	}
}

// TestRankIndepth pins upstream's indepth "Other": the missed bytes,
// shown only with plugin_languages_other, taking the last place and its
// language's bytes when the limit is reached; languages past the limit
// are not shown, and shares are of the bytes shown.
func TestRankIndepth(t *testing.T) {
	t.Parallel()
	totals := map[string]int64{"Go": 500, "Rust": 300, "Python": 200}
	type row struct {
		name  string
		size  int
		value float64
	}
	cases := []struct {
		name   string
		limit  int
		other  bool
		missed int64
		want   []row
	}{
		{name: "other off", limit: 8, missed: 1000, want: []row{{"Go", 500, 0.5}, {"Rust", 300, 0.3}, {"Python", 200, 0.2}}},
		{name: "under the limit", limit: 8, other: true, missed: 1000, want: []row{{"Go", 500, 0.25}, {"Rust", 300, 0.15}, {"Python", 200, 0.1}, {"Other", 1000, 0.5}}},
		{name: "limit reached", limit: 3, other: true, missed: 1000, want: []row{{"Go", 500, 0.25}, {"Rust", 300, 0.15}, {"Other", 1200, 0.6}}},
		{name: "past the limit dropped", limit: 1, other: true, missed: 500, want: []row{{"Other", 1000, 1}}},
		{name: "nothing missed", limit: 2, other: true, want: []row{{"Go", 500, 0.625}, {"Rust", 300, 0.375}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := inputs{limit: tc.limit, other: tc.other, ignored: map[string]struct{}{}, aliases: map[string]string{}, colors: map[string]string{}}
			favorites, other := rankIndepth(totals, Missed{Bytes: tc.missed, Lines: 3}, nil, in)
			rows := favorites
			if other.Size > 0 {
				rows = append(rows, other)
			}
			got := make([]row, 0, len(rows))
			for _, stat := range rows {
				got = append(got, row{stat.Name, stat.Size, stat.Value})
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("rows = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestCustomTarget_LogsPosition asserts the warnings about a custom
// entry name it by its position, never by the repository or branch.
func TestCustomTarget_LogsPosition(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, nil))
	customTarget("corpsecret", 2, logger)
	customTarget("corp/secret@feature-x", 3, logger)
	logged := buf.String()
	for _, leak := range []string{"corp", "secret", "feature-x"} {
		if strings.Contains(logged, leak) {
			t.Errorf("log names %q:\n%s", leak, logged)
		}
	}
	for _, want := range []string{"entry=2", "entry=3"} {
		if !strings.Contains(logged, want) {
			t.Errorf("log lacks %q:\n%s", want, logged)
		}
	}
}

// TestTargetKey asserts which targets name the same repository: a
// GitHub repository by its owner/name or URL, case ignored; another URL
// as given; a hidden repository by its ID, or without one by itself.
func TestTargetKey(t *testing.T) {
	t.Parallel()
	named := func(name string) indepthTarget {
		return indepthTarget{repo: plugins.Repository{NameWithOwner: name}}
	}
	custom := func(url string) indepthTarget {
		return indepthTarget{repo: plugins.Repository{NameWithOwner: url}, cloneURL: url}
	}
	hidden := func(id string) indepthTarget {
		return indepthTarget{repo: plugins.Repository{Hidden: &plugins.HiddenRepository{ID: id}}}
	}
	same := [][2]indepthTarget{
		{named("octocat/alpha"), named("Octocat/Alpha")},
		{named("octocat/alpha"), custom("https://github.com/octocat/alpha")},
		{named("octocat/alpha"), custom("https://github.com/Octocat/alpha.git")},
		{named("octocat/alpha"), custom("http://www.github.com/octocat/alpha/")},
		{custom("https://git.example/team/repo.git"), custom("https://git.example/team/repo.git")},
		{hidden("13"), hidden("13")},
	}
	for _, pair := range same {
		if targetKey(pair[0]) != targetKey(pair[1]) {
			t.Errorf("targetKey(%+v) != targetKey(%+v), want the same repository", pair[0], pair[1])
		}
	}
	noID := hidden("")
	different := [][2]indepthTarget{
		{custom("https://git.example/team/Repo.git"), custom("https://git.example/team/repo.git")},
		{named("octocat/alpha"), custom("https://git.example/octocat/alpha")},
		{named("octocat/alpha"), custom("https://github.com/octocat/alpha/tree/main")},
		{hidden(""), hidden("")},
		{noID, hidden("13")},
	}
	for _, pair := range different {
		if targetKey(pair[0]) == targetKey(pair[1]) {
			t.Errorf("targetKey(%+v) == targetKey(%+v), want different repositories", pair[0], pair[1])
		}
	}
	if targetKey(noID) != targetKey(noID) {
		t.Error("a hidden repository without an ID is not known by itself")
	}
}
