package habits_test

import (
	"context"
	"errors"
	"flag"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/locale"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/habits"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/eventfeed"
	"github.com/mjun0812/github-metrics/internal/testutil/golden"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// The -update flag is read by golden.Compare via flag.Lookup.
var _ = flag.Bool("update", false, "update golden files")

func newREST(t *testing.T, body string) *githubapi.REST {
	t.Helper()
	mux := githubapi.NewMockTransport()
	mux.SetJSON("GET", "/users/octocat/events*", body)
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

// newRESTWithRoutes builds a REST client whose mock transport serves the
// given route -> JSON body map (method+path keys, wildcards supported via
// trailing "*"). Used by the linguist tests that need commit/compare
// endpoints alongside the events feed.
func newRESTWithRoutes(t *testing.T, routes map[string]string) *githubapi.REST {
	t.Helper()
	mux := githubapi.NewMockTransport()
	for path, body := range routes {
		mux.SetJSON("GET", path, body)
	}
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

func pcWith(t *testing.T, body string, inputs map[string]any) *plugins.PluginContext {
	t.Helper()
	pc := &plugins.PluginContext{
		Data:   plugins.NewData(),
		Inputs: map[string]any{"user": "octocat", "plugin_habits": true},
		REST:   newREST(t, body),
		Now:    time.Now,
	}
	for k, v := range inputs {
		pc.Inputs[k] = v
	}
	login, _ := pc.Inputs["user"].(string)
	pc.Provider = dataprovider.New(login, "", mocks.NewUserGraphQL(t, login), pc.REST, nil, dataprovider.Options{})
	return pc
}

func ev(typ string, when time.Time) eventfeed.Event {
	return eventfeed.Event{Type: typ, CreatedAt: when.UTC()}
}

func TestRun_PushEventsBuildHistograms(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 15, 14, 30, 0, 0, time.UTC) // Friday 14h
	body := eventfeed.Feed(ev("PushEvent", now), ev("PushEvent", now.Add(-3*time.Hour)))
	pc := pcWith(t, body, nil)
	out, _ := habits.Plugin.Run(context.Background(), pc)
	r := out.(*habits.Result)
	if r.Skipped {
		t.Fatalf("unexpected Skipped")
	}
	if r.Charts.Hours[14] != 1 {
		t.Errorf("Hours[14] = %d, want 1", r.Charts.Hours[14])
	}
	if r.Charts.Hours[11] != 1 {
		t.Errorf("Hours[11] = %d, want 1", r.Charts.Hours[11])
	}
	// Sun-first indexing (time.Weekday): both events fall on the
	// Friday, so Days[5] must hold them — not Days[4] ("Thu").
	if r.Charts.Days[5] != 2 {
		t.Errorf("Days[5] (Friday) = %d, want 2 (Days = %v)", r.Charts.Days[5], r.Charts.Days)
	}
}

// TestRun_HistogramsUseConfiguredTimezone checks that hour and weekday
// buckets follow config_timezone: 20:00Z Saturday is 05:00 Sunday in
// Asia/Tokyo.
func TestRun_HistogramsUseConfiguredTimezone(t *testing.T) {
	t.Parallel()
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	when := time.Date(2026, 5, 16, 20, 0, 0, 0, time.UTC) // Saturday 20h UTC
	pc := pcWith(t, eventfeed.Feed(ev("PushEvent", when)), nil)
	pc.Data.Config.Timezone = plugins.TimezoneConfig{Name: "Asia/Tokyo", Location: tokyo}
	out, _ := habits.Plugin.Run(context.Background(), pc)
	result := out.(*habits.Result)
	if result.Skipped {
		t.Fatalf("unexpected Skipped")
	}
	if result.Charts.Hours[5] != 1 {
		t.Errorf("Hours[5] = %d, want 1 (Hours = %v)", result.Charts.Hours[5], result.Charts.Hours)
	}
	if result.Charts.Days[int(time.Sunday)] != 1 {
		t.Errorf("Days[Sunday] = %d, want 1 (Days = %v)", result.Charts.Days[int(time.Sunday)], result.Charts.Days)
	}
}

// TestApplyTimezone_RegroupsAfterRun checks that a timezone a deferred
// fixup sets after Run regroups the hour and weekday buckets: 20:00Z
// Saturday is 04:00 Sunday at UTC+08:00.
func TestApplyTimezone_RegroupsAfterRun(t *testing.T) {
	t.Parallel()
	when := time.Date(2026, 5, 16, 20, 0, 0, 0, time.UTC) // Saturday 20h UTC
	pc := pcWith(t, eventfeed.Feed(ev("PushEvent", when)), nil)
	out, _ := habits.Plugin.Run(context.Background(), pc)
	pc.Data.SetPlugin(habits.Name, out)
	result := out.(*habits.Result)
	if result.Charts.Hours[20] != 1 || result.Charts.Days[int(time.Saturday)] != 1 {
		t.Fatalf("before: Hours = %v, Days = %v, want 20h Saturday", result.Charts.Hours, result.Charts.Days)
	}

	pc.Data.Config.Timezone = plugins.TimezoneConfig{Name: "UTC+08:00", Location: time.FixedZone("UTC+08:00", 8*3600)}
	pc.Data.ApplyTimezone()
	if result.Charts.Hours[4] != 1 || result.Charts.Hours[20] != 0 {
		t.Errorf("Hours = %v, want only 4h", result.Charts.Hours)
	}
	if result.Charts.Days[int(time.Sunday)] != 1 || result.Charts.Days[int(time.Saturday)] != 0 {
		t.Errorf("Days = %v, want only Sunday", result.Charts.Days)
	}
}

func TestRun_NonPushFiltered(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 15, 14, 30, 0, 0, time.UTC)
	body := eventfeed.Feed(ev("WatchEvent", now), ev("PullRequestEvent", now))
	pc := pcWith(t, body, nil)
	out, _ := habits.Plugin.Run(context.Background(), pc)
	r := out.(*habits.Result)
	if !r.Skipped {
		t.Errorf("Non-PushEvents only should yield Skipped")
	}
}

func repoEv(repo string, when time.Time) eventfeed.Event {
	return eventfeed.Event{Type: "PushEvent", Repo: eventfeed.Repo{Name: repo}, CreatedAt: when.UTC()}
}

// pushTo renders a PushEvent to octocat/repo carrying payload.
func pushTo(when time.Time, payload eventfeed.Payload) string {
	return eventfeed.Feed(eventfeed.Event{
		Type: "PushEvent", Repo: eventfeed.Repo{Name: "octocat/repo"}, CreatedAt: when, Payload: &payload,
	})
}

// TestRun_SkippedRepositories asserts plugin_habits_skipped and the
// global repositories_skipped drop push events before they are counted.
func TestRun_SkippedRepositories(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 15, 14, 30, 0, 0, time.UTC)
	body := eventfeed.Feed(
		repoEv("octocat/kept", now),
		repoEv("octocat/Beta", now.Add(-1*time.Hour)),
		repoEv("other/gamma", now.Add(-2*time.Hour)),
	)
	pc := pcWith(t, body, map[string]any{
		"plugin_habits_skipped": "beta",
		"repositories_skipped":  "Other/Gamma",
	})
	out, err := habits.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*habits.Result)
	total := 0
	for _, n := range r.Charts.Hours {
		total += n
	}
	if total != 1 || r.Charts.Hours[14] != 1 {
		t.Errorf("Hours = %v, want only octocat/kept, at 14h", r.Charts.Hours)
	}

	pc = pcWith(t, eventfeed.Feed(repoEv("octocat/beta", now)), map[string]any{"plugin_habits_skipped": "beta"})
	out, err = habits.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if r := out.(*habits.Result); !r.Skipped {
		t.Errorf("only skipped repositories should yield Skipped; got %+v", r)
	}
}

func TestRun_CommitsPerDay(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	body := eventfeed.Feed(ev("PushEvent", now), ev("PushEvent", now.Add(-1*time.Hour)))
	pc := pcWith(t, body, map[string]any{"plugin_habits_days": 14})
	out, _ := habits.Plugin.Run(context.Background(), pc)
	r := out.(*habits.Result)
	wantCPD := 2.0 / 14.0
	if r.Facts.CommitsPerDay < wantCPD-0.001 || r.Facts.CommitsPerDay > wantCPD+0.001 {
		t.Errorf("CommitsPerDay = %f, want ~%f", r.Facts.CommitsPerDay, wantCPD)
	}
}

func TestRun_SectionToggles(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 15, 14, 30, 0, 0, time.UTC)
	body := eventfeed.Feed(ev("PushEvent", now))
	for _, tc := range []struct {
		name       string
		inputs     map[string]any
		wantFacts  bool
		wantCharts bool
	}{
		{
			name:       "default facts on charts off",
			inputs:     nil,
			wantFacts:  true,
			wantCharts: false,
		},
		{
			name:       "facts no charts yes",
			inputs:     map[string]any{"plugin_habits_facts": "no", "plugin_habits_charts": "yes"},
			wantFacts:  false,
			wantCharts: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pc := pcWith(t, body, tc.inputs)
			out, _ := habits.Plugin.Run(context.Background(), pc)
			r := out.(*habits.Result)
			if r.FactsEnabled != tc.wantFacts {
				t.Errorf("FactsEnabled = %v, want %v", r.FactsEnabled, tc.wantFacts)
			}
			if r.ChartsEnabled != tc.wantCharts {
				t.Errorf("ChartsEnabled = %v, want %v", r.ChartsEnabled, tc.wantCharts)
			}
		})
	}
}

func fixedPartialResult() *habits.Result {
	return &habits.Result{
		Days:          14,
		FactsEnabled:  true,
		ChartsEnabled: true,
		Facts: habits.HabitFacts{
			IndentStyle:   "spaces",
			CharsPerLine:  82.5,
			CommitsPerDay: 1.5,
		},
		Charts: habits.HabitCharts{
			Hours: [24]int{
				0, 0, 0, 0, 0, 0,
				1, 2, 4, 6, 3, 1,
				0, 1, 3, 5, 2, 1,
				0, 0, 0, 0, 0, 0,
			},
			Days: [7]int{2, 1, 3, 1, 0, 4, 2},
		},
		From: 200,
	}
}

func renderPartial(t *testing.T, r *habits.Result) string {
	t.Helper()
	data := plugins.NewData()
	data.SetPlugin(habits.Name, r)
	got, _, err := habits.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	return got
}

func assertPartialGolden(t *testing.T, name, got string) {
	t.Helper()
	golden.Compare(t, []byte(got), "classic/m4/"+name)
}

func TestPartial_Habits_FactsOnly_Golden(t *testing.T) {
	r := fixedPartialResult()
	r.FactsEnabled = true
	r.ChartsEnabled = false
	got := renderPartial(t, r)
	assertPartialGolden(t, "habits_facts_only.svg", got)
}

// pcWithRoutes builds a PluginContext whose REST client serves the given
// route map, for linguist tests that need commit/compare endpoints.
func pcWithRoutes(t *testing.T, routes map[string]string, inputs map[string]any) *plugins.PluginContext {
	t.Helper()
	pc := &plugins.PluginContext{
		Data:   plugins.NewData(),
		Inputs: map[string]any{"user": "octocat", "plugin_habits": true},
		REST:   newRESTWithRoutes(t, routes),
		Now:    time.Now,
	}
	for k, v := range inputs {
		pc.Inputs[k] = v
	}
	login, _ := pc.Inputs["user"].(string)
	pc.Provider = dataprovider.New(login, "", mocks.NewUserGraphQL(t, login), pc.REST, nil, dataprovider.Options{})
	return pc
}

func TestRun_LanguageActivity_FromCommits(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	// One in-window PushEvent carrying an explicit commit SHA. The commit
	// touches Go (90 bytes) and a small JS file (10 bytes), so Go ~= 0.9.
	events := pushTo(now, eventfeed.Payload{Commits: []eventfeed.Commit{{SHA: "abc123"}}})
	commit := `{"files":[` +
		`{"filename":"main.go","additions":60,"deletions":30},` +
		`{"filename":"app.js","additions":7,"deletions":3}]}`
	pc := pcWithRoutes(t, map[string]string{
		"/users/octocat/events*":             events,
		"/repos/octocat/repo/commits/abc123": commit,
	}, map[string]any{"plugin_habits_charts": "yes"})
	out, err := habits.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*habits.Result)
	if r.Skipped {
		t.Fatalf("unexpected Skipped")
	}
	if !r.Linguist.Available {
		t.Fatalf("Linguist.Available = false, want true")
	}
	if len(r.Linguist.Ordered) != 2 {
		t.Fatalf("Ordered len = %d, want 2: %+v", len(r.Linguist.Ordered), r.Linguist.Ordered)
	}
	if r.Linguist.Ordered[0].Name != "Go" {
		t.Errorf("dominant language = %q, want Go", r.Linguist.Ordered[0].Name)
	}
	if r.Linguist.Ordered[0].Share < 0.89 || r.Linguist.Ordered[0].Share > 0.91 {
		t.Errorf("Go share = %f, want ~0.9", r.Linguist.Ordered[0].Share)
	}
	// Section must render with the upstream literal heading.
	got := renderPartial(t, r)
	for _, marker := range []string{`>Language activity</text>`, `>Go</text>`, `>90%</text>`} {
		if !strings.Contains(got, marker) {
			t.Errorf("partial missing marker %q in:\n%s", marker, got)
		}
	}
	if strings.Contains(got, "var(") {
		t.Errorf("language chart must not emit CSS var() references:\n%s", got)
	}
}

func TestRun_LanguageActivity_ViaCompare(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	// PushEvent without payload.commits → resolve via the compare API.
	events := pushTo(now, eventfeed.Payload{Before: "aaa", Head: "bbb"})
	compare := `{"files":[{"filename":"lib.py","additions":40,"deletions":0}]}`
	pc := pcWithRoutes(t, map[string]string{
		"/users/octocat/events*":                events,
		"/repos/octocat/repo/compare/aaa...bbb": compare,
	}, map[string]any{"plugin_habits_charts": "yes"})
	out, err := habits.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*habits.Result)
	if !r.Linguist.Available || len(r.Linguist.Ordered) != 1 {
		t.Fatalf("expected 1 ordered language, got available=%v %+v", r.Linguist.Available, r.Linguist.Ordered)
	}
	if r.Linguist.Ordered[0].Name != "Python" {
		t.Errorf("language = %q, want Python", r.Linguist.Ordered[0].Name)
	}
}

func TestRun_LanguageActivity_ThresholdAndLimit(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	events := pushTo(now, eventfeed.Payload{Commits: []eventfeed.Commit{{SHA: "abc123"}}})
	// Go 95 bytes, JS 5 bytes (5%). A 10% threshold drops JS.
	commit := `{"files":[` +
		`{"filename":"main.go","additions":95,"deletions":0},` +
		`{"filename":"app.js","additions":5,"deletions":0}]}`
	pc := pcWithRoutes(t, map[string]string{
		"/users/octocat/events*":             events,
		"/repos/octocat/repo/commits/abc123": commit,
	}, map[string]any{"plugin_habits_charts": "yes", "plugin_habits_languages_threshold": "10%"})
	out, _ := habits.Plugin.Run(context.Background(), pc)
	r := out.(*habits.Result)
	if len(r.Linguist.Ordered) != 1 || r.Linguist.Ordered[0].Name != "Go" {
		t.Fatalf("threshold filter failed: %+v", r.Linguist.Ordered)
	}
}

func TestRun_LanguageActivity_NoFiles_NotAvailable(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	events := pushTo(now, eventfeed.Payload{Commits: []eventfeed.Commit{{SHA: "abc123"}}})
	commit := `{"files":[]}`
	pc := pcWithRoutes(t, map[string]string{
		"/users/octocat/events*":             events,
		"/repos/octocat/repo/commits/abc123": commit,
	}, map[string]any{"plugin_habits_charts": "yes"})
	out, _ := habits.Plugin.Run(context.Background(), pc)
	r := out.(*habits.Result)
	if r.Linguist.Available {
		t.Errorf("Linguist.Available = true, want false when no analyzable files")
	}
}

func TestRun_LanguageActivity_ChartsDisabled_Skipped(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	events := pushTo(now, eventfeed.Payload{Commits: []eventfeed.Commit{{SHA: "abc123"}}})
	commit := `{"files":[{"filename":"main.go","additions":10,"deletions":0}]}`
	pc := pcWithRoutes(t, map[string]string{
		"/users/octocat/events*":             events,
		"/repos/octocat/repo/commits/abc123": commit,
	}, map[string]any{"plugin_habits_charts": "no"})
	out, _ := habits.Plugin.Run(context.Background(), pc)
	r := out.(*habits.Result)
	if r.Linguist.Available {
		t.Errorf("Linguist computed despite charts disabled")
	}
}

func TestPartial_Habits_ChartsOnly_Golden(t *testing.T) {
	r := fixedPartialResult()
	r.FactsEnabled = false
	r.ChartsEnabled = true
	got := renderPartial(t, r)
	assertPartialGolden(t, "habits_charts_only.svg", got)
}

func TestRun_PluginDisabled_Skipped(t *testing.T) {
	t.Parallel()
	result := mocks.RunDisabledPlugin(t, habits.Plugin).(*habits.Result)
	if !result.Skipped || result.SkippedReason != "plugin disabled" {
		t.Errorf("Skipped = %v, reason = %q, want plugin disabled", result.Skipped, result.SkippedReason)
	}
}

// TestRun_UsesProviderEvents verifies the plugin reads the shared
// Provider.Events feed instead of fetching the events itself.
func TestRun_UsesProviderEvents(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 15, 14, 30, 0, 0, time.UTC)
	pc := pcWithRoutes(t, map[string]string{}, map[string]any{"user": "octo-org"})
	provider := dataprovidertest.NewCountingMock()
	provider.EventsFn = func(context.Context, int) ([]plugins.Event, error) {
		return []plugins.Event{
			{Type: "WatchEvent", Repo: plugins.EventRepo{Name: "octo-org/tool"}, CreatedAt: now},
			{Type: "PushEvent", Repo: plugins.EventRepo{Name: "octo-org/tool"}, CreatedAt: now},
		}, nil
	}
	pc.Provider = provider

	out, err := habits.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*habits.Result)
	if r.Skipped {
		t.Fatalf("Skipped (%s), want the provider's PushEvent", r.SkippedReason)
	}
	if r.Charts.Hours[14] != 1 {
		t.Errorf("Hours[14] = %d, want 1 from the provider's PushEvent", r.Charts.Hours[14])
	}
}

// TestRun_FromBoundsEvents — as upstream, habits reads only the first
// plugin_habits_from events of the feed, and a feed that failed before
// them is skipped.
func TestRun_FromBoundsEvents(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 5, 15, 14, 30, 0, 0, time.UTC)
	feed := []plugins.Event{
		{Type: "PushEvent", Repo: plugins.EventRepo{Name: "octocat/a"}, CreatedAt: now},
		{Type: "WatchEvent", Repo: plugins.EventRepo{Name: "octocat/a"}, CreatedAt: now},
		{Type: "PushEvent", Repo: plugins.EventRepo{Name: "octocat/a"}, CreatedAt: now},
	}
	for _, tc := range []struct {
		from    int
		fail    bool
		pushes  int
		skipped bool
	}{{2, false, 1, false}, {3, false, 2, false}, {3, true, 0, true}} {
		pc := pcWithRoutes(t, map[string]string{}, map[string]any{"plugin_habits_from": tc.from})
		provider := dataprovidertest.NewCountingMock()
		provider.EventsFn = func(_ context.Context, limit int) ([]plugins.Event, error) {
			if limit != tc.from {
				t.Errorf("from %d: Events(limit = %d), want %d", tc.from, limit, tc.from)
			}
			if tc.fail {
				return feed[:1], &plugins.EventsPartialError{Err: errors.New("502")}
			}
			return feed[:min(limit, len(feed))], nil
		}
		pc.Provider = provider
		out, err := habits.Plugin.Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("from %d: Run: %v", tc.from, err)
		}
		r := out.(*habits.Result)
		if r.Skipped != tc.skipped {
			t.Errorf("from %d: Skipped = %v (%s), want %v", tc.from, r.Skipped, r.SkippedReason, tc.skipped)
		}
		if !tc.skipped && r.Charts.Hours[14] != tc.pushes {
			t.Errorf("from %d: Hours[14] = %d, want %d pushes", tc.from, r.Charts.Hours[14], tc.pushes)
		}
	}
}

// TestRun_PrivateFetchErrorCommits asserts a failed commit or compare
// fetch for a push says which fetch failed and why, and gives the SHAs of
// a private push only when repositories_private is show or the repository
// is public. The 500 answers quote the request URL, which names the SHAs
// a second time.
func TestRun_PrivateFetchErrorCommits(t *testing.T) {
	t.Parallel()
	const (
		commitSHA = "c0ffee1000000000000000000000000000000000"
		beforeSHA = "bad1dea000000000000000000000000000000000"
		headSHA   = "decade5000000000000000000000000000000000"
	)
	const mock = "http://mock.localhost"
	commits := eventfeed.Payload{Commits: []eventfeed.Commit{{SHA: commitSHA}}}
	compare := eventfeed.Payload{Before: beforeSHA, Head: headSHA}
	for _, kind := range []struct {
		name            string
		payload         eventfeed.Payload
		status          int
		path            string // under the repository
		hidden, visible string
	}{
		{
			name:    "commit, 404",
			payload: commits,
			status:  http.StatusNotFound,
			path:    "/commits/" + commitSHA,
			hidden:  "habits: commit private repository/private commit: habits: status 404",
			visible: "habits: commit octocat/secret/" + commitSHA + ": habits: status 404",
		},
		{
			name:    "commit, 500",
			payload: commits,
			status:  http.StatusInternalServerError,
			path:    "/commits/" + commitSHA,
			hidden: "habits: commit private repository/private commit: httpx: GET " + mock +
				"/repos/private repository/commits/private commit: giving up after 1 attempt(s): status Internal Server Error",
			visible: "habits: commit octocat/secret/" + commitSHA + ": httpx: GET " + mock +
				"/repos/octocat/secret/commits/" + commitSHA + ": giving up after 1 attempt(s): status Internal Server Error",
		},
		{
			name:    "push, 404",
			payload: compare,
			status:  http.StatusNotFound,
			path:    "/compare/" + beforeSHA + "..." + headSHA,
			hidden:  "habits: push private repository: habits: status 404",
			visible: "habits: push octocat/secret: habits: status 404",
		},
		{
			name:    "push, 500",
			payload: compare,
			status:  http.StatusInternalServerError,
			path:    "/compare/" + beforeSHA + "..." + headSHA,
			hidden: "habits: push private repository: httpx: GET " + mock +
				"/repos/private repository/compare/private commit...private commit: giving up after 1 attempt(s): status Internal Server Error",
			visible: "habits: push octocat/secret: httpx: GET " + mock +
				"/repos/octocat/secret/compare/" + beforeSHA + "..." + headSHA + ": giving up after 1 attempt(s): status Internal Server Error",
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
				events := eventfeed.Feed(eventfeed.Event{
					Type: "PushEvent", Repo: eventfeed.Repo{ID: 7, Name: "octocat/secret"}, CreatedAt: time.Now().UTC(),
					Public: tc.public, Payload: &kind.payload,
				})
				inputs := map[string]any{"plugin_habits_charts": "yes"}
				if tc.mode != "" {
					inputs["repositories_private"] = tc.mode
				}
				// A route nobody sets answers 404.
				mux := githubapi.NewMockTransport()
				mux.SetJSON("GET", "/users/octocat/events*", events)
				if kind.status != http.StatusNotFound {
					for _, repoPath := range []string{"/repos/octocat/secret", "/repositories/7"} {
						mux.Set("GET", repoPath+kind.path, githubapi.MockResponse{Status: kind.status})
					}
				}
				pc := pcWithRoutes(t, nil, inputs)
				var err error
				pc.REST, err = githubapi.NewREST(config.NewToken("MOCKED_TOKEN"), mock, httpx.Options{Transport: mux, DisableRetries: true})
				if err != nil {
					t.Fatalf("NewREST: %v", err)
				}
				pc.Provider = dataprovider.New("octocat", "", mocks.NewUserGraphQL(t, "octocat"), pc.REST, nil, dataprovider.Options{
					HidePrivate: pluginutil.HidePrivate(pc.Inputs),
				})
				if _, err = habits.Plugin.Run(context.Background(), pc); err != nil {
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

// TestRun_PrivateCommitErrorName asserts a failed commit fetch for a
// private push names its repository only when repositories_private is
// show.
func TestRun_PrivateCommitErrorName(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode     string
		showName bool
	}{
		{"", false},
		{"exclude", false},
		{"show", true},
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			t.Parallel()
			events := eventfeed.Feed(eventfeed.Event{
				Type: "PushEvent", Repo: eventfeed.Repo{Name: "octocat/secret"}, CreatedAt: time.Now().UTC(), Public: false,
				Payload: &eventfeed.Payload{Commits: []eventfeed.Commit{{SHA: "abc123"}}},
			})
			inputs := map[string]any{"plugin_habits_charts": "yes"}
			if tc.mode != "" {
				inputs["repositories_private"] = tc.mode
			}
			pc := pcWithRoutes(t, map[string]string{"/users/octocat/events*": events}, inputs)
			pc.Provider = dataprovider.New("octocat", "", mocks.NewUserGraphQL(t, "octocat"), pc.REST, nil, dataprovider.Options{
				HidePrivate: pluginutil.HidePrivate(pc.Inputs),
			})
			if _, err := habits.Plugin.Run(context.Background(), pc); err != nil {
				t.Fatalf("Run: %v", err)
			}
			errs := pc.Data.SnapshotErrors()
			if len(errs) != 1 {
				t.Fatalf("Data.Errors = %v, want the one failed commit", errs)
			}
			if got := strings.Contains(errs[0].Error(), "octocat/secret"); got != tc.showName {
				t.Errorf("error names octocat/secret = %v, want %v: %v", got, tc.showName, errs[0])
			}
			if !tc.showName && !strings.Contains(errs[0].Error(), "private repository") {
				t.Errorf("error = %v, want it to say private repository", errs[0])
			}
		})
	}
}

// TestPartial_Habits_FactsUseConfiguredLocale checks that the dominant
// hour and weekday facts are written in config_locale_datetime.
func TestPartial_Habits_FactsUseConfiguredLocale(t *testing.T) {
	t.Parallel()
	for name, want := range map[string][2]string{
		"":   {"Mostly pushes code around 2:00 pm", "Mostly active on Sun"},
		"fr": {"Mostly pushes code around 14:00", "Mostly active on dim."},
	} {
		dateLocale, err := locale.ResolveDateTime(name)
		if err != nil {
			t.Fatalf("ResolveDateTime(%q): %v", name, err)
		}
		r := &habits.Result{FactsEnabled: true}
		r.Charts.Hours[14] = 3
		r.Charts.Days[time.Sunday] = 3
		data := plugins.NewData()
		data.Config.DateTimeLocale = plugins.DateTimeLocaleConfig{Locale: dateLocale}
		data.SetPlugin(habits.Name, r)
		got, _, err := habits.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
		if err != nil {
			t.Fatalf("Partial: %v", err)
		}
		for _, fact := range want {
			if !strings.Contains(got, ">"+fact+"</text>") {
				t.Errorf("%q: missing %q in:\n%s", name, fact, got)
			}
		}
	}
}
