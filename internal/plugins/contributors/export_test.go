package contributors

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mjun0812/github-metrics/internal/plugins"
)

// StatsPendingMaxAttempts exposes the 202 retry bound to external tests.
const StatsPendingMaxAttempts = statsPendingMaxAttempts

// ContributorsMaxPages exposes the fallback pagination cap to external
// tests.
const ContributorsMaxPages = contributorsMaxPages

// SetSleepFn swaps the 202-retry sleep implementation for tests and
// returns a restore function. External tests use this to drive the
// retry loop without real wall-clock delays.
func SetSleepFn(fn func(ctx context.Context, d time.Duration)) (restore func()) {
	prev := sleepFn
	sleepFn = fn
	return func() { sleepFn = prev }
}

// NewPluginWithClone returns a contributors plugin that clones with
// clone instead of from GitHub.
func NewPluginWithClone(clone func(ctx context.Context, dst, url string) (*gogit.Repository, error)) plugins.Plugin {
	return &contributorsPlugin{clone: clone}
}

// CloneHistory exposes cloneHistory to external tests.
var CloneHistory = cloneHistory

// HistoryFixtureLogins are the logins NewHistoryFixture's authors map
// to, in the order the tests list them.
var HistoryFixtureLogins = []string{"alice", "bob", "carol", "dave", "erin", "grace", "mallory"}

// NewHistoryFixture builds a repository whose history exercises the
// categories rules, and returns its path:
//
//   - alice's root commit adds README.md and LICENSE
//   - bob (upper-case email) edits src/main.go
//   - carol edits lib/deep/x.go, which no default glob matches
//   - dave adds docs/old.md and erin deletes it
//   - grace adds src/aux.rs and docs/con.rst, Windows device names
//   - mallory's merge commit edits README.md
func NewHistoryFixture(t *testing.T) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the fixture cannot create files named aux or con on Windows")
	}
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	cfg, err := repo.Config()
	if err != nil {
		t.Fatalf("Config: %v", err)
	}
	cfg.Core.ProtectNTFS = gitconfig.NewOptBool(false)
	if err = repo.SetConfig(cfg); err != nil {
		t.Fatalf("SetConfig: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	commit := func(name, email string, files, remove []string, parents ...plumbing.Hash) plumbing.Hash {
		t.Helper()
		for _, file := range files {
			path := filepath.Join(dir, file)
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatalf("MkdirAll: %v", err)
			}
			if err := os.WriteFile(path, []byte(name+" "+file+"\n"), 0o644); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			if _, err := wt.Add(file); err != nil {
				t.Fatalf("Add %s: %v", file, err)
			}
		}
		for _, f := range remove {
			if _, err := wt.Remove(f); err != nil {
				t.Fatalf("Remove %s: %v", f, err)
			}
		}
		when = when.Add(time.Minute)
		hash, err := wt.Commit(name, &gogit.CommitOptions{
			Author:  &object.Signature{Name: name, Email: email, When: when},
			Parents: parents,
		})
		if err != nil {
			t.Fatalf("Commit: %v", err)
		}
		return hash
	}
	root := commit("Alice Example", "alice@example.com", []string{"README.md", "LICENSE"}, nil)
	commit("Bob Builder", "BOB@users.noreply.github.com", []string{"src/main.go"}, nil)
	commit("carol", "carol@example.com", []string{"lib/deep/x.go"}, nil)
	commit("dave", "dave@example.com", []string{"docs/old.md"}, nil)
	commit("erin", "erin@example.com", nil, []string{"docs/old.md"})
	head := commit("grace", "grace@example.com", []string{"src/aux.rs", "docs/con.rst"}, nil)
	commit("mallory", "mallory@example.com", []string{"README.md"}, nil, head, root)
	return dir
}

// Sections exposes the parsed plugin_contributors_sections to external
// tests.
func Sections(raw map[string]any) []string { return parseInputs(raw).sections }
