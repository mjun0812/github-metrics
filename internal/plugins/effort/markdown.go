package effort

import (
	"context"
	"slices"
	"strings"

	"github.com/mjun0812/github-metrics/internal/markdown"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/templates/classic/partials"
)

func init() {
	markdown.Register(Name, Markdown)
}

// Markdown renders the effort section of the markdown output
// (docs/scope.md §2.3): the summary, then the tables
// plugin_effort_sections names, as Partial draws them, each owner and
// repository name linked to it on GitHub.
func Markdown(_ context.Context, pc *templates.PartialContext) (string, error) {
	result := resultOf(pc)
	if result == nil {
		return "", nil
	}
	var b strings.Builder
	b.WriteString("### Development effort\n\n")
	b.WriteString(markdown.Escape(strings.Join(summaryChips(result), " · ")))
	b.WriteString("\n")
	if result.Total.Repositories == 0 || len(result.Models) == 0 {
		return b.String(), nil
	}

	shown := displayedSections(pc)
	if slices.Contains(shown, SectionTotals) {
		writeTotals(&b, result)
	}

	limit := pluginutil.ReadIntDefault(pc.Inputs, "plugin_effort_display_limit")
	if owners := ownersToShow(shown, result, limit); len(owners) > 0 {
		writeBreakdownHeader(&b, "Owner", result)
		for _, owner := range owners {
			name := markdown.Escape(owner.Name)
			if !owner.folded && owner.Name != PrivateOwner {
				name = markdown.Link(markdown.GitHubURL(owner.Name), name)
			}
			writeBreakdownRow(&b, name, owner.Lines.Code, owner.Estimates, result)
		}
	}

	if repos := reposToShow(shown, result, limit); len(repos) > 0 {
		writeBreakdownHeader(&b, "Repository", result)
		for _, repo := range repos {
			link := markdown.Link(markdown.GitHubURL(repo.Name), markdown.Escape(repo.Name))
			writeBreakdownRow(&b, link, repo.Lines.Code, repo.Estimates, result)
		}
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// writeTotals writes the table of each model's estimate for the total.
func writeTotals(b *strings.Builder, result *Result) {
	b.WriteString("\n| Model | Effort | Schedule | Team |")
	if result.Costs {
		b.WriteString(" Cost |")
	}
	b.WriteString("\n|---|--:|--:|--:|")
	if result.Costs {
		b.WriteString("--:|")
	}
	b.WriteString("\n")
	for _, model := range result.Models {
		estimate := result.Total.modelEstimate(model)
		if estimate == nil {
			continue
		}
		b.WriteString("| " + ModelTitle(model) +
			" | " + FormatEffort(estimate.EffortMonths) +
			" | " + FormatSchedule(estimate.ScheduleMonths) +
			" | " + FormatStaff(estimate.Staff) + " |")
		if result.Costs {
			b.WriteString(" " + markdown.Escape(FormatCost(result.Currency, estimate.Cost)) + " |")
		}
		b.WriteString("\n")
	}
}

// writeBreakdownHeader starts a breakdown table whose first column is
// named first.
func writeBreakdownHeader(b *strings.Builder, first string, result *Result) {
	b.WriteString("\n| " + first + " | Code lines |")
	for _, model := range result.Models {
		b.WriteString(" " + ModelTitle(model) + " |")
	}
	b.WriteString("\n|---|--:|" + strings.Repeat("--:|", len(result.Models)) + "\n")
}

// writeBreakdownRow writes one owner's or repository's row; name is
// markdown already.
func writeBreakdownRow(b *strings.Builder, name string, code int64, estimates Estimates, result *Result) {
	b.WriteString("| " + name + " | " + partials.FormatCount(code) + " |")
	for _, model := range result.Models {
		cell := ""
		if estimate := estimates.modelEstimate(model); estimate != nil {
			cell = FormatEffort(estimate.EffortMonths)
			if result.Costs {
				cell += " · " + markdown.Escape(FormatCost(result.Currency, estimate.Cost))
			}
		}
		b.WriteString(" " + cell + " |")
	}
	b.WriteString("\n")
}
