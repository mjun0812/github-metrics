package engine

import (
	"testing"

	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// TestMergeLogin asserts the engine's login fills a user input that is
// absent or blank, as the Actions runner sends an unset input, and that
// a user given explicitly is kept.
func TestMergeLogin(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		inputs map[string]any
		want   string
	}{
		{"nil inputs", nil, "octocat"},
		{"absent", map[string]any{}, "octocat"},
		{"blank", map[string]any{"user": ""}, "octocat"},
		{"whitespace", map[string]any{"user": "  "}, "octocat"},
		{"explicit", map[string]any{"user": "mona"}, "mona"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			merged := mergeLogin(tc.inputs, "octocat")
			if got := pluginutil.LoginFromInputs(merged); got != tc.want {
				t.Errorf("user = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestMergeLogin_DoesNotModifyInputs asserts the caller's map is left
// as it was.
func TestMergeLogin_DoesNotModifyInputs(t *testing.T) {
	t.Parallel()
	inputs := map[string]any{"user": ""}
	mergeLogin(inputs, "octocat")
	if inputs["user"] != "" {
		t.Errorf("inputs[user] = %q, want it unchanged", inputs["user"])
	}
}
