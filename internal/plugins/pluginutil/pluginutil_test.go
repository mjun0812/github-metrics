package pluginutil_test

import (
	"maps"
	"reflect"
	"testing"

	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/privacy"
)

func TestTruthy(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want bool
	}{
		{"bool-true", true, true},
		{"str-true", "true", true},
		{"str-TRUE-trim", "  TRUE  ", true},
		{"str-yes", "yes", true},
		{"str-no", "no", false},
		{"int-1", 1, true},
		{"int-0", 0, false},
		{"int64-1", int64(1), true},
		{"float-0.5", 0.5, true},
		{"unknown", []string{"x"}, false},
		{"nil", nil, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pluginutil.Truthy(tc.in); got != tc.want {
				t.Errorf("Truthy(%v) = %v, want %v", tc.in, got, tc.want)
			}
		})
	}
}

func TestReadInt(t *testing.T) {
	in := map[string]any{"a": 7, "b": int64(8), "c": 9.5, "d": "10", "e": "  11 ", "bad": "x", "obj": struct{}{}}
	for k, want := range map[string]int{"a": 7, "b": 8, "c": 9, "d": 10, "e": 11} {
		if got, ok := pluginutil.ReadInt(in, k); !ok || got != want {
			t.Errorf("ReadInt(%q) = (%d, %v), want (%d, true)", k, got, ok, want)
		}
	}
	if _, ok := pluginutil.ReadInt(in, "missing"); ok {
		t.Errorf("missing key should not parse")
	}
	if _, ok := pluginutil.ReadInt(in, "bad"); ok {
		t.Errorf("non-numeric string should not parse")
	}
	if _, ok := pluginutil.ReadInt(in, "obj"); ok {
		t.Errorf("struct should not parse")
	}
}

func TestReadBoolDefault(t *testing.T) {
	in := map[string]any{"a": true, "b": "no", "c": "garbage"}
	if got := pluginutil.ReadBoolDefault(in, "a", false); !got {
		t.Errorf("a")
	}
	if got := pluginutil.ReadBoolDefault(in, "b", true); got {
		t.Errorf("b should be false (explicit 'no')")
	}
	if got := pluginutil.ReadBoolDefault(in, "c", true); !got {
		t.Errorf("c should fall back to default when unparsable")
	}
	if got := pluginutil.ReadBoolDefault(in, "missing", true); !got {
		t.Errorf("missing should fall back to default")
	}
}

func TestReadCSV(t *testing.T) {
	in := map[string]any{
		"slice": []string{"a", " b ", ""},
		"any":   []any{"x", 1, 2.5, true},
		"str":   "p, q ,, r",
		"empty": "",
		"bad":   42,
	}
	got := pluginutil.ReadCSV(in, "slice")
	if !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("slice: got %v", got)
	}
	got = pluginutil.ReadCSV(in, "any")
	if !reflect.DeepEqual(got, []string{"x", "1", "2.5", "true"}) {
		t.Errorf("any: got %v", got)
	}
	got = pluginutil.ReadCSV(in, "str")
	if !reflect.DeepEqual(got, []string{"p", "q", "r"}) {
		t.Errorf("str: got %v", got)
	}
	if got := pluginutil.ReadCSV(in, "empty"); len(got) != 0 {
		t.Errorf("empty: got %v", got)
	}
	if got := pluginutil.ReadCSV(in, "missing"); got != nil {
		t.Errorf("missing: got %v", got)
	}
	if got := pluginutil.ReadCSV(in, "bad"); got != nil {
		t.Errorf("bad type: got %v", got)
	}
}

func TestLoginFromInputs(t *testing.T) {
	if got := pluginutil.LoginFromInputs(nil); got != "" {
		t.Errorf("nil map: got %q", got)
	}
	if got := pluginutil.LoginFromInputs(map[string]any{"user": "octocat"}); got != "octocat" {
		t.Errorf("user wins: got %q", got)
	}
	if got := pluginutil.LoginFromInputs(map[string]any{"user": "", "login": "octocat"}); got != "" {
		t.Errorf("login is not an input: got %q", got)
	}
}

func TestExtrasEnabled(t *testing.T) {
	if !pluginutil.ExtrasEnabled(nil, "k") {
		t.Errorf("nil map should enable")
	}
	if !pluginutil.ExtrasEnabled(map[string]any{}, "k") {
		t.Errorf("missing key should enable")
	}
	if pluginutil.ExtrasEnabled(map[string]any{"k": "no"}, "k") {
		t.Errorf("explicit no should disable")
	}
	if !pluginutil.ExtrasEnabled(map[string]any{"k": "yes"}, "k") {
		t.Errorf("explicit yes should enable")
	}
}

func TestNextPageFromLink(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want int
	}{
		{"empty", "", 0},
		{"next present", `<https://api.github.com/x?per_page=100&page=2>; rel="next", <https://api.github.com/x?per_page=100&page=9>; rel="last"`, 2},
		{"only last", `<https://api.github.com/x?per_page=100&page=9>; rel="last", <https://api.github.com/x?per_page=100&page=1>; rel="first"`, 0},
		{"per_page not mistaken for page", `<https://api.github.com/x?per_page=100>; rel="next"`, 0},
		{"next with fragment", `<https://api.github.com/x?page=3#frag>; rel="next"`, 3},
	}
	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := pluginutil.NextPageFromLink(tc.in); got != tc.want {
				t.Errorf("NextPageFromLink(%q) = %d, want %d", tc.in, got, tc.want)
			}
		})
	}
}

func TestReadRepoSet(t *testing.T) {
	cases := []struct {
		name string
		in   any
		want pluginutil.RepoSet
	}{
		{"absent", nil, pluginutil.RepoSet{}},
		{"comma-and-newline", " A, owner/B \r\nc\n\n", pluginutil.RepoSet{"a": {}, "owner/b": {}, "c": {}}},
		{"slice", []string{"X", " "}, pluginutil.RepoSet{"x": {}}},
		{"any-slice", []any{"Owner/Y"}, pluginutil.RepoSet{"owner/y": {}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := map[string]any{}
			if tc.in != nil {
				in["k"] = tc.in
			}
			if got := pluginutil.ReadRepoSet(in, "k"); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ReadRepoSet = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestRepoSet_Has(t *testing.T) {
	set := pluginutil.ReadRepoSet(map[string]any{"k": "alpha, owner/beta"}, "k")
	cases := []struct {
		repo string
		want bool
	}{
		{"someone/Alpha", true},
		{"OWNER/beta", true},
		{"other/beta", false},
		{"alpha", true},
		{"gamma", false},
	}
	for _, tc := range cases {
		if got := set.Has(tc.repo); got != tc.want {
			t.Errorf("Has(%q) = %v, want %v", tc.repo, got, tc.want)
		}
	}
	if pluginutil.RepoSet(nil).Has("any/repo") {
		t.Error("Has on an empty set = true, want false")
	}
}

func TestReadSkippedRepos(t *testing.T) {
	in := map[string]any{"k": "alpha", "repositories_skipped": "Owner/Beta\ngamma"}
	want := pluginutil.RepoSet{"alpha": {}, "owner/beta": {}, "gamma": {}}
	if got := pluginutil.ReadSkippedRepos(in, "k"); !reflect.DeepEqual(got, want) {
		t.Errorf("ReadSkippedRepos = %v, want %v", got, want)
	}
}

func TestReadIgnoredUsers(t *testing.T) {
	// Upstream's users_ignored default (source/plugins/base/metadata.yml).
	defaults := map[string]struct{}{
		"github-actions[bot]":     {},
		"dependabot[bot]":         {},
		"dependabot-preview[bot]": {},
		"actions-user":            {},
		"action@github.com":       {},
	}
	withOwn := map[string]struct{}{"me": {}}
	maps.Copy(withOwn, defaults)
	cases := []struct {
		name string
		in   map[string]any
		want map[string]struct{}
	}{
		{"absent uses defaults", map[string]any{}, defaults},
		{"own list adds to defaults", map[string]any{"k": "Me"}, withOwn},
		{
			"explicit replaces defaults",
			map[string]any{"k": "me", "users_ignored": "Bot@Example.com"},
			map[string]struct{}{"me": {}, "bot@example.com": {}},
		},
		{"explicit empty disables defaults", map[string]any{"users_ignored": ""}, map[string]struct{}{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pluginutil.ReadIgnoredUsers(tc.in, "k"); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ReadIgnoredUsers = %v, want %v", got, tc.want)
			}
		})
	}
}

// TestRepoSkipped asserts a private repository shown by its alias is
// skipped by its name, or the repository part of it, also after its ID
// comes in a later fetch.
func TestRepoSkipped(t *testing.T) {
	t.Parallel()
	private := privacy.New(privacy.Redact)
	alias := private.Name("acme/secret", "", true)
	private.Name("acme/secret", "42", true)
	for set, want := range map[string]bool{
		"acme/secret": true,
		"Secret":      true,
		"acme/other":  false,
		"":            false,
	} {
		skipped := pluginutil.ReadSkippedRepos(map[string]any{"plugin_x_skipped": set}, "plugin_x_skipped")
		if got := pluginutil.RepoSkipped(private, alias, skipped); got != want {
			t.Errorf("RepoSkipped(%q, skipped %q) = %v, want %v", alias, set, got, want)
		}
	}
	if !pluginutil.RepoSkipped(private, "acme/site", pluginutil.ReadSkippedRepos(map[string]any{"plugin_x_skipped": "site"}, "plugin_x_skipped")) {
		t.Error("public acme/site not skipped by name")
	}
}

func TestReadCommitsAuthoring(t *testing.T) {
	cases := []struct {
		name string
		in   map[string]any
		want []string
	}{
		{"absent is the login", map[string]any{"user": "Octocat"}, []string{"octocat"}},
		{"absent without login", map[string]any{}, []string{}},
		{"placeholder is the login", map[string]any{"user": "octocat", "commits_authoring": ".user.login"}, []string{"octocat"}},
		{
			"explicit list replaces the login",
			map[string]any{"user": "octocat", "commits_authoring": "Mona Lisa, mona@example.com"},
			[]string{"mona lisa", "mona@example.com"},
		},
		{
			"placeholder among others, duplicates dropped",
			map[string]any{"user": "octocat", "commits_authoring": "octocat, .user.login, Octo Cat"},
			[]string{"octocat", "octo cat"},
		},
		{"explicit empty matches nothing", map[string]any{"user": "octocat", "commits_authoring": ""}, []string{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := pluginutil.ReadCommitsAuthoring(tc.in); !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ReadCommitsAuthoring = %#v, want %#v", got, tc.want)
			}
		})
	}
}
