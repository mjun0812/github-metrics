// Package integration_test covers User Story 5 (P3) of the project
// foundation spec: end-to-end engine.Compute against a mocked GraphQL
// backend. The test deliberately does NOT exercise rendering — the M1
// engine returns once the plugin pipeline finishes populating Data,
// because the actual SVG/JSON marshaller is a M2 task.
package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/render"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"

	// Side-effect imports keep the P3 plugins (topics, starlists)
	// registered in the global plugin registry. Without this, the JSON
	// golden would differ depending on whether topics/starlists happen
	// to be registered elsewhere in the test binary.
	_ "github.com/mjun0812/github-metrics/internal/plugins/starlists"
	_ "github.com/mjun0812/github-metrics/internal/plugins/topics"

	// #602: register the opt-in header plugin so the
	// TestComputePNG_E2E (and any other integration test that runs
	// engine.Compute without pulling cmd/metrics-cli's plugin manifest)
	// can render the identity card when plugin_header=yes is set.
	// Without this side-effect import, the partial dispatcher silently
	// skips "plugin.header" because no Lookup is registered.
	_ "github.com/mjun0812/github-metrics/internal/plugins/header"

	// #625: register the base plugin so the activity+community and
	// repositories static partials have a Result to read when the
	// integration suite drives engine.Compute with plugin_base=yes.
	_ "github.com/mjun0812/github-metrics/internal/plugins/base"
)

// graphQLFixture is a tiny RoundTripper that inspects the GraphQL
// request body, identifies the operation name, and returns the
// pre-registered payload.
type graphQLFixture struct {
	responses map[string]string
	calls     atomic.Int32

	mu  sync.Mutex
	ops map[string]int
}

func newGraphQLFixture() *graphQLFixture {
	return &graphQLFixture{responses: map[string]string{}, ops: map[string]int{}}
}

// opCalls reports how many requests named operation op.
func (g *graphQLFixture) opCalls(op string) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.ops[op]
}

func (g *graphQLFixture) On(op, body string) { g.responses[op] = body }

// onContributionDefaults registers canned responses for the split
// contributionsCollection queries (five single-field aggregates + the
// windowed mini calendar) so UserContributions succeeds. Each op is only
// filled when a test has not already registered its own response, so
// callers keep full control over the values they assert on.
func (g *graphQLFixture) onContributionDefaults() {
	for op, body := range map[string]string{
		"UserContributionCommits":            userContributionCommitsOctocat,
		"UserContributionPullRequestReviews": userContributionPullRequestReviewsOcto,
		"UserContributionPullRequests":       userContributionPullRequestsOctocat,
		"UserContributionIssues":             userContributionIssuesOctocat,
		"UserContributionRestricted":         userContributionRestrictedZero,
		"UserIsocalendar":                    userIsocalendarEmpty,
	} {
		if _, ok := g.responses[op]; !ok {
			g.On(op, body)
		}
	}
}

func (g *graphQLFixture) RoundTrip(req *http.Request) (*http.Response, error) {
	g.calls.Add(1)
	body, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()

	var payload struct {
		OpName    string         `json:"operationName"`
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	_ = json.Unmarshal(body, &payload)
	g.mu.Lock()
	g.ops[payload.OpName]++
	g.mu.Unlock()

	// GitHub fails the whole query when a connection asks for more than
	// 100 records (or a negative count), which blanks the card. Every
	// query names its page-size variables `first` / `<x>First`.
	for name, v := range payload.Variables {
		size, isNumber := v.(float64)
		if !isNumber || !strings.HasSuffix(strings.ToLower(name), "first") {
			continue
		}
		if size < 0 || size > 100 {
			return jsonResponse(req, http.StatusOK, fmt.Sprintf(
				`{"errors":[{"type":"EXCESSIVE_PAGINATION","message":"%s: $%s=%v is outside the 0..100 range GitHub accepts for first"}]}`,
				payload.OpName, name, size)), nil
		}
	}

	resp, ok := g.responses[payload.OpName]
	if !ok {
		resp = `{"errors":[{"message":"no fixture for operation ` + payload.OpName + `"}]}`
		return jsonResponse(req, http.StatusBadRequest, resp), nil
	}
	return jsonResponse(req, http.StatusOK, resp), nil
}

func jsonResponse(req *http.Request, status int, body string) *http.Response {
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

// fixtures captures the canned GraphQL responses we use across every
// test case. Keeping them in one place documents the assumed user
// payload shape.
const (
	userOctocat = `{
		"data": {
			"user": {
				"databaseId": 12345,
				"id": "MDQ6VXNlcjEyMzQ1",
				"login": "octocat",
				"name": "The Octocat",
				"location": "San Francisco",
				"createdAt": "2008-01-14T04:33:35Z",
				"avatarUrl": "https://avatars.githubusercontent.com/u/12345?v=4",
				"websiteUrl": "https://github.com",
				"twitterUsername": null,
				"email": "",
				"bio": "Mascot",
				"company": "@github",
				"followers": {"totalCount": 1555},
				"following": {"totalCount": 617},
				"watching": {"totalCount": 16},
				"sponsorshipsAsMaintainer": {"totalCount": 4},
				"organizations": {"totalCount": 2},
				"sponsorshipsAsSponsor": {"totalCount": 0},
				"starredRepositories": {"totalCount": 310},
				"issueComments": {"totalCount": 333},
				"contributionsCollection": {
					"totalCommitContributions": 7293,
					"totalPullRequestReviewContributions": 68,
					"totalPullRequestContributions": 290,
					"totalIssueContributions": 443,
					"contributionCalendar": {"totalContributions": 8000, "weeks": []}
				}
			}
		}
	}`

	// M4 fixture: hasNextPage:false terminates the new base-plugin
	// batch-halving paging loop after the first page. totalCount stays
	// 250 so the assertion on Computed.Repositories.Count still holds.
	userRepositories250 = `{
		"data": {
			"user": {
				"repositories": {
					"totalCount": 250,
					"pageInfo": {"hasNextPage": false, "endCursor": null},
					"nodes": [
						{"databaseId": 1, "id": "R_kgDOA", "name": "alpha", "nameWithOwner": "octocat/alpha", "url": "https://github.com/octocat/alpha", "isPrivate": false, "isFork": false, "stargazerCount": 100, "forkCount": 10, "watchers": {"totalCount": 5}},
						{"databaseId": 2, "id": "R_kgDOB", "name": "beta",  "nameWithOwner": "octocat/beta",  "url": "https://github.com/octocat/beta",  "isPrivate": false, "isFork": false, "stargazerCount":  50, "forkCount":  3, "watchers": {"totalCount": 2}}
					]
				}
			}
		}
	}`

	// The activity aggregates now travel in their own single-field
	// queries (GitHub rejects two or more under one contributionsCollection
	// request). These reproduce the octocat totals that used to live inline
	// in userOctocat so the goldens stay stable.
	userContributionCommitsOctocat         = `{"data":{"user":{"contributionsCollection":{"totalCommitContributions":7293}}}}`
	userContributionPullRequestReviewsOcto = `{"data":{"user":{"contributionsCollection":{"totalPullRequestReviewContributions":68}}}}`
	userContributionPullRequestsOctocat    = `{"data":{"user":{"contributionsCollection":{"totalPullRequestContributions":290}}}}`
	userContributionIssuesOctocat          = `{"data":{"user":{"contributionsCollection":{"totalIssueContributions":443}}}}`
	userContributionRestrictedZero         = `{"data":{"user":{"contributionsCollection":{"restrictedContributionsCount":0}}}}`
	userRepositoriesContributedToOcto      = `{"data":{"user":{"repositoriesContributedTo":{"totalCount":42}}}}`

	// The trailing mini calendar is reconstructed from windowed
	// contributionsCollection(from,to) queries. An empty week list keeps
	// RecentContributions / commit_calendar null, matching the previous
	// empty inline calendar.
	userIsocalendarEmpty = `{"data":{"user":{"contributionsCollection":{"contributionCalendar":{"weeks":[]}}}}}`

	orgGithub = `{
		"data": {
			"organization": {
				"databaseId": 9919,
				"id": "MDEyOk9yZ2FuaXphdGlvbjk5MTk=",
				"login": "github",
				"name": "GitHub",
				"location": null,
				"createdAt": "2008-04-10T00:00:00Z",
				"avatarUrl": "https://avatars.githubusercontent.com/u/9919?v=4",
				"websiteUrl": "https://github.com",
				"email": null,
				"description": "How people build software."
			}
		}
	}`

	// M4: base.runOrganization now also fetches members. The minimal
	// payload below keeps the existing integration tests green without
	// changing their assertions.
	orgMembersEmpty = `{
		"data": {
			"organization": {
				"membersWithRole": {
					"totalCount": 0,
					"pageInfo": {"hasNextPage": false, "endCursor": null},
					"nodes": []
				}
			}
		}
	}`

	orgRepositories12 = `{
		"data": {
			"organization": {
				"repositories": {
					"totalCount": 12,
					"pageInfo": {"hasNextPage": false, "endCursor": null},
					"nodes": [
						{"databaseId": 100, "id": "R_kgDOX", "name": "site", "nameWithOwner": "github/site", "url": "https://github.com/github/site", "isPrivate": false, "isFork": false, "stargazerCount": 7, "forkCount": 1, "watchers": {"totalCount": 4}}
					]
				}
			}
		}
	}`
)

func newEngineDeps(t testing.TB, gqlBody map[string]string) (engine.Deps, *graphQLFixture) {
	t.Helper()
	fixture := newGraphQLFixture()
	for op, body := range gqlBody {
		fixture.On(op, body)
	}
	// Auto-register the split contributionsCollection queries so
	// UserContributions succeeds; callers may override any of them via
	// gqlBody.
	fixture.onContributionDefaults()

	gql, err := githubapi.NewGraphQL(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost/graphql",
		httpx.Options{Transport: fixture, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	// Every REST path answers 404 until newEngineDepsWithREST
	// replaces the client.
	rest, err := githubapi.NewREST(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost",
		httpx.Options{Transport: githubapi.NewMockTransport(), DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	return engine.Deps{
		GraphQL:    gql,
		REST:       rest,
		HTTPClient: newPixelHTTPClient(),
		Now:        time.Now,
		// Inject a FakeRenderer so the M3 dispatch path can be
		// exercised without starting a real browser.
		Render: &render.FakeRenderer{},
	}, fixture
}

// newEngineDepsWithREST extends newEngineDeps with a REST client backed
// by a mocks.RESTMux. restSetup is called with the mux before the REST
// client is constructed, allowing callers to register path handlers.
// Plugins that gate behavior on OAuth scopes (sponsors, traffic)
// need the "/" path registered with an X-OAuth-Scopes header.
//
// The activity plugin has no enable gate and always runs whenever a
// REST client is wired in (see internal/plugins/activity/activity.go),
// so we register an empty `/users/{login}/events` feed by default. The
// `login` argument is consulted to keep the path stable across logins.
// Callers may override the handler via restSetup if they need real
// events data.
func newEngineDepsWithREST(t *testing.T, login string, gqlBody map[string]string, restSetup func(*mocks.RESTMux)) (engine.Deps, *graphQLFixture) {
	t.Helper()
	deps, fixture := newEngineDeps(t, gqlBody)
	restMux := mocks.NewRESTMux(t)
	if login != "" {
		restMux.OnBody("/users/"+login+"/events", 200, "[]")
	}
	if restSetup != nil {
		restSetup(restMux)
	}
	rest, err := githubapi.NewREST(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost",
		httpx.Options{Transport: restMux, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	deps.REST = rest
	return deps, fixture
}

// TestEngine_ComputeUser is US5 AS1 + AS2 combined: with mocked
// GraphQL returning octocat and 250 repositories, Compute wires a
// Provider that resolves Provider.User and Provider.RepositorySummary.
//
// #605: after base deletion the engine no longer eagerly populates
// pc.Data.User / pc.Data.Computed.* — the canonical values live behind
// the per-request dataprovider, exposed via Result.Provider.
func TestEngine_ComputeUser(t *testing.T) {
	t.Parallel()

	deps, fixture := newEngineDeps(t, map[string]string{
		"User":             userOctocat,
		"UserRepositories": userRepositories250,
	})

	res, err := engine.Compute(context.Background(), engine.Request{
		Login: "octocat",
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}

	if res.Provider == nil {
		t.Fatal("Result.Provider is nil")
	}
	user, err := res.Provider.User(context.Background())
	if err != nil || user == nil {
		t.Fatalf("Provider.User: %v (user=%v)", err, user)
	}
	if user.Login != "octocat" {
		t.Errorf("login = %q, want octocat", user.Login)
	}
	summary, err := res.Provider.RepositorySummary(context.Background())
	if err != nil || summary == nil {
		t.Fatalf("Provider.RepositorySummary: %v (summary=%v)", err, summary)
	}
	if summary.Count != 250 {
		t.Errorf("Repositories.Count = %d, want 250", summary.Count)
	}
	if summary.Stargazers != 150 {
		t.Errorf("Stargazers = %d, want 150", summary.Stargazers)
	}
	if summary.Forks != 13 {
		t.Errorf("Forks = %d, want 13", summary.Forks)
	}
	if len(res.Errors) != 0 {
		t.Errorf("Result.Errors = %v", res.Errors)
	}
	if got := fixture.calls.Load(); got < 2 {
		t.Errorf("expected at least 2 GraphQL calls, got %d", got)
	}
}

// TestEngine_ComputeUserLoginFromGitHub replaces a user input that does not
// exactly match the login GitHub returns with that login, with a
// warning, before any plugin runs.
func TestEngine_ComputeUserLoginFromGitHub(t *testing.T) {
	t.Parallel()
	deps, _ := newEngineDeps(t, map[string]string{"User": userOctocat})
	var logs bytes.Buffer
	deps.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	res, err := engine.Compute(context.Background(), engine.Request{
		Login:   "OctoCat",
		Format:  "json",
		Account: plugins.AccountUser,
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	prov, ok := res.Provider.(*dataprovider.Provider)
	if !ok || prov.Login() != "octocat" {
		t.Errorf("provider login = %v, want octocat", res.Provider)
	}
	if !strings.Contains(logs.String(), "does not exactly match the login GitHub returns") || !strings.Contains(logs.String(), "user=OctoCat") {
		t.Errorf("log has no warning for the user input:\n%s", logs.String())
	}
}

// TestEngine_ComputeOrganization is US5 AS3: organization dispatch
// uses the GraphQL Organization queries, and the requested AccountUser
// is overridden with AccountOrganization.
func TestEngine_ComputeOrganization(t *testing.T) {
	t.Parallel()

	deps, _ := newEngineDeps(t, map[string]string{
		"Organization":             orgGithub,
		"OrganizationMembers":      orgMembersEmpty,
		"OrganizationRepositories": orgRepositories12,
	})

	res, err := engine.Compute(context.Background(), engine.Request{
		Login:   "github",
		Account: plugins.AccountUser,
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.Data.Account != plugins.AccountOrganization {
		t.Errorf("Account = %q", res.Data.Account)
	}
	if res.Provider == nil {
		t.Fatal("Result.Provider is nil")
	}
	org, err := res.Provider.Organization(context.Background())
	if err != nil || org == nil {
		t.Fatalf("Provider.Organization: %v (org=%v)", err, org)
	}
	if org.Login != "github" {
		t.Errorf("Organization.Login = %q, want github", org.Login)
	}
	summary, err := res.Provider.RepositorySummary(context.Background())
	if err != nil || summary == nil {
		t.Fatalf("Provider.RepositorySummary: %v", err)
	}
	if summary.Count != 12 {
		t.Errorf("Repositories.Count = %d, want 12", summary.Count)
	}
}

func TestEngine_OrganizationSkipsOnlyDeniedMembers(t *testing.T) {
	t.Parallel()
	for _, sample := range []struct {
		field     string
		wantCalls int
	}{
		{"membersWithRole", 0},
		{"packages", 1},
	} {
		t.Run(sample.field, func(t *testing.T) {
			t.Parallel()
			denied := fmt.Sprintf(`{"data":{"organization":null},"errors":[{"type":"FORBIDDEN",
				"path":["organization",%q],"message":"Resource not accessible by integration"}]}`, sample.field)
			deps, fixture := newEngineDeps(t, map[string]string{
				"User":                     `{"data":{"user":null}}`,
				"Organization":             denied,
				"OrganizationBasic":        orgGithub,
				"OrganizationMembers":      orgMembersEmpty,
				"OrganizationRepositories": orgRepositories12,
			})
			if sample.field == "membersWithRole" {
				fixture.On("OrganizationMembers", denied)
			}
			result, err := engine.Compute(t.Context(), engine.Request{
				Login: "github", Account: plugins.AccountUser, Format: "json", Die: true,
				Inputs: map[string]any{"plugin_people": true, "plugin_people_types": "members"},
			}, deps)
			if err != nil {
				t.Fatal(err)
			}
			if result.Data.Account != plugins.AccountOrganization || len(result.Output) == 0 {
				t.Fatal("expected organization output despite the field denial")
			}
			if calls := fixture.opCalls("OrganizationMembers"); calls != sample.wantCalls {
				t.Errorf("OrganizationMembers called %d times, want %d", calls, sample.wantCalls)
			}
		})
	}
}

// pixelPNG is a 1x1 transparent PNG.
var pixelPNG = []byte{
	0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a, 0x00, 0x00, 0x00, 0x0d,
	0x49, 0x48, 0x44, 0x52, 0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01,
	0x08, 0x06, 0x00, 0x00, 0x00, 0x1f, 0x15, 0xc4, 0x89, 0x00, 0x00, 0x00,
	0x0d, 0x49, 0x44, 0x41, 0x54, 0x78, 0x9c, 0x63, 0x00, 0x01, 0x00, 0x00,
	0x05, 0x00, 0x01, 0x0d, 0x0a, 0x2d, 0xb4, 0x00, 0x00, 0x00, 0x00, 0x49,
	0x45, 0x4e, 0x44, 0xae, 0x42, 0x60, 0x82,
}

// pixelTransport answers every request with pixelPNG, so images inline
// without a network.
type pixelTransport struct{}

func (pixelTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"image/png"}},
		Body:       io.NopCloser(bytes.NewReader(pixelPNG)),
		Request:    req,
	}, nil
}

// newPixelHTTPClient returns an HTTP client that inlines every image
// as pixelPNG.
func newPixelHTTPClient() *httpx.Client {
	return httpx.New(httpx.Options{Transport: pixelTransport{}, DisableRetries: true})
}
