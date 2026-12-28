//go:build heavy

package languages_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/languages"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/templates"
)

// makeRepo creates a minimal local git repository in dir containing the
// supplied (path, content) pairs, in one commit by the user newIndepthPC
// sets. Returns the directory path so the
// caller can hand it to the fakeCloner.
func makeRepo(t *testing.T, dir string, files map[string]string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dir, err)
	}
	repo, err := gogit.PlainInit(dir, false)
	if err != nil {
		t.Fatalf("PlainInit: %v", err)
	}
	for name, content := range files {
		full := filepath.Join(dir, name)
		if merr := os.MkdirAll(filepath.Dir(full), 0o755); merr != nil {
			t.Fatalf("mkdir parent for %s: %v", name, merr)
		}
		if werr := os.WriteFile(full, []byte(content), 0o644); werr != nil {
			t.Fatalf("write %s: %v", name, werr)
		}
	}
	wt, err := repo.Worktree()
	if err != nil {
		t.Fatalf("Worktree: %v", err)
	}
	for name := range files {
		if _, aerr := wt.Add(name); aerr != nil {
			t.Fatalf("Add %s: %v", name, aerr)
		}
	}
	_, err = wt.Commit("seed", &gogit.CommitOptions{
		Author: &object.Signature{
			Name:  "The Octocat",
			Email: "octocat@example.com",
			When:  time.Now(),
		},
	})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	return dir
}

// historyCloner is a test double whose Clone is a
// plugins.HistoryCloneFunc.
type historyCloner interface {
	Clone(ctx context.Context, dst, url string, refs bool) (string, error)
}

// fakeCloner is a historyCloner that copies a prepared
// source directory into the destination. Tests use this to avoid
// hitting a real git server.
type fakeCloner struct {
	sources       map[string]string // URL -> source dir
	failURLs      map[string]error
	delay         time.Duration
	cloneCallback func(ctx context.Context, url string)

	mu sync.Mutex
	// refs records the URLs cloned with their branches and tags.
	refs []string
}

func (f *fakeCloner) Clone(ctx context.Context, dst, url string, refs bool) (string, error) {
	if refs {
		f.mu.Lock()
		f.refs = append(f.refs, url)
		f.mu.Unlock()
	}
	if f.cloneCallback != nil {
		f.cloneCallback(ctx, url)
	}
	// A real clone fails once its context is done.
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if f.delay > 0 {
		select {
		case <-time.After(f.delay):
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
	if err, ok := f.failURLs[url]; ok {
		return "", err
	}
	src, ok := f.sources[url]
	if !ok {
		return "", errors.New("fakeCloner: unknown URL " + url)
	}
	// Recursively copy src → dst.
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o644)
	})
	if err != nil {
		return "", err
	}
	return dst, nil
}

// newIndepthPC builds a minimal PluginContext with the indepth plugin
// enabled, cloning with cln and reading the real clock.
func newIndepthPC(t *testing.T, cln historyCloner, repos []plugins.Repository, inputs map[string]any) *plugins.PluginContext {
	t.Helper()
	data := plugins.NewData()
	data.Computed.RepositoryList = repos
	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"user":                     "octocat",
			"plugin_languages":         true,
			"plugin_languages_indepth": true,
		},
		Data:         data,
		Provider:     dataprovidertest.FromData(data),
		Now:          time.Now,
		HistoryClone: cln.Clone,
	}
	for k, v := range inputs {
		pc.Inputs[k] = v
	}
	return pc
}

// TestIndepth_Normal — 2 repos, each cloned + analyzed, totals merged.
func TestIndepth_Normal(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	srcA := makeRepo(t, filepath.Join(base, "src-a"), map[string]string{
		"main.go": strings.Repeat("// hello world\n", 50),
	})
	srcB := makeRepo(t, filepath.Join(base, "src-b"), map[string]string{
		"app.js": strings.Repeat("// console log\n", 30),
	})
	cln := &fakeCloner{sources: map[string]string{
		"https://github.com/octocat/alpha.git": srcA,
		"https://github.com/octocat/beta.git":  srcB,
	}}
	repos := []plugins.Repository{
		{NameWithOwner: "octocat/alpha"},
		{NameWithOwner: "octocat/beta"},
	}
	pc := newIndepthPC(t, cln, repos, nil)
	out, err := languages.IndepthPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*languages.IndepthResult)
	if r.Skipped {
		t.Fatalf("Skipped: %s", r.SkippedReason)
	}
	if len(r.Analyzed) != 2 {
		t.Errorf("Analyzed = %v, want 2 repos", r.Analyzed)
	}
	if r.Total.Bytes["Go"] == 0 {
		t.Errorf("Go bytes = 0, want > 0 (total=%v)", r.Total.Bytes)
	}
	if r.Total.Bytes["JavaScript"] == 0 {
		t.Errorf("JavaScript bytes = 0, want > 0 (total=%v)", r.Total.Bytes)
	}
}

// TestIndepth_CommitsAuthoring asserts commits_authoring picks the
// commits counted: absent, it is the user's login, which matches the
// fixture's author; set to someone else, nothing is counted.
func TestIndepth_CommitsAuthoring(t *testing.T) {
	t.Parallel()
	src := makeRepo(t, filepath.Join(t.TempDir(), "src"), map[string]string{"main.go": "package main\n"})
	cln := &fakeCloner{sources: map[string]string{"https://github.com/octocat/alpha.git": src}}
	repos := []plugins.Repository{{NameWithOwner: "octocat/alpha"}}
	for _, tc := range []struct {
		name   string
		inputs map[string]any
		want   int64
	}{
		{name: "default login", want: 12},
		{name: "matching email", inputs: map[string]any{"commits_authoring": "OctoCat@Example.com"}, want: 12},
		{name: "someone else", inputs: map[string]any{"commits_authoring": "mona"}, want: 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			out, err := languages.IndepthPlugin.Run(context.Background(), newIndepthPC(t, cln, repos, tc.inputs))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if got := out.(*languages.IndepthResult).Total.Bytes["Go"]; got != tc.want {
				t.Errorf("Go bytes = %d, want %d", got, tc.want)
			}
		})
	}
}

// TestIndepth_RepositoryListAndOther asserts Run analyzes the owned
// repositories less the skipped ones and the custom ones, a custom URL
// cloned as given, and that with plugin_languages_other the missed
// bytes total into "Other".
func TestIndepth_RepositoryListAndOther(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	alpha := makeRepo(t, filepath.Join(base, "alpha"), map[string]string{"main.go": "package main\n", "notes.unknownext": "notes\n"})
	elsewhere := makeRepo(t, filepath.Join(base, "elsewhere"), map[string]string{"lib.rs": "fn main() {}\n"})
	cln := &fakeCloner{sources: map[string]string{
		"https://github.com/octocat/alpha.git":  alpha,
		"https://github.com/octocat/hidden.git": alpha,
		"https://git.example/x/y":               elsewhere,
	}}
	repos := []plugins.Repository{{NameWithOwner: "octocat/alpha"}, {NameWithOwner: "octocat/hidden"}}
	pc := newIndepthPC(t, cln, repos, map[string]any{
		"plugin_languages_skipped":        "hidden",
		"plugin_languages_indepth_custom": "https://git.example/x/y",
		"plugin_languages_other":          true,
	})
	out, err := languages.IndepthPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*languages.IndepthResult)
	if want := []string{"https://git.example/x/y", "octocat/alpha"}; !slices.Equal(r.Analyzed, want) {
		t.Errorf("Analyzed = %v, want %v (errors %v)", r.Analyzed, want, r.Errors)
	}
	if r.Total.Missed != (languages.Missed{Bytes: 5, Lines: 1}) {
		t.Errorf("Total.Missed = %+v, want 5 bytes in 1 line", r.Total.Missed)
	}
	if r.Other.Name != "Other" || r.Other.Size != 5 {
		t.Errorf("Other = %+v, want the 5 missed bytes", r.Other)
	}
}

// TestIndepth_ContributedFailureReported asserts a failure to list the
// contributed repositories is reported in Errors and to the engine,
// which honours plugins_errors_fatal, while the owned repositories are
// still analyzed.
func TestIndepth_ContributedFailureReported(t *testing.T) {
	t.Parallel()
	src := makeRepo(t, filepath.Join(t.TempDir(), "src"), map[string]string{"main.go": "package main\n"})
	cln := &fakeCloner{sources: map[string]string{"https://github.com/octocat/alpha.git": src}}
	pc := newIndepthPC(t, cln, nil, nil)
	provider := dataprovidertest.NewCountingMock()
	provider.ProfileFn = func(context.Context) (*plugins.Profile, error) {
		return &plugins.Profile{Kind: plugins.ProfileKindUser, User: &plugins.User{Login: "octocat"}}, nil
	}
	provider.RepositoriesFn = func(context.Context) ([]plugins.Repository, error) {
		return []plugins.Repository{{NameWithOwner: "octocat/alpha"}}, nil
	}
	provider.ContributedRepositoriesFn = func(context.Context, int) ([]plugins.Repository, error) {
		return nil, errors.New("boom")
	}
	pc.Provider = provider
	out, err := languages.IndepthPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*languages.IndepthResult)
	if !anyContains(r.Errors, "contributed repositories") {
		t.Errorf("Errors = %v, want the contributed listing failure", r.Errors)
	}
	if errs := pc.Data.SnapshotErrors(); len(errs) != 1 || !strings.Contains(errs[0].Error(), "boom") {
		t.Errorf("engine errors = %v, want the contributed listing failure", errs)
	}
	if !slices.Equal(r.Analyzed, []string{"octocat/alpha"}) {
		t.Errorf("Analyzed = %v, want octocat/alpha", r.Analyzed)
	}
}

// TestIndepth_CommitsRangeAndPartial asserts Run limits a custom
// repository to its :commits range, cloning it with its branches and tags, and that a
// repository whose timeout is reached keeps the commits done and is
// named in Partial.
func TestIndepth_CommitsRangeAndPartial(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := filepath.Join(base, "src")
	makeRepo(t, src, map[string]string{"a.go": "package a\n"})
	repo, err := gogit.PlainOpen(src)
	if err != nil {
		t.Fatal(err)
	}
	worktree, err := repo.Worktree()
	if err != nil {
		t.Fatal(err)
	}
	head, err := repo.Head()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repo.CreateTag("v1", head.Hash(), nil); err != nil {
		t.Fatal(err)
	}
	for _, file := range []struct{ name, content string }{{"b.go", "package bb\n"}, {"c.go", "package ccc\n"}} {
		if err = os.WriteFile(filepath.Join(src, file.name), []byte(file.content), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err = worktree.Add(file.name); err != nil {
			t.Fatal(err)
		}
		sig := &object.Signature{Name: "The Octocat", Email: "octocat@example.com", When: time.Now().Add(time.Minute)}
		if _, err = worktree.Commit(file.name, &gogit.CommitOptions{Author: sig}); err != nil {
			t.Fatal(err)
		}
	}
	cln := &fakeCloner{sources: map[string]string{
		"https://github.com/octocat/alpha.git":  src,
		"https://github.com/octocat/ranged.git": src,
	}}
	// Each run analyzes one repository, so its clock is read by one
	// analysis only. A nil clock is the real one.
	run := func(t *testing.T, repos []plugins.Repository, clock func() time.Time, inputs map[string]any) *languages.IndepthResult {
		t.Helper()
		pc := newIndepthPC(t, cln, repos, inputs)
		if clock != nil {
			pc.Now = clock
		}
		out, err := languages.IndepthPlugin.Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		return out.(*languages.IndepthResult)
	}

	// v1..HEAD~1 lists b.go's commit and, as its boundary, v1's.
	ranged := run(t, nil, nil, map[string]any{"plugin_languages_indepth_custom": "octocat/ranged@master:v1..HEAD~1"})
	if got := ranged.Repositories["octocat/ranged"].Bytes["Go"]; got != 19 {
		t.Errorf("ranged Go bytes = %d, want 19 (errors %v)", got, ranged.Errors)
	}
	if want := []string{"https://github.com/octocat/ranged.git"}; !slices.Equal(cln.refs, want) {
		t.Errorf("cloned with branches and tags = %v, want %v", cln.refs, want)
	}

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// Each reading moves the clock a minute, so the timeout is reached
	// before the second commit.
	clock := func() time.Time {
		now = now.Add(time.Minute)
		return now
	}
	timed := run(t, []plugins.Repository{{NameWithOwner: "octocat/alpha"}}, clock, map[string]any{
		"plugin_languages_analysis_timeout_repositories": "90s",
	})
	// Only the newest commit, "package ccc".
	if got := timed.Repositories["octocat/alpha"].Bytes["Go"]; got != 11 {
		t.Errorf("alpha Go bytes = %d, want 11 (errors %v)", got, timed.Errors)
	}
	if want := []string{"octocat/alpha"}; !slices.Equal(timed.Partial, want) {
		t.Errorf("Partial = %v, want %v", timed.Partial, want)
	}
}

// TestIndepth_ExtrasMissing — extras flags off → Skipped=true.
func TestIndepth_ExtrasMissing(t *testing.T) {
	t.Parallel()
	cln := &fakeCloner{sources: map[string]string{}}
	pc := newIndepthPC(t, cln, nil, map[string]any{
		"extras.metrics.run.git": false,
	})
	out, _ := languages.IndepthPlugin.Run(context.Background(), pc)
	r := out.(*languages.IndepthResult)
	if !r.Skipped {
		t.Fatalf("Skipped = false, want true")
	}
	if r.SkippedReason != "indepth extras not satisfied" {
		t.Errorf("SkippedReason = %q", r.SkippedReason)
	}
}

// TestIndepth_RepoTimeout — slow clone is killed by per-repo timeout
// but other repos continue.
func TestIndepth_RepoTimeout(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	srcOK := makeRepo(t, filepath.Join(base, "ok"), map[string]string{
		"ok.go": "package ok\n",
	})
	cln := &fakeCloner{
		sources: map[string]string{
			"https://github.com/octocat/slow.git": srcOK,
			"https://github.com/octocat/fast.git": srcOK,
		},
		// The slow clone outlasts its per-repo timeout: it waits until
		// that timeout cancels it (or a fallback, should none apply).
		cloneCallback: func(ctx context.Context, url string) {
			if strings.Contains(url, "slow") {
				select {
				case <-ctx.Done():
				case <-time.After(10 * time.Second):
				}
			}
		},
	}
	repos := []plugins.Repository{
		{NameWithOwner: "octocat/slow"},
		{NameWithOwner: "octocat/fast"},
	}
	pc := newIndepthPC(t, cln, repos, map[string]any{
		// Wide enough for the fast clone on a loaded CI runner.
		"plugin_languages_analysis_timeout_repositories": "1s",
	})
	out, _ := languages.IndepthPlugin.Run(context.Background(), pc)
	r := out.(*languages.IndepthResult)
	// fast repo should be analyzed; slow should be in Errors.
	if !contains(r.Analyzed, "octocat/fast") {
		t.Errorf("Analyzed = %v, want contains octocat/fast", r.Analyzed)
	}
	if !anyContains(r.Errors, "octocat/slow") {
		t.Errorf("Errors = %v, want contains octocat/slow", r.Errors)
	}
}

// hasRecord reports whether one log line contains every fragment.
func hasRecord(logs string, fragments ...string) bool {
	for line := range strings.Lines(logs) {
		found := true
		for _, fragment := range fragments {
			if !strings.Contains(line, fragment) {
				found = false
				break
			}
		}
		if found {
			return true
		}
	}
	return false
}

// TestIndepth_LogsProgress asserts a run logs its start, each
// repository's outcome without its name (a failure at Warn with its
// stage and error, without the URL it quotes), progress at Info while
// repositories remain, and a summary.
func TestIndepth_LogsProgress(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := makeRepo(t, filepath.Join(base, "src"), map[string]string{"main.go": "package main\n"})
	cln := &fakeCloner{
		sources: map[string]string{
			"https://github.com/octocat/a.git": src,
			"https://github.com/octocat/b.git": src,
		},
		failURLs: map[string]error{
			"https://github.com/octocat/bad.git":    errors.New("disk full"),
			"https://github.com/octocat/denied.git": &url.Error{Op: "Get", URL: "https://github.com/octocat/denied.git/info/refs", Err: errors.New("denied")},
		},
	}
	repos := []plugins.Repository{
		{NameWithOwner: "octocat/a"},
		{NameWithOwner: "octocat/bad"},
		{NameWithOwner: "octocat/b"},
		{NameWithOwner: "octocat/denied"},
	}
	pc := newIndepthPC(t, cln, repos, nil)
	var buf bytes.Buffer
	pc.Logger = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

	out, err := languages.IndepthPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := out.(*languages.IndepthResult)
	if !contains(result.Analyzed, "octocat/a") || !contains(result.Analyzed, "octocat/b") {
		t.Errorf("Analyzed = %v, want both successful repositories", result.Analyzed)
	}
	if !anyContains(result.Errors, "disk full") {
		t.Errorf("Errors = %v, want disk full", result.Errors)
	}
	if !anyContains(result.Errors, "octocat/denied: clone: Get \"https://github.com/octocat/denied.git/info/refs\": denied") {
		t.Errorf("Errors = %q, want octocat/denied's clone failure", result.Errors)
	}
	logs := buf.String()
	for _, rec := range [][]string{
		{"level=INFO", "analyzing repositories", "repositories=4", "concurrency=", "timeout_total="},
		{"level=WARN", "repository failed", "stage=clone", "elapsed=", "disk full"},
		{"level=WARN", "repository failed", "stage=clone", "elapsed=", `err="Get: denied"`},
		{"level=INFO", "languages.indepth: finished", "analyzed=2", "failed=2", "not_started=0", "elapsed="},
	} {
		if !hasRecord(logs, rec...) {
			t.Errorf("no record with %q:\n%s", rec, logs)
		}
	}
	if count := strings.Count(logs, `msg="languages.indepth: repository analyzed"`); count != 2 {
		t.Errorf("analyzed records = %d, want 2:\n%s", count, logs)
	}
	if strings.Contains(logs, " repository=") || strings.Contains(logs, "octocat/denied") {
		t.Errorf("logs name a repository:\n%s", logs)
	}
	// One progress record per finished repository (5% of 4 rounds down
	// to a step of 1), except the last, which the summary covers.
	if count := strings.Count(logs, `msg="languages.indepth: progress"`); count != 3 {
		t.Errorf("progress records = %d, want 3:\n%s", count, logs)
	}
	if !hasRecord(logs, "level=INFO", "languages.indepth: progress", "finished=2", "repositories=4") {
		t.Errorf("no progress record at 2 of 4:\n%s", logs)
	}
}

// TestIndepth_FailureLogOmitsRepository asserts a failed repository's
// log record names neither the repository nor its clone URL, however
// the error quotes them and whichever repositories_private is set, and
// keeps the cause. The log is as public as the workflow run, so a
// public repository's name stays out of it too.
func TestIndepth_FailureLogOmitsRepository(t *testing.T) {
	t.Parallel()
	for _, failure := range []struct {
		name  string
		err   func(name, cloneURL string) error
		cause string
	}{
		{
			name:  "plain error quoting the clone URL",
			err:   func(_, cloneURL string) error { return errors.New("clone " + cloneURL + ": disk full") },
			cause: "disk full",
		},
		{
			name:  "plain error quoting only the name",
			err:   func(name, _ string) error { return errors.New(name + ": disk full") },
			cause: "disk full",
		},
		{
			name: "url error",
			err: func(_, cloneURL string) error {
				return &url.Error{Op: "Get", URL: cloneURL + "/info/refs?service=git-upload-pack", Err: errors.New("connection refused")}
			},
			cause: `err="Get: connection refused"`,
		},
		{
			name: "unexpected client error wrapping a url error",
			err: func(_, cloneURL string) error {
				return plumbing.NewUnexpectedError(&url.Error{Op: "Post", URL: cloneURL + "/git-upload-pack", Err: context.DeadlineExceeded})
			},
			cause: "context deadline exceeded",
		},
	} {
		for _, mode := range []string{"", "hide", "show", "exclude"} {
			t.Run(failure.name+"/mode="+mode, func(t *testing.T) {
				t.Parallel()
				repos := []plugins.Repository{
					{NameWithOwner: "octocat/broken", Visibility: "private"},
					{NameWithOwner: "octocat/open", Visibility: "public"},
				}
				cln := &fakeCloner{failURLs: map[string]error{}}
				for _, repo := range repos {
					cloneURL := "https://github.com/" + repo.NameWithOwner + ".git"
					cln.failURLs[cloneURL] = failure.err(repo.NameWithOwner, cloneURL)
				}
				inputs := map[string]any{}
				if mode != "" {
					inputs["repositories_private"] = mode
				}
				pc := newIndepthPC(t, cln, repos, inputs)
				var buf bytes.Buffer
				pc.Logger = slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))

				if _, err := languages.IndepthPlugin.Run(context.Background(), pc); err != nil {
					t.Fatalf("Run: %v", err)
				}
				logs := buf.String()
				for _, leaked := range []string{"octocat/broken", "octocat/open", "github.com/octocat"} {
					if strings.Contains(logs, leaked) {
						t.Errorf("logs contain %q:\n%s", leaked, logs)
					}
				}
				if count := strings.Count(logs, failure.cause); count != len(repos) {
					t.Errorf("logs contain the cause %q %d times, want %d:\n%s", failure.cause, count, len(repos), logs)
				}
			})
		}
	}
}

// TestIndepth_OverallTimeoutStopsStartedClones asserts the overall
// timeout ends the run while clones are stalled, even with the
// repository timeout disabled: the started repositories fail, and the
// rest are reported as not analyzed in Errors and at Warn.
func TestIndepth_OverallTimeoutStopsStartedClones(t *testing.T) {
	t.Parallel()
	src := makeRepo(t, filepath.Join(t.TempDir(), "src"), map[string]string{"main.go": "package main\n"})
	repos := make([]plugins.Repository, 6)
	sources := map[string]string{}
	for idx := range repos {
		name := "octocat/r" + strconv.Itoa(idx)
		repos[idx] = plugins.Repository{NameWithOwner: name}
		sources["https://github.com/"+name+".git"] = src
	}
	// Only the first batch of concurrent repositories (4) starts.
	cln := &fakeCloner{sources: sources, delay: time.Minute}
	pc := newIndepthPC(t, cln, repos, map[string]any{
		"plugin_languages_analysis_timeout":              "1s",
		"plugin_languages_analysis_timeout_repositories": 0,
	})
	var buf bytes.Buffer
	pc.Logger = slog.New(slog.NewTextHandler(&buf, nil))

	start := time.Now()
	out, err := languages.IndepthPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if elapsed := time.Since(start); elapsed > 10*time.Second {
		t.Errorf("Run took %v, want it to end at the overall timeout of 1s", elapsed)
	}
	result := out.(*languages.IndepthResult)
	if len(result.Analyzed) != 0 || !anyContains(result.Errors, "octocat/r0: clone: context deadline exceeded") {
		t.Errorf("Analyzed = %v, Errors = %v; want the started clones failed", result.Analyzed, result.Errors)
	}
	if !anyContains(result.Errors, "2 of 6 repositories not analyzed: analysis timeout (1s) reached") {
		t.Errorf("Errors = %v, want the 2 not started reported", result.Errors)
	}
	if !hasRecord(buf.String(), "level=WARN", "languages.indepth: finished", "repositories=6", "analyzed=0", "failed=4", "not_started=2") {
		t.Errorf("no Warn summary with not_started=2:\n%s", buf.String())
	}
}

// TestIndepth_CancelIsNotReportedAsTimeout asserts repositories left
// unstarted because the caller canceled are reported with the
// cancellation, not as the overall timeout.
func TestIndepth_CancelIsNotReportedAsTimeout(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := makeRepo(t, filepath.Join(base, "src"), map[string]string{"main.go": "package main\n"})
	repos := make([]plugins.Repository, 6)
	sources := map[string]string{}
	for idx := range repos {
		name := "octocat/r" + strconv.Itoa(idx)
		repos[idx] = plugins.Repository{NameWithOwner: name}
		sources["https://github.com/"+name+".git"] = src
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// The first clone cancels the run; the clones then wait for it, so
	// the repositories after the first batch never start.
	cln := &fakeCloner{sources: sources, delay: time.Minute, cloneCallback: func(context.Context, string) { cancel() }}
	pc := newIndepthPC(t, cln, repos, nil)

	out, err := languages.IndepthPlugin.Run(ctx, pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := out.(*languages.IndepthResult)
	if !anyContains(result.Errors, "repositories not analyzed: context canceled") {
		t.Errorf("Errors = %q, want the unstarted repositories reported as canceled", result.Errors)
	}
	if anyContains(result.Errors, "analysis timeout") {
		t.Errorf("Errors = %q, want no timeout reported", result.Errors)
	}
}

// TestIndepth_RepoTimeoutZeroDisables asserts a repository timeout of 0
// leaves the clone only the overall timeout, as upstream's "zero:
// disable", while a positive one bounds it sooner.
func TestIndepth_RepoTimeoutZeroDisables(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := makeRepo(t, filepath.Join(base, "src"), map[string]string{"main.go": "package main\n"})
	for timeout, wantSooner := range map[any]bool{0: false, "0": false, "1m": true} {
		var left time.Duration
		cln := &fakeCloner{
			sources: map[string]string{"https://github.com/octocat/slow.git": src},
			cloneCallback: func(ctx context.Context, _ string) {
				deadline, _ := ctx.Deadline()
				left = time.Until(deadline)
			},
		}
		pc := newIndepthPC(t, cln, []plugins.Repository{{NameWithOwner: "octocat/slow"}},
			map[string]any{"plugin_languages_analysis_timeout_repositories": timeout})

		out, err := languages.IndepthPlugin.Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if result := out.(*languages.IndepthResult); len(result.Analyzed) != 1 {
			t.Errorf("timeout %#v: Analyzed = %v, Errors = %v; want octocat/slow analyzed", timeout, result.Analyzed, result.Errors)
		}
		// The overall timeout is 15 minutes by default.
		if sooner := left <= time.Minute; left <= 0 || sooner != wantSooner {
			t.Errorf("timeout %#v: clone has %v left, want the repository timeout to bound it = %v", timeout, left, wantSooner)
		}
	}
}

func contains(xs []string, want string) bool {
	for _, x := range xs {
		if x == want {
			return true
		}
	}
	return false
}

func anyContains(xs []string, sub string) bool {
	for _, x := range xs {
		if strings.Contains(x, sub) {
			return true
		}
	}
	return false
}

// TestIndepth_PartialSizeAndPercentageShareAggregation — the details rows
// (order, size, percentage) must all come from the indepth totals, not a
// mix of the indepth bytes and the GraphQL-based standard aggregation.
func TestIndepth_PartialSizeAndPercentageShareAggregation(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := makeRepo(t, filepath.Join(base, "src"), map[string]string{
		"main.go": strings.Repeat("// hello world\n", 50),
		"app.js":  strings.Repeat("// console log\n", 30),
	})
	cln := &fakeCloner{sources: map[string]string{
		"https://github.com/octocat/alpha.git": src,
	}}
	repos := []plugins.Repository{{
		NameWithOwner: "octocat/alpha",
		Languages: []plugins.LanguageStat{
			{Name: "JavaScript", Color: "#f1e05a", Size: 90000},
			{Name: "Go", Color: "#00ADD8", Size: 10},
		},
	}}
	inputs := map[string]any{"plugin_languages_details": "bytes-size, percentage"}
	pc := newIndepthPC(t, cln, repos, inputs)
	ctx := context.Background()

	std, err := languages.Plugin.Run(ctx, pc)
	if err != nil {
		t.Fatalf("languages Run: %v", err)
	}
	ind, err := languages.IndepthPlugin.Run(ctx, pc)
	if err != nil {
		t.Fatalf("indepth Run: %v", err)
	}
	pc.Data.SetPlugin(languages.Name, std)
	pc.Data.SetPlugin(languages.IndepthName, ind)

	got, _, err := languages.Partial(ctx, &templates.PartialContext{Data: pc.Data, Inputs: pc.Inputs, Provider: pc.Provider, Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	// Each line counts without its newline: Go 700 B (62.5%), JavaScript
	// 420 B (37.5%) of 1120 B; Go ranks first.
	for _, want := range []string{"700 B  62.5%", "420 B  37.5%", "estimation from 1.1 kB of code"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\n%s", want, got)
		}
	}
	if strings.Index(got, `data-language="Go"`) > strings.Index(got, `data-language="JavaScript"`) {
		t.Errorf("Go must be listed before JavaScript (indepth order)")
	}
}

// TestIndepth_CategoriesFilterRankedLanguages pins plugin_languages_categories
// (default "markup, programming"): data languages such as JSON stay in the
// headline total but are left out of the ranked rows, as upstream's
// analyzer only adds allowed categories to its stats.
func TestIndepth_CategoriesFilterRankedLanguages(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := makeRepo(t, filepath.Join(base, "src"), map[string]string{
		"main.go":   strings.Repeat("// hello world\n", 50),
		"data.json": "[" + strings.Repeat(`"0123456789",`, 200) + `""]`,
	})
	cln := &fakeCloner{sources: map[string]string{
		"https://github.com/octocat/alpha.git": src,
	}}
	repos := []plugins.Repository{{NameWithOwner: "octocat/alpha"}}

	for _, tc := range []struct {
		name       string
		categories string
		wantJSON   bool
	}{
		{name: "default", wantJSON: false},
		{name: "data allowed", categories: "data, programming", wantJSON: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			inputs := map[string]any{}
			if tc.categories != "" {
				inputs["plugin_languages_categories"] = tc.categories
			}
			pc := newIndepthPC(t, cln, repos, inputs)
			out, err := languages.IndepthPlugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("indepth Run: %v", err)
			}
			r := out.(*languages.IndepthResult)
			if r.Total.Bytes["JSON"] == 0 {
				t.Fatalf("Total must keep JSON bytes for the headline; got %v", r.Total.Bytes)
			}
			gotJSON := false
			for _, f := range r.Favorites {
				if f.Name == "JSON" {
					gotJSON = true
				}
			}
			if gotJSON != tc.wantJSON {
				t.Errorf("JSON in favorites = %v, want %v (favorites %+v)", gotJSON, tc.wantJSON, r.Favorites)
			}
		})
	}
}

// lockingCloner fails each clone after leaving a directory under dst
// that cannot be emptied, so dst cannot be removed. It records each
// such directory, for the test to unlock.
type lockingCloner struct {
	mu     sync.Mutex
	locked []string
}

func (cloner *lockingCloner) Clone(_ context.Context, dst, _ string, _ bool) (string, error) {
	locked := filepath.Join(dst, "locked")
	if err := os.MkdirAll(locked, 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(locked, "file"), []byte("x"), 0o644); err != nil {
		return "", err
	}
	if err := os.Chmod(locked, 0o500); err != nil {
		return "", err
	}
	cloner.mu.Lock()
	cloner.locked = append(cloner.locked, locked)
	cloner.mu.Unlock()
	return "", errors.New("denied")
}

// TestIndepth_CleanupFailureWarns asserts a temporary clone that cannot
// be removed is logged at Warn with its directory.
func TestIndepth_CleanupFailureWarns(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root removes directories it cannot write to")
	}
	cln := &lockingCloner{}
	t.Cleanup(func() {
		for _, locked := range cln.locked {
			_ = os.Chmod(locked, 0o755)
			_ = os.RemoveAll(filepath.Dir(locked))
		}
	})
	pc := newIndepthPC(t, cln, []plugins.Repository{{NameWithOwner: "octocat/a"}}, nil)
	var buf bytes.Buffer
	pc.Logger = slog.New(slog.NewTextHandler(&buf, nil))
	if _, err := languages.IndepthPlugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(cln.locked) != 1 {
		t.Fatalf("clones = %d, want 1", len(cln.locked))
	}
	if !hasRecord(buf.String(), "level=WARN", "temporary clone not removed", "dir="+filepath.Dir(cln.locked[0]), "permission denied") {
		t.Errorf("no Warn record for the temporary clone:\n%s", buf.String())
	}
}

// indepthRepositoriesFixture pages one public and two private
// repositories for providerFor.
const indepthRepositoriesFixture = `{"data":{"user":{"repositories":{"totalCount":3,"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[
	{"fullDatabaseId":"1","nameWithOwner":"octocat/alpha","url":"https://github.com/octocat/alpha","isPrivate":false,"isFork":false,"languages":{"edges":[{"size":10,"node":{"name":"Go"}}]}},
	{"fullDatabaseId":"2","nameWithOwner":"octocat/secret","url":"https://github.com/octocat/secret","isPrivate":true,"isFork":false,"languages":{"edges":[{"size":10,"node":{"name":"JavaScript"}}]}},
	{"fullDatabaseId":"3","nameWithOwner":"octocat/broken","url":"https://github.com/octocat/broken","isPrivate":true,"isFork":false}
]}}}}`

// providerFor returns the provider the engine would build for inputs,
// serving the octocat user and indepthRepositoriesFixture.
func providerFor(t *testing.T, inputs map[string]any) plugins.Provider {
	t.Helper()
	gql, err := githubapi.NewGraphQL(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost/graphql", httpx.Options{
		Transport: graphQLOps{
			"User":                        `{"data":{"user":{"login":"octocat"}}}`,
			"UserRepositories":            indepthRepositoriesFixture,
			"UserContributedRepositories": `{"data":{"user":{"repositoriesContributedTo":{"nodes":[]}}}}`,
		},
		DisableRetries: true,
	})
	if err != nil {
		t.Fatalf("NewGraphQL: %v", err)
	}
	return dataprovider.New("octocat", "", gql, nil, nil, dataprovider.Options{HidePrivate: pluginutil.HidePrivate(inputs)})
}

// graphQLOps answers each GraphQL operation with its body.
type graphQLOps map[string]string

func (ops graphQLOps) RoundTrip(req *http.Request) (*http.Response, error) {
	var payload struct {
		OperationName string `json:"operationName"`
	}
	if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
		return nil, err
	}
	body, ok := ops[payload.OperationName]
	if !ok {
		return nil, errors.New("no fixture for " + payload.OperationName)
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}, nil
}

// TestIndepth_PrivatePartialHidden asserts a private repository cut
// short by its timeout is named in Partial only when
// repositories_private is show; hidden, it is still cloned and counted.
func TestIndepth_PrivatePartialHidden(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode string
		want []string
	}{
		{"", []string{"octocat/alpha"}},
		{"show", []string{"octocat/alpha", "octocat/secret"}},
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			cln := &fakeCloner{sources: map[string]string{
				"https://github.com/octocat/alpha.git":  makeRepo(t, filepath.Join(base, "alpha"), map[string]string{"main.go": "package main\n"}),
				"https://github.com/octocat/secret.git": makeRepo(t, filepath.Join(base, "secret"), map[string]string{"app.js": "console.log(1)\n"}),
			}}
			var clockMu sync.Mutex
			now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
			inputs := map[string]any{
				"plugin_languages_analysis_timeout_repositories": "30s",
			}
			if tc.mode != "" {
				inputs["repositories_private"] = tc.mode
			}
			pc := newIndepthPC(t, cln, nil, inputs)
			pc.Provider = providerFor(t, pc.Inputs)
			// Each reading moves the clock a minute, so every
			// repository reaches its timeout before its first commit.
			pc.Now = func() time.Time {
				clockMu.Lock()
				defer clockMu.Unlock()
				now = now.Add(time.Minute)
				return now
			}
			out, err := languages.IndepthPlugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			r := out.(*languages.IndepthResult)
			if !slices.Equal(r.Partial, tc.want) {
				t.Errorf("Partial = %v, want %v", r.Partial, tc.want)
			}
			// octocat/broken has no source, so only the other two count.
			if r.AnalyzedCount != 2 {
				t.Errorf("AnalyzedCount = %d, want 2 (errors %v)", r.AnalyzedCount, r.Errors)
			}
		})
	}
}

// TestIndepth_PrivateRepositoryNames asserts private repositories stay
// out of Analyzed, Repositories and Errors unless repositories_private
// is show, while the card still counts every analyzed repository. The
// provider then hides them, and they are cloned through it.
func TestIndepth_PrivateRepositoryNames(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode      string
		showNames bool
	}{
		{"", false},
		{"show", true},
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			t.Parallel()
			base := t.TempDir()
			srcPublic := makeRepo(t, filepath.Join(base, "public"), map[string]string{"main.go": "package main\n"})
			srcPrivate := makeRepo(t, filepath.Join(base, "private"), map[string]string{"app.js": "console.log(1)\n"})
			cln := &fakeCloner{
				sources: map[string]string{
					"https://github.com/octocat/alpha.git":  srcPublic,
					"https://github.com/octocat/secret.git": srcPrivate,
				},
				failURLs: map[string]error{
					"https://github.com/octocat/broken.git": errors.New("clone https://github.com/octocat/broken.git: disk full"),
				},
			}
			inputs := map[string]any{}
			if tc.mode != "" {
				inputs["repositories_private"] = tc.mode
			}
			pc := newIndepthPC(t, cln, nil, inputs)
			pc.Provider = providerFor(t, pc.Inputs)
			std, err := languages.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("languages Run: %v", err)
			}
			out, err := languages.IndepthPlugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("indepth Run: %v", err)
			}
			r := out.(*languages.IndepthResult)

			if got := contains(r.Analyzed, "octocat/secret"); got != tc.showNames {
				t.Errorf("Analyzed has octocat/secret = %v, want %v (Analyzed = %v)", got, tc.showNames, r.Analyzed)
			}
			if _, got := r.Repositories["octocat/secret"]; got != tc.showNames {
				t.Errorf("Repositories has octocat/secret = %v, want %v", got, tc.showNames)
			}
			if got := anyContains(r.Errors, "octocat/broken"); got != tc.showNames {
				t.Errorf("Errors name octocat/broken = %v, want %v (Errors = %v)", got, tc.showNames, r.Errors)
			}
			if !anyContains(r.Errors, "disk full") {
				t.Errorf("Errors = %v, want the clone failure kept", r.Errors)
			}
			if !contains(r.Analyzed, "octocat/alpha") {
				t.Errorf("Analyzed = %v, want the public octocat/alpha", r.Analyzed)
			}
			if r.Total.Bytes["JavaScript"] == 0 {
				t.Errorf("Total = %v, want the private repository's JavaScript counted", r.Total.Bytes)
			}

			pc.Data.SetPlugin(languages.Name, std)
			pc.Data.SetPlugin(languages.IndepthName, r)
			card, _, err := languages.Partial(context.Background(), &templates.PartialContext{Data: pc.Data, Inputs: pc.Inputs, Provider: pc.Provider, Now: time.Now})
			if err != nil {
				t.Fatalf("Partial: %v", err)
			}
			if !strings.Contains(card, "in 2 analyzed repositories") {
				t.Errorf("card does not count both analyzed repositories\n%s", card)
			}
		})
	}
}

// lateCloner clones as its fakeCloner does, then returns only once the
// clone's context is done, as a clone finishing at the repository
// timeout does.
type lateCloner struct{ inner *fakeCloner }

func (cloner lateCloner) Clone(ctx context.Context, dst, url string, refs bool) (string, error) {
	dir, err := cloner.inner.Clone(context.Background(), dst, url, refs)
	<-ctx.Done()
	return dir, err
}

// TestIndepth_RepositoryTimeoutBoundsSelection asserts the repository
// timeout, which starts with the clone, bounds the selection of the
// commits too: a clone that used it all leaves no time to select them,
// so the repository fails instead of being analyzed past its timeout.
func TestIndepth_RepositoryTimeoutBoundsSelection(t *testing.T) {
	t.Parallel()
	src := makeRepo(t, filepath.Join(t.TempDir(), "src"), map[string]string{"a.go": "package a\n"})
	cln := lateCloner{inner: &fakeCloner{sources: map[string]string{"https://github.com/octocat/alpha.git": src}}}
	out, err := languages.IndepthPlugin.Run(context.Background(), newIndepthPC(t, cln,
		[]plugins.Repository{{NameWithOwner: "octocat/alpha"}},
		map[string]any{"plugin_languages_analysis_timeout_repositories": "200ms"}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := out.(*languages.IndepthResult)
	if len(result.Total.Bytes) != 0 || len(result.Errors) != 1 {
		t.Errorf("bytes = %v, errors = %v; want none counted and the repository failed", result.Total.Bytes, result.Errors)
	}
}

// TestIndepth_RepositoryTimeoutFromClone asserts the repository timeout
// is one budget from the clone's start: a clone that used it leaves the
// commits unanalyzed and the repository partial, instead of the analysis
// getting a budget of its own.
func TestIndepth_RepositoryTimeoutFromClone(t *testing.T) {
	t.Parallel()
	src := makeRepo(t, filepath.Join(t.TempDir(), "src"), map[string]string{"a.go": "package a\n"})
	var mu sync.Mutex
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// Each reading moves the clock a minute.
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(time.Minute)
		return now
	}
	cln := &fakeCloner{
		sources: map[string]string{"https://github.com/octocat/alpha.git": src},
		// The clone takes two minutes, past the 90s timeout.
		cloneCallback: func(context.Context, string) { clock(); clock() },
	}
	pc := newIndepthPC(t, cln, []plugins.Repository{{NameWithOwner: "octocat/alpha"}},
		map[string]any{"plugin_languages_analysis_timeout_repositories": "90s"})
	pc.Now = clock
	out, err := languages.IndepthPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := out.(*languages.IndepthResult)
	if len(result.Total.Bytes) != 0 || !slices.Equal(result.Partial, []string{"octocat/alpha"}) {
		t.Errorf("bytes = %v, partial = %v; want none counted and octocat/alpha partial", result.Total.Bytes, result.Partial)
	}
}
