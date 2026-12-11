// Package pluginutil collects the small input-parsing and formatting
// helpers that nearly every plugin reimplements verbatim. Keep this
// file the single source of truth for those primitives so the per-
// plugin _.go files stay focused on their domain logic.
package pluginutil

import (
	"maps"
	"strconv"
	"strings"

	"github.com/mjun0812/github-metrics/internal/privacy"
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
// strings.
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

// ReadIntDefault returns ReadInt's value or def when the key is
// missing or unparsable.
func ReadIntDefault(in map[string]any, key string, def int) int {
	if n, ok := ReadInt(in, key); ok {
		return n
	}
	return def
}

// ReadBool parses in[key] into a bool via the same rules as Truthy.
// Missing/unparsable returns false.
func ReadBool(in map[string]any, key string) bool {
	return TruthyInput(in, key)
}

// ReadBoolDefault parses in[key] into a bool. Missing key returns def;
// a present but unparsable value also returns def (mirrors the legacy
// per-plugin behavior — a literal "off"/"no" string evaluates as
// !Truthy and therefore yields def, which matches upstream's
// "any unrecognized value means default" semantics).
func ReadBoolDefault(in map[string]any, key string, def bool) bool {
	v, ok := in[key]
	if !ok {
		return def
	}
	switch x := v.(type) {
	case bool:
		return x
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		switch s {
		case "true", "1", "yes":
			return true
		case "false", "0", "no":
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

// defaultIgnoredUsers is the users_ignored default, matching upstream's
// base plugin metadata.
var defaultIgnoredUsers = []string{
	"github-actions[bot]",
	"dependabot[bot]",
	"dependabot-preview[bot]",
	"actions-user",
	"action@github.com",
}

// ReadSkippedRepos reads a plugin's skipped repositories from in[key] and
// adds the global repositories_skipped list, as upstream does for every
// input that inherits repositories_skipped.
func ReadSkippedRepos(in map[string]any, key string) RepoSet {
	set := ReadRepoSet(in, key)
	maps.Copy(set, ReadRepoSet(in, "repositories_skipped"))
	return set
}

// ReadIgnoredUsers reads a plugin's ignored users (logins or commit
// emails) from in[key], lowercased, and adds the global users_ignored
// list, as upstream does for every input that inherits users_ignored.
// users_ignored falls back to defaultIgnoredUsers only when it is absent.
func ReadIgnoredUsers(in map[string]any, key string) map[string]struct{} {
	global := defaultIgnoredUsers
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

// RepoSkipped reports whether the repository shown as nameWithOwner is
// in set, as RepoSet.Has does, also matching a private repository named
// by its alias (privacy.Alias) under the names private recorded for it.
func RepoSkipped(private *privacy.Repos, nameWithOwner string, set RepoSet) bool {
	if len(set) == 0 {
		return false
	}
	if set.Has(nameWithOwner) {
		return true
	}
	for _, name := range private.Names(nameWithOwner) {
		if set.Has(name) {
			return true
		}
	}
	return false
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
