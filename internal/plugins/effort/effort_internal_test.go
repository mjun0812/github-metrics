package effort

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/sourcecode"
)

// fixtureRepo makes a git repository in a temporary directory whose
// head commit holds files, and returns its directory.
func fixtureRepo(t *testing.T, files map[string]string) string {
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

// goSource returns a Go file of lines code lines (its package clause
// and lines-1 declarations) and one comment line.
func goSource(lines int) string {
	var source strings.Builder
	source.WriteString("// Package fixture is generated for a test.\npackage fixture\n")
	for index := 1; index < lines; index++ {
		source.WriteString("var _ = 1\n")
	}
	return source.String()
}

// fixtureCloner clones the fixture repository its URL names, by the
// owner/name in it, and fails for any other.
func fixtureCloner(fixtures map[string]string) plugins.CloneFunc {
	return func(ctx context.Context, dst, url string) (string, error) {
		name := strings.TrimSuffix(strings.TrimPrefix(url, "https://github.com/"), ".git")
		source, ok := fixtures[name]
		if !ok {
			return "", errors.New("repository not found")
		}
		_, err := gogit.PlainCloneContext(ctx, dst, true, &gogit.CloneOptions{URL: source, Depth: 1})
		return dst, err
	}
}

func repository(name, visibility string) plugins.Repository {
	return plugins.Repository{NameWithOwner: name, Visibility: visibility}
}

func runPlugin(t *testing.T, inputs map[string]any, repos []plugins.Repository) *Result {
	t.Helper()
	data := plugins.NewData()
	data.Computed.RepositoryList = repos
	out, err := Plugin.Run(context.Background(), &plugins.PluginContext{Data: data, Inputs: inputs, Logger: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result, ok := out.(*Result)
	if !ok {
		t.Fatalf("Run returned %T, want *Result", out)
	}
	return result
}

// TestRunRollsUpByOwner asserts each repository is counted and
// estimated, the private one counted without its name, the skipped one
// left out, the failing one reported, and the estimates rolled up by
// owner and in total.
func TestRunRollsUpByOwner(t *testing.T) {
	t.Parallel()
	fixtures := map[string]string{
		"acme/big":     fixtureRepo(t, map[string]string{"a.go": goSource(300), "b/c.go": goSource(200)}),
		"acme/small":   fixtureRepo(t, map[string]string{"main.go": goSource(40)}),
		"acme/secret":  fixtureRepo(t, map[string]string{"main.go": goSource(100)}),
		"octocat/tool": fixtureRepo(t, map[string]string{"tool.py": "# tool\nprint(1)\nprint(2)\n", "README.md": "# Tool\n"}),
		"octocat/skip": fixtureRepo(t, map[string]string{"main.go": goSource(10)}),
	}
	result := runPlugin(t, map[string]any{
		"plugin_effort":         true,
		"plugin_effort_skipped": "octocat/skip",
		ClonerKey:               fixtureCloner(fixtures),
	}, []plugins.Repository{
		repository("acme/small", "public"),
		repository("acme/big", "public"),
		repository("acme/secret", "private"),
		repository("octocat/tool", "public"),
		repository("octocat/skip", "public"),
		repository("acme/broken", "public"),
	})

	names := make([]string, 0, len(result.Repositories))
	for _, repo := range result.Repositories {
		names = append(names, repo.Name)
	}
	if want := []string{"acme/big", "acme/small", "octocat/tool"}; !slices.Equal(names, want) {
		t.Errorf("repositories = %v, want %v (most code first, private hidden)", names, want)
	}
	if got := result.Repositories[0].Lines; got.Files != 2 || got.Code != 500 || got.Comment != 2 {
		t.Errorf("acme/big lines = %+v, want 2 files, 500 code and 2 comment lines", got)
	}
	if got := result.Repositories[2].Languages; len(got) != 1 || got["Python"].Code != 2 {
		t.Errorf("octocat/tool languages = %+v, want Python alone, README left out", got)
	}
	if len(result.Errors) != 1 || !strings.Contains(result.Errors[0], "acme/broken") {
		t.Errorf("errors = %v, want acme/broken's clone failure", result.Errors)
	}

	cfg, err := readSettings(map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	var acme GroupEstimate
	for _, code := range []int64{500, 40, 100} {
		acme.add(sourcecode.Lines{Code: code}, cfg.estimate(code))
	}
	if len(result.Owners) != 2 || result.Owners[0].Name != "acme" || result.Owners[1].Name != "octocat" {
		t.Fatalf("owners = %+v, want acme then octocat", result.Owners)
	}
	got := result.Owners[0]
	if got.Repositories != 3 || got.Lines.Code != 640 {
		t.Errorf("acme = %d repositories, %d code lines, want 3 and 640", got.Repositories, got.Lines.Code)
	}
	assertClose(t, "acme COCOMO effort", got.COCOMO.EffortMonths, acme.COCOMO.EffortMonths)
	assertClose(t, "acme SEER effort", got.SEER.EffortMonths, acme.SEER.EffortMonths)
	assertClose(t, "acme COCOMO schedule", got.COCOMO.ScheduleMonths, cfg.estimate(500).COCOMO.ScheduleMonths)
	assertClose(t, "acme cost", got.COCOMO.Cost, acme.COCOMO.Cost)

	if result.Total.Repositories != 4 || result.Total.Lines.Code != 642 {
		t.Errorf("total = %d repositories, %d code lines, want 4 and 642", result.Total.Repositories, result.Total.Lines.Code)
	}
	assertClose(t, "total COCOMO effort", result.Total.COCOMO.EffortMonths,
		acme.COCOMO.EffortMonths+cfg.estimate(2).COCOMO.EffortMonths)
	if !result.Costs || result.Currency != "$" {
		t.Errorf("costs = %v %q, want on in $", result.Costs, result.Currency)
	}
	if want := []string{ModelCOCOMO, ModelSEER, ModelBasic}; !slices.Equal(result.Models, want) {
		t.Errorf("models = %v, want %v", result.Models, want)
	}
}

// TestRunModelsAndSalary asserts plugin_effort_models limits the
// estimates and a salary of 0 leaves the costs out.
func TestRunModelsAndSalary(t *testing.T) {
	t.Parallel()
	fixtures := map[string]string{"acme/one": fixtureRepo(t, map[string]string{"main.go": goSource(20)})}
	result := runPlugin(t, map[string]any{
		"plugin_effort":                          "yes",
		"plugin_effort_models":                   "seer",
		"plugin_effort_annual_salary":            0,
		"plugin_effort_seer_technology_constant": "2000",
		ClonerKey:                                fixtureCloner(fixtures),
	}, []plugins.Repository{repository("acme/one", "public")})
	if result.Total.COCOMO != nil || result.Total.SEER == nil {
		t.Fatalf("estimates = %+v, want SEER-SEM alone", result.Total.Estimates)
	}
	if result.Costs || result.Total.SEER.Cost != 0 {
		t.Errorf("costs = %v, %v, want none", result.Costs, result.Total.SEER.Cost)
	}
	want := seer{cte: 2000, complexity: 15}.estimate(20, pricing{})
	assertClose(t, "effort", result.Total.SEER.EffortMonths, want.EffortMonths)
}

// TestRunSkipped asserts the disabled plugin and the extras gate skip,
// and that a bad input fails the plugin.
func TestRunSkipped(t *testing.T) {
	t.Parallel()
	if result := runPlugin(t, map[string]any{}, nil); !result.Skipped || result.SkippedReason != plugins.SkipReasonDisabled {
		t.Errorf("disabled: %+v, want skipped", result)
	}
	gated := runPlugin(t, map[string]any{"plugin_effort": true, "extras.metrics.run.git": false}, nil)
	if !gated.Skipped {
		t.Errorf("without git: %+v, want skipped", gated)
	}
	for _, inputs := range []map[string]any{
		{"plugin_effort": true, "plugin_effort_models": "cocomo, wideband"},
		{"plugin_effort": true, "plugin_effort_cocomo_scale_factors": "prec=amazing"},
	} {
		_, err := Plugin.Run(context.Background(), &plugins.PluginContext{Data: plugins.NewData(), Inputs: inputs})
		if err == nil {
			t.Errorf("Run(%v): want an error", inputs)
		}
	}
}

// TestRunNoRepositories asserts an account without repositories gets
// an empty, not skipped, result.
func TestRunNoRepositories(t *testing.T) {
	t.Parallel()
	result := runPlugin(t, map[string]any{"plugin_effort": true}, nil)
	if result.Skipped || result.Total.Repositories != 0 || len(result.Owners) != 0 {
		t.Errorf("result = %+v, want an empty estimate", result)
	}
}

// TestRunHidesPrivateContributed asserts that, with private names
// hidden, a private repository on another account that the user
// contributed to rolls up under PrivateOwner instead of its owner, and
// a private repository that fails is reported without its name.
func TestRunHidesPrivateContributed(t *testing.T) {
	t.Parallel()
	fixtures := map[string]string{
		"octocat/tool":    fixtureRepo(t, map[string]string{"main.go": goSource(20)}),
		"secret-org/core": fixtureRepo(t, map[string]string{"main.go": goSource(30)}),
		"public-org/lib":  fixtureRepo(t, map[string]string{"main.go": goSource(10)}),
	}
	mock := dataprovidertest.NewCountingMock()
	mock.ProfileFn = func(context.Context) (*plugins.Profile, error) {
		return &plugins.Profile{Kind: plugins.ProfileKindUser, User: &plugins.User{Login: "octocat"}}, nil
	}
	mock.RepositoriesFn = func(context.Context) ([]plugins.Repository, error) {
		return []plugins.Repository{repository("octocat/tool", "public"), repository("octocat/hush", "private")}, nil
	}
	mock.ContributedRepositoriesFn = func(context.Context, int) ([]plugins.Repository, error) {
		return []plugins.Repository{repository("secret-org/core", "private"), repository("public-org/lib", "public")}, nil
	}
	data := plugins.NewData()
	out, err := Plugin.Run(context.Background(), &plugins.PluginContext{
		Data: data, Provider: mock, Logger: slog.New(slog.DiscardHandler),
		Inputs: map[string]any{
			"plugin_effort":                          true,
			"plugin_effort_contributed_repositories": true,
			ClonerKey:                                fixtureCloner(fixtures),
		},
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result, ok := out.(*Result)
	if !ok {
		t.Fatalf("Run returned %T, want *Result", out)
	}
	owners := make([]string, 0, len(result.Owners))
	for _, owner := range result.Owners {
		owners = append(owners, owner.Name)
	}
	if want := []string{PrivateOwner, "octocat", "public-org"}; !slices.Equal(owners, want) {
		t.Errorf("owners = %v, want %v", owners, want)
	}
	if len(result.Errors) != 1 || strings.Contains(result.Errors[0], "hush") ||
		!strings.HasPrefix(result.Errors[0], plugins.PrivateRepoLabel+": ") {
		t.Errorf("errors = %q, want octocat/hush's failure without its name", result.Errors)
	}
}

// TestRunSubsets asserts plugin_effort_counted_code picks the files counted,
// and that an unknown subset is an error.
func TestRunSubsets(t *testing.T) {
	t.Parallel()
	fixtures := map[string]string{
		"acme/app": fixtureRepo(t, map[string]string{
			"main.go":    goSource(10),
			"index.html": "<p>\nhi\n</p>\n",
			"Makefile":   "all:\n\tgo build\n",
			"data.json":  "{\n  \"a\": 1\n}\n",
		}),
	}
	repos := []plugins.Repository{repository("acme/app", "public")}
	for _, tc := range []struct {
		inputs map[string]any
		want   []string
	}{
		{map[string]any{}, []string{"Go", "HTML", "Makefile"}},
		{map[string]any{"plugin_effort_counted_code": "logic"}, []string{"Go"}},
		{map[string]any{"plugin_effort_counted_code": " Build , markup"}, []string{"HTML", "Makefile"}},
	} {
		inputs := map[string]any{"plugin_effort": true, ClonerKey: fixtureCloner(fixtures)}
		for key, value := range tc.inputs {
			inputs[key] = value
		}
		result := runPlugin(t, inputs, repos)
		langs := slices.Sorted(maps.Keys(result.Repositories[0].Languages))
		if !slices.Equal(langs, tc.want) {
			t.Errorf("inputs %v: languages = %v, want %v", tc.inputs, langs, tc.want)
		}
	}
	cfg, err := readSettings(map[string]any{"plugin_effort_counted_code": "build, logic, build"})
	if err != nil || !slices.Equal(cfg.subsets, []string{SubsetLogic, SubsetBuild}) {
		t.Errorf("subsets = %v, %v, want logic and build once each, in order", cfg.subsets, err)
	}
	if _, err := readSettings(map[string]any{"plugin_effort_counted_code": "logic, data"}); err == nil {
		t.Error("an unknown subset: want an error")
	}
}

// TestRunPartialHidden asserts a repository whose count reaches its
// timeout, or the overall one, is named in Partial, or counted in
// PartialHidden when its name is hidden.
func TestRunPartialHidden(t *testing.T) {
	t.Parallel()
	fixtures := map[string]string{
		"acme/open":   fixtureRepo(t, map[string]string{"main.go": goSource(10)}),
		"acme/hidden": fixtureRepo(t, map[string]string{"main.go": goSource(10)}),
	}
	clone := fixtureCloner(fixtures)
	// slowClone clones, then waits out the timeout, so the count starts
	// past its deadline.
	slowClone := plugins.CloneFunc(func(ctx context.Context, dst, url string) (string, error) {
		dir, err := clone(context.Background(), dst, url)
		waitDone(ctx)
		return dir, err
	})
	for name, timeouts := range map[string]map[string]any{
		"repository": {"plugin_effort_analysis_timeout_repositories": 50 * time.Millisecond},
		"overall":    {"plugin_effort_analysis_timeout_repositories": 0, "plugin_effort_analysis_timeout": time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			inputs := map[string]any{"plugin_effort": true, ClonerKey: slowClone}
			maps.Copy(inputs, timeouts)
			result := runPlugin(t, inputs, []plugins.Repository{repository("acme/open", "public"), repository("acme/hidden", "private")})
			if !slices.Equal(result.Partial, []string{"acme/open"}) || result.PartialHidden != 1 {
				t.Errorf("partial = %v, hidden %d, want acme/open and 1 hidden", result.Partial, result.PartialHidden)
			}
			if result.Total.Repositories != 2 {
				t.Errorf("counted = %d, want both repositories, partially", result.Total.Repositories)
			}
		})
	}
}

// waitDone waits until ctx is done, or 10 seconds should it never be.
func waitDone(ctx context.Context) {
	select {
	case <-ctx.Done():
	case <-time.After(10 * time.Second):
	}
}

// TestRunOverallTimeoutStopsClones asserts the overall timeout ends a
// stalled clone, even with the repository timeout disabled: the started
// repositories fail, and the rest are reported as not counted.
func TestRunOverallTimeoutStopsClones(t *testing.T) {
	t.Parallel()
	stalled := plugins.CloneFunc(func(ctx context.Context, _, _ string) (string, error) {
		waitDone(ctx)
		return "", cmp.Or(ctx.Err(), errors.New("the overall timeout did not stop the clone"))
	})
	repos := make([]plugins.Repository, concurrency+2)
	for i := range repos {
		repos[i] = repository(fmt.Sprintf("acme/r%d", i), "public")
	}
	result := runPlugin(t, map[string]any{
		"plugin_effort":                               true,
		"plugin_effort_analysis_timeout":              time.Second,
		"plugin_effort_analysis_timeout_repositories": 0,
		ClonerKey: stalled,
	}, repos)
	if !slices.Contains(result.Errors, "acme/r0: clone: context deadline exceeded") {
		t.Errorf("errors = %q, want the stalled clone stopped", result.Errors)
	}
	want := fmt.Sprintf("2 of %d repositories not counted: analysis timeout (1s) reached", len(repos))
	if !slices.Contains(result.Errors, want) {
		t.Errorf("errors = %q, want %q", result.Errors, want)
	}
}
