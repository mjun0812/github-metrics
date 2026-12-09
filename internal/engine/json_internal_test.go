package engine

import (
	"encoding/json"
	"testing"

	"github.com/mjun0812/github-metrics/internal/plugins"
)

func TestCalendarWeeks_SplitsOnSunday(t *testing.T) {
	t.Parallel()
	days := []plugins.ContributionDay{
		{Weekday: 5, Color: "a"},
		{Weekday: 6, Color: "b"},
		{Weekday: 0, Color: "c"},
		{Weekday: 1, Color: "d"},
	}
	got, _ := json.Marshal(calendarWeeks(days))
	want := `[{"contributionDays":[{"color":"a"},{"color":"b"}]},{"contributionDays":[{"color":"c"},{"color":"d"}]}]`
	if string(got) != want {
		t.Errorf("calendarWeeks = %s, want %s", got, want)
	}
}
