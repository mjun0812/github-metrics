package repositories

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/mjun0812/github-metrics/internal/locale"
	"github.com/mjun0812/github-metrics/internal/markdown"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/templates/classic/partials"
)

func init() {
	markdown.Register(Name, Markdown)
}

// Markdown renders the repositories section of the markdown output
// (docs/scope.md §2.3): the repositories the SVG card shows, in its
// order, as a table with one row each. A row holds the linked name, the
// fork mark and creation date, the description, and an info line whose
// star, fork, issue and pull request counts link to those pages of the
// repository. A repository whose name was removed (a hidden private
// one) is left out, as there is nothing to link to.
func Markdown(_ context.Context, pc *templates.PartialContext) (string, error) {
	if pc == nil || pc.Data == nil {
		return "", nil
	}
	raw, ok := pc.Data.GetPlugin(Name)
	if !ok || raw == nil {
		return "", nil
	}
	result, ok := raw.(*Result)
	if !ok || result == nil || result.Skipped {
		return "", nil
	}

	var rows strings.Builder
	now := time.Now()
	dateLocale := plugins.DateTimeLocaleOf(pc.Data)
	for _, repo := range cardRepositories(result) {
		if repo.NameWithOwner == "" || repo.Hidden != nil {
			continue
		}
		writeMarkdownRow(&rows, repo, now, dateLocale)
	}
	if rows.Len() == 0 {
		return "", nil
	}
	return "### Featured repositories\n\n<table>\n" + rows.String() + "</table>", nil
}

// writeMarkdownRow writes one repository's table row.
func writeMarkdownRow(b *strings.Builder, repo plugins.Repository, now time.Time, dateLocale locale.DateTime) {
	repoURL := markdown.GitHubURL(repo.NameWithOwner)

	b.WriteString("<tr>\n<td>\n")
	b.WriteString(markdown.Link(repoURL, "<b>"+markdown.Escape(repo.NameWithOwner)+"</b>"))
	var notes []string
	if repo.IsFork {
		notes = append(notes, "fork")
	}
	if created := formatCreated(repo.CreatedAt, now, dateLocale); created != "" {
		notes = append(notes, "created "+created)
	}
	if len(notes) > 0 {
		b.WriteString(" <sub>" + strings.Join(notes, " · ") + "</sub>")
	}
	if repo.Description != "" {
		b.WriteString("<br>\n" + markdown.Escape(repo.Description))
	}

	info := make([]string, 0, 6)
	if repo.Language != nil && repo.Language.Name != "" {
		info = append(info, markdown.Escape(repo.Language.Name))
	}
	if label := repo.License.Label(); label != "" {
		info = append(info, markdown.Escape(label))
	}
	info = append(info,
		markdown.Link(repoURL+"/stargazers", "★ "+partials.FormatCount(int64(repo.Stars))),
		markdown.Link(repoURL+"/forks", strconv.Itoa(repo.Forks)+" "+countNoun(repo.Forks, "fork", "forks")),
		markdown.Link(repoURL+"/issues", strconv.Itoa(repo.Issues)+" "+countNoun(repo.Issues, "issue", "issues")),
		markdown.Link(repoURL+"/pulls", strconv.Itoa(repo.PullRequests)+" "+countNoun(repo.PullRequests, "pull request", "pull requests")),
	)
	b.WriteString("<br>\n<sub>" + strings.Join(info, " · ") + "</sub>\n</td>\n</tr>\n")
}

// countNoun returns singular for a count of one and plural otherwise.
func countNoun(count int, singular, pluralForm string) string {
	if count == 1 {
		return singular
	}
	return pluralForm
}
