package stargazers

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/mjun0812/github-metrics/internal/locale"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/templates/chrome"
	"github.com/mjun0812/github-metrics/internal/templates/classic/partials"
)

func init() {
	partials.Register("plugin."+Name, Partial)
}

// starOcticon is the upstream `<%- octicon "star" %>` 16x16 path used
// in the stargazers section header (EJS line 4).
const starOcticon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path fill-rule="evenodd" d="M8 .25a.75.75 0 01.673.418l1.882 3.815 4.21.612a.75.75 0 01.416 1.279l-3.046 2.97.719 4.192a.75.75 0 01-1.088.791L8 12.347l-3.766 1.98a.75.75 0 01-1.088-.79l.72-4.194L.818 6.374a.75.75 0 01.416-1.28l4.21-.611L7.327.668A.75.75 0 018 .25zm0 2.445L6.615 5.5a.75.75 0 01-.564.41l-3.097.45 2.24 2.184a.75.75 0 01.216.664l-.528 3.084 2.769-1.456a.75.75 0 01.698 0l2.77 1.456-.53-3.084a.75.75 0 01.216-.664l2.24-2.183-3.096-.45a.75.75 0 01-.564-.41L8 2.694v.001z"></path></svg>`

// Native-SVG layout metrics for the classic two-column / graph section.
const (
	chartColumns      = 2
	chartColumnPad    = 8.0  // `.chart { padding: 0 8px }`
	chartMarginBottom = 16.0 // `.margin-bottom { margin-bottom: 16px }`
	graphHeight       = 180.0
)

// bgLevel maps a 0..1 share to the contribution-graph L{1..4} ramp via
// Math.ceil(p/0.25) (matching upstream's per-bar color).
func bgLevel(p float64) int {
	if p <= 0 {
		return 1
	}
	lvl := int(math.Ceil(p / 0.25))
	if lvl < 1 {
		lvl = 1
	}
	if lvl > 4 {
		lvl = 4
	}
	return lvl
}

// Partial renders the classic SVG fragment for the stargazers plugin as
// native SVG (#409 Phase B5). Mirrors upstream
// org_repo/source/templates/classic/partials/stargazers.ejs.
//
// Output: a `<g data-section="stargazers">` anchor wrapping a
// nested `<svg>`. The star-octicon section header sits above either:
//
//   - classic: two side-by-side `.chart-bars` columns rendered as native
//     `<rect>` bars for cumulative totals and new stars. Short windows
//     show daily bars and month captions. Longer windows thin the ticks
//     and group consecutive days when daily bars no longer fit; or
//   - graph: two stacked native line/area charts (`stargazers-graph`).
//
// Returns the markup and the pixel height it consumes.
func Partial(_ context.Context, pc *templates.PartialContext) (string, int, error) {
	raw, ok := pc.Data.GetPlugin(Name)
	if !ok || raw == nil {
		return "", 0, nil
	}
	r, ok := raw.(*Result)
	if !ok || r == nil || r.Skipped {
		return "", 0, nil
	}
	series := r.Charts.Series
	hasChart := len(series) > 0
	hasWorldmap := r.Worldmap != nil
	if !hasChart && !hasWorldmap && len(r.List) == 0 && r.Charts.Unlisted == 0 {
		return "", 0, nil
	}

	header, hh := chrome.SVGSectionHeader(starOcticon, "Stargazers")

	var body strings.Builder
	body.WriteString(header)

	height := hh
	if unlisted := r.Charts.Unlisted; unlisted > 0 {
		label := fmt.Sprintf("%d star%s · History unavailable", unlisted, pluginutil.Plural(unlisted))
		if hasChart {
			listed := series[len(series)-1].Count
			label = fmt.Sprintf("%d stars in total · History available for %d", listed+unlisted, listed)
		}
		notice, pitch := chrome.SVGSubHeader(chrome.CardWidth/2, height, chrome.CardWidth-20, label)
		body.WriteString(notice)
		height += pitch
	}
	dateLocale := plugins.DateTimeLocaleOf(pc.Data)
	if hasChart {
		if r.Charts.Type == chartsTypeGraph {
			height = writeGraphSection(&body, series, dateLocale, height)
		} else {
			height = writeClassicSection(&body, series, dateLocale, height)
		}
	}
	if hasWorldmap {
		height = writeWorldmapSection(&body, r.Worldmap, height)
	}
	return chrome.WrapSection("stargazers", int(height), body.String()), int(height), nil
}

// dropFirstCaption reports whether the first bar's month caption would
// overlap the next one, which happens when the chart starts a few days
// before a month boundary. The later caption names the month most of the
// chart shows, so it is the one kept.
func dropFirstCaption(bars []chrome.VBar, span float64) bool {
	if len(bars) == 0 || bars[0].Caption == "" {
		return false
	}
	for idx := 1; idx < len(bars); idx++ {
		if bars[idx].Caption != "" {
			room := float64(idx) * span
			return room < (chrome.VBarTextWidth(bars[0].Caption)+chrome.VBarTextWidth(bars[idx].Caption))/2
		}
	}
	return false
}

// writeClassicSection lays the two chart-bars columns out side by side
// starting at y=top and returns the total section height (including the
// bottom margin). Column values are normalised independently, matching
// upstream's `(value-min)/(max-min)` ramp.
func writeClassicSection(b *strings.Builder, series []ChartPoint, dateLocale locale.DateTime, top float64) float64 {
	colW := float64(chrome.CardWidth) / chartColumns
	innerW := colW - 2*chartColumnPad
	// A bar needs less space than a two-digit day tick.
	dense := len(series) > int(innerW/chrome.VBarLabelPitch)
	incrementTitle := "New stargazers per day"
	dateRange := ""
	if dense {
		dateRange = dateLocale.Medium(series[0].Date.UTC()) + " – " + dateLocale.Medium(series[len(series)-1].Date.UTC())
	}
	if capacity := int(innerW / chrome.VBarMinPitch); len(series) > capacity {
		series = groupClassicDays(series, capacity)
		incrementTitle = "New stargazers per period"
	}

	totals, news := chartValues(series)
	prevTotal := 0
	totalBars := buildColumnBars(totals, func(cur int) string {
		if cur == prevTotal {
			return ""
		}
		prevTotal = cur
		return partials.FormatCount(int64(cur))
	})
	newBars := buildColumnBars(news, func(cur int) string {
		if cur == 0 {
			return ""
		}
		return "+" + partials.FormatCount(int64(cur))
	})

	last := len(series) - 1
	for idx, point := range series {
		date := point.Date.UTC()
		label, caption := "", ""
		if dense {
			// Space four ticks across the full window, including both end bars.
			if idx == 0 || idx == last/3 || idx == 2*last/3 || idx == last {
				label, caption = dateLocale.MonthDay(date), strconv.Itoa(date.Year())
			}
		} else {
			label = strconv.Itoa(date.Day())
			if idx == 0 || date.Day() == 1 {
				caption = dateLocale.MonthAbbreviated(date.Month())
			}
		}
		totalBars[idx].Label, newBars[idx].Label = label, label
		totalBars[idx].Caption, newBars[idx].Caption = caption, caption
	}
	if !dense && dropFirstCaption(totalBars, innerW/float64(len(series))) {
		totalBars[0].Caption, newBars[0].Caption = "", ""
	}

	subMk0, subH := chrome.SVGSubHeader(colW*0.5, top, innerW, "Total stargazers")
	subMk1, _ := chrome.SVGSubHeader(colW*1.5, top, innerW, incrementTitle)
	b.WriteString(subMk0)
	b.WriteString(subMk1)

	barsTop := top + subH
	bars0, h0 := chrome.SVGVBars(chartColumnPad, barsTop, innerW, totalBars)
	bars1, h1 := chrome.SVGVBars(colW+chartColumnPad, barsTop, innerW, newBars)
	b.WriteString(bars0)
	b.WriteString(bars1)

	bottom := barsTop + max(h0, h1)
	if dense {
		bottom += 16
		b.WriteString(chrome.SVGText(colW, bottom, dateRange, chrome.SVGTextOpts{
			Size: 10, Fill: "#666666", Anchor: "middle",
		}))
	}
	return bottom + chartMarginBottom
}

// groupClassicDays divides the full window into near-equal consecutive
// periods. Each bar uses the closing total and sums the new stars in its period.
func groupClassicDays(series []ChartPoint, count int) []ChartPoint {
	groups := make([]ChartPoint, count)
	for idx := range groups {
		start := idx * len(series) / count
		end := (idx + 1) * len(series) / count
		group := series[end-1]
		group.New = 0
		for _, point := range series[start:end] {
			group.New += point.New
		}
		groups[idx] = group
	}
	return groups
}

// buildColumnBars scales bar heights and colors to the column's own range.
func buildColumnBars(values []int, valueFn func(int) string) []chrome.VBar {
	minV, maxV := values[0], values[0]
	for _, v := range values[1:] {
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	denom := maxV - minV
	if denom == 0 {
		denom = 1
	}

	bars := make([]chrome.VBar, len(values))
	for idx, value := range values {
		share := 0.05 + 0.95*float64(value-minV)/float64(denom)
		bars[idx] = chrome.VBar{
			Value: valueFn(value),
			Share: share,
			Level: bgLevel(share),
		}
	}
	return bars
}

func chartValues(series []ChartPoint) ([]int, []int) {
	totals := make([]int, len(series))
	news := make([]int, len(series))
	for i, pt := range series {
		totals[i] = pt.Count
		news[i] = pt.New
	}
	return totals, news
}

// writeGraphSection stacks the two native line/area charts (each with its
// centered `<h3>` sub-title) starting at y=top and returns the total
// section height (including the bottom margin).
func writeGraphSection(b *strings.Builder, series []ChartPoint, dateLocale locale.DateTime, top float64) float64 {
	totals, news := chartValues(series)
	center := float64(chrome.CardWidth) / 2
	maxW := float64(chrome.CardWidth) - 2*chartColumnPad

	y := top
	m, subH := chrome.SVGSubHeader(center, y, maxW, "Total stargazers")
	b.WriteString(m)
	y += subH
	writeGraphChart(b, series, dateLocale, totals, slices.Min(totals), "Total stargazers graph", y)
	y += graphHeight

	m2, _ := chrome.SVGSubHeader(center, y, maxW, "New stargazers per day")
	b.WriteString(m2)
	y += subH
	writeGraphChart(b, series, dateLocale, news, 0, "New stargazers per day graph", y)
	y += graphHeight

	return y + chartMarginBottom
}

// writeGraphChart renders one native line/area chart as a positioned
// nested `<svg>` at y=yOffset. The 480x180 viewBox is unchanged; only the
// vertical placement inside the section is set by yOffset. low is the
// Y-axis lower bound: the series minimum for the cumulative chart and 0
// for the increments chart, matching upstream's `Graph.timeline` options.
func writeGraphChart(b *strings.Builder, series []ChartPoint, dateLocale locale.DateTime, values []int, low int, label string, yOffset float64) {
	const (
		width  = 480.0
		height = graphHeight
		left   = 32.0
		top    = 22.0
		right  = 14.0
		bottom = 54.0
	)
	plotW := width - left - right
	plotH := height - top - bottom
	minV, maxV := low, slices.Max(values)
	denom := maxV - minV
	if denom == 0 {
		denom = 1
	}

	points := make([][2]float64, len(series))
	for i := range series {
		x := left + plotW/2
		if len(series) > 1 {
			x = left + plotW*float64(i)/float64(len(series)-1)
		}
		y := top + plotH - plotH*float64(values[i]-minV)/float64(denom)
		points[i] = [2]float64{x, y}
	}

	// Thin out per-point labels so they don't overlap. Upstream labels
	// only the D3 axis ticks; here every stride-th point is labelled so
	// adjacent labels keep at least minLabelGap px between their anchors.
	const minLabelGap = 36.0
	stride := 1
	if len(series) > 1 {
		stride = int(math.Ceil(minLabelGap / (plotW / float64(len(series)-1))))
	}
	labelAt := func(i int) bool { return i%stride == 0 }

	fmt.Fprintf(b, `<svg class="stargazers-graph" xmlns="http://www.w3.org/2000/svg" width="480" height="180" viewBox="0 0 480 180" x="0" y="%.0f" role="img" aria-label="%s">`, yOffset, partials.EscapeXML(label))
	// Vertical Y axis (left dashed) + bottom solid baseline, matching
	// upstream's faint grey rgba(127,127,127) axis colors.
	fmt.Fprintf(b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="rgba(127, 127, 127, .4)" stroke-dasharray="2,2"></line>`, left, top, left, top+plotH)
	fmt.Fprintf(b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="rgba(127, 127, 127, .8)"></line>`, left, top+plotH, left+plotW, top+plotH)

	// Horizontal dashed grid (#542): one row per Y tick. Ticks follow
	// d3's `ticks()` as used by upstream's `Graph.timeline`: 1/2/5 x 10^k
	// steps inside [min, max], so each label sits exactly on its grid line.
	for _, val := range yTicks(minV, maxV, int(math.Round(height/50))) {
		y := top + plotH - plotH*float64(val-minV)/float64(denom)
		fmt.Fprintf(b, `<line x1="%.1f" y1="%.1f" x2="%.1f" y2="%.1f" stroke="rgba(127, 127, 127, .4)" stroke-dasharray="2,2"></line>`, left, y, left+plotW, y)
		fmt.Fprintf(b, `<text x="%.1f" y="%.1f" fill="rgba(127, 127, 127, .8)" text-anchor="end" font-size="10">%d</text>`, left-4, y+4, val)
	}

	// Area fill first so the line + markers paint on top of it.
	b.WriteString(`<path d="`)
	writeAreaPath(b, points, top+plotH)
	b.WriteString(`" fill="rgba(88, 166, 255, .1)"></path>`)
	b.WriteString(`<path d="`)
	writeLinePath(b, points)
	b.WriteString(`" fill="transparent" stroke="#87ceeb" stroke-width="2"></path>`)

	for i := range series {
		p := points[i]
		fmt.Fprintf(b, `<circle cx="%.1f" cy="%.1f" r="2" fill="#106cbc"></circle>`, p[0], p[1])
		if labelAt(i) {
			anchor := "middle"
			if i == 0 {
				anchor = "start"
			} else if i == len(series)-1 {
				anchor = "end"
			}
			fmt.Fprintf(b, `<text x="%.1f" y="%.1f" fill="rgba(127, 127, 127, .8)" text-anchor="%s" font-size="10">%d</text>`, p[0], p[1]-6, anchor, values[i])
		}
	}
	// X-axis date labels rotated -45deg around their anchor to avoid
	// overlap (same approach as upstream's D3 `rotate(-45)` tick text).
	for i, pt := range series {
		if !labelAt(i) {
			continue
		}
		p := points[i]
		label := dateLocale.MonthDay(pt.Date.UTC())
		ly := top + plotH + 12
		fmt.Fprintf(b, `<text x="%.1f" y="%.1f" fill="rgba(127, 127, 127, .8)" text-anchor="end" font-size="10" transform="rotate(-45 %.1f %.1f)">%s</text>`, p[0], ly, p[0], ly, label)
	}
	b.WriteString(`</svg>`)
}

// yTicks returns integer tick values in [lo, hi] using d3-array's
// `ticks(lo, hi, count)` step rule (1, 2 or 5 x 10^k), with the step
// floored at 1 because the plotted values are counts. Ticks are listed
// from hi down to lo, the order the grid is drawn top to bottom.
func yTicks(lo, hi, count int) []int {
	if hi <= lo || count < 1 {
		return []int{hi}
	}
	raw := float64(hi-lo) / float64(count)
	power := math.Pow(10, math.Floor(math.Log10(raw)))
	factor := 1.0
	switch err := raw / power; {
	case err >= math.Sqrt(50):
		factor = 10
	case err >= math.Sqrt(10):
		factor = 5
	case err >= math.Sqrt(2):
		factor = 2
	}
	step := max(int(factor*power), 1)
	var ticks []int
	for v := hi / step * step; v >= lo; v -= step {
		ticks = append(ticks, v)
	}
	return ticks
}

func writeLinePath(b *strings.Builder, points [][2]float64) {
	for i, p := range points {
		cmd := "L"
		if i == 0 {
			cmd = "M"
		}
		fmt.Fprintf(b, `%s%.1f,%.1f`, cmd, p[0], p[1])
	}
}

func writeAreaPath(b *strings.Builder, points [][2]float64, baseline float64) {
	if len(points) == 0 {
		return
	}
	writeLinePath(b, points)
	for i := len(points) - 1; i >= 0; i-- {
		fmt.Fprintf(b, `L%.1f,%.1f`, points[i][0], baseline)
	}
	b.WriteString(`Z`)
}
