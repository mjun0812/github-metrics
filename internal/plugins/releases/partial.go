package releases

import (
	"context"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/templates/chrome"
	"github.com/mjun0812/github-metrics/internal/templates/classic/partials"
)

func init() {
	partials.Register("plugin."+Name, Partial)
}

// downloadOcticon is the primer/octicon "download" 16x16 glyph.
const downloadOcticon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path d="M2.75 14A1.75 1.75 0 0 1 1 12.25v-2.5a.75.75 0 0 1 1.5 0v2.5c0 .138.112.25.25.25h10.5a.25.25 0 0 0 .25-.25v-2.5a.75.75 0 0 1 1.5 0v2.5A1.75 1.75 0 0 1 13.25 14Z"></path><path d="M7.25 7.689V2a.75.75 0 0 1 1.5 0v5.689l1.97-1.969a.749.749 0 1 1 1.06 1.06l-3.25 3.25a.749.749 0 0 1-1.06 0L4.22 6.78a.749.749 0 1 1 1.06-1.06l1.97 1.969Z"></path></svg>`

// The values of plugin_releases_sections.
const (
	SectionCharts       = "charts"
	SectionRepositories = "repositories"
)

// Layout of the section. Table numbers sit centered in their columns,
// so a wider fallback font spreads them both ways instead of
// overflowing; names and tags are truncated to their column's width
// less the ~14% a viewer's fallback font can add (textSafety).
const (
	inset      = 5.0
	textSafety = 1.14
	// gapPitch separates the table from what is above it.
	gapPitch = 6.0

	chartColumnPad    = 8.0
	chartMarginBottom = 16.0

	labelFont  = 12.0
	labelFill  = "#959da5"
	labelPitch = 16.0
	// bodyFont is the size chrome.SVGText draws at by default.
	bodyFont = 14.0
	// baselineRatio places a baseline below the middle of its row, as a
	// share of the font size.
	baselineRatio = 0.32

	nameWidth       = 190.0
	releasesCenter  = 245.0
	downloadsCenter = 325.0
	latestCenter    = 420.0
	latestWidth     = 100.0
)

// Partial renders the classic SVG section: a chip row with the totals,
// then the blocks plugin_releases_sections names: the two monthly
// charts, and the table of the plugin_releases_display_limit most
// downloaded repositories. Nothing is drawn without a download.
func Partial(_ context.Context, pc *templates.PartialContext) (string, int, error) {
	raw, ok := pc.Data.GetPlugin(Name)
	if !ok {
		return "", 0, nil
	}
	result, ok := raw.(*Result)
	if !ok || result == nil || result.Skipped || result.Total.Downloads == 0 {
		return "", 0, nil
	}
	var body strings.Builder
	header, y := chrome.SVGSectionHeader(downloadOcticon, "Release downloads")
	body.WriteString(header)

	chips, chipsHeight := chrome.SVGChipFlow(inset, y, chrome.CardWidth-inset, []string{
		partials.FormatCount(int64(result.Total.Downloads)) + " download" + pluginutil.Plural(result.Total.Downloads),
		partials.FormatCount(int64(result.Total.Releases)) + " release" + pluginutil.Plural(result.Total.Releases),
		partials.FormatCount(int64(result.Total.Repositories)) + " " + plural(result.Total.Repositories, "repository", "repositories"),
	})
	body.WriteString(chips)
	y += chipsHeight

	sections := pluginutil.ReadCSV(pc.Inputs, "plugin_releases_sections")
	if len(sections) == 0 {
		sections = pluginutil.DefaultCSV("plugin_releases_sections")
	}
	showCharts := slices.Contains(sections, SectionCharts)
	if showCharts {
		y = writeCharts(&body, y, result.Months)
	}
	var rows []RepositoryDownloads
	if slices.Contains(sections, SectionRepositories) {
		limit := pluginutil.ReadIntDefault(pc.Inputs, "plugin_releases_display_limit")
		rows = result.Repositories[:min(limit, len(result.Repositories))]
	}
	switch {
	case len(rows) > 0:
		y = writeTable(&body, y+gapPitch, rows)
	case showCharts:
		y += chartMarginBottom
	}

	height := int(math.Ceil(y))
	return chrome.WrapSection(Name, height, body.String()), height, nil
}

func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

// writeCharts draws two bar charts side by side from y=top, one bar per
// month, and returns the y below them: the downloads of the releases
// published up to each month, and of those published in it.
func writeCharts(b *strings.Builder, top float64, months []MonthDownloads) float64 {
	colW := float64(chrome.CardWidth) / 2
	innerW := colW - 2*chartColumnPad

	totals := make([]int, len(months))
	monthly := make([]int, len(months))
	for idx, month := range months {
		totals[idx], monthly[idx] = month.Total, month.Downloads
	}
	totalBars := columnBars(totals)
	monthBars := columnBars(monthly)
	for idx, month := range months {
		label, caption := strconv.Itoa(int(month.Month.Month())), ""
		if idx == 0 || month.Month.Month() == time.January {
			caption = strconv.Itoa(month.Month.Year())
		}
		totalBars[idx].Label, monthBars[idx].Label = label, label
		totalBars[idx].Caption, monthBars[idx].Caption = caption, caption
		totalBars[idx].Value = partials.FormatCount(int64(month.Total))
		if month.Downloads > 0 {
			monthBars[idx].Value = partials.FormatCount(int64(month.Downloads))
		}
	}

	// A chart starting in December has the year under its first two bars,
	// closer than the two fit. January's names the year most of the chart
	// shows, so it is the one kept.
	if len(months) > 1 && totalBars[1].Caption != "" &&
		innerW/float64(len(months)) < (chrome.VBarTextWidth(totalBars[0].Caption)+chrome.VBarTextWidth(totalBars[1].Caption))/2 {
		totalBars[0].Caption, monthBars[0].Caption = "", ""
	}

	totalTitle, subH := chrome.SVGSubHeader(colW*0.5, top, innerW, "Total downloads")
	monthTitle, _ := chrome.SVGSubHeader(colW*1.5, top, innerW, "Downloads by release month")
	b.WriteString(totalTitle)
	b.WriteString(monthTitle)

	totalMarkup, totalH := chrome.SVGVBars(chartColumnPad, top+subH, innerW, totalBars)
	monthMarkup, monthH := chrome.SVGVBars(colW+chartColumnPad, top+subH, innerW, monthBars)
	b.WriteString(totalMarkup)
	b.WriteString(monthMarkup)
	return top + subH + max(totalH, monthH)
}

// columnBars scales bar heights and colors to the column's own range,
// as the stargazers charts do.
func columnBars(values []int) []chrome.VBar {
	lowest, highest := slices.Min(values), slices.Max(values)
	bars := make([]chrome.VBar, len(values))
	for idx, value := range values {
		share := 0.05 + 0.95*float64(value-lowest)/float64(max(highest-lowest, 1))
		// The contribution-graph color ramp has four levels.
		bars[idx] = chrome.VBar{Share: share, Level: min(max(int(math.Ceil(share/0.25)), 1), 4)}
	}
	return bars
}

// writeTable draws the column labels and one row per repository from
// y=top and returns the y below the last row.
func writeTable(b *strings.Builder, top float64, rows []RepositoryDownloads) float64 {
	label := chrome.SVGTextOpts{Size: labelFont, Fill: labelFill}
	centeredLabel := chrome.SVGTextOpts{Size: labelFont, Fill: labelFill, Anchor: "middle"}
	labelBaseline := top + labelPitch/2 + labelFont*baselineRatio
	b.WriteString(chrome.SVGText(2*inset, labelBaseline, "Repository", label))
	b.WriteString(chrome.SVGText(releasesCenter, labelBaseline, "Releases", centeredLabel))
	b.WriteString(chrome.SVGText(downloadsCenter, labelBaseline, "Downloads", centeredLabel))
	b.WriteString(chrome.SVGText(latestCenter, labelBaseline, "Latest release", centeredLabel))
	y := top + labelPitch

	centered := chrome.SVGTextOpts{Anchor: "middle"}
	for _, row := range rows {
		baseline := y + chrome.FieldPitch/2 + bodyFont*baselineRatio
		b.WriteString(chrome.SVGText(inset, baseline, row.Name, chrome.SVGTextOpts{MaxWidth: nameWidth / textSafety}))
		b.WriteString(chrome.SVGText(releasesCenter, baseline, partials.FormatCount(int64(row.Releases)), centered))
		b.WriteString(chrome.SVGText(downloadsCenter, baseline, partials.FormatCount(int64(row.Downloads)), centered))
		b.WriteString(chrome.SVGText(latestCenter, baseline, row.Latest, chrome.SVGTextOpts{Anchor: "middle", MaxWidth: latestWidth / textSafety}))
		y += chrome.FieldPitch
	}
	return y
}
