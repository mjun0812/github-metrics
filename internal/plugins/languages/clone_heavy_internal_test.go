//go:build heavy

package languages

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	gitconfig "github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/idxfile"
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
	langs, err := analyzeRepository(context.Background(), dir, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("analyzeRepository: %v", err)
	}
	for _, lang := range []string{"Rust", "reStructuredText", "Go"} {
		if langs.Bytes[lang] == 0 {
			t.Errorf("%s bytes = 0, want > 0 (bytes=%v)", lang, langs.Bytes)
		}
	}
}

// TestAnalyzeRepository_UnreadableBlobWarns asserts a blob whose data
// in the clone's pack is corrupt is skipped with a warning naming its
// hash, not its path, and the other files are still analyzed.
func TestAnalyzeRepository_UnreadableBlobWarns(t *testing.T) {
	t.Parallel()
	// Larger than go-git's small object threshold, so the pack reads it
	// when its contents are asked for, not when the tree is walked.
	var big strings.Builder
	for line := range 4000 {
		fmt.Fprintf(&big, "x%d = %q\n", line, strconv.FormatInt(int64(line)*7919, 36))
	}
	src := t.TempDir()
	repo, err := gogit.PlainInit(src, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	for name, content := range map[string]string{"secret_plan.py": big.String(), "main.go": "package main\n"} {
		if err = os.WriteFile(filepath.Join(src, name), []byte(content), 0o644); err != nil {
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
	dir, err := gitCloner{}.Clone(context.Background(), filepath.Join(t.TempDir(), "clone"), "file://"+src)
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}

	blob := plumbing.ComputeHash(plumbing.BlobObject, []byte(big.String()))
	idxPaths, err := filepath.Glob(filepath.Join(dir, "objects", "pack", "*.idx"))
	if err != nil || len(idxPaths) != 1 {
		t.Fatalf("pack indexes = %v (%v), want one", idxPaths, err)
	}
	idxFile, err := os.Open(idxPaths[0])
	if err != nil {
		t.Fatal(err)
	}
	index := idxfile.NewMemoryIndex()
	err = idxfile.NewDecoder(idxFile).Decode(index)
	_ = idxFile.Close()
	if err != nil {
		t.Fatalf("decode index: %v", err)
	}
	offset, err := index.FindOffset(blob)
	if err != nil {
		t.Fatalf("FindOffset: %v", err)
	}
	packPath := strings.TrimSuffix(idxPaths[0], ".idx") + ".pack"
	// git writes packs read-only.
	if err = os.Chmod(packPath, 0o644); err != nil {
		t.Fatal(err)
	}
	pack, err := os.OpenFile(packPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	// Past the object header, into its compressed data.
	_, err = pack.WriteAt(bytes.Repeat([]byte{0xff}, 64), offset+16)
	_ = pack.Close()
	if err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	langs, err := analyzeRepository(context.Background(), dir, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatalf("analyzeRepository: %v", err)
	}
	if langs.Bytes["Go"] == 0 || langs.Bytes["Python"] != 0 {
		t.Errorf("Bytes = %v, want Go only", langs.Bytes)
	}
	got := logs.String()
	if !strings.Contains(got, "level=WARN") || !strings.Contains(got, "unreadable blob skipped") || !strings.Contains(got, "blob="+blob.String()) {
		t.Errorf("no Warn record for blob %s:\n%s", blob, got)
	}
	if strings.Contains(got, "secret_plan") {
		t.Errorf("the warning names the file:\n%s", got)
	}
}

// TestAnalyzeRepository_LargeFilesWarnOnce asserts files over
// largeFileSize are counted under their extension's language without
// lines, with one warning for the repository however many there are.
func TestAnalyzeRepository_LargeFilesWarnOnce(t *testing.T) {
	t.Parallel()
	large := strings.Repeat("x = 1\n", largeFileSize/6+1)
	src := t.TempDir()
	repo, err := gogit.PlainInit(src, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	for name, content := range map[string]string{"a.py": large, "b.py": large + "y = 2\n", "main.go": "package main\n"} {
		if err = os.WriteFile(filepath.Join(src, name), []byte(content), 0o644); err != nil {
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
	dir, err := gitCloner{}.Clone(context.Background(), filepath.Join(t.TempDir(), "clone"), "file://"+src)
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}

	var logs bytes.Buffer
	langs, err := analyzeRepository(context.Background(), dir, slog.New(slog.NewTextHandler(&logs, nil)))
	if err != nil {
		t.Fatalf("analyzeRepository: %v", err)
	}
	if want := int64(2*len(large) + len("y = 2\n")); langs.Bytes["Python"] != want || langs.Lines["Python"] != 0 {
		t.Errorf("Python bytes, lines = %d, %d; want %d, 0", langs.Bytes["Python"], langs.Lines["Python"], want)
	}
	if langs.Lines["Go"] != 1 {
		t.Errorf("Go lines = %d, want 1", langs.Lines["Go"])
	}
	got := logs.String()
	if count := strings.Count(got, "large files counted by extension only"); count != 1 {
		t.Errorf("large file warnings = %d, want 1:\n%s", count, got)
	}
	if !strings.Contains(got, "level=WARN") || !strings.Contains(got, "files=2") {
		t.Errorf("no Warn record for 2 large files:\n%s", got)
	}
}
