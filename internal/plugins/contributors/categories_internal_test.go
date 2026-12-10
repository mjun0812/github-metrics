package contributors

import (
	"context"
	"errors"
	"reflect"
	"testing"

	gogit "github.com/go-git/go-git/v5"
)

func TestParseCategories(t *testing.T) {
	t.Parallel()
	defaults := []categorySpec{
		{"📚 Documentation", []string{"README.md", "docs/**"}},
		{"💻 Code", []string{"source/**", "src/**"}},
		{"#️⃣ Others", []string{"*"}},
	}
	for _, tc := range []struct {
		name    string
		in      any
		want    []categorySpec
		wantErr bool
	}{
		{"unset takes default", nil, defaults, false},
		{"empty takes default", "  ", defaults, false},
		{"keeps written order", `{"b": "x", "a": ["y"]}`, []categorySpec{{"b", []string{"x"}}, {"a", []string{"y"}}}, false},
		{"nested lists flatten", `{"a": ["x", ["y", ["z"]]]}`, []categorySpec{{"a", []string{"x", "y", "z"}}}, false},
		{"non-string globs dropped", `{"a": ["x", 1, null]}`, []categorySpec{{"a", []string{"x"}}}, false},
		{"empty object", `{}`, nil, false},
		{"decoded object sorted by name", map[string]any{"b": "x", "a": []any{"y"}}, []categorySpec{{"a", []string{"y"}}, {"b", []string{"x"}}}, false},
		{"not JSON", `docs/**`, nil, true},
		{"array", `["docs/**"]`, nil, true},
		{"truncated", `{"a": ["x"`, nil, true},
		{"wrong type", 5, nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := parseCategories(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if !tc.wantErr && !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

func TestCategoryOf(t *testing.T) {
	t.Parallel()
	specs, err := parseCategories(nil)
	if err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]int{
		"README.md":       0,
		"readme.md":       0,
		"docs/a/b.md":     0,
		"src/main.go":     1,
		"SRC/Main.go":     1,
		"source/x":        1,
		"LICENSE":         2,
		"lib/deep/x.go":   -1,
		"documentation/x": -1,
		// doublestar lets "src/**" match "src" itself; minimatch does not.
		"src":               1,
		"docs/README.md":    0,
		"other/README.md":   -1,
		"a b/c.md":          -1,
		"weird name.txt":    2,
		"src/aux.rs":        1,
		"docs/con.rst":      0,
		"nested/docs/x.md":  -1,
		"sourcery/file.txt": -1,
	} {
		if got := categoryOf(path, specs); got != want {
			t.Errorf("categoryOf(%q) = %d, want %d", path, got, want)
		}
	}
	first := []categorySpec{{"All", []string{"**"}}, {"Docs", []string{"docs/**"}}}
	if got := categoryOf("docs/x.md", first); got != 0 {
		t.Errorf("first matching category should win; got %d", got)
	}
	if got := categoryOf("x", []categorySpec{{"Bad", []string{"["}}}); got != -1 {
		t.Errorf("an invalid glob should not match; got %d", got)
	}
}

func TestCategorize(t *testing.T) {
	t.Parallel()
	src := NewHistoryFixture(t)
	specs, err := parseCategories(nil)
	if err != nil {
		t.Fatal(err)
	}
	logins := append(append([]string{}, HistoryFixtureLogins...), "ALI", "nobody")
	got, err := categorize(context.Background(), cloneHistory, src, logins, specs)
	if err != nil {
		t.Fatalf("categorize: %v", err)
	}
	want := []Category{
		{"📚 Documentation", []string{"alice", "dave", "erin", "grace", "ALI"}},
		{"💻 Code", []string{"bob", "grace"}},
		{"#️⃣ Others", []string{"alice", "ALI"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v\nwant %v", got, want)
	}
}

func TestCategorize_NoMatchesGivesEmptyCategories(t *testing.T) {
	t.Parallel()
	src := NewHistoryFixture(t)
	got, err := categorize(context.Background(), cloneHistory, src, []string{"carol", "mallory"},
		[]categorySpec{{"Docs", []string{"docs/**"}}})
	if err != nil {
		t.Fatalf("categorize: %v", err)
	}
	if want := []Category{{"Docs", []string{}}}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestCategorize_CloneError(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	_, err := categorize(context.Background(),
		func(context.Context, string, string) (*gogit.Repository, error) { return nil, boom },
		"url", []string{"alice"}, []categorySpec{{"All", []string{"**"}}})
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want it to wrap %v", err, boom)
	}
}

func TestCategorize_Cancelled(t *testing.T) {
	t.Parallel()
	src := NewHistoryFixture(t)
	repo, err := gogit.PlainOpen(src)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = categoriesByLogin(ctx, repo, []string{"alice"}, []categorySpec{{"All", []string{"**"}}})
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestCloneHistory_IsBare(t *testing.T) {
	t.Parallel()
	src := NewHistoryFixture(t)
	dst := t.TempDir()
	repo, err := cloneHistory(context.Background(), dst, src)
	if err != nil {
		t.Fatalf("cloneHistory: %v", err)
	}
	if _, err := repo.Worktree(); !errors.Is(err, gogit.ErrIsBareRepository) {
		t.Errorf("Worktree err = %v, want ErrIsBareRepository", err)
	}
}
