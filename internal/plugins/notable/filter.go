package notable

import (
	"strconv"
	"strings"

	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// matchFilter reports whether fields satisfy plugin_notable_filter, a
// GitHub-search-style query read as upstream's filters.github reads it
// (app/metrics/utils.mjs): space-separated conditions that must all
// hold, each key:values where one comma-separated value must hold. A
// key negated with a leading "-" or "NOT " inverts its condition, and
// a string value written "NOT x" holds when the field is not x. Numbers
// take >N, >=N, <N, <=N, N or A..B. A condition on a field missing from
// fields holds, as upstream treats it.
func matchFilter(query string, fields map[string]any) bool {
	for _, cond := range filterConditions(query) {
		if !matchCondition(cond, fields) {
			return false
		}
	}
	return true
}

// filterConditions splits query on spaces, except a space that follows
// "NOT", so "NOT stars:>5" and "name:NOT foo" stay whole.
func filterConditions(query string) []string {
	var out []string
	start := 0
	for i := range len(query) {
		if query[i] == ' ' && !strings.HasSuffix(query[:i], "NOT") {
			out = append(out, query[start:i])
			start = i + 1
		}
	}
	return pluginutil.TrimEmpty(append(out, query[start:]))
}

func matchCondition(cond string, fields map[string]any) bool {
	key, values, hasValues := strings.Cut(cond, ":")
	values, _, _ = strings.Cut(values, ":")
	negate := false
	if rest, ok := strings.CutPrefix(key, "NOT "); ok {
		key, negate = rest, true
	} else if rest, ok := strings.CutPrefix(key, "-"); ok {
		key, negate = rest, true
	}
	value, ok := fields[strings.TrimSpace(key)]
	if !ok {
		return true
	}
	alts := pluginutil.TrimEmpty(strings.Split(values, ","))
	if !hasValues || len(alts) == 0 {
		return false
	}
	matched := false
	for _, alt := range alts {
		if matchValue(value, alt) {
			matched = true
			break
		}
	}
	return matched != negate
}

func matchValue(value any, alt string) bool {
	switch v := value.(type) {
	case string:
		if rest, ok := strings.CutPrefix(alt, "NOT "); ok {
			return v != strings.TrimSpace(rest)
		}
		return v == alt
	case int:
		return matchNumber(v, alt)
	}
	return false
}

func matchNumber(v int, alt string) bool {
	for _, op := range []string{">=", "<=", ">", "<"} {
		rest, ok := strings.CutPrefix(alt, op)
		if !ok {
			continue
		}
		threshold, ok := filterNumber(rest)
		if !ok {
			return false
		}
		switch op {
		case ">=":
			return v >= threshold
		case "<=":
			return v <= threshold
		case ">":
			return v > threshold
		default:
			return v < threshold
		}
	}
	if lo, hi, ok := strings.Cut(alt, ".."); ok {
		a, okA := filterNumber(lo)
		b, okB := filterNumber(hi)
		return okA && okB && v >= a && v <= b
	}
	n, ok := filterNumber(alt)
	return ok && v == n
}

// filterNumber parses s as upstream's \d+: one or more ASCII digits.
func filterNumber(s string) (int, bool) {
	if strings.TrimLeft(s, "0123456789") != "" {
		return 0, false
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}
