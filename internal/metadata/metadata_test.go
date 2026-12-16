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
    default:
      - x
`)},
		"plugins/b/metadata.yml": {Data: []byte(`
inputs:
  plugin_b_max:
    type: number
    max: 7.5
`)},
	}
	got, err := metadata.Load(fsys, "plugins")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	want := map[string]metadata.Input{
		"plugin_a_both":   {Plugin: "a", Type: "number", Default: "15", Min: ptr(1), Max: ptr(60)},
		"plugin_a_min":    {Plugin: "a", Type: "number", Min: ptr(0), Zero: "disable"},
		"plugin_a_flag":   {Plugin: "a", Type: "boolean", Default: "no"},
		"plugin_a_string": {Plugin: "a", Type: "string", Min: ptr(1)},
		"plugin_a_list":   {Plugin: "a", Type: "array"},
		"plugin_b_max":    {Plugin: "b", Type: "number", Max: ptr(7.5)},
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

// The embedded metadata loads, with upstream's values.
func TestInputs_Embedded(t *testing.T) {
	t.Parallel()
	inputs := metadata.Inputs()
	for key, want := range map[string]metadata.Input{
		"plugin_languages_analysis_timeout":              {Plugin: "languages", Type: "number", Default: "15", Min: ptr(1), Max: ptr(60)},
		"plugin_languages_analysis_timeout_repositories": {Plugin: "languages", Type: "number", Default: "7.5", Min: ptr(0), Max: ptr(15), Zero: "disable"},
		"plugin_people_size":                             {Plugin: "people", Type: "number", Default: "28", Min: ptr(8), Max: ptr(64)},
		"retries":                                        {Plugin: "core", Type: "number", Default: "3", Min: ptr(1), Max: ptr(10)},
		"chrome_header":                                  {Plugin: "chrome", Type: "boolean", Default: "no"},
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
		"plugin_languages_skipped": {"newline-separated", "comma-separated"},
		"debug_flags":              {"space-separated"},
		"config_timezone":          nil,
	} {
		if got := []string(inputs[key].Format); !slices.Equal(got, want) {
			t.Errorf("%s format = %v, want %v", key, got, want)
		}
	}
}
