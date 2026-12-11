// Package privacy keeps the identity of private repositories out of
// everything a run outputs: rendered images, JSON, errors and logs.
//
// Where repository data is fetched, a private repository's name is
// replaced by an alias, built from its GitHub ID or from an ID the run
// makes up, so plugins never see the name. Repos records each name it
// replaces, so Text, Error and Logger can replace any that still
// reaches an output.
package privacy

import (
	"context"
	"crypto/rand"
	"log/slog"
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Mode is how private repositories are shown, as the
// config_private_repository_id input sets it.
type Mode string

const (
	// GitHubID shows a private repository under Alias of its GitHub
	// ID, without its owner.
	GitHubID Mode = "github_id"
	// Random shows a private repository under an alias the run
	// makes up for it (randomAlias), without its owner, and keeps its
	// GitHub ID out of every output.
	Random Mode = "random"
	// Slug shows a private repository under its name (owner/name).
	Slug Mode = "slug"
)

// ParseMode returns the mode value names, case ignored, and
// GitHubID for any other value.
func ParseMode(value string) Mode {
	trimmed := strings.TrimSpace(value)
	for _, mode := range []Mode{Slug, GitHubID, Random} {
		if strings.EqualFold(trimmed, string(mode)) {
			return mode
		}
	}
	return GitHubID
}

const aliasPrefix = "(private"

// Alias is the name a private repository is shown under: its GitHub ID,
// which the API resolves only for those with access to the repository.
// Repos.Name gives a repository GitHub gave no ID for a randomAlias
// instead; Alias("") is "(private)", for a nil Repos, which cannot.
func Alias(id string) string {
	if id == "" {
		return aliasPrefix + ")"
	}
	return aliasPrefix + " " + id + ")"
}

// randomAlias is the alias of a repository under Random, and of one
// GitHub gave no ID for under GitHubID: "(private #<id>)", id being a
// random number, a tracking ID. The "#" marks an ID that means nothing
// outside the run.
func randomAlias(id string) string {
	return aliasPrefix + " #" + id + ")"
}

// randomIDMin and randomIDSpan bound a randomAlias ID: a nine-digit
// number, from 100000000 to 999999999, far above the sizes, coordinates
// and counts an output holds, and within a 32-bit integer for a JSON
// number field.
const (
	randomIDMin  = 100_000_000
	randomIDSpan = 900_000_000
)

// newRandomID returns a random randomAlias ID.
func newRandomID() string {
	number, err := rand.Int(rand.Reader, big.NewInt(randomIDSpan))
	if err != nil {
		panic("privacy: no random source: " + err.Error())
	}
	return strconv.FormatInt(randomIDMin+number.Int64(), 10)
}

// IsAlias reports whether name is an alias.
func IsAlias(name string) bool {
	return strings.HasPrefix(name, aliasPrefix)
}

// aliasRun matches any alias anywhere in a text: Alias or randomAlias.
var aliasRun = regexp.MustCompile(`\(private(?: #?[0-9]+)?\)`)

// ContainsAlias reports whether text names a private repository by its
// alias anywhere in it, as a diagnostic about one does.
func ContainsAlias(text string) bool {
	return aliasRun.MatchString(text)
}

// Repos records the private repositories of one run. A nil *Repos
// redacts without recording. Safe for concurrent use.
type Repos struct {
	mode Mode

	mu        sync.RWMutex
	aliases   map[string]string   // lower-cased owner/name → alias
	names     map[string][]string // alias → lower-cased owner/names
	cloneURLs map[string]string   // alias → clone URL
	// private holds the lower-cased owner/name of each private
	// repository met, in every mode, Slug included.
	private map[string]struct{}
	// idAliases maps a GitHub ID to its repository's alias under
	// Random, so Text replaces the ID.
	idAliases map[string]string
	// randomIDs holds the randomAlias IDs given, to keep them apart.
	randomIDs map[string]struct{}
	// jsonPrivate is set when the JSON output keeps the entries of
	// private repositories (SetJSONPrivate).
	jsonPrivate bool
	// logger receives the report of a GitHub ID found where none is
	// expected (SetLogger).
	logger *slog.Logger
}

// SetLogger sets the logger that replace reports an unexpected GitHub
// ID to. It must not be one Logger returned, which passes its records
// through replace.
func (repos *Repos) SetLogger(logger *slog.Logger) {
	if repos == nil {
		return
	}
	repos.mu.Lock()
	repos.logger = logger
	repos.mu.Unlock()
}

// SetJSONPrivate sets whether the JSON output keeps the entries of
// private repositories, as the plugin_repositories_indepth_json_private
// input says.
func (repos *Repos) SetJSONPrivate(include bool) {
	if repos == nil {
		return
	}
	repos.mu.Lock()
	repos.jsonPrivate = include
	repos.mu.Unlock()
}

// JSONPrivate reports whether the JSON output keeps the entries of
// private repositories; false for a nil Repos.
func (repos *Repos) JSONPrivate() bool {
	if repos == nil {
		return false
	}
	repos.mu.RLock()
	defer repos.mu.RUnlock()
	return repos.jsonPrivate
}

// New returns the record of a run that shows private repositories as
// mode says.
func New(mode Mode) *Repos {
	return &Repos{
		mode:      mode,
		aliases:   map[string]string{},
		names:     map[string][]string{},
		cloneURLs: map[string]string{},
		private:   map[string]struct{}{},
		idAliases: map[string]string{},
		randomIDs: map[string]struct{}{},
	}
}

// Mode returns how the run shows private repositories.
func (repos *Repos) Mode() Mode {
	if repos == nil {
		return GitHubID
	}
	return repos.mode
}

// Name returns the name to show for a repository: nameWithOwner for a
// public repository or under Slug, otherwise its alias, recording
// nameWithOwner so Text replaces it wherever it appears. Under
// GitHubID the alias is Alias(id), or a new randomAlias when GitHub
// gave no ID; under Random it is a new randomAlias. A
// repository keeps the alias it was first given, so it is shown the
// same way throughout the run even when its ID comes only later. Every
// private repository is recorded as private, under Slug too, for
// IsPrivate.
func (repos *Repos) Name(nameWithOwner, id string, private bool) string {
	if !private {
		return nameWithOwner
	}
	if repos == nil {
		return Alias(id)
	}
	if nameWithOwner == "" {
		if repos.mode == Slug {
			return nameWithOwner
		}
		if repos.mode == Random {
			return Alias("")
		}
		return Alias(id)
	}
	key := strings.ToLower(nameWithOwner)
	repos.mu.Lock()
	defer repos.mu.Unlock()
	repos.private[key] = struct{}{}
	if repos.mode == Slug {
		return nameWithOwner
	}
	if alias, recorded := repos.aliases[key]; recorded {
		repos.recordID(id, alias)
		return alias
	}
	alias := repos.newAlias(id)
	repos.aliases[key] = alias
	repos.names[alias] = append(repos.names[alias], key)
	repos.recordID(id, alias)
	return alias
}

// newAlias returns the alias of a repository met for the first time.
// The caller holds repos.mu.
func (repos *Repos) newAlias(id string) string {
	if repos.mode != Random && id != "" {
		return Alias(id)
	}
	for {
		random := newRandomID()
		if _, taken := repos.randomIDs[random]; !taken {
			repos.randomIDs[random] = struct{}{}
			return randomAlias(random)
		}
	}
}

// recordID records, under Random, that the GitHub ID id is shown
// as alias. The caller holds repos.mu.
func (repos *Repos) recordID(id, alias string) {
	if repos.mode == Random && id != "" {
		repos.idAliases[id] = alias
	}
}

// IsPrivate reports whether name, as shown, is a private repository:
// an alias, or under Slug the name of one Name recorded.
func (repos *Repos) IsPrivate(name string) bool {
	if IsAlias(name) {
		return true
	}
	if repos == nil {
		return false
	}
	repos.mu.RLock()
	defer repos.mu.RUnlock()
	_, private := repos.private[strings.ToLower(name)]
	return private
}

// MentionsPrivate reports whether text names a private repository: by
// an alias, or by a name Name recorded as private, in any form
// replaceRuns or replaceOtherForms replaces.
func (repos *Repos) MentionsPrivate(text string) bool {
	if ContainsAlias(text) {
		return true
	}
	if repos == nil {
		return false
	}
	repos.mu.RLock()
	defer repos.mu.RUnlock()
	if len(repos.private) == 0 {
		return false
	}
	for _, run := range pathRun.FindAllString(text, -1) {
		segments := strings.Split(run, "/")
		for idx := 0; idx+1 < len(segments); idx++ {
			name := strings.TrimSuffix(strings.TrimRight(segments[idx+1], "."), ".git")
			if _, private := repos.private[strings.ToLower(segments[idx]+"/"+name)]; private {
				return true
			}
		}
	}
	// The other forms replaceOtherForms replaces.
	lower := asciiLower(text)
	for key := range repos.private {
		owner, name, _ := strings.Cut(key, "/")
		if !strings.Contains(lower, owner) || !strings.Contains(lower, name) {
			continue
		}
		if len(otherForms(text, owner, name, false)) > 0 {
			return true
		}
	}
	return false
}

// Names returns the names recorded under alias, for matching it against
// names the user listed, such as a list of repositories to skip.
func (repos *Repos) Names(alias string) []string {
	if repos == nil || !IsAlias(alias) {
		return nil
	}
	repos.mu.RLock()
	defer repos.mu.RUnlock()
	return slices.Clone(repos.names[alias])
}

// SetCloneURL records the URL that clones the repository shown under
// alias, for a plugin that analyzes its files. An alias without an ID,
// which several repositories can share, records nothing.
func (repos *Repos) SetCloneURL(alias, url string) {
	if repos == nil || url == "" || alias == Alias("") || !IsAlias(alias) {
		return
	}
	repos.mu.Lock()
	repos.cloneURLs[alias] = url
	repos.mu.Unlock()
}

// CloneURL returns the URL SetCloneURL recorded for alias, or "".
func (repos *Repos) CloneURL(alias string) string {
	if repos == nil {
		return ""
	}
	repos.mu.RLock()
	defer repos.mu.RUnlock()
	return repos.cloneURLs[alias]
}

// pathRun matches a run of path segments, such as owner/name or
// https://github.com/owner/name.git/info/refs from "github.com" on.
var pathRun = regexp.MustCompile(`[A-Za-z0-9._-]+(?:/[A-Za-z0-9._-]+)+`)

// jsonRun matches pathRun, or a JSON escape sequence (`\n`, `\u003c`),
// which is matched whole so the characters after it start a new run.
var jsonRun = regexp.MustCompile(`\\(?:u[0-9A-Fa-f]{4}|.)|` + pathRun.String())

// Text returns text with every recorded private repository name
// replaced by its alias. Only a whole name is replaced, alone or as two
// segments of a path, so a public octocat/foobar keeps its name when
// octocat/foo is private; full stops after it, as at the end of a
// sentence, are kept after the alias. Under Random the GitHub ID of
// a recorded repository in a REST path, as in /repositories/<id>/, is
// replaced by its alias too.
func (repos *Repos) Text(text string) string {
	return repos.replace(pathRun, text, nil)
}

// JSON returns encoded JSON with every recorded private repository name
// in it replaced by its alias, as Text does. A name right after an
// escaped character, as in "\nalice/pay" or "\u003calice/pay" (the
// encoding of "<alice/pay"), is replaced too.
func (repos *Repos) JSON(text string) string {
	return repos.replace(jsonRun, text, &jsonScan{})
}

// replace replaces the recorded names in the runs of text that runs
// matches; a run that starts with a backslash is a JSON escape, kept.
// Under Random it then replaces every other occurrence of a recorded
// GitHub ID (replaceStrayIDs), and logs at info level that it did, as an
// ID is expected only in a REST path. The base64 payload of a data URI,
// such as an inlined image, is left as it is (dataURIRun): a name or ID
// can occur in it only by chance. scan is set for a JSON text, so a
// stray ID that is a JSON number becomes a number (replaceStrayIDs).
func (repos *Repos) replace(runs *regexp.Regexp, text string, scan *jsonScan) string {
	if repos == nil || repos.mode == Slug {
		return text
	}
	repos.mu.RLock()
	if len(repos.aliases) == 0 {
		repos.mu.RUnlock()
		return text
	}
	var out strings.Builder
	loose, strays, last := 0, 0, 0
	redact := func(piece string) {
		named, looseCount := repos.replaceOtherForms(repos.replaceRuns(runs, piece), scan != nil)
		replaced, strayCount := repos.replaceStrayIDs(named, scan)
		out.WriteString(replaced)
		loose, strays = loose+looseCount, strays+strayCount
	}
	for _, bounds := range dataURIRun.FindAllStringIndex(text, -1) {
		redact(text[last:bounds[0]])
		out.WriteString(text[bounds[0]:bounds[1]])
		last = bounds[1]
	}
	redact(text[last:])
	logger := repos.logger
	repos.mu.RUnlock()
	if loose > 0 && logger != nil {
		logger.Info("privacy: a private repository's owner and name were found in an unexpected form and redacted; please report this as a software issue so the form is supported",
			"count", loose)
	}
	if strays > 0 && logger != nil {
		logger.Info("privacy: a private repository's ID was found in an unexpected place and redacted; please report this as a software issue",
			"count", strays)
	}
	return out.String()
}

// nameForm is where otherForms found a private repository in a text:
// text[start:end], and whether its owner and name are apart (loose).
type nameForm struct {
	start, end int
	loose      bool
}

// otherForms returns where text holds the repository owner/name, both
// lower-cased, in a form replaceRuns does not replace, in order and
// without overlap:
//   - owner%2Fname, its "/" percent-encoded, which is expected;
//   - the owner and the name apart (loose), which is not: within one run
//     of text without white space, quotes or markup, the name coming
//     right after a character an owner or name is not made of, as in
//     "owner:name", "owner\/name" or "owner/tree/main/name".
//
// The owner and the name must each be whole: the owner has no name
// character (isNameChar) before it, and the name none after it but
// full stops ending a sentence. What is before or after a form is not
// part of it, so it can be part of the next one, as the space in
// "owner:name owner:name". In a JSON text (json set) a form right after
// a backslash that escapes its first character is not one, so no
// escape is left before an alias.
func otherForms(text, owner, name string, json bool) []nameForm {
	lower := asciiLower(text)
	var forms []nameForm
	for pos := 0; pos < len(text); {
		idx := strings.Index(lower[pos:], owner)
		if idx < 0 {
			break
		}
		start := pos + idx
		pos = start + 1
		if !startsName(text, start, json) {
			continue
		}
		afterOwner := start + len(owner)
		if encoded := "%2f" + name; strings.HasPrefix(lower[afterOwner:], encoded) &&
			endsName(text, afterOwner+len(encoded)) {
			forms = append(forms, nameForm{start: start, end: afterOwner + len(encoded)})
			pos = afterOwner + len(encoded)
			continue
		}
		for cur := afterOwner + 1; cur <= len(text); cur++ {
			separator := text[cur-1]
			if isRunBreak(separator) {
				break
			}
			if !isNameChar(separator) && strings.HasPrefix(lower[cur:], name) && endsName(text, cur+len(name)) {
				forms = append(forms, nameForm{start: start, end: cur + len(name), loose: true})
				pos = cur + len(name)
				break
			}
		}
	}
	return forms
}

// startsName reports whether an owner or name can start at text[start]:
// no name character is before it. In a JSON text (json set) that is the
// character a JSON escape before it stands for, as "\n" or "\u003c",
// and text[start] must not be escaped itself, by a backslash that is
// not escaped.
func startsName(text string, start int, json bool) bool {
	if start == 0 {
		return true
	}
	if !json {
		return !isNameChar(text[start-1])
	}
	if text[start-1] == '\\' && !isEscaped(text, start-1) {
		return false
	}
	const unicodeEscape = len(`\u0000`)
	if start >= unicodeEscape && text[start-unicodeEscape] == '\\' && text[start-unicodeEscape+1] == 'u' &&
		!isEscaped(text, start-unicodeEscape) {
		if code, err := strconv.ParseUint(text[start-unicodeEscape+2:start], 16, 16); err == nil {
			return code > 0x7f || !isNameChar(byte(code))
		}
	}
	if start >= 2 && text[start-2] == '\\' && strings.IndexByte(`"\/bfnrt`, text[start-1]) >= 0 &&
		!isEscaped(text, start-2) {
		return true
	}
	return !isNameChar(text[start-1])
}

// isEscaped reports whether the backslash at text[idx] is escaped: an
// odd number of backslashes is right before it.
func isEscaped(text string, idx int) bool {
	backslashes := 0
	for idx--; idx >= 0 && text[idx] == '\\'; idx-- {
		backslashes++
	}
	return backslashes%2 == 1
}

// endsName reports whether an owner or name can end at text[end]: what
// follows it, past any full stops, is not a name character.
func endsName(text string, end int) bool {
	for end < len(text) && text[end] == '.' {
		end++
	}
	return end == len(text) || !isNameChar(text[end])
}

// isNameChar reports whether char can be part of an owner or a
// repository name.
func isNameChar(char byte) bool {
	return isDigit(char) || char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' ||
		char == '.' || char == '_' || char == '-'
}

// isRunBreak reports whether char ends the run of text a loose form is
// looked for in: white space, a quote or markup.
func isRunBreak(char byte) bool {
	return strings.IndexByte(" \t\n\r\f\v\"'<>", char) >= 0
}

// asciiLower returns text with its ASCII letters lower-cased, its
// length kept, so an index into it is one into text.
func asciiLower(text string) string {
	lowered := []byte(text)
	for idx, char := range lowered {
		if char >= 'A' && char <= 'Z' {
			lowered[idx] = char + 'a' - 'A'
		}
	}
	return string(lowered)
}

// replaceOtherForms returns text with each recorded private repository
// found in a form replaceRuns does not replace (otherForms) replaced by
// its alias, and how many of those were loose, so replace reports them.
// A repository is looked for only when text holds both its owner and
// its name. json is set for a JSON text. The caller holds repos.mu.
func (repos *Repos) replaceOtherForms(text string, json bool) (string, int) {
	loose := 0
	for key, alias := range repos.aliases {
		owner, name, _ := strings.Cut(key, "/")
		lower := asciiLower(text)
		if !strings.Contains(lower, owner) || !strings.Contains(lower, name) {
			continue
		}
		forms := otherForms(text, owner, name, json)
		if len(forms) == 0 {
			continue
		}
		var out strings.Builder
		last := 0
		for _, form := range forms {
			out.WriteString(text[last:form.start])
			out.WriteString(alias)
			last = form.end
			if form.loose {
				loose++
			}
		}
		out.WriteString(text[last:])
		text = out.String()
	}
	return text, loose
}

// replaceRuns replaces the recorded names, and under Random the GitHub
// IDs in REST paths, in the runs of text that runs matches. The caller
// holds repos.mu.
func (repos *Repos) replaceRuns(runs *regexp.Regexp, text string) string {
	return runs.ReplaceAllStringFunc(text, func(run string) string {
		if strings.HasPrefix(run, `\`) {
			return run
		}
		segments := strings.Split(run, "/")
		out := make([]string, 0, len(segments))
		for idx := 0; idx < len(segments); idx++ {
			if idx+1 < len(segments) && segments[idx] == "repositories" {
				if alias, ok := repos.idAliases[segments[idx+1]]; ok {
					out = append(out, segments[idx], alias)
					idx++
					continue
				}
			}
			if idx+1 < len(segments) {
				if alias, ok := repos.alias(segments[idx], segments[idx+1]); ok {
					out = append(out, alias)
					idx++
					continue
				}
			}
			out = append(out, segments[idx])
		}
		return strings.Join(out, "/")
	})
}

// dataURIRun matches a base64 data URI, such as an inlined image.
var dataURIRun = regexp.MustCompile(`data:[^,;\s"'<>]*(?:;[^,;\s"'<>]*)*;base64,[A-Za-z0-9+/]*=*`)

// jsonScan follows a JSON text through the pieces replace hands to
// replaceStrayIDs in turn: whether the scan is inside a string, and
// right after a backslash in one. What replace leaves out between the
// pieces, a data URI, and the aliases replaceRuns writes hold no quote
// or backslash, so they do not change it.
type jsonScan struct {
	inString bool
	escaped  bool
}

// step follows the JSON text past char.
func (scan *jsonScan) step(char byte) {
	switch {
	case !scan.inString:
		scan.inString = char == '"'
	case scan.escaped:
		scan.escaped = false
	case char == '\\':
		scan.escaped = true
	case char == '"':
		scan.inString = false
	}
}

// replaceStrayIDs returns text with every complete integer, a run of
// digits with no digit before or after it, that is a recorded GitHub ID
// replaced under Random, whatever is next to it other than a digit, as
// in "a42" or "42.0", and how many it replaced; a longer integer, as
// 420 for the ID 42, is kept. The ID is replaced by its alias, or in a
// JSON text (scan set) outside a string, where it is a number, by the
// alias's tracking number alone, so the JSON stays valid and the field
// a number. The aliases in text are left as they are. The caller holds
// repos.mu.
func (repos *Repos) replaceStrayIDs(text string, scan *jsonScan) (string, int) {
	if repos.mode != Random || len(repos.idAliases) == 0 {
		return text, 0
	}
	aliases := aliasRun.FindAllStringIndex(text, -1)
	strays := 0
	var out strings.Builder
	for idx := 0; idx < len(text); {
		if len(aliases) > 0 && idx == aliases[0][0] {
			out.WriteString(text[idx:aliases[0][1]])
			idx = aliases[0][1]
			aliases = aliases[1:]
			continue
		}
		char := text[idx]
		// The hex digits of a JSON "\uXXXX" escape are not a number.
		if scan != nil && scan.inString && !scan.escaped && char == '\\' &&
			idx+len(`\u0000`) <= len(text) && text[idx+1] == 'u' {
			out.WriteString(text[idx : idx+len(`\u0000`)])
			idx += len(`\u0000`)
			continue
		}
		if !isDigit(char) {
			if scan != nil {
				scan.step(char)
			}
			out.WriteByte(char)
			idx++
			continue
		}
		end := idx + 1
		for end < len(text) && isDigit(text[end]) {
			end++
		}
		number := text[idx:end]
		if scan != nil {
			scan.escaped = false
		}
		if alias, recorded := repos.idAliases[number]; recorded {
			strays++
			if scan != nil && !scan.inString {
				number = trackingNumber(alias)
			} else {
				number = alias
			}
		}
		out.WriteString(number)
		idx = end
	}
	return out.String(), strays
}

// trackingNumber returns the random number of a randomAlias.
func trackingNumber(alias string) string {
	return strings.TrimSuffix(strings.TrimPrefix(alias, aliasPrefix+" #"), ")")
}

func isDigit(char byte) bool {
	return char >= '0' && char <= '9'
}

// alias returns the alias of the repository owner/name, where name may
// end in ".git" and in full stops that follow it in a sentence, which
// are kept after the alias. The caller holds repos.mu.
func (repos *Repos) alias(owner, name string) (string, bool) {
	if alias, ok := repos.aliases[strings.ToLower(owner+"/"+strings.TrimSuffix(name, ".git"))]; ok {
		return alias, true
	}
	trimmed := strings.TrimRight(name, ".")
	if trimmed == name || trimmed == "" {
		return "", false
	}
	alias, ok := repos.aliases[strings.ToLower(owner+"/"+strings.TrimSuffix(trimmed, ".git"))]
	return alias + name[len(trimmed):], ok
}

// Error returns err with its message passed through Text. errors.Is and
// errors.As still see err.
func (repos *Repos) Error(err error) error {
	if err == nil || repos == nil || repos.mode == Slug {
		return err
	}
	if redacted, ok := err.(*redactedError); ok && redacted.repos == repos {
		return err
	}
	return &redactedError{err: err, repos: repos}
}

// ReplaceMessage returns original with safeMessage shown in place of
// its message while names are hidden, in every mode but Slug. It is for
// an error whose message may name a repository before it is known
// whether that repository is private, so before Text can replace the
// name: original keeps the full message, and safeMessage, which must
// not name a repository, is what Error returns. errors.Is and errors.As
// still see original, so it is retried or reported as an input error
// as original would be. Under Slug it returns original, its message
// shown in full. No repos is GitHubID, as for Mode and Name: unlike
// Text, which replaces only the names Name recorded, it needs nothing
// recorded.
func (repos *Repos) ReplaceMessage(original error, safeMessage string) error {
	if original == nil || repos.Mode() == Slug {
		return original
	}
	return &replacedMessageError{original: original, safeMessage: safeMessage}
}

// replacedMessageError is an error shown by safeMessage, wrapping the
// original error whose message it replaces.
type replacedMessageError struct {
	original    error
	safeMessage string
}

func (replaced *replacedMessageError) Error() string { return replaced.safeMessage }

func (replaced *replacedMessageError) Unwrap() error { return replaced.original }

type redactedError struct {
	err   error
	repos *Repos
}

func (redacted *redactedError) Error() string { return redacted.repos.Text(redacted.err.Error()) }

func (redacted *redactedError) Unwrap() error { return redacted.err }

// Logger returns logger with each record's message and attributes
// passed through Text.
func (repos *Repos) Logger(logger *slog.Logger) *slog.Logger {
	if logger == nil || repos == nil || repos.mode == Slug {
		return logger
	}
	return slog.New(&handler{next: logger.Handler(), repos: repos})
}

// handler passes records through Repos.Text when they are written, so
// a name recorded after With is redacted too: the attributes and groups
// of With and WithGroup are kept, and applied to next at each record.
type handler struct {
	next  slog.Handler
	repos *Repos
	// scopes holds the With attributes and WithGroup names, in order;
	// a scope with a group name holds no attributes.
	scopes []scope
}

type scope struct {
	attrs []slog.Attr
	group string
}

func (wrapped *handler) Enabled(ctx context.Context, level slog.Level) bool {
	return wrapped.next.Enabled(ctx, level)
}

func (wrapped *handler) Handle(ctx context.Context, record slog.Record) error {
	next := wrapped.next
	for _, current := range wrapped.scopes {
		if current.group != "" {
			next = next.WithGroup(current.group)
			continue
		}
		redacted := make([]slog.Attr, len(current.attrs))
		for idx, attr := range current.attrs {
			redacted[idx] = wrapped.attr(attr)
		}
		next = next.WithAttrs(redacted)
	}
	out := slog.NewRecord(record.Time, record.Level, wrapped.repos.Text(record.Message), record.PC)
	record.Attrs(func(attr slog.Attr) bool {
		out.AddAttrs(wrapped.attr(attr))
		return true
	})
	return next.Handle(ctx, out)
}

func (wrapped *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	if len(attrs) == 0 {
		return wrapped
	}
	return wrapped.with(scope{attrs: slices.Clone(attrs)})
}

func (wrapped *handler) WithGroup(name string) slog.Handler {
	if name == "" {
		return wrapped
	}
	return wrapped.with(scope{group: name})
}

func (wrapped *handler) with(added scope) *handler {
	return &handler{next: wrapped.next, repos: wrapped.repos, scopes: append(slices.Clip(wrapped.scopes), added)}
}

func (wrapped *handler) attr(attr slog.Attr) slog.Attr {
	value := attr.Value.Resolve()
	switch value.Kind() {
	case slog.KindString:
		return slog.String(attr.Key, wrapped.repos.Text(value.String()))
	case slog.KindGroup:
		group := value.Group()
		redacted := make([]any, len(group))
		for idx, member := range group {
			redacted[idx] = wrapped.attr(member)
		}
		return slog.Group(attr.Key, redacted...)
	case slog.KindAny:
		if err, ok := value.Any().(error); ok && err != nil {
			return slog.String(attr.Key, wrapped.repos.Text(err.Error()))
		}
		if stringer, ok := value.Any().(interface{ String() string }); ok {
			return slog.String(attr.Key, wrapped.repos.Text(stringer.String()))
		}
	}
	return attr
}
