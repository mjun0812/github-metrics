// Package integration_test — per-plugin SVG golden regression suite.
//
// Each adopted plugin gets one subtest that drives engine.Compute with
// minimal fixture data and compares the resulting SVG against a golden
// file in tests/golden/classic/plugin-<slug>.svg.
//
// Run with -update to bake initial goldens:
//
//	go test ./tests/integration/... -run TestComputeSVG_PerPluginGolden -update
//
// Then re-run without -update to confirm idempotence.
//
// # Excluded plugins
//
//   - contributors: repository-mode only; tests/integration/repo_mode_test.go
//     covers repository-mode end-to-end. A follow-up PR will add a
//     per-plugin golden for repository-mode plugins.
//
//   - topics: uses HTML scraping (https://github.com/stars/{user}/topics).
//     Included below with an HTTP client that serves the page of
//     tests/fixtures/plugins/topics.
//
//   - starlists: uses GraphQL UserLists. Included below with a fixture
//     that lists no starlists.
package integration_test

import (
	"context"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/httpx"
	_ "github.com/mjun0812/github-metrics/internal/plugins/achievements"
	_ "github.com/mjun0812/github-metrics/internal/plugins/calendar"
	_ "github.com/mjun0812/github-metrics/internal/plugins/header"
	_ "github.com/mjun0812/github-metrics/internal/plugins/stargazers"
	_ "github.com/mjun0812/github-metrics/internal/plugins/starlists"
	_ "github.com/mjun0812/github-metrics/internal/plugins/stars"
	_ "github.com/mjun0812/github-metrics/internal/plugins/topics"
	"github.com/mjun0812/github-metrics/internal/testutil/golden"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"

	// Register classic template.
	_ "github.com/mjun0812/github-metrics/internal/templates/classic"
)

// starsPageTransport answers every request with the starred topics page
// of the fixtures.
type starsPageTransport struct{}

func (starsPageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	page, err := os.Open("../fixtures/plugins/topics/stars_topics.html")
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/html; charset=utf-8"}},
		Body:       page,
		Request:    req,
	}, nil
}

// emptyUserLists is a UserLists response with no lists.
const emptyUserLists = `{"data":{"user":{"lists":{"totalCount": 0, "nodes": []}}}}`

type perPluginCase struct {
	name        string
	slug        string
	extraInputs map[string]any
	fixtures    map[string]string // GraphQL op name -> response body
	// restSetup is non-nil for plugins that touch the REST surface
	// (activity, habits, repositories, traffic). Leaving it
	// nil signals a pure GraphQL test and skips REST wiring entirely so
	// the activity default events handler is not registered either.
	restSetup func(*mocks.RESTMux)
	// httpTransport, when set, answers the plain HTTP client in place
	// of the pixel image transport.
	httpTransport http.RoundTripper
	goldenPath    string
}

var perPluginCases = []perPluginCase{
	{
		name:       "achievements",
		slug:       "achievements",
		fixtures:   map[string]string{},
		goldenPath: "classic/plugin-achievements.svg",
	},
	{
		// #625 base re-introduction: emits the activity + community
		// and repositories static partials. The chrome_* booleans
		// (#640) opt the panels in directly; the per-plugin harness
		// keeps every other chrome section off so this golden shows
		// only the base panels + the metadata footer.
		name: "base",
		slug: "base",
		extraInputs: map[string]any{
			"chrome_activity":     true,
			"chrome_community":    true,
			"chrome_repositories": true,
		},
		// The deferred fixups that leave the owner out of the
		// repository totals find nothing to remove.
		fixtures: map[string]string{
			"UserWatching":     `{"data":{"user":{"watching":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[]}}}}`,
			"UserStarredNames": `{"data":{"user":{"starredRepositories":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[]}}}}`,
		},
		goldenPath: "classic/plugin-base.svg",
	},
	{
		name:     "activity",
		slug:     "activity",
		fixtures: map[string]string{},
		restSetup: func(m *mocks.RESTMux) {
			// activity paginates /users/{login}/events; empty first page terminates loop.
			m.OnBody("/users/octocat/events", 200, "[]")
		},
		goldenPath: "classic/plugin-activity.svg",
	},
	{
		name:       "languages",
		slug:       "languages",
		fixtures:   map[string]string{},
		goldenPath: "classic/plugin-languages.svg",
	},
	{
		name: "reactions",
		slug: "reactions",
		fixtures: map[string]string{
			"UserReactions": `{"data":{"user":{"issues":{"totalCount":0,"nodes":[]},"issueComments":{"totalCount":0,"nodes":[]}}}}`,
		},
		goldenPath: "classic/plugin-reactions.svg",
	},
	{
		name: "repositories",
		slug: "repositories",
		fixtures: map[string]string{
			"UserPinnedItems": `{"data":{"user":{"pinnedItems":{"nodes":[]}}}}`,
		},
		extraInputs: map[string]any{
			"plugin_repositories_pinned": 6,
		},
		restSetup: func(m *mocks.RESTMux) {
			// repositories.starred fetches /users/{login}/starred when enabled
			m.OnBody("/users/octocat/starred", 200, "[]")
		},
		goldenPath: "classic/plugin-repositories.svg",
	},
	{
		name: "sponsors",
		slug: "sponsors",
		fixtures: map[string]string{
			"ViewerSponsors": `{"data":{"viewer":{"sponsorsListing":null,"active":{"totalCount":0,"nodes":[]},"past":{"totalCount":0,"nodes":[]}}}}`,
		},
		goldenPath: "classic/plugin-sponsors.svg",
	},
	{
		name: "sponsorships",
		slug: "sponsorships",
		fixtures: map[string]string{
			"ViewerSponsorships": `{"data":{"viewer":{"totalSponsorshipAmountAsSponsorInCents":null,"sponsorshipsAsSponsor":{"totalCount":0,"nodes":[]}}}}`,
		},
		goldenPath: "classic/plugin-sponsorships.svg",
	},
	{
		name: "stargazers",
		slug: "stargazers",
		fixtures: map[string]string{
			// The newest star predates the window on both repositories.
			"RepositoriesStargazers": `{"data":{"nodes":[
				{"__typename":"Repository","id":"R_kgDOA","stargazers":{"totalCount":75,"pageInfo":{"hasNextPage":false,"endCursor":null},"edges":[{"starredAt":"2025-12-31T12:00:00Z"}]}},
				{"__typename":"Repository","id":"R_kgDOB","stargazers":{"totalCount":75,"pageInfo":{"hasNextPage":false,"endCursor":null},"edges":[{"starredAt":"2025-12-31T12:00:00Z"}]}}
			]}}`,
		},
		goldenPath: "classic/plugin-stargazers.svg",
	},
	{
		name: "starlists",
		slug: "starlists",
		extraInputs: map[string]any{
			// extras.metrics.run.puppeteer.scrapping must be enabled for starlists to run
			"extras.metrics.run.puppeteer.scrapping": "yes",
		},
		fixtures:   map[string]string{"UserLists": emptyUserLists},
		goldenPath: "classic/plugin-starlists.svg",
	},
	{
		name: "topics",
		slug: "topics",
		extraInputs: map[string]any{
			// extras.metrics.run.puppeteer.scrapping must be enabled for topics to run
			"extras.metrics.run.puppeteer.scrapping": "yes",
		},
		fixtures:      map[string]string{},
		httpTransport: starsPageTransport{},
		goldenPath:    "classic/plugin-topics.svg",
	},
	{
		name:     "traffic",
		slug:     "traffic",
		fixtures: map[string]string{},
		restSetup: func(mux *mocks.RESTMux) {
			// traffic checks `repo` scope via REST.Scopes() → HEAD /.
			// The header MUST be built via http.Header.Set so the key is
			// canonicalised ("X-Oauth-Scopes"); a raw map literal with the
			// non-canonical "X-OAuth-Scopes" key would be invisible to
			// http.Header.Get and the plugin would (wrongly) Skip.
			scopeHdr := http.Header{}
			scopeHdr.Set("X-OAuth-Scopes", "repo")
			mux.OnHeader("/", 200, `{}`, scopeHdr)
			// traffic fetches views for every repo in Computed.RepositoryList.
			// The base fixture (user_repositories_250) has octocat/alpha and
			// octocat/beta. Distinct non-zero counts exercise the aggregate
			// line, per-repo rows, and the descending-by-views ordering.
			mux.OnBody("/repos/octocat/alpha/traffic/views", 200, `{"count":50,"uniques":10}`)
			mux.OnBody("/repos/octocat/beta/traffic/views", 200, `{"count":1200,"uniques":40}`)
		},
		goldenPath: "classic/plugin-traffic.svg",
	},
}

func TestComputeSVG_PerPluginGolden(t *testing.T) {
	t.Parallel()
	for _, tc := range perPluginCases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			engine.SetVersionForTest(t, "test-version")

			fixtures := map[string]string{
				"User":             userOctocat,
				"UserRepositories": userRepositories250,
			}
			for k, v := range tc.fixtures {
				fixtures[k] = v
			}

			var deps engine.Deps
			if tc.restSetup != nil {
				deps, _ = newEngineDepsWithREST(t, "octocat", fixtures, tc.restSetup)
			} else {
				deps, _ = newEngineDeps(t, fixtures)
			}
			// Anchor the clock so byte-stable goldens do not drift
			// across years.
			deps.Now = mocks.FixedClock(time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC))
			if tc.httpTransport != nil {
				deps.HTTPClient = httpx.New(httpx.Options{Transport: tc.httpTransport, DisableRetries: true})
			}

			inputs := map[string]any{
				"plugin_" + tc.slug: "yes",
				// Per-plugin isolation (#640): explicit chrome_*=no
				// suppresses every other section, while
				// chrome_metadata=yes keeps the metadata footer the
				// existing goldens have always baked in. Setting any
				// chrome_* key short-circuits the v2 default-all
				// fallback. Individual cases that need static panels
				// (e.g. the `base` subtest) override these via
				// extraInputs.
				"chrome_header":       false,
				"chrome_activity":     false,
				"chrome_community":    false,
				"chrome_repositories": false,
				"chrome_metadata":     true,
				"chrome_introduction": false,
			}
			for k, v := range tc.extraInputs {
				inputs[k] = v
			}

			res, err := engine.Compute(context.Background(), engine.Request{
				Login:    "octocat",
				Template: "classic",
				Format:   "svg",
				Inputs:   inputs,
			}, deps)
			if err != nil {
				t.Fatalf("Compute: %v", err)
			}
			// Surface plugin-level errors so silent skips or fixture
			// gaps do not slip past a stale golden file.
			if len(res.Errors) != 0 {
				t.Fatalf("Result.Errors = %v", res.Errors)
			}
			golden.CompareSVG(t, res.Output, tc.goldenPath)
		})
	}
}
