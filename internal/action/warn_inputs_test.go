package action

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// assembleInputs logs the metadata.yml warning of an input the workflow
// sets, and stays quiet for one holding its declared default.
func TestAssembleInputs_WarnsDeclaredInputs(t *testing.T) {
	var logBuf bytes.Buffer
	oldDefault := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(oldDefault) })

	env := map[string]string{
		"INPUT_PLUGIN_PEOPLE_THANKS":     "octocat",
		"INPUT_PLUGIN_PEOPLE_IDENTICONS": "no",
	}
	if _, _, err := assembleInputs(&CLIFlags{Plugins: map[string]string{}}, env); err != nil {
		t.Fatalf("assembleInputs: %v", err)
	}
	got := logBuf.String()
	if !strings.Contains(got, `msg="input plugin_people_thanks: not implemented"`) {
		t.Errorf("log = %q, want a warning for plugin_people_thanks", got)
	}
	if strings.Contains(got, "plugin_people_identicons") {
		t.Errorf("log = %q, want no warning for plugin_people_identicons at its default", got)
	}
}
