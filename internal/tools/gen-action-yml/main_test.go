package main

import (
	"os"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestGenerate_MatchesCommittedActionYML is the action.yml drift gate:
// the committed action.yml must equal the generator output under the
// same conditions as `mise run gen-action-yml` (no VERSION, so the
// local-Dockerfile image line). Re-run `mise run gen-action-yml` when this
// fails.
func TestGenerate_MatchesCommittedActionYML(t *testing.T) {
	t.Parallel()
	body, err := generate("../../../assets", "")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	committed, err := os.ReadFile("../../../action.yml")
	if err != nil {
		t.Fatalf("read action.yml: %v", err)
	}
	if body != string(committed) {
		t.Errorf("action.yml is out of date with the generator; run `mise run gen-action-yml` and commit the result")
	}
}

// TestGenerate_VersionedImageRef confirms a semver VERSION env value
// emits the docker:// reference pinned to the published GHCR tag.
func TestGenerate_VersionedImageRef(t *testing.T) {
	t.Parallel()
	body, err := generate("../../../assets", "v1.0.0")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	want := "image: 'docker://ghcr.io/mjun0812/github-metrics:v1.0.0'"
	if !strings.Contains(body, want) {
		t.Errorf("generated action.yml missing versioned image ref %q", want)
	}
	if strings.Contains(body, "image: 'Dockerfile'") {
		t.Errorf("generated action.yml still contains local Dockerfile fallback when VERSION set")
	}
}

// TestGenerate_Deterministic confirms two consecutive runs produce
// byte-identical output (drift gate prerequisite). Tests both the
// pre-release path (empty VERSION) and the pinned-release path
// (VERSION=v1.0.0) so neither toggle introduces randomness.
func TestGenerate_Deterministic(t *testing.T) {
	t.Parallel()
	for _, version := range []string{"", "v1.0.0"} {
		generated, err := generate("../../../assets", version)
		if err != nil {
			t.Fatal(err)
		}
		b, err := generate("../../../assets", version)
		if err != nil {
			t.Fatal(err)
		}
		if generated != b {
			t.Errorf("two runs with version=%q produced different output", version)
		}
	}
}

// TestGenerate_RepositoriesPrivateInput pins the core input that decides
// how private repositories are treated: metadata.yml declares its three
// modes with hide as the default, and action.yml exposes it.
func TestGenerate_RepositoriesPrivateInput(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../../assets/plugins/core/metadata.yml")
	if err != nil {
		t.Fatal(err)
	}
	var meta struct {
		Inputs map[string]struct {
			Description string   `yaml:"description"`
			Type        string   `yaml:"type"`
			Default     string   `yaml:"default"`
			Values      []string `yaml:"values"`
		} `yaml:"inputs"`
	}
	if err = yaml.Unmarshal(raw, &meta); err != nil {
		t.Fatal(err)
	}
	input, ok := meta.Inputs["repositories_private"]
	if !ok {
		t.Fatal("core metadata.yml has no repositories_private input")
	}
	if input.Type != "string" || input.Default != "hide" || !slices.Equal(input.Values, []string{"show", "hide", "exclude"}) {
		t.Errorf("repositories_private = type %q, default %q, values %v; want string, hide, [show hide exclude]", input.Type, input.Default, input.Values)
	}
	for _, mode := range []string{"`show`", "`hide`", "`exclude`"} {
		if !strings.Contains(input.Description, mode) {
			t.Errorf("repositories_private description does not explain %s", mode)
		}
	}

	body, err := generate("../../../assets", "")
	if err != nil {
		t.Fatalf("generate: %v", err)
	}
	_, block, found := strings.Cut(body, "\n  repositories_private:\n")
	block, _, _ = strings.Cut(block, "\n\n")
	if !found || !strings.Contains(block, "default: 'hide'") {
		t.Errorf("action.yml repositories_private block = %q, want default 'hide'", block)
	}
}
