package action

import (
	"context"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/mjun0812/github-metrics/internal/metadata"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/repositories"
	"github.com/mjun0812/github-metrics/internal/templates/chrome"
)

func TestParseInputs_FromInputUpper(t *testing.T) {
	t.Parallel()
	env := map[string]string{
		"INPUT_USER":     "octocat",
		"INPUT_TEMPLATE": "classic",
		"INPUT_TOKEN":    "ghp_redacted",
		"UNRELATED":      "ignored",
	}
	got, err := ParseInputs(env)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"user":     "octocat",
		"template": "classic",
		"token":    "ghp_redacted",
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

func TestParseInputs_EmptyInputsString_Skipped(t *testing.T) {
	t.Parallel()
	env := map[string]string{"INPUTS": "", "INPUT_USER": "x"}
	got, err := ParseInputs(env)
	if err != nil {
		t.Fatal(err)
	}
	if got["user"] != "x" {
		t.Errorf("INPUT_USER should be retained when INPUTS is empty; got %v", got["user"])
	}
}

func TestParseInputs_KeyCasing(t *testing.T) {
	t.Parallel()
	env := map[string]string{"INPUT_PLUGIN_LANGUAGES_LIMIT": "5"}
	got, err := ParseInputs(env)
	if err != nil {
		t.Fatal(err)
	}
	if got["plugin_languages_limit"] != "5" {
		t.Errorf("INPUT_<UPPER> not lowercased; got %v", got)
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
	if len(defaults) != 8 {
		t.Errorf("got %d runner defaults, want plugin_base, repositories_forks and the six chrome_* inputs: %v", len(defaults), defaults)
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
	cf := &CLIFlags{Plugins: map[string]string{"plugin_people_limit": "5"}}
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
	cf := &CLIFlags{NoEnv: true, User: "octocat", Plugins: map[string]string{"plugin_repositories": "yes"}}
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
	out, err := repositories.Plugin.Run(context.Background(), &plugins.PluginContext{Inputs: inputs, Data: data})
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
		inputs, _, err := assembleInputs(&CLIFlags{}, env)
		if err != nil {
			t.Fatal(err)
		}
		if v, ok := inputs["plugin_people_types"]; ok {
			t.Errorf("%s: plugin_people_types = %#v, want unset", name, v)
		}
	}
	inputs, _, err := assembleInputs(&CLIFlags{}, map[string]string{"INPUT_PLUGIN_PEOPLE_TYPES": "followers, following"})
	if err != nil {
		t.Fatal(err)
	}
	if inputs["plugin_people_types"] != "followers, following" {
		t.Errorf("plugin_people_types = %#v, want the value the workflow set", inputs["plugin_people_types"])
	}
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
