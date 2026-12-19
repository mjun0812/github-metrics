package activity_test

import (
	"context"
	"flag"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/locale"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/activity"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/golden"
)

// The -update flag is read by golden.Compare via flag.Lookup.
var _ = flag.Bool("update", false, "update golden files in tests/golden/...")

func fixedResult() *activity.Result {
	when := time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC)
	return &activity.Result{
		Events: []activity.ActivityEvent{
			{Type: "PushEvent", Repo: "octocat/alpha", Date: when, Visibility: "public"},
			{
				Type:       "PullRequestEvent",
				Repo:       "octocat/beta",
				Date:       when.Add(-1 * time.Hour),
				Visibility: "public",
				Files:      &activity.EventFiles{Changed: 2},
				Lines:      &activity.EventLines{Added: 34, Deleted: 5},
			},
		},
		Days: 14,
	}
}

// TestEventCategory_CoversEveryEventType asserts every event type
// GitHub documents has a plugin_activity_filter category, so a new
// plugins.EventType cannot silently fall into "other". DiscussionEvent
// is the deliberate exception: upstream has no category for it.
func TestEventCategory_CoversEveryEventType(t *testing.T) {
	t.Parallel()
	for _, typ := range plugins.EventTypes() {
		got := activity.EventCategory(typ)
		if wantOther := typ == plugins.EventTypeDiscussion; (got == "other") != wantOther {
			t.Errorf("EventCategory(%s) = %q, want other: %v", typ, got, wantOther)
		}
	}
	if got := activity.EventCategory(plugins.EventTypeOther); got != "other" {
		t.Errorf("EventCategory(Other) = %q, want other", got)
	}
}

// TestCategories_MatchEventCategories asserts the category list that
// plugin_activity_filter validates against is sorted, has no
// duplicates, and holds exactly the categories event types map to.
func TestCategories_MatchEventCategories(t *testing.T) {
	t.Parallel()
	if !slices.IsSorted(activity.Categories) || len(slices.Compact(slices.Clone(activity.Categories))) != len(activity.Categories) {
		t.Errorf("Categories = %v, want sorted and unique", activity.Categories)
	}
	used := slices.Clone(activity.Categories[:0])
	for _, typ := range append(plugins.EventTypes(), plugins.EventTypeOther) {
		c := activity.EventCategory(typ)
		if !slices.Contains(activity.Categories, c) {
			t.Errorf("EventCategory(%s) = %q, missing from Categories", typ, c)
		}
		used = append(used, c)
	}
	for _, c := range activity.Categories {
		if !slices.Contains(used, c) {
			t.Errorf("category %q has no event type", c)
		}
	}
}

// TestPartial_VerbByCategory asserts each event renders the octicon and
// verb of its plugin_activity_filter category, and that only
// uncategorised events fall back to the "other" octicon and their raw
// type.
func TestPartial_VerbByCategory(t *testing.T) {
	t.Parallel()
	otherIcon, _ := activity.EventOcticonAndVerb(plugins.EventTypeOther)
	cases := []struct {
		typ  plugins.EventType
		verb string
	}{
		{plugins.EventTypeCommitComment, "Commented"},
		{plugins.EventTypeIssueComment, "Commented"},
		{plugins.EventTypePullRequestReviewComment, "Commented"},
		{plugins.EventTypePullRequestReview, "Reviewed"},
		{plugins.EventTypeCreate, "Created"},
		{plugins.EventTypeDelete, "Deleted"},
		{plugins.EventTypeGollum, "Updated wiki"},
		{plugins.EventTypeMember, "Added collaborator"},
		{plugins.EventTypePublic, "Made public"},
		{plugins.EventTypeDiscussion, "DiscussionEvent"},
		{plugins.EventTypeOther, "Other"},
	}
	for _, tc := range cases {
		t.Run(string(tc.typ), func(t *testing.T) {
			t.Parallel()
			icon, verb := activity.EventOcticonAndVerb(tc.typ)
			if verb != tc.verb {
				t.Errorf("verb = %q, want %q", verb, tc.verb)
			}
			if wantOther := activity.EventCategory(tc.typ) == "other"; (icon == otherIcon) != wantOther {
				t.Errorf("uses the other octicon = %v, want %v", icon == otherIcon, wantOther)
			}
			data := plugins.NewData()
			data.SetPlugin(activity.Name, &activity.Result{
				Events: []activity.ActivityEvent{{Type: tc.typ, Repo: "octocat/alpha", Visibility: "public"}},
				Days:   14,
			})
			got, _, err := activity.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
			if err != nil {
				t.Fatalf("Partial: %v", err)
			}
			if !strings.Contains(got, ">"+tc.verb+" in <") || !strings.Contains(got, icon) {
				t.Errorf("rendered event lacks its verb %q or octicon:\n%s", tc.verb, got)
			}
		})
	}
}

func TestPartial_Activity_Golden(t *testing.T) {
	r := fixedResult()
	data := plugins.NewData()
	data.SetPlugin(activity.Name, r)
	pc := &templates.PartialContext{Data: data, Now: time.Now}
	got, _, err := activity.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	golden.Compare(t, []byte(got), "classic/m4/activity.svg")
}

// TestPartial_DateUsesConfiguredTimezone checks that event dates render
// in config_timezone rather than UTC.
func TestPartial_DateUsesConfiguredTimezone(t *testing.T) {
	t.Parallel()
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	data := plugins.NewData()
	data.Config.Timezone = plugins.TimezoneConfig{Name: "Asia/Tokyo", Location: tokyo}
	data.SetPlugin(activity.Name, &activity.Result{
		Events: []activity.ActivityEvent{{
			Type:       plugins.EventTypePush,
			Repo:       "octocat/alpha",
			Date:       time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC),
			Visibility: "public",
		}},
		Days: 14,
	})
	got, _, err := activity.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	if !strings.Contains(got, "1 Jan 2027") || strings.Contains(got, "31 Dec 2026") {
		t.Errorf("event date not rendered in Asia/Tokyo:\n%s", got)
	}
}

// TestPartial_DateUsesConfiguredLocale checks that event dates render in
// config_locale_datetime's medium date format.
func TestPartial_DateUsesConfiguredLocale(t *testing.T) {
	t.Parallel()
	japanese, err := locale.ResolveDateTime("ja")
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	data := plugins.NewData()
	data.Config.DateTimeLocale = plugins.DateTimeLocaleConfig{Locale: japanese}
	data.SetPlugin(activity.Name, &activity.Result{
		Events: []activity.ActivityEvent{{
			Type:       plugins.EventTypePush,
			Repo:       "octocat/alpha",
			Date:       time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC),
			Visibility: "public",
		}},
		Days: 14,
	})
	got, _, err := activity.Partial(context.Background(), &templates.PartialContext{Data: data, Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	if !strings.Contains(got, ">2026/12/31</text>") {
		t.Errorf("event date not rendered in ja:\n%s", got)
	}
}
