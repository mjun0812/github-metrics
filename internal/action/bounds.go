package action

import (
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

// withNumberType returns value in the type of orig.
func withNumberType(orig any, value float64) any {
	switch orig.(type) {
	case int:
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
