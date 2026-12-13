package repositories_test

import (
	"context"
	"errors"
	"flag"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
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

// TestRun_FeaturedDescByStars asserts default sort is by Stars desc.
func TestRun_FeaturedDescByStars(t *testing.T) {
	t.Parallel()
	r := run(t, octocatRepos(), nil)
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %+v", r)
	}
	if len(r.Featured) == 0 {
		t.Fatal("Featured empty")
	}
	// gamma 200 > alpha 100 > beta 80 > epsilon 50; fork delta dropped
	want := []string{"octocat/gamma", "octocat/alpha", "octocat/beta", "octocat/epsilon"}
	got := nameList(r.Featured)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Featured names = %v, want %v", got, want)
	}
}

// TestRun_FeaturedExplicitList exercises upstream's
// `plugin_repositories_featured` semantics: a comma-separated list of
// "owner/repo" or bare "repo" names overrides the auto-list, the output
// order follows the input order (not the sort key), and unknown repos
// are silently dropped.
// TestRun_Random checks plugin_repositories_random fills Random with
// Featured reordered by the plugin's shuffler, here one that reverses
// it, and only when set.
func TestRun_Random(t *testing.T) {
	t.Parallel()
	reverse := func(n int, swap func(i, j int)) {
		for i := 0; i < n/2; i++ {
			swap(i, n-1-i)
		}
	}
	for _, tc := range []struct {
		random any
		want   []string
	}{
		{true, []string{"octocat/epsilon", "octocat/beta", "octocat/alpha", "octocat/gamma"}},
		{"yes", []string{"octocat/epsilon", "octocat/beta", "octocat/alpha", "octocat/gamma"}},
		{false, nil},
	} {
		data := plugins.NewData()
		data.Computed.RepositoryList = octocatRepos()
		pc := &plugins.PluginContext{
			Inputs: map[string]any{"plugin_repositories": true, "plugin_repositories_random": tc.random},
			Data:   data,
		}
		out, err := repositories.NewPluginWithShuffle(reverse).Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("random=%v: Run: %v", tc.random, err)
		}
		r := out.(*repositories.Result)
		var got []string
		if r.Random != nil {
			got = nameList(r.Random)
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("random=%v: Random = %v, want %v", tc.random, got, tc.want)
		}
		if want := []string{"octocat/gamma", "octocat/alpha", "octocat/beta", "octocat/epsilon"}; !reflect.DeepEqual(nameList(r.Featured), want) {
			t.Errorf("random=%v: Featured = %v, want it unshuffled %v", tc.random, nameList(r.Featured), want)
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

// TestRun_OrderForks switches order to "forks" and verifies sort.
func TestRun_OrderForks(t *testing.T) {
	t.Parallel()
	r := run(t, octocatRepos(), map[string]any{
		"plugin_repositories_order": "forks",
	})
	want := []string{"octocat/beta", "octocat/alpha", "octocat/gamma", "octocat/epsilon"}
	got := nameList(r.Featured)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Featured (by forks) = %v, want %v", got, want)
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

// === 012 starred fetch tests =========================================

// runWithStarred is like run() but injects a *githubapi.REST built from
// MockTransport so the live fetchStarred path is exercised. Returns
// both the Result and the Data so the caller can inspect Errors.
func runWithStarred(t *testing.T, repos []plugins.Repository, login, body string, status int) (*repositories.Result, *plugins.Data) {
	t.Helper()
	return runWithStarredInputs(t, repos, login, body, status, nil)
}

// runWithStarredInputs is runWithStarred with extra inputs layered over
// the starred defaults.
func runWithStarredInputs(t *testing.T, repos []plugins.Repository, login, body string, status int, extra map[string]any) (*repositories.Result, *plugins.Data) {
	t.Helper()
	mux := githubapi.NewMockTransport()
	resp := githubapi.MockResponse{Status: status, Body: []byte(body)}
	mux.Set("GET", "/users/"+login+"/starred", resp)
	mux.Set("GET", "/users/"+login+"/starred*", resp)
	rest, err := githubapi.NewREST(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost",
		httpx.Options{Transport: mux, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	data := plugins.NewData()
	data.Computed.RepositoryList = repos
	data.User = &plugins.User{Login: login}
	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"plugin_repositories":         true,
			"plugin_repositories_starred": true,
			"plugin_repositories_limit":   4,
		},
		Data: data,
		REST: rest,
	}
	maps.Copy(pc.Inputs, extra)
	out, err := repositories.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.(*repositories.Result), data
}

const starredFixtureFourRepos = `[
	{"full_name":"sindresorhus/awesome","description":"Awesome lists","html_url":"https://github.com/sindresorhus/awesome","private":false,"fork":false,"stargazers_count":250000,"forks_count":24000,"watchers_count":250000,"language":"Markdown"},
	{"full_name":"golang/go","description":"The Go programming language","html_url":"https://github.com/golang/go","private":false,"fork":false,"stargazers_count":118000,"forks_count":17500,"watchers_count":118000,"language":"Go"},
	{"full_name":"rust-lang/rust","description":"Empowering everyone","html_url":"https://github.com/rust-lang/rust","private":false,"fork":false,"stargazers_count":92000,"forks_count":12000,"watchers_count":92000,"language":"Rust"},
	{"full_name":"torvalds/linux","description":"Linux kernel source tree","html_url":"https://github.com/torvalds/linux","private":false,"fork":false,"stargazers_count":170000,"forks_count":54000,"watchers_count":170000,"language":"C"}
]`

// TC-001: Happy path — 4 starred repos returned, distinct from Featured.
func TestRun_Starred_HappyPath(t *testing.T) {
	t.Parallel()
	r, data := runWithStarred(t, octocatRepos(), "octocat", starredFixtureFourRepos, 200)
	if len(r.Starred) != 4 {
		t.Fatalf("Starred len = %d, want 4", len(r.Starred))
	}
	wantFirst := "sindresorhus/awesome"
	if r.Starred[0].NameWithOwner != wantFirst {
		t.Errorf("Starred[0] = %q, want %q", r.Starred[0].NameWithOwner, wantFirst)
	}
	// SC-001: at least one Starred entry must not match any Featured entry.
	featured := map[string]bool{}
	for _, f := range r.Featured {
		featured[f.NameWithOwner] = true
	}
	overlap := 0
	for _, s := range r.Starred {
		if featured[s.NameWithOwner] {
			overlap++
		}
	}
	if overlap == len(r.Starred) {
		t.Errorf("all Starred entries overlap with Featured — fetch likely returned the placeholder")
	}
	if errs := data.SnapshotErrors(); len(errs) != 0 {
		t.Errorf("unexpected Data.Errors: %v", errs)
	}
}

// TC-002: Mapping correctness — private + fork + language fields land on Repository.
func TestRun_Starred_MappingCorrectness(t *testing.T) {
	t.Parallel()
	body := `[
		{"full_name":"acme/secret","description":"private one","html_url":"https://github.com/acme/secret","private":true,"fork":false,"stargazers_count":3,"forks_count":1,"watchers_count":3,"language":"Go"},
		{"full_name":"forky/clone","description":"forked","html_url":"https://github.com/forky/clone","private":false,"fork":true,"stargazers_count":10,"forks_count":0,"watchers_count":10,"language":""}
	]`
	r, _ := runWithStarredInputs(t, octocatRepos(), "octocat", body, 200, map[string]any{"repositories_private": "show"})
	if len(r.Starred) != 2 {
		t.Fatalf("Starred len = %d, want 2", len(r.Starred))
	}
	if r.Starred[0].Visibility != "private" {
		t.Errorf("Starred[0].Visibility = %q, want private", r.Starred[0].Visibility)
	}
	if r.Starred[0].Language == nil || r.Starred[0].Language.Name != "Go" {
		t.Errorf("Starred[0].Language = %+v, want {Name:Go}", r.Starred[0].Language)
	}
	if !r.Starred[1].IsFork {
		t.Errorf("Starred[1].IsFork = false, want true")
	}
	if r.Starred[1].Language != nil {
		t.Errorf("Starred[1].Language = %+v, want nil for empty language string", r.Starred[1].Language)
	}
}

// TC-003: Network failure (5xx) — Starred is nil, RetryableError recorded.
func TestRun_Starred_NetworkFailure(t *testing.T) {
	t.Parallel()
	r, data := runWithStarred(t, octocatRepos(), "octocat", `{"message":"boom"}`, 502)
	if r.Starred != nil {
		t.Errorf("Starred = %v, want nil on 5xx", r.Starred)
	}
	errs := data.SnapshotErrors()
	if len(errs) != 1 {
		t.Fatalf("Data.Errors len = %d, want 1: %v", len(errs), errs)
	}
	var rerr *xerrors.RetryableError
	if !errors.As(errs[0], &rerr) {
		t.Errorf("error not *RetryableError: %T %v", errs[0], errs[0])
	}
	// Featured must remain populated even when Starred fails (SC-003).
	if len(r.Featured) == 0 {
		t.Errorf("Featured emptied as side-effect of Starred failure")
	}
}

// TC-004: Empty user login → no HTTP call, Starred is empty slice.
func TestRun_Starred_EmptyLogin(t *testing.T) {
	t.Parallel()
	mux := githubapi.NewMockTransport()
	rest, err := githubapi.NewREST(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost",
		httpx.Options{Transport: mux, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	data := plugins.NewData()
	data.Computed.RepositoryList = octocatRepos()
	data.User = &plugins.User{Login: ""} // empty login
	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"plugin_repositories":         true,
			"plugin_repositories_starred": true,
		},
		Data: data,
		REST: rest,
	}
	out, err := repositories.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*repositories.Result)
	if r.Starred == nil || len(r.Starred) != 0 {
		t.Errorf("Starred = %v, want empty slice []", r.Starred)
	}
	if calls := mux.Calls(); len(calls) != 0 {
		t.Errorf("unexpected HTTP calls: %+v", calls)
	}
}

// TC-006: REST nil + starred enabled → fall back to placeholder (FR-006).
//
// This preserves existing M4 tests that construct a PluginContext
// without a REST client; they still expect Starred to be populated as
// a Featured copy.
func TestRun_Starred_RESTNilFallback(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.Computed.RepositoryList = octocatRepos()
	data.User = &plugins.User{Login: "octocat"}
	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"plugin_repositories":         true,
			"plugin_repositories_starred": true,
		},
		Data: data,
		// REST: nil — placeholder fallback path
	}
	out, err := repositories.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*repositories.Result)
	if len(r.Starred) == 0 {
		t.Errorf("Starred empty under REST-nil fallback; expected Featured copy")
	}
	// Featured-copy means the names overlap exactly with Featured.
	if !reflect.DeepEqual(nameList(r.Starred), nameList(r.Featured)) {
		t.Errorf("Starred should equal Featured under fallback\nStarred=%v\nFeatured=%v",
			nameList(r.Starred), nameList(r.Featured))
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

// TestRun_PrivateFeaturedAndRandom asserts a private repository from the
// account list reaches Featured and Random only when
// repositories_private is show, even when plugin_repositories_featured
// names it.
func TestRun_PrivateFeaturedAndRandom(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		inputs map[string]any
		want   bool
	}{
		{"unset", map[string]any{}, false},
		{"exclude", map[string]any{"repositories_private": "exclude"}, false},
		{"show", map[string]any{"repositories_private": "show"}, true},
		{"unset, named in featured", map[string]any{"plugin_repositories_featured": "octocat/secret, octocat/alpha"}, false},
		{"show, named in featured", map[string]any{"repositories_private": "show", "plugin_repositories_featured": "octocat/secret, octocat/alpha"}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inputs := map[string]any{"plugin_repositories_random": true}
			maps.Copy(inputs, tc.inputs)
			r := run(t, reposWithPrivate(), inputs)
			if got := slices.Contains(nameList(r.Featured), "octocat/secret"); got != tc.want {
				t.Errorf("octocat/secret in Featured = %v, want %v (Featured = %v)", got, tc.want, nameList(r.Featured))
			}
			if got := slices.Contains(nameList(r.Random), "octocat/secret"); got != tc.want {
				t.Errorf("octocat/secret in Random = %v, want %v (Random = %v)", got, tc.want, nameList(r.Random))
			}
			if !slices.Contains(nameList(r.Featured), "octocat/alpha") {
				t.Errorf("Featured = %v, want the public octocat/alpha kept", nameList(r.Featured))
			}
		})
	}
}

const pinnedWithPrivate = `{"data":{"viewer":{"pinnedItems":{"totalCount":2,"nodes":[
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
			gql.OnBody("ViewerPinnedItems", http.StatusOK, pinnedWithPrivate)
			data := plugins.NewData()
			data.Computed.RepositoryList = octocatRepos()
			inputs := map[string]any{"user": "octocat", "plugin_repositories": true, "plugin_repositories_pinned": true}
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

// TestRun_PrivateStarred asserts a private starred repository is listed
// only when repositories_private is show.
func TestRun_PrivateStarred(t *testing.T) {
	t.Parallel()
	body := `[
		{"full_name":"acme/secret","html_url":"https://github.com/acme/secret","private":true,"stargazers_count":3},
		{"full_name":"golang/go","html_url":"https://github.com/golang/go","private":false,"stargazers_count":118000}
	]`
	for _, tc := range []struct {
		mode string
		want []string
	}{
		{"", []string{"golang/go"}},
		{"exclude", []string{"golang/go"}},
		{"show", []string{"acme/secret", "golang/go"}},
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			t.Parallel()
			r, _ := runWithStarredInputs(t, octocatRepos(), "octocat", body, http.StatusOK, map[string]any{"repositories_private": tc.mode})
			if got := nameList(r.Starred); !slices.Equal(got, tc.want) {
				t.Errorf("Starred = %v, want %v", got, tc.want)
			}
		})
	}
}
