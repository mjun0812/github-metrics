package dataprovider_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/testutil/eventfeed"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

func newEventsProvider(t *testing.T, login string, gqlTransport http.RoundTripper, mux *githubapi.MockTransport) *dataprovider.Provider {
	t.Helper()
	return newEventsProviderWithLogger(t, login, gqlTransport, mux, nil)
}

func newEventsProviderWithLogger(
	t *testing.T, login string, gqlTransport http.RoundTripper, mux *githubapi.MockTransport, logger *slog.Logger,
) *dataprovider.Provider {
	t.Helper()
	return newEventsProviderWithOpts(t, login, gqlTransport, mux, logger, dataprovider.Options{})
}

func newEventsProviderWithOpts(
	t *testing.T, login string, gqlTransport http.RoundTripper, mux *githubapi.MockTransport, logger *slog.Logger, opts dataprovider.Options,
) *dataprovider.Provider {
	t.Helper()
	rest, err := githubapi.NewREST(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost",
		httpx.Options{Transport: mux, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	gql := mocks.NewUserGraphQL(t, login)
	if gqlTransport != nil {
		gql, err = githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{
			Transport:      gqlTransport,
			DisableRetries: true,
		})
		if err != nil {
			t.Fatalf("NewGraphQL: %v", err)
		}
	}
	return dataprovider.New(login, "", gql, rest, logger, opts)
}

func eventCalls(mux *githubapi.MockTransport, path string) int {
	count := 0
	for _, c := range mux.Calls() {
		if c.Path == path {
			count++
		}
	}
	return count
}

var eventTime = time.Date(2026, 5, 15, 14, 30, 0, 0, time.UTC)

func pushEvent(repo string) eventfeed.Event {
	return eventfeed.Event{
		Type: "PushEvent", Repo: eventfeed.Repo{Name: repo}, CreatedAt: eventTime, Public: true,
		Payload: &eventfeed.Payload{Ref: "refs/heads/main", Before: "b0", Head: "h1"},
	}
}

func TestEvents_UserFeedDecodesPayloads(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	mux := githubapi.NewMockTransport()
	pushFixture := pushEvent("octocat/a")
	pushFixture.Payload.Commits = []eventfeed.Commit{{}, {SHA: "c1"}, {}, {SHA: "c2"}}
	mux.SetJSON("GET", "/users/octocat/events", eventfeed.Feed(
		pushFixture,
		eventfeed.Event{
			Type: "PullRequestEvent", Repo: eventfeed.Repo{Name: "octocat/b"}, CreatedAt: eventTime.Add(-90 * time.Minute),
			Payload: &eventfeed.Payload{PullRequest: &eventfeed.PullRequest{Number: 7, Additions: 3, Deletions: 1, ChangedFiles: 2}},
		},
	))
	p := newEventsProvider(t, "octocat", tr, mux)

	got, err := p.Events(context.Background(), 0)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	push := got[0]
	if push.Type != "PushEvent" || push.Repo.Name != "octocat/a" || !push.Public ||
		push.BeforeSHA != "b0" || push.HeadSHA != "h1" || strings.Join(push.CommitSHAs, ",") != "c1,c2" {
		t.Errorf("push = %+v, want octocat/a b0..h1 with commits c1,c2", push)
	}
	if push.CreatedAt.IsZero() || push.PullRequest != nil {
		t.Errorf("push CreatedAt/PullRequest = %v/%v", push.CreatedAt, push.PullRequest)
	}
	pr := got[1]
	want := plugins.EventPullRequest{Number: 7, Additions: 3, Deletions: 1, ChangedFiles: 2}
	if pr.Public || pr.PullRequest == nil || *pr.PullRequest != want {
		t.Errorf("pull request event = %+v (%+v), want private with %+v", pr, pr.PullRequest, want)
	}
}

// TestEvents_HidePrivateRemovesNames asserts that with HidePrivate the
// repository of an event that is not public reaches plugins by ID and
// skipping inputs only, while a public one keeps its name.
func TestEvents_HidePrivateRemovesNames(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	mux := githubapi.NewMockTransport()
	private := pushEvent("octocat/secret")
	private.Repo.ID, private.Public = 42, false
	mux.SetJSON("GET", "/users/octocat/events", eventfeed.Feed(pushEvent("octocat/a"), private))
	p := newEventsProviderWithOpts(t, "octocat", tr, mux, nil, dataprovider.Options{
		HidePrivate: true,
		SkippedBy:   func(name string) []string { return []string{"skipped:" + name} },
	})

	got, err := p.Events(context.Background(), 0)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Repo.Name != "octocat/a" || got[0].Repo.Hidden != nil {
		t.Errorf("public event repo = %+v, want octocat/a by name", got[0].Repo)
	}
	hidden := got[1].Repo
	if hidden.Name != "" || hidden.Hidden == nil || hidden.Hidden.ID != "42" ||
		!slices.Equal(hidden.Hidden.SkippedBy, []string{"skipped:octocat/secret"}) {
		t.Errorf("private event repo = %+v (%+v), want no name, ID 42 and the inputs skipping octocat/secret", hidden, hidden.Hidden)
	}
	if got[1].HeadSHA != "h1" {
		t.Errorf("private event HeadSHA = %q, want the payload kept", got[1].HeadSHA)
	}
	if got[0].Details.Ref != "refs/heads/main" {
		t.Errorf("public event Details = %+v, want its ref kept", got[0].Details)
	}
	if got[1].Details != (plugins.EventDetails{}) {
		t.Errorf("private event Details = %+v, want none: its refs, titles and names identify the repository", got[1].Details)
	}
}

// TestEvents_DecodesDetails verifies the actor and the payload fields
// that name what each event acted on reach plugins.Event.
func TestEvents_DecodesDetails(t *testing.T) {
	t.Parallel()
	actor := &eventfeed.User{Login: "hubot"}
	ev := func(typ string, payload eventfeed.Payload) eventfeed.Event {
		return eventfeed.Event{Type: typ, Repo: eventfeed.Repo{Name: "octocat/a"}, CreatedAt: eventTime, Actor: actor, Payload: &payload}
	}
	mux := githubapi.NewMockTransport()
	mux.SetJSON("GET", "/users/octocat/events", eventfeed.Feed(
		ev("IssueCommentEvent", eventfeed.Payload{
			Action: "created",
			Issue:  &eventfeed.Authored{Number: 12, Title: "Broken build", User: eventfeed.User{Login: "reporter"}},
		}),
		ev("PullRequestReviewEvent", eventfeed.Payload{
			Action:      "created",
			Review:      &eventfeed.Review{State: "approved"},
			PullRequest: &eventfeed.PullRequest{Number: 9},
		}),
		ev("PullRequestEvent", eventfeed.Payload{
			Action:      "closed",
			PullRequest: &eventfeed.PullRequest{Number: 8, Title: "Add widgets", Merged: true},
		}),
		ev("CreateEvent", eventfeed.Payload{Ref: "feature", RefType: "branch"}),
		ev("ReleaseEvent", eventfeed.Payload{Action: "published", Release: &eventfeed.Release{TagName: "v1.2.0"}}),
		ev("ForkEvent", eventfeed.Payload{Forkee: &eventfeed.Forkee{FullName: "hubot/a"}}),
	))
	p := newEventsProvider(t, "octocat", nil, mux)

	got, err := p.Events(context.Background(), 0)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(got) != 6 {
		t.Fatalf("len = %d, want 6", len(got))
	}
	for _, event := range got {
		if event.Actor != "hubot" {
			t.Errorf("%s Actor = %q, want hubot", event.Type, event.Actor)
		}
	}
	comment := got[0].Details
	if comment.Action != "created" || comment.Issue == nil || *comment.Issue != (plugins.EventIssue{Number: 12, Title: "Broken build"}) {
		t.Errorf("issue comment Details = %+v (%+v), want created on #12 Broken build", comment, comment.Issue)
	}
	if got[0].IssueAuthor != "reporter" {
		t.Errorf("issue comment IssueAuthor = %q, want reporter", got[0].IssueAuthor)
	}
	if review := got[1].Details; review.ReviewState != "approved" || got[1].PullRequest == nil || got[1].PullRequest.Number != 9 {
		t.Errorf("review = %+v (%+v), want approved on #9", review, got[1].PullRequest)
	}
	if pr := got[2].PullRequest; got[2].Details.Action != "closed" || pr == nil || pr.Title != "Add widgets" || !pr.Merged {
		t.Errorf("pull request = %+v (%+v), want closed and merged Add widgets", got[2].Details, pr)
	}
	if create := got[3].Details; create.Ref != "feature" || create.RefType != "branch" {
		t.Errorf("create Details = %+v, want branch feature", create)
	}
	if release := got[4].Details; release.Action != "published" || release.ReleaseName != "v1.2.0" {
		t.Errorf("release Details = %+v, want published v1.2.0, named by its tag", release)
	}
	if fork := got[5].Details; fork.Forkee != "hubot/a" {
		t.Errorf("fork Details = %+v, want forkee hubot/a", fork)
	}
}

// TestEvents_DecodesIgnoreFields verifies the payload users and commit
// emails plugin_activity_ignored matches on reach plugins.Event.
func TestEvents_DecodesIgnoreFields(t *testing.T) {
	t.Parallel()
	ev := func(typ string, payload eventfeed.Payload) eventfeed.Event {
		return eventfeed.Event{Type: typ, Repo: eventfeed.Repo{Name: "octocat/a"}, CreatedAt: eventTime, Payload: &payload}
	}
	mux := githubapi.NewMockTransport()
	mux.SetJSON("GET", "/users/octocat/events", eventfeed.Feed(
		ev("PushEvent", eventfeed.Payload{Commits: []eventfeed.Commit{
			{SHA: "c1", Author: &eventfeed.CommitAuthor{Email: "a@example.com"}},
			{Author: &eventfeed.CommitAuthor{Email: "b@example.com"}},
		}}),
		ev("PullRequestReviewEvent", eventfeed.Payload{
			PullRequest: &eventfeed.PullRequest{Number: 3, User: &eventfeed.User{Login: "pr-author"}},
		}),
		ev("IssueCommentEvent", eventfeed.Payload{Issue: &eventfeed.Authored{User: eventfeed.User{Login: "issue-author"}}}),
		ev("CommitCommentEvent", eventfeed.Payload{Comment: &eventfeed.Authored{User: eventfeed.User{Login: "commenter"}}}),
		ev("MemberEvent", eventfeed.Payload{Member: &eventfeed.User{Login: "new-member"}}),
	))
	p := newEventsProvider(t, "octocat", nil, mux)

	got, err := p.Events(context.Background(), 0)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(got) != 5 {
		t.Fatalf("len = %d, want 5", len(got))
	}
	push, review, issueComment, commitComment, member := got[0], got[1], got[2], got[3], got[4]
	if strings.Join(push.CommitEmails, ",") != "a@example.com,b@example.com" || strings.Join(push.CommitSHAs, ",") != "c1" {
		t.Errorf("push CommitEmails = %q, Commits = %q; want every commit's email and only non-empty SHAs",
			push.CommitEmails, push.CommitSHAs)
	}
	if pr := review.PullRequest; pr == nil || pr.Number != 3 || pr.Author != "pr-author" {
		t.Errorf("review PullRequest = %+v, want #3 by pr-author", pr)
	}
	if issueComment.IssueAuthor != "issue-author" {
		t.Errorf("IssueAuthor = %q, want issue-author", issueComment.IssueAuthor)
	}
	if commitComment.CommentAuthor != "commenter" {
		t.Errorf("CommentAuthor = %q, want commenter", commitComment.CommentAuthor)
	}
	if member.Member != "new-member" {
		t.Errorf("Member = %q, want new-member", member.Member)
	}
	for _, e := range got {
		if e.Type != plugins.EventTypeIssueComment && e.IssueAuthor != "" {
			t.Errorf("%s: IssueAuthor = %q, want empty", e.Type, e.IssueAuthor)
		}
	}
}

func TestEvents_UndocumentedTypeIsOtherAndWarnsOnce(t *testing.T) {
	t.Parallel()
	sponsor := eventfeed.Event{Type: "SponsorshipEvent", Repo: eventfeed.Repo{Name: "octocat/a"}, CreatedAt: eventTime, Public: true}
	mux := githubapi.NewMockTransport()
	mux.SetJSON("GET", "/users/octocat/events", eventfeed.Feed(sponsor, pushEvent("octocat/a"), sponsor))
	var buf bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
	p := newEventsProviderWithLogger(t, "octocat", nil, mux, logger)

	got, err := p.Events(context.Background(), 0)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	want := []plugins.EventType{plugins.EventTypeOther, plugins.EventTypePush, plugins.EventTypeOther}
	if len(got) != len(want) {
		t.Fatalf("len = %d, want %d", len(got), len(want))
	}
	for i, e := range got {
		if e.Type != want[i] {
			t.Errorf("got[%d].Type = %q, want %q", i, e.Type, want[i])
		}
	}
	if got[0].Repo.Name != "octocat/a" {
		t.Errorf("Other event lost its repo: %+v", got[0])
	}
	log := buf.String()
	if n := strings.Count(log, "undocumented event type"); n != 1 {
		t.Errorf("warnings = %d, want 1; log:\n%s", n, log)
	}
	if !strings.Contains(log, "SponsorshipEvent") {
		t.Errorf("warning does not name the type; log:\n%s", log)
	}
}

// TestEvents_OrganizationUsesOrgFeed verifies an organization profile
// reads /orgs/{login}/events: the /users/{login}/events feed of an
// organization is empty because events are attributed to its members.
func TestEvents_OrganizationUsesOrgFeed(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", `{"data": {"user": null}}`)
	tr.setResponse("Organization", orgResponseBody)
	mux := githubapi.NewMockTransport()
	mux.SetJSON("GET", "/users/octoorg/events", eventfeed.Feed())
	mux.SetJSON("GET", "/orgs/octoorg/events", eventfeed.Feed(pushEvent("octoorg/tool")))
	p := newEventsProvider(t, "octoorg", tr, mux)

	got, err := p.Events(context.Background(), 0)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(got) != 1 || got[0].Repo.Name != "octoorg/tool" {
		t.Fatalf("Events = %+v, want the single org feed event", got)
	}
	if n := eventCalls(mux, "/users/octoorg/events"); n != 0 {
		t.Errorf("/users/octoorg/events called %d times, want 0", n)
	}
}

func TestEvents_ProfileErrorFallsBackToUserFeed(t *testing.T) {
	t.Parallel()
	mux := githubapi.NewMockTransport()
	mux.SetJSON("GET", "/users/octocat/events", eventfeed.Feed(pushEvent("octocat/a")))
	p := newEventsProvider(t, "octocat", nil, mux)

	got, err := p.Events(context.Background(), 0)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(got) != 1 {
		t.Fatalf("len = %d, want 1", len(got))
	}
}

// TestEvents_CanceledOrgLookupKeepsOrgFeed verifies a request canceled
// during the profile lookup does not fix the feed to the user feed, so
// a later request still reads the organization's feed.
func TestEvents_CanceledOrgLookupKeepsOrgFeed(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", `{"data": {"user": null}}`)
	tr.setResponse("Organization", orgResponseBody)
	mux := githubapi.NewMockTransport()
	mux.SetJSON("GET", "/users/octoorg/events", eventfeed.Feed())
	mux.SetJSON("GET", "/orgs/octoorg/events", eventfeed.Feed(pushEvent("octoorg/tool")))
	provider := newEventsProvider(t, "octoorg", tr, mux)

	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := provider.Events(canceled, 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled Events err = %v, want context.Canceled", err)
	}

	got, err := provider.Events(context.Background(), 0)
	if err != nil {
		t.Fatalf("Events: %v", err)
	}
	if len(got) != 1 || got[0].Repo.Name != "octoorg/tool" {
		t.Fatalf("Events = %+v, want the single org feed event", got)
	}
	if calls := eventCalls(mux, "/users/octoorg/events"); calls != 0 {
		t.Errorf("/users/octoorg/events called %d times, want 0", calls)
	}
}

func TestEvents_StopsAtThreePages(t *testing.T) {
	t.Parallel()
	page := make([]eventfeed.Event, 100)
	for i := range page {
		page[i] = pushEvent("octocat/a")
	}
	for _, limit := range []int{0, math.MaxInt} {
		mux := githubapi.NewMockTransport()
		mux.SetJSON("GET", "/users/octocat/events", eventfeed.Feed(page...))
		provider := newEventsProvider(t, "octocat", nil, mux)
		got, err := provider.Events(context.Background(), limit)
		if err != nil {
			t.Fatalf("Events(%d): %v", limit, err)
		}
		if calls := eventCalls(mux, "/users/octocat/events"); len(got) != 300 || calls != 3 {
			t.Errorf("Events(%d): %d events in %d calls, want 300 in 3", limit, len(got), calls)
		}
	}
}

func TestEvents_UnprocessableEndsFeed(t *testing.T) {
	t.Parallel()
	mux := githubapi.NewMockTransport()
	mux.Set("GET", "/users/octocat/events", githubapi.MockResponse{Status: http.StatusUnprocessableEntity})
	p := newEventsProvider(t, "octocat", nil, mux)

	got, err := p.Events(context.Background(), 0)
	if err != nil {
		t.Fatalf("Events: %v, want the 422 page ceiling to end the feed", err)
	}
	if len(got) != 0 {
		t.Errorf("len = %d, want 0", len(got))
	}
}

func TestEvents_StatusError(t *testing.T) {
	t.Parallel()
	mux := githubapi.NewMockTransport()
	mux.Set("GET", "/users/octocat/events", githubapi.MockResponse{Status: http.StatusNotFound})
	p := newEventsProvider(t, "octocat", nil, mux)

	_, err := p.Events(context.Background(), 0)
	var statusErr *plugins.EventsStatusError
	if !errors.As(err, &statusErr) || statusErr.Status != http.StatusNotFound {
		t.Fatalf("err = %v, want *plugins.EventsStatusError{404}", err)
	}
}

func TestEvents_FetchedOnce(t *testing.T) {
	t.Parallel()
	mux := githubapi.NewMockTransport()
	mux.SetJSON("GET", "/users/octocat/events", eventfeed.Feed(pushEvent("octocat/a")))
	p := newEventsProvider(t, "octocat", nil, mux)

	for range 3 {
		if _, err := p.Events(context.Background(), 0); err != nil {
			t.Fatalf("Events: %v", err)
		}
	}
	if n := eventCalls(mux, "/users/octocat/events"); n != 1 {
		t.Errorf("events fetched %d times, want 1", n)
	}
}

// pageFailTransport serves a full first events page and answers every
// later page with status.
type pageFailTransport struct {
	status int
	calls  int
}

func (p *pageFailTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	p.calls++
	page := make([]eventfeed.Event, 100)
	for i := range page {
		page[i] = pushEvent("octocat/a")
	}
	body, status := eventfeed.Feed(page...), http.StatusOK
	if req.URL.Query().Get("page") != "1" {
		body, status = `{"message":"unavailable"}`, p.status
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

// TestEvents_LaterPageFailureKeepsEarlierPages — a failure after the
// first page returns the events already fetched with a partial error
// that still carries the cause, and every caller shares that outcome.
func TestEvents_LaterPageFailureKeepsEarlierPages(t *testing.T) {
	t.Parallel()
	tr := &pageFailTransport{status: http.StatusBadGateway}
	rest, err := githubapi.NewREST(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost",
		httpx.Options{Transport: tr, DisableRetries: true})
	if err != nil {
		t.Fatal(err)
	}
	p := dataprovider.New("octocat", "", mocks.NewUserGraphQL(t, "octocat"), rest, nil, dataprovider.Options{})
	for range 2 {
		got, err := p.Events(context.Background(), 0)
		var partial *plugins.EventsPartialError
		if !errors.As(err, &partial) || !strings.Contains(err.Error(), "page=2") {
			t.Fatalf("err = %v, want a partial error carrying the page 2 failure", err)
		}
		if len(got) != 100 {
			t.Errorf("len = %d, want the 100 events of page 1", len(got))
		}
	}
	if tr.calls != 2 {
		t.Errorf("requests = %d, want 2 (one fetch shared by both callers)", tr.calls)
	}
}

// TestEvents_FirstPageFailureReturnsNoEvents — with nothing fetched the
// error is returned as is.
func TestEvents_FirstPageFailureReturnsNoEvents(t *testing.T) {
	t.Parallel()
	mux := githubapi.NewMockTransport()
	mux.Set("GET", "/users/octocat/events", githubapi.MockResponse{Status: http.StatusBadGateway})
	p := newEventsProvider(t, "octocat", nil, mux)

	got, err := p.Events(context.Background(), 0)
	var partial *plugins.EventsPartialError
	if err == nil || errors.As(err, &partial) || got != nil {
		t.Fatalf("Events = %d events, %v; want none and a plain error", len(got), err)
	}
}

// TestEvents_FetchesOnlyPagesNeeded — a request fetches only the pages
// its count needs, and a later request for more fetches only the rest.
func TestEvents_FetchesOnlyPagesNeeded(t *testing.T) {
	t.Parallel()
	page := make([]eventfeed.Event, 100)
	for i := range page {
		page[i] = pushEvent("octocat/a")
	}
	mux := githubapi.NewMockTransport()
	mux.SetJSON("GET", "/users/octocat/events", eventfeed.Feed(page...))
	provider := newEventsProvider(t, "octocat", nil, mux)

	for _, tc := range []struct{ limit, events, requests int }{
		{200, 200, 2},
		{150, 150, 2},
		{300, 300, 3},
		{0, 300, 3},
	} {
		got, err := provider.Events(context.Background(), tc.limit)
		if err != nil {
			t.Fatalf("Events(%d): %v", tc.limit, err)
		}
		if len(got) != tc.events {
			t.Errorf("Events(%d) = %d events, want %d", tc.limit, len(got), tc.events)
		}
		if n := eventCalls(mux, "/users/octocat/events"); n != tc.requests {
			t.Errorf("after Events(%d): %d pages fetched, want %d", tc.limit, n, tc.requests)
		}
	}
}

// TestEvents_FailureOnlyForRequestsThatNeedThePage — a failed page is
// reported only to requests that need it, and is not fetched again.
func TestEvents_FailureOnlyForRequestsThatNeedThePage(t *testing.T) {
	t.Parallel()
	tr := &pageFailTransport{status: http.StatusBadGateway}
	rest, err := githubapi.NewREST(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost",
		httpx.Options{Transport: tr, DisableRetries: true})
	if err != nil {
		t.Fatal(err)
	}
	p := dataprovider.New("octocat", "", mocks.NewUserGraphQL(t, "octocat"), rest, nil, dataprovider.Options{})
	ctx := context.Background()
	if got, err := p.Events(ctx, 100); err != nil || len(got) != 100 {
		t.Fatalf("Events(100) = %d events, %v; want page 1 without error", len(got), err)
	}
	for range 2 {
		got, err := p.Events(ctx, 200)
		var partial *plugins.EventsPartialError
		if !errors.As(err, &partial) || len(got) != 100 {
			t.Fatalf("Events(200) = %d events, %v; want page 1 and a partial error", len(got), err)
		}
	}
	if got, err := p.Events(ctx, 50); err != nil || len(got) != 50 {
		t.Errorf("Events(50) = %d events, %v; want 50 without error", len(got), err)
	}
	if tr.calls != 2 {
		t.Errorf("requests = %d, want 2 (the failed page is not retried)", tr.calls)
	}
}

// TestEvents_ConcurrentRequestsShareFetches — concurrent requests of
// different sizes fetch each page once.
func TestEvents_ConcurrentRequestsShareFetches(t *testing.T) {
	t.Parallel()
	page := make([]eventfeed.Event, 100)
	for i := range page {
		page[i] = pushEvent("octocat/a")
	}
	mux := githubapi.NewMockTransport()
	mux.SetJSON("GET", "/users/octocat/events", eventfeed.Feed(page...))
	p := newEventsProvider(t, "octocat", nil, mux)

	var wg sync.WaitGroup
	for _, limit := range []int{100, 200, 300, 200, 0} {
		wg.Go(func() {
			got, err := p.Events(context.Background(), limit)
			want := limit
			if limit == 0 {
				want = 300
			}
			if err != nil || len(got) != want {
				t.Errorf("Events(%d) = %d events, %v", limit, len(got), err)
			}
		})
	}
	wg.Wait()
	if n := eventCalls(mux, "/users/octocat/events"); n != 3 {
		t.Errorf("pages fetched = %d, want 3", n)
	}
}
