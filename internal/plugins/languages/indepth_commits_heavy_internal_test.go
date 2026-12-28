//go:build heavy

package languages

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mjun0812/github-metrics/internal/sourcecode"
)

// historyCommit is one commit of a commitHistory fixture.
type historyCommit struct {
	name, email, message string
	// files maps each path the commit writes to its content; "" removes
	// the path.
	files map[string]string
	// mergeWith, when not 0, is the 1-based index of an earlier commit
	// that becomes this commit's second parent.
	mergeWith int
	// parent, when not 0, is the 1-based index of an earlier commit that
	// becomes this commit's only parent, for a history that branches.
	parent int
}

// commitHistory makes a repository whose history is commits, oldest
// first, a minute apart, and returns its directory.
func commitHistory(t *testing.T, commits []historyCommit) string {
	t.Helper()
	dir, _ := commitHistoryHashes(t, commits)
	return dir
}

// commitHistoryHashes is commitHistory, also returning each commit's hash.
func commitHistoryHashes(t *testing.T, commits []historyCommit) (string, []plumbing.Hash) {
	t.Helper()
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	when := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	hashes := make([]plumbing.Hash, 0, len(commits))
	for index, commit := range commits {
		for name, content := range commit.files {
			if content == "" {
				if _, err = worktree.Remove(name); err != nil {
					t.Fatalf("Remove %s: %v", name, err)
				}
				continue
			}
			full := filepath.Join(dir, name)
			if err = os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
				t.Fatal(err)
			}
			if err = os.WriteFile(full, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err = worktree.Add(name); err != nil {
				t.Fatalf("Add %s: %v", name, err)
			}
		}
		options := &gogit.CommitOptions{
			Author:            &object.Signature{Name: commit.name, Email: commit.email, When: when.Add(time.Duration(index) * time.Minute)},
			AllowEmptyCommits: true,
		}
		if commit.mergeWith != 0 {
			options.Parents = []plumbing.Hash{hashes[index-1], hashes[commit.mergeWith-1]}
		}
		if commit.parent != 0 {
			options.Parents = []plumbing.Hash{hashes[commit.parent-1]}
		}
		message := commit.message
		if message == "" {
			message = "commit"
		}
		hash, commitErr := worktree.Commit(message, options)
		if commitErr != nil {
			t.Fatalf("Commit %d: %v", index+1, commitErr)
		}
		hashes = append(hashes, hash)
	}
	return dir, hashes
}

func analyzeFixture(t *testing.T, dir string) LanguageBytes {
	t.Helper()
	langs, _, err := analyzeRepository(context.Background(), context.Background(), dir, repositoryAnalysis{authoring: fixtureAuthoring}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("analyzeRepository: %v", err)
	}
	return langs
}

// TestAnalyzeRepository_SelectsUsersCommits asserts the commits counted
// are the user's by author name, author email or message, and that
// another author's commit and a merge are not. Each file has its own
// size, so a wrong total tells which commit was wrongly counted.
func TestAnalyzeRepository_SelectsUsersCommits(t *testing.T) {
	t.Parallel()
	dir := commitHistory(t, []historyCommit{
		{name: "The Octocat", email: "o@example.com", files: map[string]string{"a.go": "package a\n"}},
		{name: "Someone", email: "OctoCat@users.noreply.github.com", files: map[string]string{"b.go": "package bb\n"}},
		{name: "Someone", email: "s@example.com", message: "pair\n\nCo-authored-by: Octocat <o@example.com>", files: map[string]string{"c.go": "package ccc\n"}},
		{name: "Other", email: "other@example.com", files: map[string]string{"d.go": "package dddd\n"}},
		{name: "The Octocat", email: "o@example.com", files: map[string]string{"e.go": "package eeeee\n"}, mergeWith: 1},
	})
	langs := analyzeFixture(t, dir)
	// "package a", "package bb", "package ccc".
	if langs.Bytes["Go"] != 30 || langs.Lines["Go"] != 3 {
		t.Errorf("Go bytes, lines = %d, %d; want 30, 3", langs.Bytes["Go"], langs.Lines["Go"])
	}
}

// TestAnalyzeRepository_CountsOnlyAddedLines asserts a root commit
// counts its whole content, a later commit only the lines it adds, and
// a deletion nothing, each line without its indentation and empty lines
// left out. A binary file is not counted, nor is the change that turns
// it into text, as git shows no lines for either, though the path's
// language is Go.
func TestAnalyzeRepository_CountsOnlyAddedLines(t *testing.T) {
	t.Parallel()
	user := historyCommit{name: "octocat", email: "o@example.com"}
	root, edit, remove := user, user, user
	root.files = map[string]string{
		"main.go": "package main\n\nfunc main() {\n\tprintln(1)\n}\n",
		"blob.go": "package blob\x00\n",
	}
	edit.files = map[string]string{
		"main.go": "package main\n\nfunc main() {\n\tprintln(22)\n}\n",
		"blob.go": "package blob\n",
	}
	remove.files = map[string]string{"main.go": ""}
	langs := analyzeFixture(t, commitHistory(t, []historyCommit{root, edit, remove}))
	// Root: "package main", "func main() {", "println(1)", "}" (36 bytes);
	// edit: "println(22)" (11 bytes); removal: nothing.
	if want := map[string]int64{"Go": 47}; !maps.Equal(langs.Bytes, want) {
		t.Errorf("Bytes = %v, want %v", langs.Bytes, want)
	}
	if want := map[string]int64{"Go": 5}; !maps.Equal(langs.Lines, want) {
		t.Errorf("Lines = %v, want %v", langs.Lines, want)
	}
}

// TestAnalyzeRepository_LanguageCachedByPath asserts a path keeps the
// language detected at the newest commit that changes it, as upstream
// caches it: the script's Python lines count as Shell once a later
// commit turns it into a shell script.
func TestAnalyzeRepository_LanguageCachedByPath(t *testing.T) {
	t.Parallel()
	dir := commitHistory(t, []historyCommit{
		{name: "octocat", email: "o@example.com", files: map[string]string{"tool": "#!/usr/bin/env python\nprint(1)\n"}},
		{name: "octocat", email: "o@example.com", files: map[string]string{"tool": "#!/usr/bin/env bash\necho 1\n"}},
	})
	langs := analyzeFixture(t, dir)
	// 29 bytes of Python then 25 of shell, all under Shell.
	if want := map[string]int64{"Shell": 54}; !maps.Equal(langs.Bytes, want) {
		t.Errorf("Bytes = %v, want %v", langs.Bytes, want)
	}
}

// TestIndepth_GitClonerKeepsHistory asserts the production cloner keeps
// the branch's history: the user's commit under another author's newer
// one is still counted.
func TestIndepth_GitClonerKeepsHistory(t *testing.T) {
	t.Parallel()
	src := commitHistory(t, []historyCommit{
		{name: "octocat", email: "o@example.com", files: map[string]string{"a.go": "package a\n"}},
		{name: "Other", email: "other@example.com", files: map[string]string{"b.go": "package b\n"}},
	})
	dir, err := sourcecode.HistoryClone(context.Background(), filepath.Join(t.TempDir(), "clone"), "file://"+src, false)
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	if langs := analyzeFixture(t, dir); langs.Bytes["Go"] != 9 {
		t.Errorf("Go bytes = %d, want 9 (bytes=%v)", langs.Bytes["Go"], langs.Bytes)
	}
}

// steppingClock returns a clock that moves a minute on every reading.
func steppingClock() func() time.Time {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return func() time.Time {
		now = now.Add(time.Minute)
		return now
	}
}

// TestAnalyzeRepository_TimeoutKeepsCommitsDone asserts the repository
// timeout stops the analysis before its next commit and keeps the
// commits done, newest first, and that a timeout of 0 has no limit.
func TestAnalyzeRepository_TimeoutKeepsCommitsDone(t *testing.T) {
	t.Parallel()
	user := historyCommit{name: "octocat", email: "o@example.com"}
	first, second, third := user, user, user
	first.files = map[string]string{"a.go": "package a\n"}
	second.files = map[string]string{"b.go": "package bb\n"}
	third.files = map[string]string{"c.go": "package ccc\n"}
	dir := commitHistory(t, []historyCommit{first, second, third})
	for _, tc := range []struct {
		name        string
		timeout     time.Duration
		wantBytes   int64
		wantPartial bool
	}{
		// The clock reads a minute on before the first commit and two
		// before the second: only the newest commit, "package ccc", is
		// analyzed.
		{name: "reached", timeout: 90 * time.Second, wantBytes: 11, wantPartial: true},
		{name: "disabled", timeout: 0, wantBytes: 30},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			clock := steppingClock()
			analysis := repositoryAnalysis{authoring: fixtureAuthoring, timeout: tc.timeout, start: clock(), now: clock}
			langs, partial, err := analyzeRepository(context.Background(), context.Background(), dir, analysis, slog.New(slog.DiscardHandler))
			if err != nil {
				t.Fatalf("analyzeRepository: %v", err)
			}
			if langs.Bytes["Go"] != tc.wantBytes || partial != tc.wantPartial {
				t.Errorf("Go bytes, partial = %d, %v; want %d, %v", langs.Bytes["Go"], partial, tc.wantBytes, tc.wantPartial)
			}
		})
	}
}

// expiringContext is done from its (checks+1)th Err call on.
type expiringContext struct {
	context.Context
	cancel context.CancelFunc
	checks int
}

func newExpiringContext(checks int) *expiringContext {
	ctx, cancel := context.WithCancel(context.Background())
	return &expiringContext{Context: ctx, cancel: cancel, checks: checks}
}

func (ctx *expiringContext) Err() error {
	if ctx.checks--; ctx.checks < 0 {
		ctx.cancel()
	}
	return ctx.Context.Err()
}

// TestAnalyzeRepository_BudgetKeepsFilesDone asserts a budget context
// that expires during the analysis, as at the overall timeout, keeps
// what was counted by then as partial, while a done caller's context
// fails the repository.
func TestAnalyzeRepository_BudgetKeepsFilesDone(t *testing.T) {
	t.Parallel()
	commit := historyCommit{name: "octocat", email: "o@example.com", files: map[string]string{
		"a.go": "package a\n", "b.go": "package bb\n", "c.go": "package ccc\n",
	}}
	dir := commitHistory(t, []historyCommit{commit})
	analysis := repositoryAnalysis{authoring: fixtureAuthoring}
	logger := slog.New(slog.DiscardHandler)
	canceled, cancel := context.WithCancel(context.Background())
	cancel()

	sawPart := false
	for checks := 1; ; checks++ {
		if checks > 1000 {
			t.Fatal("the analysis never completed")
		}
		langs, partial, err := analyzeRepository(context.Background(), newExpiringContext(checks), dir, analysis, logger)
		if err != nil {
			// The budget ran out while the commits were selected.
			continue
		}
		if !partial {
			if langs.Bytes["Go"] != 30 {
				t.Errorf("complete Go bytes = %d, want 30", langs.Bytes["Go"])
			}
			break
		}
		if n := langs.Bytes["Go"]; n > 0 && n < 30 {
			sawPart = true
		}
		if _, _, err = analyzeRepository(canceled, newExpiringContext(checks), dir, analysis, logger); !errors.Is(err, context.Canceled) {
			t.Errorf("canceled caller: err = %v, want context.Canceled", err)
		}
	}
	if !sawPart {
		t.Error("no budget kept some of the files, want those counted before it ran out")
	}
}

// TestCommitRange pins commitRange to git rev-list --boundary: a range,
// a single revision's ancestry, a negated revision, an empty side as
// HEAD and a symmetric difference, through a lightweight tag, an
// annotated tag and a branch, each with its boundary commits.
func TestCommitRange(t *testing.T) {
	t.Parallel()
	user := historyCommit{name: "octocat", email: "o@example.com"}
	history := make([]historyCommit, 6)
	for index := range history {
		history[index] = user
		history[index].files = map[string]string{"f.go": "package f" + strings.Repeat("x", index) + "\n"}
	}
	// c1-c2-c3-c4 is one line, c5 branches off c4 and is tagged side;
	// c6 also branches off c4, and is HEAD.
	history[5].parent = 4
	dir, hashes := commitHistoryHashes(t, history)
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repo.CreateTag("v1", hashes[1], nil); err != nil {
		t.Fatal(err)
	}
	tagger := &object.Signature{Name: "octocat", Email: "o@example.com", When: time.Now()}
	if _, err = repo.CreateTag("v2", hashes[3], &gogit.CreateTagOptions{Tagger: tagger, Message: "v2"}); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.CreateTag("side", hashes[4], nil); err != nil {
		t.Fatal(err)
	}
	head := hashes[5]
	commits := func(numbers ...int) []plumbing.Hash {
		out := make([]plumbing.Hash, 0, len(numbers))
		for _, number := range numbers {
			out = append(out, hashes[number-1])
		}
		slices.SortFunc(out, func(a, b plumbing.Hash) int { return strings.Compare(a.String(), b.String()) })
		return out
	}
	for _, tc := range []struct {
		spec string
		want []plumbing.Hash
	}{
		{spec: "v1..v2", want: commits(2, 3, 4)},
		{spec: "^v1 v2", want: commits(2, 3, 4)},
		{spec: "v2", want: commits(1, 2, 3, 4)},
		{spec: "v2..", want: commits(4, 6)},
		{spec: "side...HEAD", want: commits(4, 5, 6)},
		{spec: hashes[2].String() + "..side", want: commits(3, 4, 5)},
	} {
		t.Run(tc.spec, func(t *testing.T) {
			t.Parallel()
			listed, err := commitRange(context.Background(), repo, head, tc.spec)
			if err != nil {
				t.Fatalf("commitRange: %v", err)
			}
			got := slices.SortedFunc(maps.Keys(listed), func(a, b plumbing.Hash) int { return strings.Compare(a.String(), b.String()) })
			if !slices.Equal(got, tc.want) {
				t.Errorf("commits = %v, want %v", got, tc.want)
			}
		})
	}
	for _, spec := range []string{"nosuchtag..v2", "^nosuchtag", " "} {
		if _, err := commitRange(context.Background(), repo, head, spec); err == nil {
			t.Errorf("commitRange(%q) succeeded, want an error", spec)
		}
	}
	// Only excluding lists nothing, as git rev-list does without error.
	if listed, err := commitRange(context.Background(), repo, head, "^v1"); err != nil || listed == nil || len(listed) != 0 {
		t.Errorf("commitRange(^v1) = %v, %v; want an empty list", listed, err)
	}
}

// TestAnalyzeRepository_CommitsRange asserts only the user's commits in
// the range are counted, after the production clone fetched the tags it
// names.
func TestAnalyzeRepository_CommitsRange(t *testing.T) {
	t.Parallel()
	user := historyCommit{name: "octocat", email: "o@example.com"}
	first, second, third := user, user, user
	first.files = map[string]string{"a.go": "package a\n"}
	second.files = map[string]string{"b.go": "package bb\n"}
	third.files = map[string]string{"c.go": "package ccc\n"}
	src, hashes := commitHistoryHashes(t, []historyCommit{first, second, third})
	repo, err := gogit.PlainOpen(src)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repo.CreateTag("v1", hashes[0], nil); err != nil {
		t.Fatal(err)
	}
	if _, err = repo.CreateTag("v2", hashes[1], nil); err != nil {
		t.Fatal(err)
	}
	dir, err := sourcecode.HistoryClone(context.Background(), filepath.Join(t.TempDir(), "clone"), "file://"+src, true)
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	analysis := repositoryAnalysis{authoring: fixtureAuthoring, commits: "v1..v2"}
	langs, _, err := analyzeRepository(context.Background(), context.Background(), dir, analysis, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("analyzeRepository: %v", err)
	}
	// "package bb", and "package a" from the boundary commit v1.
	if langs.Bytes["Go"] != 19 {
		t.Errorf("Go bytes = %d, want 19", langs.Bytes["Go"])
	}
	analysis.commits = "nosuchtag..v2"
	if _, _, err = analyzeRepository(context.Background(), context.Background(), dir, analysis, slog.New(slog.DiscardHandler)); err == nil {
		t.Error("an unknown revision in the range succeeded, want an error")
	}
}

// TestAnalyzeRepository_SelectionBounded asserts the commits are
// selected only while the selection context is not done, the walk of a
// :commits range included, so a repository timeout reached while
// selecting fails the repository even though the analysis context is
// not done.
func TestAnalyzeRepository_SelectionBounded(t *testing.T) {
	t.Parallel()
	dir := commitHistory(t, []historyCommit{
		{name: "octocat", email: "o@example.com", files: map[string]string{"a.go": "package a\n"}},
		{name: "octocat", email: "o@example.com", files: map[string]string{"b.go": "package b\n"}},
	})
	selectCtx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, commits := range []string{"", "HEAD~1..HEAD"} {
		analysis := repositoryAnalysis{authoring: fixtureAuthoring, commits: commits}
		_, _, err := analyzeRepository(context.Background(), selectCtx, dir, analysis, slog.New(slog.DiscardHandler))
		if !errors.Is(err, context.Canceled) {
			t.Errorf("commits %q: err = %v, want the selection context's", commits, err)
		}
	}
	repo, err := gogit.PlainOpen(dir)
	if err != nil {
		t.Fatal(err)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	// In "^HEAD HEAD" only the walk of the excluded history runs.
	for _, spec := range []string{"HEAD", "^HEAD HEAD"} {
		if _, err = commitRange(selectCtx, repo, head.Hash(), spec); !errors.Is(err, context.Canceled) {
			t.Errorf("commitRange(%q) err = %v, want the context's", spec, err)
		}
	}
}
