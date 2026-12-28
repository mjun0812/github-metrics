package activity_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/markdown"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/activity"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/mdlint"
)

// renderActivityMarkdown renders the markdown section of result for the
// user octocat.
func renderActivityMarkdown(t *testing.T, result *activity.Result) string {
	t.Helper()
	data := plugins.NewData()
	data.SetPlugin(activity.Name, result)
	out, err := activity.Markdown(context.Background(), &templates.PartialContext{
		Data:   data,
		Inputs: map[string]any{"user": "octocat"},
		Now:    time.Now,
	})
	if err != nil {
		t.Fatalf("Markdown: %v", err)
	}
	return out
}

// TestMarkdown_LinksEachEvent verifies the activity markdown section:
// one line per event in upstream's wording, linking the repository, the
// issue or pull request, the ref and the fork, with the pull request
// diff stats and the date.
func TestMarkdown_LinksEachEvent(t *testing.T) {
	t.Parallel()
	day := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	public := func(eventType plugins.EventType, repo string) activity.ActivityEvent {
		return activity.ActivityEvent{Type: eventType, Repo: repo, Date: day, Visibility: activity.VisibilityPublic}
	}
	merged := public(plugins.EventTypePullRequest, "acme/rocket")
	merged.Action, merged.Number, merged.Title, merged.User = "merged", 12, "Fix *fuel*", "octocat"
	merged.Files, merged.Lines = &activity.EventFiles{Changed: 1}, &activity.EventLines{Added: 10, Deleted: 2}
	issue := public(plugins.EventTypeIssues, "acme/rocket")
	issue.Action, issue.Number, issue.Title, issue.User = "opened", 7, "Leak", "Octocat"
	review := public(plugins.EventTypePullRequestReview, "acme/rocket")
	review.Number, review.Title, review.User = 13, "Add fins", "hubot"
	comment := public(plugins.EventTypeIssueComment, "acme/rocket")
	comment.On, comment.Number, comment.Title = "issue", 7, "Leak"
	push := public(plugins.EventTypePush, "octocat/site")
	push.Branch = "feature/x"
	branch := public(plugins.EventTypeCreate, "octocat/site")
	branch.Ref = &activity.EventRef{Name: "v1.0", Type: "tag"}
	deleted := public(plugins.EventTypeDelete, "octocat/site")
	deleted.Ref = &activity.EventRef{Name: "old", Type: "branch"}
	fork := public(plugins.EventTypeFork, "acme/rocket")
	fork.Forked = "octocat/rocket"
	release := public(plugins.EventTypeRelease, "octocat/site")
	release.Name = "v1.0"
	member := public(plugins.EventTypeMember, "octocat/site")
	member.User = "hubot"

	got := renderActivityMarkdown(t, &activity.Result{Events: []activity.ActivityEvent{
		merged, issue, review, comment, push, branch, deleted, fork, release, member,
		public(plugins.EventTypeWatch, "acme/rocket"),
		public(plugins.EventTypePublic, "octocat/site"),
		public(plugins.EventTypeGollum, "octocat/site"),
	}})
	want := `### Recent activity

- Merged <a href="https://github.com/acme/rocket/pull/12">#12 Fix &#42;fuel&#42;</a> in <a href="https://github.com/acme/rocket">acme/rocket</a> <sub>1 file changed <code>++10 --2</code> · 2026-12-01</sub>
- Opened <a href="https://github.com/acme/rocket/issues/7">#7 Leak</a> in <a href="https://github.com/acme/rocket">acme/rocket</a> <sub>2026-12-01</sub>
- Reviewed <a href="https://github.com/acme/rocket/pull/13">#13 Add fins</a> opened by <a href="https://github.com/hubot">@hubot</a> in <a href="https://github.com/acme/rocket">acme/rocket</a> <sub>2026-12-01</sub>
- Commented on <a href="https://github.com/acme/rocket/issues/7">#7 Leak</a> in <a href="https://github.com/acme/rocket">acme/rocket</a> <sub>2026-12-01</sub>
- Pushed to <a href="https://github.com/octocat/site/commits/feature/x"><code>feature/x</code></a> in <a href="https://github.com/octocat/site">octocat/site</a> <sub>2026-12-01</sub>
- Created new tag <a href="https://github.com/octocat/site/releases/tag/v1.0"><code>v1.0</code></a> in <a href="https://github.com/octocat/site">octocat/site</a> <sub>2026-12-01</sub>
- Deleted branch <code>old</code> in <a href="https://github.com/octocat/site">octocat/site</a> <sub>2026-12-01</sub>
- Forked <a href="https://github.com/acme/rocket">acme/rocket</a> to <a href="https://github.com/octocat/rocket">octocat/rocket</a> <sub>2026-12-01</sub>
- Released <a href="https://github.com/octocat/site/releases"><b>v1.0</b></a> of <a href="https://github.com/octocat/site">octocat/site</a> <sub>2026-12-01</sub>
- Added <a href="https://github.com/hubot">@hubot</a> as collaborator in <a href="https://github.com/octocat/site">octocat/site</a> <sub>2026-12-01</sub>
- Starred <a href="https://github.com/acme/rocket">acme/rocket</a> <sub>2026-12-01</sub>
- Made <a href="https://github.com/octocat/site">octocat/site</a> public <sub>2026-12-01</sub>
- Updated the <a href="https://github.com/octocat/site/wiki">wiki</a> of <a href="https://github.com/octocat/site">octocat/site</a> <sub>2026-12-01</sub>`
	if got != want {
		t.Errorf("Markdown =\n%s\nwant\n%s", got, want)
	}
	// The section passes the Markdown lint as the output format emits it.
	mdlint.Check(t, mdlint.Output, map[string]string{"output.md": markdown.Assemble([]markdown.Section{{Slug: activity.Name, Body: got}}, "")})
}

// TestMarkdown_ActionVerbs verifies the verb of each pull request and
// issue action, and that an action without one reads as an update.
func TestMarkdown_ActionVerbs(t *testing.T) {
	t.Parallel()
	for action, want := range map[string]string{
		"opened": "Opened", "closed": "Closed", "merged": "Merged", "reopened": "Reopened",
		"synchronize": "Updated", "labeled": "Updated",
	} {
		for _, eventType := range []plugins.EventType{plugins.EventTypePullRequest, plugins.EventTypeIssues} {
			got := renderActivityMarkdown(t, &activity.Result{Events: []activity.ActivityEvent{{
				Type: eventType, Repo: "acme/rocket", Visibility: activity.VisibilityPublic, Action: action, Number: 1,
			}}})
			if !strings.Contains(got, "- "+want+" <a ") {
				t.Errorf("%s %s: Markdown = %q, want the verb %s", eventType, action, got, want)
			}
		}
	}
}

// TestMarkdown_PrivateEventsKeepTheCardLine verifies that an event in a
// private repository shows only the card's verb and repository name:
// no link, title or diff stats.
func TestMarkdown_PrivateEventsKeepTheCardLine(t *testing.T) {
	t.Parallel()
	got := renderActivityMarkdown(t, &activity.Result{Events: []activity.ActivityEvent{{
		Type: plugins.EventTypePullRequest, Repo: "acme/secret", Visibility: activity.VisibilityPrivate,
		Action: "opened", Number: 3, Title: "Secret plan",
		Files: &activity.EventFiles{Changed: 1}, Lines: &activity.EventLines{Added: 1},
	}}})
	want := "### Recent activity\n\n- Opened PR in acme/secret"
	if got != want {
		t.Errorf("Markdown =\n%s\nwant\n%s", got, want)
	}
	if strings.Contains(got, "Secret plan") || strings.Contains(got, "<a ") {
		t.Errorf("private event leaks a title or link:\n%s", got)
	}
}

// TestMarkdown_EmptyAndSkipped verifies the empty state and that a
// skipped plugin renders nothing.
func TestMarkdown_EmptyAndSkipped(t *testing.T) {
	t.Parallel()
	if got := renderActivityMarkdown(t, &activity.Result{}); got != "### Recent activity\n\nNo recent activity" {
		t.Errorf("empty Markdown = %q", got)
	}
	if got := renderActivityMarkdown(t, &activity.Result{Skipped: true}); got != "" {
		t.Errorf("skipped Markdown = %q, want empty", got)
	}
}
