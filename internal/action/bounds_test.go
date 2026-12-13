package action

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/metadata"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

func ptr(f float64) *float64 { return &f }

func TestClampNumberInputs(t *testing.T) {
	t.Parallel()
	const (
		dur    = "plugin_languages_analysis_timeout" // in pluginutil.DurationUnits, as minutes
		durSec = "retries_delay"                     // in pluginutil.DurationUnits, as seconds
	)
	bounds := map[string]metadata.Input{
		"timeout": {Type: "number", Min: ptr(1), Max: ptr(60)},
		"limit":   {Type: "number", Min: ptr(0)},
		"size":    {Type: "number", Max: ptr(64)},
		dur:       {Type: "number", Min: ptr(1), Max: ptr(60)},
		durSec:    {Type: "number", Min: ptr(0), Max: ptr(3600)},
	}
	for _, tc := range []struct {
		name  string
		key   string
		in    any
		want  any
		warns bool
	}{
		{"string above max", "timeout", "90", "60", true},
		{"string below min", "timeout", "0", "1", true},
		{"string fractional in range kept as given", "timeout", " 7.50 ", " 7.50 ", false},
		{"string in range kept as given", "timeout", "015", "015", false},
		{"float64 above max", "timeout", 90.5, 60.0, true},
		{"int below min", "timeout", -3, 1, true},
		{"int64 above max", "timeout", int64(61), int64(60), true},
		{"min only", "limit", "-1", "0", true},
		{"max only", "size", 100, 64, true},
		{"max only, large negative left", "size", -100, -100, false},
		{"not a number left", "timeout", "soon", "soon", false},
		{"NaN left", "timeout", "NaN", "NaN", false},
		{"Inf left", "timeout", "+Inf", "+Inf", false},
		{"empty left", "timeout", "", "", false},
		{"bool left", "timeout", true, true, false},
		{"unbounded input left", "other", "1000", "1000", false},
		{"duration above max", dur, "2h", "60", true},
		{"duration with min suffix above max", dur, "90min", "60", true},
		{"duration below min", dur, "30s", "1", true},
		{"duration in range kept as given", dur, "45min", "45min", false},
		{"duration number above max", dur, "90", "60", true},
		{"duration number beyond time.Duration above max", dur, "1000000000", "60", true},
		{"duration number beyond time.Duration below min", dur, -1e12, 1.0, true},
		{"duration not parsable left", dur, "soon", "soon", false},
		{"unit string on a non-duration input left", "timeout", "2h", "2h", false},
		{"seconds duration above max", durSec, "2h", "3600", true},
		{"seconds duration in range kept as given", durSec, "5m", "5m", false},
		{"seconds number above max", durSec, 7200, 3600, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			inputs := map[string]any{tc.key: tc.in}
			ClampNumberInputs(inputs, bounds, slog.New(slog.NewTextHandler(&buf, nil)))
			if got := inputs[tc.key]; got != tc.want {
				t.Errorf("%s = %#v, want %#v", tc.key, got, tc.want)
			}
			warned := strings.Contains(buf.String(), "level=WARN") &&
				strings.Contains(buf.String(), "input="+tc.key)
			if warned != tc.warns {
				t.Errorf("warned = %v, want %v:\n%s", warned, tc.warns, buf.String())
			}
		})
	}
}

// Every input layer is clamped: env, INPUTS JSON and CLI flags.
func TestAssembleInputs_ClampsNumberInputs(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		"INPUT_PLUGIN_LANGUAGES_ANALYSIS_TIMEOUT": "90",
		"INPUTS": `{"retries": 50}`,
	}
	cf := &CLIFlags{Plugins: map[string]string{"plugin_people_size": "4", "plugin_stars_limit": "150"}}
	inputs, _, err := assembleInputs(cf, env)
	if err != nil {
		t.Fatalf("assembleInputs: %v", err)
	}
	for key, want := range map[string]any{
		"plugin_languages_analysis_timeout": "60",
		"retries":                           10.0,
		"plugin_people_size":                "8",
		// GitHub rejects a connection first above 100 (#472).
		"plugin_stars_limit": "100",
	} {
		if got := inputs[key]; got != want {
			t.Errorf("%s = %#v, want %#v", key, got, want)
		}
	}
}

// Every duration input must have metadata limits, or its unit strings
// would never be clamped.
func TestDurationUnits_HaveBounds(t *testing.T) {
	t.Parallel()
	for key := range pluginutil.DurationUnits {
		if !metadata.Inputs()[key].Bounded() {
			t.Errorf("%s is in pluginutil.DurationUnits but has no metadata.yml limits", key)
		}
	}
}
