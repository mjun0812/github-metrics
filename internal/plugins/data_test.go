package plugins_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/plugins"
)

func TestParseEventType(t *testing.T) {
	t.Parallel()
	known := []plugins.EventType{
		plugins.EventTypeCommitComment,
		plugins.EventTypeCreate,
		plugins.EventTypeDelete,
		plugins.EventTypeDiscussion,
		plugins.EventTypeFork,
		plugins.EventTypeGollum,
		plugins.EventTypeIssueComment,
		plugins.EventTypeIssues,
		plugins.EventTypeMember,
		plugins.EventTypePublic,
		plugins.EventTypePullRequest,
		plugins.EventTypePullRequestReview,
		plugins.EventTypePullRequestReviewComment,
		plugins.EventTypePush,
		plugins.EventTypeRelease,
		plugins.EventTypeWatch,
		plugins.EventTypeOther,
	}
	for _, want := range known {
		got, ok := plugins.ParseEventType(string(want))
		if !ok || got != want {
			t.Errorf("ParseEventType(%q) = %q, %v; want %q, true", want, got, ok, want)
		}
	}
	if got, want := plugins.EventTypes(), known[:len(known)-1]; !slices.Equal(got, want) {
		t.Errorf("EventTypes() = %q, want every named type but Other: %q", got, want)
	}
	for _, s := range []string{"", "SponsorshipEvent", "pushevent", "Push"} {
		got, ok := plugins.ParseEventType(s)
		if ok || got != plugins.EventTypeOther {
			t.Errorf("ParseEventType(%q) = %q, %v; want %q, false", s, got, ok, plugins.EventTypeOther)
		}
	}
}

func TestEventsCover(t *testing.T) {
	t.Parallel()
	now := time.Now().UTC()
	events := []plugins.Event{
		{Type: plugins.EventTypePush, CreatedAt: now.Add(-time.Hour)},
		{Type: plugins.EventTypeWatch, CreatedAt: now.AddDate(0, 0, -3)},
	}
	partial := &plugins.EventsPartialError{Err: errors.New("502")}
	for _, tc := range []struct {
		name  string
		err   error
		since time.Time
		cover bool
	}{
		{"no error", nil, time.Time{}, true},
		{"other error", errors.New("502"), now.AddDate(0, 0, -2), false},
		{"no age bound", partial, time.Time{}, false},
		{"reaches past since", partial, now.AddDate(0, 0, -2), true},
		{"within latency of since", partial, now.AddDate(0, 0, -3).Add(time.Hour), false},
		{"short of since", partial, now.AddDate(0, 0, -7), false},
	} {
		if got := plugins.EventsCover(events, tc.err, tc.since); got != tc.cover {
			t.Errorf("%s: EventsCover = %v, want %v", tc.name, got, tc.cover)
		}
	}
}
