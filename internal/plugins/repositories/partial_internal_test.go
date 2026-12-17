package repositories

import (
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/locale"
)

// TestFormatCreated pins the upstream repositories/index.mjs date logic:
// < 1 day → "N hour(s) ago", < 30 days → "N day(s) ago", else the
// absolute date in the locale's medium format. A zero time yields "" so the caller
// skips the "created" span entirely (#466).
func TestFormatCreated(t *testing.T) {
	t.Parallel()
	now := time.Date(2024, time.October, 26, 12, 0, 0, 0, time.UTC)
	// Absolute-date cases need a reference "now" far enough ahead that the
	// 30-day relative window has elapsed; otherwise they fall into the
	// "N days ago" branch.
	later := time.Date(2024, time.December, 31, 12, 0, 0, 0, time.UTC)
	french, err := locale.ResolveDateTime("fr")
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name       string
		in         time.Time
		now        time.Time
		dateLocale locale.DateTime
		want       string
	}{
		{"zero skips span", time.Time{}, now, locale.DateTime{}, ""},
		{"hours ago singular", now.Add(-30 * time.Minute), now, locale.DateTime{}, "1 hour ago"},
		{"hours ago plural", now.Add(-3 * time.Hour), now, locale.DateTime{}, "3 hours ago"},
		{"days ago plural", now.Add(-5 * 24 * time.Hour), now, locale.DateTime{}, "5 days ago"},
		{"absolute date default locale", time.Date(2024, time.October, 6, 0, 0, 0, 0, time.UTC), later, locale.DateTime{}, "6 Oct 2024"},
		{"absolute date french", time.Date(2024, time.October, 6, 0, 0, 0, 0, time.UTC), later, french, "6 oct. 2024"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := formatCreated(tc.in, tc.now, tc.dateLocale); got != tc.want {
				t.Errorf("formatCreated(%v) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
