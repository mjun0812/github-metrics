package stargazers_test

import (
	"context"
	"math"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/stargazers"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

func runWith(t *testing.T, inputs map[string]any) *stargazers.Result {
	t.Helper()
	data := plugins.NewData()
	pc := &plugins.PluginContext{Data: data, Provider: dataprovidertest.FromData(data), Inputs: inputs, Now: time.Now}
	out, err := stargazers.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.(*stargazers.Result)
}

// stargazersConnection is one page of stargazers carrying the given JSON
// edges; next is the end cursor of a following page, or "" for the last
// page.
func stargazersConnection(total int, edges, next string) string {
	pageInfo := `{"hasNextPage":false,"endCursor":null}`
	if next != "" {
		pageInfo = `{"hasNextPage":true,"endCursor":"` + next + `"}`
	}
	return `{"totalCount":` + strconv.Itoa(total) + `,"pageInfo":` + pageInfo + `,"edges":[` + edges + `]}`
}

// firstPages is a RepositoriesStargazers response of the given nodes.
func firstPages(nodes ...string) string {
	return `{"data":{"nodes":[` + strings.Join(nodes, ",") + `]}}`
}

// firstPage is the node of a RepositoriesStargazers response for the
// repository id.
func firstPage(id, connection string) string {
	return `{"__typename":"Repository","id":"` + id + `","stargazers":` + connection + `}`
}

// nextPage is a RepositoryStargazers response.
func nextPage(connection string) string {
	return `{"data":{"repository":{"stargazers":` + connection + `}}}`
}

// singleRepo returns Data whose repository list is octocat/hello-world
// with the given stargazer total, and mocks its stargazers as one page of
// the given JSON edges.
func singleRepo(mux *mocks.GraphQLMux, stars int, edges string) *plugins.Data {
	data := plugins.NewData()
	data.Computed.RepositoryList = []plugins.Repository{{NodeID: "R_hello", NameWithOwner: "octocat/hello-world", Stars: stars}}
	mux.OnBody("RepositoriesStargazers", http.StatusOK, firstPages(firstPage("R_hello", stargazersConnection(stars, edges, ""))))
	return data
}

// TestRun_WorldmapPopulatedFromStargazerLocations exercises the
// end-to-end offline pipeline: the GraphQL mock supplies stargazers
// with declared locations, the geocoder resolves them, and the
// resulting Worldmap.Points slice carries one entry per unique
// coordinate with counts aggregated. Includes an unresolvable location
// to guarantee misses are dropped silently rather than crashing.
func TestRun_WorldmapPopulatedFromStargazerLocations(t *testing.T) {
	t.Parallel()
	mux := mocks.NewGraphQLMux(t)
	data := singleRepo(mux, 5, `
		{"starredAt": "2026-05-02T00:00:00Z", "node": {"login": "alice", "location": "Tokyo, Japan"}},
		{"starredAt": "2026-05-03T00:00:00Z", "node": {"login": "bob",   "location": "Tokyo"}},
		{"starredAt": "2026-05-04T00:00:00Z", "node": {"login": "carol", "location": "London"}},
		{"starredAt": "2026-05-05T00:00:00Z", "node": {"login": "dave",  "location": "qqqqzzzz-not-a-place"}},
		{"starredAt": "2026-05-06T00:00:00Z", "node": {"login": "eve",   "location": ""}}`)
	pc := mocks.NewPluginContext(
		t,
		mocks.WithGraphQL(mux),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{
			"user":                       "octocat",
			"plugin_stargazers":          true,
			"plugin_stargazers_worldmap": true,
		}),
	)
	pc.Provider = dataprovidertest.FromData(data)
	out, err := stargazers.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*stargazers.Result)
	if r.Worldmap == nil {
		t.Fatalf("Worldmap should be populated when plugin_stargazers_worldmap=true")
	}
	if len(r.Worldmap.Points) != 2 {
		t.Fatalf("expected 2 deduped points (Tokyo, London); got %d: %+v", len(r.Worldmap.Points), r.Worldmap.Points)
	}
	// Sorted by descending Count, so Tokyo (2) comes before London (1).
	tokyo := r.Worldmap.Points[0]
	if tokyo.Count != 2 {
		t.Errorf("Tokyo count = %d, want 2 (alice + bob)", tokyo.Count)
	}
	if tokyo.Lat < 30 || tokyo.Lat > 40 || tokyo.Lng < 130 || tokyo.Lng > 145 {
		t.Errorf("Tokyo coords out of range: %+v", tokyo)
	}
	london := r.Worldmap.Points[1]
	if london.Count != 1 {
		t.Errorf("London count = %d, want 1", london.Count)
	}
}

func TestRun_WorldmapNilWhenNotRequested(t *testing.T) {
	t.Parallel()
	mux := mocks.NewGraphQLMux(t)
	data := singleRepo(mux, 2, `{"starredAt":"2026-05-02T00:00:00Z"},{"starredAt":"2026-04-01T00:00:00Z"}`)
	pc := mocks.NewPluginContext(
		t,
		mocks.WithGraphQL(mux),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{
			"user":                          "octocat",
			"plugin_stargazers":             true,
			"plugin_stargazers_charts_type": "graph",
		}),
	)
	pc.Provider = dataprovidertest.FromData(data)
	out, err := stargazers.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*stargazers.Result)
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %+v", r)
	}
	if r.Worldmap != nil {
		t.Fatalf("Worldmap = %+v, want nil when plugin_stargazers_worldmap is not requested", r.Worldmap)
	}
}

func TestRun_ChartsUseLast14DailyBuckets(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC))

	mux := mocks.NewGraphQLMux(t)
	data := singleRepo(mux, 10, `{"starredAt":"2026-05-15T00:00:00Z"},{"starredAt":"2026-05-14T09:00:00Z"},{"starredAt":"2026-05-02T00:00:00Z"},{"starredAt":"2026-05-01T23:59:59Z"}`)
	pc := mocks.NewPluginContext(
		t,
		mocks.WithNow(clock),
		mocks.WithGraphQL(mux),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"user": "octocat", "plugin_stargazers": true}),
	)
	pc.Provider = dataprovidertest.FromData(data)
	out, err := stargazers.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*stargazers.Result)
	if len(r.Charts.Series) != 14 {
		t.Fatalf("Series len = %d, want 14", len(r.Charts.Series))
	}
	first := r.Charts.Series[0]
	if got := first.Date.Format("2006-01-02"); got != "2026-05-01" {
		t.Fatalf("first date = %s, want 2026-05-01", got)
	}
	if first.New != 1 || first.Count != 8 {
		t.Fatalf("first bucket = %+v, want New=1 Count=8", first)
	}
	last := r.Charts.Series[13]
	if got := last.Date.Format("2006-01-02"); got != "2026-05-14" {
		t.Fatalf("last date = %s, want 2026-05-14", got)
	}
	if last.New != 1 || last.Count != 10 {
		t.Fatalf("last bucket = %+v, want New=1 Count=10", last)
	}
}

func TestRun_ChartsHonourDaysInput(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC))

	created := time.Date(2026, 4, 4, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name      string
		days      any
		user      *plugins.User
		org       *plugins.Organization
		wantLen   int
		wantFirst string
	}{
		{name: "explicit", days: 3, wantLen: 3, wantFirst: "2026-05-12"},
		{name: "string", days: "30", wantLen: 30, wantFirst: "2026-04-15"},
		{name: "unparsable falls back to default", days: "soon", wantLen: 14, wantFirst: "2026-05-01"},
		{name: "zero uses user age", days: 0, user: &plugins.User{CreatedAt: created}, wantLen: 40, wantFirst: "2026-04-05"},
		{name: "zero uses organization age", days: "0", org: &plugins.Organization{CreatedAt: created}, wantLen: 40, wantFirst: "2026-04-05"},
		{name: "negative clamps to zero", days: -5, user: &plugins.User{CreatedAt: created}, wantLen: 40, wantFirst: "2026-04-05"},
		{name: "zero held to the metadata maximum on an old account", days: 0, user: &plugins.User{CreatedAt: time.Date(2008, 4, 10, 0, 0, 0, 0, time.UTC)}, wantLen: 3650, wantFirst: "2016-05-17"},
		{name: "zero without creation date", days: 0, wantLen: 14, wantFirst: "2026-05-01"},
		{name: "zero on a new account", days: 0, user: &plugins.User{CreatedAt: time.Date(2026, 5, 14, 1, 0, 0, 0, time.UTC)}, wantLen: 1, wantFirst: "2026-05-14"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mux := mocks.NewGraphQLMux(t)
			data := singleRepo(mux, 3, `{"starredAt":"2026-05-14T09:00:00Z"},{"starredAt":"2026-05-12T00:00:00Z"},{"starredAt":"2026-04-10T00:00:00Z"}`)
			data.User = tc.user
			data.Organization = tc.org
			pc := mocks.NewPluginContext(
				t,
				mocks.WithNow(clock),
				mocks.WithGraphQL(mux),
				mocks.WithData(data),
				mocks.WithInputs(map[string]any{"user": "octocat", "plugin_stargazers": true, "plugin_stargazers_days": tc.days}),
			)
			pc.Provider = dataprovidertest.FromData(data)
			out, err := stargazers.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			series := out.(*stargazers.Result).Charts.Series
			if len(series) != tc.wantLen {
				t.Fatalf("Series len = %d, want %d", len(series), tc.wantLen)
			}
			if got := series[0].Date.Format("2006-01-02"); got != tc.wantFirst {
				t.Errorf("first date = %s, want %s", got, tc.wantFirst)
			}
			if last := series[len(series)-1]; last.Date.Format("2006-01-02") != "2026-05-14" || last.Count != 3 {
				t.Errorf("last bucket = %+v, want 2026-05-14 with Count=3", last)
			}
		})
	}
}

func TestRun_ChartsType(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		input map[string]any
		want  string
	}{
		{nil, "classic"},
		{map[string]any{"plugin_stargazers_charts_type": "graph"}, "graph"},
	} {
		r := runWith(t, tc.input)
		if !r.Skipped {
			t.Error("expected a skipped result without a GraphQL client")
		}
		if r.Charts.Type != tc.want {
			t.Errorf("inputs %v: Charts.Type = %q, want %q", tc.input, r.Charts.Type, tc.want)
		}
	}
}

// TestPartial_WorldmapRendersBaseMapAndMarkers exercises the worldmap
// section end-to-end at the partial level: base country paths appear,
// markers appear, no CSS var() references leak (resvg cannot resolve
// them), and the section reports a positive height so StackSections
// places it deterministically.
func TestPartial_WorldmapRendersBaseMapAndMarkers(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.SetPlugin("stargazers", &stargazers.Result{
		Mode:   plugins.ModeUser,
		List:   []stargazers.Stargazer{},
		Charts: stargazers.StargazersCharts{Type: "classic", Series: []stargazers.ChartPoint{}},
		Worldmap: &stargazers.StargazersWorldmap{Points: []stargazers.WorldmapPoint{
			{Location: "Tokyo", Lat: 35.68, Lng: 139.75, Count: 3},
			{Location: "London", Lat: 51.5, Lng: -0.13, Count: 1},
		}},
	})
	got, h, err := stargazers.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	if h <= 0 {
		t.Fatalf("worldmap partial must report a positive height; got %d", h)
	}
	if !strings.Contains(got, "worldmap-countries") {
		t.Errorf("worldmap partial missing country base map:\n%s", got)
	}
	if !strings.Contains(got, "worldmap-markers") {
		t.Errorf("worldmap partial missing markers group:\n%s", got)
	}
	if !strings.Contains(got, "Stargazers origins") {
		t.Errorf("worldmap partial missing sub-header:\n%s", got)
	}
	if strings.Contains(got, "var(") {
		t.Errorf("worldmap partial must not emit CSS var() references")
	}
}

// TestPartial_ClassicTwoColumns asserts the classic chart renders the
// two upstream columns (cumulative Total + per-bucket New) as native SVG
// with day-of-month ticks plus month-boundary captions (#541), rather
// than the day-only stride-thinned labels of #508.
func TestPartial_ClassicTwoColumns(t *testing.T) {
	t.Parallel()
	got := renderPartial(t, "classic")
	for _, marker := range []string{
		`>Total stargazers</text>`,
		`>New stargazers per day</text>`,
		// Day-of-month ticks sit as bare `<text>` under each bar; the
		// first bar and any day-1 bar additionally carries a month
		// caption line (#541) in config_locale_datetime's abbreviated month.
		`>Apr</text>`,
		`>May</text>`,
	} {
		if !strings.Contains(got, marker) {
			t.Fatalf("classic partial missing %q:\n%s", marker, got)
		}
	}
	if strings.Contains(got, `class="stargazers-graph"`) {
		t.Fatalf("classic partial should not render graph svg:\n%s", got)
	}
	// #409 Phase B5 completion condition: no CSS var() color references
	// survive the native-SVG conversion (resvg cannot resolve them).
	if strings.Contains(got, "var(") {
		t.Fatalf("classic partial must not emit CSS var() references:\n%s", got)
	}
	// Two chart-bars columns (one per section).
	if n := strings.Count(got, `data-block="chart-bars"`); n != 2 {
		t.Fatalf("want 2 chart-bars columns, got %d:\n%s", n, got)
	}
	// New-stargazers column: Apr is the first bucket (cumulative 1 →
	// +1), May adds 2 (cumulative 3 → +2). The signed increment "+2"
	// must appear (#541 switched the Increments column to upstream's
	// `f(value, {sign:true})` shape).
	if !strings.Contains(got, `>+2</text>`) {
		t.Errorf("expected a +2 increment in the New column:\n%s", got)
	}
	// Total column: the second bar (May, cumulative 3) carries the
	// raw count, exercising the "label only when the value changed"
	// rule from writeClassicSection.
	if !strings.Contains(got, `>3</text>`) {
		t.Errorf("expected the Total column to label the changed cumulative count 3:\n%s", got)
	}
}

func TestPartial_GraphChart(t *testing.T) {
	t.Parallel()
	got := renderPartial(t, "graph")
	for _, marker := range []string{
		`class="stargazers-graph"`,
		`aria-label="Total stargazers graph"`,
		`aria-label="New stargazers per day graph"`,
		`stroke="#87ceeb"`,
		`>1 Apr<`,
		`>1 May<`,
	} {
		if !strings.Contains(got, marker) {
			t.Fatalf("graph partial missing %q:\n%s", marker, got)
		}
	}
	// Pin the upstream-equivalent dashed grid (#542): each chart emits
	// one vertical Y-axis line plus one row per Y tick (at least 2).
	if n := strings.Count(got, `stroke-dasharray="2,2"`); n < 6 {
		t.Errorf("graph partial should carry the horizontal dashed grid (>= 6 dashed lines for 2 charts), got %d:\n%s", n, got)
	}
}

// TestPartial_ChartistOutputIdenticalToGraph pins the deprecated-alias
// contract at the partial layer (#543). parseChartsType in stargazers.go
// already normalises `chartist` to `graph`; this guard goes the full
// Run → Partial round-trip so any
// future Partial branch on Result.Charts.Type would be caught before
// it reaches users. The Run pass is what feeds the normalised
// Charts.Type into Partial; constructing Result manually via
// renderPartial would skip parseChartsType and is not the realistic
// production path.
func TestPartial_ChartistOutputIdenticalToGraph(t *testing.T) {
	t.Parallel()

	runAndRender := func(t *testing.T, chartsType string) string {
		t.Helper()
		mux := mocks.NewGraphQLMux(t)
		data := singleRepo(mux, 2, `{"starredAt":"2026-05-02T00:00:00Z"},{"starredAt":"2026-04-01T00:00:00Z"}`)
		pc := mocks.NewPluginContext(
			t,
			mocks.WithGraphQL(mux),
			mocks.WithData(data),
			mocks.WithInputs(map[string]any{
				"user":                          "octocat",
				"plugin_stargazers":             true,
				"plugin_stargazers_charts_type": chartsType,
			}),
		)
		pc.Provider = dataprovidertest.FromData(data)
		out, err := stargazers.Plugin.Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("Run(%s): %v", chartsType, err)
		}
		r := out.(*stargazers.Result)
		data = plugins.NewData()
		data.SetPlugin("stargazers", r)
		got, _, err := stargazers.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
		if err != nil {
			t.Fatalf("Partial(%s): %v", chartsType, err)
		}
		return got
	}

	gotGraph := runAndRender(t, "graph")
	gotChartist := runAndRender(t, "chartist")
	if gotGraph != gotChartist {
		t.Fatalf("chartist partial output differs from graph output\ngraph:\n%s\n\nchartist:\n%s", gotGraph, gotChartist)
	}
}

func renderPartial(t *testing.T, chartsType string) string {
	t.Helper()
	data := plugins.NewData()
	data.SetPlugin("stargazers", &stargazers.Result{
		Mode: plugins.ModeUser,
		List: []stargazers.Stargazer{},
		Charts: stargazers.StargazersCharts{
			Type: chartsType,
			Series: []stargazers.ChartPoint{
				{Date: time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC), Count: 1, New: 1},
				{Date: time.Date(2026, 5, 1, 0, 0, 0, 0, time.UTC), Count: 3, New: 2},
			},
		},
	})
	got, _, err := stargazers.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	return got
}

// graphSeries mirrors the shape of the plugin-stargazers-graph sample:
// 14 daily points, small per-day increments (max 3), a flat tail.
func graphSeries() []stargazers.ChartPoint {
	news := []int{1, 0, 2, 1, 3, 2, 1, 0, 1, 2, 1, 1, 0, 0}
	start := time.Date(2026, 9, 25, 0, 0, 0, 0, time.UTC)
	total := 1832
	series := make([]stargazers.ChartPoint, len(news))
	for i, n := range news {
		total += n
		series[i] = stargazers.ChartPoint{Date: start.AddDate(0, 0, i), Count: total, New: n}
	}
	return series
}

type graphText struct {
	x, y    float64
	val     string
	anchor  string
	rotated bool
}

var (
	graphSVGRe  = regexp.MustCompile(`(?s)<svg class="stargazers-graph".*?</svg>`)
	graphTextRe = regexp.MustCompile(`<text x="([\d.]+)" y="([\d.]+)"[^>]*?text-anchor="(\w+)"[^>]*?(transform="[^"]*")?>([^<]*)</text>`)
	graphGridRe = regexp.MustCompile(`<line x1="32.0" y1="([\d.]+)" x2="466.0" y2="[\d.]+" stroke="rgba\(127, 127, 127, \.4\)"`)
	graphDotRe  = regexp.MustCompile(`<circle cx="([\d.]+)" cy="([\d.]+)"`)
)

func renderGraphCharts(t *testing.T) []string {
	t.Helper()
	data := plugins.NewData()
	data.SetPlugin("stargazers", &stargazers.Result{
		Mode:   plugins.ModeUser,
		List:   []stargazers.Stargazer{},
		Charts: stargazers.StargazersCharts{Type: "graph", Series: graphSeries()},
	})
	got, _, err := stargazers.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	charts := graphSVGRe.FindAllString(got, -1)
	if len(charts) != 2 {
		t.Fatalf("want 2 graph svgs, got %d", len(charts))
	}
	return charts
}

// extent approximates the horizontal span of a 10px label (~5.6px/char).
func (g graphText) extent() (float64, float64) {
	w := 5.6 * float64(len(g.val))
	switch g.anchor {
	case "end":
		return g.x - w, g.x
	case "start":
		return g.x, g.x + w
	}
	return g.x - w/2, g.x + w/2
}

func parseGraphTexts(svg string) []graphText {
	matches := graphTextRe.FindAllStringSubmatch(svg, -1)
	out := make([]graphText, 0, len(matches))
	for _, m := range matches {
		x, _ := strconv.ParseFloat(m[1], 64)
		y, _ := strconv.ParseFloat(m[2], 64)
		out = append(out, graphText{x: x, y: y, val: m[5], anchor: m[3], rotated: m[4] != ""})
	}
	return out
}

// TestPartial_GraphYTicksAreNiceIntegers pins d3's `ticks()` behaviour
// used by upstream's Graph.timeline: 1/2/5 x 10^k steps inside
// [low, high], each tick label sitting on its own grid line.
func TestPartial_GraphYTicksAreNiceIntegers(t *testing.T) {
	t.Parallel()
	charts := renderGraphCharts(t)
	want := [][]string{{"1845", "1840", "1835"}, {"3", "2", "1", "0"}}
	for ci, svg := range charts {
		var ticks []graphText
		for _, tx := range parseGraphTexts(svg) {
			if tx.x == 28.0 {
				ticks = append(ticks, tx)
			}
		}
		vals := make([]string, 0, len(ticks))
		for _, tk := range ticks {
			vals = append(vals, tk.val)
		}
		if !slices.Equal(vals, want[ci]) {
			t.Errorf("chart %d y ticks = %v, want %v", ci, vals, want[ci])
		}
		grid := graphGridRe.FindAllStringSubmatch(svg, -1)
		if len(grid) != len(ticks) {
			t.Fatalf("chart %d: %d grid lines for %d ticks", ci, len(grid), len(ticks))
		}
		for i, g := range grid {
			gy, _ := strconv.ParseFloat(g[1], 64)
			if math.Abs(ticks[i].y-4-gy) > 0.11 {
				t.Errorf("chart %d tick %q at y=%.1f is off its grid line y=%.1f", ci, ticks[i].val, ticks[i].y-4, gy)
			}
		}
	}
	// New chart: the point with value 2 (index 2) lies on the "2" grid line.
	grid := graphGridRe.FindAllStringSubmatch(charts[1], -1)
	dots := graphDotRe.FindAllStringSubmatch(charts[1], -1)
	if grid[1][1] != dots[2][2] {
		t.Errorf("value-2 point cy=%s differs from tick 2 line y=%s", dots[2][2], grid[1][1])
	}
}

// TestPartial_GraphLabelsDoNotCollide checks the data labels and rotated
// X labels keep a minimum horizontal gap and stay inside the viewport.
func TestPartial_GraphLabelsDoNotCollide(t *testing.T) {
	t.Parallel()
	for ci, svg := range renderGraphCharts(t) {
		var data, xs []graphText
		for _, tx := range parseGraphTexts(svg) {
			switch {
			case tx.rotated:
				xs = append(xs, tx)
			case tx.x != 28.0:
				data = append(data, tx)
			}
		}
		for name, set := range map[string][]graphText{"data": data, "x": xs} {
			for i := 1; i < len(set); i++ {
				_, prevR := set[i-1].extent()
				curL, _ := set[i].extent()
				if curL-prevR < 2 {
					t.Errorf("chart %d %s labels %q/%q overlap or touch", ci, name, set[i-1].val, set[i].val)
				}
			}
		}
		for _, d := range data {
			if d.y < 10 {
				t.Errorf("chart %d data label %q baseline y=%.1f is clipped by the viewport top", ci, d.val, d.y)
			}
		}
	}
}

func TestRun_PagesUntilChartStart(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC))

	var (
		mu    sync.Mutex
		calls []string
	)
	mux := mocks.NewGraphQLMux(t)
	mux.OnBody("RepositoriesStargazers", http.StatusOK, firstPages(
		firstPage("R_site", stargazersConnection(2, `{"starredAt":"2026-05-14T08:00:00Z","node":{"login":"dave"}}`, "")),
		firstPage("R_tool", stargazersConnection(8, `{"starredAt":"2026-05-14T09:00:00Z","node":{"login":"alice"}}`, "c1")),
	))
	mux.OnFunc("RepositoryStargazers", func(vars map[string]any) (int, string) {
		after, _ := vars["after"].(string)
		repo := vars["owner"].(string) + "/" + vars["name"].(string)
		mu.Lock()
		calls = append(calls, repo+"@"+after)
		mu.Unlock()
		switch repo + "@" + after {
		case "octo-org/tool@c1":
			return http.StatusOK, nextPage(stargazersConnection(9, `{"starredAt":"2026-05-13T09:00:00Z","node":{"login":"bob"}}`, "c2"))
		case "octo-org/tool@c2":
			return http.StatusOK, nextPage(stargazersConnection(9, `{"starredAt":"2026-05-12T00:00:00Z","node":{"login":"carol"}}`, "c3"))
		case "octo-org/tool@c3":
			return http.StatusOK, nextPage(stargazersConnection(9, `{"starredAt":"2026-05-11T23:59:59Z"}`, "c4"))
		}
		return http.StatusOK, `{"data":{"repository":null}}`
	})
	data := plugins.NewData()
	data.Computed.RepositoryList = []plugins.Repository{
		// The eighth star arrived after listing repositories, the ninth after page one.
		{NodeID: "R_tool", NameWithOwner: "octo-org/tool", Stars: 7},
		{NodeID: "R_site", NameWithOwner: "octo-org/site", Stars: 2},
		{NodeID: "R_empty", NameWithOwner: "octo-org/empty"},
	}
	pc := mocks.NewPluginContext(
		t,
		mocks.WithNow(clock),
		mocks.WithGraphQL(mux),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"user": "octo-org", "plugin_stargazers": true, "plugin_stargazers_days": 3}),
	)
	pc.Provider = dataprovidertest.FromData(data)
	out, err := stargazers.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	want := []string{"octo-org/tool@c1", "octo-org/tool@c2", "octo-org/tool@c3"}
	if !slices.Equal(calls, want) {
		t.Errorf("queries = %v, want %v", calls, want)
	}
	r := out.(*stargazers.Result)
	if r.Skipped || r.Mode != plugins.ModeUser || len(r.Charts.Series) != 3 {
		t.Fatalf("Result = %+v, want an unskipped 3-day user series", r)
	}
	series := r.Charts.Series
	for idx, want := range []stargazers.ChartPoint{{Count: 7, New: 1}, {Count: 8, New: 1}, {Count: 10, New: 2}} {
		if series[idx].Count != want.Count || series[idx].New != want.New {
			t.Errorf("bucket %s = %+v, want Count=%d New=%d", series[idx].Date.Format("2006-01-02"), series[idx], want.Count, want.New)
		}
	}
}

// TestRun_BatchesFirstPages checks the first stargazers page of the
// starred repositories is read ten repositories a query, leaving out
// those without stars.
func TestRun_BatchesFirstPages(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC))

	var batches []int
	mux := mocks.NewGraphQLMux(t)
	mux.OnFunc("RepositoriesStargazers", func(vars map[string]any) (int, string) {
		ids := vars["ids"].([]any)
		batches = append(batches, len(ids))
		nodes := make([]string, len(ids))
		for idx, id := range ids {
			nodes[idx] = firstPage(id.(string), stargazersConnection(1, `{"starredAt":"2026-05-14T09:00:00Z"}`, ""))
		}
		return http.StatusOK, firstPages(nodes...)
	})
	data := plugins.NewData()
	for idx := range 12 {
		number := strconv.Itoa(idx)
		data.Computed.RepositoryList = append(
			data.Computed.RepositoryList,
			plugins.Repository{NodeID: "R_" + number, NameWithOwner: "octocat/starred" + number, Stars: 1},
			plugins.Repository{NodeID: "R_empty" + number, NameWithOwner: "octocat/empty" + number},
		)
	}
	pc := mocks.NewPluginContext(
		t,
		mocks.WithNow(clock),
		mocks.WithGraphQL(mux),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"user": "octocat", "plugin_stargazers": true}),
	)
	pc.Provider = dataprovidertest.FromData(data)
	out, err := stargazers.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if want := []int{10, 2}; !slices.Equal(batches, want) {
		t.Errorf("repositories per query = %v, want %v", batches, want)
	}
	series := out.(*stargazers.Result).Charts.Series
	if last := series[len(series)-1]; last.Count != 12 || last.New != 12 {
		t.Errorf("last bucket = %+v, want Count=12 New=12", last)
	}
}

// TestRun_FetchErrorSkips checks a failed first or following stargazers
// page skips the section and records a retryable error.
func TestRun_FetchErrorSkips(t *testing.T) {
	t.Parallel()
	const failure = `{"errors":[{"message":"boom"}]}`
	for name, first := range map[string]string{
		"first page":     failure,
		"following page": firstPages(firstPage("R_hello", stargazersConnection(1, `{"starredAt":"2026-05-14T09:00:00Z"}`, "c1"))),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			mux := mocks.NewGraphQLMux(t)
			data := singleRepo(mux, 1, "")
			mux.OnBody("RepositoriesStargazers", http.StatusOK, first)
			mux.OnBody("RepositoryStargazers", http.StatusOK, failure)
			pc := mocks.NewPluginContext(
				t,
				mocks.WithNow(mocks.FixedClock(time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC))),
				mocks.WithGraphQL(mux),
				mocks.WithData(data),
				mocks.WithInputs(map[string]any{"user": "octocat", "plugin_stargazers": true}),
			)
			pc.Provider = dataprovidertest.FromData(data)
			out, err := stargazers.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			if r := out.(*stargazers.Result); !r.Skipped {
				t.Errorf("Result = %+v, want Skipped", r)
			}
			if len(data.SnapshotErrors()) == 0 {
				t.Error("want a recorded error")
			}
		})
	}
}

// TestRun_RepositoryModeChartsTheTargetRepository checks the repository
// template draws the chart from the target repository's stargazers.
func TestRun_RepositoryModeChartsTheTargetRepository(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC))

	mux := mocks.NewGraphQLMux(t)
	data := singleRepo(mux, 4, `{"starredAt":"2026-05-14T09:00:00Z"}`)
	data.Repo = &plugins.Repo{Owner: "octocat", Name: "hello-world"}
	pc := mocks.NewPluginContext(
		t,
		mocks.WithNow(clock),
		mocks.WithGraphQL(mux),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"user": "octocat", "plugin_stargazers": true}),
	)
	pc.Provider = dataprovidertest.FromData(data)
	out, err := stargazers.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*stargazers.Result)
	if r.Skipped || r.Mode != plugins.ModeRepo || len(r.Charts.Series) != 14 {
		t.Fatalf("Result = %+v, want an unskipped 14-day repo series", r)
	}
	if last := r.Charts.Series[13]; last.Count != 4 || last.New != 1 {
		t.Errorf("last bucket = %+v, want Count=4 New=1", last)
	}
}

// TestRun_DaysZeroReadsProviderProfile checks `plugin_stargazers_days=0`
// takes the account's creation date from the data provider's profile,
// which is where a normal run holds it.
func TestRun_DaysZeroReadsProviderProfile(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC))

	mux := mocks.NewGraphQLMux(t)
	data := singleRepo(mux, 1, `{"starredAt":"2026-05-14T09:00:00Z"}`)
	provider := dataprovidertest.NewCountingMock()
	provider.ProfileFn = func(context.Context) (*plugins.Profile, error) {
		return &plugins.Profile{Kind: plugins.ProfileKindUser, User: &plugins.User{CreatedAt: time.Date(2026, 4, 4, 0, 0, 0, 0, time.UTC)}}, nil
	}
	provider.RepositoriesFn = func(context.Context) ([]plugins.Repository, error) {
		return data.Computed.RepositoryList, nil
	}
	pc := mocks.NewPluginContext(
		t,
		mocks.WithNow(clock),
		mocks.WithGraphQL(mux),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"user": "octocat", "plugin_stargazers": true, "plugin_stargazers_days": 0}),
	)
	pc.Provider = provider
	out, err := stargazers.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if series := out.(*stargazers.Result).Charts.Series; len(series) != 40 {
		t.Errorf("Series len = %d, want 40 days from the profile's creation date", len(series))
	}
}

// TestRun_TotalBelowFetchedStargazers checks a repository total read
// before a new star was given does not push earlier days below zero:
// the series ends at the stargazers fetched.
func TestRun_TotalBelowFetchedStargazers(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC))

	mux := mocks.NewGraphQLMux(t)
	data := singleRepo(mux, 1, `{"starredAt":"2026-05-14T09:00:00Z"},{"starredAt":"2026-05-14T08:00:00Z"}`)
	pc := mocks.NewPluginContext(
		t,
		mocks.WithNow(clock),
		mocks.WithGraphQL(mux),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"user": "octocat", "plugin_stargazers": true}),
	)
	pc.Provider = dataprovidertest.FromData(data)
	out, err := stargazers.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	series := out.(*stargazers.Result).Charts.Series
	if first := series[0]; first.Count != 0 {
		t.Errorf("first bucket = %+v, want Count=0", first)
	}
	if last := series[len(series)-1]; last.Count != 2 || last.New != 2 {
		t.Errorf("last bucket = %+v, want Count=2 New=2", last)
	}
}

// hiddenStargazersPage returns a REST stargazers page of count entries,
// each starred at starredAt.
func hiddenStargazersPage(count int, starredAt string) string {
	entries := make([]string, count)
	for idx := range entries {
		entries[idx] = `{"starred_at":"` + starredAt + `","user":{"login":"fan` + strconv.Itoa(idx) + `"}}`
	}
	return "[" + strings.Join(entries, ",") + "]"
}

// TestRun_HiddenRepositoryReadsRESTByID checks a private repository
// whose name is hidden has its stargazers read through REST by its ID,
// page by page, with the star media type that carries starred_at.
func TestRun_HiddenRepositoryReadsRESTByID(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC))

	rest := mocks.NewRESTMux(t)
	rest.OnFunc("/repositories/42/stargazers", func(req *http.Request) (int, string, http.Header) {
		if got := req.Header.Get("Accept"); got != "application/vnd.github.star+json" {
			t.Errorf("Accept = %q, want the star media type", got)
		}
		switch req.URL.Query().Get("page") {
		case "1":
			return http.StatusOK, hiddenStargazersPage(100, "2026-01-01T00:00:00Z"), nil
		case "2":
			return http.StatusOK, hiddenStargazersPage(1, "2026-05-14T09:00:00Z"), nil
		}
		return http.StatusOK, "[]", nil
	})
	data := plugins.NewData()
	data.Computed.RepositoryList = []plugins.Repository{{Hidden: &plugins.HiddenRepository{ID: "42"}, Stars: 101}}
	pc := mocks.NewPluginContext(
		t,
		mocks.WithNow(clock),
		mocks.WithGraphQL(mocks.NewGraphQLMux(t)),
		mocks.WithREST(rest),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"user": "octocat", "plugin_stargazers": true}),
	)
	pc.Provider = dataprovidertest.FromData(data)
	out, err := stargazers.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if calls := rest.Calls("/repositories/42/stargazers"); calls != 2 {
		t.Errorf("REST calls = %d, want 2 pages", calls)
	}
	r := out.(*stargazers.Result)
	if r.Skipped {
		t.Fatalf("Result = %+v, want unskipped", r)
	}
	if last := r.Charts.Series[len(r.Charts.Series)-1]; last.Count != 101 || last.New != 1 {
		t.Errorf("last bucket = %+v, want Count=101 New=1", last)
	}
}

// TestRun_HiddenRepositoryErrorHidesID checks a failed REST page of a
// hidden repository skips the section with an error that names neither
// the repository nor its ID.
func TestRun_HiddenRepositoryErrorHidesID(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repositories/42/stargazers", http.StatusInternalServerError, `{"message":"boom"}`)
	data := plugins.NewData()
	data.Computed.RepositoryList = []plugins.Repository{{Hidden: &plugins.HiddenRepository{ID: "42"}, Stars: 1}}
	pc := mocks.NewPluginContext(
		t,
		mocks.WithGraphQL(mocks.NewGraphQLMux(t)),
		mocks.WithREST(rest),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"user": "octocat", "plugin_stargazers": true}),
	)
	pc.Provider = dataprovidertest.FromData(data)
	out, err := stargazers.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if r := out.(*stargazers.Result); !r.Skipped {
		t.Errorf("Result = %+v, want Skipped", r)
	}
	errs := data.SnapshotErrors()
	if len(errs) == 0 {
		t.Fatal("want a recorded error")
	}
	for _, recorded := range errs {
		if strings.Contains(recorded.Error(), "42") {
			t.Errorf("error %q names the hidden repository's ID", recorded)
		}
	}
}

// TestRun_DisabledSkipsInEveryMode asserts the plugin_stargazers input
// gates both modes, as upstream returns before any work when
// q.stargazers is off: repository mode used to return its stub result
// unskipped, and user mode reported the GraphQL client unavailable.
func TestRun_DisabledSkipsInEveryMode(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name     string
		repo     bool
		enabled  bool
		skipped  bool
		wantMode string
	}{
		{name: "repository disabled", repo: true, skipped: true, wantMode: plugins.ModeRepo},
		{name: "repository enabled", repo: true, enabled: true, wantMode: plugins.ModeRepo},
		{name: "user disabled", skipped: true, wantMode: plugins.ModeUser},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := plugins.NewData()
			if tc.repo {
				data.SetRepo(&plugins.Repo{})
			}
			pc := mocks.NewPluginContext(t,
				mocks.WithGraphQL(mocks.NewGraphQLMux(t)),
				mocks.WithData(data),
				mocks.WithInputs(map[string]any{"user": "octocat", "plugin_stargazers": tc.enabled}),
			)
			pc.Provider = dataprovidertest.FromData(data)
			out, err := stargazers.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			r := out.(*stargazers.Result)
			if r.Skipped != tc.skipped || r.Mode != tc.wantMode {
				t.Fatalf("Skipped=%v Mode=%q, want Skipped=%v Mode=%q", r.Skipped, r.Mode, tc.skipped, tc.wantMode)
			}
			if tc.skipped && r.SkippedReason != plugins.SkipReasonDisabled {
				t.Errorf("SkippedReason = %q, want %q", r.SkippedReason, plugins.SkipReasonDisabled)
			}
		})
	}
}

func TestRun_UnlistedStars(t *testing.T) {
	t.Parallel()
	for _, sample := range []struct {
		name       string
		page       string
		worldmap   bool
		wantLabel  string
		wantSeries bool
		wantMap    bool
	}{
		{"empty connection", firstPage("R_other", stargazersConnection(0, "", "")), true, "9 stars · History unavailable", false, false},
		{"empty list with count", firstPage("R_other", stargazersConnection(2, "", "")), true, "9 stars · History unavailable", false, false},
		{"missing node", "null", false, "9 stars · History unavailable", false, false},
		{"some visible", firstPage("R_other", stargazersConnection(2, `{"starredAt":"2026-05-14T09:00:00Z","node":{"location":"Tokyo"}},{"starredAt":"2026-05-13T09:00:00Z"}`, "")), true, "9 stars in total · History available for 2", true, true},
		{"no locations", firstPage("R_other", stargazersConnection(2, `{"starredAt":"2026-05-14T09:00:00Z"},{"starredAt":"2026-05-13T09:00:00Z"}`, "")), true, "9 stars in total · History available for 2", true, false},
		{"outside window", firstPage("R_other", stargazersConnection(2, `{"starredAt":"2026-01-01T09:00:00Z"}`, "")), false, "9 stars in total · History available for 2", true, false},
	} {
		t.Run(sample.name, func(t *testing.T) {
			t.Parallel()
			mux := mocks.NewGraphQLMux(t)
			mux.OnBody("RepositoriesStargazers", http.StatusOK, firstPages(
				firstPage("R_tool", stargazersConnection(0, "", "")), sample.page,
			))
			data := plugins.NewData()
			data.Computed.RepositoryList = []plugins.Repository{
				{NodeID: "R_tool", NameWithOwner: "org/tool", Stars: 7},
				{NodeID: "R_other", NameWithOwner: "org/other", Stars: 2},
			}
			pc := mocks.NewPluginContext(t, mocks.WithGraphQL(mux), mocks.WithData(data),
				mocks.WithNow(mocks.FixedClock(time.Date(2026, 5, 14, 10, 0, 0, 0, time.UTC))),
				mocks.WithInputs(map[string]any{"plugin_stargazers": true, "plugin_stargazers_worldmap": sample.worldmap}))
			pc.Provider = dataprovidertest.FromData(data)
			out, err := stargazers.Plugin.Run(t.Context(), pc)
			if err != nil {
				t.Fatal(err)
			}
			result := out.(*stargazers.Result)
			series := result.Charts.Series
			if sample.wantSeries {
				if result.Charts.Unlisted != 7 || len(series) != 14 || series[13].Count != 2 {
					t.Fatalf("expected the chart to cover only two listed stars, got %+v", result.Charts)
				}
			} else if result.Charts.Unlisted != 9 || len(series) != 0 {
				t.Fatalf("unexpected history for unlisted stars: %+v", result.Charts)
			}
			if (result.Worldmap != nil) != sample.wantMap {
				t.Fatalf("worldmap = %+v", result.Worldmap)
			}
			data.SetPlugin(stargazers.Name, result)
			svg, height, err := stargazers.Partial(t.Context(), &templates.PartialContext{Data: data})
			if err != nil || height <= 0 || !strings.Contains(svg, sample.wantLabel) || strings.Contains(svg, "Total stargazers") != sample.wantSeries {
				t.Fatalf("expected %q and chart=%t, height=%d, err=%v", sample.wantLabel, sample.wantSeries, height, err)
			}
		})
	}
}
