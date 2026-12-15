package activity

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/mjun0812/github-metrics/internal/markdown"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/templates"
)

func init() {
	markdown.Register(Name, Markdown)
}

// Markdown renders the activity section of the markdown output
// (docs/scope.md §2.3): a list with one line per event, worded after
// upstream classic/partials/activity.ejs by event type. The repository, the issue or
// pull request, the ref and the fork are links, followed by the pull
// request diff stats and the date. An event in a private repository
// keeps the card's line, its verb and the repository's name, without
// links or titles.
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

	var b strings.Builder
	b.WriteString("### Recent activity\n\n")
	if len(result.Events) == 0 {
		b.WriteString("No recent activity")
		return b.String(), nil
	}
	login := pluginutil.LoginFromInputs(pc.Inputs)
	location := pc.Data.Config.Timezone.Loc()
	for i, event := range result.Events {
		if i > 0 {
			b.WriteByte('\n')
		}
		b.WriteString("- ")
		b.WriteString(markdownEventLine(event, login))
		var notes []string
		if changed, added, deleted, ok := event.diffStats(); ok && event.Visibility != VisibilityPrivate {
			notes = append(notes, fmt.Sprintf("%d file%s changed <code>++%d --%d</code>",
				changed, pluralSuffix(changed), added, deleted))
		}
		if !event.Date.IsZero() {
			notes = append(notes, event.Date.In(location).Format("2006-01-02"))
		}
		if len(notes) > 0 {
			b.WriteString(" <sub>" + strings.Join(notes, " · ") + "</sub>")
		}
	}
	return b.String(), nil
}

// markdownEventLine renders the sentence describing one event.
func markdownEventLine(event ActivityEvent, login string) string {
	repo := markdown.Escape(event.Repo)
	if event.Visibility == VisibilityPrivate || event.Repo == "" {
		_, verb := eventOcticonAndVerb(event.Type)
		if event.Repo == "" {
			return markdown.Escape(verb)
		}
		return markdown.Escape(verb) + " in " + repo
	}
	repoURL := markdown.GitHubURL(event.Repo)
	repoLink := markdown.Link(repoURL, repo)

	switch eventCategory(event.Type) {
	case categoryPush:
		if event.Branch == "" {
			return "Pushed in " + repoLink
		}
		return "Pushed to " + markdown.Link(repoURL+"/commits/"+pathEscapeRef(event.Branch),
			"<code>"+markdown.Escape(event.Branch)+"</code>") + " in " + repoLink
	case categoryRefCreate, categoryRefDelete:
		return markdownRefLine(event, repoURL, repoLink)
	case categoryPR:
		return pullRequestVerb(event.Action) + " " + issueLink(event, repoURL+"/pull/") +
			openedBy(event, login) + " in " + repoLink
	case categoryIssue:
		return issueVerb(event.Action) + " " + issueLink(event, repoURL+"/issues/") +
			openedBy(event, login) + " in " + repoLink
	case categoryReview:
		return "Reviewed " + issueLink(event, repoURL+"/pull/") + openedBy(event, login) + " in " + repoLink
	case categoryComment:
		return markdownCommentLine(event, repoURL, repoLink)
	case categoryWiki:
		return "Updated the " + markdown.Link(repoURL+"/wiki", "wiki") + " of " + repoLink
	case categoryFork:
		if event.Forked == "" {
			return "Forked " + repoLink
		}
		return "Forked " + repoLink + " to " +
			markdown.Link(markdown.GitHubURL(event.Forked), markdown.Escape(event.Forked))
	case categoryPublic:
		return "Made " + repoLink + " public"
	case categoryRelease:
		name := "a release"
		if event.Name != "" {
			name = "<b>" + markdown.Escape(event.Name) + "</b>"
		}
		return "Released " + markdown.Link(repoURL+"/releases", name) + " of " + repoLink
	case categoryStar:
		return "Starred " + repoLink
	case categoryMember:
		if event.User == "" {
			return "Added a collaborator in " + repoLink
		}
		return "Added " + userLink(event.User) + " as collaborator in " + repoLink
	case categoryOther:
	}
	return markdown.Escape(string(event.Type)) + " in " + repoLink
}

// markdownRefLine renders a CreateEvent or DeleteEvent. A created
// branch or tag links to it; a deleted one is gone, so it does not.
func markdownRefLine(event ActivityEvent, repoURL, repoLink string) string {
	created := eventCategory(event.Type) == categoryRefCreate
	verb := "Deleted"
	if created {
		verb = "Created new"
	}
	if event.Ref == nil || event.Ref.Type == "repository" || event.Ref.Type == "" {
		return verb + " repository " + repoLink
	}
	name := "<code>" + markdown.Escape(event.Ref.Name) + "</code>"
	if created && event.Ref.Name != "" {
		switch event.Ref.Type {
		case "branch":
			name = markdown.Link(repoURL+"/tree/"+pathEscapeRef(event.Ref.Name), name)
		case "tag":
			name = markdown.Link(repoURL+"/releases/tag/"+pathEscapeRef(event.Ref.Name), name)
		}
	}
	return verb + " " + markdown.Escape(event.Ref.Type) + " " + name + " in " + repoLink
}

// markdownCommentLine renders a comment on an issue, a pull request or
// a commit.
func markdownCommentLine(event ActivityEvent, repoURL, repoLink string) string {
	switch {
	case event.On == "commit":
		return "Commented on a commit in " + repoLink
	case event.Number <= 0:
		return "Commented in " + repoLink
	case event.On == "pr":
		return "Commented on " + issueLink(event, repoURL+"/pull/") + " in " + repoLink
	}
	return "Commented on " + issueLink(event, repoURL+"/issues/") + " in " + repoLink
}

// issueLink links "#N title" to the issue or pull request numbered N
// under base. Without a number it names no issue.
func issueLink(event ActivityEvent, base string) string {
	if event.Number <= 0 {
		return "a pull request"
	}
	label := "#" + strconv.Itoa(event.Number)
	if event.Title != "" {
		label += " " + markdown.Escape(event.Title)
	}
	return markdown.Link(base+strconv.Itoa(event.Number), label)
}

// openedBy names the author of the issue or pull request when it is not
// the rendered user, as upstream's "opened by" details line does.
func openedBy(event ActivityEvent, login string) string {
	if event.User == "" || strings.EqualFold(event.User, login) {
		return ""
	}
	return " opened by " + userLink(event.User)
}

// userLink links @login to the account's profile.
func userLink(login string) string {
	return markdown.Link(markdown.GitHubURL(login), "@"+markdown.Escape(login))
}

// pullRequestVerb is upstream's verb for a PullRequestEvent action.
func pullRequestVerb(action string) string {
	switch action {
	case "opened":
		return "Opened"
	case "merged":
		return "Merged"
	}
	return "Closed"
}

// issueVerb is upstream's verb for an IssuesEvent action.
func issueVerb(action string) string {
	switch action {
	case "opened":
		return "Opened"
	case "reopened":
		return "Reopened"
	}
	return "Closed"
}

// pathEscapeRef escapes each segment of a ref name such as
// "feature/x", keeping its slashes as path separators.
func pathEscapeRef(ref string) string {
	return strings.TrimPrefix(markdown.GitHubURL(ref), "https://github.com/")
}
