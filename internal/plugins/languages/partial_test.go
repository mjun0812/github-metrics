package languages_test

import (
	"context"
	"flag"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/languages"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/golden"
)

// The -update flag is read by golden.Compare via flag.Lookup.
var _ = flag.Bool("update", false, "update golden files in tests/golden/...")

func TestPartial_Languages_Golden(t *testing.T) {
	r := &languages.Result{
		Favorites: []plugins.LanguageStat{
			{Name: "Go", Color: "#00ADD8", Size: 10000, Count: 2, Value: 0.5556},
			{Name: "TypeScript", Color: "#3178c6", Size: 4500, Count: 1, Value: 0.25},
			{Name: "JavaScript", Color: "#f1e05a", Size: 3000, Count: 2, Value: 0.1667},
		},
		Other: plugins.LanguageStat{
			Name: "Other", Color: "#cccccc", Size: 1100, Count: 2, Value: 0.0611,
		},
		Sections: []string{"most-used"},
		Mostly: plugins.LanguageStat{
			Name: "Go", Color: "#00ADD8", Size: 10000, Count: 2, Value: 0.5556,
		},
		Colors: map[string]string{
			"Go":         "#00ADD8",
			"TypeScript": "#3178c6",
			"JavaScript": "#f1e05a",
			"Other":      "#cccccc",
		},
	}
	data := plugins.NewData()
	data.SetPlugin(languages.Name, r)
	pc := &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now}

	got, _, err := languages.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}

	golden.Compare(t, []byte(got), "classic/m4/languages.svg")
}

func TestPartial_Languages_Skipped(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.SetPlugin(languages.Name, &languages.Result{Skipped: true})
	pc := &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now}
	got, _, err := languages.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	if got != "" {
		t.Errorf("expected empty fragment for Skipped=true; got %q", got)
	}
}

// TestPartial_Languages_NoDuplicateMaskID guards against the regression
// where both most-used and recently-used bars emitted the same
// `<mask id="languages-bar">`, which made the second bar inherit the
// first one's clip on standards-compliant renderers (invalid SVG).
func TestPartial_Languages_NoDuplicateMaskID(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.SetPlugin(languages.Name, &languages.Result{
		Favorites: []plugins.LanguageStat{{Name: "Go", Color: "#00ADD8", Size: 100, Value: 1}},
		Sections:  []string{"most-used", "recently-used"},
		Mostly:    plugins.LanguageStat{Name: "Go", Color: "#00ADD8", Size: 100, Value: 1},
		Colors:    map[string]string{"Go": "#00ADD8"},
	})
	data.SetPlugin(languages.RecentName, &languages.RecentResult{
		Favorites: []plugins.LanguageStat{{Name: "Python", Color: "#3572A5", Size: 200, Value: 1}},
		Days:      7,
		Load:      50,
		Total:     2048,
		Files:     3,
		Commits:   1,
		Latest:    5,
		Repos:     []string{"octocat/py"},
	})
	pc := &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now}
	got, _, err := languages.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	idRe := regexp.MustCompile(`<mask id="([^"]+)"`)
	matches := idRe.FindAllStringSubmatch(got, -1)
	seen := map[string]int{}
	for _, m := range matches {
		seen[m[1]]++
	}
	for id, n := range seen {
		if n > 1 {
			t.Errorf("mask id %q appears %d times in single SVG (duplicate ids are invalid):\n%s", id, n, got)
		}
	}
	if seen["languages-bar-most"] != 1 {
		t.Errorf("expected exactly one languages-bar-most mask, got %d", seen["languages-bar-most"])
	}
	if seen["languages-bar-recent"] != 1 {
		t.Errorf("expected exactly one languages-bar-recent mask, got %d", seen["languages-bar-recent"])
	}
	if !strings.Contains(got, `<g class="languages-recent"`) {
		t.Errorf("missing recently-used marker in:\n%s", got)
	}
	if !strings.Contains(got, `data-language="Python"`) {
		t.Errorf("missing Python data attr in:\n%s", got)
	}
	const want = "estimation from 2.0 kB of code in 3 edited files across 1 commit over last 5 days"
	if !strings.Contains(got, want) {
		t.Errorf("missing recent summary %q in:\n%s", want, got)
	}
}

// TestPartial_Languages_Indepth verifies the indepth section is emitted
// as a <g class="languages-indepth"> when languages.indepth has totals.
func TestPartial_Languages_Indepth(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.SetPlugin(languages.Name, &languages.Result{
		Favorites: []plugins.LanguageStat{{Name: "Go", Color: "#00ADD8", Size: 100, Value: 1}},
		Sections:  []string{"most-used"},
		Mostly:    plugins.LanguageStat{Name: "Go", Color: "#00ADD8", Size: 100, Value: 1},
		Colors:    map[string]string{"Go": "#00ADD8"},
	})
	data.SetPlugin(languages.IndepthName, &languages.IndepthResult{
		Total:         languages.LanguageBytes{Bytes: map[string]int64{"Go": 5000, "Rust": 2500, "Python": 2500}},
		Analyzed:      []string{"octocat/svc"},
		AnalyzedCount: 1,
	})
	pc := &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now}
	got, _, err := languages.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	if !strings.Contains(got, `<g class="languages-indepth">`) {
		t.Errorf("missing indepth marker in:\n%s", got)
	}
	if !strings.Contains(got, `data-bytes="5000"`) {
		t.Errorf("missing Go bytes attr in:\n%s", got)
	}
	// Sort: Go (5000) should come before Rust (2500). The data-language
	// attribute also appears in the standard "most-used" <rect> output
	// above the indepth section, so we must scope the comparison to the
	// indepth <g class="indepth-language"> entries only. Using the
	// dedicated `indepth-language` class via regexp guarantees we are
	// matching the indepth ordering instead of the most-used favorites.
	indepthRe := regexp.MustCompile(`<text class="indepth-language" data-language="([^"]+)"`)
	matches := indepthRe.FindAllStringSubmatch(got, -1)
	indepthOrder := make([]string, 0, len(matches))
	for _, m := range matches {
		indepthOrder = append(indepthOrder, m[1])
	}
	// Rust and Python tie on bytes; ties break alphabetically.
	wantOrder := []string{"Go", "Python", "Rust"}
	if !reflect.DeepEqual(indepthOrder, wantOrder) {
		t.Errorf("indepth ordering = %v, want %v in:\n%s", indepthOrder, wantOrder, got)
	}
}

// TestPartial_Languages_IndepthDrivesRows — with an indepth result the
// rows (order, size, percentage) come from the indepth ranking, not from
// the standard aggregation.
func TestPartial_Languages_IndepthDrivesRows(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.SetPlugin(languages.Name, &languages.Result{
		Favorites: []plugins.LanguageStat{
			{Name: "JavaScript", Color: "#f1e05a", Size: 90000, Value: 0.9},
			{Name: "Go", Color: "#00ADD8", Size: 10000, Value: 0.1},
		},
		Sections: []string{"most-used"},
		Details:  []string{"bytes-size", "percentage"},
	})
	data.SetPlugin(languages.IndepthName, &languages.IndepthResult{
		Total: languages.LanguageBytes{Bytes: map[string]int64{"Go": 750, "JavaScript": 450}},
		Favorites: []plugins.LanguageStat{
			{Name: "Go", Color: "#00ADD8", Size: 750, Value: 0.625},
			{Name: "JavaScript", Color: "#f1e05a", Size: 450, Value: 0.375},
		},
		Analyzed:      []string{"octocat/alpha"},
		AnalyzedCount: 1,
	})
	got, _, err := languages.Partial(context.Background(), &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	for _, want := range []string{"750 B  62.5%", "450 B  37.5%"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q", want)
		}
	}
	if strings.Contains(got, "90000") || strings.Contains(got, "87.9 kB") {
		t.Errorf("standard aggregation leaked into indepth rows")
	}
	if strings.Index(got, `data-language="Go"`) > strings.Index(got, `data-language="JavaScript"`) {
		t.Errorf("Go must be listed before JavaScript")
	}
}

// TestPartial_Languages_IndepthOtherIsMissed asserts the indepth "Other"
// row shows the missed lines, the estimate counts the missed bytes, and
// an indepth result whose bytes are all missed still drives the rows.
func TestPartial_Languages_IndepthOtherIsMissed(t *testing.T) {
	t.Parallel()
	standard := &languages.Result{
		Favorites: []plugins.LanguageStat{{Name: "JavaScript", Color: "#f1e05a", Size: 90000, Value: 1}},
		Sections:  []string{"most-used"},
		Details:   []string{"lines", "bytes-size", "percentage"},
	}
	for _, tc := range []struct {
		name      string
		indepth   *languages.IndepthResult
		want      []string
		estimated string
	}{
		{
			name: "with languages",
			indepth: &languages.IndepthResult{
				Total: languages.LanguageBytes{
					Bytes:  map[string]int64{"Go": 600},
					Lines:  map[string]int64{"Go": 30},
					Missed: languages.Missed{Bytes: 400, Lines: 7},
				},
				Favorites: []plugins.LanguageStat{{Name: "Go", Color: "#00ADD8", Size: 600, Value: 0.6}},
				Other:     plugins.LanguageStat{Name: "Other", Color: "#cccccc", Size: 400, Value: 0.4},
				Analyzed:  []string{"octocat/alpha"},
			},
			want:      []string{"30 lines  600 B  60.0%", "7 lines  400 B  40.0%"},
			estimated: "estimation from 1000 B of code",
		},
		{
			name: "all missed",
			indepth: &languages.IndepthResult{
				Total:    languages.LanguageBytes{Bytes: map[string]int64{}, Missed: languages.Missed{Bytes: 400, Lines: 7}},
				Other:    plugins.LanguageStat{Name: "Other", Color: "#cccccc", Size: 400, Value: 1},
				Analyzed: []string{"octocat/alpha"},
			},
			want:      []string{"7 lines  400 B  100.0%"},
			estimated: "estimation from 400 B of code",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := plugins.NewData()
			data.SetPlugin(languages.Name, standard)
			data.SetPlugin(languages.IndepthName, tc.indepth)
			got, _, err := languages.Partial(context.Background(), &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now})
			if err != nil {
				t.Fatalf("Partial: %v", err)
			}
			for _, want := range append(tc.want, tc.estimated) {
				if !strings.Contains(got, want) {
					t.Errorf("output missing %q\n%s", want, got)
				}
			}
			if strings.Contains(got, `data-language="JavaScript"`) {
				t.Errorf("standard aggregation leaked into indepth rows")
			}
		})
	}
}

// TestPartial_Languages_LinesOfEachSection asserts the lines column of
// each section counts that section's own lines: the recently-used rows
// show neither the indepth lines of their languages nor, on the last
// row, the indepth missed lines.
func TestPartial_Languages_LinesOfEachSection(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.SetPlugin(languages.Name, &languages.Result{
		Sections: []string{"most-used", "recently-used"},
		Details:  []string{"lines"},
	})
	data.SetPlugin(languages.IndepthName, &languages.IndepthResult{
		Total: languages.LanguageBytes{
			Bytes:  map[string]int64{"Go": 600},
			Lines:  map[string]int64{"Go": 30, "Python": 40},
			Missed: languages.Missed{Bytes: 400, Lines: 7},
		},
		Favorites: []plugins.LanguageStat{{Name: "Go", Size: 600}},
		Other:     plugins.LanguageStat{Name: "Other", Size: 400},
		Analyzed:  []string{"octocat/alpha"},
	})
	data.SetPlugin(languages.RecentName, &languages.RecentResult{
		Favorites:  []plugins.LanguageStat{{Name: "Go", Size: 12}, {Name: "Python", Size: 9}},
		Other:      plugins.LanguageStat{Name: "Other", Size: 5},
		AddedLines: map[string]int64{"Go": 11, "Python": 8, "Rust": 3, "C": 1},
	})
	got, _, err := languages.Partial(context.Background(), &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	matches := regexp.MustCompile(`>(\d+) lines<`).FindAllStringSubmatch(got, -1)
	lines := make([]string, 0, len(matches))
	for _, match := range matches {
		lines = append(lines, match[1])
	}
	// The rows are written column by column.
	if want := []string{"30", "7", "11", "4", "8"}; !slices.Equal(lines, want) {
		t.Errorf("lines = %v, want %v\n%s", lines, want, got)
	}
}

// TestPartial_Languages_IndepthNothingShown asserts a completed indepth
// result replaces the repositories' languages even when no row shows
// its bytes, as upstream replaces languages.stats: when its bytes are
// all missed with plugin_languages_other off, and when no commit
// matched commits_authoring, the standard bars are not drawn.
func TestPartial_Languages_IndepthNothingShown(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name    string
		indepth *languages.IndepthResult
	}{
		{name: "all missed", indepth: &languages.IndepthResult{
			Total:         languages.LanguageBytes{Bytes: map[string]int64{}, Missed: languages.Missed{Bytes: 400, Lines: 7}},
			Analyzed:      []string{"octocat/alpha"},
			AnalyzedCount: 1,
		}},
		{name: "no commit matched", indepth: &languages.IndepthResult{
			Total:         languages.LanguageBytes{Bytes: map[string]int64{}},
			Analyzed:      []string{"octocat/alpha"},
			AnalyzedCount: 1,
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := plugins.NewData()
			data.SetPlugin(languages.Name, &languages.Result{
				Favorites: []plugins.LanguageStat{{Name: "Go", Color: "#00ADD8", Size: 90000, Value: 1}},
				Sections:  []string{"most-used"},
			})
			data.SetPlugin(languages.IndepthName, tc.indepth)
			got, _, err := languages.Partial(context.Background(), &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now})
			if err != nil {
				t.Fatalf("Partial: %v", err)
			}
			if strings.Contains(got, `data-language="Go"`) {
				t.Errorf("standard aggregation drawn for an indepth result:\n%s", got)
			}
		})
	}
}

// TestPartial_Languages_IndepthOtherAlias asserts the indepth "Other"
// row shows the missed lines while a language aliased to "Other" keeps
// its own lines.
func TestPartial_Languages_IndepthOtherAlias(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.SetPlugin(languages.Name, &languages.Result{
		Sections: []string{"most-used"},
		Details:  []string{"lines", "bytes-size", "percentage"},
	})
	data.SetPlugin(languages.IndepthName, &languages.IndepthResult{
		Total: languages.LanguageBytes{
			Bytes:  map[string]int64{"Other": 600},
			Lines:  map[string]int64{"Other": 30},
			Missed: languages.Missed{Bytes: 400, Lines: 7},
		},
		Favorites: []plugins.LanguageStat{{Name: "Other", Color: "#00ADD8", Size: 600, Value: 0.6}},
		Other:     plugins.LanguageStat{Name: "Other", Color: "#cccccc", Size: 400, Value: 0.4},
		Analyzed:  []string{"octocat/alpha"},
	})
	got, _, err := languages.Partial(context.Background(), &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	for _, want := range []string{"30 lines  600 B  60.0%", "7 lines  400 B  40.0%"} {
		if !strings.Contains(got, want) {
			t.Errorf("output missing %q\n%s", want, got)
		}
	}
}
