package dataprovider

import (
	"testing"
	"time"
)

// TestCalendarWindows_SundayAlignedNoMidWeekSplit pins the #781 fix for
// the shared trailing-year calendar: every window boundary lands on a
// Sunday (GitHub's week start) so no calendar week is returned as two
// partial weeks in adjacent windows (which the isocalendar/calendar
// CommitCalendar fallback consumes week-by-week and would render broken).
func TestCalendarWindows_SundayAlignedNoMidWeekSplit(t *testing.T) {
	// A Wednesday "now" so the un-snapped trailing-year start would fall
	// mid-week without the Sunday snap.
	now := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
	windows := calendarWindows(now)
	if len(windows) < 2 {
		t.Fatalf("expected the trailing year to split into >=2 windows, got %d", len(windows))
	}

	if wd := windows[0][0].Weekday(); wd != time.Sunday {
		t.Errorf("first window starts on %s, want Sunday", wd)
	}
	if h := windows[0][0].Hour(); h != 0 {
		t.Errorf("first window start hour = %d, want 0 (UTC midnight)", h)
	}

	for i, w := range windows {
		start, end := w[0], w[1]
		if !start.Before(end) {
			t.Fatalf("window %d has non-increasing range %v..%v", i, start, end)
		}
		if i > 0 {
			// Interior window starts are Sundays at UTC midnight.
			if start.Weekday() != time.Sunday || start.Hour() != 0 {
				t.Errorf("window %d starts at %v, want a Sunday 00:00 UTC", i, start)
			}
			// Tiling with no gap/overlap.
			prevEnd := windows[i-1][1]
			if !start.Equal(prevEnd.Add(time.Millisecond)) {
				t.Errorf("window %d start %v does not abut previous end %v", i, start, prevEnd)
			}
		}
	}
	if got := windows[len(windows)-1][1]; !got.Equal(now.Add(-time.Millisecond)) {
		t.Errorf("last window ends at %v, want now-1ms (%v)", got, now.Add(-time.Millisecond))
	}
}

// TestLifetimeWindows checks the windows cover every day from the day the
// account was created, or from the start of GitHub's trailing year when
// that is earlier, until now once, as GitHub counts whole UTC days, and
// that none is longer than the year GitHub accepts.
func TestLifetimeWindows(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
	trailingYear := time.Date(2025, 7, 8, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		createdAt time.Time
		now       time.Time
		wantStart time.Time
		want      int
	}{
		"mid-day":            {time.Date(2011, 9, 3, 15, 26, 22, 0, time.UTC), now, time.Date(2011, 9, 3, 0, 0, 0, 0, time.UTC), 15},
		"leap day":           {time.Date(2012, 2, 29, 23, 59, 59, 0, time.UTC), now, time.Date(2012, 2, 29, 0, 0, 0, 0, time.UTC), 15},
		"other zone":         {time.Date(2025, 1, 1, 1, 0, 0, 0, time.FixedZone("", 9*60*60)), now, time.Date(2024, 12, 31, 0, 0, 0, 0, time.UTC), 2},
		"over a year":        {time.Date(2025, 7, 7, 12, 0, 0, 0, time.UTC), now, time.Date(2025, 7, 7, 0, 0, 0, 0, time.UTC), 2},
		"exactly a year":     {time.Date(2025, 7, 15, 12, 0, 0, 0, time.UTC), now, trailingYear, 2},
		"today":              {time.Date(2026, 7, 15, 11, 0, 0, 0, time.UTC), now, trailingYear, 2},
		"a year to midnight": {time.Date(2025, 7, 15, 12, 0, 0, 0, time.UTC), now.Truncate(24 * time.Hour), trailingYear, 2},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			windows := lifetimeWindows(tc.createdAt, tc.now)
			if len(windows) != tc.want {
				t.Fatalf("got %d windows, want %d", len(windows), tc.want)
			}
			if !windows[0].from.Equal(tc.wantStart) {
				t.Errorf("first window starts at %v, want %v", windows[0].from, tc.wantStart)
			}
			if last := windows[len(windows)-1]; !last.to.Equal(tc.now) {
				t.Errorf("last window ends at %v, want now (%v)", last.to, tc.now)
			}
			for i, window := range windows {
				if !window.from.Equal(window.from.Truncate(24 * time.Hour)) {
					t.Errorf("window %d starts at %v, want UTC midnight", i, window.from)
				}
				if window.from.After(*window.to) || window.to.Sub(*window.from) >= 365*24*time.Hour {
					t.Errorf("window %d is %v..%v, want at most a year", i, window.from, window.to)
				}
				if i > 0 && !window.from.Equal(windows[i-1].to.Add(time.Millisecond)) {
					t.Errorf("window %d starts at %v, want 1ms after %v", i, window.from, windows[i-1].to)
				}
			}
		})
	}
}
