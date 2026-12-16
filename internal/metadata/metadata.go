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
	"unicode"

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

// DroppedInput is an upstream input this project no longer declares,
// with the upstream type and default and the reason it was dropped.
type DroppedInput struct {
	Type    string
	Default string
	Reason  string
}

// DroppedInputs lists the upstream inputs this project drops on
// purpose, keyed by name. WarnInputs warns when a run sets one, and
// internal/tools/check-compat accepts their absence from assets/.
var DroppedInputs = map[string]DroppedInput{
	"config_presets": {
		Type:   "array",
		Reason: "presets are not implemented; use the config input instead",
	},
	"plugin_stargazers_worldmap_token": {
		Type:   "token",
		Reason: "the worldmap geocodes offline and needs no token",
	},
	"plugin_stargazers_worldmap_sample": {
		Type:    "number",
		Default: "0",
		Reason:  "the worldmap geocodes offline, so it places every stargazer whose location it resolves without sampling",
	},
}

// WarnInputs logs a warning for each input in inputs whose declaration
// carries one, such as an input that is not implemented, and for each
// of DroppedInputs set to a value other than its upstream default. An input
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
		if dropped, ok := DroppedInputs[key]; ok {
			if !holdsDefault(Input{Type: dropped.Type, Default: Scalar(dropped.Default)}, inputs[key]) {
				logger.Warn("input "+key+" was removed: "+dropped.Reason, "input", key)
			}
			continue
		}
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
	return SameValue(in, value, string(in.Default))
}

// SameValue reports whether two values of in mean the same: booleans
// compare as upstream reads them, and an array compares by its items,
// read as the plugins read them: a string splits on the separators its
// format declares (commas when it declares none), and each element of
// a YAML sequence is one item. Other values compare by their text.
func SameValue(in Input, left, right any) bool {
	if in.Type == "boolean" {
		leftBool, leftOK := parseBool(fmt.Sprint(left))
		rightBool, rightOK := parseBool(fmt.Sprint(right))
		if leftOK && rightOK {
			return leftBool == rightBool
		}
	}
	_, leftList := left.([]any)
	_, rightList := right.([]any)
	if in.Type != "array" && !leftList && !rightList {
		return fmt.Sprint(left) == fmt.Sprint(right)
	}
	return slices.Equal(arrayItems(in, left), arrayItems(in, right))
}

// arrayItems gives the trimmed, non-empty items of an array value.
func arrayItems(in Input, value any) []string {
	var raw []string
	if list, ok := value.([]any); ok {
		for _, item := range list {
			raw = append(raw, fmt.Sprint(item))
		}
	} else {
		raw = strings.FieldsFunc(fmt.Sprint(value), in.separator())
	}
	items := make([]string, 0, len(raw))
	for _, item := range raw {
		if trimmed := strings.TrimSpace(item); trimmed != "" {
			items = append(items, trimmed)
		}
	}
	return items
}

// separator reports whether a rune separates the items of in's text,
// by its declared formats; commas when it declares none.
func (in Input) separator() func(rune) bool {
	formats := in.Format
	if len(formats) == 0 {
		formats = Formats{"comma-separated"}
	}
	return func(char rune) bool {
		for _, format := range formats {
			switch {
			case format == "comma-separated" && char == ',',
				format == "newline-separated" && (char == '\n' || char == '\r'),
				format == "space-separated" && unicode.IsSpace(char):
				return true
			}
		}
		return false
	}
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
