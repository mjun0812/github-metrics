package action

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/mjun0812/github-metrics/internal/metadata"
)

// ParseInputs builds the unified inputs map used by both Action mode
// and CLI mode. Priority (highest first):
//
//  1. INPUTS — a single env var holding a JSON object. Set by callers
//     that want to pass a complete input set in one go (e.g., the
//     composite GitHub Actions wrapper or programmatic CLI users).
//  2. INPUT_<UPPER> — individual env vars per input. Set by GitHub
//     Actions runner for each `with:` key in the workflow.
//
// Keys are normalized to lowercase + underscores (matching the
// metadata.yml convention).
func ParseInputs(env map[string]string) (map[string]any, error) {
	out := map[string]any{}

	// Layer 1 (lowest): INPUT_<UPPER>.
	for key, value := range env {
		if !strings.HasPrefix(key, "INPUT_") {
			continue
		}
		name := strings.ToLower(strings.TrimPrefix(key, "INPUT_"))
		if def, ok := runnerDefaults()[name]; (ok && value == def) || value == metadata.DefaultPlaceholder {
			continue
		}
		out[name] = value
	}

	// Layer 2 (highest): INPUTS JSON. Overwrites INPUT_<UPPER> on key
	// collision per the documented precedence.
	if raw, ok := env["INPUTS"]; ok && raw != "" {
		var decoded map[string]any
		if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
			return nil, fmt.Errorf("ParseInputs: INPUTS JSON decode: %w", err)
		}
		for key, value := range decoded {
			out[strings.ToLower(key)] = value
		}
	}

	return out, nil
}

// WildcardFilename resolves the `*` placeholder in a filename like
// `github-metrics.*` using the configured output format.
//
// Examples:
//
//	WildcardFilename("github-metrics.*", "svg")  → "github-metrics.svg"
//	WildcardFilename("github-metrics.*", "json") → "github-metrics.json"
//	WildcardFilename("github-metrics.*", "markdown") → "github-metrics.md"
//	WildcardFilename("custom.png",        "svg") → "custom.png" (no wildcard)
//
// Returns an error when the input contains more than one `*` since
// the upstream contract only defines a single wildcard placeholder.
func WildcardFilename(template, format string) (string, error) {
	count := strings.Count(template, "*")
	switch count {
	case 0:
		return template, nil
	case 1:
		ext := normalizeExtension(format)
		return strings.Replace(template, "*", ext, 1), nil
	default:
		return "", fmt.Errorf("WildcardFilename: template %q contains multiple '*' (only 1 allowed)", template)
	}
}

func normalizeExtension(format string) string {
	switch strings.ToLower(format) {
	case "", "svg":
		return "svg"
	case "png":
		return "png"
	case "jpeg", "jpg":
		return "jpeg"
	case "json":
		return "json"
	case "yaml":
		return "yaml"
	case "markdown":
		return "md"
	default:
		// Unknown formats pass through verbatim so downstream
		// validation (output_action / Compute) surfaces the error.
		return format
	}
}

// presencePlugins declare inputs whose readers act on whether the
// input is present, not only on its value: plugin_base is honoured
// only while no chrome_* input is present (chrome.AnyChromeInputPresent).
// Their defaults are never filled in, and the ones the Actions runner
// sends are dropped.
var presencePlugins = []string{"base", "chrome"}

// runnerDefaults gives the declared default of every input of
// presencePlugins. ParseInputs drops an INPUT_<UPPER> holding exactly
// that default, as the runner supplies it when the workflow leaves the
// input unset; one set to the default by hand is dropped too.
var runnerDefaults = sync.OnceValue(func() map[string]string {
	return declaredDefaults(func(in metadata.Input) bool { return slices.Contains(presencePlugins, in.Plugin) })
})

// inputDefaults gives the declared default of every input of every
// plugin but presencePlugins: the defaults action.yml gives the runner
// (internal/tools/gen-action-yml), which assembleInputs fills in for
// inputs left unset, so every run sees what an Actions run sees.
var inputDefaults = sync.OnceValue(func() map[string]string {
	return declaredDefaults(func(in metadata.Input) bool { return !slices.Contains(presencePlugins, in.Plugin) })
})

// declaredDefaults gives the non-empty action.yml default of every
// input keep accepts, leaving out metadata.DefaultPlaceholder.
func declaredDefaults(keep func(metadata.Input) bool) map[string]string {
	out := map[string]string{}
	for key, in := range metadata.Inputs() {
		if def := metadata.ActionDefault(key, in); def != "" && def != metadata.DefaultPlaceholder && keep(in) {
			out[key] = def
		}
	}
	return out
}
