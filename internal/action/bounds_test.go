package action

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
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
		{"uint64 above max", "size", uint64(1) << 63, 64, true},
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

func TestRestrictValueInputs(t *testing.T) {
	t.Parallel()
	decl := map[string]metadata.Input{
		"mode":  {Type: "string", Default: "a", Values: []metadata.Scalar{"a", "b"}},
		"types": {Type: "array", Format: metadata.Formats{"comma-separated"}, Values: []metadata.Scalar{"x", "y"}},
		"flags": {Type: "array", Format: metadata.Formats{"space-separated"}, Values: []metadata.Scalar{"--x", "--y"}},
		"free":  {Type: "string"},
	}
	for _, tc := range []struct {
		name  string
		key   string
		in    any
		want  any
		warns bool
	}{
		{"string allowed", "mode", "b", "b", false},
		{"string allowed in another case", "mode", "B", "b", false},
		{"array all allowed spelled as declared", "types", "X, y", "x, y", false},
		{"array drops unknown items", "types", "x, z, y", "x, y", true},
		{"array list drops unknown items", "types", []any{"z", "y"}, "y", true},
		{"array all unknown becomes empty", "types", "z", "", true},
		{"space-separated joins with spaces", "flags", "--x --z --y", "--x --y", true},
		{"no values left", "free", "anything", "anything", false},
		{"undeclared left", "other", "anything", "anything", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			inputs := map[string]any{tc.key: tc.in}
			if err := RestrictValueInputs(inputs, map[string]string{}, decl, slog.New(slog.NewTextHandler(&buf, nil))); err != nil {
				t.Fatalf("RestrictValueInputs: %v", err)
			}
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

// Every input layer is kept to its values: env, INPUTS JSON, the
// config file and CLI flags.
func TestAssembleInputs_RestrictsValueInputs(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "metrics.yaml"), []byte("plugins:\n  languages_details: [Bytes-Size, nope]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"GITHUB_WORKSPACE":           dir,
		"INPUT_CONFIG":               "metrics.yaml",
		"INPUT_PLUGIN_NOTABLE_TYPES": "commit, push",
		"INPUTS":                     `{"plugin_topics_mode": "ICONS"}`,
	}
	cf := &CLIFlags{Plugins: map[string]string{"plugin_people_types": "followers, thanks, nope", "debug_flags": "--cakeday --nope"}}
	inputs, _, err := assembleInputs(cf, env)
	if err != nil {
		t.Fatalf("assembleInputs: %v", err)
	}
	for key, want := range map[string]any{
		"plugin_notable_types":     "commit",
		"plugin_topics_mode":       "icons",
		"plugin_people_types":      "followers",
		"plugin_languages_details": "bytes-size",
		"debug_flags":              "",
	} {
		if got := inputs[key]; got != want {
			t.Errorf("%s = %#v, want %#v", key, got, want)
		}
	}
}

// An unsupported value fails the run for a string input, naming its
// layer, and is dropped with its own warning from an array.
func TestRestrictValueInputs_Unsupported(t *testing.T) {
	t.Parallel()
	decl := map[string]metadata.Input{
		"format": {Type: "string", Default: "svg", Values: []metadata.Scalar{"svg"}, UnsupportedValues: []metadata.Scalar{"pdf"}},
		"passes": {Type: "array", Format: metadata.Formats{"comma-separated"}, Values: []metadata.Scalar{"css"}, UnsupportedValues: []metadata.Scalar{"svg"}},
		"flags":  {Type: "array", Format: metadata.Formats{"space-separated"}, UnsupportedValues: []metadata.Scalar{"--x"}},
	}
	var buf bytes.Buffer
	inputs := map[string]any{"format": "PDF", "passes": "css, svg", "flags": "--x"}
	err := RestrictValueInputs(inputs, map[string]string{"format": "config"}, decl, slog.New(slog.NewTextHandler(&buf, nil)))
	if err == nil || !strings.Contains(err.Error(), `input format (from config file): "PDF" is not supported by this project`) {
		t.Errorf("RestrictValueInputs error = %v, want format unsupported", err)
	}
	if inputs["passes"] != "css" || inputs["flags"] != "" {
		t.Errorf("passes = %#v, flags = %#v, want css and empty", inputs["passes"], inputs["flags"])
	}
	if got := strings.Count(buf.String(), "not supported by this project; dropped"); got != 2 {
		t.Errorf("unsupported warnings = %d, want 2:\n%s", got, buf.String())
	}
}

// An unsupported string value from any layer fails assembleInputs.
func TestAssembleInputs_RejectsUnsupportedValues(t *testing.T) {
	t.Parallel()
	_, _, err := assembleInputs(&CLIFlags{}, map[string]string{"INPUT_CONFIG_OUTPUT": "insights"})
	if err == nil || !strings.Contains(err.Error(), `input config_output (from workflow input): "insights" is not supported`) {
		t.Errorf("assembleInputs error = %v, want config_output unsupported", err)
	}
}

// A string outside its values fails the run, saying whether this
// project does not support it or it is unknown.
func TestRestrictValueInputs_UnknownString(t *testing.T) {
	t.Parallel()
	decl := map[string]metadata.Input{
		"mode": {Type: "string", Default: "a", Values: []metadata.Scalar{"a", "b"}, UnsupportedValues: []metadata.Scalar{"z"}},
	}
	for value, want := range map[string]string{
		"c": `input mode (from INPUTS JSON): "c" is not one of its values; use one of ["a" "b"]`,
		"Z": `input mode (from INPUTS JSON): "Z" is not supported by this project; use one of ["a" "b"]`,
	} {
		inputs := map[string]any{"mode": value}
		err := RestrictValueInputs(inputs, map[string]string{"mode": "inputs_json"}, decl, slog.New(slog.DiscardHandler))
		var configErr *ConfigError
		if !errors.As(err, &configErr) || configErr.Error() != want {
			t.Errorf("RestrictValueInputs(%q) = %v, want %q", value, err, want)
		}
		if inputs["mode"] != value {
			t.Errorf("mode = %#v, want %q left as given", inputs["mode"], value)
		}
	}
}

// output_action values outside its list, such as upstream's mixed
// forms, fail the run.
func TestAssembleInputs_RejectsUnknownStringValue(t *testing.T) {
	t.Parallel()
	_, _, err := assembleInputs(&CLIFlags{}, map[string]string{"INPUT_OUTPUT_ACTION": "markdown commit"})
	if err == nil || !strings.Contains(err.Error(), `input output_action (from workflow input): "markdown commit" is not one of its values`) ||
		!strings.HasSuffix(err.Error(), "; use commit with config_output: markdown") {
		t.Errorf("assembleInputs error = %v, want output_action rejected", err)
	}
}
