//go:build heavy

package languages

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"maps"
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

	"github.com/mjun0812/github-metrics/internal/sourcecode"
)

// TestIndepth_GitClonerWindowsDeviceNames asserts the production cloner
// handles a repository with paths that hold a Windows device name (aux,
// con), as real ones do (surge-rs's src/aux.rs, i3ipc-python's
// docs/con.rst), which a go-git checkout rejects as "invalid path" on
// every OS. The clone is bare, so no file is written and every file is
// still analyzed. The fixture keeps con.rst out of docs/, which is left
// out as documentation.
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
		"text/con.rst": "Title\n=====\n",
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
	sig := &object.Signature{Name: "The Octocat", Email: "octocat@example.com", When: time.Now()}
	if _, err = wt.Commit("seed", &gogit.CommitOptions{Author: sig}); err != nil {
		t.Fatalf("Commit: %v", err)
	}

	dst := filepath.Join(t.TempDir(), "clone")
	dir, err := sourcecode.HistoryClone(context.Background(), dst, "file://"+src, false)
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	for _, name := range []string{"src", "text", "main.go"} {
		if _, serr := os.Stat(filepath.Join(dir, name)); serr == nil {
			t.Errorf("%s written: the clone must not check out a working tree", name)
		}
	}
	langs, _, err := analyzeRepository(context.Background(), context.Background(), dir, repositoryAnalysis{authoring: fixtureAuthoring}, slog.New(slog.DiscardHandler))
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
	dir := cloneFixture(t, map[string]string{"secret_plan.py": big.String(), "main.go": "package main\n"})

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
	langs, _, err := analyzeRepository(context.Background(), context.Background(), dir, repositoryAnalysis{authoring: fixtureAuthoring}, slog.New(slog.NewTextHandler(&logs, nil)))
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

// TestAnalyzeRepository_LargeFilesCountedFromPatch asserts a file over
// sourcecode.LargeFileSize takes its extension's language and is still counted
// line by line from the commit's patch.
func TestAnalyzeRepository_LargeFilesCountedFromPatch(t *testing.T) {
	t.Parallel()
	lineCount := sourcecode.LargeFileSize/6 + 1
	large := strings.Repeat("x = 1\n", lineCount)
	dir := cloneFixture(t, map[string]string{"a.py": large, "main.go": "package main\n"})

	langs, _, err := analyzeRepository(context.Background(), context.Background(), dir, repositoryAnalysis{authoring: fixtureAuthoring}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("analyzeRepository: %v", err)
	}
	if langs.Bytes["Python"] != int64(5*lineCount) || langs.Lines["Python"] != int64(lineCount) {
		t.Errorf("Python bytes, lines = %d, %d; want %d, %d", langs.Bytes["Python"], langs.Lines["Python"], 5*lineCount, lineCount)
	}
	if langs.Lines["Go"] != 1 {
		t.Errorf("Go lines = %d, want 1", langs.Lines["Go"])
	}
}

// fixtureAuthoring is the commits_authoring the fixtures' commits match.
var fixtureAuthoring = []string{"octocat"}

// cloneFixture commits files to a new repository, as a commit
// fixtureAuthoring matches, and returns a bare clone of it made by the
// production cloner.
func cloneFixture(t *testing.T, files map[string]string) string {
	t.Helper()
	src := t.TempDir()
	repo, err := gogit.PlainInit(src, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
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
	sig := &object.Signature{Name: "The Octocat", Email: "octocat@example.com", When: time.Now()}
	if _, err = wt.Commit("seed", &gogit.CommitOptions{Author: sig}); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	dir, err := sourcecode.HistoryClone(context.Background(), filepath.Join(t.TempDir(), "clone"), "file://"+src, false)
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	return dir
}

// TestAnalyzeRepository_SkipsVendoredDocumentationGenerated asserts
// vendored, documentation, generated and unrecognized files are left out
// of the languages, as upstream's linguist-js places none of them, a
// large generated file included, and that their lines are missed.
func TestAnalyzeRepository_SkipsVendoredDocumentationGenerated(t *testing.T) {
	t.Parallel()
	mainGo := "package main\n\nfunc main() {}\n"
	dir := cloneFixture(t, map[string]string{
		"main.go":           mainGo,
		"vendor/lib/lib.go": "package lib\n",
		"docs/guide.py":     "print(1)\n",
		"gen.go":            "// Code generated by tool. DO NOT EDIT.\n\npackage main\n",
		"package-lock.json": `{"x": "` + strings.Repeat("y", sourcecode.LargeFileSize) + `"}` + "\n",
		"notes.unknownext":  "  some notes\n",
	})
	langs, _, err := analyzeRepository(context.Background(), context.Background(), dir, repositoryAnalysis{authoring: fixtureAuthoring}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("analyzeRepository: %v", err)
	}
	// "package main" and "func main() {}"; the empty line is not counted.
	if want := map[string]int64{"Go": 26}; !maps.Equal(langs.Bytes, want) {
		t.Errorf("Bytes = %v, want %v", langs.Bytes, want)
	}
	// "package lib"; "print(1)"; the generated comment and "package
	// main"; the lock file's one line; "some notes".
	wantMissed := Missed{Bytes: int64(11 + 8 + 39 + 12 + sourcecode.LargeFileSize + 9 + 10), Lines: 6}
	if langs.Missed != wantMissed {
		t.Errorf("Missed = %+v, want %+v", langs.Missed, wantMissed)
	}
}

// TestIndepth_GitClonerRangeNamesBranch asserts a clone made for a
// :commits range lets the range name a branch other than the default
// one, while the default branch is still the one analyzed: a commit only
// on another branch is not counted. Without the range's refs, the
// branch cannot be resolved.
func TestIndepth_GitClonerRangeNamesBranch(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	repo, err := gogit.PlainInit(src, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	commit := func(name, content string) plumbing.Hash {
		t.Helper()
		if writeErr := os.WriteFile(filepath.Join(src, name), []byte(content), 0o644); writeErr != nil {
			t.Fatal(writeErr)
		}
		if _, addErr := wt.Add(name); addErr != nil {
			t.Fatalf("Add %s: %v", name, addErr)
		}
		sig := &object.Signature{Name: "The Octocat", Email: "octocat@example.com", When: time.Now()}
		hash, commitErr := wt.Commit(name, &gogit.CommitOptions{Author: sig})
		if commitErr != nil {
			t.Fatalf("Commit %s: %v", name, commitErr)
		}
		return hash
	}
	seed := commit("a.go", "package a\n")
	if err = repo.Storer.SetReference(plumbing.NewHashReference("refs/heads/release", seed)); err != nil {
		t.Fatal(err)
	}
	commit("b.go", "package b\n")
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	if err = wt.Checkout(&gogit.CheckoutOptions{Branch: "refs/heads/feature", Create: true, Hash: seed}); err != nil {
		t.Fatalf("Checkout feature: %v", err)
	}
	commit("c.rs", "fn main() {}\n")
	if err = wt.Checkout(&gogit.CheckoutOptions{Branch: head.Name()}); err != nil {
		t.Fatalf("Checkout %s: %v", head.Name(), err)
	}

	analysis := repositoryAnalysis{authoring: fixtureAuthoring, commits: "release..HEAD"}
	dir, err := sourcecode.HistoryClone(context.Background(), filepath.Join(t.TempDir(), "clone"), "file://"+src, true)
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	langs, _, err := analyzeRepository(context.Background(), context.Background(), dir, analysis, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("analyzeRepository: %v", err)
	}
	if langs.Bytes["Go"] == 0 || langs.Bytes["Rust"] != 0 {
		t.Errorf("bytes = %v, want Go from the default branch and no Rust from feature", langs.Bytes)
	}

	dir, err = sourcecode.HistoryClone(context.Background(), filepath.Join(t.TempDir(), "clone"), "file://"+src, false)
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	if _, _, err = analyzeRepository(context.Background(), context.Background(), dir, analysis, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("release resolved in a clone made without the range's refs")
	}
}
