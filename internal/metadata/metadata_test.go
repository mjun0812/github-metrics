package metadata_test

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mjun0812/github-metrics/internal/metadata"
)

func ptr(f float64) *float64 { return &f }

func TestLoad(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		"plugins/a/metadata.yml": {Data: []byte(`
inputs:
  plugin_a_both:
    type: number
    default: 15
    min: 1
    max: 60
  plugin_a_min:
    type: number
    default: 0
    min: 0
    zero: disable
  plugin_a_flag:
    type: boolean
    default: no
  plugin_a_string:
    type: string
    min: 1
  plugin_a_list:
    type: array
    format: comma-separated
    default:
      - x
`)},
		"plugins/b/metadata.yml": {Data: []byte(`
inputs:
  plugin_b_max:
    type: number
    default: 2
    max: 7.5
    zero: none
`)},
	}
	got, err := metadata.Load(fsys, "plugins")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string]metadata.Input{
		"plugin_a_both":   {Plugin: "a", Type: "number", Default: "15", Min: ptr(1), Max: ptr(60)},
		"plugin_a_min":    {Plugin: "a", Type: "number", Default: "0", Min: ptr(0), Zero: "disable"},
		"plugin_a_flag":   {Plugin: "a", Type: "boolean", Default: "no"},
		"plugin_a_string": {Plugin: "a", Type: "string", Min: ptr(1)},
		"plugin_a_list":   {Plugin: "a", Type: "array", Format: metadata.Formats{"comma-separated"}},
		"plugin_b_max":    {Plugin: "b", Type: "number", Default: "2", Max: ptr(7.5), Zero: "none"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Load = %+v\nwant %+v", got, want)
	}
	for key, bounded := range map[string]bool{"plugin_a_both": true, "plugin_b_max": true, "plugin_a_flag": false, "plugin_a_string": false} {
		if got[key].Bounded() != bounded {
			t.Errorf("%s.Bounded() = %v, want %v", key, !bounded, bounded)
		}
	}
}

func TestLoad_DuplicateInput(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		"plugins/a/metadata.yml": {Data: []byte("inputs:\n  dup:\n    type: string\n")},
		"plugins/b/metadata.yml": {Data: []byte("inputs:\n  dup:\n    type: string\n")},
	}
	if _, err := metadata.Load(fsys, "plugins"); err == nil {
		t.Error("Load: want an error for an input declared twice")
	}
}

// TestLoad_InvalidInput checks the rules Load enforces on every input.
func TestLoad_InvalidInput(t *testing.T) {
	t.Parallel()
	for name, input := range map[string]string{
		"array without format":         "type: array\n    default: x",
		"array with unknown format":    "type: array\n    format: tab-separated",
		"number without default":       "type: number\n    zero: none",
		"number default not a number":  "type: number\n    default: five\n    min: 0\n    zero: none",
		"number default below min":     "type: number\n    default: 0\n    min: 1",
		"number default above max":     "type: number\n    default: 11\n    min: 0\n    max: 10\n    zero: none",
		"boolean without default":      "type: boolean",
		"boolean default not boolean":  "type: boolean\n    default: maybe",
		"empty string default":         "type: string\n    default: \"\"",
		"empty quoted default":         "type: array\n    format: comma-separated\n    default: ''",
		"unsupported also allowed":     "type: string\n    default: a\n    values: [a, b]\n    unsupported_values: [B]",
		"default unsupported":          "type: string\n    default: b\n    values: [a]\n    unsupported_values: [b]",
		"deprecated without values":    "type: array\n    format: comma-separated\n    deprecated_values: [a]",
		"unsupported on a boolean":     "type: boolean\n    default: no\n    unsupported_values: [x]",
		"newline-separated array":      "type: array\n    format: [newline-separated, comma-separated]",
		"space-separated array":        "type: array\n    format: space-separated",
		"unknown type":                 "type: booleean\n    default: no",
		"NaN default":                  "type: number\n    default: NaN\n    min: 0\n    max: 10\n    zero: none",
		"infinite default":             "type: number\n    default: .inf\n    min: 0\n    zero: none",
		"NaN max":                      "type: number\n    default: 1\n    min: 0\n    max: .nan\n    zero: none",
		"infinite min":                 "type: number\n    default: 1\n    min: -.inf\n    zero: none",
		"values on a number":           "type: number\n    default: 1\n    min: 1\n    values: [1, 2]",
		"string default not in values": "type: string\n    default: c\n    values: [a, b]",
		"array default not in values":  "type: array\n    format: comma-separated\n    default: a, c\n    values: [a, b]",
		"number without zero":          "type: number\n    default: 1",
		"min 0 without zero":           "type: number\n    default: 1\n    min: 0",
		"min 1 with zero":              "type: number\n    default: 1\n    min: 1\n    zero: none",
		"zero max without max":         "type: number\n    default: 1\n    min: 0\n    zero: max",
		"zero see description":         "type: number\n    default: 1\n    min: 0\n    zero: see description",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			fsys := fstest.MapFS{
				"plugins/a/metadata.yml": {Data: []byte("inputs:\n  plugin_a_x:\n    " + input + "\n")},
			}
			_, err := metadata.Load(fsys, "plugins")
			if err == nil || !strings.Contains(err.Error(), "input plugin_a_x") {
				t.Errorf("Load error = %v, want one naming input plugin_a_x", err)
			}
		})
	}
}

// TestLoad_RestrictedStringWithoutDefault checks a string input may
// declare values and no default.
func TestLoad_RestrictedStringWithoutDefault(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		"plugins/a/metadata.yml": {Data: []byte("inputs:\n  plugin_a_x:\n    type: string\n    default: null\n    values: [a, b]\n")},
	}
	if _, err := metadata.Load(fsys, "plugins"); err != nil {
		t.Errorf("Load: %v", err)
	}
}

// TestLoad_Anchors checks Load refuses a merge key, which would let an
// input inherit a default the text checks cannot see.
func TestLoad_Anchors(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{
		"plugins/a/metadata.yml": {Data: []byte("inputs:\n  plugin_a_x: &base\n    type: string\n    default: \"\"\n  plugin_a_y:\n    <<: *base\n")},
	}
	if _, err := metadata.Load(fsys, "plugins"); err == nil || !strings.Contains(err.Error(), "anchor, alias or merge key") {
		t.Errorf("Load error = %v, want an anchor error", err)
	}
}

// TestParse_UnknownZero checks a zero outside the Zero values fails to
// parse, naming its line.
func TestParse_UnknownZero(t *testing.T) {
	t.Parallel()
	_, err := metadata.Parse([]byte("inputs:\n  plugin_a_x:\n    type: number\n    default: 1\n    zero: off\n"), false)
	if err == nil || !strings.Contains(err.Error(), `line 5: zero: unknown value "off"`) {
		t.Errorf("Parse error = %v, want the unknown zero on line 5", err)
	}
}

// The embedded metadata loads, with its declared values.
func TestInputs_Embedded(t *testing.T) {
	t.Parallel()
	inputs := metadata.Inputs()
	for key, want := range map[string]metadata.Input{
		"plugin_languages_analysis_timeout":              {Plugin: "languages", Type: "number", Default: "15", Min: ptr(1), Max: ptr(60)},
		"plugin_languages_analysis_timeout_repositories": {Plugin: "languages", Type: "number", Default: "7.5", Min: ptr(0), Max: ptr(15), Zero: "disable"},
		"plugin_people_size":                             {Plugin: "people", Type: "number", Default: "28", Min: ptr(8), Max: ptr(64)},
		"retries":                                        {Plugin: "core", Type: "number", Default: "3", Min: ptr(1), Max: ptr(10)},
		"plugin_repositories_order": {
			Plugin: "repositories", Type: "array", Default: "featured, pinned, starred, random",
			Format: metadata.Formats{"comma-separated"},
			Values: []metadata.Scalar{"featured", "pinned", "starred", "random"},
		},
		"chrome_header": {Plugin: "chrome", Type: "boolean", Default: "no"},
	} {
		got := inputs[key]
		got.Description = ""
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s = %+v, want %+v", key, got, want)
		}
	}
}

func TestParse(t *testing.T) {
	t.Parallel()
	raw := []byte(`
name: Demo
category: core
description: |
  Demo plugin
inputs:
  plugin_demo_z:
    description: last alphabetically
    type: boolean
    default: false
    required: true
  plugin_demo_a:
    type: array
    default:
      - x
`)
	plugin, err := metadata.Parse(raw, false)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if plugin.Name != "Demo" || plugin.Description != "Demo plugin\n" {
		t.Errorf("Name/Description = %q/%q", plugin.Name, plugin.Description)
	}
	if want := []string{"plugin_demo_z", "plugin_demo_a"}; !reflect.DeepEqual(plugin.InputOrder, want) {
		t.Errorf("InputOrder = %v, want %v", plugin.InputOrder, want)
	}
	z := plugin.Inputs["plugin_demo_z"]
	if z.Default != "false" || !z.Required || z.Description != "last alphabetically" {
		t.Errorf("plugin_demo_z = %+v", z)
	}
	if a := plugin.Inputs["plugin_demo_a"]; a.Default != "" {
		t.Errorf("list default = %q, want empty", a.Default)
	}
	// category is not read, so strict decoding rejects it.
	if _, err := metadata.Parse(raw, true); err == nil {
		t.Error("Parse strict: want an error for an unread key")
	}
	if _, err := metadata.Parse([]byte("inputs:\n  x:\n    descripton: typo\n"), true); err == nil {
		t.Error("Parse strict: want an error for a misspelled input key")
	}
	if _, err := metadata.Parse([]byte("# only a comment\n"), true); !errors.Is(err, io.EOF) {
		t.Errorf("Parse of an empty document: err = %v, want io.EOF", err)
	}
}

// ActionDefault gives the placeholder for an input whose default
// depends on context and the declared default for any other.
func TestActionDefault(t *testing.T) {
	t.Parallel()
	in := metadata.Input{Default: "followers, following"}
	if got := metadata.ActionDefault("plugin_people_types", in); got != metadata.DefaultPlaceholder {
		t.Errorf("plugin_people_types = %q, want %q", got, metadata.DefaultPlaceholder)
	}
	if got := metadata.ActionDefault("plugin_people_limit", metadata.Input{Default: "24"}); got != "24" {
		t.Errorf("plugin_people_limit = %q, want the declared %q", got, "24")
	}
}

// An input this project does not act on carries warning: not implemented;
// one it implements carries none.
func TestInputs_Warning(t *testing.T) {
	t.Parallel()
	inputs := metadata.Inputs()
	if got := inputs["plugin_people_thanks"].Warning; got != "not implemented" {
		t.Errorf("plugin_people_thanks warning = %q, want %q", got, "not implemented")
	}
	if got := inputs["plugin_people_limit"].Warning; got != "" {
		t.Errorf("plugin_people_limit warning = %q, want none", got)
	}
}

// WarnInputs warns about a set input whose declaration has a warning,
// and stays quiet for one holding its default or without a warning.
func TestWarnInputs(t *testing.T) {
	t.Parallel()
	decl := map[string]metadata.Input{
		"plugin_x_todo":  {Warning: "not implemented", Default: "no"},
		"plugin_x_other": {Warning: "not implemented"},
		"plugin_x_done":  {Default: "no"},
	}
	var buf bytes.Buffer
	inputs := map[string]any{"plugin_x_todo": "yes", "plugin_x_done": "yes", "unknown": 1}
	metadata.WarnInputs(inputs, decl, slog.New(slog.NewTextHandler(&buf, nil)))
	if got := buf.String(); strings.Count(got, "level=WARN") != 1 || !strings.Contains(got, `msg="input plugin_x_todo: not implemented"`) {
		t.Errorf("log = %q, want one warning for plugin_x_todo", got)
	}
	buf.Reset()
	metadata.WarnInputs(map[string]any{"plugin_x_todo": "no"}, decl, slog.New(slog.NewTextHandler(&buf, nil)))
	if buf.Len() != 0 {
		t.Errorf("an input holding its default warned: %q", buf.String())
	}
}

// WarnInputs warns about a dropped input set to a value, and stays
// quiet for one holding its upstream default.
func TestWarnInputs_Dropped(t *testing.T) {
	t.Parallel()
	cases := []struct {
		key   string
		value any
		warn  bool
	}{
		{key: "plugin_stargazers_worldmap_token", value: "AIza-example", warn: true},
		{key: "plugin_stargazers_worldmap_token", value: "", warn: false},
		{key: "plugin_stargazers_worldmap_sample", value: "200", warn: true},
		{key: "plugin_stargazers_worldmap_sample", value: 200, warn: true},
		{key: "plugin_stargazers_worldmap_sample", value: "0", warn: false},
		{key: "plugin_stargazers_worldmap_sample", value: 0, warn: false},
		{key: "config_presets", value: "@lunar-red", warn: true},
		{key: "config_presets", value: []any{}, warn: false},
	}
	for _, tc := range cases {
		var buf bytes.Buffer
		metadata.WarnInputs(map[string]any{tc.key: tc.value}, metadata.Inputs(), slog.New(slog.NewTextHandler(&buf, nil)))
		got := buf.String()
		if !tc.warn {
			if got != "" {
				t.Errorf("%s=%#v warned: %q", tc.key, tc.value, got)
			}
			continue
		}
		if strings.Count(got, "level=WARN") != 1 || !strings.Contains(got, "input "+tc.key+" was removed: ") {
			t.Errorf("%s=%#v: log = %q, want one removal warning", tc.key, tc.value, got)
		}
	}
}

// Every dropped input is absent from the embedded metadata, so the
// removal warning is the only one it can get.
func TestDroppedInputs_NotDeclared(t *testing.T) {
	t.Parallel()
	inputs := metadata.Inputs()
	for key := range metadata.DroppedInputs {
		if _, ok := inputs[key]; ok {
			t.Errorf("dropped input %s is still declared in metadata.yml", key)
		}
	}
}

// A boolean input is compared with its default by meaning.
func TestWarnInputs_Boolean(t *testing.T) {
	t.Parallel()
	decl := map[string]metadata.Input{"plugin_x_todo": {Warning: "not implemented", Type: "boolean", Default: "no"}}
	for _, value := range []any{false, "false", "off", 0} {
		var buf bytes.Buffer
		metadata.WarnInputs(map[string]any{"plugin_x_todo": value}, decl, slog.New(slog.NewTextHandler(&buf, nil)))
		if buf.Len() != 0 {
			t.Errorf("%#v warned against default no: %q", value, buf.String())
		}
	}
	for _, value := range []any{true, "true", "on"} {
		var buf bytes.Buffer
		metadata.WarnInputs(map[string]any{"plugin_x_todo": value}, decl, slog.New(slog.NewTextHandler(&buf, nil)))
		if !strings.Contains(buf.String(), "level=WARN") {
			t.Errorf("%#v did not warn against default no", value)
		}
	}
}

// TestWarnInputs_GitHubTokenDefault asserts an input defaulting to
// ${{ github.token }} is not warned about: the runner sends the resolved
// token whether or not the workflow set the input.
func TestWarnInputs_GitHubTokenDefault(t *testing.T) {
	t.Parallel()
	decl := map[string]metadata.Input{"committer_token": {Warning: "not implemented", Type: "token", Default: "${{ github.token }}"}}
	var buf bytes.Buffer
	metadata.WarnInputs(map[string]any{"committer_token": "ghs_resolved"}, decl, slog.New(slog.NewTextHandler(&buf, nil)))
	if buf.Len() != 0 {
		t.Errorf("warned about the runner-resolved token: %q", buf.String())
	}
}

// An empty list holds an empty default; a non-empty one does not.
func TestWarnInputs_EmptyList(t *testing.T) {
	t.Parallel()
	decl := map[string]metadata.Input{"clean_workflows": {Warning: "not implemented", Type: "array"}}
	var buf bytes.Buffer
	metadata.WarnInputs(map[string]any{"clean_workflows": []any{}}, decl, slog.New(slog.NewTextHandler(&buf, nil)))
	if buf.Len() != 0 {
		t.Errorf("an empty list warned against the empty default: %q", buf.String())
	}
	metadata.WarnInputs(map[string]any{"clean_workflows": []any{"success"}}, decl, slog.New(slog.NewTextHandler(&buf, nil)))
	if !strings.Contains(buf.String(), "level=WARN") {
		t.Errorf("a non-empty list did not warn")
	}
}

func TestSameValue(t *testing.T) {
	t.Parallel()
	boolean := metadata.Input{Type: "boolean"}
	array := metadata.Input{Type: "array", Format: metadata.Formats{"comma-separated"}}
	unformatted := metadata.Input{Type: "array"}
	lines := metadata.Input{Type: "array", Format: metadata.Formats{"newline-separated", "comma-separated"}}
	spaces := metadata.Input{Type: "array", Format: metadata.Formats{"space-separated"}}
	text := metadata.Input{Type: "string"}
	for _, tc := range []struct {
		name        string
		in          metadata.Input
		left, right any
		want        bool
	}{
		{"boolean spellings", boolean, "yes", true, true},
		{"boolean differs", boolean, "no", "on", false},
		{"comma spacing", array, "a, b ,c", "a,b,c", true},
		{"space inside an item", array, "Jupyter Notebook", "Jupyter,Notebook", false},
		{"sequence matches text", array, []any{"Jupyter Notebook", "Go"}, "Jupyter Notebook, Go", true},
		{"comma inside a sequence item", array, []any{"Jupyter,Notebook"}, "Jupyter,Notebook", false},
		{"no format splits on commas", unformatted, "a b", "a,b", false},
		{"newline or comma", lines, "a\nb, c", "a,b,c", true},
		{"space-separated", spaces, "a  b", "a b", true},
		{"space-separated keeps commas", spaces, "a,b", "a b", false},
		{"array order", array, "b,a", "a,b", false},
		{"number text", text, 7, "7", true},
		{"text differs", text, "UTC", "Asia/Tokyo", false},
	} {
		if got := metadata.SameValue(tc.in, tc.left, tc.right); got != tc.want {
			t.Errorf("%s: SameValue(%#v, %#v) = %v, want %v", tc.name, tc.left, tc.right, got, tc.want)
		}
	}
}

// Format reads both forms metadata.yml writes it in.
func TestInputs_Format(t *testing.T) {
	t.Parallel()
	inputs := metadata.Inputs()
	for key, want := range map[string][]string{
		"plugin_languages_ignored": {"comma-separated"},
		"plugin_languages_skipped": {"comma-separated"},
		"debug_flags":              {"space-separated"},
		"config_timezone":          nil,
	} {
		if got := []string(inputs[key].Format); !slices.Equal(got, want) {
			t.Errorf("%s format = %v, want %v", key, got, want)
		}
	}
}

// TestInput_Items checks an array value splits by the input's format.
func TestInput_Items(t *testing.T) {
	t.Parallel()
	comma := metadata.Input{Type: "array", Format: metadata.Formats{"comma-separated"}}
	space := metadata.Input{Type: "array", Format: metadata.Formats{"space-separated"}}
	skipped := metadata.Input{Type: "array", Format: metadata.Formats{"newline-separated", "comma-separated"}}
	for name, tc := range map[string]struct {
		in    metadata.Input
		value any
		want  []string
	}{
		"nil":               {comma, nil, nil},
		"comma text":        {comma, " a, ,b ", []string{"a", "b"}},
		"comma keeps space": {comma, "a b, c", []string{"a b", "c"}},
		"space text":        {space, "--a  --b", []string{"--a", "--b"}},
		"newline and comma": {skipped, "a\nb, c", []string{"a", "b", "c"}},
		"string list":       {comma, []string{" a ", "", "b"}, []string{"a", "b"}},
		"any list":          {comma, []any{"a", 1}, []string{"a", "1"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if got := tc.in.Items(tc.value); !slices.Equal(got, tc.want) {
				t.Errorf("Items(%#v) = %q, want %q", tc.value, got, tc.want)
			}
		})
	}
}

// TestInput_Allows checks values match ignoring case, giving the
// declared spelling, and that an input without values allows anything.
func TestInput_Allows(t *testing.T) {
	t.Parallel()
	in := metadata.Input{Values: []metadata.Scalar{"Commit", "issue"}}
	if got, ok := in.Allows("COMMIT"); !ok || got != "Commit" {
		t.Errorf("Allows(COMMIT) = %q, %v, want Commit, true", got, ok)
	}
	if _, ok := in.Allows("push"); ok {
		t.Error("Allows(push) = true, want false")
	}
	if got, ok := (metadata.Input{}).Allows("x"); !ok || got != "x" {
		t.Errorf("Allows without values = %q, %v, want x, true", got, ok)
	}
}

// TestParse_NullDefault checks a null default reads as no default, and
// that Parse records an empty-string default, which Load refuses, so
// upstream's metadata still parses.
func TestParse_NullDefault(t *testing.T) {
	t.Parallel()
	plugin, err := metadata.Parse([]byte("inputs:\n  plugin_a_x:\n    type: string\n    default: null\n  plugin_a_y:\n    type: string\n    default: ~\n  plugin_a_z:\n    type: string\n    default: \"\"\n"), false)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	for _, key := range []string{"plugin_a_x", "plugin_a_y", "plugin_a_z"} {
		if got := plugin.Inputs[key].Default; got != "" {
			t.Errorf("%s default = %q, want none", key, got)
		}
	}
	if !slices.Equal(plugin.EmptyDefaults, []string{"plugin_a_z"}) {
		t.Errorf("EmptyDefaults = %q, want [plugin_a_z]", plugin.EmptyDefaults)
	}
}

// TestInput_Unsupported checks unsupported values restrict an input
// without being allowed, matching ignoring case.
func TestInput_Unsupported(t *testing.T) {
	t.Parallel()
	in := metadata.Input{UnsupportedValues: []metadata.Scalar{"--x"}}
	if !in.Restricted() {
		t.Error("Restricted() = false, want true with only unsupported values")
	}
	if _, ok := in.Allows("--X"); ok {
		t.Error("Allows(--X) = true, want false")
	}
	if !in.Unsupported("--X") || in.Unsupported("--y") {
		t.Error("Unsupported mismatched")
	}
}
