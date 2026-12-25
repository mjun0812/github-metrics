package action

import (
	"bytes"
	"context"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/metadata"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/repositories"
	"github.com/mjun0812/github-metrics/internal/templates/chrome"
)

func TestParseInputs_FromInputUpper(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		"INPUT_USER":                   "octocat",
		"INPUTS":                       "",
		"INPUT_PLUGIN_LANGUAGES_LIMIT": "5",
		"INPUT_TEMPLATE":               "classic",
		"INPUT_TOKEN":                  "ghp_redacted",
		"UNRELATED":                    "ignored",
	}
	got, err := ParseInputs(env)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"user":                   "octocat",
		"plugin_languages_limit": "5",
		"template":               "classic",
		"token":                  "ghp_redacted",
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("got[%q] = %v, want %v", k, got[k], v)
		}
	}
	if _, ok := got["unrelated"]; ok {
		t.Errorf("non-INPUT_ key leaked into output: %v", got)
	}
}

func TestParseInputs_InputsJSON_OverridesInputUpper(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		"INPUT_USER":  "old-value",
		"INPUT_TOKEN": "ghp_via_upper",
		"INPUTS":      `{"user":"new-value","template":"classic"}`,
	}
	got, err := ParseInputs(env)
	if err != nil {
		t.Fatal(err)
	}
	if got["user"] != "new-value" {
		t.Errorf("INPUTS JSON should override INPUT_USER; got %v", got["user"])
	}
	if got["template"] != "classic" {
		t.Errorf("INPUTS JSON template missing; got %v", got["template"])
	}
	if got["token"] != "ghp_via_upper" {
		t.Errorf("INPUT_TOKEN should survive when not in INPUTS; got %v", got["token"])
	}
}

func TestParseInputs_MalformedJSON_Errors(t *testing.T) {
	t.Parallel()
	env := map[string]string{"INPUTS": "not-json"}
	if _, err := ParseInputs(env); err == nil {
		t.Errorf("expected error for malformed INPUTS JSON")
	}
}

func TestWildcardFilename(t *testing.T) {
	t.Parallel()
	cases := []struct {
		template, format, want string
		wantErr                bool
	}{
		{"github-metrics.*", "svg", "github-metrics.svg", false},
		{"github-metrics.*", "png", "github-metrics.png", false},
		{"github-metrics.*", "jpeg", "github-metrics.jpeg", false},
		{"github-metrics.*", "jpg", "github-metrics.jpeg", false}, // jpg → jpeg
		{"github-metrics.*", "json", "github-metrics.json", false},
		{"github-metrics.*", "yaml", "github-metrics.yaml", false},
		{"github-metrics.*", "", "github-metrics.svg", false}, // empty → svg
		{"custom.svg", "json", "custom.svg", false},           // no wildcard, pass-through
		{"a.*.b.*.c", "svg", "", true},                        // multiple wildcards → error
	}
	for _, tc := range cases {
		t.Run(tc.template+"_"+tc.format, func(t *testing.T) {
			got, err := WildcardFilename(tc.template, tc.format)
			if tc.wantErr {
				if err == nil {
					t.Errorf("expected error")
				}
				return
			}
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// The runner sets INPUT_<UPPER> for every base and chrome input with
// its action.yml default. Those are dropped so plugin_base keeps
// working as the master switch while no chrome_* input is set; values
// other than the default, and the INPUTS layer, are kept.
func TestParseInputs_DropsRunnerDefaults(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		"INPUT_PLUGIN_BASE":         "yes",
		"INPUT_CHROME_HEADER":       "no",
		"INPUT_CHROME_ACTIVITY":     "no",
		"INPUT_CHROME_COMMUNITY":    "no",
		"INPUT_CHROME_REPOSITORIES": "no",
		"INPUT_CHROME_METADATA":     "no",
		"INPUT_CHROME_INTRODUCTION": "no",
		"INPUT_USER":                "octocat",
	}
	got, err := ParseInputs(env)
	if err != nil {
		t.Fatal(err)
	}
	if chrome.AnyChromeInputPresent(got) {
		t.Errorf("chrome_* defaults kept: %v", got)
	}
	if got["plugin_base"] != "yes" || got["user"] != "octocat" {
		t.Errorf("plugin_base/user = %#v/%#v, want yes/octocat", got["plugin_base"], got["user"])
	}

	env["INPUT_CHROME_ACTIVITY"] = "yes"
	env["INPUTS"] = `{"chrome_metadata": "no"}`
	got, err = ParseInputs(env)
	if err != nil {
		t.Fatal(err)
	}
	if got["chrome_activity"] != "yes" || got["chrome_metadata"] != "no" {
		t.Errorf("chrome_activity/chrome_metadata = %#v/%#v, want yes/no", got["chrome_activity"], got["chrome_metadata"])
	}
	if _, ok := got["chrome_header"]; ok {
		t.Error("chrome_header default kept")
	}
}

// The dropped defaults must be the ones the runner sends: action.yml's.
func TestRunnerDefaults_MatchActionYML(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../action.yml")
	if err != nil {
		t.Fatal(err)
	}
	var action struct {
		Inputs map[string]struct {
			Default *string `yaml:"default"`
		} `yaml:"inputs"`
	}
	if err = yaml.Unmarshal(raw, &action); err != nil {
		t.Fatal(err)
	}
	defaults := runnerDefaults()
	if len(defaults) != 9 {
		t.Errorf("got %d runner defaults, want plugin_base, base_indepth, repositories_forks and the six chrome_* inputs: %v", len(defaults), defaults)
	}
	for key, def := range defaults {
		in, ok := action.Inputs[key]
		if !ok || in.Default == nil || *in.Default != def {
			t.Errorf("%s: metadata default %q, action.yml %+v", key, def, in.Default)
		}
	}
}

// assembleInputs fills in exactly the defaults action.yml gives the
// runner, so a CLI run sees what an Actions run sees, except for the
// base and chrome inputs, which stay unset.
func TestInputDefaults_MatchActionYML(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile("../../action.yml")
	if err != nil {
		t.Fatal(err)
	}
	var action struct {
		Inputs map[string]struct {
			Default string `yaml:"default"`
		} `yaml:"inputs"`
	}
	if err = yaml.Unmarshal(raw, &action); err != nil {
		t.Fatal(err)
	}
	presence := runnerDefaults()
	want := map[string]string{}
	for key, in := range action.Inputs {
		if _, skip := presence[key]; !skip && in.Default != "" && in.Default != metadata.DefaultPlaceholder {
			want[key] = oneLine(in.Default)
		}
	}
	filled := inputDefaults()
	// action.yml puts a multi-line default (a JSON object) on one line.
	got := map[string]string{}
	for k, v := range filled {
		got[k] = oneLine(v)
	}
	if !maps.Equal(got, want) {
		for k := range want {
			if got[k] != want[k] {
				t.Errorf("%s: filled %q, action.yml %q", k, got[k], want[k])
			}
		}
		for k := range got {
			if _, ok := want[k]; !ok {
				t.Errorf("%s: filled %q, not an action.yml default", k, got[k])
			}
		}
	}
}

func TestAssembleInputs_FillsDefaults(t *testing.T) {
	t.Parallel()
	cf := parseFlags(t, "--plugin", "plugin_people_limit=5")
	inputs, sources, err := assembleInputs(cf, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	if inputs["plugin_people_size"] != "28" || sources["plugin_people_size"] != "default" {
		t.Errorf("plugin_people_size = %#v from %q, want \"28\" from default", inputs["plugin_people_size"], sources["plugin_people_size"])
	}
	if inputs["plugin_people_limit"] != "5" {
		t.Errorf("plugin_people_limit = %#v, want the flag's \"5\"", inputs["plugin_people_limit"])
	}
	for _, key := range []string{"plugin_base", "chrome_header"} {
		if _, ok := inputs[key]; ok {
			t.Errorf("%s filled in; base and chrome inputs must stay unset", key)
		}
	}
}

// With the inputs a CLI run assembles, plugin_repositories_order holds
// its section-order default, and the automatically listed featured
// repositories still come out most-starred first.
func TestAssembleInputs_RepositoriesFeaturedByStars(t *testing.T) {
	t.Parallel()
	cf := parseFlags(t, "--user", "octocat", "--no-env", "--plugin", "plugin_repositories=yes")
	inputs, _, err := assembleInputs(cf, map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	data := plugins.NewData()
	data.Computed.RepositoryList = []plugins.Repository{
		{NameWithOwner: "octocat/alpha", Stars: 100},
		{NameWithOwner: "octocat/beta", Stars: 80},
		{NameWithOwner: "octocat/gamma", Stars: 200},
	}
	out, err := repositories.Plugin.Run(context.Background(), &plugins.PluginContext{Inputs: inputs, Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now})
	if err != nil {
		t.Fatal(err)
	}
	featured := out.(*repositories.Result).Featured
	names := make([]string, 0, len(featured))
	for _, repo := range featured {
		names = append(names, repo.NameWithOwner)
	}
	if want := []string{"octocat/gamma", "octocat/alpha", "octocat/beta"}; !slices.Equal(names, want) {
		t.Errorf("featured = %v with plugin_repositories_order %#v, want %v", names, inputs["plugin_repositories_order"], want)
	}
}

// An input whose action.yml default is the placeholder stays unset,
// whether the runner sends the placeholder or a CLI run leaves it out,
// so the plugin picks the default for its context.
func TestAssembleInputs_PlaceholderStaysUnset(t *testing.T) {
	t.Parallel()
	for name, env := range map[string]map[string]string{
		"runner": {"INPUT_PLUGIN_PEOPLE_TYPES": metadata.DefaultPlaceholder},
		"cli":    {},
	} {
		inputs, _, err := assembleInputs(parseFlags(t), env)
		if err != nil {
			t.Fatal(err)
		}
		if v, ok := inputs["plugin_people_types"]; ok {
			t.Errorf("%s: plugin_people_types = %#v, want unset", name, v)
		}
	}
	inputs, _, err := assembleInputs(parseFlags(t), map[string]string{"INPUT_PLUGIN_PEOPLE_TYPES": "followers, following"})
	if err != nil {
		t.Fatal(err)
	}
	if inputs["plugin_people_types"] != "followers, following" {
		t.Errorf("plugin_people_types = %#v, want the value the workflow set", inputs["plugin_people_types"])
	}
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// The `config` input loads the same YAML file as --config: its values
// beat the other env inputs, CLI flags beat it, and --config replaces it.
func TestAssembleInputs_ConfigInput(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	inputFile := filepath.Join(dir, "input.yaml")
	flagFile := filepath.Join(dir, "flag.yaml")
	if err := os.WriteFile(inputFile, []byte("config:\n  timezone: Asia/Tokyo\nplugins:\n  people_limit: 7\n  stars_limit: 3\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(flagFile, []byte("config:\n  timezone: Europe/Paris\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"GITHUB_WORKSPACE":      dir,
		"INPUT_CONFIG":          "input.yaml",
		"INPUT_CONFIG_TIMEZONE": "UTC",
	}

	inputs, sources, err := assembleInputs(parseFlags(t, "--plugin", "plugin_stars_limit=9"), env)
	if err != nil {
		t.Fatal(err)
	}
	if inputs["config_timezone"] != "Asia/Tokyo" || sources["config_timezone"] != "config" {
		t.Errorf("config_timezone = %#v from %q, want \"Asia/Tokyo\" from config", inputs["config_timezone"], sources["config_timezone"])
	}
	if inputs["plugin_people_limit"] != 7 {
		t.Errorf("plugin_people_limit = %#v, want 7 from the file", inputs["plugin_people_limit"])
	}
	if inputs["plugin_stars_limit"] != "9" {
		t.Errorf("plugin_stars_limit = %#v, want the flag's \"9\"", inputs["plugin_stars_limit"])
	}

	inputs, _, err = assembleInputs(parseFlags(t, "--config", flagFile), env)
	if err != nil {
		t.Fatal(err)
	}
	if inputs["config_timezone"] != "Europe/Paris" {
		t.Errorf("config_timezone = %#v, want \"Europe/Paris\" from --config", inputs["config_timezone"])
	}
	if inputs["plugin_people_limit"] == 7 {
		t.Error("plugin_people_limit came from the config input's file, which --config replaces")
	}

	env["INPUT_CONFIG"] = "missing.yaml"
	if _, _, err := assembleInputs(parseFlags(t), env); err == nil {
		t.Error("missing config input file: want an error")
	}
}

// warnConfigConflicts warns, without the values, about an input the
// workflow set to something other than its default and the config file
// sets differently; a runner default, an equal value and a value only
// one side sets stay quiet, and an INPUTS JSON key always counts.
func TestWarnConfigConflicts(t *testing.T) {
	t.Parallel()
	fileInputs := map[string]any{
		"config_timezone":     "Asia/Tokyo",    // workflow set UTC: warns
		"plugin_people_limit": 7,               // workflow set "7": same value
		"plugin_people_size":  40,              // env holds the default 28: runner's
		"plugin_stars":        true,            // workflow set "yes": same value
		"plugin_topics_limit": 4,               // only the file sets it
		"config_order":        "a, b",          // INPUTS JSON sets "a,b": same items
		"user":                "from-the-file", // INPUTS JSON sets it: warns
		"committer_message":   "file-secret",   // workflow set it: warns, values hidden
	}
	inputs := map[string]any{
		"config_timezone":     "UTC",
		"plugin_people_limit": "7",
		"plugin_people_size":  "28",
		"plugin_stars":        "yes",
		"config_order":        []any{"a", "b"},
		"user":                "octocat",
		"committer_message":   "env-secret",
	}
	sources := map[string]string{
		"config_timezone": "env", "plugin_people_limit": "env", "plugin_people_size": "env",
		"plugin_stars": "env", "config_order": "inputs_json", "user": "inputs_json", "committer_message": "env",
	}
	var buf bytes.Buffer
	warnConfigConflicts(fileInputs, inputs, sources, slog.New(slog.NewTextHandler(&buf, nil)))
	log := buf.String()

	var warned []string
	for line := range strings.Lines(log) {
		_, key, _ := strings.Cut(strings.TrimSpace(line), "input=")
		warned = append(warned, key)
	}
	if want := []string{"committer_message", "config_timezone", "user"}; !slices.Equal(warned, want) {
		t.Errorf("warned about %v, want %v\n%s", warned, want, log)
	}
	if strings.Contains(log, "secret") {
		t.Errorf("log shows an input value:\n%s", log)
	}
}

// Only the `config` input warns about conflicts; --config overrides
// env inputs as documented.
func TestAssembleInputs_ConfigConflictOnlyForInput(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "inputs.yaml")
	if err := os.WriteFile(file, []byte("config:\n  timezone: Asia/Tokyo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	if _, _, err := assembleInputs(parseFlags(t, "--config", file), map[string]string{"INPUT_CONFIG_TIMEZONE": "UTC"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "config_timezone") {
		t.Errorf("--config warned about a conflict:\n%s", buf.String())
	}
	if _, _, err := assembleInputs(parseFlags(t), map[string]string{"GITHUB_WORKSPACE": dir, "INPUT_CONFIG": file, "INPUT_CONFIG_TIMEZONE": "UTC"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(buf.String(), "input=config_timezone") {
		t.Errorf("config input did not warn about config_timezone:\n%s", buf.String())
	}
}

// The `config` input reads only inside the workspace: a relative or
// absolute path in it works, and a path or symlink that leaves it fails.
func TestAssembleInputs_ConfigInputConfinedToWorkspace(t *testing.T) {
	t.Parallel()
	workspace := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.yaml")
	for _, path := range []string{filepath.Join(workspace, "inside.yaml"), outside} {
		if err := os.WriteFile(path, []byte("config:\n  timezone: Asia/Tokyo\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(outside, filepath.Join(workspace, "link.yaml")); err != nil {
		t.Fatal(err)
	}
	for path, wantOK := range map[string]bool{
		"inside.yaml":                           true,
		filepath.Join(workspace, "inside.yaml"): true,
		outside:                                 false,
		"../" + filepath.Base(outside):          false,
		"link.yaml":                             false,
	} {
		inputs, _, err := assembleInputs(parseFlags(t), map[string]string{"GITHUB_WORKSPACE": workspace, "INPUT_CONFIG": path})
		if wantOK && (err != nil || inputs["config_timezone"] != "Asia/Tokyo") {
			t.Errorf("%s: config_timezone = %#v, err %v; want it read from the file", path, inputs["config_timezone"], err)
		}
		if !wantOK && err == nil {
			t.Errorf("%s: read a file outside the workspace", path)
		}
	}
	// --config is the user's own choice and is not confined.
	if _, _, err := assembleInputs(parseFlags(t, "--config", outside), map[string]string{"GITHUB_WORKSPACE": workspace}); err != nil {
		t.Errorf("--config outside the workspace: %v", err)
	}
}

// The `config` input's file cannot set a token (a WASM plugin's
// undeclared *_token input among them), the API endpoints, dryrun,
// filename, output_dir, markdown_cache, plugins_wasm,
// plugins_wasm_network or plugins_wasm_private; the workflow's values
// stay, and each dropped key warns.
func TestDropWorkflowOnlyInputs(t *testing.T) {
	t.Parallel()
	fileInputs := map[string]any{
		"token":                            "x",
		"committer_token":                  "x",
		"plugin_stargazers_worldmap_token": "x",
		"github_api_rest":                  "https://example.invalid",
		"github_api_graphql":               "https://example.invalid/graphql",
		"dryrun":                           false,
		"filename":                         "/github/file_commands/x",
		"output_dir":                       "../elsewhere",
		"plugins_wasm":                     "evil.wasm",
		"plugins_wasm_network":             "yes",
		"plugins_wasm_private":             "yes",
		"plugin_depsdev_token":             "x",
		"plugin_depsdev_repositories":      "5",
		"markdown_cache":                   ".git/refs/heads",
		"output_action":                    "pull-request",
		"config_timezone":                  "Asia/Tokyo",
	}
	var buf bytes.Buffer
	dropWorkflowOnlyInputs(fileInputs, map[string]any{"output_action": "commit"}, slog.New(slog.NewTextHandler(&buf, nil)))
	if got := slices.Sorted(maps.Keys(fileInputs)); !slices.Equal(got, []string{"config_timezone", "output_action", "plugin_depsdev_repositories"}) {
		t.Errorf("kept %v, want config_timezone, output_action and plugin_depsdev_repositories", got)
	}
	if got := strings.Count(buf.String(), "level=WARN"); got != 13 {
		t.Errorf("logged %d warnings, want 13:\n%s", got, buf.String())
	}
}

// A workflow's output_action: none holds against the `config` input's
// file, which may still set none itself or choose any action when the
// workflow leaves output_action alone.
func TestDropWorkflowOnlyInputs_OutputActionNone(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		workflow, file any
		wantKept       bool
	}{
		{"none", "commit", false},
		{" None ", "gist", false},
		{"none", "none", true},
		{"commit", "pull-request", true},
		{nil, "commit", true},
		{"commit", "none", true},
	} {
		fileInputs := map[string]any{"output_action": tc.file}
		inputs := map[string]any{}
		if tc.workflow != nil {
			inputs["output_action"] = tc.workflow
		}
		var buf bytes.Buffer
		dropWorkflowOnlyInputs(fileInputs, inputs, slog.New(slog.NewTextHandler(&buf, nil)))
		if _, kept := fileInputs["output_action"]; kept != tc.wantKept {
			t.Errorf("workflow %#v, file %#v: kept = %v, want %v", tc.workflow, tc.file, kept, tc.wantKept)
		}
		if warned := strings.Contains(buf.String(), "level=WARN"); warned == tc.wantKept {
			t.Errorf("workflow %#v, file %#v: warned = %v, want %v", tc.workflow, tc.file, warned, !tc.wantKept)
		}
	}
}

// Through assembleInputs, a workflow's output_action: none and filename
// survive a config file that sets them otherwise.
func TestAssembleInputs_ConfigInputKeepsWorkflowOutput(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "inputs.yaml"), []byte("output_action: commit\nfilename: /tmp/elsewhere.svg\nconfig:\n  timezone: Asia/Tokyo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	inputs, _, err := assembleInputs(parseFlags(t), map[string]string{
		"GITHUB_WORKSPACE":    dir,
		"INPUT_CONFIG":        "inputs.yaml",
		"INPUT_OUTPUT_ACTION": "none",
		"INPUT_FILENAME":      "card.svg",
	})
	if err != nil {
		t.Fatal(err)
	}
	if inputs["output_action"] != "none" || inputs["filename"] != "card.svg" || inputs["config_timezone"] != "Asia/Tokyo" {
		t.Errorf("output_action %#v, filename %#v, config_timezone %#v; want none, card.svg, Asia/Tokyo",
			inputs["output_action"], inputs["filename"], inputs["config_timezone"])
	}
}
