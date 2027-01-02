package dataprovider_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// countingTransport is a tiny http.RoundTripper that tallies hits
// keyed by the GraphQL operation name (extracted from the captured POST
// body). Each named operation can be configured with a fixed response
// body and status code.
type countingTransport struct {
	mu         sync.Mutex
	counts     map[string]*int64
	responses  map[string]string
	statusCode int
}

func newCountingTransport() *countingTransport {
	return &countingTransport{
		counts:    map[string]*int64{},
		responses: map[string]string{},
	}
}

func (c *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	op := operationName(string(body))
	c.mu.Lock()
	if _, ok := c.counts[op]; !ok {
		var n int64
		c.counts[op] = &n
	}
	counter := c.counts[op]
	respBody, hasResp := c.responses[op]
	status := c.statusCode
	c.mu.Unlock()
	atomic.AddInt64(counter, 1)
	if !hasResp {
		// Empty envelope keeps the decoded response struct zero-valued
		// (all field pointers stay nil) without tripping the #732
		// emptyDataGuardClient, which rejects an explicit "data": null.
		// Tests that want the guard's error path override this via
		// setResponse.
		respBody = `{"data":{}}`
	}
	if status == 0 {
		status = http.StatusOK
	}
	h := http.Header{}
	h.Set("Content-Type", "application/json")
	return &http.Response{
		StatusCode:    status,
		Status:        http.StatusText(status),
		Body:          io.NopCloser(strings.NewReader(respBody)),
		Header:        h,
		Request:       req,
		ContentLength: int64(len(respBody)),
	}, nil
}

// operationName extracts genqlient's "operationName" field from the
// JSON-encoded POST body. Genqlient always includes it so the helper
// works across all generated queries.
func operationName(body string) string {
	const marker = `"operationName":"`
	idx := strings.Index(body, marker)
	if idx < 0 {
		return ""
	}
	rest := body[idx+len(marker):]
	end := strings.IndexByte(rest, '"')
	if end < 0 {
		return ""
	}
	return rest[:end]
}

func (c *countingTransport) count(op string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	if v, ok := c.counts[op]; ok {
		return atomic.LoadInt64(v)
	}
	return 0
}

func (c *countingTransport) setResponse(op, body string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.responses[op] = body
}

func newProviderWith(t *testing.T, transport http.RoundTripper) *dataprovider.Provider {
	t.Helper()
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{
		Transport:      transport,
		DisableRetries: true,
	})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return dataprovider.New("octocat", "", gql, mocks.NewEmptyREST(t), nil, dataprovider.Options{})
}

// newProviderWithRepo is newProviderWith but in repository-template mode
// (M7): synthesizeRepoResult fires instead of the paging fetch, which
// the skip-private bypass test (TestProvider_SkipPrivate_RepoModeBypassesFilter)
// uses to confirm `--repo` wins over the global filter.
func newProviderWithRepo(t *testing.T, repo string, transport http.RoundTripper) *dataprovider.Provider {
	t.Helper()
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{
		Transport:      transport,
		DisableRetries: true,
	})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return dataprovider.New("octocat", repo, gql, mocks.NewEmptyREST(t), nil, dataprovider.Options{SkipPrivate: true})
}

// newProviderWithOpts is newProviderWith but with an explicit Options
// override, used by the skip-private filter tests.
func newProviderWithOpts(t *testing.T, transport http.RoundTripper, opts dataprovider.Options) *dataprovider.Provider {
	t.Helper()
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{
		Transport:      transport,
		DisableRetries: true,
	})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return dataprovider.New("octocat", "", gql, mocks.NewEmptyREST(t), nil, opts)
}

const userResponseBody = `{
  "data": {
    "user": {
      "databaseId": 1,
      "id": "U1",
      "login": "octocat",
      "name": "Octo",
      "location": "Earth",
      "createdAt": "2010-01-01T00:00:00Z",
      "avatarUrl": "https://example.invalid/avatar.png",
      "websiteUrl": "",
      "twitterUsername": null,
      "email": "",
      "bio": "",
      "company": "Octo University",
      "socialAccounts": {
        "nodes": [
          {"provider": "GENERIC", "displayName": "https://example.invalid/octo", "url": "https://example.invalid/octo"},
          {"provider": "MASTODON", "displayName": "@octo@example.invalid", "url": "https://example.invalid/@octo"}
        ]
      }
    }
  }
}`

const orgResponseBody = `{
  "data": {
    "organization": {
      "databaseId": 2,
      "id": "O1",
      "login": "octoorg",
      "name": "Octo Org",
      "location": "Earth",
      "description": "An org",
      "avatarUrl": "https://example.invalid/org.png",
      "websiteUrl": "",
      "twitterUsername": null,
      "email": ""
    }
  }
}`

func TestProvider_Profile_SingleflightCollapsesConcurrentCalls(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	p := newProviderWith(t, tr)

	const N = 100
	results := make([]*plugins.Profile, N)
	errs := make([]error, N)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < N; i++ {
		i := i
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results[i], errs[i] = p.Profile(context.Background())
		}()
	}
	close(start)
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("call %d: %v", i, err)
		}
		if results[i] == nil {
			t.Fatalf("call %d: nil profile", i)
		}
	}
	if got := tr.count("User"); got != 1 {
		t.Fatalf("User operation hit %d times; want exactly 1 thanks to singleflight", got)
	}
}

func TestProvider_Profile_MemoizesAcrossCalls(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	p := newProviderWith(t, tr)

	first, err := p.Profile(context.Background())
	if err != nil {
		t.Fatalf("first: %v", err)
	}
	second, err := p.Profile(context.Background())
	if err != nil {
		t.Fatalf("second: %v", err)
	}
	if first != second {
		t.Fatalf("memoization broken: pointer identity differs")
	}
	if got := tr.count("User"); got != 1 {
		t.Fatalf("User hit %d times; expected 1 (second call should hit cache)", got)
	}
}

func TestProvider_Profile_ErrorIsCachedAndReplayed(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	// 400 is a non-retryable HTTP error so the underlying httpx client
	// does not loop, keeping the test fast. Both User and Organization
	// fail, so Profile surfaces an error which the cache-replay
	// assertion then checks does not retrigger any fetch.
	tr.statusCode = http.StatusBadRequest
	tr.setResponse("User", `{"errors":[{"message":"bad"}]}`)
	tr.setResponse("Organization", `{"errors":[{"message":"bad"}]}`)
	p := newProviderWith(t, tr)

	_, err1 := p.Profile(context.Background())
	if err1 == nil {
		t.Fatalf("expected error on first call")
	}
	_, err2 := p.Profile(context.Background())
	if err2 == nil {
		t.Fatalf("expected error on second call")
	}
	// Provider issued (at least) one User + one Organization call on
	// the first invocation; the second call must be served from cache
	// without re-issuing either operation.
	firstUser := tr.count("User")
	firstOrg := tr.count("Organization")
	if firstUser == 0 {
		t.Fatalf("User never called")
	}
	// The cache must replay the same error without any new fetches.
	_, _ = p.Profile(context.Background())
	if got := tr.count("User"); got != firstUser {
		t.Fatalf("User re-called: got %d, want %d (cached error must not retry)", got, firstUser)
	}
	if got := tr.count("Organization"); got != firstOrg {
		t.Fatalf("Organization re-called: got %d, want %d (cached error must not retry)", got, firstOrg)
	}
}

func TestProvider_User_RejectsOrganizationProfile(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	// User query returns no user (data.user is null), Organization
	// query returns the org payload so Profile resolves as an org.
	tr.setResponse("User", `{"data": {"user": null}}`)
	tr.setResponse("Organization", orgResponseBody)
	p := newProviderWith(t, tr)

	_, err := p.User(context.Background())
	if err == nil {
		t.Fatalf("expected ErrWrongAccountKind from User on org profile")
	}
	if !errors.Is(err, dataprovider.ErrWrongAccountKind) {
		t.Fatalf("expected ErrWrongAccountKind, got %v", err)
	}

	// Inverse: when profile is a user, Organization must reject it.
	tr2 := newCountingTransport()
	tr2.setResponse("User", userResponseBody)
	p2 := newProviderWith(t, tr2)
	_, err = p2.Organization(context.Background())
	if err == nil {
		t.Fatalf("expected ErrWrongAccountKind from Organization on user profile")
	}
	if !errors.Is(err, dataprovider.ErrWrongAccountKind) {
		t.Fatalf("expected ErrWrongAccountKind, got %v", err)
	}
}

// userNotFoundBody is GitHub's answer to the User query for a login
// that is an organization: NOT_FOUND, since user() never resolves orgs.
const userNotFoundBody = `{
  "data": {"user": null},
  "errors": [{"type": "NOT_FOUND", "path": ["user"],
    "message": "Could not resolve to a User with the login of 'octocat'."}]
}`

// orgFieldForbiddenBody is GitHub's answer to the full Organization
// query under a token that is refused one of its fields, as a GitHub
// Actions installation token is refused membersWithRole: the field
// error nulls out the whole organization object (non-null propagation).
const orgFieldForbiddenBody = `{
  "data": {"organization": null},
  "errors": [{"type": "FORBIDDEN", "path": ["organization", "membersWithRole"],
    "message": "Resource not accessible by integration"}]
}`

// TestProvider_Profile_OrgFallsBackToIdentityQuery verifies that a
// token refused fields of the full Organization query (a workflow's
// GITHUB_TOKEN) still resolves the login as an organization through the
// OrganizationBasic fallback, with the refused counts left at 0.
func TestProvider_Profile_OrgFallsBackToIdentityQuery(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userNotFoundBody)
	tr.setResponse("Organization", orgFieldForbiddenBody)
	tr.setResponse("OrganizationBasic", orgResponseBody)
	p := newProviderWith(t, tr)

	prof, err := p.Profile(context.Background())
	if err != nil {
		t.Fatalf("Profile: %v", err)
	}
	if prof.Kind != plugins.ProfileKindOrganization || prof.Organization == nil {
		t.Fatalf("expected organization profile, got kind=%q org=%v", prof.Kind, prof.Organization)
	}
	if prof.Organization.Login != "octoorg" {
		t.Fatalf("login = %q, want octoorg", prof.Organization.Login)
	}
	if prof.Organization.MembersCount != 0 || prof.Organization.Packages != 0 ||
		prof.Organization.Sponsoring != 0 || prof.Organization.SponsorshipsAsMaintainer != 0 {
		t.Fatalf("refused counts must stay 0, got members=%d packages=%d sponsoring=%d sponsors=%d",
			prof.Organization.MembersCount, prof.Organization.Packages,
			prof.Organization.Sponsoring, prof.Organization.SponsorshipsAsMaintainer)
	}
	for _, op := range []string{"User", "Organization", "OrganizationBasic"} {
		if got := tr.count(op); got != 1 {
			t.Fatalf("%s hit %d times, want 1", op, got)
		}
	}
}

func TestProvider_Profile_OnlyRetriesDeniedOrgFields(t *testing.T) {
	t.Parallel()
	for _, sample := range []struct {
		name   string
		body   string
		status int
	}{
		{name: "HTTP rate limit", status: http.StatusTooManyRequests},
		{name: "GraphQL rate limit", body: `{"data":null,"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`},
		{name: "empty data", body: `{"data":null}`},
		{name: "unknown organization", body: `{"errors":[{"type":"NOT_FOUND","path":["organization"],"message":"Could not resolve to an Organization"}]}`},
		{name: "members error", body: `{"errors":[{"path":["organization","membersWithRole"],"message":"Something went wrong"}]}`},
		{name: "mixed errors", body: `{"errors":[
			{"path":["organization","membersWithRole"],"message":"Resource not accessible by integration"},
			{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`},
	} {
		t.Run(sample.name, func(t *testing.T) {
			t.Parallel()
			transport := &opStatusTransport{inner: newCountingTransport()}
			transport.inner.setResponse("User", userNotFoundBody)
			transport.inner.setResponse("Organization", sample.body)
			transport.inner.setResponse("OrganizationBasic", orgResponseBody)
			if sample.status != 0 {
				transport.status = map[string]int{"Organization": sample.status}
			}
			_, err := newProviderWith(t, transport).Profile(t.Context())
			if err == nil || !strings.Contains(err.Error(), `organization("octocat")`) {
				t.Errorf("expected organization lookup error, got %v", err)
			}
			if calls := transport.calls["OrganizationBasic"]; calls != 0 {
				t.Errorf("OrganizationBasic called %d times, want 0", calls)
			}
		})
	}
}

func TestProvider_Profile_ReportsBasicQueryFailure(t *testing.T) {
	t.Parallel()
	transport := newCountingTransport()
	transport.setResponse("User", userNotFoundBody)
	transport.setResponse("Organization", orgFieldForbiddenBody)
	transport.setResponse("OrganizationBasic", `{"data":null}`)
	_, err := newProviderWith(t, transport).Profile(t.Context())
	if !errors.Is(err, githubapi.ErrEmptyGraphQLResponse) {
		t.Errorf("expected empty OrganizationBasic response, got %v", err)
	}

	unavailable := &opStatusTransport{inner: transport, status: map[string]int{"OrganizationBasic": http.StatusServiceUnavailable}}
	_, err = newProviderWith(t, unavailable).Profile(t.Context())
	var statusErr *httpx.StatusError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusServiceUnavailable {
		t.Errorf("expected OrganizationBasic HTTP 503, got %v", err)
	}
}

// TestProvider_Profile_ErrorNamesBothLookups verifies that when the
// organization lookups fail after a user NOT_FOUND, the error names the
// organization cause too: the user error alone reads as "no such
// account" when the login is an organization the token could not read.
func TestProvider_Profile_ErrorNamesBothLookups(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userNotFoundBody)
	tr.setResponse("Organization", orgFieldForbiddenBody)
	// The fallback finds no organization either (e.g. the login truly
	// does not exist, or the token cannot read it at all).
	tr.setResponse("OrganizationBasic", `{"data": {"organization": null}}`)
	p := newProviderWith(t, tr)

	_, err := p.Profile(context.Background())
	if err == nil {
		t.Fatalf("expected an error")
	}
	for _, want := range []string{`user("octocat")`, `organization("octocat")`, "Resource not accessible by integration"} {
		if !strings.Contains(err.Error(), want) {
			t.Fatalf("error %q does not name %q", err, want)
		}
	}
}

// cancelOnceOnOrgTransport answers the User operation from the wrapped
// countingTransport, and the FIRST Organization operation by canceling
// the given ctx and failing with its error; every later operation is
// delegated. It simulates a ctx that dies between the user lookup and
// the organization fallback.
type cancelOnceOnOrgTransport struct {
	inner    *countingTransport
	cancel   context.CancelFunc
	canceled bool
	mu       sync.Mutex
}

func (c *cancelOnceOnOrgTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	req.Body = io.NopCloser(strings.NewReader(string(body)))
	c.mu.Lock()
	fail := strings.Contains(string(body), `"operationName":"Organization"`) && !c.canceled
	if fail {
		c.canceled = true
	}
	c.mu.Unlock()
	if fail {
		c.cancel()
		return nil, context.Canceled
	}
	return c.inner.RoundTrip(req)
}

// TestProvider_Profile_DoesNotCacheCanceledOrgLookup pins the error
// chain of the combined user+organization failure: a user NOT_FOUND
// followed by a canceled organization lookup must keep context.Canceled
// reachable through errors.Is, so memoize's context-error exemption
// does not cache the failure and a later caller with a fresh ctx
// resolves the organization.
func TestProvider_Profile_DoesNotCacheCanceledOrgLookup(t *testing.T) {
	t.Parallel()
	inner := newCountingTransport()
	inner.setResponse("User", userNotFoundBody)
	inner.setResponse("Organization", orgResponseBody)
	ctxA, cancelA := context.WithCancel(context.Background())
	defer cancelA()
	p := newProviderWith(t, &cancelOnceOnOrgTransport{inner: inner, cancel: cancelA})

	_, err := p.Profile(ctxA)
	if err == nil {
		t.Fatalf("expected an error from the canceled organization lookup")
	}
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("errors.Is(err, context.Canceled) = false for %q; a hidden cancellation poisons the cache", err)
	}

	prof, err := p.Profile(context.Background())
	if err != nil {
		t.Fatalf("fresh ctx: expected the cached-error exemption to allow a refetch, got %v", err)
	}
	if prof.Kind != plugins.ProfileKindOrganization || prof.Organization == nil || prof.Organization.Login != "octoorg" {
		t.Fatalf("fresh ctx: expected the octoorg organization profile, got %+v", prof)
	}
}

// ctxAwareTransport returns ctx.Err() when the request's ctx is
// already canceled / past its deadline; otherwise it delegates to the
// embedded countingTransport. This lets us simulate the "caller A
// observed a context cancellation" scenario without depending on real
// network timing.
type ctxAwareTransport struct {
	inner *countingTransport
}

func (c *ctxAwareTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if err := req.Context().Err(); err != nil {
		// Mirror net/http's behaviour when a transport observes a
		// canceled ctx: surface ctx.Err() so callers can detect it
		// via errors.Is(err, context.Canceled).
		return nil, err
	}
	return c.inner.RoundTrip(req)
}

// TestProvider_Profile_DoesNotCacheContextErrors verifies that a caller
// whose ctx was canceled / past its deadline does not poison the memoized
// profile: a later caller with a fresh ctx must trigger a new fetch.
func TestProvider_Profile_DoesNotCacheContextErrors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		newCtx  func() (context.Context, context.CancelFunc)
		wantErr error
	}{
		{
			name: "canceled",
			newCtx: func() (context.Context, context.CancelFunc) {
				ctx, cancel := context.WithCancel(context.Background())
				cancel()
				return ctx, cancel
			},
			wantErr: context.Canceled,
		},
		{
			name: "deadline exceeded",
			newCtx: func() (context.Context, context.CancelFunc) {
				return context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
			},
			wantErr: context.DeadlineExceeded,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inner := newCountingTransport()
			inner.setResponse("User", userResponseBody)
			p := newProviderWith(t, &ctxAwareTransport{inner: inner})

			ctxA, cancelA := tc.newCtx()
			defer cancelA()
			if _, err := p.Profile(ctxA); !errors.Is(err, tc.wantErr) {
				t.Fatalf("caller A: errors.Is(%v) = false, got %v", tc.wantErr, err)
			}

			prof, err := p.Profile(context.Background())
			if err != nil {
				t.Fatalf("caller B: expected fresh fetch to succeed, got %v", err)
			}
			if prof.Kind != plugins.ProfileKindUser || prof.User == nil {
				t.Fatalf("caller B: expected user profile, got kind=%q user=%v", prof.Kind, prof.User)
			}
			if got := inner.count("User"); got == 0 {
				t.Fatalf("User op never reached transport on caller B; cache replayed the error")
			}
		})
	}
}

// userRepositoriesResponseBody is a minimal two-repo paging fixture for
// the UserRepositories operation: one repo with issues=5 / PRs=3, one
// with issues=2 / PRs=7. Both branches of fetchOneRepoPage must accumulate
// these per-node totals into ComputedRepositories.Issues / .PullRequests
// (otherwise the JSON wire keys computed.repositories.issues /
// .pullRequests stay 0 — the wire-format regression RepositorySummary is
// responsible for preventing).
const userRepositoriesResponseBody = `{
  "data": {
    "user": {
      "repositories": {
        "totalCount": 2,
        "pageInfo": {"hasNextPage": false, "endCursor": null},
        "nodes": [
          {
            "databaseId": 1,
            "id": "R1",
            "name": "alpha",
            "nameWithOwner": "octocat/alpha",
            "description": null,
            "url": "https://example.invalid/alpha",
            "isPrivate": false,
            "isFork": false,
            "createdAt": "2020-01-01T00:00:00Z",
            "pushedAt": "2020-01-02T00:00:00Z",
            "updatedAt": "2020-01-02T00:00:00Z",
            "stargazerCount": 10,
            "forkCount": 1,
            "issues": {"totalCount": 5},
            "pullRequests": {"totalCount": 3},
            "watchers": {"totalCount": 4},
            "primaryLanguage": null,
            "languages": null,
            "diskUsage": 100,
            "releases": {"totalCount": 1},
            "packages": {"totalCount": 0},
            "deployments": {"totalCount": 2},
            "licenseInfo": null
          },
          {
            "databaseId": 2,
            "id": "R2",
            "name": "beta",
            "nameWithOwner": "octocat/beta",
            "description": null,
            "url": "https://example.invalid/beta",
            "isPrivate": false,
            "isFork": true,
            "createdAt": "2021-01-01T00:00:00Z",
            "pushedAt": "2021-01-02T00:00:00Z",
            "updatedAt": "2021-01-02T00:00:00Z",
            "stargazerCount": 20,
            "forkCount": 0,
            "issues": {"totalCount": 2},
            "pullRequests": {"totalCount": 7},
            "watchers": {"totalCount": 6},
            "primaryLanguage": null,
            "languages": null,
            "diskUsage": 200,
            "releases": {"totalCount": 0},
            "packages": {"totalCount": 0},
            "deployments": {"totalCount": 0},
            "licenseInfo": null
          }
        ]
      }
    }
  }
}`

// TestProvider_RepositorySummary_LicensePreferenceUsesUpstreamLabel pins
// the label upstream's `f.license` renders after "Prefers": nickname, then
// SPDX id, then name, with NOASSERTION falling back to the name. Keying by
// licenseInfo.name rendered "Prefers MIT License license".
func TestProvider_RepositorySummary_LicensePreferenceUsesUpstreamLabel(t *testing.T) {
	t.Parallel()
	licenses := []string{
		`{"name": "MIT License", "key": "mit", "nickname": null, "spdxId": "MIT"}`,
		`{"name": "MIT License", "key": "mit", "nickname": null, "spdxId": "MIT"}`,
		`{"name": "GNU General Public License v3.0", "key": "gpl-3.0", "nickname": "GNU GPLv3", "spdxId": "GPL-3.0"}`,
		`{"name": "Other", "key": "other", "nickname": null, "spdxId": "NOASSERTION"}`,
	}
	nodes := make([]string, 0, len(licenses))
	for i, license := range licenses {
		nodes = append(nodes, fmt.Sprintf(`{
            "databaseId": %[1]d, "id": "R%[1]d", "name": "r%[1]d", "nameWithOwner": "octocat/r%[1]d",
            "description": null, "url": "https://example.invalid/r%[1]d",
            "isPrivate": false, "isFork": false,
            "createdAt": "2020-01-01T00:00:00Z", "pushedAt": "2020-01-02T00:00:00Z", "updatedAt": "2020-01-02T00:00:00Z",
            "stargazerCount": 0, "forkCount": 0,
            "issues": {"totalCount": 0}, "pullRequests": {"totalCount": 0}, "watchers": {"totalCount": 0},
            "primaryLanguage": null, "languages": null, "diskUsage": 0,
            "releases": {"totalCount": 0}, "packages": {"totalCount": 0}, "deployments": {"totalCount": 0},
            "licenseInfo": %[2]s
          }`, i+1, license))
	}
	body := fmt.Sprintf(`{"data": {"user": {"repositories": {
        "totalCount": %d, "pageInfo": {"hasNextPage": false, "endCursor": null},
        "nodes": [%s]}}}}`, len(nodes), strings.Join(nodes, ","))

	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserRepositories", body)
	p := newProviderWith(t, tr)

	summary, err := p.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	got := make([]string, 0, len(summary.LicensePreference))
	for _, share := range summary.LicensePreference {
		got = append(got, fmt.Sprintf("%s=%d", share.Name, share.Count))
	}
	want := []string{"MIT=2", "GNU GPLv3=1", "Other=1"}
	if !slices.Equal(got, want) {
		t.Errorf("LicensePreference: got %v, want %v", got, want)
	}
}

// TestProvider_RepositorySummary_IncludesIssuesAndPullRequests guards the
// JSON wire format keys computed.repositories.issues /
// computed.repositories.pullRequests. RepositorySummary is the sole
// producer of those keys, so the paging accumulator must sum the per-node
// issues.totalCount / pullRequests.totalCount that the UserRepositories /
// OrganizationRepositories GraphQL queries already return.
func TestProvider_RepositorySummary_IncludesIssuesAndPullRequests(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserRepositories", userRepositoriesResponseBody)
	p := newProviderWithOpts(t, tr, dataprovider.Options{IncludeForks: true})

	summary, err := p.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	// err == nil guarantees a non-nil summary on the happy path.
	if got, want := summary.Issues, 7; got != want {
		t.Errorf("Issues: got %d, want %d (sum of per-node issues.totalCount)", got, want)
	}
	if got, want := summary.PullRequests, 10; got != want {
		t.Errorf("PullRequests: got %d, want %d (sum of per-node pullRequests.totalCount)", got, want)
	}
	if got, want := summary.Forked, 1; got != want {
		t.Errorf("Forked: got %d, want %d (count of nodes with isFork=true)", got, want)
	}
}

// TestProvider_Forks follows upstream's repositories_forks: forks stay
// out of Repositories and every RepositorySummary total unless
// IncludeForks is set, while AllRepositories always has them.
func TestProvider_Forks(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		include                             bool
		repos, count, stars, issues, forked int
	}{
		{false, 1, 1, 10, 5, 0},
		{true, 2, 2, 30, 7, 1},
	} {
		tr := newCountingTransport()
		tr.setResponse("User", userResponseBody)
		tr.setResponse("UserRepositories", userRepositoriesResponseBody)
		p := newProviderWithOpts(t, tr, dataprovider.Options{IncludeForks: tc.include})
		ctx := context.Background()
		repos, err := p.Repositories(ctx)
		if err != nil {
			t.Fatal(err)
		}
		all, err := p.AllRepositories(ctx)
		if err != nil {
			t.Fatal(err)
		}
		summary, err := p.RepositorySummary(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if len(repos) != tc.repos || len(all) != 2 {
			t.Errorf("include=%v: %d repositories, %d in all; want %d and 2", tc.include, len(repos), len(all), tc.repos)
		}
		if summary.Count != tc.count || summary.Stargazers != tc.stars || summary.Issues != tc.issues || summary.Forked != tc.forked {
			t.Errorf("include=%v: count %d stars %d issues %d forked %d; want %d %d %d %d",
				tc.include, summary.Count, summary.Stargazers, summary.Issues, summary.Forked, tc.count, tc.stars, tc.issues, tc.forked)
		}
	}
}

// userRepositoriesSkipPrivateFixture is a four-node paging fixture
// (2 public + 2 private) used by the SkipPrivate
// (repositories_private: exclude) tests. Each node carries a distinct stargazerCount so the filter's
// effect on the aggregate (RepositorySummary.Stargazers) is observable
// and not just a list-length comparison.
const userRepositoriesSkipPrivateFixture = `{
  "data": {
    "user": {
      "repositories": {
        "totalCount": 4,
        "pageInfo": {"hasNextPage": false, "endCursor": null},
        "nodes": [
          {
            "fullDatabaseId": "1", "id": "R1", "name": "pub-a",
            "nameWithOwner": "octocat/pub-a", "description": null,
            "url": "https://example.invalid/pub-a",
            "isPrivate": false, "isFork": false,
            "createdAt": "2020-01-01T00:00:00Z",
            "pushedAt": "2020-01-02T00:00:00Z",
            "updatedAt": "2020-01-02T00:00:00Z",
            "stargazerCount": 10, "forkCount": 0,
            "issues": {"totalCount": 0}, "pullRequests": {"totalCount": 0},
            "watchers": {"totalCount": 0}, "primaryLanguage": null,
            "languages": null, "diskUsage": 0,
            "releases": {"totalCount": 0}, "packages": {"totalCount": 0},
            "deployments": {"totalCount": 0}, "licenseInfo": null
          },
          {
            "fullDatabaseId": "2", "id": "R2", "name": "priv-a",
            "nameWithOwner": "octocat/priv-a", "description": null,
            "url": "https://example.invalid/priv-a",
            "isPrivate": true, "isFork": false,
            "createdAt": "2020-01-01T00:00:00Z",
            "pushedAt": "2020-01-02T00:00:00Z",
            "updatedAt": "2020-01-02T00:00:00Z",
            "stargazerCount": 100, "forkCount": 0,
            "issues": {"totalCount": 0}, "pullRequests": {"totalCount": 0},
            "watchers": {"totalCount": 0}, "primaryLanguage": null,
            "languages": null, "diskUsage": 0,
            "releases": {"totalCount": 0}, "packages": {"totalCount": 0},
            "deployments": {"totalCount": 0}, "licenseInfo": null
          },
          {
            "fullDatabaseId": "3", "id": "R3", "name": "pub-b",
            "nameWithOwner": "octocat/pub-b", "description": null,
            "url": "https://example.invalid/pub-b",
            "isPrivate": false, "isFork": false,
            "createdAt": "2020-01-01T00:00:00Z",
            "pushedAt": "2020-01-02T00:00:00Z",
            "updatedAt": "2020-01-02T00:00:00Z",
            "stargazerCount": 20, "forkCount": 0,
            "issues": {"totalCount": 0}, "pullRequests": {"totalCount": 0},
            "watchers": {"totalCount": 0}, "primaryLanguage": null,
            "languages": null, "diskUsage": 0,
            "releases": {"totalCount": 0}, "packages": {"totalCount": 0},
            "deployments": {"totalCount": 0}, "licenseInfo": null
          },
          {
            "fullDatabaseId": "4", "id": "R4", "name": "priv-b",
            "nameWithOwner": "octocat/priv-b", "description": null,
            "url": "https://example.invalid/priv-b",
            "isPrivate": true, "isFork": false,
            "createdAt": "2020-01-01T00:00:00Z",
            "pushedAt": "2020-01-02T00:00:00Z",
            "updatedAt": "2020-01-02T00:00:00Z",
            "stargazerCount": 200, "forkCount": 0,
            "issues": {"totalCount": 0}, "pullRequests": {"totalCount": 0},
            "watchers": {"totalCount": 0}, "primaryLanguage": null,
            "languages": null, "diskUsage": 0,
            "releases": {"totalCount": 0}, "packages": {"totalCount": 0},
            "deployments": {"totalCount": 0}, "licenseInfo": null
          }
        ]
      }
    }
  }
}`

// TestProvider_SkipPrivate_FiltersFromList guards
// repositories_private: exclude: when SkipPrivate is on, the
// account-wide paging fetch drops isPrivate nodes before they reach the
// repoPagingState accumulator, so both Repositories() and the aggregates
// in RepositorySummary() reflect the public-only subset.
func TestProvider_SkipPrivate_FiltersFromList(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserRepositories", userRepositoriesSkipPrivateFixture)
	p := newProviderWithOpts(t, tr, dataprovider.Options{SkipPrivate: true})

	repos, err := p.Repositories(context.Background())
	if err != nil {
		t.Fatalf("Repositories: %v", err)
	}
	if got, want := len(repos), 2; got != want {
		t.Fatalf("len(Repositories) = %d, want %d (private nodes must be dropped)", got, want)
	}
	for _, r := range repos {
		if strings.Contains(r.NameWithOwner, "priv-") {
			t.Errorf("private repo %q leaked into Repositories()", r.NameWithOwner)
		}
	}
	// AllRepositories is the list the repositories plugin's starred and
	// random sections draw from.
	all, err := p.AllRepositories(context.Background())
	if err != nil {
		t.Fatalf("AllRepositories: %v", err)
	}
	if got, want := len(all), 2; got != want {
		t.Errorf("len(AllRepositories) = %d, want %d (private nodes must be dropped)", got, want)
	}

	summary, err := p.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	if summary == nil {
		t.Fatal("RepositorySummary returned nil")
	}
	if got, want := summary.Count, 2; got != want {
		t.Errorf("Count = %d, want %d (visible-only count)", got, want)
	}
	// Stargazers spot-check: 10 (pub-a) + 20 (pub-b) = 30. The
	// private nodes contribute 100 + 200 = 300 and MUST be absent.
	if got, want := summary.Stargazers, 30; got != want {
		t.Errorf("Stargazers = %d, want %d (private stars must be excluded)", got, want)
	}
}

// TestProvider_SkipPrivate_DefaultOffIncludesPrivate is the negative
// control: with the flag absent the existing behavior is preserved —
// every node (public + private) appears in the list and aggregates.
func TestProvider_SkipPrivate_DefaultOffIncludesPrivate(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserRepositories", userRepositoriesSkipPrivateFixture)
	p := newProviderWithOpts(t, tr, dataprovider.Options{}) // flag off

	repos, err := p.Repositories(context.Background())
	if err != nil {
		t.Fatalf("Repositories: %v", err)
	}
	if got, want := len(repos), 4; got != want {
		t.Fatalf("len(Repositories) = %d, want %d (flag off: all 4 nodes pass through)", got, want)
	}

	summary, err := p.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	if got, want := summary.Count, 4; got != want {
		t.Errorf("Count = %d, want %d (server-side totalCount)", got, want)
	}
	// 10 + 100 + 20 + 200 = 330 — every node contributes.
	if got, want := summary.Stargazers, 330; got != want {
		t.Errorf("Stargazers = %d, want %d (no nodes filtered out)", got, want)
	}
}

// TestProvider_HidePrivate_RemovesNames asserts that with HidePrivate
// the private repositories of the account-wide list keep counting but
// reach plugins without their name, description or URL, by ID and the
// inputs skipping them; CloneHidden clones one from its URL and words
// the repository as plugins.PrivateRepoLabel in its error.
func TestProvider_HidePrivate_RemovesNames(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserRepositories", userRepositoriesSkipPrivateFixture)
	p := newProviderWithOpts(t, tr, dataprovider.Options{
		HidePrivate: true,
		SkippedBy:   func(name string) []string { return []string{"skipped:" + name} },
	})

	repos, err := p.Repositories(context.Background())
	if err != nil {
		t.Fatalf("Repositories: %v", err)
	}
	if len(repos) != 4 {
		t.Fatalf("len(Repositories) = %d, want 4 (hidden repositories still listed)", len(repos))
	}
	var hidden []*plugins.HiddenRepository
	for _, r := range repos {
		if !r.IsPrivate() {
			if r.Hidden != nil || !strings.HasPrefix(r.NameWithOwner, "octocat/pub-") {
				t.Errorf("public repository = %+v, want it by name", r)
			}
			continue
		}
		if r.NameWithOwner != "" || r.Description != "" || r.URL != "" || r.Hidden == nil {
			t.Errorf("private repository = %+v, want no name, description or URL", r)
			continue
		}
		hidden = append(hidden, r.Hidden)
	}
	if len(hidden) != 2 || hidden[0].ID != "2" || hidden[1].ID != "4" ||
		!slices.Equal(hidden[0].SkippedBy, []string{"skipped:octocat/priv-a"}) {
		t.Fatalf("hidden = %+v, want IDs 2 and 4 with the inputs skipping them", hidden)
	}
	summary, err := p.RepositorySummary(context.Background())
	if err != nil || summary.Count != 4 || summary.Stargazers != 330 {
		t.Errorf("RepositorySummary = %+v, %v, want the private repositories counted", summary, err)
	}

	var cloned string
	dir, err := p.CloneHidden(context.Background(), hidden[0], "/tmp/dst", func(_ context.Context, dst, url string) (string, error) {
		cloned = url
		return dst, nil
	})
	if err != nil || dir != "/tmp/dst" || cloned != "https://example.invalid/priv-a.git" {
		t.Errorf("CloneHidden = %q, %v from %q, want /tmp/dst from https://example.invalid/priv-a.git", dir, err, cloned)
	}
	_, err = p.CloneHidden(context.Background(), hidden[1], "/tmp/dst", func(context.Context, string, string) (string, error) {
		return "", errors.New(`unexpected client error: Post "https://github.com/octocat/priv-b.git/git-upload-pack": reset`)
	})
	want := `unexpected client error: Post "https://github.com/private repository.git/git-upload-pack": reset`
	if err == nil || err.Error() != want {
		t.Errorf("CloneHidden error = %v, want %q", err, want)
	}
	if _, err := p.CloneHidden(context.Background(), &plugins.HiddenRepository{ID: "2"}, "/tmp/dst", nil); err == nil {
		t.Error("CloneHidden of a repository the list did not return succeeded, want an error")
	}
}

// TestProvider_HidePrivate_IDsBeyond32Bits asserts that hidden
// repositories whose IDs exceed 32 bits, for which GitHub returns a
// null databaseId, keep their REST paths and clone sources apart.
func TestProvider_HidePrivate_IDsBeyond32Bits(t *testing.T) {
	t.Parallel()
	fixture := strings.NewReplacer(
		`"fullDatabaseId": "2",`, `"databaseId": null, "fullDatabaseId": "4294967298",`,
		`"fullDatabaseId": "4",`, `"databaseId": null, "fullDatabaseId": "4294967300",`,
	).Replace(userRepositoriesSkipPrivateFixture)
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserRepositories", fixture)
	p := newProviderWithOpts(t, tr, dataprovider.Options{HidePrivate: true})

	repos, err := p.Repositories(context.Background())
	if err != nil {
		t.Fatalf("Repositories: %v", err)
	}
	var paths, cloned []string
	for _, r := range repos {
		if r.Hidden == nil {
			continue
		}
		paths = append(paths, r.Hidden.RESTPath())
		_, err := p.CloneHidden(context.Background(), r.Hidden, "/tmp/dst", func(_ context.Context, dst, url string) (string, error) {
			cloned = append(cloned, url)
			return dst, nil
		})
		if err != nil {
			t.Fatalf("CloneHidden: %v", err)
		}
	}
	if want := []string{"/repositories/4294967298", "/repositories/4294967300"}; !slices.Equal(paths, want) {
		t.Errorf("RESTPath = %q, want %q", paths, want)
	}
	if want := []string{"https://example.invalid/priv-a.git", "https://example.invalid/priv-b.git"}; !slices.Equal(cloned, want) {
		t.Errorf("CloneHidden cloned %q, want %q", cloned, want)
	}
}

// TestProvider_HidePrivate_RepoModeKeepsName asserts the repository the
// repository template names keeps its name under HidePrivate.
func TestProvider_HidePrivate_RepoModeKeepsName(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("Repository", repositorySecretResponseBody)
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{Transport: tr, DisableRetries: true})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	p := dataprovider.New("octocat", "secret", gql, mocks.NewEmptyREST(t), nil, dataprovider.Options{HidePrivate: true})
	repos, err := p.Repositories(context.Background())
	if err != nil {
		t.Fatalf("Repositories: %v", err)
	}
	if len(repos) != 1 || repos[0].NameWithOwner != "octocat/secret" || repos[0].Hidden != nil {
		t.Errorf("Repositories = %+v, want octocat/secret by name", repos)
	}
}

// repositorySecretResponseBody is a single-repo Repository operation
// response simulating an explicitly-requested private repo. The
// repo-mode bypass test pairs it with SkipPrivate: true to confirm the
// `--repo` argument wins over the global filter (synthesizeRepoResult
// never consults p.skipPrivate).
const repositorySecretResponseBody = `{
  "data": {
    "repository": {
      "databaseId": 9001,
      "name": "secret",
      "nameWithOwner": "octocat/secret",
      "description": "private repo, explicitly requested",
      "createdAt": "2020-01-01T00:00:00Z",
      "diskUsage": 0,
      "stargazerCount": 7,
      "forkCount": 0,
      "isArchived": false,
      "watchers": {"totalCount": 0},
      "languages": null,
      "deployments": {"totalCount": 0},
      "environments": {"totalCount": 0},
      "primaryLanguage": null,
      "licenseInfo": null,
      "defaultBranchRef": {"name": "main"},
      "owner": {"__typename": "User", "login": "octocat", "avatarUrl": "https://example.invalid/avatar.png"},
      "issues": {"totalCount": 0},
      "pullRequests": {"totalCount": 0}
    }
  }
}`

// flakyRepoTransport fails the first `fails` UserRepositories round-trips
// with a real 502 Bad Gateway response, then delegates to inner.
// fails < 0 fails every UserRepositories call. Non-repository operations
// (e.g. the User profile lookup) always pass through to inner so Profile
// resolves. It backs the batch=1 degraded-path test: the 502 must reach
// fetchRepoResult's batch-halving loop, which
// requires the HTTP layer to NOT swallow it via its own retries — hence
// newProviderNoHTTPRetry below disables the retryablehttp loop.
type flakyRepoTransport struct {
	inner *countingTransport
	mu    sync.Mutex
	fails int
}

func (f *flakyRepoTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	req.Body = io.NopCloser(strings.NewReader(string(body)))
	if operationName(string(body)) == "UserRepositories" {
		f.mu.Lock()
		if f.fails != 0 {
			if f.fails > 0 {
				f.fails--
			}
			f.mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusBadGateway,
				Status:     "502 Bad Gateway",
				Header:     http.Header{},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    req,
			}, nil
		}
		f.mu.Unlock()
	}
	return f.inner.RoundTrip(req)
}

// newProviderNoHTTPRetry builds a Provider whose HTTP client performs no
// retries (DisableRetries), so a transient error surfaces to
// fetchRepoResult on the first attempt instead of being absorbed by the
// retryablehttp loop. This isolates the dataprovider-level batch-halving
// retry logic under test.
func newProviderNoHTTPRetry(t *testing.T, transport http.RoundTripper) *dataprovider.Provider {
	t.Helper()
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{
		Transport:      transport,
		DisableRetries: true,
	})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return dataprovider.New("octocat", "", gql, mocks.NewEmptyREST(t), nil, dataprovider.Options{IncludeForks: true})
}

// TestProvider_RepoResult_BatchOneFailureEndsWalk asserts that once
// query-too-heavy failures have run through the whole halving phase
// (100→50→25→12→6→3→1 = 6 failures), a failure at batch=1 ends the walk
// instead of retrying the page: GitHub has then failed a page at every
// batch size, so it is unlikely to recover soon.
func TestProvider_RepoResult_BatchOneFailureEndsWalk(t *testing.T) {
	t.Parallel()
	inner := newCountingTransport()
	inner.setResponse("User", userResponseBody)
	inner.setResponse("UserRepositories", userRepositoriesResponseBody)
	// 6 halving failures + 1 batch=1 failure; the next call would succeed.
	tr := &flakyRepoTransport{inner: inner, fails: 7}
	p := newProviderNoHTTPRetry(t, tr)

	_, err := p.Repositories(context.Background())
	if err == nil || !strings.Contains(err.Error(), "page failed at batch=1") {
		t.Fatalf("Repositories error = %v, want the batch=1 failure", err)
	}
	tr.mu.Lock()
	defer tr.mu.Unlock()
	if tr.fails != 0 {
		t.Errorf("failures left = %d, want 0: the walk must stop after the first batch=1 failure", tr.fails)
	}
	if calls := inner.count("UserRepositories"); calls != 0 {
		t.Errorf("successful UserRepositories requests = %d, want 0", calls)
	}
}

// TestProvider_SkipPrivate_RepoModeBypassesFilter guards the carve-out
// from the issue's Acceptance ("Repository-mode bypasses the filter —
// the user explicitly chose this repo"). synthesizeRepoResult is the
// only producer in repo-mode; it does not — and must not — consult
// p.skipPrivate. Even with SkipPrivate=true and a repo that would be
// dropped by the account-wide paging filter, the synthesized list still
// contains the named repo.
func TestProvider_SkipPrivate_RepoModeBypassesFilter(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("Repository", repositorySecretResponseBody)
	p := newProviderWithRepo(t, "secret", tr)

	repos, err := p.Repositories(context.Background())
	if err != nil {
		t.Fatalf("Repositories: %v", err)
	}
	if got, want := len(repos), 1; got != want {
		t.Fatalf("len(Repositories) = %d, want %d (repo-mode must bypass skipPrivate)", got, want)
	}
	if got, want := repos[0].NameWithOwner, "octocat/secret"; got != want {
		t.Errorf("NameWithOwner = %q, want %q", got, want)
	}

	summary, err := p.RepositorySummary(context.Background())
	if err != nil {
		t.Fatalf("RepositorySummary: %v", err)
	}
	if summary == nil {
		t.Fatal("RepositorySummary returned nil in repo-mode")
	}
	if got, want := summary.Count, 1; got != want {
		t.Errorf("Count = %d, want %d (single synthesized repo)", got, want)
	}
}

// TestProvider_Repositories_EmptyDataNullReturnsError locks in the
// #732 fix at the dataprovider level: when GitHub's secondary rate
// limit path replies with HTTP 200 and `{"data": null}` (no errors
// envelope) to the UserRepositories paging query, the guard must
// surface it as ErrEmptyGraphQLResponse instead of the pre-fix
// behaviour of returning an empty repository list. This is the
// original victim call site from run 29016423801.
func TestProvider_Repositories_EmptyDataNullReturnsError(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserRepositories", `{"data":null}`)
	p := newProviderWith(t, tr)

	_, err := p.Repositories(context.Background())
	if err == nil {
		t.Fatalf("expected error for {\"data\":null} UserRepositories, got nil")
	}
	if !errors.Is(err, githubapi.ErrEmptyGraphQLResponse) {
		t.Fatalf("errors.Is(ErrEmptyGraphQLResponse) = false; err=%v", err)
	}
}

const oneDayWindowBody = `{"data":{"user":{"contributionsCollection":{"contributionCalendar":{"weeks":[{"firstDay":"2026-01-01","contributionDays":[{"date":"2026-01-01","contributionCount":5,"weekday":4,"color":"#40c463"}]}]}}}}}`

// TestProvider_UserContributions_FromSplitQueries verifies the activity
// aggregates and the mini calendar are assembled from the split
// single-field queries (#781) rather than one combined
// contributionsCollection selection, and that User alone fetches none
// of them.
func TestProvider_UserContributions_FromSplitQueries(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserContributionCommits", `{"data":{"user":{"contributionsCollection":{"totalCommitContributions":7293}}}}`)
	tr.setResponse("UserContributionPullRequestReviews", `{"data":{"user":{"contributionsCollection":{"totalPullRequestReviewContributions":68}}}}`)
	tr.setResponse("UserContributionPullRequests", `{"data":{"user":{"contributionsCollection":{"totalPullRequestContributions":290}}}}`)
	tr.setResponse("UserContributionIssues", `{"data":{"user":{"contributionsCollection":{"totalIssueContributions":443}}}}`)
	tr.setResponse("UserIsocalendar", oneDayWindowBody)
	p := newProviderWith(t, tr)

	if _, err := p.User(context.Background()); err != nil {
		t.Fatalf("User: %v", err)
	}
	if got := tr.count("UserContributionCommits") + tr.count("UserIsocalendar"); got != 0 {
		t.Errorf("User issued %d contribution queries, want 0", got)
	}
	if _, ok := p.CachedUserContributions(); ok {
		t.Error("CachedUserContributions reported a result before UserContributions ran")
	}

	contributions, err := p.UserContributions(context.Background())
	if err != nil {
		t.Fatalf("UserContributions: %v", err)
	}
	if n := tr.count("UserRepositoriesContributedTo"); n != 0 {
		t.Errorf("UserContributions queried repositoriesContributedTo %d times, want 0", n)
	}
	if cached, ok := p.CachedUserContributions(); !ok || cached != contributions {
		t.Errorf("CachedUserContributions = %p, %v; want the UserContributions result", cached, ok)
	}
	if contributions.Commits != 7293 {
		t.Errorf("Commits = %d, want 7293", contributions.Commits)
	}
	if contributions.PullRequestsReviewed != 68 {
		t.Errorf("PullRequestsReviewed = %d, want 68", contributions.PullRequestsReviewed)
	}
	if contributions.PullRequestsOpened != 290 {
		t.Errorf("PullRequestsOpened = %d, want 290", contributions.PullRequestsOpened)
	}
	if contributions.IssuesOpened != 443 {
		t.Errorf("IssuesOpened = %d, want 443", contributions.IssuesOpened)
	}
	// The trailing year is fetched as multiple week-aligned calendar
	// windows (not one full-year request that would trip the limit).
	if got := tr.count("UserIsocalendar"); got < 2 {
		t.Errorf("UserIsocalendar windows = %d, want the trailing year split into >=2 windows", got)
	}
	if len(contributions.RecentContributions) == 0 {
		t.Errorf("RecentContributions empty; want the trailing calendar days")
	}
}

// TestProvider_ContributedTo verifies repositoriesContributedTo is
// fetched by ContributedTo alone, and its best-effort contract: that
// field trips the resource limit on high-activity accounts, so a failure
// returns 0 (the header hides the row) and logs a warning instead of
// erroring.
func TestProvider_ContributedTo(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		body     string
		want     int
		wantWarn bool
	}{
		{"total", `{"data":{"user":{"repositoriesContributedTo":{"totalCount":12}}}}`, 12, false},
		{"resource limit", `{"errors":[{"message":"RESOURCE_LIMITS_EXCEEDED"}]}`, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr := newCountingTransport()
			tr.setResponse("User", userResponseBody)
			tr.setResponse("UserRepositoriesContributedTo", tc.body)
			var buf bytes.Buffer
			logger := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn}))
			gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{
				Transport:      tr,
				DisableRetries: true,
			})
			if err != nil {
				t.Fatalf("NewGraphQL: %v", err)
			}
			p := dataprovider.New("octocat", "", gql, mocks.NewEmptyREST(t), logger, dataprovider.Options{})

			if _, uerr := p.User(context.Background()); uerr != nil {
				t.Fatalf("User: %v", uerr)
			}
			if n := tr.count("UserRepositoriesContributedTo"); n != 0 {
				t.Errorf("User queried repositoriesContributedTo %d times, want 0", n)
			}
			if _, ok := p.CachedContributedTo(); ok {
				t.Error("CachedContributedTo reported a total before ContributedTo ran")
			}
			got, err := p.ContributedTo(context.Background())
			if err != nil {
				t.Fatalf("ContributedTo: %v", err)
			}
			if got != tc.want {
				t.Errorf("ContributedTo = %d, want %d", got, tc.want)
			}
			// A total GitHub could not count is not reported as cached.
			if n, ok := p.CachedContributedTo(); ok != !tc.wantWarn || n != tc.want {
				t.Errorf("CachedContributedTo = %d, %v; want %d, %v", n, ok, tc.want, !tc.wantWarn)
			}
			if warned := strings.Contains(buf.String(), "repositoriesContributedTo unavailable"); warned != tc.wantWarn {
				t.Errorf("warning logged = %v, want %v; log: %s", warned, tc.wantWarn, buf.String())
			}
		})
	}
}

// TestProvider_UserContributions_AggregateFailureErrors verifies that a
// split aggregate query failure surfaces as an error instead of a
// silently zeroed counter, and leaves User unaffected.
func TestProvider_UserContributions_AggregateFailureErrors(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserContributionCommits", `{"data":null}`)
	tr.setResponse("UserIsocalendar", oneDayWindowBody)
	p := newProviderWith(t, tr)

	if _, err := p.UserContributions(context.Background()); err == nil {
		t.Fatalf("expected UserContributions error when an aggregate query fails")
	}
	if _, ok := p.CachedUserContributions(); ok {
		t.Error("CachedUserContributions reported a result after UserContributions failed")
	}
	if _, err := p.User(context.Background()); err != nil {
		t.Fatalf("User: %v", err)
	}
}

// TestProvider_UserContributions_MissingPayload checks a response without
// a contributionsCollection is an error for a total, but only leaves the
// private contributions and the recent days out when theirs is missing or
// fails.
func TestProvider_UserContributions_MissingPayload(t *testing.T) {
	t.Parallel()
	const (
		noUser = `{"data":{"user":null}}`
		failed = `{"errors":[{"message":"RESOURCE_LIMITS_EXCEEDED"}]}`
	)
	for op, tc := range map[string]struct {
		body        string
		wantErr     bool
		wantPrivate int
		wantRecent  bool
	}{
		"UserContributionIssues":     {body: noUser, wantErr: true},
		"UserContributionRestricted": {body: noUser, wantRecent: true},
		"UserIsocalendar":            {body: failed, wantPrivate: 5},
	} {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			tr := newCountingTransport()
			tr.setResponse("User", userResponseBody)
			tr.setResponse("UserIsocalendar", oneDayWindowBody)
			for name, field := range map[string]string{
				"UserContributionCommits":            "totalCommitContributions",
				"UserContributionPullRequestReviews": "totalPullRequestReviewContributions",
				"UserContributionPullRequests":       "totalPullRequestContributions",
				"UserContributionIssues":             "totalIssueContributions",
				"UserContributionRestricted":         "restrictedContributionsCount",
			} {
				tr.setResponse(name, fmt.Sprintf(`{"data":{"user":{"contributionsCollection":{%q:5}}}}`, field))
			}
			tr.setResponse(op, tc.body)
			user, err := newProviderWith(t, tr).UserContributions(context.Background())
			if tc.wantErr {
				if err == nil {
					t.Fatalf("UserContributions = %+v, want an error", user)
				}
				return
			}
			if err != nil {
				t.Fatalf("UserContributions: %v", err)
			}
			if user.Commits != 5 || user.IssuesOpened != 5 {
				t.Errorf("Commits = %d, IssuesOpened = %d; want 5 each", user.Commits, user.IssuesOpened)
			}
			if user.RestrictedContributions != tc.wantPrivate {
				t.Errorf("RestrictedContributions = %d, want %d", user.RestrictedContributions, tc.wantPrivate)
			}
			if got := len(user.RecentContributions) > 0; got != tc.wantRecent {
				t.Errorf("RecentContributions = %v, want any: %v", user.RecentContributions, tc.wantRecent)
			}
		})
	}
}

// cancelOnTransport calls cancel instead of answering the first request
// for the operation op, or with afterFailure once the client has read a
// GraphQL error in answer to it.
type cancelOnTransport struct {
	inner        http.RoundTripper
	op           string
	cancel       context.CancelFunc
	afterFailure bool
	// canceled records that cancel was called.
	canceled atomic.Bool
}

func (c *cancelOnTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	req.Body = io.NopCloser(bytes.NewReader(body))
	if operationName(string(body)) == c.op && !c.canceled.Swap(true) {
		if c.afterFailure {
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": {"application/json"}},
				Body: &cancelOnClose{
					Reader: strings.NewReader(`{"errors":[{"message":"RESOURCE_LIMITS_EXCEEDED"}]}`),
					cancel: c.cancel,
				},
				Request: req,
			}, nil
		}
		c.cancel()
		return nil, context.Canceled
	}
	return c.inner.RoundTrip(req)
}

// cancelOnClose is a response body that calls cancel when closed.
type cancelOnClose struct {
	io.Reader
	cancel context.CancelFunc
}

func (c *cancelOnClose) Close() error {
	c.cancel()
	return nil
}

// TestProvider_UserContributions_CanceledNotCached checks a context
// canceled during an optional query, or right after it failed, is an
// error, and that a later call
// with a live context fetches the optional data.
func TestProvider_UserContributions_CanceledNotCached(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		op           string
		afterFailure bool
		// wantRecent is false when the calendar's own failure, which
		// CommitCalendar keeps, came before the cancellation.
		wantRecent bool
	}{
		"private canceled":              {op: "UserContributionRestricted", wantRecent: true},
		"private failed then canceled":  {op: "UserContributionRestricted", afterFailure: true, wantRecent: true},
		"calendar canceled":             {op: "UserIsocalendar", wantRecent: true},
		"calendar failed then canceled": {op: "UserIsocalendar", afterFailure: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inner := newCountingTransport()
			inner.setResponse("User", userResponseBody)
			inner.setResponse("UserIsocalendar", oneDayWindowBody)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			p := newProviderWith(t, &cancelOnTransport{inner: &contributionWindowTransport{inner: inner}, op: tc.op, afterFailure: tc.afterFailure, cancel: cancel})
			if user, err := p.UserContributions(ctx); !errors.Is(err, context.Canceled) {
				t.Fatalf("UserContributions = %+v, %v; want context.Canceled", user, err)
			}
			user, err := p.UserContributions(context.Background())
			if err != nil {
				t.Fatalf("UserContributions after the canceled call: %v", err)
			}
			if user.RestrictedContributions != 1 || (len(user.RecentContributions) > 0) != tc.wantRecent {
				t.Errorf("RestrictedContributions = %d, RecentContributions = %v; want 1 and any days: %v",
					user.RestrictedContributions, user.RecentContributions, tc.wantRecent)
			}
		})
	}
}

// contributionWindowTransport answers each contribution total with 1 for
// the trailing year and 10 for an explicit window, failing request number
// failAt of the operation failOp.
type contributionWindowTransport struct {
	inner  *countingTransport
	failOp string
	failAt int64

	mu sync.Mutex
	// starts holds the from bound of each explicit window by operation.
	starts map[string][]time.Time
}

func (c *contributionWindowTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	body, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	req.Body = io.NopCloser(bytes.NewReader(body))
	field, ok := map[string]string{
		"UserContributionCommits":            "totalCommitContributions",
		"UserContributionPullRequestReviews": "totalPullRequestReviewContributions",
		"UserContributionPullRequests":       "totalPullRequestContributions",
		"UserContributionIssues":             "totalIssueContributions",
		"UserContributionRestricted":         "restrictedContributionsCount",
	}[operationName(string(body))]
	if !ok {
		return c.inner.RoundTrip(req)
	}
	var query struct {
		Variables struct {
			From, To *time.Time
		} `json:"variables"`
	}
	if err := json.Unmarshal(body, &query); err != nil {
		return nil, err
	}
	op := operationName(string(body))
	total := 1
	if query.Variables.From != nil && query.Variables.To != nil {
		total = 10
		c.mu.Lock()
		if c.starts == nil {
			c.starts = map[string][]time.Time{}
		}
		c.starts[op] = append(c.starts[op], *query.Variables.From)
		c.mu.Unlock()
	}
	response := fmt.Sprintf(`{"data":{"user":{"contributionsCollection":{%q:%d}}}}`, field, total)
	if op == c.failOp && c.inner.count(op)+1 == c.failAt {
		response = `{"errors":[{"message":"RESOURCE_LIMITS_EXCEEDED"}]}`
	}
	c.inner.setResponse(op, response)
	return c.inner.RoundTrip(req)
}

// TestProvider_UserContributions_Indepth checks Options.Indepth sums each
// total over the windows of the account's lifetime, querying each window
// once, that the default asks for the trailing year once, that private
// contributions are counted over the same windows unless SkipPrivate is
// set, that a failed window is an error, not a partial sum, and that a
// failed private window only leaves the private contributions out.
func TestProvider_UserContributions_Indepth(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		indepth     bool
		skipPrivate bool
		failOp      string
	}{
		"trailing year":                 {},
		"trailing year without private": {skipPrivate: true},
		"lifetime":                      {indepth: true},
		"lifetime without private":      {indepth: true, skipPrivate: true},
		"failed window":                 {indepth: true, failOp: "UserContributionIssues"},
		"failed private window":         {indepth: true, failOp: "UserContributionRestricted"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inner := newCountingTransport()
			inner.setResponse("User", userResponseBody) // created 2010-01-01
			inner.setResponse("UserIsocalendar", oneDayWindowBody)
			transport := &contributionWindowTransport{inner: inner, failOp: tc.failOp, failAt: 3}
			p := newProviderWithOpts(t, transport,
				dataprovider.Options{Indepth: tc.indepth, SkipPrivate: tc.skipPrivate})

			user, err := p.UserContributions(context.Background())
			failPrivate := tc.failOp == "UserContributionRestricted"
			if tc.failOp != "" && !failPrivate {
				if err == nil {
					t.Fatalf("UserContributions = %+v, want an error", user)
				}
				return
			}
			if err != nil {
				t.Fatalf("UserContributions: %v", err)
			}
			requests := int(inner.count("UserContributionCommits"))
			want := 1
			if tc.indepth {
				if requests < 16 {
					t.Errorf("%d commit queries, want one per year since 2010", requests)
				}
				want = 10 * requests
			} else if requests != 1 {
				t.Errorf("%d commit queries, want 1", requests)
			}
			transport.mu.Lock()
			for op, starts := range transport.starts {
				seen := map[time.Time]bool{}
				for _, start := range starts {
					if seen[start] {
						t.Errorf("%s queried the window from %v more than once", op, start)
					}
					seen[start] = true
				}
			}
			transport.mu.Unlock()
			wantPrivate, wantPrivateRequests := want, requests
			if tc.skipPrivate {
				wantPrivate, wantPrivateRequests = 0, 0
			}
			if failPrivate {
				// The third window fails and ends the walk.
				wantPrivate, wantPrivateRequests = 0, 3
			}
			if user.RestrictedContributions != wantPrivate {
				t.Errorf("RestrictedContributions = %d, want %d", user.RestrictedContributions, wantPrivate)
			}
			if got := int(inner.count("UserContributionRestricted")); got != wantPrivateRequests {
				t.Errorf("%d private contribution queries, want %d", got, wantPrivateRequests)
			}
			for total, got := range map[string]int{
				"Commits":              user.Commits,
				"PullRequestsReviewed": user.PullRequestsReviewed,
				"PullRequestsOpened":   user.PullRequestsOpened,
				"IssuesOpened":         user.IssuesOpened,
			} {
				if got != want {
					t.Errorf("%s = %d, want %d", total, got, want)
				}
			}
		})
	}
}

// TestProvider_CommitCalendar_MergesWindows verifies the trailing-year
// calendar is stitched together from the windowed queries and the total
// is reconstructed as the sum of the per-day counts.
func TestProvider_CommitCalendar_MergesWindows(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("UserIsocalendar", oneDayWindowBody)
	p := newProviderWith(t, tr)

	cal, err := p.CommitCalendar(context.Background())
	if err != nil {
		t.Fatalf("CommitCalendar: %v", err)
	}
	if cal == nil {
		t.Fatal("CommitCalendar returned nil")
	}
	// The trailing year is fetched as multiple week-aligned windows; the
	// mock returns one week (one day, count 5) per window, so the merged
	// calendar concatenates one week per window and the total is the sum
	// of the per-day counts.
	calls := int(tr.count("UserIsocalendar"))
	if calls < 2 {
		t.Fatalf("UserIsocalendar windows = %d, want the trailing year split into >=2 windows", calls)
	}
	if len(cal.Weeks) != calls {
		t.Errorf("merged weeks = %d, want %d (one per window)", len(cal.Weeks), calls)
	}
	if cal.TotalContributions != 5*calls {
		t.Errorf("TotalContributions = %d, want %d (sum of per-day counts)", cal.TotalContributions, 5*calls)
	}
}

// TestProvider_SetLoginOnce replaces the login once and fails when
// called again.
func TestProvider_SetLoginOnce(t *testing.T) {
	t.Parallel()
	p := dataprovider.New("OctoCat", "", mocks.NewGraphQL(t, mocks.NewGraphQLMux(t)), mocks.NewEmptyREST(t), nil, dataprovider.Options{})
	if err := p.SetLogin("octocat"); err != nil || p.Login() != "octocat" {
		t.Fatalf("SetLogin = %v, login %q; want nil, octocat", err, p.Login())
	}
	if err := p.SetLogin("other"); err == nil || p.Login() != "octocat" {
		t.Errorf("second SetLogin = %v, login %q; want an error, octocat", err, p.Login())
	}
}

// contributedRepositoriesFixture answers UserContributedRepositories
// with a public and a private repository.
const contributedRepositoriesFixture = `{"data":{"user":{"repositoriesContributedTo":{"nodes":[
  {"fullDatabaseId":"11","nameWithOwner":"other/lib","url":"https://example.invalid/lib","isPrivate":false,
   "languages":{"edges":[{"size":10,"node":{"name":"Rust","color":"#dea584"}}]}},
  {"fullDatabaseId":"12","nameWithOwner":"corp/secret","url":"https://example.invalid/secret","isPrivate":true,"languages":null}
]}}}}`

// TestProvider_ContributedRepositories asserts the contributed
// repositories are given as Repositories gives the account's own:
// named when private ones are shown, a private one hidden by its ID
// and cloned through CloneHidden under HidePrivate, and left out under
// SkipPrivate.
func TestProvider_ContributedRepositories(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name string
		opts dataprovider.Options
		want []string
	}{
		{"shown", dataprovider.Options{}, []string{"other/lib", "corp/secret"}},
		{"hidden", dataprovider.Options{HidePrivate: true}, []string{"other/lib", ""}},
		{"excluded", dataprovider.Options{HidePrivate: true, SkipPrivate: true}, []string{"other/lib"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tr := newCountingTransport()
			tr.setResponse("UserContributedRepositories", contributedRepositoriesFixture)
			p := newProviderWithOpts(t, tr, tc.opts)
			repos, err := p.ContributedRepositories(context.Background(), 100)
			if err != nil {
				t.Fatalf("ContributedRepositories: %v", err)
			}
			names := make([]string, 0, len(repos))
			for _, repo := range repos {
				names = append(names, repo.NameWithOwner)
			}
			if !slices.Equal(names, tc.want) {
				t.Fatalf("names = %v, want %v", names, tc.want)
			}
			if langs := repos[0].Languages; len(langs) != 1 || langs[0].Color != "#dea584" {
				t.Errorf("languages = %+v, want Rust with its color", langs)
			}
			if len(repos) < 2 {
				return
			}
			private := repos[1]
			if !private.IsPrivate() {
				t.Errorf("private repository = %+v, want it private", private)
			}
			if !tc.opts.HidePrivate {
				return
			}
			if private.Hidden == nil || private.Hidden.ID != "12" || private.URL != "" {
				t.Fatalf("private repository = %+v, want hidden by ID 12 without URL", private)
			}
			var cloned string
			_, err = p.CloneHidden(context.Background(), private.Hidden, "/tmp/dst", func(_ context.Context, dst, url string) (string, error) {
				cloned = url
				return dst, nil
			})
			if err != nil || cloned != "https://example.invalid/secret.git" {
				t.Errorf("CloneHidden = %v from %q, want https://example.invalid/secret.git", err, cloned)
			}
		})
	}
}
