package action

import (
	"errors"
	"fmt"
	"log/slog"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/mjun0812/github-metrics/internal/metadata"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// ClampNumberInputs limits every number input to the min/max its
// plugin's metadata.yml declares, as upstream does when it reads
// inputs (app/metrics/metadata.mjs). A value outside them is replaced
// by the nearest bound, keeping its type (a string stays a string, and
// a duration with a unit becomes a plain number in the input's
// pluginutil.DurationUnits unit), and
// logged at Warn. A value that is not a finite number is left for the
// plugin to handle.
func ClampNumberInputs(inputs map[string]any, decl map[string]metadata.Input, logger *slog.Logger) {
	keys := make([]string, 0, len(inputs))
	for k := range inputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, key := range keys {
		bounds := decl[key]
		if !bounds.Bounded() {
			continue
		}
		v, ok := numberValue(inputs, key)
		if !ok {
			continue
		}
		clamped := v
		if bounds.Min != nil && clamped < *bounds.Min {
			clamped = *bounds.Min
		}
		if bounds.Max != nil && clamped > *bounds.Max {
			clamped = *bounds.Max
		}
		if clamped == v {
			continue
		}
		inputs[key] = withNumberType(inputs[key], clamped)
		logger.Warn("input out of range; clamped",
			"input", key, "given", v, "clamped", inputs[key], "min", boundAttr(bounds.Min), "max", boundAttr(bounds.Max))
	}
}

// numberValue reads inputs[key] as a finite number: a numeric type or
// a string holding only a number, or, for a duration input, any value
// pluginutil.ReadDuration accepts, counted in the input's unit. A
// number too large for a time.Duration is still read, so it is clamped.
func numberValue(inputs map[string]any, key string) (float64, bool) {
	if unit, ok := pluginutil.DurationUnits[key]; ok {
		if d, ok := pluginutil.ReadDuration(inputs, key); ok {
			return float64(d) / float64(unit), true
		}
	}
	var number float64
	switch x := inputs[key].(type) {
	case int:
		number = float64(x)
	case int64:
		number = float64(x)
	case uint64:
		number = float64(x)
	case float64:
		number = x
	case string:
		p, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return 0, false
		}
		number = p
	default:
		return 0, false
	}
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}
	return number, true
}

// withNumberType returns value in the type of orig, or as an int for a
// uint64, which YAML gives only an integer too large for an int.
func withNumberType(orig any, value float64) any {
	switch orig.(type) {
	case int, uint64:
		return int(value)
	case int64:
		return int64(value)
	case float64:
		return value
	}
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func boundAttr(b *float64) any {
	if b == nil {
		return "none"
	}
	return *b
}

// valueHints suggests, per input and lowercased value, what to use
// instead of a value RestrictValueInputs refuses.
var valueHints = map[string]map[string]string{
	"output_action": {
		"gist":                  "use commit to commit the rendered file to the repository",
		"gist pull-request":     "use pull-request to open a pull request with the rendered file",
		"markdown commit":       "use commit with config_output: markdown",
		"markdown pull-request": "use pull-request with config_output: markdown",
		"markdown gist":         "use commit or pull-request with config_output: markdown",
	},
}

// RestrictValueInputs keeps every input that declares values in its
// metadata.yml to them, matching values regardless of case and storing
// each accepted string or item as metadata.yml spells it. A string
// outside them fails the run, as a *ConfigError naming the layer in
// sources it came from and whether upstream allows the value but this
// project does not support it. An array keeps only the items among
// them, joined in its format, as upstream does when it reads inputs
// (app/metrics/metadata.mjs), and logs the dropped items at Warn,
// unsupported ones apart from unknown ones.
func RestrictValueInputs(inputs map[string]any, sources map[string]string, decl map[string]metadata.Input, logger *slog.Logger) error {
	keys := make([]string, 0, len(inputs))
	for k := range inputs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var errs []error
	for _, key := range keys {
		in := decl[key]
		if !in.Restricted() || inputs[key] == nil {
			continue
		}
		switch in.Type {
		case "string":
			given := strings.TrimSpace(fmt.Sprint(inputs[key]))
			if declared, ok := in.Allows(given); ok {
				inputs[key] = declared
				continue
			}
			reason := "is not one of its values"
			if in.Unsupported(given) {
				reason = "is not supported by this project"
			}
			msg := fmt.Sprintf("input %s (from %s): %q %s; use one of %q",
				key, sourceName(sources[key]), given, reason, in.Values)
			if hint := valueHints[key][strings.ToLower(given)]; hint != "" {
				msg += "; " + hint
			}
			errs = append(errs, &ConfigError{Key: key, Value: given, Msg: msg})
		case "array":
			items := in.Items(inputs[key])
			kept := make([]string, 0, len(items))
			var dropped, unsupported []string
			for _, item := range items {
				switch declared, ok := in.Allows(item); {
				case ok:
					kept = append(kept, declared)
				case in.Unsupported(item):
					unsupported = append(unsupported, item)
				default:
					dropped = append(dropped, item)
				}
			}
			inputs[key] = strings.Join(kept, in.Separator())
			if len(unsupported) > 0 {
				logger.Warn("input items not supported by this project; dropped",
					"input", key, "dropped", unsupported, "kept", inputs[key], "values", in.Values)
			}
			if len(dropped) > 0 {
				logger.Warn("input items not allowed; dropped",
					"input", key, "dropped", dropped, "kept", inputs[key], "values", in.Values)
			}
		}
	}
	return errors.Join(errs...)
}
