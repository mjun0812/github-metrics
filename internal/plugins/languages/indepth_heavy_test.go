//go:build heavy

package languages_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/languages"
	"github.com/mjun0812/github-metrics/internal/privacy"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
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

// fakeCloner implements the cloner interface by copying a prepared
// source directory into the destination. Tests use this to avoid
// hitting a real git server.
type fakeCloner struct {
	sources       map[string]string // URL -> source dir
	failURLs      map[string]error
	delay         time.Duration
	cloneCallback func(ctx context.Context, url string)

	mu sync.Mutex
	// tags records the URLs cloned with their tags.
	tags []string
}

func (f *fakeCloner) Clone(ctx context.Context, dst, url string, tags bool) (string, error) {
	if tags {
		f.mu.Lock()
		f.tags = append(f.tags, url)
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
// contributed repositories is reported in Errors while the owned
// repositories are still analyzed.
func TestIndepth_ContributedFailureReported(t *testing.T) {
	t.Parallel()
	src := makeRepo(t, filepath.Join(t.TempDir(), "src"), map[string]string{"main.go": "package main\n"})
	cln := &fakeCloner{sources: map[string]string{"https://github.com/octocat/alpha.git": src}}
	pc := newIndepthPC(t, cln, []plugins.Repository{{NameWithOwner: "octocat/alpha"}}, nil)
	gql := mocks.NewGraphQLMux(t)
	gql.OnBody("UserContributedRepositories", 200, `{"data":null,"errors":[{"message":"boom"}]}`)
	pc.GraphQL = mocks.NewPluginContext(t, mocks.WithGraphQL(gql)).GraphQL
	out, err := languages.IndepthPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*languages.IndepthResult)
	if !anyContains(r.Errors, "contributed repositories") {
		t.Errorf("Errors = %v, want the contributed listing failure", r.Errors)
	}
	if !slices.Equal(r.Analyzed, []string{"octocat/alpha"}) {
		t.Errorf("Analyzed = %v, want octocat/alpha", r.Analyzed)
	}
}

// TestIndepth_CommitsRangeAndPartial asserts Run limits a custom
// repository to its :commits range, cloning it with its tags, and that a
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
	// analysis only.
	run := func(t *testing.T, repos []plugins.Repository, inputs map[string]any) *languages.IndepthResult {
		t.Helper()
		out, err := languages.IndepthPlugin.Run(context.Background(), newIndepthPC(t, cln, repos, inputs))
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		return out.(*languages.IndepthResult)
	}

	// v1..HEAD~1 lists b.go's commit and, as its boundary, v1's.
	ranged := run(t, nil, map[string]any{"plugin_languages_indepth_custom": "octocat/ranged@master:v1..HEAD~1"})
	if got := ranged.Repositories["octocat/ranged"].Bytes["Go"]; got != 19 {
		t.Errorf("ranged Go bytes = %d, want 19 (errors %v)", got, ranged.Errors)
	}
	if want := []string{"https://github.com/octocat/ranged.git"}; !slices.Equal(cln.tags, want) {
		t.Errorf("cloned with tags = %v, want %v", cln.tags, want)
	}

	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	timed := run(t, []plugins.Repository{{NameWithOwner: "octocat/alpha"}}, map[string]any{
		"plugin_languages_analysis_timeout_repositories": "90s",
		// Each reading moves the clock a minute, so the timeout is
		// reached before the second commit.
		languages.IndepthClockKey: func() time.Time {
			now = now.Add(time.Minute)
			return now
		},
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
// repository's outcome (a failure at Warn with its stage and error),
// progress at Info while repositories remain, and a summary.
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
			"https://github.com/octocat/secret.git": errors.New(`Get "https://github.com/octocat/secret.git/info/refs": denied`),
		},
	}
	private := privacy.New(privacy.Redact)
	repos := []plugins.Repository{
		{NameWithOwner: "octocat/a"},
		{NameWithOwner: "octocat/bad"},
		{NameWithOwner: "octocat/b"},
		plugins.Repository{NameWithOwner: "octocat/secret", Visibility: "private", DatabaseID: "9"}.Redact(private),
	}
	pc := newIndepthPC(t, cln, repos, nil)
	pc.Data.SetPrivateRepos(private)
	var buf bytes.Buffer
	pc.Logger = private.Logger(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))

	out, err := languages.IndepthPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result := out.(*languages.IndepthResult); !strings.Contains(private.Text(strings.Join(result.Errors, "\n")), "(private 9): clone: Get \"https://github.com/(private 9)/info/refs\": denied") {
		t.Errorf("Errors = %q, want the private repository's clone failure without its name", result.Errors)
	}
	logs := buf.String()
	for _, rec := range [][]string{
		{"level=INFO", "analyzing repositories", "repositories=4", "concurrency=", "timeout_total="},
		{"level=DEBUG", "repository analyzed", "repository=octocat/a", "elapsed="},
		{"level=DEBUG", "repository analyzed", "repository=octocat/b", "elapsed="},
		{"level=WARN", "repository failed", "repository=octocat/bad", "stage=clone", "elapsed=", "disk full"},
		{"level=WARN", "repository failed", `repository="(private 9)"`, "stage=clone", "elapsed=", "https://github.com/(private 9)/info/refs", "denied"},
		{"level=INFO", "languages.indepth: finished", "analyzed=2", "failed=2", "not_started=0", "elapsed="},
	} {
		if !hasRecord(logs, rec...) {
			t.Errorf("no record with %q:\n%s", rec, logs)
		}
	}
	if strings.Contains(logs, "octocat/secret") {
		t.Errorf("logs name the private repository:\n%s", logs)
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

// TestIndepth_ForJSONHidesPrivateRepositories asserts a private
// repository, which the provider names by its alias, is cloned from the
// URL the provider recorded, and that the JSON output leaves its
// entries in repositories, analyzed and errors out under omit, while
// the totals keep counting it.
func TestIndepth_ForJSONHidesPrivateRepositories(t *testing.T) {
	t.Parallel()
	base := t.TempDir()
	src := makeRepo(t, filepath.Join(base, "src"), map[string]string{"main.go": "package main\n"})
	cln := &fakeCloner{
		sources: map[string]string{
			"https://github.com/octocat/public.git": src,
			"https://github.com/octocat/secret.git": src,
		},
		failURLs: map[string]error{"https://github.com/octocat/hidden.git": errors.New("octocat/hidden: denied")},
	}
	private := privacy.New(privacy.Omit)
	repos := []plugins.Repository{
		{NameWithOwner: "octocat/public", Visibility: "public", DatabaseID: "1"},
		plugins.Repository{NameWithOwner: "octocat/secret", URL: "https://github.com/octocat/secret", Visibility: "private", DatabaseID: "42"}.Redact(private),
		plugins.Repository{NameWithOwner: "octocat/hidden", URL: "https://github.com/octocat/hidden", Visibility: "private", DatabaseID: "43"}.Redact(private),
	}
	pc := newIndepthPC(t, cln, repos, nil)
	pc.Data.SetPrivateRepos(private)
	out, err := languages.IndepthPlugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := out.(*languages.IndepthResult)
	if want := []string{"(private 42)", "octocat/public"}; !slices.Equal(result.Analyzed, want) {
		t.Errorf("Analyzed = %q, want %q", result.Analyzed, want)
	}
	if len(result.Errors) != 1 || !strings.HasPrefix(result.Errors[0], "(private 43): ") {
		t.Errorf("Errors = %q, want one under (private 43)", result.Errors)
	}
	if got := private.Text(strings.Join(result.Errors, "\n")); strings.Contains(got, "octocat/hidden") {
		t.Errorf("redacted Errors name the repository: %q", got)
	}

	omitted := result.ForJSON(privacy.Omit).(*languages.IndepthResult)
	if want := []string{"octocat/public"}; !slices.Equal(omitted.Analyzed, want) || len(omitted.Repositories) != 1 {
		t.Errorf("omit: Analyzed = %q, Repositories = %v; want only octocat/public", omitted.Analyzed, omitted.Repositories)
	}
	if len(omitted.Errors) != 0 {
		t.Errorf("omit: Errors = %q, want none", omitted.Errors)
	}
	if omitted.Total.Bytes["Go"] != result.Total.Bytes["Go"] {
		t.Errorf("omit: Total changed: %v, want %v", omitted.Total, result.Total)
	}
	if redacted := result.ForJSON(privacy.Redact); redacted != result {
		t.Errorf("redact: ForJSON = %+v, want the result", redacted)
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
// be removed is logged at Warn under the repository's name.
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
	if !hasRecord(buf.String(), "level=WARN", "temporary clone not removed", "repository=octocat/a", "dir="+filepath.Dir(cln.locked[0]), "permission denied") {
		t.Errorf("no Warn record for the temporary clone:\n%s", buf.String())
	}
}
