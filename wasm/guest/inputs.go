package guest

import (
	"math"
	"strconv"
	"strings"
)

// Inputs are the inputs the plugin receives, as the workflow or CLI
// set them: its own plugin_<slug> and plugin_<slug>_* inputs, and the
// inputs the built-in metadata.yml files declare, less tokens and
// plugins_wasm. Values arrive as JSON, so a number may be a float64 or
// a string and a boolean a bool or a string such as "yes".
type Inputs map[string]any

// Bool reads key as a boolean: true / yes / on / 1 are true and false
// / no / off / 0 false. Anything else, or a missing key, gives
// fallback.
func (in Inputs) Bool(key string, fallback bool) bool {
	switch value := in[key].(type) {
	case bool:
		return value
	case float64:
		return value != 0
	case string:
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "true", "yes", "on", "1":
			return true
		case "false", "no", "off", "0":
			return false
		}
	}
	return fallback
}

// String reads key as a string. A missing or empty value gives
// fallback.
func (in Inputs) String(key, fallback string) string {
	switch value := in[key].(type) {
	case string:
		if value != "" {
			return value
		}
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(value)
	}
	return fallback
}

// Int reads key as an integer. A missing or non-numeric value, a
// fraction, or a value outside the 32-bit range a module's int holds
// gives fallback.
func (in Inputs) Int(key string, fallback int) int {
	switch value := in[key].(type) {
	case float64:
		if value != math.Trunc(value) || value < math.MinInt32 || value > math.MaxInt32 {
			return fallback
		}
		return int(value)
	case string:
		if parsed, err := strconv.ParseInt(strings.TrimSpace(value), 10, 32); err == nil {
			return int(parsed)
		}
	}
	return fallback
}
