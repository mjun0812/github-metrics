// Package mdlint checks generated Markdown with rumdl, under the test
// configurations beside this file, which extend the repository's
// .rumdl.toml.
package mdlint

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// RequireEnv set to "1" fails the check, instead of skipping it, when
// rumdl is not on PATH. CI sets it.
const RequireEnv = "METRICS_REQUIRE_RUMDL"

// Config names a rumdl configuration in this directory.
type Config string

const (
	// Docs is the configuration of generated docs, docs.rumdl.toml.
	Docs Config = "docs.rumdl.toml"
	// Output is the configuration of the markdown output format,
	// output.rumdl.toml.
	Output Config = "output.rumdl.toml"
)

// Check writes each file to its relative path under a temporary
// directory, runs rumdl over them under config and fails the test with
// its findings.
func Check(t testing.TB, config Config, files map[string]string) {
	t.Helper()
	rumdl, err := exec.LookPath("rumdl")
	if err != nil {
		if os.Getenv(RequireEnv) == "1" {
			t.Fatalf("rumdl not on PATH and %s=1: %v", RequireEnv, err)
		}
		t.Skipf("rumdl unavailable: %v", err)
	}
	root, err := repoRoot()
	if err != nil {
		t.Fatalf("find the repository root: %v", err)
	}
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if mkdirErr := os.MkdirAll(filepath.Dir(path), 0o750); mkdirErr != nil {
			t.Fatalf("mkdir for %s: %v", name, mkdirErr)
		}
		if writeErr := os.WriteFile(path, []byte(content), 0o600); writeErr != nil {
			t.Fatalf("write %s: %v", name, writeErr)
		}
	}
	configPath := filepath.Join(root, "internal", "testutil", "mdlint", string(config))
	//nolint:gosec // rumdl from PATH over the test's own files
	cmd := exec.CommandContext(t.Context(), rumdl, "check", "--no-cache", "--config", configPath, dir)
	// The repository root, where a mise shim finds its pinned version.
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Errorf("rumdl check: %v\n%s", err, out)
	}
}

// repoRoot returns the directory holding the go.mod of the module
// containing the working directory.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("no go.mod above the working directory")
		}
		dir = parent
	}
}
