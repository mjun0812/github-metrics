//go:build heavy

package languages_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/languages"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// restMux is a tiny HTTP transport that returns canned responses keyed
// by URL path prefix.
type restMux struct {
	mu    sync.Mutex
	calls int
	paths map[string]int
	resp  map[string]restResp
}

type restResp struct {
	status int
	body   string
	err    error
}

func newRESTMux() *restMux {
	return &restMux{paths: map[string]int{}, resp: map[string]restResp{}}
}

func (m *restMux) on(path string, status int, body string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.resp[path] = restResp{status: status, body: body}
}

// pathCalls reports how many requests hit exactly path.
func (m *restMux) pathCalls(path string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.paths[path]
}

func (m *restMux) RoundTrip(req *http.Request) (*http.Response, error) {
	m.mu.Lock()
	m.calls++
	m.paths[req.URL.Path]++
	var hit *restResp
	var bestLen int
	for prefix, r := range m.resp {
		if strings.HasPrefix(req.URL.RequestURI(), prefix) && len(prefix) > bestLen {
			rr := r
			hit = &rr
			bestLen = len(prefix)
		}
	}
	m.mu.Unlock()
	if hit == nil {
		return jsonResp(req, http.StatusNotFound, `{"message":"no fixture"}`), nil
	}
	if hit.err != nil {
		return nil, hit.err
	}
	return jsonResp(req, hit.status, hit.body), nil
}

func jsonResp(req *http.Request, status int, body string) *http.Response {
	if body == "" {
		body = "{}"
	}
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	return &http.Response{
		StatusCode:    status,
		Status:        http.StatusText(status),
		Header:        h,
		Body:          io.NopCloser(strings.NewReader(body)),
		ContentLength: int64(len(body)),
		Request:       req,
	}
}

func newREST(t *testing.T, mux http.RoundTripper) *githubapi.REST {
	t.Helper()
	rest, err := githubapi.NewREST(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost",
		httpx.Options{Transport: mux, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	return rest
}

func newPC(t *testing.T, mux http.RoundTripper, inputs map[string]any) *plugins.PluginContext {
	t.Helper()
	data := plugins.NewData()
	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"user":                      "octocat",
			"plugin_languages":          true,
			"plugin_languages_sections": "most-used,recently-used",
		},
		Data: data,
		REST: newREST(t, mux),
		Now:  time.Now,
	}
	for k, v := range inputs {
		pc.Inputs[k] = v
	}
	login, _ := pc.Inputs["user"].(string)
	pc.Provider = dataprovider.New(login, "", mocks.NewUserGraphQL(t, login), pc.REST, nil, dataprovider.Options{})
	return pc
}

// pushEvent renders a single public PushEvent body with the supplied commit
// SHAs at the given timestamp.
func pushEvent(repo string, when time.Time, shas ...string) string {
	commits := make([]string, 0, len(shas))
	for _, s := range shas {
		commits = append(commits, fmt.Sprintf(`{"sha":%q}`, s))
	}
	return fmt.Sprintf(
		`{"type":"PushEvent","public":true,"repo":{"name":%q},"created_at":%q,"payload":{"commits":[%s]}}`,
		repo, when.UTC().Format(time.RFC3339), strings.Join(commits, ","),
	)
}

func commitBody(files ...string) string {
	return `{"files":[` + strings.Join(files, ",") + `]}`
}

func file(name string, additions, deletions int) string {
	return fmt.Sprintf(`{"filename":%q,"additions":%d,"deletions":%d}`,
		name, additions, deletions)
}

// TestRecentRun_Normal — 3 commits with Go + JavaScript files.
func TestRecentRun_Normal(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := newRESTMux()
	mux.on(
		"/users/octocat/events",
		http.StatusOK,
		"["+strings.Join([]string{
			pushEvent("octocat/alpha", now.Add(-1*time.Hour), "sha1", "sha2"),
			pushEvent("octocat/beta", now.Add(-2*time.Hour), "sha3"),
		}, ",")+"]",
	)
	mux.on("/repos/octocat/alpha/commits/sha1", http.StatusOK,
		commitBody(file("main.go", 100, 0), file("README.md", 5, 0)))
	mux.on("/repos/octocat/alpha/commits/sha2", http.StatusOK,
		commitBody(file("api.go", 50, 10)))
	mux.on("/repos/octocat/beta/commits/sha3", http.StatusOK,
		commitBody(file("script.js", 80, 0)))

	pc := newPC(t, mux, nil)
	out, err := languages.RecentPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r, ok := out.(*languages.RecentResult)
	if !ok {
		t.Fatalf("Run returned %T", out)
	}
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %s", r.SkippedReason)
	}
	if len(r.Favorites) == 0 {
		t.Fatalf("Favorites empty; got %+v", r)
	}
	names := map[string]int{}
	for _, f := range r.Favorites {
		names[f.Name] = f.Size
	}
	if names["Go"] == 0 {
		t.Errorf("expected Go bytes > 0; favorites=%+v", r.Favorites)
	}
	if names["JavaScript"] == 0 {
		t.Errorf("expected JavaScript bytes > 0; favorites=%+v", r.Favorites)
	}
	// Repos collected.
	if len(r.Repos) != 2 {
		t.Errorf("Repos = %v, want 2", r.Repos)
	}
	// Upstream stats.recent: commits analysed, edited files summed per
	// commit, total edited bytes, days since the oldest counted push.
	if r.Commits != 3 || r.Files != 4 || r.Total != 245 || r.Latest != 0 {
		t.Errorf("Commits/Files/Total/Latest = %d/%d/%d/%d, want 3/4/245/0",
			r.Commits, r.Files, r.Total, r.Latest)
	}
	// AddedLines counts the added lines only: 100 and 50 of the 160 edited.
	if r.AddedLines["Go"] != 150 || r.AddedLines["JavaScript"] != 80 {
		t.Errorf("AddedLines = %v, want Go 150 and JavaScript 80", r.AddedLines)
	}
}

// TestRecentRun_LinguistDisabled — extras toggle skips the plugin entirely.
func TestRecentRun_LinguistDisabled(t *testing.T) {
	t.Parallel()
	mux := newRESTMux()
	pc := newPC(t, mux, map[string]any{
		"extras.metrics.run.linguist": false,
	})
	out, _ := languages.RecentPlugin.Run(context.Background(), pc)
	r := out.(*languages.RecentResult)
	if !r.Skipped {
		t.Fatalf("Skipped = false, want true")
	}
	if r.SkippedReason != "linguist disabled via extras" {
		t.Errorf("SkippedReason = %q", r.SkippedReason)
	}
	if mux.calls > 0 {
		t.Errorf("REST called %d times despite skip", mux.calls)
	}
}

// TestRecentRun_NoPushEvents — empty events returns Skipped=false with empty
// Favorites (contract §1.6).
func TestRecentRun_NoPushEvents(t *testing.T) {
	t.Parallel()
	mux := newRESTMux()
	mux.on("/users/octocat/events", http.StatusOK, "[]")
	pc := newPC(t, mux, nil)
	out, err := languages.RecentPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*languages.RecentResult)
	if r.Skipped {
		t.Errorf("Skipped = true, want false (empty != skipped)")
	}
	if len(r.Favorites) != 0 {
		t.Errorf("Favorites = %v, want []", r.Favorites)
	}
}

// TestRecentRun_DaysFilter — events older than _days are dropped.
func TestRecentRun_DaysFilter(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := newRESTMux()
	mux.on(
		"/users/octocat/events",
		http.StatusOK,
		"["+strings.Join([]string{
			// In window (1 day)
			pushEvent("octocat/recent", now.Add(-12*time.Hour), "shaR"),
			// Out of window (3 days ago, _days=1)
			pushEvent("octocat/old", now.Add(-72*time.Hour), "shaO"),
		}, ",")+"]",
	)
	mux.on("/repos/octocat/recent/commits/shaR", http.StatusOK,
		commitBody(file("recent.go", 30, 0)))
	mux.on("/repos/octocat/old/commits/shaO", http.StatusOK,
		commitBody(file("old.go", 99, 0)))

	pc := newPC(t, mux, map[string]any{
		"plugin_languages_recent_days": 1,
	})
	out, _ := languages.RecentPlugin.Run(context.Background(), pc)
	r := out.(*languages.RecentResult)
	if len(r.Repos) != 1 || r.Repos[0] != "octocat/recent" {
		t.Errorf("Repos = %v, want [octocat/recent]", r.Repos)
	}
	// The "old" commit must not appear in totals.
	for _, f := range r.Favorites {
		if f.Size > 30 {
			t.Errorf("Size %d for %s indicates old commit leaked", f.Size, f.Name)
		}
	}
}

// TestRecentRun_SkippedRepositories asserts plugin_languages_skipped
// drops push events before any of their commits are fetched, as
// upstream's recent analyzer does.
func TestRecentRun_SkippedRepositories(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := newRESTMux()
	mux.on(
		"/users/octocat/events",
		http.StatusOK,
		"["+strings.Join([]string{
			pushEvent("octocat/kept", now.Add(-1*time.Hour), "shaK"),
			pushEvent("octocat/skipped", now.Add(-2*time.Hour), "shaS"),
		}, ",")+"]",
	)
	mux.on("/repos/octocat/kept/commits/shaK", http.StatusOK, commitBody(file("kept.go", 30, 0)))
	mux.on("/repos/octocat/skipped/commits/shaS", http.StatusOK, commitBody(file("skipped.py", 99, 0)))

	pc := newPC(t, mux, map[string]any{"plugin_languages_skipped": "skipped"})
	out, err := languages.RecentPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*languages.RecentResult)
	if len(r.Repos) != 1 || r.Repos[0] != "octocat/kept" {
		t.Errorf("Repos = %v, want [octocat/kept]", r.Repos)
	}
	if n := mux.pathCalls("/repos/octocat/skipped/commits/shaS"); n != 0 {
		t.Errorf("skipped repository's commit fetched %d times, want 0", n)
	}
	if n := mux.pathCalls("/repos/octocat/kept/commits/shaK"); n != 1 {
		t.Errorf("kept repository's commit fetched %d times, want 1", n)
	}
}

// TestRecentRun_CategoryFilter — non-programming languages are dropped when
// categories="programming".
func TestRecentRun_CategoryFilter(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := newRESTMux()
	mux.on(
		"/users/octocat/events",
		http.StatusOK,
		pushEventsArray(pushEvent("octocat/mix", now.Add(-1*time.Hour), "sha1")),
	)
	mux.on("/repos/octocat/mix/commits/sha1", http.StatusOK,
		commitBody(
			file("main.go", 100, 0),
			file("README.md", 80, 0), // markup, filtered
		))
	pc := newPC(t, mux, map[string]any{
		"plugin_languages_recent_categories": "programming",
	})
	out, _ := languages.RecentPlugin.Run(context.Background(), pc)
	r := out.(*languages.RecentResult)
	for _, f := range r.Favorites {
		if f.Name == "Markdown" {
			t.Errorf("Markdown leaked despite programming-only filter: %+v", f)
		}
	}
	if len(r.Favorites) == 0 || r.Favorites[0].Name != "Go" {
		t.Errorf("Favorites[0] = %+v, want Go", r.Favorites)
	}
}

// TestRecentRun_5xxRetryable — events 500 → *RetryableError.
func TestRecentRun_5xxRetryable(t *testing.T) {
	t.Parallel()
	mux := newRESTMux()
	mux.on("/users/octocat/events", http.StatusInternalServerError, `{"message":"boom"}`)
	pc := newPC(t, mux, nil)
	_, err := languages.RecentPlugin.Run(context.Background(), pc)
	if err == nil {
		t.Fatalf("expected error")
	}
	var re *xerrors.RetryableError
	if !errors.As(err, &re) {
		t.Errorf("error type = %T, want *RetryableError; err=%v", err, err)
	}
}

func pushEventsArray(events ...string) string {
	return "[" + strings.Join(events, ",") + "]"
}

// TestRecentRun_EventsPaginationLimit — GitHub's user events feed only
// paginates ~300 events deep; page 4+ returns HTTP 422. The plugin must
// stop paginating and analyse the events already fetched instead of
// failing the whole plugin (mirrors upstream metrics' graceful
// "no more page to load" behaviour).
func TestRecentRun_EventsPaginationLimit(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := newRESTMux()
	// Page 1 returns a full 100-event batch (== perPage) so the loop
	// advances to page 2, but only 2 are PushEvents so `out` stays below
	// load(100) and the page-2 request is actually issued.
	evs := []string{
		pushEvent("octocat/alpha", now.Add(-1*time.Hour), "sha1"),
		pushEvent("octocat/alpha", now.Add(-2*time.Hour), "sha2"),
	}
	for i := 0; i < 98; i++ {
		evs = append(evs, fmt.Sprintf(
			`{"type":"WatchEvent","repo":{"name":"octocat/alpha"},"created_at":%q}`,
			now.Format(time.RFC3339),
		))
	}
	mux.on("/users/octocat/events?per_page=100&page=1", http.StatusOK, pushEventsArray(evs...))
	// Page 2 hits the pagination cap → 422.
	mux.on("/users/octocat/events?per_page=100&page=2", http.StatusUnprocessableEntity,
		`{"message":"pagination is limited for this resource"}`)
	mux.on("/repos/octocat/alpha/commits/sha", http.StatusOK,
		commitBody(file("main.go", 100, 0)))

	pc := newPC(t, mux, nil)
	out, err := languages.RecentPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run returned error on 422 page limit (want graceful stop): %v", err)
	}
	r, ok := out.(*languages.RecentResult)
	if !ok {
		t.Fatalf("Run returned %T", out)
	}
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %s", r.SkippedReason)
	}
	if len(r.Favorites) == 0 {
		t.Fatalf("Favorites empty; the 422 page limit must not abort analysis; got %+v", r)
	}
	var goBytes int
	for _, f := range r.Favorites {
		if f.Name == "Go" {
			goBytes = f.Size
		}
	}
	if goBytes == 0 {
		t.Errorf("expected Go bytes > 0 from page-1 events; favorites=%+v", r.Favorites)
	}
}

// TestRecentRun_CompareFallback — when the events payload omits the
// commits[] array (only before/head present, as GitHub now commonly
// returns), recent mode resolves the pushed files via the compare API.
func TestRecentRun_CompareFallback(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := newRESTMux()
	ev := fmt.Sprintf(
		`{"type":"PushEvent","repo":{"name":"octocat/alpha"},"created_at":%q,`+
			`"payload":{"ref":"refs/heads/main","before":"aaa1111","head":"bbb2222"}}`,
		now.Add(-1*time.Hour).Format(time.RFC3339),
	)
	mux.on("/users/octocat/events", http.StatusOK, pushEventsArray(ev))
	mux.on("/repos/octocat/alpha/compare/aaa1111...bbb2222", http.StatusOK,
		`{"total_commits":3,"files":[`+file("main.go", 120, 10)+","+file("util.py", 30, 5)+`]}`)

	pc := newPC(t, mux, nil)
	out, err := languages.RecentPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*languages.RecentResult)
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %s", r.SkippedReason)
	}
	if len(r.Favorites) == 0 {
		t.Fatalf("Favorites empty; compare fallback failed: %+v", r)
	}
	names := map[string]int{}
	for _, f := range r.Favorites {
		names[f.Name] = f.Size
	}
	if names["Go"] == 0 {
		t.Errorf("expected Go bytes > 0 via compare; favorites=%+v", r.Favorites)
	}
	if names["Python"] == 0 {
		t.Errorf("expected Python bytes > 0 via compare; favorites=%+v", r.Favorites)
	}
	if r.Commits != 3 || r.Files != 2 || r.Total != 165 {
		t.Errorf("Commits/Files/Total = %d/%d/%d, want 3/2/165", r.Commits, r.Files, r.Total)
	}
}

// TestRecentRun_NewBranchUsesHead — a brand-new-branch push has an
// all-zero `before`; there is nothing to diff against, so recent mode
// falls back to the head commit's own file list.
func TestRecentRun_NewBranchUsesHead(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := newRESTMux()
	ev := fmt.Sprintf(
		`{"type":"PushEvent","repo":{"name":"octocat/alpha"},"created_at":%q,`+
			`"payload":{"ref":"refs/heads/feat","before":"0000000000000000000000000000000000000000","head":"ccc3333"}}`,
		now.Add(-1*time.Hour).Format(time.RFC3339),
	)
	mux.on("/users/octocat/events", http.StatusOK, pushEventsArray(ev))
	mux.on("/repos/octocat/alpha/commits/ccc3333", http.StatusOK,
		commitBody(file("server.go", 80, 0)))

	pc := newPC(t, mux, nil)
	out, err := languages.RecentPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*languages.RecentResult)
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %s", r.SkippedReason)
	}
	names := map[string]int{}
	for _, f := range r.Favorites {
		names[f.Name] = f.Size
	}
	if names["Go"] == 0 {
		t.Errorf("expected Go bytes > 0 from head fallback; favorites=%+v", r.Favorites)
	}
	if r.Commits != 1 || r.Files != 1 {
		t.Errorf("Commits/Files = %d/%d, want 1/1", r.Commits, r.Files)
	}
}

// TestRecentRun_DaysZero — plugin_languages_recent_days 0 keeps every
// fetched push, as upstream.
func TestRecentRun_DaysZero(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := newRESTMux()
	mux.on("/users/octocat/events", http.StatusOK, "["+strings.Join([]string{
		pushEvent("octocat/recent", now.Add(-12*time.Hour), "shaR"),
		pushEvent("octocat/old", now.AddDate(0, 0, -400), "shaO"),
	}, ",")+"]")
	mux.on("/repos/octocat/recent/commits/shaR", http.StatusOK, commitBody(file("recent.go", 30, 0)))
	mux.on("/repos/octocat/old/commits/shaO", http.StatusOK, commitBody(file("old.go", 99, 0)))

	pc := newPC(t, mux, map[string]any{"plugin_languages_recent_days": 0})
	out, _ := languages.RecentPlugin.Run(context.Background(), pc)
	if result := out.(*languages.RecentResult); len(result.Repos) != 2 {
		t.Errorf("Repos = %v, want both pushes", result.Repos)
	}
}

// TestRecentRun_UsesProviderEvents verifies the plugin reads pushes from
// the shared Provider.Events feed instead of fetching the events itself.
func TestRecentRun_UsesProviderEvents(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	pc := newPC(t, newRESTMux(), map[string]any{"user": "octo-org"})
	provider := dataprovidertest.NewCountingMock()
	provider.CommitFilesFn = func(context.Context, plugins.EventRepo, string) ([]plugins.ChangedFile, error) {
		return []plugins.ChangedFile{{Filename: "main.go", Additions: 100}}, nil
	}
	provider.EventsFn = func(context.Context, int) ([]plugins.Event, error) {
		return []plugins.Event{
			{Type: "PushEvent", Repo: plugins.EventRepo{Name: "octo-org/tool"}, CreatedAt: now.Add(-1 * time.Hour), Public: true, CommitSHAs: []string{"sha1"}},
		}, nil
	}
	pc.Provider = provider

	out, err := languages.RecentPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*languages.RecentResult)
	if r.Commits != 1 || len(r.Repos) != 1 || r.Repos[0] != "octo-org/tool" {
		t.Fatalf("Commits/Repos = %d/%v, want 1/[octo-org/tool]", r.Commits, r.Repos)
	}
}

// TestRecentRun_PartialEvents — a feed that failed part way still serves
// when it reaches back past the days window, and is an error otherwise.
func TestRecentRun_PartialEvents(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	for _, tc := range []struct {
		days int
		ok   bool
	}{{1, true}, {30, false}, {0, false}} {
		pc := newPC(t, newRESTMux(), map[string]any{"plugin_languages_recent_days": tc.days})
		provider := dataprovidertest.NewCountingMock()
		provider.CommitFilesFn = func(context.Context, plugins.EventRepo, string) ([]plugins.ChangedFile, error) {
			return []plugins.ChangedFile{{Filename: "main.go", Additions: 100}}, nil
		}
		provider.EventsFn = func(context.Context, int) ([]plugins.Event, error) {
			return []plugins.Event{
				{Type: "PushEvent", Repo: plugins.EventRepo{Name: "octocat/a"}, CreatedAt: now.Add(-time.Hour), CommitSHAs: []string{"sha1"}},
				{Type: "WatchEvent", Repo: plugins.EventRepo{Name: "octocat/b"}, CreatedAt: now.AddDate(0, 0, -3)},
			}, &plugins.EventsPartialError{Err: errors.New("502")}
		}
		pc.Provider = provider
		out, err := languages.RecentPlugin.Run(context.Background(), pc)
		if !tc.ok {
			if err == nil {
				t.Errorf("days %d: err = nil, want the incomplete feed reported", tc.days)
			}
			continue
		}
		if err != nil {
			t.Fatalf("days %d: Run: %v", tc.days, err)
		}
		if r := out.(*languages.RecentResult); r.Commits != 1 {
			t.Errorf("days %d: Commits = %d, want 1", tc.days, r.Commits)
		}
	}
}

// TestRecentRun_PrivateRepositoryNames asserts private pushes still
// count toward the languages but name their repository in neither Repos
// nor the commit fetch errors unless repositories_private is show. The
// provider then hides the repository, which is fetched by ID.
func TestRecentRun_PrivateRepositoryNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode      string
		showNames bool
	}{
		{"", false},
		{"exclude", false},
		{"show", true},
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			t.Parallel()
			now := time.Now().UTC()
			event := func(id int, repo string, public bool, sha string) string {
				return fmt.Sprintf(`{"type":"PushEvent","public":%t,"repo":{"id":%d,"name":%q},"created_at":%q,"payload":{"commits":[{"sha":%q}]}}`,
					public, id, repo, now.Add(-time.Hour).Format(time.RFC3339), sha)
			}
			mux := newRESTMux()
			mux.on("/users/octocat/events", http.StatusOK, "["+strings.Join([]string{
				event(1, "octocat/alpha", true, "sha1"),
				event(2, "octocat/hidden", false, "sha2"),
				event(3, "octocat/secret", false, "sha3"),
			}, ",")+"]")
			mux.on("/repos/octocat/alpha/commits/sha1", http.StatusOK, commitBody(file("main.go", 100, 0)))
			for _, path := range []string{"/repos/octocat/hidden", "/repositories/2"} {
				mux.on(path+"/commits/sha2", http.StatusOK, commitBody(file("app.js", 80, 0)))
			}
			for _, path := range []string{"/repos/octocat/secret", "/repositories/3"} {
				mux.on(path+"/commits/sha3", http.StatusNotFound, `{"message":"Not Found"}`)
			}
			inputs := map[string]any{}
			if tc.mode != "" {
				inputs["repositories_private"] = tc.mode
			}
			pc := newPC(t, mux, inputs)
			pc.Provider = dataprovider.New("octocat", "", mocks.NewUserGraphQL(t, "octocat"), pc.REST, nil, dataprovider.Options{
				HidePrivate: pluginutil.HidePrivate(pc.Inputs),
			})
			out, err := languages.RecentPlugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			r := out.(*languages.RecentResult)

			wantRepos := []string{"octocat/alpha"}
			if tc.showNames {
				wantRepos = []string{"octocat/alpha", "octocat/hidden", "octocat/secret"}
			}
			if !slices.Equal(r.Repos, wantRepos) {
				t.Errorf("Repos = %v, want %v", r.Repos, wantRepos)
			}
			hasJS := false
			for _, lang := range r.Favorites {
				hasJS = hasJS || lang.Name == "JavaScript"
			}
			if !hasJS {
				t.Errorf("Favorites = %+v, want the private push's JavaScript counted", r.Favorites)
			}
			errs := pc.Data.SnapshotErrors()
			if len(errs) != 1 {
				t.Fatalf("Data.Errors = %v, want the one failed commit", errs)
			}
			if got := strings.Contains(errs[0].Error(), "octocat/secret"); got != tc.showNames {
				t.Errorf("error names octocat/secret = %v, want %v: %v", got, tc.showNames, errs[0])
			}
			if !tc.showNames && !strings.Contains(errs[0].Error(), "private repository") {
				t.Errorf("error = %v, want it to say private repository", errs[0])
			}
		})
	}
}

// TestRecentRun_PrivateFetchErrorCommits asserts a failed commit or
// compare fetch for a push says which fetch failed and why, and gives the
// SHAs of a private push only when repositories_private is show or the
// repository is public. The transport failures quote the request URL,
// which names the SHAs a second time.
func TestRecentRun_PrivateFetchErrorCommits(t *testing.T) {
	t.Parallel()
	const (
		commitSHA = "c0ffee1000000000000000000000000000000000"
		beforeSHA = "bad1dea000000000000000000000000000000000"
		headSHA   = "decade5000000000000000000000000000000000"
	)
	const mock = "http://mock.localhost"
	for _, kind := range []struct {
		name            string
		payload         string
		failure         error  // nil answers 404
		path            string // under the repository
		hidden, visible string
	}{
		{
			name:    "commit, status",
			payload: fmt.Sprintf(`{"commits":[{"sha":%q}]}`, commitSHA),
			hidden:  "languages.recent: commit private repository/private commit: status 404",
			visible: "languages.recent: commit octocat/secret/" + commitSHA + ": status 404",
		},
		{
			name:    "commit, transport",
			payload: fmt.Sprintf(`{"commits":[{"sha":%q}]}`, commitSHA),
			failure: errors.New("connection reset by peer"),
			path:    "/commits/" + commitSHA,
			hidden: "languages.recent: commit private repository/private commit: httpx: GET " + mock + "/repos/private repository/commits/private commit: " +
				`giving up after 1 attempt(s): Get "` + mock + `/repos/private repository/commits/private commit": connection reset by peer`,
			visible: "languages.recent: commit octocat/secret/" + commitSHA + ": httpx: GET " + mock + "/repos/octocat/secret/commits/" + commitSHA + ": " +
				`giving up after 1 attempt(s): Get "` + mock + `/repos/octocat/secret/commits/` + commitSHA + `": connection reset by peer`,
		},
		{
			name:    "push, status",
			payload: fmt.Sprintf(`{"before":%q,"head":%q}`, beforeSHA, headSHA),
			hidden:  "languages.recent: push private repository (private commit..private commit): status 404",
			visible: "languages.recent: push octocat/secret (bad1dea..decade5): status 404",
		},
		{
			name:    "push, transport",
			payload: fmt.Sprintf(`{"before":%q,"head":%q}`, beforeSHA, headSHA),
			failure: errors.New("connection reset by peer"),
			path:    "/compare/" + beforeSHA + "..." + headSHA,
			hidden: "languages.recent: push private repository (private commit..private commit): httpx: GET " + mock + "/repos/private repository/compare/private commit...private commit: " +
				`giving up after 1 attempt(s): Get "` + mock + `/repos/private repository/compare/private commit...private commit": connection reset by peer`,
			visible: "languages.recent: push octocat/secret (bad1dea..decade5): httpx: GET " + mock + "/repos/octocat/secret/compare/" + beforeSHA + "..." + headSHA + ": " +
				`giving up after 1 attempt(s): Get "` + mock + `/repos/octocat/secret/compare/` + beforeSHA + "..." + headSHA + `": connection reset by peer`,
		},
	} {
		for _, tc := range []struct {
			name   string
			mode   string
			public bool
			hidden bool
		}{
			{"hide", "", false, true},
			{"exclude", "exclude", false, true},
			{"show", "show", false, false},
			{"public", "", true, false},
		} {
			t.Run(kind.name+", "+tc.name, func(t *testing.T) {
				t.Parallel()
				mux := newRESTMux()
				mux.on("/users/octocat/events", http.StatusOK, fmt.Sprintf(
					`[{"type":"PushEvent","public":%t,"repo":{"id":7,"name":"octocat/secret"},"created_at":%q,"payload":%s}]`,
					tc.public, time.Now().UTC().Add(-time.Hour).Format(time.RFC3339), kind.payload))
				if kind.failure != nil {
					for _, repoPath := range []string{"/repos/octocat/secret", "/repositories/7"} {
						mux.resp[repoPath+kind.path] = restResp{err: kind.failure}
					}
				}
				inputs := map[string]any{}
				if tc.mode != "" {
					inputs["repositories_private"] = tc.mode
				}
				pc := newPC(t, mux, inputs)
				pc.Provider = dataprovider.New("octocat", "", mocks.NewUserGraphQL(t, "octocat"), pc.REST, nil, dataprovider.Options{
					HidePrivate: pluginutil.HidePrivate(pc.Inputs),
				})
				if _, err := languages.RecentPlugin.Run(context.Background(), pc); err != nil {
					t.Fatalf("Run: %v", err)
				}
				want := kind.visible
				if tc.hidden {
					want = kind.hidden
				}
				errs := pc.Data.SnapshotErrors()
				if len(errs) != 1 || errs[0].Error() != want {
					t.Errorf("Data.Errors = %v, want the one error %q", errs, want)
				}
			})
		}
	}
}
