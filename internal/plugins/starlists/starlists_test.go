package starlists_test

import (
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/starlists"
	"github.com/mjun0812/github-metrics/internal/render/fontmetrics"
	"github.com/mjun0812/github-metrics/internal/templates"
)

var updateGolden = flag.Bool("update", false, "update golden files in tests/golden/...")

type fakeNavigator struct {
	lists []starlists.Starlist
	repos map[string][]starlists.ListedRepository
	err   error
	rErr  error
}

func (f *fakeNavigator) FetchLists(_ context.Context, _ string) ([]starlists.Starlist, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]starlists.Starlist, len(f.lists))
	copy(out, f.lists)
	return out, nil
}

func (f *fakeNavigator) FetchRepos(_ context.Context, listURL string) ([]starlists.ListedRepository, error) {
	if f.rErr != nil {
		return nil, f.rErr
	}
	r, ok := f.repos[listURL]
	if !ok {
		return nil, errors.New("fakeNavigator: no repos for " + listURL)
	}
	return r, nil
}

func newPC(_ *testing.T, nav starlists.Navigator, inputs map[string]any) *plugins.PluginContext {
	data := plugins.NewData()
	pc := &plugins.PluginContext{
		Inputs: map[string]any{
			"user":             "octocat",
			"plugin_starlists": true,
		},
		Data: data,
	}
	if nav != nil {
		pc.Inputs[starlists.NavigatorKey] = nav
	}
	for k, v := range inputs {
		pc.Inputs[k] = v
	}
	return pc
}

// TestRun_Skipped_GraphQLUnavailable — when neither a fake Navigator
// nor a real GraphQL client are wired in, the plugin records a
// *RetryableError on Data.Errors and returns Skipped=true. This is
// the test harness's "no API dep" path; production always has GraphQL
// available because base/core plugins fail loudly without it.
func TestRun_Skipped_GraphQLUnavailable(t *testing.T) {
	t.Parallel()
	pc := newPC(t, nil, nil)
	out, err := starlists.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*starlists.Result)
	if !r.Skipped {
		t.Fatalf("Skipped = false, want true")
	}
	if r.SkippedReason != "graphql client not available" {
		t.Errorf("SkippedReason = %q", r.SkippedReason)
	}
	snapshot := pc.Data.SnapshotErrors()
	if len(snapshot) == 0 {
		t.Fatalf("expected *RetryableError on Data.Errors")
	}
	var re *xerrors.RetryableError
	if !errors.As(snapshot[0], &re) {
		t.Errorf("Data.Errors[0] type = %T, want *xerrors.RetryableError; err=%v", snapshot[0], snapshot[0])
	}
}

// TestRun_Skipped_PuppeteerDisabled skips even with a Navigator present.
func TestRun_Skipped_PuppeteerDisabled(t *testing.T) {
	t.Parallel()
	nav := &fakeNavigator{lists: []starlists.Starlist{{Name: "foo"}}}
	pc := newPC(t, nav, map[string]any{
		"extras.metrics.run.puppeteer.scrapping": false,
	})
	out, _ := starlists.Plugin.Run(context.Background(), pc)
	r := out.(*starlists.Result)
	if !r.Skipped {
		t.Fatalf("Skipped = false, want true")
	}
}

// TestRun_Languages — _languages=true counts each list's repositories
// by primary language, as upstream does, whoever owns them; a
// repository with no primary language is not counted.
func TestRun_Languages(t *testing.T) {
	t.Parallel()
	nav := &fakeNavigator{
		lists: []starlists.Starlist{
			{Name: "Backend", Count: 4, URL: "/stars/octocat/lists/backend"},
		},
		repos: map[string][]starlists.ListedRepository{
			"/stars/octocat/lists/backend": {
				{Name: "other/rust-svc", Language: "Rust", Color: "#dea584"},
				{Name: "octocat/go-svc", Language: "Go", Color: "#00ADD8"},
				{Name: "other/go-tool", Language: "Go", Color: "#00ADD8"},
				{Name: "other/docs"},
			},
		},
	}
	pc := newPC(t, nav, map[string]any{
		"plugin_starlists_languages": true,
	})
	out, _ := starlists.Plugin.Run(context.Background(), pc)
	r := out.(*starlists.Result)
	if len(r.List) != 1 {
		t.Fatalf("List len = %d, want 1", len(r.List))
	}
	want := []plugins.LanguageStat{
		{Name: "Go", Color: "#00ADD8", Size: 2, Count: 2, Value: 2.0 / 3},
		{Name: "Rust", Color: "#dea584", Size: 1, Count: 1, Value: 1.0 / 3},
	}
	if got := r.List[0].Languages; !slices.Equal(got, want) {
		t.Errorf("Languages = %+v, want %+v", got, want)
	}
}

// TestRun_LanguagesExcludePrivate — with repositories_private set to
// exclude, a list's private repositories are not counted in its
// languages; the other modes count them.
func TestRun_LanguagesExcludePrivate(t *testing.T) {
	t.Parallel()
	both := []plugins.LanguageStat{
		{Name: "Go", Color: "#00ADD8", Size: 1, Count: 1, Value: 0.5},
		{Name: "Rust", Color: "#dea584", Size: 1, Count: 1, Value: 0.5},
	}
	for _, tc := range []struct {
		mode string
		want []plugins.LanguageStat
	}{
		{"show", both},
		{"hide", both},
		{"exclude", []plugins.LanguageStat{{Name: "Go", Color: "#00ADD8", Size: 1, Count: 1, Value: 1}}},
	} {
		nav := &fakeNavigator{
			lists: []starlists.Starlist{{Name: "Backend", Count: 2, URL: "/stars/octocat/lists/backend"}},
			repos: map[string][]starlists.ListedRepository{
				"/stars/octocat/lists/backend": {
					{Name: "other/go-tool", Language: "Go", Color: "#00ADD8"},
					{Name: "octocat/secret", Language: "Rust", Color: "#dea584", IsPrivate: true},
				},
			},
		}
		pc := newPC(t, nav, map[string]any{"plugin_starlists_languages": true, "repositories_private": tc.mode})
		out, _ := starlists.Plugin.Run(context.Background(), pc)
		if got := out.(*starlists.Result).List[0].Languages; !slices.Equal(got, tc.want) {
			t.Errorf("repositories_private %s: Languages = %+v, want %+v", tc.mode, got, tc.want)
		}
	}
}

// TestRun_LimitRepositories — the per-list repositories slice is
// populated from the navigator and capped by
// plugin_starlists_limit_repositories. The input is fed as a STRING
// ("1"), the shape Action mode delivers.
func TestRun_LimitRepositories(t *testing.T) {
	t.Parallel()
	nav := &fakeNavigator{lists: []starlists.Starlist{{
		Name:  "AI",
		Count: 3,
		URL:   "/stars/octocat/lists/ai",
		Repositories: []starlists.Repository{
			{Name: "octocat/pub-a", Description: "first"},
			{Name: "octocat/pub-b", Description: "second"},
		},
	}}}

	// Cap = 1, unshuffled: expect the first repo only.
	pc := newPC(t, nav, map[string]any{
		"plugin_starlists_limit_repositories":   "1",
		"plugin_starlists_shuffle_repositories": false,
	})
	out, err := starlists.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got := out.(*starlists.Result).List
	if len(got) != 1 {
		t.Fatalf("List len = %d, want 1", len(got))
	}
	if len(got[0].Repositories) != 1 {
		t.Fatalf("Repositories len = %d, want 1 (capped by input)", len(got[0].Repositories))
	}
	if got[0].Repositories[0].Name != "octocat/pub-a" {
		t.Errorf("Repositories[0].Name = %q, want octocat/pub-a", got[0].Repositories[0].Name)
	}
	if got[0].Repositories[0].Description != "first" {
		t.Errorf("Repositories[0].Description = %q, want first", got[0].Repositories[0].Description)
	}

	// 0 lists none, as upstream's slice(0, 0).
	out0, err := starlists.Plugin.Run(context.Background(), newPC(t, nav, map[string]any{
		"plugin_starlists_limit_repositories": "0",
	}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if repos := out0.(*starlists.Result).List[0].Repositories; len(repos) != 0 {
		t.Errorf("limit 0: Repositories = %v, want none", repos)
	}
}

// TestRun_PrivateRepositories asserts a private repository in a list
// shows only when repositories_private is show, and that
// plugin_starlists_limit_repositories caps the repositories left after
// the private ones are dropped.
func TestRun_PrivateRepositories(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode string
		want []string
	}{
		{"", []string{"octocat/pub-a", "octocat/pub-b"}},
		{"exclude", []string{"octocat/pub-a", "octocat/pub-b"}},
		{"show", []string{"octocat/pub-a", "octocat/priv"}},
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			t.Parallel()
			nav := &fakeNavigator{lists: []starlists.Starlist{{
				Name:  "AI",
				Count: 3,
				URL:   "/stars/octocat/lists/ai",
				Repositories: []starlists.Repository{
					{Name: "octocat/pub-a", Description: "first"},
					{Name: "octocat/priv", Description: "secret", IsPrivate: true},
					{Name: "octocat/pub-b", Description: "second"},
				},
			}}}
			inputs := map[string]any{
				"plugin_starlists_limit_repositories":   "2",
				"plugin_starlists_shuffle_repositories": false,
			}
			if tc.mode != "" {
				inputs["repositories_private"] = tc.mode
			}
			out, err := starlists.Plugin.Run(context.Background(), newPC(t, nav, inputs))
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			repos := out.(*starlists.Result).List[0].Repositories
			got := make([]string, 0, len(repos))
			for _, repo := range repos {
				got = append(got, repo.Name)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("Repositories = %v, want %v", got, tc.want)
			}
		})
	}
}

// The GraphQL fetch sizes come from the inputs: plugin_starlists_limit
// lists, and plugin_starlists_limit_repositories per list, or a whole
// page of 100 to shuffle from.
func TestFetchSizes(t *testing.T) {
	t.Parallel()
	gql, err := githubapi.NewGraphQL(config.NewToken("MOCKED_TOKEN"), "http://mock.localhost/graphql", httpx.Options{DisableRetries: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		inputs              map[string]any
		lists, repositories int
	}{
		{map[string]any{"plugin_starlists_shuffle_repositories": false, "repositories_private": "show"}, 2, 2},
		{map[string]any{"plugin_starlists_limit": 30, "plugin_starlists_limit_repositories": 80, "plugin_starlists_shuffle_repositories": false, "repositories_private": "show"}, 30, 80},
		{map[string]any{"plugin_starlists_limit_repositories": 0, "plugin_starlists_shuffle_repositories": false, "repositories_private": "show"}, 2, 0},
		{map[string]any{"plugin_starlists_limit_repositories": 5, "repositories_private": "show"}, 2, 100},
		{map[string]any{"plugin_starlists_limit_repositories": 1, "plugin_starlists_shuffle_repositories": false}, 2, 100},
		{map[string]any{"plugin_starlists_limit_repositories": 1, "plugin_starlists_shuffle_repositories": false, "repositories_private": "exclude"}, 2, 100},
		{map[string]any{"plugin_starlists_limit_repositories": 0, "plugin_starlists_shuffle_repositories": false, "plugin_starlists_languages": true, "repositories_private": "show"}, 2, 100},
	} {
		pc := newPC(t, nil, tc.inputs)
		pc.GraphQL = gql
		lists, repositories := starlists.FetchSizes(pc)
		if lists != tc.lists || repositories != tc.repositories {
			t.Errorf("%v: fetch %d lists, %d repositories; want %d, %d", tc.inputs, lists, repositories, tc.lists, tc.repositories)
		}
	}
}

// TestRun_TimeoutWrapped — FetchLists error wraps as *RetryableError.
func TestRun_TimeoutWrapped(t *testing.T) {
	t.Parallel()
	nav := &fakeNavigator{err: errors.New("navigator: timeout")}
	pc := newPC(t, nav, nil)
	_, err := starlists.Plugin.Run(context.Background(), pc)
	if err == nil {
		t.Fatalf("expected error")
	}
	var re *xerrors.RetryableError
	if !errors.As(err, &re) {
		t.Fatalf("err type = %T, want *xerrors.RetryableError; err=%v", err, err)
	}
	if !strings.Contains(err.Error(), "starlists") {
		t.Errorf("err = %v, want starlists-prefixed", err)
	}
}

// TestPartial_Starlists_Golden — partial DOM shape matches golden.
func TestPartial_Starlists_Golden(t *testing.T) {
	r := &starlists.Result{
		List: []starlists.Starlist{
			{Name: "AI", Description: "ML tools", Count: 12},
			{Name: "Compilers", Description: "Codegen", Count: 8},
		},
	}
	data := plugins.NewData()
	data.SetPlugin(starlists.Name, r)
	pc := &templates.PartialContext{Data: data}
	got, _, err := starlists.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	gp := goldenPath(t, "classic", "m4", "starlists.svg")
	if *updateGolden {
		if werr := os.MkdirAll(filepath.Dir(gp), 0o755); werr != nil {
			t.Fatalf("MkdirAll: %v", werr)
		}
		if werr := os.WriteFile(gp, []byte(got), 0o644); werr != nil {
			t.Fatalf("WriteFile: %v", werr)
		}
		return
	}
	want, err := os.ReadFile(gp)
	if err != nil {
		t.Fatalf("ReadFile %s: %v (run with -update)", gp, err)
	}
	if string(want) != got {
		t.Fatalf("golden mismatch\nwant:\n%s\n\ngot:\n%s", string(want), got)
	}
}

// TestPartial_Starlists_Repositories asserts the per-repo card block:
// the `<div class="repositories">` wrapper plus name + description are
// rendered when repos exist, and the wrapper is absent when the slice
// is empty.
func TestPartial_Starlists_Repositories(t *testing.T) {
	t.Parallel()
	r := &starlists.Result{
		List: []starlists.Starlist{
			{
				Name:  "AI",
				Count: 2,
				Repositories: []starlists.Repository{
					{Name: "octocat/repo-a", Description: "handy tool"},
				},
			},
			{Name: "Empty", Count: 0}, // no repositories → no wrapper
		},
	}
	data := plugins.NewData()
	data.SetPlugin(starlists.Name, r)
	pc := &templates.PartialContext{Data: data}
	got, _, err := starlists.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	for _, marker := range []string{
		`class="repositories"`,
		`class="repository"`,
		`>octocat/repo-a</text>`,
		`>handy tool</text>`,
	} {
		if !strings.Contains(got, marker) {
			t.Errorf("partial missing marker %q in:\n%s", marker, got)
		}
	}
	// Exactly one wrapper — the empty starlist must not emit its own.
	if n := strings.Count(got, `class="repositories"`); n != 1 {
		t.Errorf("repositories wrapper count = %d, want 1 (empty list omits it)", n)
	}
}

// TestPartial_Starlists_NoDuplicateMaskID guards against the regression
// where multiple starlists with language bars all emitted the same
// `<mask id="languages-bar">`, which made every list inherit the first
// list's clip rectangle (invalid SVG, broken render).
func TestPartial_Starlists_NoDuplicateMaskID(t *testing.T) {
	t.Parallel()
	r := &starlists.Result{
		List: []starlists.Starlist{
			{
				Name:  "AI",
				Count: 2,
				Languages: []plugins.LanguageStat{
					{Name: "Go", Color: "#00ADD8", Size: 5000},
				},
			},
			{
				Name:  "Backend",
				Count: 2,
				Languages: []plugins.LanguageStat{
					{Name: "Rust", Color: "#dea584", Size: 3000},
				},
			},
		},
	}
	data := plugins.NewData()
	data.SetPlugin(starlists.Name, r)
	pc := &templates.PartialContext{Data: data}
	got, _, err := starlists.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	idRe := regexp.MustCompile(`<mask id="([^"]+)"`)
	matches := idRe.FindAllStringSubmatch(got, -1)
	seen := map[string]int{}
	for _, m := range matches {
		seen[m[1]]++
	}
	if len(seen) != 2 {
		t.Errorf("expected 2 distinct mask ids (one per starlist), got %d: %v\n%s", len(seen), seen, got)
	}
	for id, n := range seen {
		if n > 1 {
			t.Errorf("mask id %q appears %d times in single SVG (duplicate ids are invalid):\n%s", id, n, got)
		}
		if !strings.HasPrefix(id, "starlists-bar-") {
			t.Errorf("mask id %q should be prefixed with starlists-bar- to avoid colliding with languages plugin", id)
		}
	}
}

func goldenPath(t *testing.T, parts ...string) string {
	t.Helper()
	root := repoRoot(t)
	return filepath.Join(append([]string{root, "tests", "golden"}, parts...)...)
}

func repoRoot(t *testing.T) string {
	t.Helper()
	cwd, err := os.Getwd()
	if err != nil {
		t.Fatalf("Getwd: %v", err)
	}
	dir := cwd
	for i := 0; i < 8; i++ {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	t.Fatalf("could not find repo root from %s", cwd)
	return ""
}

// TestPartial_Starlists_CJKDescriptionWraps: a repository description
// mixing CJK and Latin must wrap so that, measuring each CJK character
// as a full 1em, no line exceeds the description column.
func TestPartial_Starlists_CJKDescriptionWraps(t *testing.T) {
	t.Parallel()
	const (
		size     = 11.0
		maxWidth = 400.0
	)
	desc := "Chrome 垂直标签栏快捷键 | Chrome 垂直分頁側邊欄快速鍵 | Chrome垂直タブサイドバーショートカット | Atajo para la barra lateral de pestañas"
	r := &starlists.Result{
		List: []starlists.Starlist{{
			Name:         "AI",
			Count:        1,
			Repositories: []starlists.Repository{{Name: "octocat/repo-a", Description: desc}},
		}},
	}
	data := plugins.NewData()
	data.SetPlugin(starlists.Name, r)
	got, _, err := starlists.Partial(context.Background(), &templates.PartialContext{Data: data})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	lines := 0
	for _, match := range regexp.MustCompile(`<text [^>]*>([^<]*)</text>`).FindAllStringSubmatch(got, -1) {
		if !strings.ContainsAny(match[1], "垂Atajo") {
			continue
		}
		lines++
		var latin strings.Builder
		wide := 0
		for _, c := range match[1] {
			if c > 0x2E80 {
				wide++
			} else {
				latin.WriteRune(c)
			}
		}
		if w := fontmetrics.Width(latin.String(), size) + float64(wide)*size; w > maxWidth {
			t.Errorf("line %q is about %.0f px, exceeds %.0f", match[1], w, maxWidth)
		}
	}
	if lines < 2 {
		t.Errorf("description rendered on %d line(s), want it wrapped", lines)
	}
}

// TestRun_ShuffleRepositories checks plugin_starlists_shuffle_repositories
// reorders each list's repositories with the plugin's shuffler, here one
// that reverses them, before the limit applies; it is on by default, as
// upstream, and the navigator's own list is left unchanged.
func TestRun_ShuffleRepositories(t *testing.T) {
	t.Parallel()
	reverse := func(count int, swap func(i, j int)) {
		for left, right := 0, count-1; left < right; left, right = left+1, right-1 {
			swap(left, right)
		}
	}
	repos := []starlists.Repository{{Name: "o/a"}, {Name: "o/b"}, {Name: "o/c"}}
	for name, tc := range map[string]struct {
		shuffle any
		want    []string
	}{
		"default": {shuffle: nil, want: []string{"o/c", "o/b"}},
		"on":      {shuffle: "true", want: []string{"o/c", "o/b"}},
		"off":     {shuffle: false, want: []string{"o/a", "o/b"}},
	} {
		nav := &fakeNavigator{lists: []starlists.Starlist{{Name: "L", Repositories: slices.Clone(repos)}}}
		inputs := map[string]any{"plugin_starlists_limit_repositories": 2}
		if tc.shuffle != nil {
			inputs["plugin_starlists_shuffle_repositories"] = tc.shuffle
		}
		out, err := starlists.NewPluginWithShuffle(reverse).Run(context.Background(), newPC(t, nav, inputs))
		if err != nil {
			t.Fatalf("%s: Run: %v", name, err)
		}
		result := out.(*starlists.Result).List[0].Repositories
		got := make([]string, 0, len(result))
		for _, repo := range result {
			got = append(got, repo.Name)
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: repositories = %v, want %v", name, got, tc.want)
		}
		if !slices.Equal(nav.lists[0].Repositories, repos) {
			t.Errorf("%s: navigator list changed to %v", name, nav.lists[0].Repositories)
		}
	}
}
