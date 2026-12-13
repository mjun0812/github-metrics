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
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/languages"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/templates"
)

// makeRepo creates a minimal local git repository in dir containing the
// supplied (path, content) pairs. Returns the directory path so the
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
			Name:  "Test",
			Email: "test@example.com",
			When:  time.Now(),
		},
	})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	return dir
}

// fakeCloner implements the cloner interface by copying a prepared
// source directory into the destination. Tests use this to avoid
// hitting a real git server.
type fakeCloner struct {
	sources       map[string]string // URL -> source dir
	failURLs      map[string]error
	delay         time.Duration
	cloneCallback func(ctx context.Context, url string)
}

func (f *fakeCloner) Clone(ctx context.Context, dst, url string) (string, error) {
	if f.cloneCallback != nil {
		f.cloneCallback(ctx, url)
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
// enabled and a fakeCloner injected via the cloner-key input.
func newIndepthPC(t *testing.T, cln languages.IndepthCloner, repos []plugins.Repository, inputs map[string]any) *plugins.PluginContext {
	t.Helper()
	data := plugins.NewData()
	data.Computed.RepositoryList = repos
	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"user":                     "octocat",
			"plugin_languages":         true,
			"plugin_languages_indepth": true,
			languages.IndepthClonerKey: cln,
		},
		Data: data,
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

// TestIndepth_RepoTimeoutZero — 0 disables the per-repository timeout,
// as upstream.
func TestIndepth_RepoTimeoutZero(t *testing.T) {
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
		// Per-call delay distinguished by URL via callback.
		cloneCallback: func(_ context.Context, url string) {
			if strings.Contains(url, "slow") {
				time.Sleep(200 * time.Millisecond)
			}
		},
	}
	repos := []plugins.Repository{
		{NameWithOwner: "octocat/slow"},
		{NameWithOwner: "octocat/fast"},
	}
	pc := newIndepthPC(t, cln, repos, map[string]any{
		"plugin_languages_analysis_timeout_repositories": 0,
	})
	out, _ := languages.IndepthPlugin.Run(context.Background(), pc)
	result := out.(*languages.IndepthResult)
	if !contains(result.Analyzed, "octocat/slow") {
		t.Errorf("Analyzed = %v, want octocat/slow, as 0 disables the timeout", result.Analyzed)
	}
}

// TestIndepth_CloneFailure — a clone-stage error lands in Errors but
// does not break the other repos.
func TestIndepth_CloneFailure(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	srcOK := makeRepo(t, filepath.Join(base, "ok"), map[string]string{
		"keep.go": "package keep\n",
	})
	cln := &fakeCloner{
		sources: map[string]string{
			"https://github.com/octocat/ok.git": srcOK,
		},
		failURLs: map[string]error{
			"https://github.com/octocat/bad.git": errors.New("disk full"),
		},
	}
	repos := []plugins.Repository{
		{NameWithOwner: "octocat/ok"},
		{NameWithOwner: "octocat/bad"},
	}
	pc := newIndepthPC(t, cln, repos, nil)
	out, _ := languages.IndepthPlugin.Run(context.Background(), pc)
	r := out.(*languages.IndepthResult)
	if !contains(r.Analyzed, "octocat/ok") {
		t.Errorf("Analyzed = %v, want contains octocat/ok", r.Analyzed)
	}
	if !anyContains(r.Errors, "disk full") {
		t.Errorf("Errors = %v, want contains 'disk full'", r.Errors)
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
	if result := out.(*languages.IndepthResult); !anyContains(result.Errors, "octocat/denied: clone: Get \"https://github.com/octocat/denied.git/info/refs\": denied") {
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

// TestIndepth_TimeoutKeepsStartedWork asserts the overall timeout only
// stops repositories from starting: those already being analyzed finish
// and are kept, and the rest are reported in Errors and at Warn.
func TestIndepth_TimeoutKeepsStartedWork(t *testing.T) {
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
	// Each clone outlasts the overall timeout, so only the first
	// batch of concurrent repositories (4) starts. The timeout leaves
	// those 4 a second to start, so a slow runner does not skip one,
	// and the clones end after it has expired, so the other 2 never
	// start.
	cln := &fakeCloner{sources: sources, delay: 1500 * time.Millisecond}
	pc := newIndepthPC(t, cln, repos, map[string]any{"plugin_languages_analysis_timeout": "1s"})
	var buf bytes.Buffer
	pc.Logger = slog.New(slog.NewTextHandler(&buf, nil))

	out, err := languages.IndepthPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := out.(*languages.IndepthResult)
	if len(result.Analyzed) != 4 || result.Total.Bytes["Go"] == 0 {
		t.Errorf("Analyzed = %v, Go bytes = %d; want the 4 started repositories kept", result.Analyzed, result.Total.Bytes["Go"])
	}
	if !anyContains(result.Errors, "2 of 6 repositories not analyzed: analysis timeout (1s) reached") {
		t.Errorf("Errors = %v, want the 2 not started reported", result.Errors)
	}
	if !hasRecord(buf.String(), "level=WARN", "languages.indepth: finished", "repositories=6", "analyzed=4", "failed=0", "not_started=2") {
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
// gives the clone no deadline, as upstream's "zero: disable", while a
// positive one does.
func TestIndepth_RepoTimeoutZeroDisables(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := makeRepo(t, filepath.Join(base, "src"), map[string]string{"main.go": "package main\n"})
	for timeout, wantDeadline := range map[string]bool{"0": false, "1m": true} {
		var hasDeadline bool
		cln := &fakeCloner{
			sources:       map[string]string{"https://github.com/octocat/slow.git": src},
			cloneCallback: func(ctx context.Context, _ string) { _, hasDeadline = ctx.Deadline() },
		}
		pc := newIndepthPC(t, cln, []plugins.Repository{{NameWithOwner: "octocat/slow"}},
			map[string]any{"plugin_languages_analysis_timeout_repositories": timeout})

		out, err := languages.IndepthPlugin.Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		if result := out.(*languages.IndepthResult); len(result.Analyzed) != 1 {
			t.Errorf("timeout %s: Analyzed = %v, Errors = %v; want octocat/slow analyzed", timeout, result.Analyzed, result.Errors)
		}
		if hasDeadline != wantDeadline {
			t.Errorf("timeout %s: clone context has deadline = %v, want %v", timeout, hasDeadline, wantDeadline)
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

	got, _, err := languages.Partial(ctx, &templates.PartialContext{Data: pc.Data, Inputs: pc.Inputs})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	// Go 750 B (62.5%), JavaScript 450 B (37.5%) of 1200 B; Go ranks first.
	for _, want := range []string{"750 B  62.5%", "450 B  37.5%", "estimation from 1.2 kB of code"} {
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

func (cloner *lockingCloner) Clone(_ context.Context, dst, _ string) (string, error) {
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
			"User":             `{"data":{"user":{"login":"octocat"}}}`,
			"UserRepositories": indepthRepositoriesFixture,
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
			card, _, err := languages.Partial(context.Background(), &templates.PartialContext{Data: pc.Data, Inputs: pc.Inputs})
			if err != nil {
				t.Fatalf("Partial: %v", err)
			}
			if !strings.Contains(card, "in 2 analyzed repositories") {
				t.Errorf("card does not count both analyzed repositories\n%s", card)
			}
		})
	}
}
