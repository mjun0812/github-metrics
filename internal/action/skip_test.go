package action

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestShouldSkip(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name, body string
		want       bool
	}{
		{"marker", `{"head_commit":{"message":"chore: tweak [Skip GitHub Action]"}}`, true},
		{"generated", `{"head_commit":{"message":"Auto-generated metrics for run #42"}}`, true},
		{"ordinary", `{"head_commit":{"message":"fix(api): handle EOF"}}`, false},
		{"malformed", "not-json", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			skip, reason := shouldSkip(writeEvent(t, tc.body))
			if skip != tc.want {
				t.Errorf("skip = %v, want %v", skip, tc.want)
			}
			if tc.name == "marker" && !strings.Contains(string(reason), "[Skip GitHub Action]") {
				t.Errorf("missing marker in reason %q", reason)
			}
		})
	}
}

func writeEvent(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "event.json")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
