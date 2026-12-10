package integration_test

import (
	"context"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strconv"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/mjun0812/github-metrics/assets"
	"github.com/mjun0812/github-metrics/internal/engine"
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
// at out-of-range values. Nothing applies metadata.yml min/max at
// runtime, so each plugin has to clamp where it reads the input: a
// missing clamp shows up here as a plugin error (most often the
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
	r := withResvg(t)
	forEachOutOfRangeInput(t, func(t *testing.T, svg []byte) {
		// Rasterizing a runaway card would take minutes.
		if assertBounded(t, svg) {
			viewport.AssertNotClipped(t, r, svg)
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
	for _, tc := range perPluginCases {
		for _, key := range numericInputs(t, tc.slug) {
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
