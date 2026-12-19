package action

import (
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/metadata"
)

func TestCheckInputTypes(t *testing.T) {
	t.Parallel()
	decl := map[string]metadata.Input{
		"name":          {Type: "string"},
		"secret":        {Type: "token"},
		"flag":          {Type: "boolean"},
		"limit":         {Type: "number"},
		"retries_delay": {Type: "number"},
		"list":          {Type: "array", Format: metadata.Formats{"comma-separated"}},
		"lines":         {Type: "array", Format: metadata.Formats{"newline-separated", "comma-separated"}},
		"detail":        {Type: "array", Format: metadata.Formats{"comma-separated"}, Values: []metadata.Scalar{"count"}, DeprecatedValues: []metadata.Scalar{"true", "false"}},
		"doc":           {Type: "json"},
	}
	for _, tc := range []struct {
		name  string
		key   string
		value any
		want  string
	}{
		{"text for string", "name", "octocat", ""},
		{"number for string", "name", 12345, "want text, got number 12345"},
		{"boolean for token", "secret", true, "want text, got boolean true"},
		{"no value", "name", nil, "has no value"},
		{"boolean", "flag", false, ""},
		{"boolean text", "flag", "yes", ""},
		{"not a boolean", "flag", "maybe", `want a boolean such as yes or no, got text "maybe"`},
		{"number for boolean", "flag", 1, "want a boolean such as yes or no, got number 1"},
		{"number", "limit", 5, ""},
		{"number text", "limit", " 7.5 ", ""},
		{"not a number", "limit", "soon", `want a number, got text "soon"`},
		{"boolean for number", "limit", true, "want a number, got boolean true"},
		{"duration with unit", "retries_delay", "5m", ""},
		{"unit on a plain number", "limit", "5m", "want a number"},
		{"array text", "list", "a, b", ""},
		{"array list", "list", []any{"a", "b"}, ""},
		{"array string list", "list", []string{"a"}, ""},
		{"array item holding separator", "list", []any{"a, b"}, `item 1: "a, b" holds more than one item`},
		{"array item that is a number", "list", []any{"a", 2}, "item 2: want text, got number 2"},
		{"array boolean", "list", false, "want a list or text, got boolean false"},
		{"array mapping", "list", map[string]any{"a": 1}, "want a list or text, got a mapping"},
		{"newline array item holding comma", "lines", []any{"a,b"}, "holds more than one item"},
		{"array boolean among its values", "detail", true, ""},
		{"json mapping", "doc", map[string]any{"a": 1}, ""},
		{"json text", "doc", `{"a": 1}`, ""},
		{"json not json", "doc", "{a", `want JSON, got text "{a"`},
		{"undeclared", "other", 5, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := CheckInputTypes(map[string]any{tc.key: tc.value}, map[string]string{tc.key: "config"}, decl)
			if tc.want == "" {
				if err != nil {
					t.Errorf("CheckInputTypes = %v, want nil", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "input "+tc.key+" (from config file)") {
				t.Errorf("CheckInputTypes = %v, want one naming %s and %q", err, tc.key, tc.want)
			}
		})
	}
}

// Every mismatch is reported at once, each naming its layer.
func TestCheckInputTypes_ReportsEvery(t *testing.T) {
	t.Parallel()
	decl := map[string]metadata.Input{"a": {Type: "number"}, "b": {Type: "string"}}
	err := CheckInputTypes(map[string]any{"a": "x", "b": 1}, map[string]string{"a": "env", "b": "inputs_json"}, decl)
	if err == nil {
		t.Fatal("CheckInputTypes = nil, want two errors")
	}
	for _, want := range []string{"input a (from workflow input)", "input b (from INPUTS JSON)"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q lacks %q", err, want)
		}
	}
}

// A type mismatch from any layer fails assembleInputs.
func TestAssembleInputs_RejectsWrongTypes(t *testing.T) {
	t.Parallel()
	_, _, err := assembleInputs(&CLIFlags{}, map[string]string{"INPUTS": `{"user": 12345, "plugin_people_limit": "many"}`})
	if err == nil || !strings.Contains(err.Error(), "input user (from INPUTS JSON): want text") ||
		!strings.Contains(err.Error(), "input plugin_people_limit (from INPUTS JSON): want a number") {
		t.Errorf("assembleInputs error = %v, want both type errors", err)
	}
}

// An array input separated by commas refuses text holding a line
// break, such as a YAML block written one item to a line.
func TestCheckInputTypes_LineBreaks(t *testing.T) {
	t.Parallel()
	decl := map[string]metadata.Input{
		"skipped": {Type: "array", Format: metadata.Formats{"comma-separated"}},
		"flags":   {Type: "array", Format: metadata.Formats{"space-separated"}, Warning: "not implemented"},
	}
	for name, value := range map[string]any{
		"text":      "a\nb",
		"list item": []any{"a", "b\nc"},
	} {
		err := CheckInputTypes(map[string]any{"skipped": value}, map[string]string{}, decl)
		if err == nil || !strings.Contains(err.Error(), "holds a line break; separate items with commas") {
			t.Errorf("%s: CheckInputTypes = %v, want a line-break error", name, err)
		}
	}
	if err := CheckInputTypes(map[string]any{"skipped": "a, b\n", "flags": "--a\n--b"}, map[string]string{}, decl); err != nil {
		t.Errorf("CheckInputTypes = %v, want a trailing newline and a space-separated array accepted", err)
	}
}
