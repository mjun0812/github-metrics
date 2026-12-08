package activity

import (
	"fmt"
	"slices"
	"strings"

	"github.com/mjun0812/github-metrics/internal/plugins"
)

// category is an event category upstream uses for
// plugin_activity_filter (source/plugins/activity/index.mjs) and for
// choosing how classic/partials/activity.ejs renders an event.
type category string

// Event categories, the values of plugin_activity_filter besides
// filterAll.
const (
	categoryComment   category = "comment"
	categoryFork      category = "fork"
	categoryIssue     category = "issue"
	categoryMember    category = "member"
	categoryOther     category = "other"
	categoryPR        category = "pr"
	categoryPublic    category = "public"
	categoryPush      category = "push"
	categoryRefCreate category = "ref/create"
	categoryRefDelete category = "ref/delete"
	categoryRelease   category = "release"
	categoryReview    category = "review"
	categoryStar      category = "star"
	categoryWiki      category = "wiki"
)

// categories lists every category, sorted.
var categories = []category{
	categoryComment, categoryFork, categoryIssue, categoryMember,
	categoryOther, categoryPR, categoryPublic, categoryPush,
	categoryRefCreate, categoryRefDelete, categoryRelease,
	categoryReview, categoryStar, categoryWiki,
}

// filterAll is the plugin_activity_filter value that keeps every
// category.
const filterAll = "all"

// eventCategories maps GitHub event types to their category. Event
// types missing here, such as plugins.EventTypeDiscussion and
// plugins.EventTypeOther, fall into categoryOther.
var eventCategories = map[plugins.EventType]category{
	plugins.EventTypeCommitComment:            categoryComment,
	plugins.EventTypeCreate:                   categoryRefCreate,
	plugins.EventTypeDelete:                   categoryRefDelete,
	plugins.EventTypeFork:                     categoryFork,
	plugins.EventTypeGollum:                   categoryWiki,
	plugins.EventTypeIssueComment:             categoryComment,
	plugins.EventTypeIssues:                   categoryIssue,
	plugins.EventTypeMember:                   categoryMember,
	plugins.EventTypePublic:                   categoryPublic,
	plugins.EventTypePullRequest:              categoryPR,
	plugins.EventTypePullRequestReviewComment: categoryComment,
	plugins.EventTypePullRequestReview:        categoryReview,
	plugins.EventTypePush:                     categoryPush,
	plugins.EventTypeRelease:                  categoryRelease,
	plugins.EventTypeWatch:                    categoryStar,
}

func eventCategory(eventType plugins.EventType) category {
	if c, ok := eventCategories[eventType]; ok {
		return c
	}
	return categoryOther
}

// filterValues lists every value plugin_activity_filter accepts.
func filterValues() []string {
	out := make([]string, 0, 1+len(categories))
	out = append(out, filterAll)
	for _, c := range categories {
		out = append(out, string(c))
	}
	return out
}

// parseFilter validates plugin_activity_filter. It returns nil, keeping
// every event, when the list is empty or contains "all".
func parseFilter(values []string) (map[category]struct{}, error) {
	out := make(map[category]struct{}, len(values))
	all := false
	for _, v := range values {
		s := strings.ToLower(v)
		if s == filterAll {
			all = true
			continue
		}
		c := category(s)
		if !slices.Contains(categories, c) {
			return nil, fmt.Errorf("activity: plugin_activity_filter: unknown filter %q (want one of %s)",
				v, strings.Join(filterValues(), ", "))
		}
		out[c] = struct{}{}
	}
	if all || len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func (in inputs) keepsCategory(eventType plugins.EventType) bool {
	if in.filter == nil {
		return true
	}
	_, ok := in.filter[eventCategory(eventType)]
	return ok
}

// ignoreSet holds the lowercased logins and commit emails whose events
// plugin_activity_ignored drops.
type ignoreSet map[string]struct{}

// ignores reports whether plugin_activity_ignored drops the event. Like
// upstream it matches the author of the issue or pull request the event
// is about, the commenter on a commit, or the added member; a push is
// dropped when every one of its commits has an ignored author email.
func (s ignoreSet) ignores(event plugins.Event) bool {
	if len(s) == 0 {
		return false
	}
	has := func(v string) bool {
		_, ok := s[strings.ToLower(v)]
		return v != "" && ok
	}
	switch event.Type {
	case plugins.EventTypeCommitComment:
		return has(event.CommentAuthor)
	case plugins.EventTypeIssueComment, plugins.EventTypeIssues:
		return has(event.IssueAuthor)
	case plugins.EventTypeMember:
		return has(event.Member)
	case plugins.EventTypePullRequest, plugins.EventTypePullRequestReview, plugins.EventTypePullRequestReviewComment:
		return event.PullRequest != nil && has(event.PullRequest.Author)
	case plugins.EventTypePush:
		if len(event.CommitEmails) == 0 {
			return false
		}
		for _, email := range event.CommitEmails {
			if !has(email) {
				return false
			}
		}
		return true
	}
	return false
}
