package integration_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/effort"
)

// effortCloner stands in for git in the effort plugin: a clone of
// octocat/alpha or octocat/beta writes a small repository into dst, and
// any other fails.
var effortCloner plugins.CloneFunc = func(_ context.Context, dst, url string) (string, error) {
	files := map[string]map[string]string{
		"https://github.com/octocat/alpha.git": {
			"main.go":     "package main\n\n// main starts alpha.\nfunc main() {\n\trun()\n}\n",
			"run.go":      "package main\n\nfunc run() {}\n",
			"README.md":   "# alpha\n",
			"vendor/x.go": "package x\n",
		},
		"https://github.com/octocat/beta.git": {"index.js": "// beta\nconsole.log(1);\n"},
	}[url]
	if files == nil {
		return "", fmt.Errorf("unexpected repository %q", url)
	}
	repo, err := gogit.PlainInit(dst, false)
	if err != nil {
		return "", err
	}
	tree, err := repo.Worktree()
	if err != nil {
		return "", err
	}
	for name, content := range files {
		path := filepath.Join(dst, name)
		if err = os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return "", err
		}
		if err = os.WriteFile(path, []byte(content), 0o600); err != nil {
			return "", err
		}
		if _, err = tree.Add(name); err != nil {
			return "", err
		}
	}
	_, err = tree.Commit("seed", &gogit.CommitOptions{Author: &object.Signature{
		Name: "Test", Email: "test@example.com", When: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
	}})
	return dst, err
}

// TestComputeEffort renders the estimates section through the
// engine: both fixture repositories counted, the vendored file and the
// README left out, both models estimated.
func TestComputeEffort(t *testing.T) {
	deps, _ := newEngineDeps(t, map[string]string{
		"User":             userOctocat,
		"UserRepositories": userRepositories250,
	})
	res, err := engine.Compute(context.Background(), engine.Request{
		Login:    "octocat",
		Template: "classic",
		Format:   "svg",
		Inputs: map[string]any{
			"plugin_effort":       "yes",
			"chrome_header":       false,
			"chrome_activity":     false,
			"chrome_community":    false,
			"chrome_repositories": false,
			effort.ClonerKey:      effortCloner,
		},
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("Result.Errors = %v", res.Errors)
	}
	svg := string(res.Output)
	for _, want := range []string{
		`data-section="effort"`, ">Development effort<", ">2 repositories<",
		">7 lines of code<", ">COCOMO II<", ">SEER-SEM<", ">octocat/alpha<", ">octocat/beta<",
	} {
		if !strings.Contains(svg, want) {
			t.Errorf("card lacks %q", want)
		}
	}
}
