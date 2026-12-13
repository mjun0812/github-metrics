package repositories_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/repositories"
	"github.com/mjun0812/github-metrics/internal/templates"
)

func newPC(t *testing.T, r *repositories.Result) *templates.PartialContext {
	t.Helper()
	data := plugins.NewData()
	data.SetPlugin(repositories.Name, r)
	return &templates.PartialContext{Data: data}
}

func render(t *testing.T, r *repositories.Result) string {
	t.Helper()
	got, _, err := repositories.Partial(context.Background(), newPC(t, r))
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	return got
}

// TestPartial_PinnedAppendedAfterFeatured pins #555: when `r.Pinned`
// holds repos distinct from `r.Featured`, they are appended after the
// featured cards inside the same `largeable-flex-wrap` section.
func TestPartial_PinnedAppendedAfterFeatured(t *testing.T) {
	t.Parallel()
	got := render(t, &repositories.Result{
		Featured: []plugins.Repository{
			{NameWithOwner: "octocat/featured-a", URL: "https://github.com/octocat/featured-a", Stars: 50},
		},
		Pinned: []plugins.Repository{
			{NameWithOwner: "octocat/pinned-x", URL: "https://github.com/octocat/pinned-x", Stars: 20},
			{NameWithOwner: "octocat/pinned-y", URL: "https://github.com/octocat/pinned-y", Stars: 10},
		},
	})
	if n := strings.Count(got, `<g class="repository"`); n != 3 {
		t.Fatalf("want 3 repository cards (1 featured + 2 pinned), got %d:\n%s", n, got)
	}
	// Order: featured first, pinned after.
	fi := strings.Index(got, "octocat/featured-a")
	pi := strings.Index(got, "octocat/pinned-x")
	if fi < 0 || pi < 0 || fi >= pi {
		t.Errorf("expected featured-a to appear before pinned-x; featured idx=%d pinned idx=%d:\n%s", fi, pi, got)
	}
}

// TestPartial_PinnedPartialOverlap covers the realistic case where some
// pinned repos overlap with featured (high stars) and others do not.
// The dedup keeps the featured ordering and appends only the distinct
// pinned items.
func TestPartial_PinnedPartialOverlap(t *testing.T) {
	t.Parallel()
	got := render(t, &repositories.Result{
		Featured: []plugins.Repository{
			{NameWithOwner: "octocat/popular", URL: "https://github.com/octocat/popular", Stars: 100},
			{NameWithOwner: "octocat/second", URL: "https://github.com/octocat/second", Stars: 50},
		},
		Pinned: []plugins.Repository{
			{NameWithOwner: "octocat/popular", URL: "https://github.com/octocat/popular", Stars: 100}, // dup
			{NameWithOwner: "octocat/pet-project", URL: "https://github.com/octocat/pet-project", Stars: 3},
		},
	})
	if n := strings.Count(got, `<g class="repository"`); n != 3 {
		t.Fatalf("want 3 cards (popular + second + pet-project), got %d:\n%s", n, got)
	}
	if strings.Count(got, "octocat/popular") != 2 {
		t.Errorf("popular should appear exactly twice in output (URL + label):\n%s", got)
	}
	if !strings.Contains(got, "octocat/pet-project") {
		t.Errorf("missing distinct pinned repo pet-project:\n%s", got)
	}
}

// TestPartial_SectionOrder checks plugin_repositories_order decides
// whether the featured or the pinned section is drawn first, by the
// position of each in the list as upstream: a section the list leaves
// out comes first, and the default draws featured first.
func TestPartial_SectionOrder(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		order       any
		pinnedFirst bool
	}{
		{"unset", nil, false},
		{"default", "featured, pinned, starred, random", false},
		{"pinned first", "pinned, featured", true},
		{"case-insensitive", "Pinned, Featured", true},
		{"featured left out", "pinned, starred", false},
		{"pinned left out", "featured, starred", true},
		{"neither listed", "starred, random", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			in := map[string]any{"plugin_repositories_pinned": 6, "plugin_repositories_batch": 1}
			if tc.order != nil {
				in["plugin_repositories_order"] = tc.order
			}
			r, _ := runWithPinned(t, in)
			got := render(t, r)
			// gamma is the most-starred, so the only featured repository;
			// pin1 is pinned and not featured.
			featuredAt := strings.Index(got, "octocat/gamma")
			pinnedAt := strings.Index(got, "octocat/pin1")
			if featuredAt < 0 || pinnedAt < 0 {
				t.Fatalf("featured gamma at %d, pinned pin1 at %d; want both drawn:\n%s", featuredAt, pinnedAt, got)
			}
			if gotPinnedFirst := pinnedAt < featuredAt; gotPinnedFirst != tc.pinnedFirst {
				t.Errorf("pinned drawn first = %v, want %v", gotPinnedFirst, tc.pinnedFirst)
			}
		})
	}
}

// TestPartial_DuplicateKeptBySectionDrawnFirst checks a repository both
// featured and pinned is drawn once, in whichever section comes first.
func TestPartial_DuplicateKeptBySectionDrawnFirst(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		order string
		want  []string
	}{
		{"featured, pinned", []string{"octocat/gamma", "octocat/alpha", "octocat/pin1"}},
		{"pinned, featured", []string{"octocat/alpha", "octocat/pin1", "octocat/gamma"}},
	} {
		r, _ := runWithPinned(t, map[string]any{
			"plugin_repositories_pinned": 2,
			"plugin_repositories_batch":  2,
			"plugin_repositories_order":  tc.order,
		})
		got := render(t, r)
		if n := strings.Count(got, `<g class="repository"`); n != len(tc.want) {
			t.Errorf("%s: %d repository cards, want %d:\n%s", tc.order, n, len(tc.want), got)
		}
		positions := make([]int, len(tc.want))
		for index, name := range tc.want {
			positions[index] = strings.Index(got, name)
		}
		if !slices.IsSorted(positions) || positions[0] < 0 {
			t.Errorf("%s: positions of %v = %v, want drawn in that order", tc.order, tc.want, positions)
		}
	}
}
