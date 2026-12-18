package pluginutil

import (
	"time"

	"github.com/mjun0812/github-metrics/internal/metadata"
)

// DefaultString returns key's metadata.yml default (metadata.Inputs),
// or "" when it declares none.
func DefaultString(key string) string { return string(metadata.Inputs()[key].Default) }

// DefaultInt returns key's declared default read as ReadInt does, or 0.
func DefaultInt(key string) int {
	n, _ := ReadInt(map[string]any{key: DefaultString(key)}, key)
	return n
}

// DefaultFloat returns key's declared default read as ReadFloat does,
// or 0.
func DefaultFloat(key string) float64 {
	number, _ := ReadFloat(map[string]any{key: DefaultString(key)}, key)
	return number
}

// DefaultBool returns key's declared default read as Truthy does.
func DefaultBool(key string) bool { return Truthy(DefaultString(key)) }

// DefaultCSV returns key's declared default read as ReadCSV does.
func DefaultCSV(key string) []string {
	return ReadCSV(map[string]any{key: DefaultString(key)}, key)
}

// DefaultDuration returns key's declared default read as ReadDuration
// does, or 0.
func DefaultDuration(key string) time.Duration {
	d, _ := ReadDuration(map[string]any{key: DefaultString(key)}, key)
	return d
}
