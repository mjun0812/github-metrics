package githubhtml_test

import (
	"bytes"
	"context"
	"log/slog"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/githubhtml"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

// The TestLive tests read real github.com pages and fail when GitHub
// changes the HTML the parsers depend on. They need the network;
// `go test -short` skips them.

const (
	liveAttempts   = 3
	liveRetryDelay = 5 * time.Second
)

// live returns what fetch reads from github.com. It retries a failed
// fetch, so that a passing network or rate-limit failure does not read as
// a change of the HTML. It fails t when the parser logs a warning.
func live[T any](t *testing.T, fetch func(context.Context, *githubhtml.Client) (T, error)) T {
	t.Helper()
	if testing.Short() {
		t.Skip("reads github.com")
	}
	var logs bytes.Buffer
	client := githubhtml.New(httpx.New(httpx.Options{}), slog.New(slog.NewTextHandler(&logs, nil)))
	for attempt := 1; ; attempt++ {
		value, err := fetch(t.Context(), client)
		if err == nil {
			if logs.Len() != 0 {
				t.Errorf("the parser logged: %s", logs.String())
			}
			return value
		}
		if attempt == liveAttempts {
			t.Fatalf("after %d attempts: %v", attempt, err)
		}
		time.Sleep(liveRetryDelay)
	}
}

// TestLive_ProfilePage reads the profiles of users who show a timezone or
// an ORCID iD. Each needs only one of its users, as a user can hide it.
func TestLive_ProfilePage(t *testing.T) {
	t.Parallel()
	timezones, orcids := 0, 0
	for _, login := range []string{"jayvdb", "lowlighter", "mjun0812"} {
		page := live(t, func(ctx context.Context, client *githubhtml.Client) (*githubhtml.ProfilePage, error) {
			return client.ProfilePage(ctx, login)
		})
		t.Logf("%s: %+v", login, *page)
		if page.HoursAheadOfUTC != "" {
			timezones++
			if hours, err := strconv.ParseFloat(page.HoursAheadOfUTC, 64); err != nil || hours < -12 || hours > 14 {
				t.Errorf("%s: UTC offset %q is not a number of hours", login, page.HoursAheadOfUTC)
			}
		}
		if page.ORCID != "" {
			orcids++
		}
	}
	if timezones == 0 {
		t.Error("no profile shows a timezone: did the localTime entry change?")
	}
	if orcids == 0 {
		t.Error("no profile shows an ORCID iD: did the social entries change?")
	}
}

// TestLive_AdvisoryCredits reads a user with several pages of credits, so
// it covers the paging, and one with none.
func TestLive_AdvisoryCredits(t *testing.T) {
	t.Parallel()
	credits := live(t, func(ctx context.Context, client *githubhtml.Client) (*githubhtml.AdvisoryCredits, error) {
		return client.AdvisoryCredits(ctx, "JLLeitschuh")
	})
	if credits.Total <= 25 || len(credits.List) != credits.Total {
		t.Fatalf("listed %d of %d advisories, want all of more than one page", len(credits.List), credits.Total)
	}
	t.Logf("%d advisories, the first %+v", credits.Total, credits.List[0])
	withCVE := 0
	for _, advisory := range credits.List {
		if advisory.CVEID != "" {
			withCVE++
		}
		if _, err := time.Parse(time.RFC3339, advisory.PublishedAt); err != nil {
			t.Errorf("%s: publication date: %v", advisory.GHSAID, err)
		}
		if advisory.Summary == "" || advisory.Severity == "" {
			t.Errorf("incomplete advisory %+v", advisory)
		}
	}
	if withCVE == 0 {
		t.Error("no advisory has a CVE ID")
	}

	none := live(t, func(ctx context.Context, client *githubhtml.Client) (*githubhtml.AdvisoryCredits, error) {
		return client.AdvisoryCredits(ctx, "octocat")
	})
	if none.Total != 0 || len(none.List) != 0 {
		t.Errorf("octocat has credits: %+v", none)
	}
}

// TestLive_StarredTopics reads the starred topics of a user with more
// than a page of them, in two orders.
func TestLive_StarredTopics(t *testing.T) {
	t.Parallel()
	orders := map[string]string{}
	for _, sort := range []string{"stars", "created"} {
		list := live(t, func(ctx context.Context, client *githubhtml.Client) ([]githubhtml.Topic, error) {
			return client.StarredTopics(ctx, "lowlighter", sort)
		})
		if len(list) < 10 {
			t.Fatalf("%s: %d topics, want a page of them", sort, len(list))
		}
		t.Logf("%s: %d topics, the first %+v", sort, len(list), list[0])
		displayNames, icons, descriptions := 0, 0, 0
		for _, topic := range list {
			orders[sort] += topic.URL + " "
			if topic.Name != strings.TrimPrefix(topic.URL, "/topics/") {
				displayNames++
			}
			if strings.HasPrefix(topic.Icon, "https://") {
				icons++
			}
			if topic.Description != "" {
				descriptions++
			}
		}
		// The parser falls back to the slug for a name it cannot find.
		if displayNames == 0 || icons == 0 || descriptions == 0 {
			t.Errorf("%s: of %d topics, %d have a display name, %d an icon and %d a description",
				sort, len(list), displayNames, icons, descriptions)
		}
	}
	if orders["stars"] == orders["created"] {
		t.Error("the sort parameter does not change the order")
	}
}
