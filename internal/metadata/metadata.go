// Package metadata reads the plugins' metadata.yml files
// (assets/plugins/*/metadata.yml): Parse decodes one file for the
// generators, and Inputs gives every embedded input by name at run
// time.
package metadata

import (
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math"
	"path"
	"slices"
	"strconv"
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
// keyed by name. An input declared by two plugins, or one that breaks a
// rule Input.validate checks, is an error.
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
		if parsed.Anchored {
			return nil, fmt.Errorf("%s: uses a YAML anchor, alias or merge key; write each input out in full", metadataPath)
		}
		if len(parsed.EmptyDefaults) > 0 {
			return nil, fmt.Errorf(`%s: input %s: default "", write null for no default`, metadataPath, parsed.EmptyDefaults[0])
		}
		plugin := path.Base(path.Dir(metadataPath))
		for key, in := range parsed.Inputs {
			if prev, ok := out[key]; ok {
				return nil, fmt.Errorf("%s: input %s already declared by %s", metadataPath, key, prev.Plugin)
			}
			if err := in.validate(); err != nil {
				return nil, fmt.Errorf("%s: input %s: %w", metadataPath, key, err)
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
		leftBool, leftOK := ParseBool(fmt.Sprint(left))
		rightBool, rightOK := ParseBool(fmt.Sprint(right))
		if leftOK && rightOK {
			return leftBool == rightBool
		}
	}
	_, leftList := left.([]any)
	_, rightList := right.([]any)
	if in.Type != "array" && !leftList && !rightList {
		return fmt.Sprint(left) == fmt.Sprint(right)
	}
	return slices.Equal(in.Items(left), in.Items(right))
}

// Items gives the trimmed, non-empty items of an array input's value:
// text splits on the separators its format declares (commas when it
// declares none), and each element of a list is one item. nil has no
// items.
func (in Input) Items(value any) []string {
	var raw []string
	switch list := value.(type) {
	case nil:
		return nil
	case []string:
		raw = list
	case []any:
		for _, item := range list {
			raw = append(raw, fmt.Sprint(item))
		}
	default:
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

// Allows reports whether value is one of in's Values or
// DeprecatedValues, ignoring case, and gives the declared spelling. An
// input that declares no Values allows any value as written.
func (in Input) Allows(value string) (string, bool) {
	if !in.Restricted() {
		return value, true
	}
	for _, allowed := range append(slices.Clip(in.Values), in.DeprecatedValues...) {
		if strings.EqualFold(string(allowed), value) {
			return string(allowed), true
		}
	}
	return value, false
}

// Restricted reports whether in declares any values, supported or
// not, so that only those are allowed.
func (in Input) Restricted() bool {
	return len(in.Values)+len(in.DeprecatedValues)+len(in.UnsupportedValues) > 0
}

// Unsupported reports whether value is one of in's UnsupportedValues,
// ignoring case.
func (in Input) Unsupported(value string) bool {
	for _, unsupported := range in.UnsupportedValues {
		if strings.EqualFold(string(unsupported), value) {
			return true
		}
	}
	return false
}

// Separator is the text that joins an array input's items in its
// first declared format: ", ", "\n" or " ".
func (in Input) Separator() string {
	if len(in.Format) > 0 {
		switch in.Format[0] {
		case "newline-separated":
			return "\n"
		case "space-separated":
			return " "
		}
	}
	return ", "
}

// ParseBool reads text as upstream's metadata.mjs reads a boolean, and
// reports whether it is one.
func ParseBool(text string) (value, ok bool) {
	switch strings.ToLower(strings.TrimSpace(text)) {
	case "true", "yes", "on", "1":
		return true, true
	case "false", "no", "off", "0":
		return false, true
	}
	return false, false
}

// arrayFormats are the formats an array input can declare.
var arrayFormats = []string{"comma-separated", "newline-separated", "space-separated"}

// validate checks the rules every declared input follows: an array
// declares how its text separates its items, which is by commas unless
// the input is not implemented; values appear only on a
// string or array, and hold its default or each item of it, which is
// never an unsupported value; deprecated_values appear only beside
// them, and unsupported_values never repeat them; a
// boolean's default reads
// as a boolean; and a number declares a default that is a number
// within its min and max, and what 0 does unless its min is above 0,
// which keeps 0 out: an input with such a min declares no zero. A zero
// of max needs a max, and see description, which only upstream uses,
// is refused.
func (in Input) validate() error {
	if in.Restricted() && in.Type != "array" && in.Type != "string" {
		return fmt.Errorf("values on a %s input, which only a string or array declares", in.Type)
	}
	if len(in.DeprecatedValues) > 0 && len(in.Values) == 0 {
		return errors.New("deprecated_values without values")
	}
	for _, value := range in.UnsupportedValues {
		if slices.ContainsFunc(append(slices.Clip(in.Values), in.DeprecatedValues...), func(other Scalar) bool {
			return strings.EqualFold(string(other), string(value))
		}) {
			return fmt.Errorf("unsupported value %q also listed as allowed", value)
		}
	}
	switch in.Type {
	case "array":
		if len(in.Format) == 0 {
			return errors.New("array declares no format")
		}
		for _, format := range in.Format {
			if !slices.Contains(arrayFormats, format) {
				return fmt.Errorf("unknown format %q, want one of %v", format, arrayFormats)
			}
		}
		if !slices.Equal(in.Format, Formats{"comma-separated"}) && in.Warning != "not implemented" {
			return fmt.Errorf("format %q, want comma-separated, which every implemented array uses", in.Format)
		}
		for _, item := range in.Items(string(in.Default)) {
			if _, ok := in.Allows(item); !ok {
				return fmt.Errorf("default item %q not in values %q", item, in.Values)
			}
		}
	case "string":
		if _, ok := in.Allows(string(in.Default)); in.Default != "" && !ok {
			return fmt.Errorf("default %q not in values %q", in.Default, in.Values)
		}
	case "boolean":
		if _, ok := ParseBool(string(in.Default)); !ok {
			return fmt.Errorf("boolean default %q, want yes or no", in.Default)
		}
	case "number":
		if in.Default == "" {
			return errors.New("number declares no default")
		}
		value, err := strconv.ParseFloat(string(in.Default), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return fmt.Errorf("number default %q is not a finite number", in.Default)
		}
		for _, limit := range []*float64{in.Min, in.Max} {
			if limit != nil && (math.IsNaN(*limit) || math.IsInf(*limit, 0)) {
				return fmt.Errorf("number min %s and max %s, want finite limits", bound(in.Min), bound(in.Max))
			}
		}
		if (in.Min != nil && value < *in.Min) || (in.Max != nil && value > *in.Max) {
			return fmt.Errorf("number default %v outside min %s and max %s", value, bound(in.Min), bound(in.Max))
		}
		if in.Min != nil && *in.Min > 0 {
			if in.Zero != "" {
				return fmt.Errorf("zero %q with min %v: an input whose min is above 0 declares no zero", in.Zero, bound(in.Min))
			}
			break
		}
		if in.Zero == ZeroUnset {
			return errors.New("number declares no zero")
		}
		if in.Zero == ZeroMax && in.Max == nil {
			return errors.New("zero max with no max")
		}
		if in.Zero == ZeroSeeDescription {
			return errors.New("zero see description, name what 0 does instead")
		}
	case "json", "token":
	default:
		return fmt.Errorf("unknown type %q", in.Type)
	}
	return nil
}

// bound shows a number limit, or "unset".
func bound(limit *float64) string {
	if limit == nil {
		return "unset"
	}
	return strconv.FormatFloat(*limit, 'g', -1, 64)
}
