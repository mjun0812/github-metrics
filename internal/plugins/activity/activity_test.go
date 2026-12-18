package activity_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/activity"
	"github.com/mjun0812/github-metrics/internal/testutil/eventfeed"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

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
	gql := mocks.NewGraphQLMux(t)
	gql.OnBody("User", http.StatusOK, `{"data":{"user":{"login":"octocat"}}}`)
	pc := &plugins.PluginContext{
		Inputs:  map[string]any{"user": "octocat", "plugin_activity": true},
		Data:    data,
		REST:    newREST(t, mux),
		GraphQL: mocks.NewGraphQL(t, gql),
		Now:     time.Now,
	}
	for k, v := range inputs {
		pc.Inputs[k] = v
	}
	login, _ := pc.Inputs["user"].(string)
	logger := slog.New(slog.DiscardHandler)
	pc.Provider = dataprovider.New(login, "", pc.GraphQL, pc.REST, logger, dataprovider.Options{})
	return pc
}

// runActivity runs the plugin, then the deferred fixups it queued for a
// json output, as the engine does.
func runActivity(pc *plugins.PluginContext) (any, error) {
	return runActivityFor(pc, "json")
}

// runActivityFor is runActivity for an output in format.
func runActivityFor(pc *plugins.PluginContext, format string) (any, error) {
	out, err := activity.Plugin.Run(context.Background(), pc)
	runDeferred(pc, format)
	return out, err
}

// runDeferred runs the deferred fixups queued on pc's provider for an
// output in format.
func runDeferred(pc *plugins.PluginContext, format string) {
	if deferred, ok := pc.Provider.(interface {
		RunDeferred(ctx context.Context, format string)
	}); ok {
		deferred.RunDeferred(context.Background(), format)
	}
}

// eventsBody renders an events feed page.
func eventsBody(events ...eventfeed.Event) string {
	return eventfeed.Feed(events...)
}

func ev(typ, repo string, when time.Time, public bool) eventfeed.Event {
	return eventfeed.Event{Type: typ, Repo: eventfeed.Repo{Name: repo}, CreatedAt: when.UTC(), Public: public}
}

// prEv renders a PullRequestEvent carrying a full pull request under
// payload.pull_request: its title and diff stats
// (additions/deletions/changed_files).
func prEv(repo string, when time.Time, public bool, additions, deletions, changed int) eventfeed.Event {
	e := ev("PullRequestEvent", repo, when, public)
	e.Payload = &eventfeed.Payload{PullRequest: &eventfeed.PullRequest{
		Number: 1, Title: "Add widgets", Additions: additions, Deletions: deletions, ChangedFiles: changed,
	}}
	return e
}

// prEvSummaryOnly renders a PullRequestEvent shaped like the real
// events API payload: the embedded pull_request carries only the
// summary fields (number/url/...) and NO additions/deletions/
// changed_files. This is what GitHub actually returns from
// `/users/{login}/events` — see the curl-driven discovery in #553.
func prEvSummaryOnly(repo string, when time.Time, public bool, number int) eventfeed.Event {
	e := ev("PullRequestEvent", repo, when, public)
	e.Payload = &eventfeed.Payload{PullRequest: &eventfeed.PullRequest{
		Number: number,
		URL:    "https://api.github.com/repos/" + repo + "/pulls/" + strconv.Itoa(number),
	}}
	return e
}

// prDetail renders the `/repos/{owner}/{name}/pulls/{number}` JSON body
// shape this plugin consumes.
func prDetail(additions, deletions, changed int) string {
	return `{"additions":` + strconv.Itoa(additions) +
		`,"deletions":` + strconv.Itoa(deletions) +
		`,"changed_files":` + strconv.Itoa(changed) + `}`
}

// TestRun_Normal — single page of mixed events, default inputs.
func TestRun_Normal(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	mux.OnBody(
		"/users/octocat/events",
		http.StatusOK,
		eventsBody(
			ev("PushEvent", "octocat/alpha", now.Add(-1*time.Hour), true),
			ev("PullRequestEvent", "octocat/beta", now.Add(-3*time.Hour), true),
		),
	)
	pc := newPC(t, mux, nil)
	out, err := runActivity(pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r, ok := out.(*activity.Result)
	if !ok {
		t.Fatalf("Run returned %T", out)
	}
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %+v", r)
	}
	if len(r.Events) != 2 {
		t.Fatalf("Events len = %d, want 2", len(r.Events))
	}
	// Date descending
	if r.Events[0].Date.Before(r.Events[1].Date) {
		t.Errorf("events not Date-descending: %+v", r.Events)
	}
}

// TestRun_DefaultLimit asserts the default display limit is 5 (matching
// upstream metadata) so the timeline stays short when no
// plugin_activity_limit is supplied.
func TestRun_DefaultLimit(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	evs := make([]eventfeed.Event, 0, 7)
	for i := range 7 {
		evs = append(evs, ev("PushEvent", "octocat/a", now.Add(-time.Duration(i+1)*time.Hour), true))
	}
	mux.OnBody("/users/octocat/events", http.StatusOK, eventsBody(evs...))
	pc := newPC(t, mux, nil) // no plugin_activity_limit → default
	out, _ := runActivity(pc)
	r := out.(*activity.Result)
	if len(r.Events) != 5 {
		t.Errorf("default Events len = %d, want 5", len(r.Events))
	}
}

// TestRun_NegativeLimitAndLoad_NoPanic asserts non-positive
// plugin_activity_limit / plugin_activity_load fall back to the
// defaults instead of panicking (events[:-1] slice bounds /
// make(..., 0, -1) cap out of range).
func TestRun_NegativeLimitAndLoad_NoPanic(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	mux.OnBody(
		"/users/octocat/events",
		http.StatusOK,
		eventsBody(ev("PushEvent", "octocat/a", now.Add(-1*time.Hour), true)),
	)
	pc := newPC(t, mux, map[string]any{
		"plugin_activity_limit": -1,
		"plugin_activity_load":  -1,
	})
	out, err := runActivity(pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*activity.Result)
	if len(r.Events) != 1 {
		t.Errorf("Events len = %d, want 1", len(r.Events))
	}
}

func TestRun_EventFeedErrors(t *testing.T) {
	t.Parallel()
	for status, retryable := range map[int]bool{http.StatusInternalServerError: true, http.StatusNotFound: false} {
		mux := mocks.NewRESTMux(t)
		mux.OnBody("/users/octocat/events", status, `{"message":"boom"}`)
		_, err := runActivity(newPC(t, mux, nil))
		var transient *xerrors.RetryableError
		if err == nil || errors.As(err, &transient) != retryable {
			t.Errorf("HTTP %d: got %v, want error with retryable=%v", status, err, retryable)
		}
	}
}

// TestRun_PullRequestStats asserts a PullRequestEvent surfaces the diff
// stats (files changed / additions / deletions) from
// payload.pull_request without fetching /pulls/{number}, while non-PR
// events leave Files/Lines nil.
func TestRun_PullRequestStats(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	mux.OnBody(
		"/users/octocat/events",
		http.StatusOK,
		eventsBody(
			prEv("octocat/beta", now.Add(-1*time.Hour), true, 34, 5, 2),
			ev("PushEvent", "octocat/alpha", now.Add(-2*time.Hour), true),
		),
	)
	pc := newPC(t, mux, nil)
	out, err := runActivity(pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*activity.Result)
	if len(r.Events) != 2 {
		t.Fatalf("Events len = %d, want 2", len(r.Events))
	}

	var pr, push *activity.ActivityEvent
	for i := range r.Events {
		switch r.Events[i].Type {
		case "PullRequestEvent":
			pr = &r.Events[i]
		case "PushEvent":
			push = &r.Events[i]
		}
	}
	if pr == nil || push == nil {
		t.Fatalf("missing expected events: %+v", r.Events)
	}
	if pr.Files == nil || pr.Lines == nil {
		t.Fatalf("PR event missing diff stats: %+v", pr)
	}
	if pr.Files.Changed != 2 {
		t.Errorf("Files.Changed = %d, want 2", pr.Files.Changed)
	}
	if pr.Lines.Added != 34 || pr.Lines.Deleted != 5 {
		t.Errorf("Lines = %+v, want {Added:34 Deleted:5}", pr.Lines)
	}
	if push.Files != nil || push.Lines != nil {
		t.Errorf("non-PR event should have nil Files/Lines; got Files=%+v Lines=%+v", push.Files, push.Lines)
	}
	if n := mux.Calls("/repos/octocat/beta/pulls/1"); n != 0 {
		t.Errorf("/pulls/1 calls = %d, want 0 when the payload embeds the stats", n)
	}
}

// TestRun_EventDetails asserts each event carries upstream's per-type
// fields, and that a pull request's title and author come from one
// /pulls/{number} fetch shared by its pull request and review events,
// whose payloads carry only the pull request summary.
func TestRun_EventDetails(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	withPayload := func(event eventfeed.Event, payload eventfeed.Payload) eventfeed.Event {
		event.Actor = &eventfeed.User{Login: "hubot"}
		event.Payload = &payload
		return event
	}
	mux := mocks.NewRESTMux(t)
	mux.OnBody("/users/octocat/events", http.StatusOK, eventsBody(
		withPayload(ev("PullRequestEvent", "octocat/beta", now.Add(-1*time.Hour), true), eventfeed.Payload{
			Action: "closed", PullRequest: &eventfeed.PullRequest{Number: 9},
		}),
		withPayload(ev("PullRequestReviewEvent", "octocat/beta", now.Add(-2*time.Hour), true), eventfeed.Payload{
			Action: "created", Review: &eventfeed.Review{State: "approved"}, PullRequest: &eventfeed.PullRequest{Number: 9},
		}),
		withPayload(ev("IssueCommentEvent", "octocat/beta", now.Add(-3*time.Hour), true), eventfeed.Payload{
			Action: "created",
			Issue:  &eventfeed.Authored{Number: 12, Title: "Broken build", User: eventfeed.User{Login: "reporter"}},
		}),
		withPayload(ev("PushEvent", "octocat/beta", now.Add(-4*time.Hour), true), eventfeed.Payload{Ref: "refs/heads/main"}),
		withPayload(ev("CreateEvent", "octocat/beta", now.Add(-5*time.Hour), true), eventfeed.Payload{Ref: "feature", RefType: "branch"}),
	))
	mux.OnBody("/repos/octocat/beta/pulls/9", http.StatusOK,
		`{"number":9,"title":"Add widgets","merged":true,"user":{"login":"author"},"additions":3,"deletions":1,"changed_files":2}`)
	out, err := runActivity(newPC(t, mux, nil))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	events := out.(*activity.Result).Events
	if len(events) != 5 {
		t.Fatalf("Events len = %d, want 5", len(events))
	}
	pr, review, comment, push, create := events[0], events[1], events[2], events[3], events[4]
	if pr.Action != "merged" || pr.Number != 9 || pr.Title != "Add widgets" || pr.User != "author" || pr.Files == nil {
		t.Errorf("pull request = %+v, want merged #9 Add widgets by author with diff stats", pr)
	}
	if review.Review != "approved" || review.Number != 9 || review.Title != "Add widgets" || review.User != "author" ||
		review.Action != "" || review.Files != nil {
		t.Errorf("review = %+v, want approved on #9 Add widgets by author, with no action or diff stats", review)
	}
	if comment.On != "issue" || comment.Number != 12 || comment.Title != "Broken build" || comment.User != "reporter" {
		t.Errorf("comment = %+v, want on issue #12 Broken build by reporter", comment)
	}
	if push.Branch != "main" {
		t.Errorf("push Branch = %q, want main", push.Branch)
	}
	if create.Ref == nil || *create.Ref != (activity.EventRef{Name: "feature", Type: "branch"}) {
		t.Errorf("create Ref = %+v, want branch feature", create.Ref)
	}
	for _, event := range events {
		if event.Actor != "hubot" {
			t.Errorf("%s Actor = %q, want hubot", event.Type, event.Actor)
		}
	}
	if n := mux.Calls("/repos/octocat/beta/pulls/9"); n != 1 {
		t.Errorf("/pulls/9 calls = %d, want 1 shared by the pull request and its review", n)
	}
}

// TestRun_PullRequestStats_FallbackToPRDetail asserts the plugin
// fetches PR diff stats from `/repos/{owner}/{repo}/pulls/{number}`
// when the events payload only carries the PR summary (number/url),
// which is what the real `/users/{login}/events` API returns. Without
// this fallback the rendered card shows "0 files changed ++0 --0",
// the bug pinned by issue #553.
func TestRun_PullRequestStats_FallbackToPRDetail(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	mux.OnBody(
		"/users/octocat/events",
		http.StatusOK,
		eventsBody(prEvSummaryOnly("octocat/beta", now.Add(-1*time.Hour), true, 42)),
	)
	mux.OnBody("/repos/octocat/beta/pulls/42", http.StatusOK, prDetail(34, 5, 2))
	pc := newPC(t, mux, nil)
	out, err := runActivity(pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*activity.Result)
	if len(r.Events) != 1 {
		t.Fatalf("Events len = %d, want 1", len(r.Events))
	}
	pr := r.Events[0]
	if pr.Files == nil || pr.Lines == nil {
		t.Fatalf("PR event missing diff stats after fallback: %+v", pr)
	}
	if pr.Files.Changed != 2 {
		t.Errorf("Files.Changed = %d, want 2", pr.Files.Changed)
	}
	if pr.Lines.Added != 34 || pr.Lines.Deleted != 5 {
		t.Errorf("Lines = %+v, want {Added:34 Deleted:5}", pr.Lines)
	}
}

// TestRun_PullRequestStats_OutOfOrderFeed asserts PR diff stats stay
// with their own event when the date sort reorders the feed. GitHub's
// events feed is not ordered by created_at: an event can arrive hours
// late and sit among newer ones.
func TestRun_PullRequestStats_OutOfOrderFeed(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	mux.OnBody("/users/octocat/events", http.StatusOK, eventsBody(
		prEvSummaryOnly("octocat/older", now.Add(-3*time.Hour), true, 7),
		ev("PushEvent", "octocat/push", now.Add(-2*time.Hour), true),
		prEvSummaryOnly("octocat/newer", now.Add(-1*time.Hour), true, 8),
	))
	mux.OnBody("/repos/octocat/older/pulls/7", http.StatusOK, prDetail(70, 7, 1))
	mux.OnBody("/repos/octocat/newer/pulls/8", http.StatusOK, prDetail(80, 8, 2))
	pc := newPC(t, mux, nil)
	out, err := runActivity(pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if errs := pc.Data.SnapshotErrors(); len(errs) != 0 {
		t.Errorf("Data errors = %v, want none", errs)
	}
	want := []struct {
		repo           string
		added, changed int
	}{{"octocat/newer", 80, 2}, {"octocat/push", 0, 0}, {"octocat/older", 70, 1}}
	r := out.(*activity.Result)
	if len(r.Events) != len(want) {
		t.Fatalf("Events len = %d, want %d: %+v", len(r.Events), len(want), r.Events)
	}
	for i, w := range want {
		event := r.Events[i]
		if event.Repo != w.repo {
			t.Errorf("Events[%d].Repo = %q, want %q", i, event.Repo, w.repo)
			continue
		}
		if w.added == 0 {
			if event.Lines != nil || event.Files != nil {
				t.Errorf("%s: unexpected diff stats %+v %+v", event.Repo, event.Files, event.Lines)
			}
			continue
		}
		if event.Lines == nil || event.Files == nil || event.Lines.Added != w.added || event.Files.Changed != w.changed {
			t.Errorf("%s: stats = %+v %+v, want added %d, changed %d", event.Repo, event.Files, event.Lines, w.added, w.changed)
		}
	}
}

// TestRun_PullRequestStats_FallbackFailsGracefully asserts a failing PR
// detail fetch (4xx, 5xx, transport error) does not break the whole
// plugin — the PR event is still surfaced, but with Files/Lines left
// nil so the partial skips the "N files changed" line entirely.
// Rendering "0 files changed ++0 --0" is the original #553 bug; keeping
// the stats nil is the only safe degradation path.
func TestRun_PullRequestStats_FallbackFailsGracefully(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	mux.OnBody(
		"/users/octocat/events",
		http.StatusOK,
		eventsBody(prEvSummaryOnly("octocat/beta", now.Add(-1*time.Hour), true, 42)),
	)
	mux.OnBody("/repos/octocat/beta/pulls/42", http.StatusNotFound, `{"message":"not found"}`)
	pc := newPC(t, mux, nil)
	out, err := runActivity(pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*activity.Result)
	if len(r.Events) != 1 {
		t.Fatalf("Events len = %d, want 1", len(r.Events))
	}
	// Fallback failed → Files/Lines stay nil so the partial does not
	// render the misleading "0 files changed ++0 --0" details line.
	pr := r.Events[0]
	if pr.Files != nil || pr.Lines != nil {
		t.Errorf("failed fallback should leave Files/Lines nil; got Files=%+v Lines=%+v", pr.Files, pr.Lines)
	}
}

// TestRun_VisibilityFilter asserts visibility="private" drops public
// events when repositories_private is show.
func TestRun_VisibilityFilter(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	mux.OnBody(
		"/users/octocat/events",
		http.StatusOK,
		eventsBody(
			ev("PushEvent", "octocat/pub", now.Add(-1*time.Hour), true),
			ev("PushEvent", "octocat/priv", now.Add(-2*time.Hour), false),
		),
	)
	pc := newPC(t, mux, map[string]any{
		"plugin_activity_visibility": "private",
		"repositories_private":       "show",
	})
	out, _ := runActivity(pc)
	r := out.(*activity.Result)
	if len(r.Events) != 1 {
		t.Fatalf("Events len = %d, want 1; %+v", len(r.Events), r.Events)
	}
	if r.Events[0].Repo != "octocat/priv" {
		t.Errorf("expected private repo only; got %s", r.Events[0].Repo)
	}
	if r.Events[0].Visibility != activity.VisibilityPrivate {
		t.Errorf("Visibility = %q, want %q", r.Events[0].Visibility, activity.VisibilityPrivate)
	}
}

// TestRun_VisibilityInvalidErrors asserts an unknown or non-string
// plugin_activity_visibility fails before the events feed is fetched,
// instead of silently showing private activity.
func TestRun_VisibilityInvalidErrors(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		value any
		want  string
	}{
		{"pubic", `unknown value "pubic"`},
		{true, "want a string, got bool"},
	} {
		mux := mocks.NewRESTMux(t)
		pc := newPC(t, mux, map[string]any{"plugin_activity_visibility": tc.value})
		_, err := runActivity(pc)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("visibility %v: Run error = %v, want %q", tc.value, err, tc.want)
		}
		if n := mux.TotalCalls(); n != 0 {
			t.Errorf("visibility %v: REST calls = %d, want 0 before input validation fails", tc.value, n)
		}
	}
}

// TestRun_SkippedRepositories asserts plugin_activity_skipped drops
// repositories, and that an event type in it matches nothing.
func TestRun_SkippedRepositories(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	got := runRepos(t, map[string]any{"plugin_activity_skipped": "beta, PushEvent"},
		ev("PushEvent", "octocat/alpha", now.Add(-1*time.Hour), true),
		ev("PushEvent", "octocat/beta", now.Add(-2*time.Hour), true),
	)
	if want := "octocat/alpha"; strings.Join(got, ",") != want {
		t.Errorf("repos = %v, want %s", got, want)
	}
}

func payloadEv(typ, repo string, when time.Time, payload eventfeed.Payload) eventfeed.Event {
	e := ev(typ, repo, when, true)
	e.Payload = &payload
	return e
}

func prBy(login string) eventfeed.Payload {
	return eventfeed.Payload{PullRequest: &eventfeed.PullRequest{User: &eventfeed.User{Login: login}}}
}

func issueBy(login string) eventfeed.Payload {
	return eventfeed.Payload{Issue: &eventfeed.Authored{User: eventfeed.User{Login: login}}}
}

func commitsBy(emails ...string) eventfeed.Payload {
	commits := make([]eventfeed.Commit, 0, len(emails))
	for _, email := range emails {
		commits = append(commits, eventfeed.Commit{Author: &eventfeed.CommitAuthor{Email: email}})
	}
	return eventfeed.Payload{Commits: commits}
}

// runRepos runs the plugin over events with the given inputs and a limit
// high enough to keep them all, returning the kept events' repositories.
func runRepos(t *testing.T, inputs map[string]any, events ...eventfeed.Event) []string {
	t.Helper()
	mux := mocks.NewRESTMux(t)
	mux.OnBody("/users/octocat/events", http.StatusOK, eventsBody(events...))
	in := map[string]any{"plugin_activity_limit": 50}
	for k, v := range inputs {
		in[k] = v
	}
	out, err := runActivity(newPC(t, mux, in))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*activity.Result)
	got := make([]string, 0, len(r.Events))
	for _, e := range r.Events {
		got = append(got, e.Repo)
	}
	return got
}

// TestRun_IgnoredUsers asserts plugin_activity_ignored drops events by
// the user they are about, as upstream does, and not by repository.
func TestRun_IgnoredUsers(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	at := func(i int) time.Time { return now.Add(-time.Duration(i) * time.Minute) }
	got := runRepos(t,
		map[string]any{"plugin_activity_ignored": "Bot, bot@example.com, octocat/kept-repo"},
		payloadEv("PullRequestEvent", "o/pr-by-bot", at(1), prBy("bot")),
		payloadEv("PullRequestReviewEvent", "o/review-of-bot", at(2), prBy("BOT")),
		payloadEv("PullRequestReviewCommentEvent", "o/review-comment-on-bot", at(3), prBy("bot")),
		payloadEv("IssuesEvent", "o/issue-by-bot", at(4), issueBy("bot")),
		payloadEv("IssueCommentEvent", "o/issue-comment-on-bot", at(5), issueBy("bot")),
		payloadEv("CommitCommentEvent", "o/commit-comment-by-bot", at(6), eventfeed.Payload{Comment: &eventfeed.Authored{User: eventfeed.User{Login: "bot"}}}),
		payloadEv("MemberEvent", "o/member-bot", at(7), eventfeed.Payload{Member: &eventfeed.User{Login: "bot"}}),
		payloadEv("PushEvent", "o/push-all-bot", at(8), commitsBy("Bot@example.com")),
		payloadEv("PushEvent", "o/push-mixed", at(9),
			commitsBy("bot@example.com", "me@example.com")),
		payloadEv("PushEvent", "o/push-no-commits", at(10), eventfeed.Payload{}),
		payloadEv("PullRequestEvent", "o/pr-by-me", at(11), prBy("me")),
		payloadEv("WatchEvent", "octocat/kept-repo", at(12), eventfeed.Payload{}),
	)
	want := "o/push-mixed,o/push-no-commits,o/pr-by-me,octocat/kept-repo"
	if strings.Join(got, ",") != want {
		t.Errorf("repos = %v, want %s", got, want)
	}
}

// TestRun_InheritsGlobalLists asserts the global repositories_skipped and
// users_ignored lists, including the users_ignored bot defaults, extend
// the plugin's own skipped and ignored inputs.
func TestRun_InheritsGlobalLists(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	at := func(i int) time.Time { return now.Add(-time.Duration(i) * time.Minute) }
	events := []eventfeed.Event{
		payloadEv("PullRequestEvent", "o/pr-by-dependabot", at(1), prBy("dependabot[bot]")),
		payloadEv("PullRequestEvent", "o/pr-by-renovate", at(2), prBy("renovate[bot]")),
		ev("WatchEvent", "o/globally-skipped", at(3), true),
	}
	cases := []struct {
		name   string
		inputs map[string]any
		want   string
	}{
		{
			"repositories_skipped",
			map[string]any{"repositories_skipped": "globally-skipped", "users_ignored": ""},
			"o/pr-by-dependabot,o/pr-by-renovate",
		},
		{"default users_ignored", map[string]any{}, "o/pr-by-renovate,o/globally-skipped"},
		{
			"explicit users_ignored replaces the default",
			map[string]any{"users_ignored": "Renovate[bot]"},
			"o/pr-by-dependabot,o/globally-skipped",
		},
		{
			"plugin_activity_ignored adds to users_ignored",
			map[string]any{"users_ignored": "renovate[bot]", "plugin_activity_ignored": "dependabot[bot]"},
			"o/globally-skipped",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := runRepos(t, tc.inputs, events...); strings.Join(got, ",") != tc.want {
				t.Errorf("repos = %v, want %s", got, tc.want)
			}
		})
	}
}

// TestRun_Filter asserts plugin_activity_filter keeps only the listed
// upstream categories, accepts "other" for types without a category,
// and that "all" keeps everything.
func TestRun_Filter(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	events := []eventfeed.Event{
		ev("PushEvent", "o/push", now.Add(-1*time.Minute), true),
		ev("PullRequestEvent", "o/pr", now.Add(-2*time.Minute), true),
		ev("PullRequestReviewCommentEvent", "o/comment", now.Add(-3*time.Minute), true),
		ev("DiscussionEvent", "o/other", now.Add(-4*time.Minute), true),
		ev("WatchEvent", "o/star", now.Add(-5*time.Minute), true),
		ev("SponsorshipEvent", "o/undocumented", now.Add(-6*time.Minute), true),
	}
	cases := []struct {
		name   string
		filter any
		want   string
	}{
		{"categories and other", "PR, comment, Other", "o/pr,o/comment,o/other,o/undocumented"},
		{"list input", []any{"star"}, "o/star"},
		{"all keeps everything", "push, all", "o/push,o/pr,o/comment,o/other,o/star,o/undocumented"},
		{"empty keeps everything", "", "o/push,o/pr,o/comment,o/other,o/star,o/undocumented"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := runRepos(t, map[string]any{"plugin_activity_filter": tc.filter}, events...)
			if strings.Join(got, ",") != tc.want {
				t.Errorf("repos = %v, want %s", got, tc.want)
			}
		})
	}
}

// TestRun_FilterUnknownErrors asserts an unknown plugin_activity_filter
// value fails before the feed is fetched, even alongside "all".
func TestRun_FilterUnknownErrors(t *testing.T) {
	t.Parallel()
	for _, filter := range []string{"push, PushEvent", "all, PushEvent", "PushEvent, all"} {
		mux := mocks.NewRESTMux(t)
		mux.OnBody("/users/octocat/events", http.StatusOK, eventsBody())
		pc := newPC(t, mux, map[string]any{"plugin_activity_filter": filter})
		_, err := runActivity(pc)
		if err == nil || !strings.Contains(err.Error(), `"PushEvent"`) {
			t.Errorf("filter %q: Run error = %v, want unknown filter \"PushEvent\"", filter, err)
		}
		if n := mux.Calls("/users/octocat/events"); n != 0 {
			t.Errorf("filter %q: REST calls = %d, want 0 before input validation fails", filter, n)
		}
	}
}

func TestRun_PrivateEvents(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	for _, tc := range []struct {
		name   string
		inputs map[string]any
		want   string
	}{
		{"default private mode", map[string]any{"plugin_activity_visibility": "all"}, "octocat/pub"},
		{"exclude", map[string]any{"plugin_activity_visibility": "all", "repositories_private": "exclude"}, "octocat/pub"},
		{"show", map[string]any{"plugin_activity_visibility": "all", "repositories_private": "show"}, "octocat/pub,octocat/priv"},
		{"default visibility", map[string]any{"repositories_private": "show"}, "octocat/pub,octocat/priv"},
		{"mixed case", map[string]any{"plugin_activity_visibility": " Public ", "repositories_private": "show"}, "octocat/pub"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := runRepos(t, tc.inputs,
				ev("PushEvent", "octocat/pub", now.Add(-time.Hour), true),
				ev("PushEvent", "octocat/priv", now.Add(-2*time.Hour), false),
			)
			if strings.Join(got, ",") != tc.want {
				t.Errorf("repos = %v, want %s", got, tc.want)
			}
		})
	}
}

// TestRun_PullRequestStats_DedupAcrossEvents asserts the /pulls/{n}
// fallback is called exactly once per (repo, number) even when the
// same PR surfaces through several PullRequestEvent rows (opened /
// synchronize / closed). Without dedup the activity card would burn
// 2-4x the REST budget on identical fetches.
func TestRun_PullRequestStats_DedupAcrossEvents(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	mux.OnBody(
		"/users/octocat/events",
		http.StatusOK,
		eventsBody(
			prEvSummaryOnly("octocat/beta", now.Add(-1*time.Hour), true, 42),
			prEvSummaryOnly("octocat/beta", now.Add(-2*time.Hour), true, 42),
			prEvSummaryOnly("octocat/beta", now.Add(-3*time.Hour), true, 42),
		),
	)
	mux.OnBody("/repos/octocat/beta/pulls/42", http.StatusOK, prDetail(34, 5, 2))
	pc := newPC(t, mux, nil)
	out, err := runActivity(pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*activity.Result)
	if len(r.Events) != 3 {
		t.Fatalf("Events len = %d, want 3", len(r.Events))
	}
	for i, event := range r.Events {
		if event.Files == nil || event.Lines == nil {
			t.Errorf("event[%d] missing stats: %+v", i, event)
			continue
		}
		if event.Files.Changed != 2 || event.Lines.Added != 34 || event.Lines.Deleted != 5 {
			t.Errorf("event[%d] wrong stats: %+v", i, event)
		}
	}
	if n := mux.Calls("/repos/octocat/beta/pulls/42"); n != 1 {
		t.Errorf("PR detail fetched %d times for PR #42, want 1 (dedup)", n)
	}
}

// TestRun_PullRequestStats_LimitCapsFetchBudget asserts the fallback
// fetch is bounded by the display `limit`, not the raw `load` count.
// Without the fix the worst case would burn 300 REST calls per run on
// events that get truncated away.
func TestRun_PullRequestStats_LimitCapsFetchBudget(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	// 10 distinct PR events, all eligible — limit=3 must keep the
	// fallback fetch at 3 calls, not 10.
	evs := make([]eventfeed.Event, 0, 10)
	for i := 0; i < 10; i++ {
		evs = append(evs,
			prEvSummaryOnly("octocat/beta", now.Add(-time.Duration(i+1)*time.Hour), true, 100+i))
	}
	mux.OnBody("/users/octocat/events", http.StatusOK, eventsBody(evs...))
	// Register a detail fixture for every PR so an over-fetch surfaces
	// as a higher pathCalls total, not as 404s.
	for i := 0; i < 10; i++ {
		mux.OnBody(fmt.Sprintf("/repos/octocat/beta/pulls/%d", 100+i),
			http.StatusOK, prDetail(1, 1, 1))
	}
	pc := newPC(t, mux, map[string]any{"plugin_activity_limit": 3})
	out, err := runActivity(pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*activity.Result)
	if len(r.Events) != 3 {
		t.Fatalf("Events len = %d, want 3", len(r.Events))
	}
	// Count total /pulls/ fetches across all PR numbers.
	var total int
	for i := 0; i < 10; i++ {
		total += mux.Calls(fmt.Sprintf("/repos/octocat/beta/pulls/%d", 100+i))
	}
	if total != 3 {
		t.Errorf("PR detail fetched %d times total, want 3 (one per kept event)", total)
	}
}

// TestRun_PullRequestStats_RateLimitedSurfacesAsAppendError asserts a
// rate-limited /pulls/{n} fetch records an aggregated AppendError on
// Data for each detail it leaves out, the stats and, in the JSON output,
// the title, counting the pull request once though two events concern
// it, so the #531 surface-degradation contract holds, and is not
// fetched again. The PR event itself stays surfaced with Files/Lines nil
// so the partial skips the stats line.
func TestRun_PullRequestStats_RateLimitedSurfacesAsAppendError(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	mux.OnBody(
		"/users/octocat/events",
		http.StatusOK,
		eventsBody(
			prEvSummaryOnly("octocat/beta", now.Add(-1*time.Hour), true, 42),
			prEvSummaryOnly("octocat/beta", now.Add(-2*time.Hour), true, 42),
		),
	)
	// 403 + Retry-After + X-RateLimit-* → httpx.ClassifyRateLimit (and
	// our fetcher's direct ClassifyRateLimit call) returns a
	// *httpx.RateLimitedError on the non-2xx branch.
	h := http.Header{}
	h.Set("Retry-After", "1")
	h.Set("X-RateLimit-Remaining", "0")
	h.Set("X-RateLimit-Reset", strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10))
	mux.OnHeader("/repos/octocat/beta/pulls/42",
		http.StatusForbidden, `{"message":"rate limited"}`, h)

	pc := newPC(t, mux, nil)
	out, err := runActivity(pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*activity.Result)
	if len(r.Events) != 2 {
		t.Fatalf("Events len = %d, want 2", len(r.Events))
	}
	for _, event := range r.Events {
		if event.Files != nil || event.Lines != nil {
			t.Errorf("rate-limited fetch should leave Files/Lines nil; got %+v", event)
		}
	}
	errs := pc.Data.SnapshotErrors()
	if len(errs) != 2 {
		t.Fatalf("SnapshotErrors len = %d, want 2; errors: %v", len(errs), errs)
	}
	for i, what := range []string{"PR stats", "PR titles"} {
		if !strings.Contains(errs[i].Error(), what+" unavailable for 1 PR(s)") || !strings.Contains(errs[i].Error(), "rate limit") {
			t.Errorf("error %d = %q, want %s rate limited for 1 PR", i, errs[i].Error(), what)
		}
	}
	if got := mux.Calls("/repos/octocat/beta/pulls/42"); got != 1 {
		t.Errorf("pull request fetched %d times, want 1", got)
	}
}

func TestRun_PluginDisabled_Skipped(t *testing.T) {
	t.Parallel()
	result := mocks.RunDisabledPlugin(t, activity.Plugin).(*activity.Result)
	if !result.Skipped || result.SkippedReason != "plugin disabled" {
		t.Errorf("Skipped = %v, reason = %q, want plugin disabled", result.Skipped, result.SkippedReason)
	}
}

// TestRun_UsesProviderEvents verifies the plugin reads the shared
// Provider.Events feed instead of fetching the events itself.
func TestRun_UsesProviderEvents(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	mux := mocks.NewRESTMux(t)
	pc := newPC(t, mux, map[string]any{"user": "octo-org"})
	provider := dataprovidertest.NewCountingMock()
	provider.EventsFn = func(context.Context, int) ([]plugins.Event, error) {
		return []plugins.Event{
			{Type: "PushEvent", Repo: plugins.EventRepo{Name: "octo-org/tool"}, CreatedAt: now.Add(-1 * time.Hour), Public: true},
		}, nil
	}
	pc.Provider = provider

	out, err := runActivity(pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*activity.Result)
	if len(r.Events) != 1 || r.Events[0].Repo != "octo-org/tool" {
		t.Fatalf("Events = %+v, want the single provider event", r.Events)
	}
	if n := mux.TotalCalls(); n != 0 {
		t.Errorf("events feed fetched %d times by the plugin, want 0", n)
	}
}

// TestRun_PartialEvents — activity asks the provider for its load, and a
// feed that failed part way still serves when it reaches back past the
// days window, and is still an error when it does not.
func TestRun_PartialEvents(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	feed := []plugins.Event{
		{Type: "PushEvent", Repo: plugins.EventRepo{Name: "octocat/a"}, CreatedAt: now.Add(-time.Hour), Public: true},
		{Type: "PushEvent", Repo: plugins.EventRepo{Name: "octocat/b"}, CreatedAt: now.AddDate(0, 0, -2), Public: true},
	}
	for _, tc := range []struct {
		name   string
		inputs map[string]any
		events int
	}{
		{"days reached", map[string]any{"plugin_activity_load": 100, "plugin_activity_days": 1}, 1},
		{"incomplete", map[string]any{"plugin_activity_load": 100, "plugin_activity_days": 365}, -1},
		{"no day limit", map[string]any{"plugin_activity_load": 100, "plugin_activity_days": 0}, -1},
	} {
		pc := newPC(t, mocks.NewRESTMux(t), tc.inputs)
		provider := dataprovidertest.NewCountingMock()
		provider.EventsFn = func(_ context.Context, limit int) ([]plugins.Event, error) {
			if limit != 100 {
				t.Errorf("%s: Events(limit = %d), want the load 100", tc.name, limit)
			}
			return feed, &plugins.EventsPartialError{Err: &plugins.EventsStatusError{Status: 502}}
		}
		pc.Provider = provider
		out, err := runActivity(pc)
		if tc.events < 0 {
			var retry *xerrors.RetryableError
			if !errors.As(err, &retry) {
				t.Errorf("%s: err = %v, want a retryable error", tc.name, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: Run: %v", tc.name, err)
		}
		if got := len(out.(*activity.Result).Events); got != tc.events {
			t.Errorf("%s: %d events, want %d", tc.name, got, tc.events)
		}
	}
}

// TestRun_Days — plugin_activity_days drops older events, and 0 keeps
// them all, as upstream.
func TestRun_Days(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	for _, tc := range []struct {
		days, want int
	}{{1, 1}, {0, 2}} {
		mux := mocks.NewRESTMux(t)
		mux.OnBody("/users/octocat/events", http.StatusOK, eventsBody(
			ev("PushEvent", "octocat/alpha", now.Add(-1*time.Hour), true),
			ev("PushEvent", "octocat/beta", now.AddDate(0, 0, -400), true),
		))
		out, err := runActivity(newPC(t, mux, map[string]any{"plugin_activity_days": tc.days}))
		if err != nil {
			t.Fatalf("days %d: Run: %v", tc.days, err)
		}
		if got := len(out.(*activity.Result).Events); got != tc.want {
			t.Errorf("days %d: %d events, want %d", tc.days, got, tc.want)
		}
	}
}

// TestRun_PullRequestDetailsByFormat fetches, in deferred fixups, the
// pull request behind a pull request event for its diff stats in every
// output, and the one behind a review only for its title and author,
// which only the JSON and markdown outputs show.
func TestRun_PullRequestDetailsByFormat(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	review := ev("PullRequestReviewEvent", "octocat/beta", now.Add(-2*time.Hour), true)
	review.Payload = &eventfeed.Payload{
		Action: "created", Review: &eventfeed.Review{State: "approved"}, PullRequest: &eventfeed.PullRequest{Number: 10},
	}
	for _, tc := range []struct {
		format        string
		reviewFetches int
		reviewTitle   string
	}{
		{"svg", 0, ""},
		{"json", 1, "Fix gadgets"},
		{"markdown", 1, "Fix gadgets"},
	} {
		mux := mocks.NewRESTMux(t)
		mux.OnBody("/users/octocat/events", http.StatusOK, eventsBody(
			prEvSummaryOnly("octocat/beta", now.Add(-1*time.Hour), true, 9),
			review,
		))
		mux.OnBody("/repos/octocat/beta/pulls/9", http.StatusOK,
			`{"number":9,"title":"Add widgets","user":{"login":"author"},"additions":3,"deletions":1,"changed_files":2}`)
		mux.OnBody("/repos/octocat/beta/pulls/10", http.StatusOK,
			`{"number":10,"title":"Fix gadgets","user":{"login":"author"},"additions":1,"deletions":1,"changed_files":1}`)
		pc := newPC(t, mux, nil)
		out, err := activity.Plugin.Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if got := mux.Calls("/repos/octocat/beta/pulls/9") + mux.Calls("/repos/octocat/beta/pulls/10"); got != 0 {
			t.Errorf("%s: %d pull request fetches during Run, want none before the deferred fixups", tc.format, got)
		}
		runDeferred(pc, tc.format)
		events := out.(*activity.Result).Events
		if pr := events[0]; pr.Files == nil || pr.Files.Changed != 2 || pr.Title != "Add widgets" {
			t.Errorf("%s: pull request = %+v, want Add widgets with diff stats", tc.format, pr)
		}
		if got := mux.Calls("/repos/octocat/beta/pulls/10"); got != tc.reviewFetches || events[1].Title != tc.reviewTitle {
			t.Errorf("%s: review fetched %d times, title %q; want %d, %q", tc.format, got, events[1].Title, tc.reviewFetches, tc.reviewTitle)
		}
	}
}
