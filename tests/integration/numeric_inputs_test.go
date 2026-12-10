package integration_test

import (
	"context"
	"fmt"
	"io/fs"
	"sort"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/mjun0812/github-metrics/assets"
	"github.com/mjun0812/github-metrics/internal/engine"
)

// TestNumericInputs_OutOfRange drives every numeric input a plugin
// declares in assets/plugins/<slug>/metadata.yml through engine.Compute
// at out-of-range values. Nothing applies metadata.yml min/max at
// runtime, so each plugin has to clamp where it reads the input: a
// missing clamp shows up here as a plugin error, most often the
// EXCESSIVE_PAGINATION the GraphQL fixture returns like GitHub does.
func TestNumericInputs_OutOfRange(t *testing.T) {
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
					var deps engine.Deps
					if tc.restSetup != nil {
						deps, _ = newEngineDepsWithREST(t, "octocat", fixtures, tc.restSetup)
					} else {
						deps, _ = newEngineDeps(t, fixtures)
					}

					inputs := map[string]any{"plugin_" + tc.slug: "yes"}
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
				})
			}
		}
	}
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
