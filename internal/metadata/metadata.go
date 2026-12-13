// Package metadata reads the plugins' metadata.yml files
// (assets/plugins/*/metadata.yml): Parse decodes one file for the
// generators, and Inputs gives every embedded input by name at run
// time.
package metadata

import (
	"fmt"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"strings"
	"sync"

	"github.com/mjun0812/github-metrics/assets"
)

// Inputs returns every input declared in the embedded metadata.yml
// files, keyed by input name. The assets are part of the binary and
// loaded by tests, so a failure here is a build defect.
var Inputs = sync.OnceValue(func() map[string]Input {
	inputs, err := Load(assets.FS(), "plugins")
	if err != nil {
		panic(fmt.Sprintf("metadata: embedded plugin metadata: %v", err))
	}
	return inputs
})

// Load reads every dir/*/metadata.yml in fsys and returns their inputs
// keyed by name. An input declared by two plugins is an error.
func Load(fsys fs.FS, dir string) (map[string]Input, error) {
	files, err := fs.Glob(fsys, path.Join(dir, "*", "metadata.yml"))
	if err != nil {
		return nil, fmt.Errorf("list plugin metadata: %w", err)
	}
	out := map[string]Input{}
	for _, metadataPath := range files {
		raw, err := fs.ReadFile(fsys, metadataPath)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", metadataPath, err)
		}
		parsed, err := Parse(raw, false)
		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", metadataPath, err)
		}
		plugin := path.Base(path.Dir(metadataPath))
		for key, in := range parsed.Inputs {
			if prev, ok := out[key]; ok {
				return nil, fmt.Errorf("%s: input %s already declared by %s", metadataPath, key, prev.Plugin)
			}
			in.Plugin = plugin
			out[key] = in
		}
	}
	return out, nil
}

// WarnInputs logs a warning for each input in inputs whose declaration
// carries one, such as an input that is not implemented. An input
// holding its declared default is skipped, since the Actions runner
// sends every default whether or not the workflow sets it; a boolean
// is compared by meaning, so false holds a default of no. An input
// defaulting to ${{ github.token }} is skipped too: the runner sends the
// resolved token, which cannot be told apart from one the workflow set.
func WarnInputs(inputs map[string]any, decl map[string]Input, logger *slog.Logger) {
	keys := make([]string, 0, len(inputs))
	for k := range inputs {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, key := range keys {
		in := decl[key]
		if in.Warning == "" || in.Default == "${{ github.token }}" || holdsDefault(in, inputs[key]) {
			continue
		}
		logger.Warn("input "+key+": "+in.Warning, "input", key)
	}
}

// holdsDefault reports whether value is in's declared default. An
// empty list, as INPUTS JSON or a config file gives one, holds the
// empty default.
func holdsDefault(in Input, value any) bool {
	if list, ok := value.([]any); ok && len(list) == 0 {
		return in.Default == ""
	}
	text := fmt.Sprint(value)
	if in.Type == "boolean" {
		want, wantOK := parseBool(string(in.Default))
		got, gotOK := parseBool(text)
		if wantOK && gotOK {
			return want == got
		}
	}
	return text == string(in.Default)
}

// parseBool reads text as upstream's metadata.mjs reads a boolean.
func parseBool(text string) (value, ok bool) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "true", "yes", "on", "1":
		return true, true
	case "false", "no", "off", "0":
		return false, true
	}
	return false, false
}
