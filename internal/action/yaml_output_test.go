package action

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestRun_YAMLOutput verifies that `--output yaml` with the
// default filename and no `--combined` writes github-metrics.yaml,
// holding the data dump as YAML.
func TestRun_YAMLOutput(t *testing.T) {
	workDir := t.TempDir()

	err := runWith(context.Background(), runOptions{
		Args:       []string{"--user", "octocat", "--template", "classic", "--output", "yaml"},
		Env:        []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
		Stderr:     io.Discard,
		OutputDir:  workDir,
		WorkingDir: workDir,
		BuildDeps:  buildTestDeps(t, newFakeREST()),
	})
	if err != nil {
		t.Fatalf("runWith yaml: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(workDir, "github-metrics.yaml"))
	if err != nil {
		t.Fatalf("github-metrics.yaml not written: %v", err)
	}
	var doc struct {
		Account string         `yaml:"account"`
		Plugins map[string]any `yaml:"plugins"`
	}
	if err = yaml.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("github-metrics.yaml is not valid YAML: %v\n%s", err, raw)
	}
	if doc.Account != "user" {
		t.Errorf("account = %q, want user\n%s", doc.Account, raw)
	}
}
