package sourcecode

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// commitFiles makes a git repository in a temporary directory whose
// head commit holds files, and returns its directory.
func commitFiles(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := tree.Add(name); err != nil {
			t.Fatal(err)
		}
	}
	signature := &object.Signature{Name: "test", Email: "test@example.com", When: time.Unix(0, 0)}
	if _, err := tree.Commit("fixture", &gogit.CommitOptions{Author: signature, Committer: signature}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// TestCountTree asserts the head commit's files are counted by
// language with scc's code / comment / blank split, and that vendored,
// documentation, binary and excluded-category files are skipped.
func TestCountTree(t *testing.T) {
	t.Parallel()
	dir := commitFiles(t, map[string]string{
		"main.go":            "package main\n\n// main does nothing.\nfunc main() {\n\t/* empty */\n}\n",
		"util/strings.go":    "package util\n\n// Upper is a stub.\nfunc Upper() {}\n",
		"style.css":          "/* page */\nbody {\n  color: red;\n}\n",
		"vendor/lib/lib.go":  "package lib\n\nfunc Lib() {}\n",
		"README.md":          "# Title\n\nText.\n",
		"config.json":        "{\n  \"a\": 1\n}\n",
		"image.png":          "\x89PNG\x00\x00binary",
		"docs/guide/page.go": "package guide\n",
	})
	counts, err := CountTree(context.Background(), dir, func(lang string) bool {
		category := Category(lang)
		return category == "programming" || category == "markup"
	})
	if err != nil {
		t.Fatal(err)
	}
	wantGo := Lines{Files: 2, Code: 5, Comment: 3, Blank: 2, Bytes: 115}
	if got := counts.Languages["Go"]; got != wantGo {
		t.Errorf("Go = %+v, want %+v", got, wantGo)
	}
	wantCSS := Lines{Files: 1, Code: 3, Comment: 1, Bytes: 34}
	if got := counts.Languages["CSS"]; got != wantCSS {
		t.Errorf("CSS = %+v, want %+v", got, wantCSS)
	}
	if len(counts.Languages) != 2 {
		t.Errorf("languages = %v, want Go and CSS only", counts.Languages)
	}
	if counts.Skipped.Files != 5 {
		t.Errorf("skipped files = %d, want 5 (vendor, README, JSON, PNG, docs)", counts.Skipped.Files)
	}
	if got, want := counts.Total(), (Lines{Files: 3, Code: 8, Comment: 4, Blank: 2, Bytes: 149}); got != want {
		t.Errorf("total = %+v, want %+v", got, want)
	}
}

// TestCountTreeAllCategories asserts a nil filter keeps data files.
func TestCountTreeAllCategories(t *testing.T) {
	t.Parallel()
	dir := commitFiles(t, map[string]string{"config.json": "{\n  \"a\": 1\n}\n"})
	counts, err := CountTree(context.Background(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := counts.Languages["JSON"]; got.Files != 1 || got.Code != 3 {
		t.Errorf("JSON = %+v, want 1 file of 3 code lines", got)
	}
}

// TestCountTreeLargeAndBinary asserts a file over MaxCountedSize and a
// binary file longer than the sniff window are skipped, their sizes
// totalled with the skipped files, while a NUL byte past the sniff
// window leaves a file counted.
func TestCountTreeLargeAndBinary(t *testing.T) {
	t.Parallel()
	large := strings.Repeat("x = 1\n", MaxCountedSize/6+1)
	binary := "\x00" + strings.Repeat("b", 2*BinarySniffSize)
	lateNUL := strings.Repeat("y = 2\n", BinarySniffSize/6+1) + "\x00\n"
	dir := commitFiles(t, map[string]string{"large.py": large, "blob.py": binary, "late.py": lateNUL})
	counts, err := CountTree(context.Background(), dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := counts.Skipped, (Lines{Files: 2, Bytes: int64(len(large) + len(binary))}); got != want {
		t.Errorf("skipped = %+v, want %+v", got, want)
	}
	if got := counts.Languages["Python"]; got.Files != 1 || got.Bytes != int64(len(lateNUL)) {
		t.Errorf("Python = %+v, want late.py alone, read in full", got)
	}
}

// TestCountTreeCanceled asserts a done context stops the count.
func TestCountTreeCanceled(t *testing.T) {
	t.Parallel()
	dir := commitFiles(t, map[string]string{"main.go": "package main\n"})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := CountTree(ctx, dir, nil); err == nil {
		t.Error("CountTree with a canceled context: want an error")
	}
}

// TestCountFileShebang asserts a script without an extension is placed
// by its #! line.
func TestCountFileShebang(t *testing.T) {
	t.Parallel()
	lang, lines, ok := CountFile("bin/run", []byte("#!/bin/sh\n# say hi\necho hi\n\n"))
	if !ok || lang != "Shell" {
		t.Fatalf("CountFile = %q, %v, want Shell", lang, ok)
	}
	if lines.Code+lines.Comment != 3 || lines.Blank != 1 {
		t.Errorf("lines = %+v, want 3 code or comment lines and 1 blank", lines)
	}
}

// TestCountPlain asserts the fallback for a language scc does not know
// counts every non-blank line as code.
func TestCountPlain(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		content     string
		code, blank int64
	}{
		{"a\n\nb\n", 2, 1},
		{"a\n\nb", 2, 1},
		{"a\n  \n", 1, 1},
		{"", 0, 0},
	} {
		lang, lines, ok := countPlainFor(tc.content)
		if !ok || lines.Code != tc.code || lines.Blank != tc.blank {
			t.Errorf("countPlain(%q) = %q %+v, want %d code and %d blank", tc.content, lang, lines, tc.code, tc.blank)
		}
	}
}

func countPlainFor(content string) (string, Lines, bool) {
	job := newJob("x", []byte(content))
	countPlain(job)
	return "", Lines{Code: job.Code, Blank: job.Blank}, true
}

// TestIsBinary asserts a NUL byte within git's sniff window marks a
// file as binary, and one past it does not.
func TestIsBinary(t *testing.T) {
	t.Parallel()
	if !IsBinary("abc\x00def") {
		t.Error("NUL in the first bytes: want binary")
	}
	if IsBinary("plain text\n") {
		t.Error("plain text: want not binary")
	}
	late := make([]byte, BinarySniffSize+1)
	for index := range late {
		late[index] = 'a'
	}
	late[BinarySniffSize] = 0
	if IsBinary(string(late)) {
		t.Error("NUL past the sniff window: want not binary")
	}
}
