//go:build heavy

package languages

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// TestIndepth_GitClonerWindowsDeviceNames asserts the production cloner
// handles a repository with paths that hold a Windows device name (aux,
// con), as real ones do (surge-rs's src/aux.rs, i3ipc-python's
// docs/con.rst), which a go-git checkout rejects as "invalid path" on
// every OS. The clone is bare, so no file is written and every file is
// still analyzed.
func TestIndepth_GitClonerWindowsDeviceNames(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("the fixture cannot create files named aux or con on Windows")
	}
	src := t.TempDir()
	repo, err := gogit.PlainInit(src, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	// The fixture needs the same setting just to commit these paths.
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
	files := map[string]string{
		"src/aux.rs":   "fn main() {}\n",
		"docs/con.rst": "Title\n=====\n",
		"main.go":      "package main\n",
	}
	for name, content := range files {
		full := filepath.Join(src, name)
		if err = os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err = wt.Add(name); err != nil {
			t.Fatalf("Add %s: %v", name, err)
		}
	}
	sig := &object.Signature{Name: "Test", Email: "test@example.com", When: time.Now()}
	if _, err = wt.Commit("seed", &gogit.CommitOptions{Author: sig}); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	dst := filepath.Join(t.TempDir(), "clone")
	dir, err := gitCloner{}.Clone(context.Background(), dst, "file://"+src)
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	for _, name := range []string{"src", "docs", "main.go"} {
		if _, serr := os.Stat(filepath.Join(dir, name)); serr == nil {
			t.Errorf("%s written: the clone must not check out a working tree", name)
		}
	}
	langs, err := analyzeRepository(context.Background(), dir)
	if err != nil {
		t.Fatalf("analyzeRepository: %v", err)
	}
	for _, lang := range []string{"Rust", "reStructuredText", "Go"} {
		if langs.Bytes[lang] == 0 {
			t.Errorf("%s bytes = 0, want > 0 (bytes=%v)", lang, langs.Bytes)
		}
	}
}
