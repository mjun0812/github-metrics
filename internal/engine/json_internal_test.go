package engine

import (
	"context"
	"encoding/json"
	"slices"
	"sort"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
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

type skipResult struct {
	Skipped bool `json:"skipped,omitempty"`
	Value   int  `json:"value"`
}

func (r *skipResult) IsSkipped() bool { return r.Skipped }

// TestMarshalEnabled_OmitsDisabledPlugins asserts the JSON of a computed
// request lists only the plugins its plugin_<name> inputs enable, as
// upstream does, and a sub-plugin only when its parent is enabled and it
// did not skip, while MarshalWithProvider still writes every plugin.
func TestMarshalEnabled_OmitsDisabledPlugins(t *testing.T) {
	t.Parallel()

	data := plugins.NewData()
	for name, result := range map[string]any{
		"stars":             &skipResult{Value: 1},
		"habits":            &skipResult{Value: 1},
		"traffic":           &skipResult{Value: 1},
		"languages":         &skipResult{Value: 1},
		"languages.indepth": &skipResult{Value: 1},
		"languages.recent":  &skipResult{Skipped: true, Value: 1},
		"people.extra":      &skipResult{Value: 1},
	} {
		data.SetPlugin(name, result)
	}
	inputs := map[string]any{
		"plugin_stars":     true,
		"plugin_habits":    "true",
		"plugin_traffic":   false,
		"plugin_languages": true,
	}

	keys := func(body []byte) []string {
		t.Helper()
		var got struct {
			Plugins map[string]any `json:"plugins"`
		}
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatalf("decode: %v", err)
		}
		names := make([]string, 0, len(got.Plugins))
		for name := range got.Plugins {
			names = append(names, name)
		}
		sort.Strings(names)
		return names
	}

	body, err := marshalEnabled(context.Background(), data, dataprovidertest.FromData(data), inputs)
	if err != nil {
		t.Fatalf("marshalEnabled: %v", err)
	}
	if got, want := keys(body), []string{"habits", "languages", "languages.indepth", "stars"}; !slices.Equal(got, want) {
		t.Errorf("enabled plugins = %v, want %v", got, want)
	}

	body, err = MarshalWithProvider(context.Background(), data, dataprovidertest.FromData(data))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if got := keys(body); len(got) != 7 {
		t.Errorf("Marshal plugins = %v, want all 7", got)
	}
}
