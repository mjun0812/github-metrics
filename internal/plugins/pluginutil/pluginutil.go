// Package pluginutil collects the small input-parsing and formatting
// helpers that nearly every plugin reimplements verbatim. Keep this
// file the single source of truth for those primitives so the per-
// plugin _.go files stay focused on their domain logic.
package pluginutil

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mjun0812/github-metrics/internal/metadata"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// ZeroSHA is the all-zero git object id GitHub returns on the create-
// branch "before" / delete-branch "after" sides of a PushEvent.
const ZeroSHA = "0000000000000000000000000000000000000000"

// IsZeroSHA reports whether sha is empty or the all-zero git OID
// (transient create/delete markers in events).
func IsZeroSHA(sha string) bool { return sha == "" || sha == ZeroSHA }

// Truthy collapses the input-map's any to a bool. Accepts bool, the
// strings "true"/"1"/"yes" (case-insensitive, whitespace-trimmed), and
// non-zero numerics. Mirrors upstream metadata.mjs's `descriptor.type
// === "boolean"` parsing — the action YAML loader normalizes bools,
// but tests and direct callers may still pass raw strings.
func Truthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "true" || s == "1" || s == "yes"
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	}
	return false
}

// TruthyInput is Truthy applied to in[key]. A nil map or missing key
// returns false.
func TruthyInput(in map[string]any, key string) bool {
	if in == nil {
		return false
	}
	return Truthy(in[key])
}

// ReadInt parses in[key] into an int, accepting Go ints, int64,
// float64 (the YAML loader's default for numerics), and base-10
// strings. A float64 that is NaN, infinite or outside the int range
// does not parse, since converting it to int is implementation-defined.
func ReadInt(in map[string]any, key string) (int, bool) {
	v, ok := in[key]
	if !ok {
		return 0, false
	}
	switch x := v.(type) {
	case int:
		return x, true
	case int64:
		return int(x), true
	case float64:
		if math.IsNaN(x) || x < math.MinInt || x >= math.MaxInt {
			return 0, false
		}
		return int(x), true
	case string:
		n, err := strconv.Atoi(strings.TrimSpace(x))
		if err != nil {
			return 0, false
		}
		return n, true
	}
	return 0, false
}

// ReadIntDefault returns ReadInt's value, or key's metadata.yml
// default (DefaultInt) when the key is missing or unparsable.
func ReadIntDefault(in map[string]any, key string) int {
	if n, ok := ReadInt(in, key); ok {
		return n
	}
	return DefaultInt(key)
}

// ReadFloat parses in[key] into a finite float64, accepting Go ints,
// int64, float64 and decimal strings.
func ReadFloat(in map[string]any, key string) (float64, bool) {
	var number float64
	switch x := in[key].(type) {
	case int:
		number = float64(x)
	case int64:
		number = float64(x)
	case float64:
		number = x
	case string:
		parsed, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return 0, false
		}
		number = parsed
	default:
		return 0, false
	}
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return 0, false
	}
	return number, true
}

// ReadFloatDefault returns ReadFloat's value, or key's metadata.yml
// default (DefaultFloat) when the key is missing or unparsable.
func ReadFloatDefault(in map[string]any, key string) float64 {
	if number, ok := ReadFloat(in, key); ok {
		return number
	}
	return DefaultFloat(key)
}

// ReadStringDefault returns in[key] as a string, or key's metadata.yml
// default (DefaultString) when the key is missing, nil or an empty
// string. A value of another type is formatted with fmt.Sprint.
func ReadStringDefault(in map[string]any, key string) string {
	switch v := in[key].(type) {
	case nil:
	case string:
		if v != "" {
			return v
		}
	default:
		return fmt.Sprint(v)
	}
	return DefaultString(key)
}

// ReadDurationDefault returns ReadDuration's value, or key's
// metadata.yml default (DefaultDuration) when the key is missing or not
// a duration.
func ReadDurationDefault(in map[string]any, key string) time.Duration {
	if d, ok := ReadDuration(in, key); ok {
		return d
	}
	return DefaultDuration(key)
}

// ReadBool parses in[key] into a bool via the same rules as Truthy.
// Missing/unparsable returns false.
func ReadBool(in map[string]any, key string) bool {
	return TruthyInput(in, key)
}

// ReadBoolDefault parses in[key] into a bool: true, yes, on or 1, and
// false, no, off or 0, in any case, or a number (non-zero is true), as
// upstream's metadata.mjs does. A missing key, or a present but
// unparsable value, returns key's metadata.yml default (DefaultBool),
// matching upstream's "any unrecognized value means default" semantics.
func ReadBoolDefault(in map[string]any, key string) bool {
	def := DefaultBool(key)
	v, ok := in[key]
	if !ok {
		return def
	}
	switch x := v.(type) {
	case bool:
		return x
	case int:
		return x != 0
	case int64:
		return x != 0
	case float64:
		return x != 0
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		switch s {
		case "true", "1", "yes", "on":
			return true
		case "false", "0", "no", "off":
			return false
		}
	}
	return def
}

// ReadCSV parses in[key] as a comma-separated list. Accepts []string,
// []any, and string. Empty/whitespace-only entries are dropped.
func ReadCSV(in map[string]any, key string) []string {
	v, ok := in[key]
	if !ok {
		return nil
	}
	return ReadCSVValue(v)
}

// ReadCSVValue is ReadCSV's single-value form, for callers that have
// already pulled the value out of the map (or get it from elsewhere).
func ReadCSVValue(v any) []string {
	switch x := v.(type) {
	case []string:
		return TrimEmpty(x)
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
				continue
			}
			out = append(out, toString(item))
		}
		return TrimEmpty(out)
	case string:
		return TrimEmpty(strings.Split(x, ","))
	}
	return nil
}

// RepoSet is a set of lowercased repository names and "owner/repo"
// handles, as ReadRepoSet reads them.
type RepoSet map[string]struct{}

// ReadRepoSet reads in[key] as a set of repository names or "owner/repo"
// handles, separated by commas or newlines. Entries are lowercased.
func ReadRepoSet(in map[string]any, key string) RepoSet {
	set := make(RepoSet)
	v, ok := in[key]
	if !ok {
		return set
	}
	if s, ok := v.(string); ok {
		v = strings.FieldsFunc(s, func(r rune) bool {
			return r == ',' || r == '\n' || r == '\r'
		})
	}
	for _, s := range ReadCSVValue(v) {
		set[strings.ToLower(s)] = struct{}{}
	}
	return set
}

// SkippedRepos is a plugin's skipped repositories, as ReadSkippedRepos
// reads them from the input key.
type SkippedRepos struct {
	RepoSet
	key string
}

// ReadSkippedRepos reads a plugin's skipped repositories from in[key] and
// adds the global repositories_skipped list, as upstream does for every
// input that inherits repositories_skipped.
func ReadSkippedRepos(in map[string]any, key string) SkippedRepos {
	set := ReadRepoSet(in, key)
	maps.Copy(set, ReadRepoSet(in, "repositories_skipped"))
	return SkippedRepos{RepoSet: set, key: key}
}

// HasRepository reports whether repo is skipped. For a hidden
// repository, whose name plugins do not get, the provider recorded the
// inputs that skip it.
func (s SkippedRepos) HasRepository(repo plugins.Repository) bool {
	if repo.Hidden != nil {
		return slices.Contains(repo.Hidden.SkippedBy, s.key)
	}
	return s.Has(repo.NameWithOwner)
}

// HasEvent reports whether the events of repo are skipped, as
// HasRepository does for a repository.
func (s SkippedRepos) HasEvent(repo plugins.EventRepo) bool {
	if repo.Hidden != nil {
		return slices.Contains(repo.Hidden.SkippedBy, s.key)
	}
	return s.Has(repo.Name)
}

// SkippedBy returns, sorted, the inputs inheriting repositories_skipped
// whose skipped repositories, read from in, include nameWithOwner.
func SkippedBy(in map[string]any, nameWithOwner string) []string {
	var keys []string
	for key, input := range metadata.Inputs() {
		if input.Inherits == "repositories_skipped" && ReadSkippedRepos(in, key).Has(nameWithOwner) {
			keys = append(keys, key)
		}
	}
	slices.Sort(keys)
	return keys
}

// ReadIgnoredUsers reads a plugin's ignored users (logins or commit
// emails) from in[key], lowercased, and adds the global users_ignored
// list, as upstream does for every input that inherits users_ignored.
// users_ignored falls back to its metadata.yml default only when it is
// absent.
func ReadIgnoredUsers(in map[string]any, key string) map[string]struct{} {
	global := DefaultCSV("users_ignored")
	if _, ok := in["users_ignored"]; ok {
		global = ReadCSV(in, "users_ignored")
	}
	set := make(map[string]struct{})
	for _, s := range append(ReadCSV(in, key), global...) {
		set[strings.ToLower(s)] = struct{}{}
	}
	return set
}

// userLoginPlaceholder is the special value upstream replaces with the
// user's login in array inputs, and the commits_authoring default.
const userLoginPlaceholder = ".user.login"

// ReadCommitsAuthoring reads the global commits_authoring input: the
// identifiers (names, logins, emails) that mark a commit as the user's.
// Entries are lowercased, and ".user.login" stands for the user's login.
// When the input is absent it is the user's login alone, as upstream's
// default is; an explicit empty value matches no commit.
func ReadCommitsAuthoring(in map[string]any) []string {
	login := LoginFromInputs(in)
	entries := []string{userLoginPlaceholder}
	if _, ok := in["commits_authoring"]; ok {
		entries = ReadCSV(in, "commits_authoring")
	}
	out := make([]string, 0, len(entries))
	seen := make(map[string]struct{}, len(entries))
	for _, entry := range entries {
		if entry == userLoginPlaceholder {
			entry = login
		}
		entry = strings.ToLower(strings.TrimSpace(entry))
		if _, dup := seen[entry]; dup || entry == "" {
			continue
		}
		seen[entry] = struct{}{}
		out = append(out, entry)
	}
	return out
}

// Has reports whether nameWithOwner is in the set, either by its full
// "owner/repo" handle or by its bare repository name.
func (s RepoSet) Has(nameWithOwner string) bool {
	if len(s) == 0 {
		return false
	}
	full := strings.ToLower(nameWithOwner)
	if _, ok := s[full]; ok {
		return true
	}
	if _, repo, ok := strings.Cut(full, "/"); ok {
		_, ok = s[repo]
		return ok
	}
	return false
}

// TrimEmpty strips leading/trailing whitespace from each entry and
// drops the ones that collapse to empty.
func TrimEmpty(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// LoginFromInputs returns the GitHub login the plugin should act on,
// the `user` input. nil map returns "".
func LoginFromInputs(in map[string]any) string {
	if in == nil {
		return ""
	}
	if v, ok := in["user"].(string); ok {
		return v
	}
	return ""
}

// PrivateMode is how the repositories_private input treats private
// repositories.
type PrivateMode string

// PrivateMode values.
const (
	// PrivateShow counts private repositories and names them.
	PrivateShow PrivateMode = "show"
	// PrivateHide counts private repositories but leaves out every row
	// that names one.
	PrivateHide PrivateMode = "hide"
	// PrivateExclude leaves private repositories out of the totals and
	// the rows.
	PrivateExclude PrivateMode = "exclude"
)

// ReadPrivateMode reads repositories_private, ignoring case and
// surrounding whitespace. A missing or empty value is PrivateHide; any
// other value outside the three modes is an error.
func ReadPrivateMode(in map[string]any) (PrivateMode, error) {
	v := in["repositories_private"]
	text, ok := v.(string)
	if !ok && v != nil {
		return "", fmt.Errorf("repositories_private: want a string, got %T", v)
	}
	if text = strings.TrimSpace(text); text == "" {
		return PrivateHide, nil
	}
	mode := PrivateMode(strings.ToLower(text))
	switch mode {
	case PrivateShow, PrivateHide, PrivateExclude:
		return mode, nil
	}
	return "", fmt.Errorf("repositories_private: unknown value %q (want one of %s, %s, %s)",
		text, PrivateShow, PrivateHide, PrivateExclude)
}

// HidePrivate reports whether plugins leave out the rows that name a
// private repository, which every mode but PrivateShow does. The engine
// rejects an invalid repositories_private before plugins run, so an
// invalid value hides here.
func HidePrivate(in map[string]any) bool {
	mode, err := ReadPrivateMode(in)
	return err != nil || mode != PrivateShow
}

// ExtrasEnabled gates a "show by default unless the user explicitly
// turned it off" toggle. Missing key (or nil map) means enabled.
func ExtrasEnabled(in map[string]any, key string) bool {
	if in == nil {
		return true
	}
	v, ok := in[key]
	if !ok {
		return true
	}
	return Truthy(v)
}

// Plural mirrors upstream's `s()` template helper: returns "" when n
// is 1, "s" otherwise. Use for English-style "1 commit" / "2 commits"
// labels.
func Plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

// NextPageFromLink scans a GitHub RFC5988 Link header for the URL
// tagged rel="next" and returns its `page` query value, or 0 when the
// header is absent or carries no next relation. REST plugins that
// paginate past the first page use it to drive their fetch loop. The
// parser matches `page=` only when preceded by a `?` or `&` boundary so
// the `per_page=` substring is never mistaken for the page cursor.
func NextPageFromLink(link string) int {
	for _, part := range strings.Split(link, ",") {
		part = strings.TrimSpace(part)
		if !strings.Contains(part, `rel="next"`) {
			continue
		}
		open := strings.Index(part, "<")
		closeIdx := strings.Index(part, ">")
		if open < 0 || closeIdx <= open+1 {
			continue
		}
		return pageQueryParam(part[open+1 : closeIdx])
	}
	return 0
}

// pageQueryParam returns the integer value of the `page` query
// parameter in u, or 0 when absent or malformed.
func pageQueryParam(u string) int {
	q := strings.Index(u, "?")
	if q < 0 {
		return 0
	}
	for _, kv := range strings.Split(u[q+1:], "&") {
		if !strings.HasPrefix(kv, "page=") {
			continue
		}
		val := strings.TrimPrefix(kv, "page=")
		if hash := strings.Index(val, "#"); hash >= 0 {
			val = val[:hash]
		}
		n, _ := strconv.Atoi(val)
		return n
	}
	return 0
}

func toString(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case float64:
		return strconv.FormatFloat(x, 'g', -1, 64)
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	return ""
}

// DurationUnits gives the unit of each number input that is a
// duration: a plain number is counted in it, and ReadDuration also
// accepts a duration with a unit. The action clamps both forms to the
// input's metadata.yml limits (internal/action/bounds.go).
var DurationUnits = map[string]time.Duration{
	"plugin_languages_analysis_timeout":              time.Minute,
	"plugin_languages_analysis_timeout_repositories": time.Minute,
	"plugin_effort_analysis_timeout":                 time.Minute,
	"plugin_effort_analysis_timeout_repositories":    time.Minute,
	"retries_delay":               time.Second,
	"retries_delay_output_action": time.Second,
}

// ReadDuration reads in[key], an input listed in DurationUnits: a
// number, or a string holding only a number, counted in the input's
// unit ("15" minutes, 7.5 minutes, "300" seconds), or a string with a
// unit ("90s", "2h", and upstream's "5min"). ok is false when the input
// is unset, not listed in DurationUnits, or not a finite duration.
// A time.Duration value is taken as is.
func ReadDuration(in map[string]any, key string) (time.Duration, bool) {
	unit, listed := DurationUnits[key]
	v, set := in[key]
	if !listed || !set {
		return 0, false
	}
	var number float64
	switch x := v.(type) {
	case time.Duration:
		return x, true
	case int:
		number = float64(x)
	case int64:
		number = float64(x)
	case float64:
		number = x
	case string:
		s := strings.TrimSpace(x)
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			d, derr := time.ParseDuration(strings.ReplaceAll(s, "min", "m"))
			return d, derr == nil
		}
		number = f
	default:
		return 0, false
	}
	// NaN and infinities fail this check too.
	if !(math.Abs(number) < math.MaxInt64/float64(unit)) {
		return 0, false
	}
	return time.Duration(number * float64(unit)), true
}
