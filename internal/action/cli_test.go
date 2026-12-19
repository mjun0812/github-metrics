package action

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

func TestParseFlags_AllRecognized(t *testing.T) {
	t.Parallel()
	cf, err := ParseFlags([]string{
		"--user", "octocat",
		"--template", "classic",
		"--plugin", "plugin_languages=true",
		"--plugin", "plugin_languages_limit=5",
		"--output", "png",
		"--filename", "-",
		"--dryrun",
	})
	if err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}
	if cf.User != "octocat" || cf.Template != "classic" {
		t.Errorf("scalar flags: %+v", cf)
	}
	if cf.Output != "png" || cf.Filename != "-" || !cf.Dryrun {
		t.Errorf("output/filename/dryrun: %+v", cf)
	}
	if cf.Plugins["plugin_languages"] != "true" || cf.Plugins["plugin_languages_limit"] != "5" {
		t.Errorf("plugin map = %v", cf.Plugins)
	}
}

// TestParseFlags_UnpassedFlagsKeepInputs asserts only the flags on the
// command line override inputs: --template and --output, not passed,
// leave the template and format the other layers set.
func TestParseFlags_UnpassedFlagsKeepInputs(t *testing.T) {
	t.Parallel()
	inputs := map[string]any{"template": "repository", "config_output": "png"}
	parseFlags(t, "--user", "x").applyFlagsOver(inputs)
	want := map[string]any{"user": "x", "template": "repository", "config_output": "png"}
	if !maps.Equal(inputs, want) {
		t.Errorf("inputs = %v, want %v", inputs, want)
	}
}

// TestParseFlags_RepositoriesPrivate asserts private repositories are
// configured through --plugin repositories_private=<mode>; there is no
// dedicated flag.
func TestParseFlags_RepositoriesPrivate(t *testing.T) {
	t.Parallel()
	if _, err := ParseFlags([]string{"--skip-private-repo"}); err == nil {
		t.Error("ParseFlags(--skip-private-repo) succeeded, want an unknown flag error")
	}
	cf, err := ParseFlags([]string{"--user", "x", "--plugin", "repositories_private=exclude"})
	if err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}
	inputs, _, err := assembleInputs(cf, map[string]string{})
	if err != nil {
		t.Fatalf("assembleInputs: %v", err)
	}
	if inputs["repositories_private"] != "exclude" {
		t.Errorf("repositories_private = %v, want exclude", inputs["repositories_private"])
	}
}

func TestParseFlags_PluginMustBeKV(t *testing.T) {
	t.Parallel()
	_, err := ParseFlags([]string{"--plugin", "bogus"})
	if err == nil {
		t.Errorf("expected error for malformed --plugin")
	}
}

func TestLoadYAMLConfig_NestedFlattening(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(dir, "inputs.yaml")
	body := `user: octocat
template: classic
output: svg
plugins:
  languages: true
  languages_limit: 5
config:
  timezone: Asia/Tokyo
  padding: 5%
committer:
  message: hello
output_action: commit
`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	doc, err := LoadYAMLConfig(path)
	if err != nil {
		t.Fatalf("LoadYAMLConfig: %v", err)
	}
	want := map[string]any{
		"user":                   "octocat",
		"template":               "classic",
		"config_output":          "svg",
		"plugin_languages":       true,
		"plugin_languages_limit": 5,
		"config_timezone":        "Asia/Tokyo",
		"config_padding":         "5%",
		"committer_message":      "hello",
		"output_action":          "commit",
	}
	for k, v := range want {
		got, ok := doc[k]
		if !ok {
			t.Errorf("missing key %q", k)
			continue
		}
		if !equalAny(got, v) {
			t.Errorf("%s: got %v (%T), want %v (%T)", k, got, got, v, v)
		}
	}
}

func TestLoadYAMLConfig_NestedSectionMustBeMap(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "bad-section.yaml")
	if err := os.WriteFile(path, []byte("plugins: true\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := LoadYAMLConfig(path); err == nil {
		t.Errorf("expected nested section type error")
	}
}

func TestAssembleInputs_PriorityCLIBeatsConfig(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "c.yaml")
	if err := os.WriteFile(cfg, []byte("user: from-config\ntemplate: classic\n"), 0o600); err != nil {
		t.Fatalf("write: %v", err)
	}
	cf := parseFlags(t, "--config", cfg, "--user", "from-cli", "--template", "classic", "--output", "svg")
	inputs, _, err := assembleInputs(cf, map[string]string{})
	if err != nil {
		t.Fatalf("assembleInputs: %v", err)
	}
	if inputs["user"] != "from-cli" {
		t.Errorf("CLI flag must beat YAML config; got %v", inputs["user"])
	}
}

func TestAssembleInputs_PluginsMerged(t *testing.T) {
	t.Parallel()
	cf := parseFlags(t, "--user", "x", "--template", "classic", "--output", "svg", "--plugin", "plugin_languages=true", "--plugin", "plugin_languages_limit=5")
	inputs, _, _ := assembleInputs(cf, map[string]string{})
	if inputs["plugin_languages"] != "true" || inputs["plugin_languages_limit"] != "5" {
		t.Errorf("plugins not merged: %v", inputs)
	}
}

func TestAssembleInputs_RepoOwnerPrefixStripped(t *testing.T) {
	t.Parallel()
	cf := parseFlags(t, "--user", "octocat", "--template", "repository", "--repo", "octocat/hello-world", "--output", "svg")
	inputs, _, err := assembleInputs(cf, map[string]string{})
	if err != nil {
		t.Fatalf("assembleInputs: %v", err)
	}
	if inputs["repo"] != "hello-world" {
		t.Errorf("repo = %v, want hello-world", inputs["repo"])
	}
}

func TestAssembleInputs_ConfigErrorPropagates(t *testing.T) {
	t.Parallel()
	cf := parseFlags(t, "--config", filepath.Join(t.TempDir(), "missing.yaml"))
	if _, _, err := assembleInputs(cf, map[string]string{}); err == nil {
		t.Errorf("expected config load error")
	}
}

func TestResolveOutputWriter_Stdout(t *testing.T) {
	t.Parallel()
	w, closeFn, err := ResolveOutputWriter("-", "svg")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer func() { _ = closeFn() }()
	if w != os.Stdout {
		t.Errorf("expected os.Stdout for '-'")
	}
}

func TestResolveOutputWriter_FilePath_MkdirP(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	target := filepath.Join(dir, "sub", "nested", "out.svg")
	w, closeFn, err := ResolveOutputWriter(target, "svg")
	if err != nil {
		t.Fatalf("err: %v", err)
	}
	defer func() { _ = closeFn() }()
	if _, err := w.Write([]byte("hi")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := closeFn(); err != nil && !errors.Is(err, os.ErrClosed) {
		t.Errorf("close: %v", err)
	}
	if _, err := os.Stat(target); err != nil {
		t.Errorf("output file missing: %v", err)
	}
}

// equalAny is a forgiving equality for map values that may differ in
// integer width (yaml.v3 → int vs literal int).
func equalAny(got, want any) bool {
	switch av := got.(type) {
	case int:
		if bv, ok := want.(int); ok {
			return av == bv
		}
		if bv, ok := want.(int64); ok {
			return int64(av) == bv
		}
	case int64:
		if bv, ok := want.(int); ok {
			return av == int64(bv)
		}
	}
	return got == want
}

// TestApplyFlagsOver_ExplicitFalseBools verifies that an explicit
// `--flag=false` overrides a true value from the env / YAML layer
// instead of being recorded as true.
func TestApplyFlagsOver_ExplicitFalseBools(t *testing.T) {
	t.Parallel()
	cf, err := ParseFlags([]string{"--dryrun=false", "--combined=false"})
	if err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}
	inputs := map[string]any{"dryrun": true, "combined": true}
	cf.applyFlagsOver(inputs)
	for _, key := range []string{"dryrun", "combined"} {
		if pluginutil.ReadBoolDefault(inputs, key) {
			t.Errorf("%s = %v, want false from the explicit flag", key, inputs[key])
		}
	}

	cf, err = ParseFlags([]string{"--dryrun", "--combined"})
	if err != nil {
		t.Fatalf("ParseFlags: %v", err)
	}
	inputs = map[string]any{}
	cf.applyFlagsOver(inputs)
	for _, key := range []string{"dryrun", "combined"} {
		if !pluginutil.ReadBoolDefault(inputs, key) {
			t.Errorf("%s = %v, want true from the bare flag", key, inputs[key])
		}
	}
}

// parseFlags parses args as the metrics-cli command line, failing the
// test on a parse error.
func parseFlags(t *testing.T, args ...string) *CLIFlags {
	t.Helper()
	cf, err := ParseFlags(args)
	if err != nil {
		t.Fatalf("ParseFlags(%q): %v", args, err)
	}
	return cf
}
