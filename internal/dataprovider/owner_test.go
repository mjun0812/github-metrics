package dataprovider_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// ownerReposBody holds alpha (3 watchers, 5 stargazers), beta (1
// watcher) and the fork gamma (2 watchers), which the totals leave out.
// With tokenOwner set the owner watches and starred alpha, ignores beta
// and watches gamma.
func ownerReposBody(tokenOwner bool) string {
	fields := func(subscription string, starred bool) string {
		if !tokenOwner {
			return ""
		}
		if starred {
			return `,"viewerSubscription":"` + subscription + `","viewerHasStarred":true`
		}
		return `,"viewerSubscription":"` + subscription + `","viewerHasStarred":false`
	}
	return `{"data":{"user":{"repositories":{"totalCount":3,"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[
	{"id":"R1","name":"alpha","nameWithOwner":"octocat/alpha","url":"https://example.invalid/alpha","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":5,"forkCount":0,"watchers":{"totalCount":3}` + fields("SUBSCRIBED", true) + `},
	{"id":"R2","name":"beta","nameWithOwner":"octocat/beta","url":"https://example.invalid/beta","isPrivate":false,"isFork":false,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":0,"forkCount":0,"watchers":{"totalCount":1}` + fields("IGNORED", false) + `},
	{"id":"R3","name":"gamma","nameWithOwner":"octocat/gamma","url":"https://example.invalid/gamma","isPrivate":false,"isFork":true,"createdAt":"2020-01-01T00:00:00Z","stargazerCount":0,"forkCount":0,"watchers":{"totalCount":2}` + fields("SUBSCRIBED", false) + `}
]}}}}`
}

// The user watches alpha, the fork gamma and a repository of someone
// else, and starred alpha and a repository of someone else.
const (
	ownerWatchingBody = `{"data":{"user":{"watching":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[
	{"nameWithOwner":"octocat/alpha"},{"nameWithOwner":"octocat/gamma"},{"nameWithOwner":"hubot/alpha"}]}}}}`
	ownerStarredBody = `{"data":{"user":{"starredRepositories":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[
	{"nameWithOwner":"hubot/beta"},{"nameWithOwner":"octocat/alpha"}]}}}}`
)

// ownerTransport answers each GraphQL operation with a fixed body and
// records the request bodies by operation.
type ownerTransport struct {
	mu       sync.Mutex
	bodies   map[string]string
	requests map[string][]string
	order    []string
}

func newOwnerTransport(tokenOwner bool) *ownerTransport {
	user := userResponseBody
	if tokenOwner {
		user = strings.Replace(user, `"login": "octocat",`, `"login": "octocat", "ownsToken": true,`, 1)
	}
	return &ownerTransport{
		bodies: map[string]string{
			"User":             user,
			"UserRepositories": ownerReposBody(tokenOwner),
			"UserWatching":     ownerWatchingBody,
			"UserStarredNames": ownerStarredBody,
		},
		requests: map[string][]string{},
	}
}

func (o *ownerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	raw, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	op := operationName(string(raw))
	o.mu.Lock()
	o.requests[op] = append(o.requests[op], string(raw))
	o.order = append(o.order, op)
	body, ok := o.bodies[op]
	o.mu.Unlock()
	if !ok {
		return nil, fmt.Errorf("unexpected operation %q", op)
	}
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	return &http.Response{
		StatusCode: http.StatusOK,
		Body:       io.NopCloser(strings.NewReader(body)),
		Header:     header,
		Request:    req,
	}, nil
}

func (o *ownerTransport) sent(op string) []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.requests[op]
}

// newLoggedProvider is newProviderWithOpts logging to logger.
func newLoggedProvider(t *testing.T, transport http.RoundTripper, logger *slog.Logger, opts dataprovider.Options) *dataprovider.Provider {
	t.Helper()
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{Transport: transport, DisableRetries: true})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return dataprovider.New("octocat", "", gql, mocks.NewEmptyREST(t), logger, opts)
}

// TestProvider_OwnerLeftOutWithOwnToken leaves the owner's watches
// and stars of the counted repositories out of the totals from the
// viewer fields of the repository pages, with no further request.
func TestProvider_OwnerLeftOutWithOwnToken(t *testing.T) {
	t.Parallel()
	transport := newOwnerTransport(true)
	prov := newProviderWithOpts(t, transport, dataprovider.Options{})
	if !plugins.RendersTokenOwner(context.Background(), prov) {
		t.Fatal("RendersTokenOwner = false, want true for the token's own user")
	}
	summary, err := prov.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	prov.RefineRepositorySummary(context.Background())
	if summary.Watchers != 3 || summary.Stargazers != 4 {
		t.Errorf("Watchers/Stargazers = %d/%d, want 3/4 without the owner", summary.Watchers, summary.Stargazers)
	}
	pages := transport.sent("UserRepositories")
	if len(pages) != 1 || !strings.Contains(pages[0], `"tokenOwner":true`) {
		t.Errorf("UserRepositories requests = %v, want one asking for the viewer fields", pages)
	}
	for _, op := range []string{"UserWatching", "UserStarredNames"} {
		if got := transport.sent(op); len(got) != 0 {
			t.Errorf("%s requested %d times, want none with the user's own token", op, len(got))
		}
	}
}

// TestProvider_OwnerLeftOutWithOtherToken leaves the owner out of the
// totals in deferred fixups: plugins read the per-repository sums, then
// RunDeferred lists what the user watches, then what they starred, and
// leaves the counted repositories among them out.
func TestProvider_OwnerLeftOutWithOtherToken(t *testing.T) {
	t.Parallel()
	transport := newOwnerTransport(false)
	var logs bytes.Buffer
	prov := newLoggedProvider(t, transport, slog.New(slog.NewTextHandler(&logs, nil)), dataprovider.Options{})
	if plugins.RendersTokenOwner(context.Background(), prov) {
		t.Fatal("RendersTokenOwner = true, want false for another user")
	}
	summary, err := prov.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	prov.RefineRepositorySummary(context.Background())
	if summary.Watchers != 4 || summary.Stargazers != 5 ||
		summary.OwnerWatches != plugins.OwnerCountsKept || summary.OwnerStars != plugins.OwnerCountsKept {
		t.Errorf("before RunDeferred Watchers/Stargazers = %d/%d (%v/%v), want the sums 4/5, both kept",
			summary.Watchers, summary.Stargazers, summary.OwnerWatches, summary.OwnerStars)
	}
	if pages := transport.sent("UserRepositories"); len(pages) != 1 || !strings.Contains(pages[0], `"tokenOwner":false`) {
		t.Errorf("UserRepositories requests = %v, want one without the viewer fields", pages)
	}
	prov.RunDeferred(context.Background(), "svg")
	prov.RunDeferred(context.Background(), "svg")
	if summary.Watchers != 3 || summary.Stargazers != 4 ||
		summary.OwnerWatches != plugins.OwnerCountsRemoved || summary.OwnerStars != plugins.OwnerCountsRemoved {
		t.Errorf("Watchers/Stargazers = %d/%d (%v/%v), want 3/4, both removed",
			summary.Watchers, summary.Stargazers, summary.OwnerWatches, summary.OwnerStars)
	}
	transport.mu.Lock()
	order := strings.Join(transport.order[2:], ",") // after User and UserRepositories
	transport.mu.Unlock()
	if order != "UserWatching,UserStarredNames" {
		t.Errorf("deferred requests = %s, want UserWatching,UserStarredNames", order)
	}
	if strings.Contains(logs.String(), "level=WARN") {
		t.Errorf("warned with every listing complete:\n%s", logs.String())
	}
}

// TestProvider_OwnerFixupFails keeps the totals as collected and marks
// them incomplete when the deferred listings fail.
func TestProvider_OwnerFixupFails(t *testing.T) {
	t.Parallel()
	transport := newOwnerTransport(false)
	transport.bodies["UserWatching"] = `{"errors":[{"message":"API rate limit exceeded"}]}`
	transport.bodies["UserStarredNames"] = `{"errors":[{"message":"API rate limit exceeded"}]}`
	prov := newProviderWithOpts(t, transport, dataprovider.Options{})
	summary, err := prov.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	prov.RefineRepositorySummary(context.Background())
	prov.RunDeferred(context.Background(), "svg")
	if summary.Watchers != 4 || summary.Stargazers != 5 ||
		summary.OwnerWatches != plugins.OwnerCountsIncomplete || summary.OwnerStars != plugins.OwnerCountsIncomplete {
		t.Errorf("Watchers/Stargazers = %d/%d (%v/%v), want the sums 4/5, both incomplete",
			summary.Watchers, summary.Stargazers, summary.OwnerWatches, summary.OwnerStars)
	}
}

// TestProvider_OwnerListMissing keeps the totals and marks them
// incomplete when GitHub answers without the list of what the user
// watches or starred.
func TestProvider_OwnerListMissing(t *testing.T) {
	t.Parallel()
	transport := newOwnerTransport(false)
	transport.bodies["UserWatching"] = `{"data":{"user":null}}`
	transport.bodies["UserStarredNames"] = `{"data":{"user":{"starredRepositories":null}}}`
	prov := newProviderWithOpts(t, transport, dataprovider.Options{})
	summary, err := prov.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	prov.RefineRepositorySummary(context.Background())
	prov.RunDeferred(context.Background(), "svg")
	if summary.Watchers != 4 || summary.Stargazers != 5 ||
		summary.OwnerWatches != plugins.OwnerCountsIncomplete || summary.OwnerStars != plugins.OwnerCountsIncomplete {
		t.Errorf("Watchers/Stargazers = %d/%d (%v/%v), want the sums 4/5, both incomplete",
			summary.Watchers, summary.Stargazers, summary.OwnerWatches, summary.OwnerStars)
	}
}

// TestProvider_OwnerFixupsNeedRefine leaves the totals as summed, and
// lists nothing, when no output asked for them to be refined.
func TestProvider_OwnerFixupsNeedRefine(t *testing.T) {
	t.Parallel()
	transport := newOwnerTransport(false)
	prov := newProviderWithOpts(t, transport, dataprovider.Options{})
	summary, err := prov.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	prov.RunDeferred(context.Background(), "svg")
	if summary.Watchers != 4 || summary.Stargazers != 5 {
		t.Errorf("Watchers/Stargazers = %d/%d, want the sums 4/5", summary.Watchers, summary.Stargazers)
	}
	for _, op := range []string{"UserWatching", "UserStarredNames"} {
		if got := transport.sent(op); len(got) != 0 {
			t.Errorf("%s requested %d times, want none", op, len(got))
		}
	}
}

// TestProvider_RunDeferredWithoutTotals fetches nothing when no plugin
// asked for the repository totals.
func TestProvider_RunDeferredWithoutTotals(t *testing.T) {
	t.Parallel()
	transport := newOwnerTransport(false)
	prov := newProviderWithOpts(t, transport, dataprovider.Options{})
	prov.RunDeferred(context.Background(), "svg")
	for _, op := range []string{"User", "UserRepositories", "UserWatching", "UserStarredNames"} {
		if got := transport.sent(op); len(got) != 0 {
			t.Errorf("%s requested %d times, want none", op, len(got))
		}
	}
}
