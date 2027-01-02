package pluginutil_test

import (
	"maps"
	"math"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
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
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1), 1e19, -1e19} {
		if got, ok := pluginutil.ReadInt(map[string]any{"f": f}, "f"); ok {
			t.Errorf("ReadInt(%v) = (%d, true), want no parse", f, got)
		}
	}
}

// ReadBoolDefault falls back to the metadata.yml default
// (plugin_habits_facts: yes) when the input is missing or unparsable.
func TestReadBoolDefault(t *testing.T) {
	const key = "plugin_habits_facts"
	for _, tc := range []struct {
		in   map[string]any
		want bool
	}{
		{map[string]any{key: false}, false},
		{map[string]any{key: "no"}, false},
		{map[string]any{key: "Off"}, false},
		{map[string]any{key: 0}, false},
		{map[string]any{key: "garbage"}, true},
		{map[string]any{}, true},
	} {
		if got := pluginutil.ReadBoolDefault(tc.in, key); got != tc.want {
			t.Errorf("ReadBoolDefault(%v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	// dryrun defaults to no, so these are read, not defaulted.
	for _, v := range []any{"ON", "yes", 1, 2.5} {
		if !pluginutil.ReadBoolDefault(map[string]any{"dryrun": v}, "dryrun") {
			t.Errorf("ReadBoolDefault(dryrun=%#v) = false, want true", v)
		}
	}
}

// ReadIntDefault falls back to the metadata.yml default
// (plugin_people_size: 28) when the input is missing or unparsable.
func TestReadIntDefault(t *testing.T) {
	const key = "plugin_people_size"
	for _, tc := range []struct {
		in   map[string]any
		want int
	}{
		{map[string]any{key: "40"}, 40},
		{map[string]any{key: "abc"}, 28},
		{map[string]any{key: math.Inf(1)}, 28},
		{map[string]any{key: math.NaN()}, 28},
		{map[string]any{}, 28},
	} {
		if got := pluginutil.ReadIntDefault(tc.in, key); got != tc.want {
			t.Errorf("ReadIntDefault(%v) = %d, want %d", tc.in, got, tc.want)
		}
	}
}

// ReadStringDefault falls back to the metadata.yml default
// (plugin_topics_sort: stars) when the input is missing, nil or empty.
func TestReadStringDefault(t *testing.T) {
	const key = "plugin_topics_sort"
	for _, tc := range []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{key: "name"}, "name"},
		{map[string]any{key: 3}, "3"},
		{map[string]any{key: ""}, "stars"},
		{map[string]any{key: "  "}, "stars"},
		{map[string]any{key: nil}, "stars"},
		{map[string]any{}, "stars"},
	} {
		if got := pluginutil.ReadStringDefault(tc.in, key); got != tc.want {
			t.Errorf("ReadStringDefault(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// ReadDurationDefault falls back to the metadata.yml default
// (retries_delay: 300 seconds) when the input is unset or not a
// duration. Reading it as a plain integer with Sscanf took "5m" as 5
// seconds.
func TestReadDurationDefault(t *testing.T) {
	const key = "retries_delay"
	for _, tc := range []struct {
		in   any
		want time.Duration
	}{
		{"30", 30 * time.Second},
		{120, 2 * time.Minute},
		{"5m", 5 * time.Minute},
		{"soon", 300 * time.Second},
		{"5 minutes", 300 * time.Second},
	} {
		if got := pluginutil.ReadDurationDefault(map[string]any{key: tc.in}, key); got != tc.want {
			t.Errorf("ReadDurationDefault(%#v) = %v, want %v", tc.in, got, tc.want)
		}
	}
	if got := pluginutil.ReadDurationDefault(map[string]any{}, key); got != 300*time.Second {
		t.Errorf("unset: got %v, want the metadata default 300s", got)
	}
}

// The Default helpers read the embedded metadata.yml defaults.
func TestDefaults(t *testing.T) {
	if got := pluginutil.DefaultString("template"); got != "classic" {
		t.Errorf("DefaultString(template) = %q, want classic", got)
	}
	if got := pluginutil.DefaultInt("plugin_people_size"); got != 28 {
		t.Errorf("DefaultInt(plugin_people_size) = %d, want 28", got)
	}
	if !pluginutil.DefaultBool("notice_releases") || pluginutil.DefaultBool("dryrun") {
		t.Error("DefaultBool: notice_releases should be true, dryrun false")
	}
	if got := pluginutil.DefaultCSV("plugin_languages_categories"); !reflect.DeepEqual(got, []string{"markup", "programming"}) {
		t.Errorf("DefaultCSV(plugin_languages_categories) = %v", got)
	}
	if got := pluginutil.DefaultDuration("plugin_languages_analysis_timeout_repositories"); got != 7*time.Minute+30*time.Second {
		t.Errorf("DefaultDuration = %v, want 7m30s", got)
	}
	if got := pluginutil.DefaultString("plugin_x_undeclared"); got != "" {
		t.Errorf("undeclared: %q, want empty", got)
	}
}

// TestReadCSV checks every input shape, and that a declared input
// splits by its format while an undeclared one splits on commas.
func TestReadCSV(t *testing.T) {
	in := map[string]any{
		"slice":       []string{"a", " b ", ""},
		"any":         []any{"x", 1, 2.5, true},
		"str":         "p, q ,, r",
		"empty":       "",
		"number":      42,
		"debug_flags": "--cakeday  --error",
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
	if got := pluginutil.ReadCSV(in, "number"); !reflect.DeepEqual(got, []string{"42"}) {
		t.Errorf("number: got %v", got)
	}
	if got := pluginutil.ReadCSV(in, "debug_flags"); !reflect.DeepEqual(got, []string{"--cakeday", "--error"}) {
		t.Errorf("space-separated debug_flags: got %v", got)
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
		{"comma", " A, owner/B ,c,, ", pluginutil.RepoSet{"a": {}, "owner/b": {}, "c": {}}},
		{"slice", []string{"X", " "}, pluginutil.RepoSet{"x": {}}},
		{"any-slice", []any{"Owner/Y"}, pluginutil.RepoSet{"owner/y": {}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			in := map[string]any{}
			if tc.in != nil {
				in["repositories_skipped"] = tc.in
			}
			if got := pluginutil.ReadRepoSet(in, "repositories_skipped"); !reflect.DeepEqual(got, tc.want) {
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
	in := map[string]any{"k": "alpha", "repositories_skipped": "Owner/Beta, gamma"}
	want := pluginutil.RepoSet{"alpha": {}, "owner/beta": {}, "gamma": {}}
	if got := pluginutil.ReadSkippedRepos(in, "k").RepoSet; !reflect.DeepEqual(got, want) {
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

func TestReadPrivateMode(t *testing.T) {
	cases := []struct {
		name    string
		in      map[string]any
		want    pluginutil.PrivateMode
		wantErr bool
	}{
		{"absent", map[string]any{}, pluginutil.PrivateHide, false},
		{"empty", map[string]any{"repositories_private": ""}, pluginutil.PrivateHide, false},
		{"show", map[string]any{"repositories_private": "show"}, pluginutil.PrivateShow, false},
		{"upper-case hide", map[string]any{"repositories_private": "HIDE"}, pluginutil.PrivateHide, false},
		{"padded exclude", map[string]any{"repositories_private": " exclude "}, pluginutil.PrivateExclude, false},
		{"unknown", map[string]any{"repositories_private": "bogus"}, "", true},
		{"not a string", map[string]any{"repositories_private": true}, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := pluginutil.ReadPrivateMode(tc.in)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ReadPrivateMode = %q, want an error", got)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("ReadPrivateMode = (%q, %v), want (%q, nil)", got, err, tc.want)
			}
		})
	}
}

func TestHidePrivate(t *testing.T) {
	for value, want := range map[string]bool{"": true, "show": false, "Show": false, "hide": true, "exclude": true, "bogus": true} {
		if got := pluginutil.HidePrivate(map[string]any{"repositories_private": value}); got != want {
			t.Errorf("HidePrivate(%q) = %v, want %v", value, got, want)
		}
	}
	if !pluginutil.HidePrivate(map[string]any{}) {
		t.Error("HidePrivate without repositories_private = false, want true")
	}
}

// SkippedBy lists every input inheriting repositories_skipped whose list
// names the repository, by handle or by bare name, and the global list
// counts for all of them.
func TestSkippedBy(t *testing.T) {
	t.Parallel()
	in := map[string]any{
		"plugin_languages_skipped": "secret",
		"plugin_traffic_skipped":   "octocat/secret, octocat/other",
		"plugin_habits_skipped":    "other",
	}
	if got, want := pluginutil.SkippedBy(in, "octocat/secret"), []string{"plugin_languages_skipped", "plugin_traffic_skipped"}; !slices.Equal(got, want) {
		t.Errorf("SkippedBy = %v, want %v", got, want)
	}
	all := pluginutil.SkippedBy(map[string]any{"repositories_skipped": "octocat/secret"}, "octocat/secret")
	if !slices.Contains(all, "plugin_activity_skipped") || !slices.Contains(all, "plugin_notable_skipped") || slices.Contains(all, "repositories_skipped") {
		t.Errorf("SkippedBy with repositories_skipped = %v, want every input inheriting it", all)
	}
}

// A hidden repository is skipped by the inputs the provider recorded,
// since its name is gone; a named one by its name.
func TestSkippedReposHidden(t *testing.T) {
	t.Parallel()
	skipped := pluginutil.ReadSkippedRepos(map[string]any{"plugin_traffic_skipped": "octocat/named"}, "plugin_traffic_skipped")
	hidden := &plugins.HiddenRepository{ID: "1", SkippedBy: []string{"plugin_traffic_skipped"}}
	other := &plugins.HiddenRepository{ID: "2", SkippedBy: []string{"plugin_languages_skipped"}}
	for _, tc := range []struct {
		repo plugins.Repository
		want bool
	}{
		{plugins.Repository{NameWithOwner: "octocat/named"}, true},
		{plugins.Repository{NameWithOwner: "octocat/kept"}, false},
		{plugins.Repository{Hidden: hidden}, true},
		{plugins.Repository{Hidden: other}, false},
	} {
		if got := skipped.HasRepository(tc.repo); got != tc.want {
			t.Errorf("HasRepository(%+v) = %v, want %v", tc.repo, got, tc.want)
		}
		event := plugins.EventRepo{Name: tc.repo.NameWithOwner, Hidden: tc.repo.Hidden}
		if got := skipped.HasEvent(event); got != tc.want {
			t.Errorf("HasEvent(%+v) = %v, want %v", event, got, tc.want)
		}
	}
}

// ReadDuration counts a plain number in the input's DurationUnits unit
// and also takes a duration with a unit.
func TestReadDuration(t *testing.T) {
	t.Parallel()
	const (
		mins = "plugin_languages_analysis_timeout" // minutes
		secs = "retries_delay"                     // seconds
	)
	for _, tc := range []struct {
		key  string
		in   any
		want time.Duration
		ok   bool
	}{
		{mins, "15", 15 * time.Minute, true},
		{mins, " 7.5 ", 7*time.Minute + 30*time.Second, true},
		{mins, 30, 30 * time.Minute, true},
		{mins, int64(30), 30 * time.Minute, true},
		{mins, 2.5, 2*time.Minute + 30*time.Second, true},
		{mins, "0", 0, true},
		{secs, "300", 300 * time.Second, true},
		{secs, 120, 2 * time.Minute, true},
		{secs, "5m", 5 * time.Minute, true},
		{mins, "90s", 90 * time.Second, true},
		{mins, "2h", 2 * time.Hour, true},
		{mins, "5min", 5 * time.Minute, true},
		{mins, "7.5min", 7*time.Minute + 30*time.Second, true},
		{mins, " 1h30m ", 90 * time.Minute, true},
		{mins, 50 * time.Millisecond, 50 * time.Millisecond, true},
		{mins, "soon", 0, false},
		{mins, "5 minutes", 0, false},
		{mins, "", 0, false},
		{mins, "NaN", 0, false},
		{mins, "Inf", 0, false},
		{mins, "1e300", 0, false},
		{mins, true, 0, false},
		{"plugin_x_unlisted", "15", 0, false},
	} {
		got, ok := pluginutil.ReadDuration(map[string]any{tc.key: tc.in}, tc.key)
		if got != tc.want || ok != tc.ok {
			t.Errorf("ReadDuration(%s=%#v) = %v, %v; want %v, %v", tc.key, tc.in, got, ok, tc.want, tc.ok)
		}
	}
	if _, ok := pluginutil.ReadDuration(map[string]any{}, mins); ok {
		t.Error("ReadDuration of an unset input: ok = true, want false")
	}
}

func TestReadCommitsAuthoring(t *testing.T) {
	cases := []struct {
		name     string
		in       map[string]any
		want     []string
		explicit bool
	}{
		{"absent is the login", map[string]any{"user": "Octocat"}, []string{"octocat"}, false},
		{"absent without login", map[string]any{}, []string{}, false},
		{"placeholder is the login", map[string]any{"user": "octocat", "commits_authoring": ".user.login"}, []string{"octocat"}, false},
		{
			"explicit list replaces the login",
			map[string]any{"user": "octocat", "commits_authoring": "Mona Lisa, mona@example.com"},
			[]string{"mona lisa", "mona@example.com"},
			true,
		},
		{
			"placeholder among others, duplicates dropped",
			map[string]any{"user": "octocat", "commits_authoring": "octocat, .user.login, Octo Cat"},
			[]string{"octocat", "octo cat"},
			true,
		},
		{"explicit empty matches nothing", map[string]any{"user": "octocat", "commits_authoring": ""}, []string{}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, explicit := pluginutil.ReadCommitsAuthoring(tc.in)
			if explicit != tc.explicit {
				t.Errorf("explicit = %v, want %v", explicit, tc.explicit)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ReadCommitsAuthoring = %#v, want %#v", got, tc.want)
			}
		})
	}
}
