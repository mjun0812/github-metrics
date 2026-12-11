package languages

import (
	"context"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/privacy"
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
// GraphQL answering contributedBody and private repositories redacted.
func targetsFor(t *testing.T, inputs map[string]any, configure func(*plugins.PluginContext)) ([]indepthTarget, *mocks.GraphQLMux, *privacy.Repos, error) {
	t.Helper()
	gql := mocks.NewGraphQLMux(t)
	gql.OnBody("UserContributedRepositories", 200, contributedBody)
	all := map[string]any{"user": "octocat"}
	for key, value := range inputs {
		all[key] = value
	}
	pc := mocks.NewPluginContext(t, mocks.WithGraphQL(gql), mocks.WithInputs(all))
	private := privacy.New(privacy.Redact)
	pc.Data.SetPrivateRepos(private)
	if configure != nil {
		configure(pc)
	}
	owned := []plugins.Repository{{NameWithOwner: "octocat/alpha"}, {NameWithOwner: "octocat/hidden"}}
	targets, err := indepthTargets(context.Background(), pc, owned, slog.New(slog.DiscardHandler))
	return targets, gql, private, err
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
// ones, which are not, each once. A private contributed repository is
// shown by its alias and cloned from the URL recorded for it, and a
// custom URL is cloned as given, less its unsupported @branch:commits.
func TestIndepthTargets(t *testing.T) {
	t.Parallel()
	targets, _, private, err := targetsFor(t, map[string]any{
		"plugin_languages_skipped":        "hidden",
		"repositories_skipped":            "other/skipme",
		"plugin_languages_indepth_custom": "octocat/hidden, octocat/alpha, https://git.example/x/y@dev:v1..v2",
	}, nil)
	if err != nil {
		t.Fatalf("indepthTargets: %v", err)
	}
	alias := privacy.Alias("13")
	want := []string{"octocat/alpha", "other/lib", alias, "octocat/hidden", "https://git.example/x/y"}
	if got := targetNames(targets); !reflect.DeepEqual(got, want) {
		t.Fatalf("targets = %v, want %v", got, want)
	}
	if got := private.CloneURL(alias); got != "https://github.com/corp/secret.git" {
		t.Errorf("private clone URL = %q", got)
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

// TestIndepthTargets_SkipPrivate asserts repositories_skip_private
// leaves a private contributed repository out.
func TestIndepthTargets_SkipPrivate(t *testing.T) {
	t.Parallel()
	targets, _, _, err := targetsFor(t, map[string]any{"repositories_skip_private": true}, nil)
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
			targets, gql, _, err := targetsFor(t, tc.inputs, tc.configure)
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
	targets, _, _, err := targetsFor(t, nil, func(pc *plugins.PluginContext) {
		gql := mocks.NewGraphQLMux(t)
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
	if _, ok := customTarget("no-slash", slog.New(slog.DiscardHandler)); ok {
		t.Error("customTarget(no-slash) accepted")
	}
	target, ok := customTarget("octocat/alpha@main", slog.New(slog.DiscardHandler))
	if !ok || target.repo.NameWithOwner != "octocat/alpha" || target.cloneURL != "" || target.commits != "" {
		t.Errorf("customTarget(octocat/alpha@main) = %+v, %v", target, ok)
	}
	target, ok = customTarget("https://gitlab.com/owner/repo@main:v1.0..v1.1", slog.New(slog.DiscardHandler))
	if !ok || target.cloneURL != "https://gitlab.com/owner/repo" || target.commits != "v1.0..v1.1" {
		t.Errorf("customTarget(URL@main:v1.0..v1.1) = %+v, %v", target, ok)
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
