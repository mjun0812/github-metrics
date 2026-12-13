package people_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/people"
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

type fixedMux struct {
	mu   sync.Mutex
	body string
}

func (f *fixedMux) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	body := f.body
	f.mu.Unlock()
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

// capturingMux records the GraphQL request variables of the last call
// so tests can assert the `first` / `size` arguments sent upstream.
type capturingMux struct {
	mu    sync.Mutex
	body  string
	vars  map[string]any
	count int
}

func (c *capturingMux) RoundTrip(req *http.Request) (*http.Response, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.count++
	if req.Body != nil {
		raw, _ := io.ReadAll(req.Body)
		var payload struct {
			Variables map[string]any `json:"variables"`
		}
		_ = json.Unmarshal(raw, &payload)
		c.vars = payload.Variables
	}
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(c.body)),
		Request:    req,
	}, nil
}

func (c *capturingMux) lastVariables() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.vars
}

func newGQL(t *testing.T, body string) *githubapi.GraphQL {
	t.Helper()
	gql, err := githubapi.NewGraphQL(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost/graphql",
		httpx.Options{Transport: &fixedMux{body: body}, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return gql
}

const followersBody = `{"data":{"user":{
	"followers":{"totalCount":2,"nodes":[
		{"login":"alice","name":"Alice","avatarUrl":"a"},
		{"login":"bob","name":null,"avatarUrl":"b"}
	]},
	"following":{"totalCount":1,"nodes":[
		{"login":"carol","name":"Carol","avatarUrl":"c"}
	]}
}}}`

func TestRun_DefaultTypes(t *testing.T) {
	t.Parallel()
	pc := &plugins.PluginContext{
		Data:     plugins.NewData(),
		Inputs:   map[string]any{"user": "octocat", "plugin_people": true},
		GraphQL:  newGQL(t, followersBody),
		Provider: dataprovidertest.NewCountingMock(),
	}
	out, _ := people.Plugin.Run(context.Background(), pc)
	r := out.(*people.Result)
	if len(r.Types["followers"]) != 2 {
		t.Errorf("followers len = %d, want 2", len(r.Types["followers"]))
	}
	if len(r.Types["following"]) != 1 {
		t.Errorf("following len = %d, want 1", len(r.Types["following"]))
	}
}

// TestRun_Shuffle checks plugin_people_shuffle reorders each list with
// the plugin's shuffler, here one that reverses it, and only when set.
func TestRun_Shuffle(t *testing.T) {
	t.Parallel()
	reverse := func(n int, swap func(i, j int)) {
		for i := 0; i < n/2; i++ {
			swap(i, n-1-i)
		}
	}
	for _, tc := range []struct {
		shuffle any
		want    []string
	}{
		{true, []string{"bob", "alice"}},
		{"yes", []string{"bob", "alice"}},
		{false, []string{"alice", "bob"}},
		{nil, []string{"alice", "bob"}},
	} {
		pc := &plugins.PluginContext{
			Data:     plugins.NewData(),
			Inputs:   map[string]any{"user": "octocat", "plugin_people": true, "plugin_people_shuffle": tc.shuffle},
			GraphQL:  newGQL(t, followersBody),
			Provider: dataprovidertest.NewCountingMock(),
		}
		out, err := people.NewPluginWithShuffle(reverse).Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("shuffle=%v: Run: %v", tc.shuffle, err)
		}
		got := []string{loginAt(out, "followers", 0), loginAt(out, "followers", 1)}
		if got[0] != tc.want[0] || got[1] != tc.want[1] {
			t.Errorf("shuffle=%v: followers = %v, want %v", tc.shuffle, got, tc.want)
		}
	}
}

// TestRun_ProfileErrorRunsAsUser checks a failed profile lookup leaves
// the login treated as a user, so followers and following still come
// from their own query instead of the section failing.
func TestRun_ProfileErrorRunsAsUser(t *testing.T) {
	t.Parallel()
	provider := dataprovidertest.NewCountingMock()
	provider.ProfileFn = func(context.Context) (*plugins.Profile, error) { return nil, errors.New("502 Bad Gateway") }
	provider.UserFn = func(context.Context) (*plugins.User, error) { return nil, errors.New("502 Bad Gateway") }
	pc := &plugins.PluginContext{
		Data:     plugins.NewData(),
		Inputs:   map[string]any{"user": "octocat", "plugin_people": true},
		GraphQL:  newGQL(t, followersBody),
		Provider: provider,
	}
	out, err := people.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*people.Result)
	if len(r.Types["followers"]) != 2 || len(r.Types["following"]) != 1 {
		t.Errorf("followers/following = %d/%d, want 2/1", len(r.Types["followers"]), len(r.Types["following"]))
	}
}

// TestRun_GraphQLSizeAndLimit asserts the GraphQL `first` / `size`
// arguments sent upstream. The defaults follow the upstream metadata.yml
// (plugin_people_size: 28, plugin_people_limit: 24). GitHub rejects a
// connection `first` over 100, so a larger limit, or 0 (no limit), is
// fetched in pages of 100.
func TestRun_GraphQLSizeAndLimit(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		inputs    map[string]any
		wantFirst float64
		wantSize  float64
	}{
		{"defaults", map[string]any{}, 24, 28},
		{"limit clamped to 100", map[string]any{"plugin_people_limit": 150}, 100, 28},
		{"no limit", map[string]any{"plugin_people_limit": 0}, 100, 28},
		{"negative limit as 0", map[string]any{"plugin_people_limit": -1}, 100, 28},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cap := &capturingMux{body: followersBody}
			gql, err := githubapi.NewGraphQL(
				config.NewToken("MOCKED_TOKEN"),
				"http://mock.localhost/graphql",
				httpx.Options{Transport: cap, DisableRetries: true},
			)
			if err != nil {
				t.Fatalf("NewGraphQL: %v", err)
			}
			inputs := map[string]any{"user": "octocat", "plugin_people": true}
			for k, v := range tc.inputs {
				inputs[k] = v
			}
			pc := &plugins.PluginContext{Data: plugins.NewData(), Inputs: inputs, GraphQL: gql, Provider: dataprovidertest.NewCountingMock()}
			if _, err := people.Plugin.Run(context.Background(), pc); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got := cap.lastVariables()["first"]; got != tc.wantFirst {
				t.Errorf("GraphQL first = %v, want %v", got, tc.wantFirst)
			}
			if got := cap.lastVariables()["size"]; got != tc.wantSize {
				t.Errorf("GraphQL size = %v, want %v", got, tc.wantSize)
			}
		})
	}
}

// pagingMux serves followers in two pages and following in one, keyed
// by each connection's cursor, and records every request's variables.
type pagingMux struct {
	mu   sync.Mutex
	vars []map[string]any
}

func (p *pagingMux) RoundTrip(req *http.Request) (*http.Response, error) {
	raw, _ := io.ReadAll(req.Body)
	var payload struct {
		Variables map[string]any `json:"variables"`
	}
	_ = json.Unmarshal(raw, &payload)
	variables := payload.Variables
	p.mu.Lock()
	p.vars = append(p.vars, variables)
	p.mu.Unlock()
	user := map[string]any{}
	if variables["followers"] == true {
		if variables["followersAfter"] == nil {
			user["followers"] = json.RawMessage(`{"totalCount":3,"pageInfo":{"hasNextPage":true,"endCursor":"f1"},"nodes":[{"login":"a"},{"login":"b"}]}`)
		} else {
			user["followers"] = json.RawMessage(`{"totalCount":3,"pageInfo":{"hasNextPage":false,"endCursor":"f2"},"nodes":[{"login":"c"}]}`)
		}
	}
	if variables["following"] == true {
		user["following"] = json.RawMessage(`{"totalCount":1,"pageInfo":{"hasNextPage":false,"endCursor":"g1"},"nodes":[{"login":"x"}]}`)
	}
	body, _ := json.Marshal(map[string]any{"data": map[string]any{"user": user}})
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(bytes.NewReader(body)), Request: req}, nil
}

// TestRun_PagesUserPeople — as upstream, followers and following are
// paged until each has plugin_people_limit people, and 0 fetches all.
func TestRun_PagesUserPeople(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		limit, followers, requests int
	}{
		{0, 3, 2},
		{3, 3, 2},
		{2, 2, 1},
	} {
		mux := &pagingMux{}
		gql, err := githubapi.NewGraphQL(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost/graphql",
			httpx.Options{Transport: mux, DisableRetries: true})
		if err != nil {
			t.Fatal(err)
		}
		pc := &plugins.PluginContext{Data: plugins.NewData(), GraphQL: gql, Inputs: map[string]any{
			"user": "octocat", "plugin_people": true, "plugin_people_limit": tc.limit,
		}}
		out, err := people.Plugin.Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("limit %d: Run: %v", tc.limit, err)
		}
		r := out.(*people.Result)
		if len(r.Types["followers"]) != tc.followers || len(r.Types["following"]) != 1 || r.Counts["followers"] != 3 {
			t.Errorf("limit %d: followers %d, following %d, count %d; want %d, 1, 3",
				tc.limit, len(r.Types["followers"]), len(r.Types["following"]), r.Counts["followers"], tc.followers)
		}
		if len(mux.vars) != tc.requests {
			t.Fatalf("limit %d: %d requests, want %d", tc.limit, len(mux.vars), tc.requests)
		}
		if tc.requests == 2 && (mux.vars[1]["following"] != false || mux.vars[1]["followersAfter"] != "f1") {
			t.Errorf("limit %d: second request %v, want only followers after f1", tc.limit, mux.vars[1])
		}
	}
}

// vanishingMux serves a first page of three followers and one
// following with another following page, and a null user after it.
type vanishingMux struct{}

func (vanishingMux) RoundTrip(req *http.Request) (*http.Response, error) {
	raw, _ := io.ReadAll(req.Body)
	var payload struct {
		Variables map[string]any `json:"variables"`
	}
	_ = json.Unmarshal(raw, &payload)
	body := `{"data":{"user":null}}`
	if payload.Variables["followingAfter"] == nil {
		body = `{"data":{"user":{` +
			`"followers":{"totalCount":3,"pageInfo":{"hasNextPage":true,"endCursor":"f1"},"nodes":[{"login":"a"},{"login":"b"},{"login":"c"}]},` +
			`"following":{"totalCount":2,"pageInfo":{"hasNextPage":true,"endCursor":"g1"},"nodes":[{"login":"x"}]}}}}`
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	return &http.Response{StatusCode: http.StatusOK, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
}

// TestRun_UserPeopleLimitAfterNullUser: a null user on a later page
// still leaves each list cut to plugin_people_limit.
func TestRun_UserPeopleLimitAfterNullUser(t *testing.T) {
	t.Parallel()
	gql, err := githubapi.NewGraphQL(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost/graphql",
		httpx.Options{Transport: vanishingMux{}, DisableRetries: true})
	if err != nil {
		t.Fatal(err)
	}
	pc := &plugins.PluginContext{Data: plugins.NewData(), GraphQL: gql, Inputs: map[string]any{
		"user": "octocat", "plugin_people": true, "plugin_people_limit": 2,
	}}
	out, err := people.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*people.Result)
	if len(r.Types["followers"]) != 2 || len(r.Types["following"]) != 1 {
		t.Errorf("followers %d, following %d; want 2, 1", len(r.Types["followers"]), len(r.Types["following"]))
	}
}

// TestRun_SizeInput verifies plugin_people_size is honored. The action
// clamps it to its metadata.yml range (TestAssembleInputs_ClampsNumberInputs).
func TestRun_SizeInput(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		in   any
		want int
	}{
		{"honored", 40, 40},
		{"string parsed", "32", 32},
		{"unset uses the default", nil, 28},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pc := &plugins.PluginContext{
				Data:     plugins.NewData(),
				Inputs:   map[string]any{"user": "octocat", "plugin_people": true, "plugin_people_size": tc.in},
				GraphQL:  newGQL(t, followersBody),
				Provider: dataprovidertest.NewCountingMock(),
			}
			out, _ := people.Plugin.Run(context.Background(), pc)
			r := out.(*people.Result)
			if r.Size != tc.want {
				t.Errorf("Size = %d, want %d", r.Size, tc.want)
			}
		})
	}
}

// TestPartial_HonorsResultSize confirms the avatar <img> width/height
// attributes follow Result.Size rather than a hardcoded value.
func TestPartial_HonorsResultSize(t *testing.T) {
	t.Parallel()
	r := &people.Result{
		Size: 28,
		Types: map[string][]people.Person{
			"followers": {{Login: "alice", Name: "Alice", AvatarURL: "a"}},
		},
		Order: []string{"followers"},
	}
	data := plugins.NewData()
	data.SetPlugin(people.Name, r)
	got, _, err := people.Partial(context.Background(), &templates.PartialContext{Data: data})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	if !strings.Contains(got, `width="28" height="28"`) {
		t.Errorf("partial avatar should be 28x28; got:\n%s", got)
	}
	if strings.Contains(got, `width="64"`) {
		t.Errorf("partial must not hardcode 64px; got:\n%s", got)
	}
}

// TestRun_UnknownAndRepoOnlyTypes verifies that unknown types are dropped
// and that repo-only types in user mode yield an empty slot.
func TestRun_UnknownAndRepoOnlyTypes(t *testing.T) {
	t.Parallel()
	pc := &plugins.PluginContext{
		Data:     plugins.NewData(),
		Inputs:   map[string]any{"user": "octocat", "plugin_people": true, "plugin_people_types": "followers,bogus,contributors"},
		GraphQL:  newGQL(t, followersBody),
		Provider: dataprovidertest.NewCountingMock(),
	}
	out, _ := people.Plugin.Run(context.Background(), pc)
	r := out.(*people.Result)
	if _, ok := r.Types["bogus"]; ok {
		t.Errorf("unknown type should not appear in Types")
	}
	if _, ok := r.Types["contributors"]; ok {
		t.Errorf("repository-only type should not appear for a user; got %+v", r.Types)
	}
}

func TestRun_RepositoryTypesFetchREST(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/hello-world/contributors", http.StatusOK, `[
		{"login":"alice","avatar_url":"https://avatars.example/alice.png"},
		{"login":"bob","avatar_url":"https://avatars.example/bob.png"}
	]`)
	rest.OnBody("/repos/octocat/hello-world/stargazers", http.StatusOK, `[
		{"login":"carol","avatar_url":"https://avatars.example/carol.png"}
	]`)
	rest.OnBody("/repos/octocat/hello-world/subscribers", http.StatusOK, `[
		{"login":"dave","avatar_url":"https://avatars.example/dave.png"}
	]`)
	d := plugins.NewData()
	d.SetRepo(&plugins.Repo{
		Owner:        "octocat",
		Name:         "hello-world",
		Contributors: 42,
		Stargazers:   100,
		Watchers:     77,
	})
	pc := mocks.NewPluginContext(
		t,
		mocks.WithREST(rest),
		mocks.WithData(d),
		mocks.WithInputs(map[string]any{
			"plugin_people":       true,
			"plugin_people_types": "contributors,stargazers,watchers",
		}),
	)

	out, err := people.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*people.Result)
	if r.Mode != plugins.ModeRepo {
		t.Errorf("Mode = %q, want %q", r.Mode, plugins.ModeRepo)
	}
	for typ, want := range map[string]string{
		"contributors": "alice",
		"stargazers":   "carol",
		"watchers":     "dave",
	} {
		if got := loginAt(r, typ, 0); got != want {
			t.Errorf("%s[0].Login = %q, want %q (all=%+v)", typ, got, want, r.Types[typ])
		}
	}
	for typ, want := range map[string]int{
		"contributors": 42,
		"stargazers":   100,
		"watchers":     77,
	} {
		if got := r.Counts[typ]; got != want {
			t.Errorf("Counts[%s] = %d, want %d", typ, got, want)
		}
	}
	for _, path := range []string{
		"/repos/octocat/hello-world/contributors",
		"/repos/octocat/hello-world/stargazers",
		"/repos/octocat/hello-world/subscribers",
	} {
		if got := rest.Calls(path); got != 1 {
			t.Errorf("REST calls %s = %d, want 1", path, got)
		}
	}
}

// TestRun_RepositoryPeopleFollowsPagination pins the #743 fix: repo-mode
// REST fetches must follow the Link rel="next" header until the limit is
// met, so plugin_people_limit above 100 is honored across pages.
func TestRun_RepositoryPeopleFollowsPagination(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnFunc("/repos/octocat/hello-world/stargazers", func(req *http.Request) (int, string, http.Header) {
		if req.URL.Query().Get("page") == "2" {
			return http.StatusOK, `[{"login":"carol","avatar_url":"c"}]`, nil
		}
		h := http.Header{"Link": []string{
			`<https://api.github.com/repos/octocat/hello-world/stargazers?per_page=100&page=2>; rel="next"`,
		}}
		return http.StatusOK, `[{"login":"alice","avatar_url":"a"},{"login":"bob","avatar_url":"b"}]`, h
	})
	d := plugins.NewData()
	d.SetRepo(&plugins.Repo{Owner: "octocat", Name: "hello-world", Stargazers: 3})
	pc := mocks.NewPluginContext(
		t,
		mocks.WithREST(rest),
		mocks.WithData(d),
		mocks.WithInputs(map[string]any{
			"plugin_people":       true,
			"plugin_people_types": "stargazers",
			"plugin_people_limit": 150,
		}),
	)

	out, err := people.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*people.Result)
	if got := rest.Calls("/repos/octocat/hello-world/stargazers"); got != 2 {
		t.Fatalf("stargazers calls = %d, want 2 (page 1 + page 2)", got)
	}
	if got := len(r.Types["stargazers"]); got != 3 {
		t.Fatalf("stargazers len = %d, want 3 (both pages merged): %+v", got, r.Types["stargazers"])
	}
	// Natural exhaustion (no next Link) is not a degraded state: no
	// truncation error may be recorded.
	if errs := pc.Data.SnapshotErrors(); len(errs) != 0 {
		t.Errorf("SnapshotErrors = %v, want none for a fully-walked list", errs)
	}
}

// TestRun_RepositoryPeopleCapsPages pins the #743 defensive cap: an
// endpoint that always advertises a next page must not loop forever —
// the fetch stops at peopleMaxPages requests.
func TestRun_RepositoryPeopleCapsPages(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnFunc("/repos/octocat/hello-world/stargazers", func(_ *http.Request) (int, string, http.Header) {
		h := http.Header{"Link": []string{
			`<https://api.github.com/repos/octocat/hello-world/stargazers?per_page=100&page=999>; rel="next"`,
		}}
		return http.StatusOK, `[{"login":"alice","avatar_url":"a"}]`, h
	})
	d := plugins.NewData()
	d.SetRepo(&plugins.Repo{Owner: "octocat", Name: "hello-world", Stargazers: 9999})
	pc := mocks.NewPluginContext(
		t,
		mocks.WithREST(rest),
		mocks.WithData(d),
		mocks.WithInputs(map[string]any{
			"plugin_people":       true,
			"plugin_people_types": "stargazers",
			"plugin_people_limit": 5000,
		}),
	)

	if _, err := people.Plugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := rest.Calls("/repos/octocat/hello-world/stargazers"); got != people.PeopleMaxPages {
		t.Fatalf("stargazers calls = %d, want %d (page cap)", got, people.PeopleMaxPages)
	}
	// The cap-hit truncation must not be silent: one aggregated
	// AppendError surfaces the degraded state (traffic/activity
	// precedent).
	errs := pc.Data.SnapshotErrors()
	if len(errs) != 1 {
		t.Fatalf("SnapshotErrors len = %d, want 1; errors: %v", len(errs), errs)
	}
	if !strings.Contains(errs[0].Error(), "page cap reached") {
		t.Errorf("error message should mention page cap; got %q", errs[0].Error())
	}
}

func TestRun_NilGraphQL_Skipped(t *testing.T) {
	t.Parallel()
	pc := &plugins.PluginContext{Data: plugins.NewData(), Inputs: map[string]any{"user": "octocat", "plugin_people": true}, Provider: dataprovidertest.NewCountingMock()}
	out, _ := people.Plugin.Run(context.Background(), pc)
	r := out.(*people.Result)
	if !r.Skipped {
		t.Errorf("nil GraphQL should yield Skipped")
	}
}

// TestPartial_RepositoryGolden renders the repository-context people
// partial (contributors / stargazers / watchers) and compares it
// against the golden SVG fragment. The DOM structure mirrors upstream
// docs/original_examples/metrics.plugin.people.repository.svg
// (per-type <section> with <h2 class="field"> header + avatar list);
// concrete avatar URLs / counts differ from upstream by design.
func TestPartial_RepositoryGolden(t *testing.T) {
	r := &people.Result{
		Mode: plugins.ModeRepo,
		Types: map[string][]people.Person{
			"contributors": {
				{Login: "alice", Name: "Alice", AvatarURL: "https://avatars.example/alice.png"},
				{Login: "bob", Name: "Bob", AvatarURL: "https://avatars.example/bob.png"},
			},
			"stargazers": {
				{Login: "carol", Name: "Carol", AvatarURL: "https://avatars.example/carol.png"},
			},
			"watchers": {
				{Login: "dave", Name: "Dave", AvatarURL: "https://avatars.example/dave.png"},
			},
		},
		Order: []string{"contributors", "stargazers", "watchers"},
	}
	data := plugins.NewData()
	data.SetRepo(&plugins.Repo{Owner: "octocat", Name: "hello-world"})
	data.SetPlugin(people.Name, r)
	pc := &templates.PartialContext{Data: data}

	got, _, err := people.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}

	gp := filepath.Join(repoRoot(t), "tests", "golden", "classic", "m4", "people_repository.svg")
	if *updateGolden {
		if werr := os.MkdirAll(filepath.Dir(gp), 0o755); werr != nil {
			t.Fatalf("MkdirAll: %v", werr)
		}
		if werr := os.WriteFile(gp, []byte(got), 0o644); werr != nil {
			t.Fatalf("WriteFile: %v", werr)
		}
		return
	}
	want, err := os.ReadFile(gp)
	if err != nil {
		t.Fatalf("ReadFile %s: %v (run with -update)", gp, err)
	}
	if string(want) != got {
		t.Fatalf("golden mismatch\nwant:\n%s\n\ngot:\n%s", string(want), got)
	}
}

// TestPartial_HeadingPrefersCountsOverFetchedLen pins #470/#517: the
// per-type section header must show the true total (Result.Counts[type],
// e.g. GraphQL followers.totalCount) rather than the fetched-and-clipped
// slice length. The regression class is reverting to a len(list)-based
// heading once the avatar list is capped below the real count.
func TestPartial_HeadingPrefersCountsOverFetchedLen(t *testing.T) {
	t.Parallel()
	r := &people.Result{
		Counts: map[string]int{"contributors": 42},
		Types: map[string][]people.Person{
			"contributors": {
				{Login: "alice", AvatarURL: "https://avatars.example/alice.png"},
				{Login: "bob", AvatarURL: "https://avatars.example/bob.png"},
			},
		},
		Order: []string{"contributors"},
	}
	data := plugins.NewData()
	data.SetPlugin(people.Name, r)
	got, _, err := people.Partial(context.Background(), &templates.PartialContext{Data: data})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	if !strings.Contains(got, ">42 contributors</text>") {
		t.Fatalf("heading must show true total '42 contributors'; got:\n%s", got)
	}
	if strings.Contains(got, ">2 contributors</text>") {
		t.Fatalf("heading must not fall back to fetched len '2 contributors'; got:\n%s", got)
	}
}

func loginAt(out any, typ string, idx int) string {
	r, ok := out.(*people.Result)
	if !ok || r == nil {
		return ""
	}
	list := r.Types[typ]
	if idx >= len(list) {
		return ""
	}
	return list[idx].Login
}

// TestRun_OrganizationMembers verifies the members type lists an
// organization's members from GraphQL membersWithRole, with the heading
// count taken from totalCount.
func TestRun_OrganizationMembers(t *testing.T) {
	t.Parallel()
	mux := mocks.NewGraphQLMux(t)
	var vars map[string]any
	mux.OnFunc("OrganizationMembers", func(variables map[string]any) (int, string) {
		vars = variables
		return http.StatusOK, `{"data":{"organization":{"membersWithRole":{"totalCount":5,"pageInfo":{"hasNextPage":true,"endCursor":"c"},"nodes":[
			{"login":"alice","name":"Alice","avatarUrl":"https://avatars.example/alice"},
			{"login":"bob","name":null,"avatarUrl":"https://avatars.example/bob"}]}}}}`
	})
	pc := mocks.NewPluginContext(t,
		mocks.WithGraphQL(mux),
		mocks.WithInputs(map[string]any{
			"user":                "octo-org",
			"plugin_people":       true,
			"plugin_people_types": "members",
			"plugin_people_limit": 2,
		}),
	)
	pc.Provider = orgProvider()

	out, err := people.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := out.(*people.Result)
	if vars["login"] != "octo-org" || vars["first"] != float64(2) {
		t.Errorf("OrganizationMembers vars = %v, want login=octo-org first=2", vars)
	}
	members := result.Types["members"]
	if len(members) != 2 || members[0].Login != "alice" || members[0].Name != "Alice" || members[1].Login != "bob" {
		t.Errorf("members = %+v, want alice, bob", members)
	}
	if result.Counts["members"] != 5 {
		t.Errorf("Counts[members] = %d, want 5", result.Counts["members"])
	}
}

// TestRun_OrganizationMembersPaged verifies members are paged until the
// limit is met, and through every page when the limit is 0.
func TestRun_OrganizationMembersPaged(t *testing.T) {
	t.Parallel()
	pages := map[string]string{
		"":   `{"data":{"organization":{"membersWithRole":{"totalCount":3,"pageInfo":{"hasNextPage":true,"endCursor":"p2"},"nodes":[{"login":"alice"},{"login":"bob"}]}}}}`,
		"p2": `{"data":{"organization":{"membersWithRole":{"totalCount":3,"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[{"login":"carol"}]}}}}`,
	}
	for _, tc := range []struct {
		name  string
		limit int
		want  []string
	}{
		{"zero fetches everyone", 0, []string{"alice", "bob", "carol"}},
		{"limit past the first page", 3, []string{"alice", "bob", "carol"}},
		{"limit within the first page", 1, []string{"alice"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mux := mocks.NewGraphQLMux(t)
			mux.OnFunc("OrganizationMembers", func(variables map[string]any) (int, string) {
				after, _ := variables["after"].(string)
				return http.StatusOK, pages[after]
			})
			pc := mocks.NewPluginContext(t,
				mocks.WithGraphQL(mux),
				mocks.WithInputs(map[string]any{
					"user":                "octo-org",
					"plugin_people":       true,
					"plugin_people_types": "members",
					"plugin_people_limit": tc.limit,
				}),
			)
			pc.Provider = orgProvider()
			out, err := people.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			members := out.(*people.Result).Types["members"]
			got := make([]string, 0, len(members))
			for _, member := range members {
				got = append(got, member.Login)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("members = %v, want %v", got, tc.want)
			}
		})
	}
}

// pagesMux serves followers, following and organization members in
// pages of 100 whose connection reports 5000 people in total. The lists
// end on lastPage, or never when lastPage is 0. It records every
// request's query and variables, and refuses requests past twice the
// page cap.
type pagesMux struct {
	mu       sync.Mutex
	lastPage int
	queries  []string
	vars     []map[string]any
}

func (mux *pagesMux) RoundTrip(req *http.Request) (*http.Response, error) {
	raw, _ := io.ReadAll(req.Body)
	var payload struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	_ = json.Unmarshal(raw, &payload)
	mux.mu.Lock()
	mux.queries = append(mux.queries, payload.Query)
	mux.vars = append(mux.vars, payload.Variables)
	requests := len(mux.vars)
	mux.mu.Unlock()
	// Fail a fetch that ignores the page cap instead of hanging the test.
	if requests > 2*people.PeopleMaxPages {
		return nil, errors.New("pagesMux: more than twice the page cap requested")
	}

	// The cursor "p<N>" names the page it follows.
	connection := func(after any) string {
		page := 1
		if cursor, ok := after.(string); ok {
			previous, _ := strconv.Atoi(strings.TrimPrefix(cursor, "p"))
			page = previous + 1
		}
		nodes := make([]string, 100)
		for i := range nodes {
			nodes[i] = fmt.Sprintf(`{"login":"u%d-%d"}`, page, i)
		}
		hasNextPage := mux.lastPage == 0 || page < mux.lastPage
		return fmt.Sprintf(`{"totalCount":5000,"pageInfo":{"hasNextPage":%t,"endCursor":"p%d"},"nodes":[%s]}`,
			hasNextPage, page, strings.Join(nodes, ","))
	}
	variables := payload.Variables
	data := `{"organization":{"membersWithRole":` + connection(variables["after"]) + `}}`
	if _, isUser := variables["followers"]; isUser {
		fields := []string{}
		if variables["followers"] == true {
			fields = append(fields, `"followers":`+connection(variables["followersAfter"]))
		}
		if variables["following"] == true {
			fields = append(fields, `"following":`+connection(variables["followingAfter"]))
		}
		data = `{"user":{` + strings.Join(fields, ",") + `}}`
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     header,
		Body:       io.NopCloser(strings.NewReader(`{"data":` + data + `}`)),
		Request:    req,
	}, nil
}

func newPagesGQL(t *testing.T, mux *pagesMux) *githubapi.GraphQL {
	t.Helper()
	gql, err := githubapi.NewGraphQL(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost/graphql",
		httpx.Options{Transport: mux, DisableRetries: true})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return gql
}

// TestRun_ZeroLimitStopsAtPageCap verifies a limit of 0 stops each
// list at peopleMaxPages pages of 100 people and records the cut, while
// the header total stays the real count. A list that ends on the cap
// page was fully read, and a positive limit is not capped.
func TestRun_ZeroLimitStopsAtPageCap(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		types        []string
		limit        int
		lastPage     int
		wantPeople   int
		wantRequests int
		wantErrors   int
	}{
		{"followers and following", []string{"followers", "following"}, 0, 0, 1000, people.PeopleMaxPages, 2},
		{"members", []string{"members"}, 0, 0, 1000, people.PeopleMaxPages, 1},
		{"followers and following end on the cap page", []string{"followers", "following"}, 0, people.PeopleMaxPages, 1000, people.PeopleMaxPages, 0},
		{"members end on the cap page", []string{"members"}, 0, people.PeopleMaxPages, 1000, people.PeopleMaxPages, 0},
		{"followers and following under the cap", []string{"followers", "following"}, 0, 3, 300, 3, 0},
		{"members under the cap", []string{"members"}, 0, 3, 300, 3, 0},
		{"positive limit past the cap for followers and following", []string{"followers", "following"}, 1100, 0, 1100, 11, 0},
		{"positive limit past the cap for members", []string{"members"}, 1100, 0, 1100, 11, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mux := &pagesMux{lastPage: tc.lastPage}
			pc := &plugins.PluginContext{
				Data:     plugins.NewData(),
				GraphQL:  newPagesGQL(t, mux),
				Provider: dataprovidertest.NewCountingMock(),
				Inputs: map[string]any{
					"user":                "octo-org",
					"plugin_people":       true,
					"plugin_people_types": strings.Join(tc.types, ","),
					"plugin_people_limit": tc.limit,
				},
			}
			if slices.Contains(tc.types, "members") {
				pc.Provider = orgProvider()
			}
			out, err := people.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			result := out.(*people.Result)
			for _, typ := range tc.types {
				if got := len(result.Types[typ]); got != tc.wantPeople {
					t.Errorf("%s: %d people, want %d", typ, got, tc.wantPeople)
				}
				if got := result.Counts[typ]; got != 5000 {
					t.Errorf("%s: header total %d, want the real 5000", typ, got)
				}
			}
			if got := len(mux.vars); got != tc.wantRequests {
				t.Errorf("%d requests, want %d", got, tc.wantRequests)
			}
			errs := pc.Data.SnapshotErrors()
			if len(errs) != tc.wantErrors {
				t.Fatalf("SnapshotErrors = %v, want %d", errs, tc.wantErrors)
			}
			for i, err := range errs {
				if !strings.Contains(err.Error(), tc.types[i]) || !strings.Contains(err.Error(), "page cap reached") {
					t.Errorf("error %q should name %s and the page cap", err, tc.types[i])
				}
			}
		})
	}
}

// TestRun_MembersAvatarSize verifies the members query bounds the
// avatar resolution with plugin_people_size, as the followers query does.
func TestRun_MembersAvatarSize(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		inputs map[string]any
		want   float64
	}{
		{"default size", map[string]any{}, 28},
		{"configured size", map[string]any{"plugin_people_size": 40}, 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mux := &pagesMux{lastPage: 1}
			inputs := map[string]any{"user": "octo-org", "plugin_people": true, "plugin_people_types": "members"}
			for key, value := range tc.inputs {
				inputs[key] = value
			}
			pc := &plugins.PluginContext{
				Data:     plugins.NewData(),
				GraphQL:  newPagesGQL(t, mux),
				Provider: orgProvider(),
				Inputs:   inputs,
			}
			if _, err := people.Plugin.Run(context.Background(), pc); err != nil {
				t.Fatalf("Run: %v", err)
			}
			if len(mux.vars) != 1 {
				t.Fatalf("%d requests, want 1", len(mux.vars))
			}
			if got := mux.vars[0]["size"]; got != tc.want {
				t.Errorf("OrganizationMembers size = %v, want %v", got, tc.want)
			}
			if !strings.Contains(mux.queries[0], "avatarUrl(size: $size)") {
				t.Errorf("query does not size the avatar: %s", mux.queries[0])
			}
		})
	}
}

// TestRun_MembersSkippedForUsers verifies a user account requesting the
// members type gets neither an organization query nor a section.
func TestRun_MembersSkippedForUsers(t *testing.T) {
	t.Parallel()
	mux := mocks.NewGraphQLMux(t)
	pc := mocks.NewPluginContext(t,
		mocks.WithGraphQL(mux),
		mocks.WithInputs(map[string]any{
			"user":                "octocat",
			"plugin_people":       true,
			"plugin_people_types": "members",
		}),
	)
	pc.Provider = dataprovidertest.NewCountingMock()

	out, err := people.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := out.(*people.Result)
	if calls := mux.Calls("OrganizationMembers"); calls != 0 {
		t.Errorf("OrganizationMembers called %d times for a user, want 0", calls)
	}
	if _, ok := result.Types["members"]; ok {
		t.Errorf("Types = %+v, want no members section", result.Types)
	}
}

// TestRun_OrganizationMembersWithoutGraphQL verifies members are skipped,
// not fetched through a nil client, when no GraphQL client is wired.
func TestRun_OrganizationMembersWithoutGraphQL(t *testing.T) {
	t.Parallel()
	pc := mocks.NewPluginContext(t, mocks.WithInputs(map[string]any{
		"user":                "octo-org",
		"plugin_people":       true,
		"plugin_people_types": "members",
	}))
	pc.Provider = orgProvider()

	out, err := people.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result := out.(*people.Result); !result.Skipped || result.SkippedReason != "GraphQL client unavailable" {
		t.Errorf("Result = %+v, want skipped as GraphQL client unavailable", result)
	}
}

// orgProvider returns a Provider whose profile resolves to an organization.
func orgProvider() *dataprovidertest.CountingMock {
	mock := dataprovidertest.NewCountingMock()
	mock.ProfileFn = func(context.Context) (*plugins.Profile, error) {
		return &plugins.Profile{
			Kind:         plugins.ProfileKindOrganization,
			Organization: &plugins.Organization{Login: "octo-org"},
		}, nil
	}
	return mock
}

// TestRun_ProfileErrorSkipsMembers verifies a failed account-kind lookup
// treats the login as a user, so the organization-only members query is
// not sent.
func TestRun_ProfileErrorSkipsMembers(t *testing.T) {
	t.Parallel()
	mux := mocks.NewGraphQLMux(t)
	mock := dataprovidertest.NewCountingMock()
	mock.ProfileFn = func(context.Context) (*plugins.Profile, error) {
		return nil, errors.New("profile unavailable")
	}
	pc := mocks.NewPluginContext(t,
		mocks.WithGraphQL(mux),
		mocks.WithInputs(map[string]any{
			"user":                "octo-org",
			"plugin_people":       true,
			"plugin_people_types": "members",
		}),
	)
	pc.Provider = mock

	if _, err := people.Plugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if calls := mux.Calls("OrganizationMembers"); calls != 0 {
		t.Errorf("OrganizationMembers called %d times, want 0", calls)
	}
}

// TestRun_OrganizationDropsUserTypes verifies an organization requesting
// followers/following gets neither a query nor a section, as upstream.
func TestRun_OrganizationDropsUserTypes(t *testing.T) {
	t.Parallel()
	mux := mocks.NewGraphQLMux(t)
	pc := mocks.NewPluginContext(t,
		mocks.WithGraphQL(mux),
		mocks.WithInputs(map[string]any{"user": "octo-org", "plugin_people": true}),
	)
	pc.Provider = orgProvider()

	out, err := people.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if calls := mux.Calls("UserFollowers"); calls != 0 {
		t.Errorf("UserFollowers called %d times for an organization, want 0", calls)
	}
	if types := out.(*people.Result).Types; len(types) != 0 {
		t.Errorf("Types = %+v, want no sections", types)
	}
}

// TestRun_TypeAliases verifies upstream's alternative names resolve to
// the plugin's type names, duplicates collapse, and unsupported names
// are ignored.
func TestRun_TypeAliases(t *testing.T) {
	t.Parallel()
	pc := &plugins.PluginContext{
		Data:     plugins.NewData(),
		Inputs:   map[string]any{"user": "octocat", "plugin_people": true, "plugin_people_types": "followed, following, sponsored"},
		GraphQL:  newGQL(t, followersBody),
		Provider: dataprovidertest.NewCountingMock(),
	}
	out, err := people.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	types := out.(*people.Result).Types
	if len(types) != 1 {
		t.Errorf("Types = %v, want only following", types)
	}
	if _, ok := types["following"]; !ok {
		t.Errorf("Types = %v, want following from the followed alias", types)
	}
}

// TestPartial_RequestedOrder verifies sections render in the order
// plugin_people_types lists them, not alphabetically.
func TestPartial_RequestedOrder(t *testing.T) {
	t.Parallel()
	pc := &plugins.PluginContext{
		Data:     plugins.NewData(),
		Inputs:   map[string]any{"user": "octocat", "plugin_people": true, "plugin_people_types": "following, followers"},
		GraphQL:  newGQL(t, followersBody),
		Provider: dataprovidertest.NewCountingMock(),
	}
	out, err := people.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := out.(*people.Result)
	if want := []string{"following", "followers"}; !slices.Equal(result.Order, want) {
		t.Fatalf("Order = %v, want %v", result.Order, want)
	}
	pc.Data.SetPlugin(people.Name, result)
	got, _, err := people.Partial(context.Background(), &templates.PartialContext{Data: pc.Data})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	following, followers := strings.Index(got, " followed<"), strings.Index(got, " follower")
	if following < 0 || followers < 0 || following > followers {
		t.Errorf("want the following section before followers; indexes %d, %d", following, followers)
	}
}

// TestRun_RepositoryDropsAccountTypes verifies the repository template
// keeps only repository types: no followers query, no members query and
// no sections for either.
func TestRun_RepositoryDropsAccountTypes(t *testing.T) {
	t.Parallel()
	mux := mocks.NewGraphQLMux(t)
	data := plugins.NewData()
	data.SetRepo(&plugins.Repo{Owner: "octocat", Name: "hello-world"})
	pc := mocks.NewPluginContext(t,
		mocks.WithGraphQL(mux),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"user": "octocat", "plugin_people": true, "plugin_people_types": "followers, following, members"}),
	)

	out, err := people.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if calls := mux.Calls("UserFollowers") + mux.Calls("OrganizationMembers"); calls != 0 {
		t.Errorf("GraphQL people queries = %d, want 0", calls)
	}
	if types := out.(*people.Result).Types; len(types) != 0 {
		t.Errorf("Types = %+v, want no sections", types)
	}
}
