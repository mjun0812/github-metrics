package repositories_test

import (
	"context"
	"flag"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/repositories"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

var updateGolden = flag.Bool("update", false, "update golden files")

func repoRoot(t *testing.T) string {
	t.Helper()
	cwd, _ := os.Getwd()
	dir := cwd
	for i := 0; i < 8; i++ {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("repo root not found")
	return ""
}

func octocatRepos() []plugins.Repository {
	return []plugins.Repository{
		{NameWithOwner: "octocat/alpha", URL: "https://github.com/octocat/alpha", Stars: 100, Forks: 30},
		{NameWithOwner: "octocat/beta", URL: "https://github.com/octocat/beta", Stars: 80, Forks: 50},
		{NameWithOwner: "octocat/gamma", URL: "https://github.com/octocat/gamma", Stars: 200, Forks: 10},
		{NameWithOwner: "octocat/delta", URL: "https://github.com/octocat/delta", Stars: 5, Forks: 2, IsFork: true},
		{NameWithOwner: "octocat/epsilon", URL: "https://github.com/octocat/epsilon", Stars: 50, Forks: 5},
	}
}

func run(t *testing.T, repos []plugins.Repository, in map[string]any) *repositories.Result {
	t.Helper()
	data := plugins.NewData()
	data.Computed.RepositoryList = repos
	inputs := map[string]any{"plugin_repositories": true}
	for k, v := range in {
		inputs[k] = v
	}
	pc := &plugins.PluginContext{Inputs: inputs, Data: data}
	out, err := repositories.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.(*repositories.Result)
}

// TestRun_FeaturedByStars asserts the automatically listed featured
// repositories come out most-starred first whatever
// plugin_repositories_order holds, since that input orders sections.
func TestRun_FeaturedByStars(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]map[string]any{
		"order unset":   {},
		"order default": {"plugin_repositories_order": "featured, pinned, starred, random"},
		"order pinned":  {"plugin_repositories_order": "pinned, featured"},
		"order forks":   {"plugin_repositories_order": "forks"},
	} {
		r := run(t, octocatRepos(), in)
		// gamma 200 > alpha 100 > beta 80 > epsilon 50; fork delta dropped
		want := []string{"octocat/gamma", "octocat/alpha", "octocat/beta", "octocat/epsilon"}
		if got := nameList(r.Featured); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: Featured names = %v, want %v", name, got, want)
		}
	}
}

// TestRun_FeaturedExplicitList exercises upstream's
// `plugin_repositories_featured` semantics: a comma-separated list of
// "owner/repo" or bare "repo" names overrides the auto-list, the output
// order follows the input order (not the sort key), and unknown repos
// are silently dropped.
// reverseShuffle is a shuffler that reverses the order, so the Random
// section is predictable.
func reverseShuffle(n int, swap func(i, j int)) {
	for i := 0; i < n/2; i++ {
		swap(i, n-1-i)
	}
}

// TestRun_Random checks plugin_repositories_random is the number of the
// user's repositories shown in shuffled order, as upstream: 0 turns the
// section off, plugin_repositories_batch does not cap it, and
// repositories already in the starred section are skipped.
func TestRun_Random(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   map[string]any
		want []string
	}{
		{"two", map[string]any{"plugin_repositories_random": 2}, []string{"octocat/epsilon", "octocat/beta"}},
		{"string", map[string]any{"plugin_repositories_random": "3"}, []string{"octocat/epsilon", "octocat/beta", "octocat/alpha"}},
		{"more than repositories", map[string]any{"plugin_repositories_random": 10}, []string{"octocat/epsilon", "octocat/beta", "octocat/alpha", "octocat/gamma"}},
		{"zero", map[string]any{"plugin_repositories_random": 0}, nil},
		{"batch does not cap", map[string]any{"plugin_repositories_random": 3, "plugin_repositories_batch": 1}, []string{"octocat/epsilon", "octocat/beta", "octocat/alpha"}},
		{"skips starred", map[string]any{"plugin_repositories_random": 4, "plugin_repositories_starred": 1}, []string{"octocat/epsilon", "octocat/beta", "octocat/alpha"}},
	} {
		data := plugins.NewData()
		data.Computed.RepositoryList = octocatRepos()
		inputs := map[string]any{"plugin_repositories": true}
		maps.Copy(inputs, tc.in)
		pc := &plugins.PluginContext{Inputs: inputs, Data: data}
		out, err := repositories.NewPluginWithShuffle(reverseShuffle).Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("%s: Run: %v", tc.name, err)
		}
		r := out.(*repositories.Result)
		var got []string
		if r.Random != nil {
			got = nameList(r.Random)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: Random = %#v, want %#v", tc.name, got, tc.want)
		}
	}
}

func TestRun_FeaturedExplicitList(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.User = &plugins.User{Login: "octocat"}
	data.Computed.RepositoryList = octocatRepos()
	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"plugin_repositories":          true,
			"plugin_repositories_featured": "octocat/gamma, ghost/missing, alpha",
		},
		Data: data,
	}
	out, err := repositories.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []string{"octocat/gamma", "octocat/alpha"}
	got := nameList(out.(*repositories.Result).Featured)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Featured (explicit list) = %v, want %v", got, want)
	}
}

// TestRun_FeaturedExplicitListWithoutLogin ensures bare "repo" entries
// are silently skipped when the current login is unknown (no fallback
// owner). `owner/repo` entries still resolve.
func TestRun_FeaturedExplicitListWithoutLogin(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.Computed.RepositoryList = octocatRepos()
	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"plugin_repositories":          true,
			"plugin_repositories_featured": "octocat/gamma, alpha",
		},
		Data: data,
	}
	out, _ := repositories.Plugin.Run(context.Background(), pc)
	want := []string{"octocat/gamma"} // bare "alpha" dropped (no login)
	got := nameList(out.(*repositories.Result).Featured)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Featured = %v, want %v", got, want)
	}
}

// TestRun_IncludeForks asserts _forks=true keeps the fork repo.
func TestRun_IncludeForks(t *testing.T) {
	t.Parallel()
	r := run(t, octocatRepos(), map[string]any{
		"plugin_repositories_forks": true,
	})
	for _, e := range r.Featured {
		if e.NameWithOwner == "octocat/delta" {
			return
		}
	}
	t.Errorf("expected octocat/delta to be included; got %v", nameList(r.Featured))
}

// TestRun_Skipped — empty input yields Skipped=true.
func TestRun_Skipped(t *testing.T) {
	t.Parallel()
	r := run(t, nil, nil)
	if !r.Skipped {
		t.Errorf("expected Skipped=true; got %+v", r)
	}
}

// TestRun_SkippedRepositories asserts plugin_repositories_skipped, and
// the global repositories_skipped it inherits, drop repositories.
func TestRun_SkippedRepositories(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		inputs map[string]any
	}{
		{"plugin list", map[string]any{"plugin_repositories_skipped": "alpha, octocat/gamma"}},
		{"global list", map[string]any{"plugin_repositories_skipped": "alpha", "repositories_skipped": "octocat/gamma"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := nameList(run(t, octocatRepos(), tc.inputs).Featured)
			if want := []string{"octocat/beta", "octocat/epsilon"}; !slices.Equal(got, want) {
				t.Errorf("featured = %v, want %v", got, want)
			}
		})
	}
}

// Golden tests.
func TestPartial_Repositories_Golden(t *testing.T) {
	r := &repositories.Result{
		Featured: []plugins.Repository{
			{NameWithOwner: "octocat/gamma", URL: "https://github.com/octocat/gamma", Stars: 200, Forks: 10},
			{NameWithOwner: "octocat/alpha", URL: "https://github.com/octocat/alpha", Stars: 100, Forks: 30},
		},
	}
	data := plugins.NewData()
	data.SetPlugin(repositories.Name, r)
	pc := &templates.PartialContext{Data: data}
	got, _, err := repositories.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	gp := filepath.Join(repoRoot(t), "tests", "golden", "classic", "m4", "repositories.svg")
	if *updateGolden {
		_ = os.MkdirAll(filepath.Dir(gp), 0o755)
		if werr := os.WriteFile(gp, []byte(got), 0o644); werr != nil {
			t.Fatalf("WriteFile: %v", err)
		}
		return
	}
	want, err := os.ReadFile(gp)
	if err != nil {
		t.Fatalf("ReadFile: %v (run with -update)", err)
	}
	if string(want) != got {
		t.Fatalf("golden mismatch\nwant:\n%s\n\ngot:\n%s", string(want), got)
	}
}

func nameList(rs []plugins.Repository) []string {
	out := make([]string, len(rs))
	for i, r := range rs {
		out[i] = r.NameWithOwner
	}
	return out
}

// TestRun_Starred checks plugin_repositories_starred is the number of
// the user's own repositories with the most stars, as upstream: 0 turns
// the section off, plugin_repositories_batch does not cap it, forks
// follow plugin_repositories_forks, and explicitly featured repositories
// are skipped.
func TestRun_Starred(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   map[string]any
		want []string
	}{
		{"two", map[string]any{"plugin_repositories_starred": 2}, []string{"octocat/gamma", "octocat/alpha"}},
		{"string", map[string]any{"plugin_repositories_starred": "3"}, []string{"octocat/gamma", "octocat/alpha", "octocat/beta"}},
		{"zero", map[string]any{"plugin_repositories_starred": 0}, nil},
		{"batch does not cap", map[string]any{"plugin_repositories_starred": 3, "plugin_repositories_batch": 1}, []string{"octocat/gamma", "octocat/alpha", "octocat/beta"}},
		{"without forks", map[string]any{"plugin_repositories_starred": 10}, []string{"octocat/gamma", "octocat/alpha", "octocat/beta", "octocat/epsilon"}},
		{"with forks", map[string]any{"plugin_repositories_starred": 10, "plugin_repositories_forks": true}, []string{"octocat/gamma", "octocat/alpha", "octocat/beta", "octocat/epsilon", "octocat/delta"}},
		{"skips featured", map[string]any{"plugin_repositories_starred": 2, "plugin_repositories_featured": "octocat/gamma"}, []string{"octocat/alpha", "octocat/beta"}},
	} {
		r := run(t, octocatRepos(), tc.in)
		var got []string
		if r.Starred != nil {
			got = nameList(r.Starred)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: Starred = %#v, want %#v", tc.name, got, tc.want)
		}
	}
}

// TestRun_StarredCandidates checks the starred section, like upstream's
// query, considers only the starred count plus 10 repositories with the
// most stars, so it is empty when all of those are already featured.
func TestRun_StarredCandidates(t *testing.T) {
	t.Parallel()
	const total = 12
	repos := make([]plugins.Repository, 0, total)
	featured := make([]string, 0, total)
	for index := range total {
		name := fmt.Sprintf("octocat/repo%02d", index)
		repos = append(repos, plugins.Repository{NameWithOwner: name, Stars: total - index})
		if index < total-1 {
			featured = append(featured, name)
		}
	}
	r := run(t, repos, map[string]any{
		"plugin_repositories_starred":  1,
		"plugin_repositories_featured": strings.Join(featured, ","),
	})
	if len(r.Starred) != 0 {
		t.Errorf("Starred = %v, want none: the 11 candidates are all featured", nameList(r.Starred))
	}
}

// TestRun_PluginDisabled_Skipped covers the gate-off path: without a
// truthy `plugin_repositories` input, Run must Skip before reaching the
// dataprovider or any API client. The GraphQL mux has no handlers, so
// any GraphQL call fails the test.
func TestRun_PluginDisabled_Skipped(t *testing.T) {
	t.Parallel()
	gql := mocks.NewGraphQLMux(t)
	rest := mocks.NewRESTMux(t)
	pc := mocks.NewPluginContext(t, mocks.WithGraphQL(gql), mocks.WithREST(rest))
	pc.Provider = dataprovider.New("octocat", "", pc.GraphQL, pc.REST, pc.Logger, dataprovider.Options{})

	out, err := repositories.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*repositories.Result)
	if !r.Skipped || r.SkippedReason != "plugin disabled" {
		t.Errorf("Skipped = %v, SkippedReason = %q; want true, %q", r.Skipped, r.SkippedReason, "plugin disabled")
	}
	if n := rest.TotalCalls(); n != 0 {
		t.Errorf("REST calls = %d, want 0", n)
	}
}

// TestRun_ForksFromAllRepositories — the plugin reads the provider's
// AllRepositories, so plugin_repositories_forks alone decides whether
// forks show, whatever repositories_forks left in Repositories.
func TestRun_ForksFromAllRepositories(t *testing.T) {
	t.Parallel()
	mock := dataprovidertest.NewCountingMock()
	mock.RepositoriesFn = func(context.Context) ([]plugins.Repository, error) {
		return slices.DeleteFunc(octocatRepos(), func(r plugins.Repository) bool { return r.IsFork }), nil
	}
	mock.AllRepositoriesFn = func(context.Context) ([]plugins.Repository, error) { return octocatRepos(), nil }
	for _, forks := range []bool{false, true} {
		pc := &plugins.PluginContext{
			Inputs:   map[string]any{"plugin_repositories": true, "plugin_repositories_forks": forks},
			Data:     plugins.NewData(),
			Provider: mock,
		}
		out, err := repositories.Plugin.Run(context.Background(), pc)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(nameList(out.(*repositories.Result).Featured), "octocat/delta"); got != forks {
			t.Errorf("plugin_repositories_forks=%v: fork featured = %v", forks, got)
		}
	}
}

// reposWithPrivate is octocatRepos plus the private octocat/secret, the
// most starred of them.
func reposWithPrivate() []plugins.Repository {
	return append(octocatRepos(), plugins.Repository{
		NameWithOwner: "octocat/secret", URL: "https://github.com/octocat/secret", Visibility: "private", Stars: 500,
	})
}

// TestRun_PrivateSections asserts a private repository from the account
// list reaches Featured, Starred and Random only when
// repositories_private is show, even when plugin_repositories_featured
// names it.
func TestRun_PrivateSections(t *testing.T) {
	t.Parallel()
	sections := []struct {
		name   string
		inputs map[string]any
		pick   func(*repositories.Result) []plugins.Repository
	}{
		{"featured", map[string]any{}, func(r *repositories.Result) []plugins.Repository { return r.Featured }},
		{"featured by name", map[string]any{"plugin_repositories_featured": "octocat/secret, octocat/alpha"}, func(r *repositories.Result) []plugins.Repository { return r.Featured }},
		{"starred", map[string]any{"plugin_repositories_starred": 10}, func(r *repositories.Result) []plugins.Repository { return r.Starred }},
		{"random", map[string]any{"plugin_repositories_random": 10}, func(r *repositories.Result) []plugins.Repository { return r.Random }},
	}
	for _, mode := range []string{"", "hide", "exclude", "show"} {
		for _, section := range sections {
			t.Run(section.name+"/mode="+mode, func(t *testing.T) {
				t.Parallel()
				inputs := maps.Clone(section.inputs)
				if mode != "" {
					inputs["repositories_private"] = mode
				}
				names := nameList(section.pick(run(t, reposWithPrivate(), inputs)))
				if got, want := slices.Contains(names, "octocat/secret"), mode == "show"; got != want {
					t.Errorf("octocat/secret listed = %v, want %v (%v)", got, want, names)
				}
				if !slices.Contains(names, "octocat/alpha") {
					t.Errorf("%v, want the public octocat/alpha kept", names)
				}
			})
		}
	}
}

const pinnedWithPrivate = `{"data":{"user":{"pinnedItems":{"nodes":[
	{"__typename":"Repository","nameWithOwner":"octocat/secret","description":null,"url":"https://github.com/octocat/secret","isPrivate":true,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":1,"forkCount":0,"issues":{"totalCount":0},"pullRequests":{"totalCount":0},"licenseInfo":null,"primaryLanguage":null},
	{"__typename":"Repository","nameWithOwner":"octocat/alpha","description":"public","url":"https://github.com/octocat/alpha","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":100,"forkCount":10,"issues":{"totalCount":0},"pullRequests":{"totalCount":0},"licenseInfo":null,"primaryLanguage":null}
]}}}}`

// TestRun_PrivatePinned asserts a private pinned repository is listed
// only when repositories_private is show.
func TestRun_PrivatePinned(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode string
		want []string
	}{
		{"", []string{"octocat/alpha"}},
		{"exclude", []string{"octocat/alpha"}},
		{"show", []string{"octocat/secret", "octocat/alpha"}},
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			t.Parallel()
			gql := mocks.NewGraphQLMux(t)
			gql.OnBody("UserPinnedItems", http.StatusOK, pinnedWithPrivate)
			data := plugins.NewData()
			data.Computed.RepositoryList = octocatRepos()
			inputs := map[string]any{"user": "octocat", "plugin_repositories": true, "plugin_repositories_pinned": 6}
			if tc.mode != "" {
				inputs["repositories_private"] = tc.mode
			}
			pc := mocks.NewPluginContext(t, mocks.WithGraphQL(gql), mocks.WithInputs(inputs), mocks.WithData(data))
			out, err := repositories.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got := nameList(out.(*repositories.Result).Pinned); !slices.Equal(got, tc.want) {
				t.Errorf("Pinned = %v, want %v", got, tc.want)
			}
		})
	}
}

// pinnedFour lists four pinned public repositories, octocat/alpha first.
const pinnedFour = `{"data":{"user":{"pinnedItems":{"nodes":[
	{"__typename":"Repository","nameWithOwner":"octocat/alpha","description":null,"url":"https://github.com/octocat/alpha","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":100,"forkCount":30,"issues":{"totalCount":0},"pullRequests":{"totalCount":0},"licenseInfo":null,"primaryLanguage":null},
	{"__typename":"Repository","nameWithOwner":"octocat/pin1","description":null,"url":"https://github.com/octocat/pin1","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":1,"forkCount":0,"issues":{"totalCount":0},"pullRequests":{"totalCount":0},"licenseInfo":null,"primaryLanguage":null},
	{"__typename":"Repository","nameWithOwner":"octocat/pin2","description":null,"url":"https://github.com/octocat/pin2","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":1,"forkCount":0,"issues":{"totalCount":0},"pullRequests":{"totalCount":0},"licenseInfo":null,"primaryLanguage":null},
	{"__typename":"Repository","nameWithOwner":"octocat/pin3","description":null,"url":"https://github.com/octocat/pin3","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":1,"forkCount":0,"issues":{"totalCount":0},"pullRequests":{"totalCount":0},"licenseInfo":null,"primaryLanguage":null}
]}}}}`

// runWithPinned runs the plugin over octocatRepos with a GraphQL client
// whose viewer pins pinnedFour, and reports how many times the pinned
// items were fetched.
func runWithPinned(t *testing.T, in map[string]any) (*repositories.Result, int) {
	t.Helper()
	return runWithPinnedItems(t, pinnedFour, in)
}

// runWithPinnedItems is runWithPinned with the pinned items response
// given as pinnedBody.
func runWithPinnedItems(t *testing.T, pinnedBody string, in map[string]any) (*repositories.Result, int) {
	t.Helper()
	gql := mocks.NewGraphQLMux(t)
	gql.OnBody("UserPinnedItems", http.StatusOK, pinnedBody)
	data := plugins.NewData()
	data.User = &plugins.User{Login: "octocat"}
	data.Computed.RepositoryList = octocatRepos()
	inputs := map[string]any{"user": "octocat", "plugin_repositories": true}
	maps.Copy(inputs, in)
	pc := mocks.NewPluginContext(t, mocks.WithGraphQL(gql), mocks.WithInputs(inputs), mocks.WithData(data))
	out, err := repositories.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.(*repositories.Result), gql.Calls("UserPinnedItems")
}

// TestRun_PinnedCount checks plugin_repositories_pinned is the number of
// pinned repositories shown, as upstream: 0 or a non-numeric value turns
// the section off, and N keeps the first N pinned repositories that are
// not explicitly featured.
func TestRun_PinnedCount(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   map[string]any
		want []string
	}{
		{"unset", map[string]any{}, nil},
		{"zero", map[string]any{"plugin_repositories_pinned": 0}, nil},
		{"non-numeric", map[string]any{"plugin_repositories_pinned": "yes"}, nil},
		{"one", map[string]any{"plugin_repositories_pinned": 1}, []string{"octocat/alpha"}},
		{"string", map[string]any{"plugin_repositories_pinned": "3"}, []string{"octocat/alpha", "octocat/pin1", "octocat/pin2"}},
		{"more than pinned", map[string]any{"plugin_repositories_pinned": 6}, []string{"octocat/alpha", "octocat/pin1", "octocat/pin2", "octocat/pin3"}},
		{"skips featured", map[string]any{"plugin_repositories_pinned": 2, "plugin_repositories_featured": "alpha"}, []string{"octocat/pin1", "octocat/pin2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			r, calls := runWithPinned(t, tc.in)
			if got := nameList(r.Pinned); !slices.Equal(got, tc.want) {
				t.Errorf("Pinned = %v, want %v", got, tc.want)
			}
			if wantCalls := min(len(tc.want), 1); calls != wantCalls {
				t.Errorf("pinned items fetched %d times, want %d", calls, wantCalls)
			}
		})
	}
}

// TestRun_PinnedCountWithoutGraphQL checks the pinned section follows
// plugin_repositories_pinned in the same way when no GraphQL client is
// available: it lists the first N featured repositories that are not
// explicitly featured, so an explicit featured list leaves it empty.
func TestRun_PinnedCountWithoutGraphQL(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   map[string]any
		want []string
	}{
		{"unset", map[string]any{}, nil},
		{"zero", map[string]any{"plugin_repositories_pinned": 0}, nil},
		{"one", map[string]any{"plugin_repositories_pinned": 1}, []string{"octocat/gamma"}},
		{"string", map[string]any{"plugin_repositories_pinned": "3"}, []string{"octocat/gamma", "octocat/alpha", "octocat/beta"}},
		{"more than featured", map[string]any{"plugin_repositories_pinned": 6}, []string{"octocat/gamma", "octocat/alpha", "octocat/beta", "octocat/epsilon"}},
		{"explicit featured", map[string]any{"plugin_repositories_pinned": 2, "plugin_repositories_featured": "gamma, octocat/alpha"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := plugins.NewData()
			data.User = &plugins.User{Login: "octocat"}
			data.Computed.RepositoryList = octocatRepos()
			inputs := map[string]any{"plugin_repositories": true}
			maps.Copy(inputs, tc.in)
			out, err := repositories.Plugin.Run(context.Background(), &plugins.PluginContext{Inputs: inputs, Data: data})
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got := nameList(out.(*repositories.Result).Pinned); !slices.Equal(got, tc.want) {
				t.Errorf("Pinned = %v, want %v", got, tc.want)
			}
		})
	}
}

// pinnedGammaSecond pins octocat/pin1 and then octocat/gamma, the most
// starred of octocatRepos.
const pinnedGammaSecond = `{"data":{"user":{"pinnedItems":{"nodes":[
	{"__typename":"Repository","nameWithOwner":"octocat/pin1","description":null,"url":"https://github.com/octocat/pin1","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":1,"forkCount":0,"issues":{"totalCount":0},"pullRequests":{"totalCount":0},"licenseInfo":null,"primaryLanguage":null},
	{"__typename":"Repository","nameWithOwner":"octocat/gamma","description":null,"url":"https://github.com/octocat/gamma","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":200,"forkCount":10,"issues":{"totalCount":0},"pullRequests":{"totalCount":0},"licenseInfo":null,"primaryLanguage":null}
]}}}}`

// TestRun_PinnedPastCountSkippedByStarred checks a pinned repository
// past the plugin_repositories_pinned count is left out of the starred
// section, as upstream marks every fetched pinned repository shown.
func TestRun_PinnedPastCountSkippedByStarred(t *testing.T) {
	t.Parallel()
	r, _ := runWithPinnedItems(t, pinnedGammaSecond, map[string]any{
		"plugin_repositories_pinned":  1,
		"plugin_repositories_starred": 2,
	})
	if got, want := nameList(r.Pinned), []string{"octocat/pin1"}; !slices.Equal(got, want) {
		t.Errorf("Pinned = %v, want %v", got, want)
	}
	if got, want := nameList(r.Starred), []string{"octocat/alpha", "octocat/beta"}; !slices.Equal(got, want) {
		t.Errorf("Starred = %v, want %v", got, want)
	}
}

// pinnedRepoJSON is a public pinned repository node named nameWithOwner.
func pinnedRepoJSON(nameWithOwner string) string {
	return fmt.Sprintf(`{"__typename":"Repository","nameWithOwner":%q,"description":null,"url":"https://github.com/%s","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":1,"forkCount":0,"issues":{"totalCount":0},"pullRequests":{"totalCount":0},"licenseInfo":null,"primaryLanguage":null}`, nameWithOwner, nameWithOwner)
}

// TestRun_PinnedReadsRenderedUser checks the pinned section lists the
// repositories the rendered user pinned, read from user(login:), and not
// those of the token's owner.
func TestRun_PinnedReadsRenderedUser(t *testing.T) {
	t.Parallel()
	gql := mocks.NewGraphQLMux(t)
	gql.OnFunc("UserPinnedItems", func(vars map[string]any) (int, string) {
		if vars["login"] != "hubot" {
			t.Errorf("UserPinnedItems login = %v, want hubot", vars["login"])
		}
		return http.StatusOK, `{"data":{"user":{"pinnedItems":{"nodes":[` + pinnedRepoJSON("hubot/pin") + `]}}}}`
	})
	data := plugins.NewData()
	data.Computed.RepositoryList = []plugins.Repository{{NameWithOwner: "hubot/own", Stars: 1}}
	inputs := map[string]any{"user": "hubot", "plugin_repositories": true, "plugin_repositories_pinned": 6}
	pc := mocks.NewPluginContext(t, mocks.WithGraphQL(gql), mocks.WithInputs(inputs), mocks.WithData(data))
	out, err := repositories.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, want := nameList(out.(*repositories.Result).Pinned), []string{"hubot/pin"}; !slices.Equal(got, want) {
		t.Errorf("Pinned = %v, want %v", got, want)
	}
}

// TestRun_PinnedReadsOrganization checks an organization's pinned
// section is read from organization(login:), because user(login:) does
// not resolve an organization.
func TestRun_PinnedReadsOrganization(t *testing.T) {
	t.Parallel()
	gql := mocks.NewGraphQLMux(t)
	gql.OnFunc("OrganizationPinnedItems", func(vars map[string]any) (int, string) {
		if vars["login"] != "octo-org" {
			t.Errorf("OrganizationPinnedItems login = %v, want octo-org", vars["login"])
		}
		return http.StatusOK, `{"data":{"organization":{"pinnedItems":{"nodes":[` + pinnedRepoJSON("octo-org/pin") + `]}}}}`
	})
	provider := dataprovidertest.NewCountingMock()
	provider.ProfileFn = func(context.Context) (*plugins.Profile, error) {
		return &plugins.Profile{Kind: plugins.ProfileKindOrganization, Organization: &plugins.Organization{Login: "octo-org"}}, nil
	}
	provider.AllRepositoriesFn = func(context.Context) ([]plugins.Repository, error) {
		return []plugins.Repository{{NameWithOwner: "octo-org/own", Stars: 1}}, nil
	}
	inputs := map[string]any{"user": "octo-org", "plugin_repositories": true, "plugin_repositories_pinned": 6}
	pc := mocks.NewPluginContext(t, mocks.WithGraphQL(gql), mocks.WithInputs(inputs))
	pc.Provider = provider
	out, err := repositories.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got, want := nameList(out.(*repositories.Result).Pinned), []string{"octo-org/pin"}; !slices.Equal(got, want) {
		t.Errorf("Pinned = %v, want %v", got, want)
	}
	if errs := pc.Data.Errors; len(errs) != 0 {
		t.Errorf("Data.Errors = %v, want none", errs)
	}
}
