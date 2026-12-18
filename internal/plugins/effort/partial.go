package effort

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/templates/chrome"
	"github.com/mjun0812/github-metrics/internal/templates/classic/partials"
)

func init() {
	partials.Register("plugin."+Name, Partial)
}

// timerOcticon is the primer/octicon "stopwatch" 16x16 glyph.
const timerOcticon = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16" width="16" height="16" aria-hidden="true"><path d="M5.75.75A.75.75 0 0 1 6.5 0h3a.75.75 0 0 1 0 1.5h-.75v1l-.001.041a6.724 6.724 0 0 1 3.464 1.435l.007-.006.75-.75a.749.749 0 0 1 1.275.326.749.749 0 0 1-.215.734l-.75.75-.006.007a6.75 6.75 0 1 1-10.548 0L2.72 5.03l-.75-.75a.751.751 0 0 1 .018-1.042.751.751 0 0 1 1.042-.018l.75.75.007.006A6.72 6.72 0 0 1 7.25 2.541V1.5H6.5a.75.75 0 0 1-.75-.75ZM8 14.5a5.25 5.25 0 1 0-.001-10.501A5.25 5.25 0 0 0 8 14.5Zm.389-6.7 1.33-1.33a.75.75 0 1 1 1.061 1.06L9.45 8.861A1.503 1.503 0 0 1 8 10.75a1.499 1.499 0 1 1 .389-2.95Z"></path></svg>`

// Layout of the section. Numbers sit centered in their columns, so a
// wider fallback font spreads them both ways instead of overflowing;
// each column's text is truncated to its width less the ~14% a
// viewer's fallback font can add (textSafety).
const (
	inset      = 5.0
	textSafety = 1.14
	labelFont  = 12.0
	labelFill  = "#959da5"
	// labelPitch is the height of a column-label row.
	labelPitch = 16.0
	// gapPitch separates two tables.
	gapPitch = 6.0
)

// column is one table column: centered on center, width wide. A
// leading column holds names, which start at its left edge instead, as
// a truncated name reads better left-aligned.
type column struct {
	center, width float64
	leading       bool
}

// The totals table: model, effort, schedule, team, cost.
var (
	totalsName     = column{center: 70, width: 120, leading: true}
	totalsEffort   = column{center: 180, width: 80}
	totalsSchedule = column{center: 270, width: 100}
	totalsStaff    = column{center: 355, width: 70}
	totalsCost     = column{center: 430, width: 80}
)

// breakdownLayout is the columns of a breakdown table (owners,
// repositories): name, lines, then the effort of each model.
type breakdownLayout struct {
	name, lines column
	models      []column
}

// breakdownLayouts holds the layout for one or two models and the
// narrower one for three. A model column fits its 12px title ("COCOMO
// 81", 72px) with the fallback-font headroom.
var breakdownLayouts = []breakdownLayout{
	{
		name:   column{center: 95, width: 170, leading: true},
		lines:  column{center: 225, width: 80},
		models: []column{{center: 315, width: 95}, {center: 420, width: 95}},
	},
	{
		name:   column{center: 79, width: 148, leading: true},
		lines:  column{center: 188, width: 70},
		models: []column{{center: 265, width: 84}, {center: 349, width: 84}, {center: 433, width: 84}},
	},
}

// layoutFor returns the breakdown layout for count models.
func layoutFor(count int) breakdownLayout {
	if count <= len(breakdownLayouts[0].models) {
		return breakdownLayouts[0]
	}
	return breakdownLayouts[1]
}

// Partial renders the classic SVG section: a chip row with the number
// of repositories and lines of code, then the tables
// plugin_effort_sections names: each model's estimate for the total,
// the subtotals of the plugin_effort_display_limit owners with the
// most code when there is more than one owner, and the
// plugin_effort_display_limit repositories with the most code.
func Partial(_ context.Context, pc *templates.PartialContext) (string, int, error) {
	result := resultOf(pc)
	if result == nil {
		return "", 0, nil
	}
	var body strings.Builder
	header, y := chrome.SVGSectionHeader(timerOcticon, "Development effort")
	body.WriteString(header)

	chips, chipsHeight := chrome.SVGChipFlow(inset, y, chrome.CardWidth-inset, summaryChips(result))
	body.WriteString(chips)
	y += chipsHeight

	if result.Total.Repositories == 0 {
		body.WriteString(chrome.SVGText(inset, y+chrome.FieldPitch/2+chrome.FieldPitch*0.16,
			"No repository could be counted", chrome.SVGTextOpts{MaxWidth: (chrome.CardWidth - 2*inset) / textSafety}))
		y += chrome.FieldPitch
		height := int(math.Ceil(y))
		return chrome.WrapSection(Name, height, body.String()), height, nil
	}

	shown := displayedSections(pc)
	if slices.Contains(shown, SectionTotals) && len(result.Models) > 0 {
		y += gapPitch
		y = totalsTable(&body, y, result)
	}

	limit := pluginutil.ReadIntDefault(pc.Inputs, "plugin_effort_display_limit")
	if owners := ownersToShow(shown, result, limit); len(owners) > 0 {
		y += gapPitch
		y = breakdownLabels(&body, y, "Owner", result.Models)
		for _, owner := range owners {
			y = breakdownRow(&body, y, owner.Name, owner.Lines.Code, owner.Estimates, result.Models)
		}
	}

	if repos := reposToShow(shown, result, limit); len(repos) > 0 {
		y += gapPitch
		y = breakdownLabels(&body, y, "Repository", result.Models)
		for _, repo := range repos {
			y = breakdownRow(&body, y, repo.Name, repo.Lines.Code, repo.Estimates, result.Models)
		}
	}

	height := int(math.Ceil(y))
	return chrome.WrapSection(Name, height, body.String()), height, nil
}

// displayedSections returns the sections plugin_effort_sections names,
// or every section when it names one Run would have refused.
func displayedSections(pc *templates.PartialContext) []string {
	shown, err := readList(pc.Inputs, "plugin_effort_sections", sections)
	if err != nil {
		return sections
	}
	return shown
}

// ownersToShow returns the owner subtotal rows, capped by limit, when
// the owners section is shown and the repositories have more than one
// owner, or nil: a single owner's subtotal would repeat the totals.
func ownersToShow(shown []string, result *Result, limit int) []GroupEstimate {
	if !slices.Contains(shown, SectionOwners) || len(result.Owners) < 2 {
		return nil
	}
	return shownOwners(result.Owners, limit)
}

// reposToShow returns the limit repositories with the most code when
// the repositories section is shown, or nil.
func reposToShow(shown []string, result *Result, limit int) []RepositoryEstimate {
	if !slices.Contains(shown, SectionRepositories) {
		return nil
	}
	return result.Repositories[:min(max(limit, 0), len(result.Repositories))]
}

// resultOf returns the plugin's result when the section has something
// to show, or nil.
func resultOf(pc *templates.PartialContext) *Result {
	if pc == nil || pc.Data == nil {
		return nil
	}
	raw, ok := pc.Data.GetPlugin(Name)
	if !ok || raw == nil {
		return nil
	}
	result, ok := raw.(*Result)
	if !ok || result == nil || result.Skipped {
		return nil
	}
	return result
}

// summaryChips are the section's headline figures.
func summaryChips(result *Result) []string {
	repositories := "repositories"
	if result.Total.Repositories == 1 {
		repositories = "repository"
	}
	chips := []string{
		partials.FormatCount(int64(result.Total.Repositories)) + " " + repositories,
		partials.FormatCount(result.Total.Lines.Code) + " lines of code",
	}
	if result.Total.Lines.Comment > 0 {
		chips = append(chips, partials.FormatCount(result.Total.Lines.Comment)+" comment lines")
	}
	if len(result.Owners) > 1 {
		chips = append(chips, fmt.Sprintf("%d owners", len(result.Owners)))
	}
	if partial := len(result.Partial) + result.PartialHidden; partial > 0 {
		chips = append(chips, fmt.Sprintf("%d %s partly counted", partial, plural(partial, "repository", "repositories")))
	}
	if counted := subsetsLabel(result.Subsets); counted != "" {
		chips = append(chips, counted)
	}
	return chips
}

// plural returns one when count is 1, else many.
func plural(count int, one, many string) string {
	if count == 1 {
		return one
	}
	return many
}

// subsetTitles names the code subsets as Open Hub's cost estimator
// does.
var subsetTitles = map[string]string{
	SubsetLogic:  "logic code",
	SubsetMarkup: "markup",
	SubsetBuild:  "build scripts",
}

// subsetsLabel describes the counted subsets when they are not all of
// them, as in "logic code only" or "logic code and markup only", and
// returns "" when every subset is counted.
func subsetsLabel(counted []string) string {
	if len(counted) == 0 || len(counted) == len(subsets) {
		return ""
	}
	titles := make([]string, 0, len(counted))
	for _, subset := range counted {
		titles = append(titles, subsetTitles[subset])
	}
	return strings.Join(titles, " and ") + " only"
}

// totalsTable writes the column labels and one row per model for the
// total, from y, and returns the y below it.
func totalsTable(body *strings.Builder, y float64, result *Result) float64 {
	labels := []struct {
		col  column
		text string
	}{
		{totalsName, "Model"},
		{totalsEffort, "Effort"},
		{totalsSchedule, "Schedule"},
		{totalsStaff, "Team"},
		{totalsCost, "Cost"},
	}
	for _, label := range labels {
		if label.col == totalsCost && !result.Costs {
			continue
		}
		body.WriteString(cell(label.col, y, labelPitch, label.text, labelFont, labelFill))
	}
	y += labelPitch
	for _, model := range result.Models {
		estimate := result.Total.modelEstimate(model)
		if estimate == nil {
			continue
		}
		body.WriteString(cell(totalsName, y, chrome.FieldPitch, ModelTitle(model), 0, ""))
		body.WriteString(cell(totalsEffort, y, chrome.FieldPitch, FormatEffort(estimate.EffortMonths), 0, ""))
		body.WriteString(cell(totalsSchedule, y, chrome.FieldPitch, FormatSchedule(estimate.ScheduleMonths), 0, ""))
		body.WriteString(cell(totalsStaff, y, chrome.FieldPitch, FormatStaff(estimate.Staff), 0, ""))
		if result.Costs {
			body.WriteString(cell(totalsCost, y, chrome.FieldPitch, FormatCost(result.Currency, estimate.Cost), 0, ""))
		}
		y += chrome.FieldPitch
	}
	return y
}

// breakdownLabels writes a breakdown table's column labels from y and
// returns the y below them.
func breakdownLabels(body *strings.Builder, y float64, first string, models []string) float64 {
	layout := layoutFor(len(models))
	body.WriteString(cell(layout.name, y, labelPitch, first, labelFont, labelFill))
	body.WriteString(cell(layout.lines, y, labelPitch, "Code lines", labelFont, labelFill))
	for index, model := range models {
		if index < len(layout.models) {
			body.WriteString(cell(layout.models[index], y, labelPitch, ModelTitle(model), labelFont, labelFill))
		}
	}
	return y + labelPitch
}

// breakdownRow writes one owner's or repository's row from y and
// returns the y below it.
func breakdownRow(body *strings.Builder, y float64, name string, code int64, estimates Estimates, models []string) float64 {
	layout := layoutFor(len(models))
	body.WriteString(cell(layout.name, y, chrome.FieldPitch, name, 0, ""))
	body.WriteString(cell(layout.lines, y, chrome.FieldPitch, partials.FormatCount(code), 0, ""))
	for index, model := range models {
		if index >= len(layout.models) {
			break
		}
		if estimate := estimates.modelEstimate(model); estimate != nil {
			body.WriteString(cell(layout.models[index], y, chrome.FieldPitch, FormatEffort(estimate.EffortMonths), 0, ""))
		}
	}
	return y + chrome.FieldPitch
}

// cell writes text centered in col on a row of pitch height whose top
// is top. size 0 and fill "" take the body text's.
func cell(col column, top, pitch float64, text string, size float64, fill string) string {
	fontSize := size
	if fontSize == 0 {
		fontSize = 14
	}
	baseline := top + pitch/2 + fontSize*0.32
	x, anchor := col.center, "middle"
	if col.leading {
		x, anchor = col.center-col.width/2+inset+3, ""
	}
	return chrome.SVGText(x, baseline, text, chrome.SVGTextOpts{
		Size:     size,
		Fill:     fill,
		Anchor:   anchor,
		MaxWidth: col.width / textSafety,
	})
}

// modelEstimate returns the estimate of model, or nil when it was not
// estimated.
func (estimates Estimates) modelEstimate(model string) *Estimate {
	switch model {
	case ModelCOCOMO:
		return estimates.COCOMO
	case ModelSEER:
		return estimates.SEER
	case ModelBasic:
		return estimates.Basic
	}
	return nil
}

// ModelTitle returns the display name of a model slug.
func ModelTitle(model string) string {
	switch model {
	case ModelCOCOMO:
		return "COCOMO II"
	case ModelSEER:
		return "SEER-SEM"
	case ModelBasic:
		return "COCOMO 81"
	}
	return model
}

// FormatEffort formats person-months: "4.2 pm", "37 pm", "1.2k pm".
func FormatEffort(months float64) string {
	return formatQuantity(months) + " pm"
}

// FormatSchedule formats calendar months: "8.5 months".
func FormatSchedule(months float64) string {
	return formatQuantity(months) + " months"
}

// FormatStaff formats an average team size in full-time
// equivalents: "3.4 FTE".
func FormatStaff(staff float64) string {
	return formatQuantity(staff) + " FTE"
}

// FormatCost formats an amount with the currency symbol: "$1.2m".
func FormatCost(currency string, cost float64) string {
	return currency + partials.FormatCount(int64(math.Round(cost)))
}

// formatQuantity writes a value under 10 with one decimal, one under
// 1,000 as a whole number, and a larger one with a k / m suffix.
func formatQuantity(value float64) string {
	switch {
	case value < 10:
		return fmt.Sprintf("%.1f", value)
	case value < 1000:
		return fmt.Sprintf("%.0f", value)
	default:
		return partials.FormatCount(int64(math.Round(value)))
	}
}
