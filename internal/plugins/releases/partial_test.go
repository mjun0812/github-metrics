package releases_test

import (
	"context"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/releases"
	"github.com/mjun0812/github-metrics/internal/render/fontmetrics"
	"github.com/mjun0812/github-metrics/internal/templates"
)

// sampleResult is a result of eight named repositories among thirteen
// with releases.
func sampleResult() *releases.Result {
	result := &releases.Result{
		Mode:  plugins.ModeUser,
		Total: releases.Totals{Downloads: 16_530_000, Releases: 255, Repositories: 13},
		Repositories: []releases.RepositoryDownloads{
			{Name: "octocat/wheels", Releases: 101, Downloads: 16_500_000, Latest: "v1.8.0"},
			{Name: "octocat/fonts", Releases: 17, Downloads: 12_100, Latest: "v7.2.0"},
			{Name: "octocat/linter", Releases: 12, Downloads: 1_500, Latest: "v0.2.0"},
			{Name: "octocat/reminder", Releases: 10, Downloads: 937, Latest: "v1.3.0"},
			{Name: "octocat/bindings", Releases: 19, Downloads: 847, Latest: "v1.1.17"},
			{Name: "octocat/metrics", Releases: 41, Downloads: 801, Latest: "v6.1.0"},
			{Name: "octocat/seventh", Releases: 2, Downloads: 40, Latest: "v0.0.2"},
			{Name: "octocat/eighth", Releases: 1, Downloads: 21, Latest: "v0.0.1"},
		},
	}
	total := 12_300_000
	for idx, downloads := range []int{0, 0, 2_600_000, 218_000, 513_600, 3_200, 645_400, 26, 185_300, 238, 50_100, 14_136} {
		total += downloads
		result.Months = append(result.Months, releases.MonthDownloads{
			Month:     time.Date(2026, time.Month(idx+1), 1, 0, 0, 0, 0, time.UTC),
			Downloads: downloads,
			Total:     total,
		})
	}
	return result
}

// render draws result's section with inputs.
func render(t *testing.T, result *releases.Result, inputs map[string]any) (string, int) {
	t.Helper()
	data := plugins.NewData()
	data.SetPlugin(releases.Name, result)
	markup, height, err := releases.Partial(context.Background(), &templates.PartialContext{Data: data, Inputs: inputs})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	return markup, height
}

var (
	textRe          = regexp.MustCompile(`<text x="[\d.]+" y="([\d.]+)" font-size="([\d.]+)"[^>]*>([^<]*)</text>`)
	sectionHeightRe = regexp.MustCompile(`<svg xmlns="http://www.w3.org/2000/svg" width="100%" height="(\d+)"`)
)

// assertHeightFitsContent asserts the reported height is the section's
// own, covers the lowest text down to the bottom of its glyphs, and
// ends within a row of it.
func assertHeightFitsContent(t *testing.T, markup string, height int) {
	t.Helper()
	decoder := xml.NewDecoder(strings.NewReader(markup))
	for {
		if _, err := decoder.Token(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("markup is not well-formed: %v", err)
		}
	}
	section := sectionHeightRe.FindStringSubmatch(markup)
	if section == nil || section[1] != strconv.Itoa(height) {
		t.Errorf("section height = %v, want the reported %d", section, height)
	}
	lowest, lowestSize := 0.0, 0.0
	for _, text := range textRe.FindAllStringSubmatch(markup, -1) {
		baseline, _ := strconv.ParseFloat(text[1], 64)
		if baseline > lowest {
			lowest = baseline
			lowestSize, _ = strconv.ParseFloat(text[2], 64)
		}
	}
	if lowest == 0 {
		t.Fatal("no text found")
	}
	// Descenders reach about a quarter of the font size below the baseline.
	if gap := float64(height) - lowest; gap < lowestSize*0.25 || gap > 20 {
		t.Errorf("height %d ends %.1fpx past the lowest text baseline (%.1f, %.0fpx font), want between its descenders and a row below it", height, gap, lowest, lowestSize)
	}
}

func TestPartial_DefaultSections(t *testing.T) {
	t.Parallel()
	markup, height := render(t, sampleResult(), map[string]any{})

	for _, want := range []string{
		`data-section="releases"`, ">Release downloads<",
		">16.5m downloads<", ">255 releases<", ">13 repositories<",
		">Total downloads<", ">Downloads by release month<",
		">Repository<", ">Releases<", ">Downloads<", ">Latest release<",
		">octocat/wheels<", ">101<", ">16.5m<", ">v1.8.0<",
		">octocat/metrics<", ">801<", ">v6.1.0<",
	} {
		if !strings.Contains(markup, want) {
			t.Errorf("section lacks %q", want)
		}
	}
	assertHeightFitsContent(t, markup, height)
}

// A chart starting in December has the year under its first two bars,
// too close for both to fit, so only January's is drawn.
func TestPartial_ChartStartingInDecemberNamesOneYearPerColumn(t *testing.T) {
	t.Parallel()
	result := sampleResult()
	for idx := range result.Months {
		result.Months[idx].Month = time.Date(2025, time.December, 1, 0, 0, 0, 0, time.UTC).AddDate(0, idx, 0)
	}
	markup, height := render(t, result, map[string]any{})
	if got := strings.Count(markup, ">2025<"); got != 0 {
		t.Errorf("%d captions name 2025, want none", got)
	}
	if got := strings.Count(markup, ">2026<"); got != 2 {
		t.Errorf("%d captions name 2026, want one per chart", got)
	}
	assertHeightFitsContent(t, markup, height)

	markup, _ = render(t, sampleResult(), map[string]any{})
	if got := strings.Count(markup, ">2026<"); got != 2 {
		t.Errorf("chart starting in January: %d captions name 2026, want one per chart", got)
	}
}

func TestPartial_SingularChips(t *testing.T) {
	t.Parallel()
	result := &releases.Result{
		Total:        releases.Totals{Downloads: 1, Releases: 1, Repositories: 1},
		Repositories: []releases.RepositoryDownloads{{Name: "octocat/alpha", Releases: 1, Downloads: 1, Latest: "v1"}},
		Months:       sampleResult().Months,
	}
	markup, _ := render(t, result, map[string]any{})
	for _, want := range []string{">1 download<", ">1 release<", ">1 repository<"} {
		if !strings.Contains(markup, want) {
			t.Errorf("section lacks %q", want)
		}
	}
}

func TestPartial_SectionsInput(t *testing.T) {
	t.Parallel()
	_, both := render(t, sampleResult(), map[string]any{})
	charts, chartsHeight := render(t, sampleResult(), map[string]any{"plugin_releases_sections": "charts"})
	table, tableHeight := render(t, sampleResult(), map[string]any{"plugin_releases_sections": "repositories"})

	if !strings.Contains(charts, ">Total downloads<") || strings.Contains(charts, ">Repository<") || strings.Contains(charts, ">octocat/wheels<") {
		t.Error("sections=charts: want the charts without the table")
	}
	if strings.Contains(table, ">Total downloads<") || strings.Contains(table, ">Downloads by release month<") || !strings.Contains(table, ">octocat/wheels<") {
		t.Error("sections=repositories: want the table without the charts")
	}
	for name, markup := range map[string]string{"charts": charts, "repositories": table} {
		if !strings.Contains(markup, ">16.5m downloads<") {
			t.Errorf("sections=%s: want the chips kept", name)
		}
	}
	if chartsHeight >= both || tableHeight >= both {
		t.Errorf("heights: charts %d, repositories %d, both %d; want each below both", chartsHeight, tableHeight, both)
	}
	assertHeightFitsContent(t, charts, chartsHeight)
	assertHeightFitsContent(t, table, tableHeight)
}

func TestPartial_DisplayLimit(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		inputs map[string]any
		rows   int
	}{
		{"default", map[string]any{}, 6},
		{"two", map[string]any{"plugin_releases_display_limit": 2}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			result := sampleResult()
			markup, height := render(t, result, tc.inputs)
			for idx, row := range result.Repositories {
				if shown := strings.Contains(markup, ">"+row.Name+"<"); shown != (idx < tc.rows) {
					t.Errorf("row %d (%s) shown = %v, want the first %d rows only", idx, row.Name, shown, tc.rows)
				}
			}
			if !strings.Contains(markup, ">13 repositories<") || !strings.Contains(markup, ">16.5m downloads<") {
				t.Error("chips must count the repositories past the limit")
			}
			assertHeightFitsContent(t, markup, height)
		})
	}
}

func TestPartial_NothingWithoutDownloads(t *testing.T) {
	t.Parallel()
	for name, result := range map[string]*releases.Result{
		"no releases":            {Repositories: []releases.RepositoryDownloads{}, Months: []releases.MonthDownloads{}},
		"releases with no asset": {Total: releases.Totals{Releases: 5, Repositories: 2}, Months: make([]releases.MonthDownloads, 12)},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if markup, height := render(t, result, map[string]any{}); markup != "" || height != 0 {
				t.Errorf("Partial = (%q, %d), want nothing drawn", markup, height)
			}
		})
	}
}

func TestPartial_TruncatesLongNamesAndTags(t *testing.T) {
	t.Parallel()
	const (
		longName = "octocat/a-repository-name-that-is-far-too-long-for-its-column-in-the-table"
		longTag  = "release-candidate-2026.12.21-nightly-build-0001"
		// Fallback fonts in viewers' browsers run up to ~14% wider.
		fallback = 1.14
	)
	result := sampleResult()
	result.Repositories = []releases.RepositoryDownloads{{Name: longName, Releases: 3, Downloads: 300, Latest: longTag}}
	markup, _ := render(t, result, map[string]any{})

	widths := map[string]float64{"octocat/a-repo": 190, "release-": 100}
	found := 0
	for _, text := range textRe.FindAllStringSubmatch(markup, -1) {
		size, _ := strconv.ParseFloat(text[2], 64)
		for prefix, limit := range widths {
			if !strings.HasPrefix(text[3], prefix) {
				continue
			}
			found++
			if !strings.HasSuffix(text[3], "…") {
				t.Errorf("%q is not cut with an ellipsis", text[3])
			}
			if width := fontmetrics.Width(text[3], size) * fallback; width > limit {
				t.Errorf("%q is %.1fpx wide with fallback fonts, above its %.0fpx column", text[3], width, limit)
			}
		}
	}
	if found != 2 {
		t.Errorf("found %d of the name and tag cells, want both", found)
	}
}
