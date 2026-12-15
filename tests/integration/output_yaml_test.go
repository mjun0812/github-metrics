package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/testutil/golden"
)

// TestComputeYAML_OctocatMatchesJSONGolden asserts the yaml output of
// the request TestComputeJSON_OctocatGolden makes holds the same data
// as tests/golden/json/octocat.json.
func TestComputeYAML_OctocatMatchesJSONGolden(t *testing.T) {
	t.Parallel()
	if *updateGolden {
		t.Skip("the json golden is written by TestComputeJSON_OctocatGolden")
	}
	engine.SetVersionForTest(t, "test-version")

	deps, _ := newEngineDeps(t, map[string]string{
		"User":                          userOctocat,
		"UserRepositories":              userRepositories250,
		"UserRepositoriesContributedTo": userRepositoriesContributedToOcto,
	})

	res, err := engine.Compute(context.Background(), engine.Request{
		Login:  "octocat",
		Format: "yaml",
		Inputs: map[string]any{
			"chrome_header":       "yes",
			"chrome_activity":     "yes",
			"chrome_community":    "yes",
			"chrome_repositories": "yes",
			"chrome_metadata":     "yes",
		},
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.MIME != engine.YAMLMIME {
		t.Fatalf("MIME = %q, want %q", res.MIME, engine.YAMLMIME)
	}
	if bytes.HasPrefix(res.Output, []byte("{")) {
		t.Fatalf("Output is flow style, want block style:\n%s", res.Output)
	}

	var decoded any
	if err = yaml.Unmarshal(res.Output, &decoded); err != nil {
		t.Fatalf("Output is not valid YAML: %v\n%s", err, res.Output)
	}
	asJSON, err := json.Marshal(decoded)
	if err != nil {
		t.Fatalf("json.Marshal decoded yaml: %v", err)
	}
	golden.CompareJSON(t, asJSON, "json/octocat.json")
}
