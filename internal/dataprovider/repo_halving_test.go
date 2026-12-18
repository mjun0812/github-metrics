package dataprovider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// repoPage is one UserRepositories request: its page size and cursor.
type repoPage struct {
	first int
	after string
}

// pageSizeTransport answers UserRepositories requests through respond,
// which sees the page requested and how many times that exact page has
// been requested, this request included; a nil response passes the
// request to inner. Other operations always go to inner.
type pageSizeTransport struct {
	t       *testing.T
	inner   *countingTransport
	respond func(page repoPage, call int) *http.Response

	mu    sync.Mutex
	calls map[repoPage]int
}

func (transport *pageSizeTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	req.Body = io.NopCloser(bytes.NewReader(body))
	if operationName(string(body)) != "UserRepositories" {
		return transport.inner.RoundTrip(req)
	}
	var gql struct {
		Variables struct {
			First int     `json:"first"`
			After *string `json:"after"`
		} `json:"variables"`
	}
	if err := json.Unmarshal(body, &gql); err != nil || gql.Variables.First <= 0 {
		transport.t.Errorf("UserRepositories request without a page size (%v): %s", err, body)
	}
	page := repoPage{first: gql.Variables.First}
	if gql.Variables.After != nil {
		page.after = *gql.Variables.After
	}
	transport.mu.Lock()
	if transport.calls == nil {
		transport.calls = map[repoPage]int{}
	}
	transport.calls[page]++
	call := transport.calls[page]
	transport.mu.Unlock()
	if resp := transport.respond(page, call); resp != nil {
		resp.Request = req
		return resp, nil
	}
	return transport.inner.RoundTrip(req)
}

// count returns how many requests asked for first repositories, any cursor.
func (transport *pageSizeTransport) count(first int) int {
	transport.mu.Lock()
	defer transport.mu.Unlock()
	total := 0
	for page, pageCalls := range transport.calls {
		if page.first == first {
			total += pageCalls
		}
	}
	return total
}

func statusResponse(code int, body string) *http.Response {
	return &http.Response{
		StatusCode: code,
		Status:     strconv.Itoa(code) + " " + http.StatusText(code),
		Header:     http.Header{},
		Body:       io.NopCloser(strings.NewReader(body)),
	}
}

// newProviderHTTPRetry builds a Provider whose GraphQL client retries
// 5xx like production, with millisecond backoff, logging to logger.
func newProviderHTTPRetry(t *testing.T, transport http.RoundTripper, logger *slog.Logger) *dataprovider.Provider {
	t.Helper()
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{
		Transport:  transport,
		Logger:     logger,
		MaxRetries: 3,
		MinBackoff: time.Millisecond,
		MaxBackoff: time.Millisecond,
	})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return dataprovider.New("octocat", "", gql, mocks.NewEmptyREST(t), logger, dataprovider.Options{})
}

func warnLog() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})), &buf
}

// hasRecord reports whether one log line contains every fragment.
func hasRecord(logs string, fragments ...string) bool {
	for line := range strings.Lines(logs) {
		found := true
		for _, fragment := range fragments {
			if !strings.Contains(line, fragment) {
				found = false
				break
			}
		}
		if found {
			return true
		}
	}
	return false
}

func repoTransport(t *testing.T, respond func(page repoPage, call int) *http.Response) *pageSizeTransport {
	inner := newCountingTransport()
	inner.setResponse("User", userResponseBody)
	inner.setResponse("UserRepositories", userRepositoriesResponseBody)
	return &pageSizeTransport{t: t, inner: inner, respond: respond}
}

// TestProvider_RepoResult_HalvesBatch asserts each failure a smaller page
// can get past halves the batch at once, without the HTTP client
// repeating the page, and logs the halving with its cause. The 502 and
// the empty body are what api.github.com returned live for a page of 100
// repositories that ran past GitHub's GraphQL time limit.
func TestProvider_RepoResult_HalvesBatch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		resp  func() *http.Response
		cause string
	}{
		{"bad gateway", func() *http.Response { return statusResponse(http.StatusBadGateway, "") }, "502 Bad Gateway"},
		{"gateway timeout", func() *http.Response { return statusResponse(http.StatusGatewayTimeout, "") }, "504 Gateway Timeout"},
		{"empty body", func() *http.Response { return statusResponse(http.StatusOK, "") }, "err=EOF"},
		{"truncated body", func() *http.Response { return statusResponse(http.StatusOK, `{"data":`) }, "unexpected EOF"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr := repoTransport(t, func(page repoPage, _ int) *http.Response {
				if page.first == 100 {
					return tc.resp()
				}
				return nil
			})
			logger, logs := warnLog()
			provider := newProviderHTTPRetry(t, tr, logger)

			repos, err := provider.AllRepositories(context.Background())
			if err != nil {
				t.Fatalf("AllRepositories: %v", err)
			}
			if len(repos) != 2 {
				t.Errorf("len(AllRepositories) = %d, want 2", len(repos))
			}
			if n100, n50 := tr.count(100), tr.count(50); n100 != 1 || n50 != 1 {
				t.Errorf("requests at 100/50 = %d/%d, want 1/1", n100, n50)
			}
			if !hasRecord(logs.String(), "level=WARN", "halving batch", "batch=100", "next_batch=50", "elapsed=", tc.cause) {
				t.Errorf("no Warn halving record with %q:\n%s", tc.cause, logs.String())
			}
		})
	}
}

// TestProvider_RepoResult_ServiceUnavailableEndsWalk asserts a 503, which
// a smaller page cannot get past, gets the HTTP client's retries and then
// ends the walk without halving the batch.
func TestProvider_RepoResult_ServiceUnavailableEndsWalk(t *testing.T) {
	t.Parallel()
	tr := repoTransport(t, func(repoPage, int) *http.Response {
		return statusResponse(http.StatusServiceUnavailable, "")
	})
	logger, logs := warnLog()
	_, err := newProviderHTTPRetry(t, tr, logger).Repositories(context.Background())
	if err == nil || !strings.Contains(err.Error(), "503 Service Unavailable") {
		t.Fatalf("Repositories error = %v, want the 503", err)
	}
	if n100, n50 := tr.count(100), tr.count(50); n100 != 4 || n50 != 0 {
		t.Errorf("requests at 100/50 = %d/%d, want 4/0 (retried by the HTTP client, not halved)", n100, n50)
	}
	if strings.Contains(logs.String(), "halving batch") {
		t.Errorf("the batch was halved:\n%s", logs.String())
	}
}

// TestProvider_RepoResult_KeepsHalvedBatch asserts the batch never grows
// back: once 50 worked, the next page is also requested at 50. Each
// fetched page is logged at Debug with its batch and duration.
func TestProvider_RepoResult_KeepsHalvedBatch(t *testing.T) {
	t.Parallel()
	firstPage := strings.Replace(userRepositoriesResponseBody,
		`"pageInfo": {"hasNextPage": false, "endCursor": null}`,
		`"pageInfo": {"hasNextPage": true, "endCursor": "c1"}`, 1)
	if firstPage == userRepositoriesResponseBody {
		t.Fatal("fixture pageInfo not found")
	}
	tr := repoTransport(t, func(page repoPage, _ int) *http.Response {
		switch {
		case page.first == 100:
			return statusResponse(http.StatusBadGateway, "")
		case page.after == "":
			return statusResponse(http.StatusOK, firstPage)
		}
		return nil
	})
	var logs bytes.Buffer
	provider := newProviderHTTPRetry(t, tr, slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))

	if _, err := provider.Repositories(context.Background()); err != nil {
		t.Fatalf("Repositories: %v", err)
	}
	tr.mu.Lock()
	want := map[repoPage]int{{first: 100}: 1, {first: 50}: 1, {first: 50, after: "c1"}: 1}
	if !maps.Equal(tr.calls, want) {
		t.Errorf("pages requested = %v, want %v", tr.calls, want)
	}
	tr.mu.Unlock()
	if count := strings.Count(logs.String(), `msg="dataprovider: repositories page fetched"`); count != 2 {
		t.Errorf("page fetched records = %d, want 2:\n%s", count, logs.String())
	}
	if !hasRecord(logs.String(), "level=DEBUG", "repositories page fetched", "batch=50", "elapsed=", "fetched=") {
		t.Errorf("no Debug page record with batch, elapsed and fetched:\n%s", logs.String())
	}
}

// TestProvider_RepoResult_FailsOnNotImplemented asserts a 5xx that is
// neither transient nor a too-heavy query fails the fetch without
// halving.
func TestProvider_RepoResult_FailsOnNotImplemented(t *testing.T) {
	t.Parallel()
	tr := repoTransport(t, func(repoPage, int) *http.Response {
		return statusResponse(http.StatusNotImplemented, "")
	})
	provider := newProviderHTTPRetry(t, tr, slog.New(slog.DiscardHandler))

	_, err := provider.Repositories(context.Background())
	if err == nil || !strings.Contains(err.Error(), "501 Not Implemented") {
		t.Fatalf("Repositories error = %v, want the 501", err)
	}
	if n100, n50 := tr.count(100), tr.count(50); n100 != 1 || n50 != 0 {
		t.Errorf("requests at 100/50 = %d/%d, want 1/0", n100, n50)
	}
}

// TestProvider_RepoResult_BatchOneTimeoutEndsWalk asserts a GraphQL
// timeout at batch=1, which cannot be halved, ends the walk after one
// request instead of repeating the page.
func TestProvider_RepoResult_BatchOneTimeoutEndsWalk(t *testing.T) {
	t.Parallel()
	tr := repoTransport(t, func(repoPage, int) *http.Response {
		return statusResponse(http.StatusBadGateway, "")
	})
	logger, logs := warnLog()
	provider := newProviderHTTPRetry(t, tr, logger)

	_, err := provider.Repositories(context.Background())
	if err == nil || !strings.Contains(err.Error(), "page failed at batch=1") || !strings.Contains(err.Error(), "502 Bad Gateway") {
		t.Fatalf("Repositories error = %v, want the batch=1 502", err)
	}
	for _, first := range []int{100, 50, 25, 12, 6, 3, 1} {
		if requests := tr.count(first); requests != 1 {
			t.Errorf("batch-%d requests = %d, want 1", first, requests)
		}
	}
	if strings.Contains(logs.String(), `msg="retrying request"`) {
		t.Errorf("a 502 was retried by the HTTP client:\n%s", logs.String())
	}
}

// opStatusTransport answers the named GraphQL operations with a status
// and passes every other request to inner, counting requests per
// operation.
type opStatusTransport struct {
	inner  *countingTransport
	status map[string]int

	mu    sync.Mutex
	calls map[string]int
}

func (transport *opStatusTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	req.Body = io.NopCloser(bytes.NewReader(body))
	op := operationName(string(body))
	transport.mu.Lock()
	if transport.calls == nil {
		transport.calls = map[string]int{}
	}
	transport.calls[op]++
	transport.mu.Unlock()
	if code, ok := transport.status[op]; ok {
		resp := statusResponse(code, "")
		resp.Request = req
		return resp, nil
	}
	return transport.inner.RoundTrip(req)
}

// TestProvider_Profile_TooHeavyUserLookupIsReported asserts a user
// lookup that hits GitHub's GraphQL time limit is reported as the user
// lookup's failure, not passed over for a misleading organization lookup.
func TestProvider_Profile_TooHeavyUserLookupIsReported(t *testing.T) {
	t.Parallel()
	tr := &opStatusTransport{inner: newCountingTransport(), status: map[string]int{"User": http.StatusBadGateway}}
	provider := newProviderNoHTTPRetry(t, tr)

	_, err := provider.Profile(context.Background())
	if err == nil || !strings.Contains(err.Error(), `user("octocat")`) || !strings.Contains(err.Error(), "502 Bad Gateway") {
		t.Fatalf("Profile error = %v, want the user lookup's 502", err)
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if count := tr.calls["Organization"]; count != 0 {
		t.Errorf("Organization requests = %d, want 0", count)
	}
}
