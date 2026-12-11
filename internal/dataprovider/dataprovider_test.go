package dataprovider_test

import (
	"bytes"
	"context"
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
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/privacy"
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
	return dataprovider.New("octocat", "", gql, nil, nil, dataprovider.Options{})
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
	return dataprovider.New("octocat", repo, gql, nil, nil, dataprovider.Options{SkipPrivate: true})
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
	return dataprovider.New("octocat", "", gql, nil, nil, opts)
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
      "company": ""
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
            "fullDatabaseId": "1",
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
            "fullDatabaseId": "2",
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

// TestProvider_Repositories_CarriesDatabaseID asserts each repository,
// forks included, keeps its GitHub ID, which the JSON output names a
// private repository by.
func TestProvider_Repositories_CarriesDatabaseID(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserRepositories", userRepositoriesResponseBody)
	repos, err := newProviderWith(t, tr).AllRepositories(context.Background())
	if err != nil {
		t.Fatalf("AllRepositories: %v", err)
	}
	if len(repos) != 2 || repos[0].DatabaseID != "1" || repos[1].DatabaseID != "2" {
		t.Errorf("Repositories = %+v, want DatabaseID 1 and 2", repos)
	}
}

// TestProvider_Repositories_WithoutFullDatabaseID asserts a repository
// GitHub returns no fullDatabaseId for has an empty DatabaseID, which the
// JSON output leaves out under redact.
func TestProvider_Repositories_WithoutFullDatabaseID(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserRepositories", strings.ReplaceAll(userRepositoriesResponseBody, `"fullDatabaseId": "1",`, `"fullDatabaseId": null,`))
	repos, err := newProviderWith(t, tr).AllRepositories(context.Background())
	if err != nil {
		t.Fatalf("AllRepositories: %v", err)
	}
	if len(repos) != 2 || repos[0].DatabaseID != "" || repos[1].DatabaseID != "2" {
		t.Errorf("Repositories = %+v, want DatabaseID \"\" and 2", repos)
	}
}

// userRepositoriesSkipPrivateFixture is a four-node paging fixture
// (2 public + 2 private) used by the repositories_skip_private (#656)
// tests. Each node carries a distinct stargazerCount so the filter's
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
            "databaseId": 1, "id": "R1", "name": "pub-a",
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
            "databaseId": 2, "id": "R2", "name": "priv-a",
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
            "databaseId": 3, "id": "R3", "name": "pub-b",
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
            "databaseId": 4, "id": "R4", "name": "priv-b",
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

// TestProvider_SkipPrivate_FiltersFromList guards the
// repositories_skip_private (#656) acceptance: when the flag is on, the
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

// repositorySecretResponseBody is a single-repo Repository operation
// response simulating an explicitly-requested private repo. The
// repo-mode bypass test pairs it with SkipPrivate: true to confirm the
// `--repo` argument wins over the global filter (synthesizeRepoResult
// never consults p.skipPrivate).
const repositorySecretResponseBody = `{
  "data": {
    "repository": {
      "databaseId": 9001,
      "fullDatabaseId": "9001",
      "name": "secret",
      "nameWithOwner": "octocat/secret",
      "description": "private repo, explicitly requested",
      "createdAt": "2020-01-01T00:00:00Z",
      "diskUsage": 0,
      "stargazerCount": 7,
      "forkCount": 0,
      "isArchived": false,
      "isPrivate": true,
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
// with a transient (503) error, then delegates to inner. fails < 0 fails
// every UserRepositories call. Non-repository operations (e.g. the User
// profile lookup) always pass through to inner so Profile resolves. It
// backs the batch=1 degraded-path retry regression tests (#748): the
// transient error must reach fetchRepoResult's batch-halving loop, which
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
			return nil, errors.New("503 Service Unavailable")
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
	return dataprovider.New("octocat", "", gql, nil, nil, dataprovider.Options{IncludeForks: true})
}

// TestProvider_RepoResult_BatchOneRecoversAfterHalvingPhase is the #748
// regression: transient failures run continuously through the entire
// batch-halving phase (100→50→25→12→6→3→1 = 6 failures) and then one
// more at batch=1 before the fetch finally succeeds. Before the fix the
// halving phase and the batch=1 phase shared one counter, so the six
// halving failures alone exhausted maxConsecutiveAttempts and the first
// batch=1 failure errored out — the batch=1 success below was never
// reached. With batch=1 owning its own retry budget the loop rides out
// the transient burst and returns the repositories.
func TestProvider_RepoResult_BatchOneRecoversAfterHalvingPhase(t *testing.T) {
	t.Parallel()
	inner := newCountingTransport()
	inner.setResponse("User", userResponseBody)
	inner.setResponse("UserRepositories", userRepositoriesResponseBody)
	// 6 halving failures + 1 batch=1 failure, then success.
	tr := &flakyRepoTransport{inner: inner, fails: 7}
	p := newProviderNoHTTPRetry(t, tr)

	repos, err := p.Repositories(context.Background())
	if err != nil {
		t.Fatalf("Repositories: expected recovery after transient burst, got %v", err)
	}
	if got, want := len(repos), 2; got != want {
		t.Fatalf("len(Repositories) = %d, want %d (both nodes accumulated on the successful batch=1 page)", got, want)
	}
}

// TestProvider_RepoResult_BatchOneExhaustsBudget locks the error contract
// when batch=1 never recovers: the message must report the actual number
// of batch=1 retries (6), not the shared counter's inflated total.
func TestProvider_RepoResult_BatchOneExhaustsBudget(t *testing.T) {
	t.Parallel()
	inner := newCountingTransport()
	inner.setResponse("User", userResponseBody)
	inner.setResponse("UserRepositories", userRepositoriesResponseBody)
	// fails < 0: every UserRepositories call fails transiently forever.
	tr := &flakyRepoTransport{inner: inner, fails: -1}
	p := newProviderNoHTTPRetry(t, tr)

	_, err := p.Repositories(context.Background())
	if err == nil {
		t.Fatal("Repositories: expected error when batch=1 never recovers")
	}
	if !strings.Contains(err.Error(), "batch=1 failed after 6 retries") {
		t.Fatalf("error = %q, want it to report 6 batch=1 retries", err.Error())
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
	if got, want := repos[0].NameWithOwner, "(private 9001)"; got != want {
		t.Errorf("NameWithOwner = %q, want %q", got, want)
	}
	if got, want := repos[0].Visibility, "private"; got != want {
		t.Errorf("Visibility = %q, want %q", got, want)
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

// TestProvider_RepoMode_CarriesDatabaseID asserts the repository-mode
// target keeps its GitHub ID, which the JSON output names a private
// repository by.
func TestProvider_RepoMode_CarriesDatabaseID(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("Repository", repositorySecretResponseBody)
	repos, err := newProviderWithRepo(t, "secret", tr).Repositories(context.Background())
	if err != nil {
		t.Fatalf("Repositories: %v", err)
	}
	if len(repos) != 1 || repos[0].DatabaseID != "9001" {
		t.Errorf("Repositories = %+v, want one with DatabaseID 9001", repos)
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
			p := dataprovider.New("octocat", "", gql, nil, logger, dataprovider.Options{})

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

// TestProvider_PrivateRepositoriesNamedByAlias asserts the account-wide
// paging fetch names each private repository by its alias, without its
// URL or description, and records it so its name is redacted elsewhere.
func TestProvider_PrivateRepositoriesNamedByAlias(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserRepositories", strings.Replace(userRepositoriesSkipPrivateFixture,
		`"databaseId": 2,`, `"databaseId": 2, "fullDatabaseId": "2",`, 1))
	private := privacy.New(privacy.GitHubID)
	repos, err := newProviderWithOpts(t, tr, dataprovider.Options{PrivateRepos: private}).Repositories(context.Background())
	if err != nil {
		t.Fatalf("Repositories: %v", err)
	}
	var aliased *plugins.Repository
	for idx := range repos {
		if strings.Contains(repos[idx].NameWithOwner, "octocat/priv") {
			t.Errorf("private repository named: %+v", repos[idx])
		}
		if repos[idx].NameWithOwner == "(private 2)" {
			aliased = &repos[idx]
		}
	}
	if aliased == nil {
		t.Fatalf("Repositories = %+v, want one under (private 2)", repos)
	}
	if aliased.URL != "" || aliased.Description != "" {
		t.Errorf("aliased repository keeps URL %q, description %q", aliased.URL, aliased.Description)
	}
	if got := private.CloneURL("(private 2)"); got != "https://example.invalid/priv-a.git" {
		t.Errorf("CloneURL = %q", got)
	}
	if got := private.Text("octocat/priv-a failed"); got != "(private 2) failed" {
		t.Errorf("Text = %q, want the name recorded", got)
	}
}

// restPathTransport answers GraphQL through graphql and records the
// path of each REST request, answering it with an empty list.
type restPathTransport struct {
	graphql *countingTransport
	mu      sync.Mutex
	paths   []string
}

func (transport *restPathTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodPost {
		return transport.graphql.RoundTrip(req)
	}
	transport.mu.Lock()
	transport.paths = append(transport.paths, req.URL.Path)
	transport.mu.Unlock()
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(`[]`)),
		Request:    req,
	}, nil
}

// TestProvider_RepoModePrivateUsesID asserts the repository template's
// private repository is named by its alias and its REST calls use its
// ID, not its name.
func TestProvider_RepoModePrivateUsesID(t *testing.T) {
	t.Parallel()
	transport := &restPathTransport{graphql: newCountingTransport()}
	transport.graphql.setResponse("Repository", repositorySecretResponseBody)
	opts := httpx.Options{Transport: transport, DisableRetries: true}
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", opts)
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	rest, err := githubapi.NewREST(config.NewToken("ghp_test"), "", opts)
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	private := privacy.New(privacy.GitHubID)
	repo, err := dataprovider.New("octocat", "secret", gql, rest, nil, dataprovider.Options{PrivateRepos: private}).Repo(context.Background())
	if err != nil {
		t.Fatalf("Repo: %v", err)
	}
	if repo.NameWithOwner() != "(private 9001)" || repo.Description != "" || repo.Owner != "" || repo.OwnerAvatar != "" {
		t.Errorf("Repo = %q, description %q, owner %q, avatar %q; want (private 9001) without description or owner",
			repo.NameWithOwner(), repo.Description, repo.Owner, repo.OwnerAvatar)
	}
	if len(transport.paths) == 0 {
		t.Fatal("no REST requests")
	}
	for _, path := range transport.paths {
		if !strings.HasPrefix(path, "/repositories/9001/") {
			t.Errorf("REST path %q, want it under /repositories/9001/", path)
		}
	}
}

// TestProvider_WarnsOnMissingDatabaseID asserts the provider warns for
// each repository GitHub gave no ID for, naming a private one only by
// its alias.
func TestProvider_WarnsOnMissingDatabaseID(t *testing.T) {
	t.Parallel()
	tr := newCountingTransport()
	tr.setResponse("User", userResponseBody)
	tr.setResponse("UserRepositories", userRepositoriesSkipPrivateFixture)
	gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{Transport: tr, DisableRetries: true})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	var out bytes.Buffer
	private := privacy.New(privacy.GitHubID)
	logger := private.Logger(slog.New(slog.NewTextHandler(&out, nil)))
	provider := dataprovider.New("octocat", "", gql, nil, logger, dataprovider.Options{PrivateRepos: private})
	repos, err := provider.Repositories(context.Background())
	if err != nil {
		t.Fatalf("Repositories: %v", err)
	}
	warnings := strings.Count(out.String(), "GitHub gave no repository ID")
	if warnings != len(repos) {
		t.Errorf("warnings = %d, want one per repository (%d): %s", warnings, len(repos), out.String())
	}
	if !strings.Contains(out.String(), `repo="(private #`) || strings.Contains(out.String(), "octocat/priv") {
		t.Errorf("warnings name a private repository: %s", out.String())
	}
}

// fixedResponseTransport answers every request with status and body.
type fixedResponseTransport struct {
	status int
	body   string
}

func (transport fixedResponseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: transport.status,
		Header:     http.Header{"Content-Type": []string{"application/json"}},
		Body:       io.NopCloser(strings.NewReader(transport.body)),
		Request:    req,
	}, nil
}

// TestProvider_RepoModeFirstLookupErrorWithheld asserts a failed first
// lookup of the repository template's repository does not name it while
// names are hidden, and is classified as an input or retryable error as
// it is under Slug, where it names the repository.
func TestProvider_RepoModeFirstLookupErrorWithheld(t *testing.T) {
	t.Parallel()
	cases := map[string]fixedResponseTransport{
		"not found":     {http.StatusOK, `{"data":{"repository":null}}`},
		"graphql error": {http.StatusOK, `{"data":{"repository":null},"errors":[{"type":"NOT_FOUND","message":"Could not resolve to a Repository with the name 'octocat/secret'."}]}`},
		"server error":  {http.StatusBadGateway, `{"message":"bad gateway octocat/secret"}`},
	}
	for name, transport := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			lookup := func(mode privacy.Mode) error {
				gql, err := githubapi.NewGraphQL(config.NewToken("ghp_test"), "", httpx.Options{Transport: transport, DisableRetries: true})
				if err != nil {
					t.Fatalf("NewGraphQL: %v", err)
				}
				_, err = dataprovider.New("octocat", "secret", gql, nil, nil,
					dataprovider.Options{PrivateRepos: privacy.New(mode)}).Repo(context.Background())
				if err == nil {
					t.Fatalf("%s: Repo succeeded, want an error", mode)
				}
				return err
			}
			shown := lookup(privacy.Slug)
			if !strings.Contains(shown.Error(), "octocat/secret") {
				t.Errorf("Slug: error %q, want it to name the repository", shown)
			}
			var shownInput *xerrors.InputError
			var shownRetry *xerrors.RetryableError
			for _, mode := range []privacy.Mode{privacy.GitHubID, privacy.Random} {
				hidden := lookup(mode)
				if strings.Contains(hidden.Error(), "secret") || !strings.Contains(hidden.Error(), "config_private_repository_id") {
					t.Errorf("%s: error %q, want it neither to name the repository nor to lack the hint", mode, hidden)
				}
				var input *xerrors.InputError
				var retry *xerrors.RetryableError
				if errors.As(hidden, &input) != errors.As(shown, &shownInput) || errors.As(hidden, &retry) != errors.As(shown, &shownRetry) {
					t.Errorf("%s: error %q classified unlike %q under Slug", mode, hidden, shown)
				}
			}
		})
	}
}
