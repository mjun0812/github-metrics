package wasmplugin_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mjun0812/github-metrics/internal/wasmplugin"
)

// probeDir is the directory probeModule builds into; TestMain removes
// it.
var probeDir string

// TestMain removes the probe module once every test has run.
func TestMain(m *testing.M) {
	code := m.Run()
	if probeDir != "" {
		_ = os.RemoveAll(probeDir)
	}
	os.Exit(code)
}

// probeModule builds testdata/probe once per test binary.
var probeModule = sync.OnceValues(func() (string, error) {
	dir, err := os.MkdirTemp("", "wasmplugin-probe-")
	if err != nil {
		return "", err
	}
	probeDir = dir
	out := filepath.Join(dir, "probe.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, "./testdata/probe")
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", &buildError{err: err, output: string(output)}
	}
	return out, nil
})

type buildError struct {
	err    error
	output string
}

func (e *buildError) Error() string { return e.err.Error() + "\n" + e.output }

// loadProbe loads the probe module.
func loadProbe(t *testing.T) *wasmplugin.Module {
	t.Helper()
	path, err := probeModule()
	if err != nil {
		t.Fatalf("build probe: %v", err)
	}
	module, err := wasmplugin.Load(context.Background(), path, nil)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	return module
}

// buildProbe calls the probe's build in mode.
func buildProbe(t *testing.T, module *wasmplugin.Module, mode string) (*wasmplugin.Result, error) {
	t.Helper()
	inputs := map[string]any{
		"plugin_probe":       "yes",
		"plugin_probe_mode":  mode,
		"plugin_probe_token": "probe-secret",
		"plugin_other":       "yes",
		"plugin_other_token": "other-secret",
		"token":              "ghp_secret",
		"committer_token":    "ghp_secret",
		"plugins_wasm":       "probe.wasm, other.wasm",
		"config_timezone":    "Asia/Tokyo",
		"user":               "octocat",
	}
	return module.Build(context.Background(), []byte(`{"user":{"login":"octocat"}}`), inputs, nil, false)
}

func TestLoad_Pin(t *testing.T) {
	t.Parallel()
	path, err := probeModule()
	if err != nil {
		t.Fatalf("build probe: %v", err)
	}
	code, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(code)
	digest := hex.EncodeToString(sum[:])

	module, err := wasmplugin.Load(context.Background(), path+"#sha256="+digest, nil)
	if err != nil {
		t.Fatalf("Load with the matching pin: %v", err)
	}
	if module.Slug != "probe" || module.Info().SHA256 != digest {
		t.Errorf("Info = %+v, want slug probe and SHA256 %s", module.Info(), digest)
	}

	other := strings.Repeat("0", 64)
	_, err = wasmplugin.Load(context.Background(), path+"#sha256="+other, nil)
	if err == nil || !strings.Contains(err.Error(), "not the pinned "+other) || !strings.Contains(err.Error(), digest) {
		t.Errorf("Load with another pin: error %v, want a mismatch naming both digests", err)
	}
}

func TestSlugFromPath(t *testing.T) {
	t.Parallel()
	for path, want := range map[string]string{
		"introduction.wasm":     "introduction",
		"dir/sub/fortune.wasm":  "fortune",
		"/abs/path/stats.wasm":  "stats",
		"two_words.wasm":        "",
		"digits9.wasm":          "",
		"Upper.wasm":            "",
		"dash-name.wasm":        "",
		"noextension":           "",
		"introduction.wasm.txt": "",
		".wasm":                 "",
		"stats.wasm#sha256=" + strings.Repeat("ab", 32): "stats",
		"stats.wasm#sha256=" + strings.Repeat("AB", 32): "",
		"stats.wasm#sha256=abc":                         "",
		"stats.wasm#md5=" + strings.Repeat("ab", 16):    "",
		"stats.wasm#": "",
	} {
		got, err := wasmplugin.SlugFromPath(path)
		if want == "" {
			if err == nil {
				t.Errorf("SlugFromPath(%q) = %q, want an error", path, got)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("SlugFromPath(%q) = %q, %v; want %q", path, got, err, want)
		}
	}
}

func TestCompile_RejectsNonModule(t *testing.T) {
	t.Parallel()
	if _, err := wasmplugin.Compile(context.Background(), "junk", []byte("not wasm"), nil); err == nil {
		t.Fatal("Compile accepted bytes that are not a module")
	}
}

func TestCompile_RejectsBadSlug(t *testing.T) {
	t.Parallel()
	if _, err := wasmplugin.Compile(context.Background(), "bad_slug", nil, nil); err == nil {
		t.Fatal("Compile accepted a slug with an underscore")
	}
}

func TestCompile_RejectsMissingExports(t *testing.T) {
	t.Parallel()
	// The smallest valid module: the magic number and version only.
	empty := []byte{0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00}
	_, err := wasmplugin.Compile(context.Background(), "empty", empty, nil)
	if err == nil || !strings.Contains(err.Error(), `missing exported memory "memory"`) {
		t.Fatalf("Compile(empty module) error = %v, want the missing memory", err)
	}
}

func TestCompile_RejectsUnknownHostImport(t *testing.T) {
	t.Parallel()
	// A module importing metrics.nope, a function of a newer version:
	// one type () -> (), then the import of a function of that type.
	module := []byte{
		0x00, 0x61, 0x73, 0x6d, 0x01, 0x00, 0x00, 0x00,
		0x01, 0x04, 0x01, 0x60, 0x00, 0x00,
		0x02, 0x10, 0x01, 0x07, 'm', 'e', 't', 'r', 'i', 'c', 's', 0x04, 'n', 'o', 'p', 'e', 0x00, 0x00,
	}
	_, err := wasmplugin.Compile(context.Background(), "newer", module, nil)
	if err == nil || !strings.Contains(err.Error(), "imports metrics.nope, which this version") {
		t.Fatalf("Compile(module importing metrics.nope) error = %v, want the unknown import named", err)
	}
}

func TestModule_BuildAndRender(t *testing.T) {
	t.Parallel()
	module := loadProbe(t)
	if module.Slug != "probe" || !module.HasMarkdown() {
		t.Fatalf("module = %q markdown %v, want probe with markdown", module.Slug, module.HasMarkdown())
	}
	res, err := buildProbe(t, module, "ok")
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if res.IsSkipped() {
		t.Fatal("result skipped")
	}
	published, ok := res.Published().(map[string]any)
	if !ok || published["login"] != "octocat" {
		t.Fatalf("Published() = %#v, want the login from the envelope", res.Published())
	}
	if width, _ := published["width"].(float64); width <= 0 {
		t.Errorf("text_width host function returned %v, want a positive width", published["width"])
	}
	// The probe declares hosts, so the guest saw only its own inputs,
	// including its token: never the declared inputs, the GitHub
	// tokens, the module list or another WASM plugin's inputs.
	seen, _ := published["inputs"].([]any)
	want := []any{"plugin_probe", "plugin_probe_mode", "plugin_probe_token"}
	if len(seen) != len(want) {
		t.Fatalf("guest saw inputs %v, want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("guest saw inputs %v, want %v", seen, want)
		}
	}

	svg, height, err := res.RenderSVG(context.Background())
	if err != nil || height != 20 || !strings.Contains(svg, ">octocat</text>") {
		t.Fatalf("RenderSVG = %q, %d, %v", svg, height, err)
	}
	body, rendered, err := res.RenderMarkdown(context.Background())
	if err != nil || !rendered || body != "login octocat" {
		t.Fatalf("RenderMarkdown = %q, %v, %v", body, rendered, err)
	}
}

func TestModule_Failures(t *testing.T) {
	t.Parallel()
	module := loadProbe(t)
	ctx := context.Background()

	if _, err := buildProbe(t, module, "build-error"); err == nil || !strings.Contains(err.Error(), "probe failed") {
		t.Errorf("build-error: Build error = %v, want the guest's error", err)
	}

	skipped, err := buildProbe(t, module, "skip")
	if err != nil || !skipped.IsSkipped() {
		t.Fatalf("skip: Build = skipped %v, %v; want skipped", skipped != nil && skipped.IsSkipped(), err)
	}
	if svg, height, renderErr := skipped.RenderSVG(ctx); svg != "" || height != 0 || renderErr != nil {
		t.Errorf("skip: RenderSVG = %q, %d, %v; want nothing", svg, height, renderErr)
	}

	for mode, want := range map[string]string{"bad-svg": "render_svg markup", "panic": "render_svg"} {
		res, buildErr := buildProbe(t, module, mode)
		if buildErr != nil {
			t.Fatalf("%s: Build: %v", mode, buildErr)
		}
		if _, _, renderErr := res.RenderSVG(ctx); renderErr == nil || !strings.Contains(renderErr.Error(), want) {
			t.Errorf("%s: RenderSVG error = %v, want one naming %q", mode, renderErr, want)
		}
	}

	tall, err := buildProbe(t, module, "tall")
	if err != nil {
		t.Fatalf("tall: Build: %v", err)
	}
	if _, height, renderErr := tall.RenderSVG(ctx); renderErr != nil || height != 4096 {
		t.Errorf("tall: RenderSVG height = %d, %v; want the 4096 cap", height, renderErr)
	}

	marker, err := buildProbe(t, module, "marker")
	if err != nil {
		t.Fatalf("marker: Build: %v", err)
	}
	if _, _, err := marker.RenderMarkdown(ctx); err == nil || !strings.Contains(err.Error(), "section marker") {
		t.Errorf("marker: RenderMarkdown error = %v, want the section marker rejected", err)
	}
}

// A section whose markup the card could not parse is an error, so the
// section alone is left out; markup that parses is embedded as it is.
func TestResult_RenderSVGMarkup(t *testing.T) {
	t.Parallel()
	module := loadProbe(t)
	const xlinkNS = `xmlns:xlink="http://www.w3.org/1999/xlink"`
	for _, tc := range []struct {
		name   string
		markup string
		valid  bool
	}{
		{"plain element", `<text x="5" y="15">x</text>`, true},
		{"comment and CDATA", `<!-- note --><text x="5" y="15"><![CDATA[a < b]]></text>`, true},
		{"prefix declared on the element", `<use ` + xlinkNS + ` xlink:href="#icon"/>`, true},
		{"prefix declared on an ancestor", `<g ` + xlinkNS + `><g><use xlink:href="#icon"/></g></g>`, true},
		{"prefixed element name declared", `<s:rect xmlns:s="http://www.w3.org/2000/svg"/>`, true},
		{"xml prefix", `<text xml:space="preserve">a  b</text>`, true},
		{"default namespace declaration", `<svg xmlns="http://www.w3.org/2000/svg"><rect/></svg>`, true},
		{"several top-level elements", `<rect width="1" height="1"/><text x="5" y="15">x</text>`, true},
		{"text outside any element", `plain text`, true},
		{"unclosed element", `<text>unclosed`, false},
		{"XML declaration", `<?xml version="1.0" encoding="UTF-8"?><text x="5" y="15">x</text>`, false},
		{"XML declaration without attributes", `<?xml?><text x="5" y="15">x</text>`, false},
		{"XML declaration in capitals", `<?XML version="1.0"?><text x="5" y="15">x</text>`, false},
		{"XML declaration in mixed case", `<?xMl foo?><text x="5" y="15">x</text>`, false},
		{"XML declaration after other content", `<rect/><?xml version="1.0"?>`, false},
		{"processing instruction", `<?foo bar?><text x="5" y="15">x</text>`, true},
		{"processing instruction without data", `<?foo?><text x="5" y="15">x</text>`, true},
		{"processing instruction inside an element", `<g><?foo bar?></g>`, true},
		{"stylesheet processing instruction", `<?xml-stylesheet href="card.css"?><text x="5" y="15">x</text>`, true},
		{"processing instruction whose target starts with xml", `<?xmlfoo bar?><text x="5" y="15">x</text>`, true},
		{"DOCTYPE", `<!DOCTYPE svg><text x="5" y="15">x</text>`, false},
		{"directive", `<!ENTITY a "b"><text x="5" y="15">x</text>`, false},
		{"unbound attribute prefix", `<use xlink:href="#icon"/><text x="5" y="15">x</text>`, false},
		{"unbound element prefix", `<s:rect/>`, false},
		{"prefix declared by a sibling", `<g ` + xlinkNS + `/><use xlink:href="#icon"/>`, false},
		{"prefix declared by a descendant", `<g><use xlink:href="#icon"/><g ` + xlinkNS + `/></g>`, false},
		{"closes the enclosing element and reopens it", `</g><g>`, false},
		{"closes the enclosing element around content", `<text>x</text></g><rect/><g>`, false},
		{"closes the enclosing svg and reopens it", `</svg><svg>`, false},
		{"end element with nothing open", `<rect/></g>`, false},
	} {
		inputs := map[string]any{"plugin_probe": "yes", "plugin_probe_mode": "markup", "plugin_probe_markup": tc.markup}
		res, err := module.Build(context.Background(), []byte(`{}`), inputs, nil, false)
		if err != nil {
			t.Fatalf("%s: Build: %v", tc.name, err)
		}
		svg, height, err := res.RenderSVG(context.Background())
		if tc.valid && (err != nil || svg != tc.markup || height != 20) {
			t.Errorf("%s: RenderSVG = %q, %d, %v; want the markup embedded", tc.name, svg, height, err)
		}
		if !tc.valid && (err == nil || !strings.Contains(err.Error(), "render_svg markup")) {
			t.Errorf("%s: RenderSVG = %q, %v; want a markup error", tc.name, svg, err)
		}
	}
}

// pluginInputsFixture holds the inputs of a run with two WASM plugins.
var pluginInputsFixture = map[string]any{
	"plugin_intro":                     "yes",
	"plugin_intro_title":               "no",
	"plugin_intro_token":               "mine",
	"plugin_introx":                    "yes",
	"plugin_introx_token":              "theirs",
	"plugin_other_intro":               "yes",
	"plugin_stars":                     "yes",
	"plugin_stargazers_worldmap_token": "declared token",
	"token":                            "ghp_x",
	"committer_token":                  "ghp_x",
	"plugins_wasm":                     "intro.wasm, introx.wasm",
	"user":                             "octocat",
	"not_declared":                     "x",
	"repo":                             "octocat/secret",
}

func TestPluginInputs(t *testing.T) {
	t.Parallel()
	got := wasmplugin.PluginInputs(pluginInputsFixture, "intro", false)
	want := map[string]any{
		"plugin_intro":       "yes",
		"plugin_intro_title": "no",
		"plugin_intro_token": "mine",
		"plugin_stars":       "yes",
		"user":               "octocat",
		"repo":               "octocat/secret",
	}
	if len(got) != len(want) {
		t.Fatalf("PluginInputs = %v, want %v", got, want)
	}
	for key, value := range want {
		if got[key] != value {
			t.Fatalf("PluginInputs = %v, want %v", got, want)
		}
	}
}

func TestPluginInputs_OwnOnly(t *testing.T) {
	t.Parallel()
	got := wasmplugin.PluginInputs(pluginInputsFixture, "intro", true)
	want := map[string]any{
		"plugin_intro":       "yes",
		"plugin_intro_title": "no",
		"plugin_intro_token": "mine",
	}
	if !maps.Equal(got, want) {
		t.Fatalf("PluginInputs = %v, want %v", got, want)
	}
}

func TestPaths(t *testing.T) {
	t.Parallel()
	got := wasmplugin.Paths(map[string]any{wasmplugin.InputKey: "a.wasm, dir/b.wasm"})
	if len(got) != 2 || got[0] != "a.wasm" || got[1] != "dir/b.wasm" {
		t.Fatalf("Paths = %v", got)
	}
}
