package activity

import (
	"fmt"
	"slices"
	"strings"
)

const (
	filterAll   = "all"
	filterOther = "other"
)

// eventCategories maps GitHub event types to the plugin_activity_filter
// categories upstream uses (source/plugins/activity/index.mjs). Event
// types missing here fall into filterOther.
var eventCategories = map[string]string{
	"CommitCommentEvent":            "comment",
	"CreateEvent":                   "ref/create",
	"DeleteEvent":                   "ref/delete",
	"ForkEvent":                     "fork",
	"GollumEvent":                   "wiki",
	"IssueCommentEvent":             "comment",
	"IssuesEvent":                   "issue",
	"MemberEvent":                   "member",
	"PublicEvent":                   "public",
	"PullRequestEvent":              "pr",
	"PullRequestReviewCommentEvent": "comment",
	"PullRequestReviewEvent":        "review",
	"PushEvent":                     "push",
	"ReleaseEvent":                  "release",
	"WatchEvent":                    "star",
}

func eventCategory(eventType string) string {
	if c, ok := eventCategories[eventType]; ok {
		return c
	}
	return filterOther
}

// filterValues lists every value plugin_activity_filter accepts.
func filterValues() []string {
	out := []string{filterAll, filterOther}
	for _, c := range eventCategories {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	slices.Sort(out)
	return out
}

// parseFilter validates plugin_activity_filter. It returns nil, keeping
// every event, when the list is empty or contains "all".
func parseFilter(values []string) (map[string]struct{}, error) {
	valid := filterValues()
	out := make(map[string]struct{}, len(values))
	for _, v := range values {
		c := strings.ToLower(v)
		if !slices.Contains(valid, c) {
			return nil, fmt.Errorf("activity: plugin_activity_filter: unknown filter %q (want one of %s)",
				v, strings.Join(valid, ", "))
		}
		out[c] = struct{}{}
	}
	if _, all := out[filterAll]; all || len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

func (in inputs) keepsCategory(eventType string) bool {
	if in.filter == nil {
		return true
	}
	_, ok := in.filter[eventCategory(eventType)]
	return ok
}

// ignoredBy reports whether plugin_activity_ignored drops the event. Like
// upstream it matches the author of the issue or pull request the event
// is about, the commenter on a commit, or the added member; a push is
// dropped when every one of its commits has an ignored author email.
func (e rawEvent) ignoredBy(ignored map[string]struct{}) bool {
	if len(ignored) == 0 {
		return false
	}
	has := func(s string) bool {
		_, ok := ignored[strings.ToLower(s)]
		return s != "" && ok
	}
	payload := e.Payload
	switch e.Type {
	case "CommitCommentEvent":
		return payload.Comment != nil && has(payload.Comment.User.Login)
	case "IssueCommentEvent", "IssuesEvent":
		return payload.Issue != nil && has(payload.Issue.User.Login)
	case "MemberEvent":
		return payload.Member != nil && has(payload.Member.Login)
	case "PullRequestEvent", "PullRequestReviewEvent", "PullRequestReviewCommentEvent":
		return payload.PullRequest != nil && has(payload.PullRequest.User.Login)
	case "PushEvent":
		if len(payload.Commits) == 0 {
			return false
		}
		for _, c := range payload.Commits {
			if !has(c.Author.Email) {
				return false
			}
		}
		return true
	}
	return false
}
