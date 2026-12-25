package integration_test

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/mjun0812/github-metrics/assets"
	"github.com/mjun0812/github-metrics/internal/action"
	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/metadata"
	"github.com/mjun0812/github-metrics/internal/plugins/effort"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
	"github.com/mjun0812/github-metrics/internal/testutil/viewport"
)

// A card is embedded in a README, so no input value may make it grow
// without bound. The limits sit far above any real card (the tallest
// all-plugin render is a few thousand pixels and well under 1 MiB).
const (
	maxCardHeight = 20_000
	maxCardBytes  = 2 << 20
)

var rootHeightRe = regexp.MustCompile(`^<svg\b[^>]*? height="(\d+)"`)

// TestNumericInputs_OutOfRange drives every numeric input a plugin
// declares in assets/plugins/<slug>/metadata.yml through engine.Compute
// at out-of-range values, after the action's ClampNumberInputs has
// applied the metadata.yml min/max as a real run does: a missing bound
// shows up here as a plugin error (most often the
// EXCESSIVE_PAGINATION the GraphQL fixture returns like GitHub does) or
// as a runaway card.
func TestNumericInputs_OutOfRange(t *testing.T) {
	forEachOutOfRangeInput(t, func(t *testing.T, svg []byte) {
		assertBounded(t, svg)
	})
}

// TestNumericInputs_OutOfRange_ResvgNotClipped asserts that no
// out-of-range value pushes a section's content outside the viewport
// the section reported.
func TestNumericInputs_OutOfRange_ResvgNotClipped(t *testing.T) {
	rasterizer := withResvg(t)
	// Different inputs can produce byte-identical cards after clamping.
	// Compute and bound every case, but rasterize each distinct card once.
	seen := make(map[string]bool)
	forEachOutOfRangeInput(t, func(t *testing.T, svg []byte) {
		// Rasterizing a runaway card would take minutes.
		if assertBounded(t, svg) && !seen[string(svg)] {
			seen[string(svg)] = true
			viewport.AssertNotClipped(t, rasterizer, svg)
		}
	})
}

// assertBounded fails when the card exceeds maxCardHeight or
// maxCardBytes and reports whether it stayed within both.
func assertBounded(t *testing.T, svg []byte) bool {
	t.Helper()
	m := rootHeightRe.FindSubmatch(svg)
	if m == nil {
		t.Fatalf("root <svg> height not found")
	}
	h, _ := strconv.Atoi(string(m[1]))
	if h > maxCardHeight {
		t.Errorf("card height = %dpx, above the %dpx bound", h, maxCardHeight)
	}
	if len(svg) > maxCardBytes {
		t.Errorf("card is %d bytes, above the %d byte bound", len(svg), maxCardBytes)
	}
	return h <= maxCardHeight && len(svg) <= maxCardBytes
}

// forEachOutOfRangeInput renders one card per numeric input and
// out-of-range value, fails on any Compute or plugin error, and hands
// the SVG to check.
func forEachOutOfRangeInput(t *testing.T, check func(t *testing.T, svg []byte)) {
	t.Helper()
	cases := map[string]perPluginCase{}
	for _, tc := range slices.Concat(perPluginCases, numericOnlyCases) {
		cases[tc.slug] = tc
	}
	entries, err := fs.ReadDir(assets.FS(), "plugins")
	if err != nil {
		t.Fatalf("read plugins: %v", err)
	}
	for _, entry := range entries {
		slug := entry.Name()
		keys := numericInputs(t, slug)
		// core's numeric inputs (retries, delays, quotas) steer the action
		// runner around engine.Compute and never reach a card.
		if len(keys) == 0 || slug == "core" {
			continue
		}
		tc, ok := cases[slug]
		if !ok {
			t.Errorf("plugin %s declares numeric inputs but has no render setup to stress them with", slug)
			continue
		}
		for _, key := range keys {
			for _, value := range []int{-1, 0, 1_000_000} {
				t.Run(fmt.Sprintf("%s=%d", key, value), func(t *testing.T) {
					fixtures := map[string]string{
						"User":             userOctocat,
						"UserRepositories": userRepositories250,
					}
					for op, body := range tc.fixtures {
						fixtures[op] = body
					}
					for op, body := range populatedFixtures[tc.slug] {
						fixtures[op] = body
					}
					var deps engine.Deps
					if tc.restSetup != nil {
						deps, _ = newEngineDepsWithREST(t, "octocat", fixtures, tc.restSetup)
					} else {
						deps, _ = newEngineDeps(t, fixtures)
					}
					if tc.httpTransport != nil {
						deps.HTTPClient = httpx.New(httpx.Options{Transport: tc.httpTransport})
					}

					// Only the plugin under test and the footer render, as
					// in TestComputeSVG_PerPluginGolden.
					inputs := map[string]any{
						"plugin_" + tc.slug:   "yes",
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
					inputs[key] = value
					action.ClampNumberInputs(inputs, metadata.Inputs(), slog.New(slog.DiscardHandler))

					res, err := engine.Compute(context.Background(), engine.Request{
						Login:    "octocat",
						Template: "classic",
						Format:   "svg",
						Inputs:   inputs,
					}, deps)
					if err != nil {
						t.Fatalf("Compute: %v", err)
					}
					if len(res.Errors) != 0 {
						t.Fatalf("Result.Errors = %v", res.Errors)
					}
					check(t, res.Output)
				})
			}
		}
	}
}

// numericOnlyCases are the render setups of the plugins that declare a
// numeric input but have no per-plugin SVG golden, so perPluginCases
// does not list them.
var numericOnlyCases = []perPluginCase{
	{
		slug:        "effort",
		extraInputs: map[string]any{effort.ClonerKey: effortCloner},
	},
	{
		slug:     "calendar",
		fixtures: map[string]string{"UserIsocalendar": p1UserIsocalendar},
	},
	{
		slug:      "releases",
		restSetup: releasesREST,
	},
	{
		slug: "habits",
		restSetup: func(m *mocks.RESTMux) {
			// Push events inside the default 14-day window, so the
			// charts render instead of the plugin skipping.
			now := time.Now().UTC()
			m.OnBody("/users/octocat/events", 200, fmt.Sprintf(
				`[{"type":"PushEvent","created_at":%q},{"type":"PushEvent","created_at":%q}]`,
				now.Add(-time.Hour).Format(time.RFC3339), now.Add(-26*time.Hour).Format(time.RFC3339)))
		},
	},
	{
		slug: "notable",
		fixtures: map[string]string{
			"UserNotable": `{"data":{"user":{"repositoriesContributedTo":{"totalCount":0,"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[]}}}}`,
		},
	},
	{
		slug: "people",
		fixtures: map[string]string{
			"UserFollowers": `{"data":{"user":{
				"followers":{"totalCount":2,"nodes":[
					{"login":"alice","name":"Alice","avatarUrl":"https://avatars.githubusercontent.com/u/1?v=4"},
					{"login":"bob","name":null,"avatarUrl":"https://avatars.githubusercontent.com/u/2?v=4"}
				]},
				"following":{"totalCount":1,"nodes":[
					{"login":"carol","name":"Carol","avatarUrl":"https://avatars.githubusercontent.com/u/3?v=4"}
				]}
			}}}`,
		},
	},
	{
		slug: "stars",
		fixtures: map[string]string{
			"UserStarredRepositories": `{"data":{"user":{"starredRepositories":{"totalCount":2,"edges":[
				{"starredAt":"2026-05-10T00:00:00Z","node":{"nameWithOwner":"alice/x","description":"hi","url":"https://github.com/alice/x","isFork":false,"stargazerCount":100,"forkCount":1,"primaryLanguage":{"name":"Go","color":"#00ADD8"},"licenseInfo":{"name":"MIT License","spdxId":"MIT"},"issues":{"totalCount":3},"pullRequests":{"totalCount":7}}},
				{"starredAt":"2026-05-09T00:00:00Z","node":{"nameWithOwner":"bob/y","description":null,"url":"https://github.com/bob/y","isFork":true,"stargazerCount":50,"forkCount":2,"primaryLanguage":null,"licenseInfo":null,"issues":{"totalCount":0},"pullRequests":{"totalCount":0}}}
			]}}}}`,
		},
	},
}

// populatedFixtures replaces the empty responses of perPluginCases for
// plugins whose numeric inputs only take effect once there is data to
// draw: an avatar size cannot overflow a card that shows no avatars.
var populatedFixtures = map[string]map[string]string{
	"sponsors": {
		"ViewerSponsors": `{"data":{"viewer":{"sponsorsListing":null,"active":{"totalCount":2,"nodes":[
			{"createdAt":"2024-01-01T00:00:00Z","isActive":true,"privacyLevel":"PUBLIC","tier":{"monthlyPriceInDollars":5},"sponsorEntity":{"__typename":"User","login":"alice","avatarUrl":"https://avatars.githubusercontent.com/u/1?v=4"}},
			{"createdAt":"2024-02-01T00:00:00Z","isActive":true,"privacyLevel":"PUBLIC","tier":{"monthlyPriceInDollars":5},"sponsorEntity":{"__typename":"Organization","login":"acme","avatarUrl":"https://avatars.githubusercontent.com/u/2?v=4"}}
		]},"past":{"totalCount":0,"nodes":[]}}}}`,
	},
	"sponsorships": {
		"ViewerSponsorships": `{"data":{"viewer":{"totalSponsorshipAmountAsSponsorInCents":1500,"sponsorshipsAsSponsor":{"totalCount":2,"nodes":[
			{"createdAt":"2024-01-01T00:00:00Z","isActive":true,"sponsorable":{"__typename":"User","login":"alice","avatarUrl":"https://avatars.githubusercontent.com/u/1?v=4"}},
			{"createdAt":"2024-02-01T00:00:00Z","isActive":false,"sponsorable":{"__typename":"Organization","login":"acme","avatarUrl":"https://avatars.githubusercontent.com/u/2?v=4"}}
		]}}}}`,
	},
}

// numericInputs returns the `type: number` input keys of one plugin's
// embedded metadata.yml, sorted for a stable subtest order.
func numericInputs(t *testing.T, slug string) []string {
	t.Helper()
	raw, err := fs.ReadFile(assets.FS(), "plugins/"+slug+"/metadata.yml")
	if err != nil {
		t.Fatalf("read metadata: %v", err)
	}
	var meta struct {
		Inputs map[string]struct {
			Type string `yaml:"type"`
		} `yaml:"inputs"`
	}
	if err := yaml.Unmarshal(raw, &meta); err != nil {
		t.Fatalf("parse %s metadata: %v", slug, err)
	}
	var keys []string
	for key, input := range meta.Inputs {
		if input.Type == "number" {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	return keys
}
