package action

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

// TestRunCLIWith_YAMLOutput verifies that `--output yaml` with the
// default filename and no `--combined` writes github-metrics.yaml,
// holding the data dump as YAML.
func TestRunCLIWith_YAMLOutput(t *testing.T) {
	workDir := t.TempDir()

	cf := &CLIFlags{
		User:     "octocat",
		Template: "classic",
		Output:   "yaml",
	}
	err := runCLIWith(context.Background(), cf, runOptions{
		Env:        []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
		Stdout:     io.Discard,
		OutputDir:  workDir,
		WorkingDir: workDir,
		BuildDeps:  buildTestDeps(t, newFakeREST()),
	})
	if err != nil {
		t.Fatalf("runCLIWith yaml: %v", err)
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
