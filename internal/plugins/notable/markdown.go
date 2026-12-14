package notable

import (
	"context"
	"net/url"
	"strings"

	"github.com/mjun0812/github-metrics/internal/markdown"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/templates/classic/partials"
)

func init() {
	markdown.Register(Name, Markdown)
}

// markdownAvatarSize is the owner avatar's edge in the markdown table.
const markdownAvatarSize = 32

// Markdown renders the notable section of the markdown output
// (docs/scope.md §2.3): a table with one row per entry, holding the
// owner's avatar and link and each public repository behind the entry.
// A repository's name links to the rendered user's commits in it,
// followed by links to their pull requests and issues there.
func Markdown(_ context.Context, pc *templates.PartialContext) (string, error) {
	if pc == nil || pc.Data == nil {
		return "", nil
	}
	raw, ok := pc.Data.GetPlugin(Name)
	if !ok || raw == nil {
		return "", nil
	}
	result, ok := raw.(*Result)
	if !ok || result == nil || result.Skipped || len(result.List) == 0 {
		return "", nil
	}
	author := pluginutil.LoginFromInputs(pc.Inputs)

	var b strings.Builder
	b.WriteString("### Notable contributions\n\n<table>\n")
	for _, entry := range result.List {
		writeMarkdownRow(&b, entry, author)
	}
	b.WriteString("</table>")
	return b.String(), nil
}

// writeMarkdownRow writes one entry's table row.
func writeMarkdownRow(b *strings.Builder, entry NotableContrib, author string) {
	ownerURL := markdown.GitHubURL(entry.Login)
	b.WriteString("<tr>\n<td>")
	b.WriteString(markdown.Link(ownerURL, markdown.Image(entry.AvatarURL, "", markdownAvatarSize)))
	b.WriteString("</td>\n<td>")
	b.WriteString(markdown.Link(ownerURL, "<b>@"+markdown.Escape(entry.Login)+"</b>"))
	for _, repo := range entry.repos {
		b.WriteString("<br>\n")
		b.WriteString(markdownRepoLine(repo, entry.Login, author))
	}
	b.WriteString("</td>\n</tr>\n")
}

// markdownRepoLine renders one repository: its name linked to the
// author's commits, its star count, and links to the author's pull
// requests and issues. The owner prefix is dropped when owner already
// heads the row. Without an author the name links to the repository.
func markdownRepoLine(repo repoRef, owner, author string) string {
	repoURL := markdown.GitHubURL(repo.nameWithOwner)
	label := repo.nameWithOwner
	if name, ok := strings.CutPrefix(label, owner+"/"); ok {
		label = name
	}
	if author == "" {
		return markdown.Link(repoURL, markdown.Escape(label))
	}

	commits := markdown.WithQuery(repoURL+"/commits", url.Values{"author": {author}})
	pulls := markdown.WithQuery(repoURL+"/pulls", url.Values{"q": {"is:pr author:" + author}})
	issues := markdown.WithQuery(repoURL+"/issues", url.Values{"q": {"is:issue author:" + author}})

	var b strings.Builder
	b.WriteString(markdown.Link(commits, markdown.Escape(label)))
	b.WriteString(" <sub>")
	if repo.stars > 0 {
		b.WriteString("★ " + partials.FormatCount(int64(repo.stars)) + " · ")
	}
	b.WriteString(markdown.Link(commits, "commits"))
	b.WriteString(" · ")
	b.WriteString(markdown.Link(pulls, "pull requests"))
	b.WriteString(" · ")
	b.WriteString(markdown.Link(issues, "issues"))
	b.WriteString("</sub>")
	return b.String()
}
