// Package privacy keeps the names of private repositories out of
// everything a run outputs: rendered images, JSON, errors and logs.
//
// Where repository data is fetched, a private repository's name is
// replaced by an alias built from its GitHub ID, so plugins never see
// the name. Repos records each name it replaces, so Text, Error and
// Logger can replace any that still reaches an output.
package privacy

import (
	"context"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

// Mode is how private repositories are shown, as the
// config_private_repositories input sets it.
type Mode string

const (
	// Redact shows a private repository under Alias of its ID.
	Redact Mode = "redact"
	// Show shows a private repository under its name.
	Show Mode = "show"
	// Omit shows a private repository under Alias of its ID, and leaves
	// its own entries out of the JSON output.
	Omit Mode = "omit"
)

// ParseMode returns the mode value names, Redact for any other value.
func ParseMode(value string) Mode {
	switch mode := Mode(strings.ToLower(strings.TrimSpace(value))); mode {
	case Show, Omit:
		return mode
	}
	return Redact
}

const aliasPrefix = "(private"

// Alias is the name a private repository is shown under: its GitHub ID,
// which the API resolves only for those with access to the repository.
// Repos.Name numbers a repository GitHub gave no ID for instead
// (numberedAlias); Alias("") is "(private)", for a nil Repos, which
// cannot number them.
func Alias(id string) string {
	if id == "" {
		return aliasPrefix + ")"
	}
	return aliasPrefix + " " + id + ")"
}

// numberedAlias is the alias of the number'th repository of a run that
// GitHub gave no ID for: "(private #<number>)". The number is the order
// in which the run met it, and means nothing outside the run.
func numberedAlias(number int) string {
	return aliasPrefix + " #" + strconv.Itoa(number) + ")"
}

// IsAlias reports whether name is an Alias.
func IsAlias(name string) bool {
	return strings.HasPrefix(name, aliasPrefix)
}

// Repos records the private repositories of one run. A nil *Repos
// redacts without recording. Safe for concurrent use.
type Repos struct {
	mode Mode

	mu        sync.RWMutex
	aliases   map[string]string   // lower-cased owner/name → alias
	names     map[string][]string // alias → lower-cased owner/names
	cloneURLs map[string]string   // alias → clone URL
	// numbered counts the numberedAlias aliases given.
	numbered int
}

// New returns the record of a run that shows private repositories as
// mode says.
func New(mode Mode) *Repos {
	return &Repos{mode: mode, aliases: map[string]string{}, names: map[string][]string{}, cloneURLs: map[string]string{}}
}

// Mode returns how the run shows private repositories.
func (repos *Repos) Mode() Mode {
	if repos == nil {
		return Redact
	}
	return repos.mode
}

// Name returns the name to show for a repository: nameWithOwner for a
// public repository or under Show, otherwise Alias(id), recording
// nameWithOwner so Text replaces it wherever it appears. A repository
// keeps the alias it was first given, so it is shown the same way
// throughout the run even when its ID comes only later; one GitHub gave
// no ID for is given the next numberedAlias, so each has an alias of
// its own.
func (repos *Repos) Name(nameWithOwner, id string, private bool) string {
	if !private || repos.Mode() == Show {
		return nameWithOwner
	}
	if repos == nil || nameWithOwner == "" {
		return Alias(id)
	}
	key := strings.ToLower(nameWithOwner)
	repos.mu.Lock()
	defer repos.mu.Unlock()
	if alias, recorded := repos.aliases[key]; recorded {
		return alias
	}
	alias := Alias(id)
	if id == "" {
		repos.numbered++
		alias = numberedAlias(repos.numbered)
	}
	repos.aliases[key] = alias
	repos.names[alias] = append(repos.names[alias], key)
	return alias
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
	if repos == nil || url == "" || alias == Alias("") {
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
// sentence, are kept after the alias.
func (repos *Repos) Text(text string) string {
	return repos.replace(pathRun, text)
}

// JSON returns encoded JSON with every recorded private repository name
// in it replaced by its alias, as Text does. A name right after an
// escaped character, as in "\nalice/pay" or "\u003calice/pay" (the
// encoding of "<alice/pay"), is replaced too.
func (repos *Repos) JSON(text string) string {
	return repos.replace(jsonRun, text)
}

// replace replaces the recorded names in the runs of text that runs
// matches; a run that starts with a backslash is a JSON escape, kept.
func (repos *Repos) replace(runs *regexp.Regexp, text string) string {
	if repos == nil || repos.mode == Show {
		return text
	}
	repos.mu.RLock()
	defer repos.mu.RUnlock()
	if len(repos.aliases) == 0 {
		return text
	}
	return runs.ReplaceAllStringFunc(text, func(run string) string {
		if strings.HasPrefix(run, `\`) {
			return run
		}
		segments := strings.Split(run, "/")
		out := make([]string, 0, len(segments))
		for idx := 0; idx < len(segments); idx++ {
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
	if err == nil || repos == nil || repos.mode == Show {
		return err
	}
	return &redactedError{err: err, repos: repos}
}

type redactedError struct {
	err   error
	repos *Repos
}

func (redacted *redactedError) Error() string { return redacted.repos.Text(redacted.err.Error()) }

func (redacted *redactedError) Unwrap() error { return redacted.err }

// Logger returns logger with each record's message and attributes
// passed through Text.
func (repos *Repos) Logger(logger *slog.Logger) *slog.Logger {
	if logger == nil || repos == nil || repos.mode == Show {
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
