package plugins

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"sync"
	"time"

	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/githubhtml"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/render"
)

// Plugin is the contract every github-metrics data source implements.
type Plugin interface {
	Name() string
	Run(ctx context.Context, pc *PluginContext) (any, error)
}

// PluginContext groups everything a Run call needs. Engine constructs
// one per request and mutates Data only — every other field is treated
// as read-only by plugin code.
type PluginContext struct {
	Inputs     map[string]any
	Logger     *slog.Logger
	HTTPClient *httpx.Client
	REST       *githubapi.REST
	GraphQL    *githubapi.GraphQL
	Data       *Data
	Imports    PluginImports
	// Provider is the lazy + memoized fetcher introduced by #603.
	// Plugins call Provider.User(ctx) / Organization(ctx) /
	// Repositories(ctx) / CommitCalendar(ctx) instead of reading the
	// eagerly-populated Data.User / Data.Organization fields. Concrete
	// implementation lives in internal/dataprovider; the engine
	// constructs one per request after template validation.
	Provider Provider
	// Now is the run's clock. Plugins read the current time only from it.
	Now func() time.Time
	// HistoryClone clones the repositories whose history a plugin
	// analyzes.
	HistoryClone HistoryCloneFunc
	// Render carries the engine's renderer. Only the SVG -> PNG/JPEG
	// resize pipeline (engine.dispatch.go) consumes this field today;
	// plugins themselves never type-assert it. Tests inject a
	// *render.FakeRenderer to avoid running resvg.
	Render render.Renderer
}

// Provider is the contract the dataprovider implementation satisfies.
// It exposes the profile fetches (user / organization / repositories /
// contribution-calendar) every plugin shares so the eager Data fields
// can fade out in favour of a lazy, memoized accessor (#603).
//
// All methods are safe for concurrent use: the implementation collapses
// duplicate in-flight calls and caches both the first success and the
// first error forever, so callers can invoke them from every plugin
// goroutine without worrying about thundering herds. The returned
// pointers are read-only — mutation is not safe across plugins.
type Provider interface {
	Profile(ctx context.Context) (*Profile, error)
	User(ctx context.Context) (*User, error)
	// UserContributions returns User with the contribution totals and
	// recent calendar days filled in. They cost several queries, so
	// Profile and User leave them zero and only this call fetches them.
	UserContributions(ctx context.Context) (*User, error)
	// CachedUserContributions returns what UserContributions returned,
	// when it already succeeded, without fetching.
	CachedUserContributions() (*User, bool)
	// ContributedTo returns the user's repositoriesContributedTo total,
	// which Profile, User and UserContributions leave zero.
	ContributedTo(ctx context.Context) (int, error)
	// CachedContributedTo returns the ContributedTo total when a call
	// already fetched it, without fetching. A total GitHub could not
	// count, which ContributedTo reports as 0, is not returned.
	CachedContributedTo() (int, bool)
	// PublicOrganizations returns the logins of the organizations the
	// user is publicly a member of, sorted ignoring case. Private
	// memberships, which User.Organizations can count, are left out.
	PublicOrganizations(ctx context.Context) ([]string, error)
	// ProfilePage, AdvisoryCredits and StarredTopics return what
	// github.com pages of the user show and GitHub's APIs do not. Call
	// the first two, which are optional data, from a deferred fixup, and
	// only when pluginutil.UsesGitHubDotCom.
	ProfilePage(ctx context.Context) (*githubhtml.ProfilePage, error)
	// AdvisoryCredits returns the security advisories that credit the
	// user. When only part of them could be read, it returns the error
	// with that part.
	AdvisoryCredits(ctx context.Context) (*githubhtml.AdvisoryCredits, error)
	// StarredTopics returns the first page of the user's starred topics,
	// ordered by the page's sort parameter: stars, updated or created. It
	// fails when the page lists none.
	StarredTopics(ctx context.Context, sort string) ([]githubhtml.Topic, error)
	// CachedProfilePage returns the ProfilePage payload when a call
	// already fetched it, without fetching.
	CachedProfilePage() (*githubhtml.ProfilePage, bool)
	Organization(ctx context.Context) (*Organization, error)
	Repositories(ctx context.Context) ([]Repository, error)
	// ContributedRepositories returns the first limit repositories on
	// other accounts that the user committed to, most recently updated
	// first, private ones treated as Repositories treats them.
	ContributedRepositories(ctx context.Context, limit int) ([]Repository, error)
	// AllRepositories is Repositories with the forks that
	// repositories_forks leaves out.
	AllRepositories(ctx context.Context) ([]Repository, error)
	RepositorySummary(ctx context.Context) (*ComputedRepositories, error)
	// RefineRepositorySummary queues, once, the deferred fixups that
	// make the watcher and stargazer totals of RepositorySummary exact
	// and list its distinct watchers and stargazers. Call it only for an
	// output that shows those totals, as the fixups can cost many
	// requests.
	RefineRepositorySummary(ctx context.Context)
	CommitCalendar(ctx context.Context) (*ContributionCalendar, error)
	// CachedCommitCalendar returns the CommitCalendar payload when a
	// call already fetched it, without fetching.
	CachedCommitCalendar() (*ContributionCalendar, bool)
	// Events returns the first limit events, or all when limit <= 0, of the
	// account's public events feed in the order GitHub serves it:
	// /orgs/{login}/events for an organization, /users/{login}/events
	// otherwise. GitHub serves at most 300 events. The feed is not sorted
	// by CreatedAt and the API takes no ordering parameter, so callers
	// that need date order must sort.
	Events(ctx context.Context, limit int) ([]Event, error)
	// CachedEvents returns the events Events has fetched so far, in
	// feed order, without fetching. It reports false when no page was
	// fetched.
	CachedEvents() ([]Event, bool)
	// CommitFiles returns the files the commit sha of repo, the
	// repository of an event, changed. PushFiles returns those a
	// PushEvent without CommitSHAs changed and how many commits it
	// pushed. Each commit and each push is fetched once. The errors can
	// name a hidden repository's ID and commits, so callers word them
	// with Event.FetchError.
	CommitFiles(ctx context.Context, repo EventRepo, sha string) ([]ChangedFile, error)
	PushFiles(ctx context.Context, push Event) (files []ChangedFile, commits int, err error)
	// Repo returns the single repository payload for the M7 repository
	// template, or (nil, nil) when the Provider is not in repository mode.
	Repo(ctx context.Context) (*Repo, error)
	// CloneHidden clones the hidden repository of one that Repositories
	// or ContributedRepositories returned by passing its URL, which the plugin data does not carry,
	// to clone. clone sees the URL; the error CloneHidden returns names
	// the repository PrivateRepoLabel.
	CloneHidden(ctx context.Context, hidden *HiddenRepository, dst string, clone CloneFunc) (string, error)
	// Defer queues fixup to run once every plugin has collected its
	// data and before the output is rendered, so the API limits it may
	// exhaust cannot leave out data a plugin needs.
	Defer(fixup Fixup)
}

// FixupStage orders deferred fixups: every fixup of a stage runs before
// those of a later stage, also one queued by a running fixup.
type FixupStage int

const (
	// FixupMissingData fills in data the output shows that collection
	// left out.
	FixupMissingData FixupStage = iota
	// FixupRefinement makes data already shown more exact.
	FixupRefinement
)

// Fixup is a costly fetch Provider.Defer leaves until every plugin has
// collected its data. Fixups run one at a time, by Stage, then in the
// order they were queued. Run must leave the data it completes or
// refines valid when it fails or is cut short, and say so where that
// data is shown.
type Fixup struct {
	Name  string
	Stage FixupStage
	// Formats lists the output formats that show what the fixup
	// fetches; it is skipped for any other. Empty runs it for every
	// format.
	Formats []string
	Run     func(ctx context.Context)
}

// HistoryCloneFunc clones the repository at url, with its history,
// into dst and returns the clone's directory. With refs, the
// repository's other branches and its tags are fetched too, for a
// :commits range to name.
type HistoryCloneFunc func(ctx context.Context, dst, url string, refs bool) (string, error)

// CloneFunc clones the repository at url into dst and returns the
// clone's directory.
type CloneFunc func(ctx context.Context, dst, url string) (string, error)

// ProfileKind discriminates the union value carried by Profile.
type ProfileKind string

// ProfileKind values returned by Provider.Profile.
const (
	ProfileKindUser         ProfileKind = "user"
	ProfileKindOrganization ProfileKind = "organization"
)

// Profile is the discriminated union returned by Provider.Profile.
// Exactly one of User / Organization is non-nil; Kind matches the
// populated field. Callers that already know the expected kind should
// use Provider.User / Provider.Organization instead, which error out
// when the underlying account is the wrong kind.
type Profile struct {
	Kind         ProfileKind
	User         *User
	Organization *Organization
}

// ProfileWithContributions returns p.Profile, with the user's
// contribution totals filled in when the account is a user. When only the
// totals fail, it returns their error with the profile without them.
func ProfileWithContributions(ctx context.Context, p Provider) (*Profile, error) {
	prof, err := p.Profile(ctx)
	if err != nil || prof == nil || prof.Kind != ProfileKindUser {
		return prof, err
	}
	u, err := p.UserContributions(ctx)
	if err != nil {
		return prof, err
	}
	return &Profile{Kind: ProfileKindUser, User: u}, nil
}

// SectionRenderer is a plugin result that renders its own card
// section, as a WASM plugin's result does. Templates call it for the
// plugins Data.ExternalPlugins lists.
type SectionRenderer interface {
	// RenderSVG returns the section's SVG body and the height in px it
	// consumes. The template wraps the body in the section element that
	// clips it to the card width and that height.
	RenderSVG(ctx context.Context) (markup string, height int, err error)
	// RenderMarkdown returns the section's markdown, or ok false when
	// the plugin has no markdown form and is embedded as its SVG.
	RenderMarkdown(ctx context.Context) (body string, ok bool, err error)
}

// Publisher is a plugin result that gives the value the json output
// writes under plugins.<name> in place of its own fields.
type Publisher interface {
	Published() any
}

// PluginImports lets a plugin read another plugin's published result
// without depending on its package directly.
type PluginImports interface {
	Get(name string) (any, bool)
}

// staticImports is the trivial PluginImports that reads from Data.
type staticImports struct{ data *Data }

// Get implements PluginImports.
func (s staticImports) Get(name string) (any, bool) { return s.data.GetPlugin(name) }

// NewImports returns a PluginImports backed by the given Data.
func NewImports(d *Data) PluginImports { return staticImports{data: d} }

// Registry is the package-level plugin store. Concrete plugin packages
// call Register from their init() functions; the engine resolves
// plugins by name at runtime.
var (
	registryMu sync.RWMutex
	registry   = map[string]Plugin{}
)

// Register adds p to the registry. Duplicate names panic so that two
// init()s racing for the same plugin slug are caught at startup, not
// at request time.
func Register(p Plugin) {
	registryMu.Lock()
	defer registryMu.Unlock()
	name := p.Name()
	if name == "" {
		panic("plugins: Register called with empty name")
	}
	if _, ok := registry[name]; ok {
		panic(fmt.Sprintf("plugins: %q registered twice", name))
	}
	registry[name] = p
}

// Get returns the registered Plugin. The second return value reports
// presence so callers can distinguish "missing" from "registered but
// nil" (which is forbidden by the contract anyway).
func Get(name string) (Plugin, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	p, ok := registry[name]
	return p, ok
}

// Each iterates registered plugins in sort.Strings(name) order so test
// expectations stay deterministic. fn may return an error to stop.
func Each(fn func(name string, p Plugin) error) error {
	registryMu.RLock()
	keys := make([]string, 0, len(registry))
	for k := range registry {
		keys = append(keys, k)
	}
	clone := make(map[string]Plugin, len(registry))
	for k, v := range registry {
		clone[k] = v
	}
	registryMu.RUnlock()

	sort.Strings(keys)
	for _, k := range keys {
		if err := fn(k, clone[k]); err != nil {
			return err
		}
	}
	return nil
}

// TB matches the relevant subset of testing.TB so this file does not
// import "testing" at package level (which would pull the test
// runtime into production binaries).
type TB interface {
	Helper()
	Cleanup(func())
	Fatalf(format string, args ...any)
}

// RegisterForTest temporarily replaces the registry entry for p.Name()
// with p, calling t.Cleanup to restore the previous value (or remove
// the entry) once the test completes.
func RegisterForTest(t TB, p Plugin) {
	t.Helper()
	registryMu.Lock()
	prev, hadPrev := registry[p.Name()]
	registry[p.Name()] = p
	registryMu.Unlock()
	t.Cleanup(func() {
		registryMu.Lock()
		defer registryMu.Unlock()
		if hadPrev {
			registry[p.Name()] = prev
		} else {
			delete(registry, p.Name())
		}
	})
}

// Reset clears the registry. Intended for tests that need a clean
// slate; production code MUST NOT call it.
func Reset() {
	registryMu.Lock()
	defer registryMu.Unlock()
	registry = map[string]Plugin{}
}

// NextFixup removes from queue and returns the fixup to run next: the
// first queued of the earliest stage. ok is false when queue is empty.
func NextFixup(queue *[]Fixup) (fixup Fixup, ok bool) {
	if len(*queue) == 0 {
		return Fixup{}, false
	}
	next := 0
	for i, queued := range *queue {
		if queued.Stage < (*queue)[next].Stage {
			next = i
		}
	}
	fixup = (*queue)[next]
	*queue = slices.Delete(*queue, next, next+1)
	return fixup, true
}
