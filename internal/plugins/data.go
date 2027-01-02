// Package plugins defines the plugin contract that every github-metrics
// data source implements, together with the in-memory Data structure
// the engine builds up as it executes plugins. Concrete plugins live in
// internal/plugins/<name>/; the orchestration that walks them lives in
// internal/plugins/core/.
package plugins

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/mjun0812/github-metrics/internal/locale"
)

// AccountKind is the high-level shape of the account the engine is
// rendering metrics for. The base plugin branches on this value.
type AccountKind string

// AccountKind values the engine branches on when deciding which plugin
// dispatch path to take (user / organization / repository).
const (
	AccountUser         AccountKind = "user"
	AccountOrganization AccountKind = "organization"
	AccountRepository   AccountKind = "repository"
)

// Data is the central state object passed through engine.Compute. The
// base plugin populates User; core fills Config and zero-initializes
// Computed; downstream plugins append their results under Plugins.
//
// The structure is intentionally minimal in M1: fields land
// incrementally as later phases need them. Access is goroutine-safe
// through the embedded mutex.
type Data struct {
	mu sync.RWMutex

	Account      AccountKind
	User         *User
	Organization *Organization
	Repo         *Repo // M7: populated when AccountKind == AccountRepository; nil otherwise. Guarded by mu when accessed off the base-plugin goroutine — use RepoRef.
	Config       ComputedConfig
	Computed     Computed
	Plugins      map[string]any
	Errors       []error

	// external lists, in run order, the plugins that are not in the
	// registry, such as WASM plugins, whose results are in Plugins.
	external []string
}

// RepoRef returns a goroutine-safe snapshot of d.Repo. nil when the
// engine did not request the repository template (M2/M4 classic flow)
// or when the base plugin's repository fetch failed. Callers must not
// mutate the returned *Repo — the M7 contract treats it as
// write-once-read-many.
func (d *Data) RepoRef() *Repo {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.Repo
}

// SetRepo stores the resolved repository payload. Goroutine-safe;
// intended to be called once by the base plugin before plugin
// dispatch fans out.
func (d *Data) SetRepo(r *Repo) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Repo = r
}

// NewData returns a zero-value Data with the Plugins map initialised.
func NewData() *Data {
	return &Data{Plugins: map[string]any{}}
}

// SetPlugin stores result under name. Goroutine-safe.
func (d *Data) SetPlugin(name string, result any) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.Plugins == nil {
		d.Plugins = map[string]any{}
	}
	d.Plugins[name] = result
}

// GetPlugin returns the entry under name, if any.
func (d *Data) GetPlugin(name string) (any, bool) {
	d.mu.RLock()
	defer d.mu.RUnlock()
	v, ok := d.Plugins[name]
	return v, ok
}

// AddExternalPlugin records name as a plugin outside the registry,
// such as a WASM plugin, whose result SetPlugin stores. Templates
// render external plugins after the registered ones, in the order they
// were added. Goroutine-safe.
func (d *Data) AddExternalPlugin(name string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.external = append(d.external, name)
}

// ExternalPlugins returns a copy of the names AddExternalPlugin
// recorded, in the order they were added. Goroutine-safe.
func (d *Data) ExternalPlugins() []string {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return slices.Clone(d.external)
}

// AppendError records a non-fatal error. Goroutine-safe.
func (d *Data) AppendError(err error) {
	if err == nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Errors = append(d.Errors, err)
}

// SnapshotErrors returns a copy of the currently recorded non-fatal
// errors. Goroutine-safe; the returned slice is independent of d.Errors
// so callers can extend or sort it without affecting future appenders.
func (d *Data) SnapshotErrors() []error {
	d.mu.RLock()
	defer d.mu.RUnlock()
	if len(d.Errors) == 0 {
		return nil
	}
	out := make([]error, len(d.Errors))
	copy(out, d.Errors)
	return out
}

// User is the GraphQL-derived account payload populated by the base
// plugin's runUser branch.
//
// 429 Phase 1: CreatedAt / Followers / Following / Watching /
// SponsorshipsAsMaintainer surface the foundational counters that
// upstream `base.header.ejs` / `base.repositories.ejs` render. Zero
// values mean "GraphQL did not return the counter"; the partials hide
// rows whose source is zero so empty accounts do not gain noise lines.
//
// 429 Phase 2: ContributedTo carries the
// `user.repositoriesContributedTo(...).totalCount` counter rendered by
// upstream `base.header.ejs` as "Contributed to N repositories".
//
// 429 Phase 3: RecentContributions carries the last 14 calendar days
// used by the header partial's mini calendar. Sourced from
// `user.contributionsCollection.contributionCalendar.weeks`, flattened
// into a chronological day list and sliced to the trailing 14 by
// internal/plugins/header/render.go::recentDays — mirroring upstream
// `core/index.mjs`'s `slice(-14)`. Empty when GraphQL returned no
// calendar (e.g. a freshly-created account or a transient API
// failure) so the partial hides the block instead of rendering a row
// of empty cells.
type User struct {
	Login string
	// OwnsToken reports that the token belongs to this user, so fields
	// GitHub gives about the token's owner (viewerHasStarred,
	// viewerSubscription, ...) describe the rendered user. Read it with
	// RendersTokenOwner.
	OwnsToken       bool
	Name            string
	Bio             string
	AvatarURL       string
	CreatedAt       time.Time
	DatabaseID      int
	Location        string
	WebsiteURL      string
	TwitterUsername *string
	// Company is the free-text company or institution of the profile.
	Company string
	// SocialAccounts are the accounts linked on the profile, in the
	// order the user put them.
	SocialAccounts           []SocialAccount
	Packages                 int
	Followers                int
	Following                int
	Watching                 int
	SponsorshipsAsMaintainer int
	ContributedTo            int
	RecentContributions      []ContributionDay

	// 442: Activity-section counters surfaced by upstream
	// base.activity+community.ejs. Sourced from the always-fetched
	// User query's contributionsCollection aggregate fields and the
	// issueComments connection. They render in the base "Activity"
	// column regardless of whether an indepth-dependent plugin is
	// enabled (the upstream base run shows them unconditionally).
	Commits              int
	PullRequestsReviewed int
	PullRequestsOpened   int
	IssuesOpened         int
	IssueComments        int
	// RestrictedContributions counts contributions of every kind in
	// private repositories the token cannot read. Commits leaves them
	// out; the Activity column adds them to it.
	RestrictedContributions int

	// 442: Community-stats counters surfaced by the same upstream
	// partial. Organizations / Sponsoring / Starred come from the
	// organizations / sponsorshipsAsSponsor / starredRepositories
	// connections; Following and Watching reuse the fields above.
	// Sponsoring renders even at zero to match upstream ("Sponsoring
	// 0 repositories").
	Organizations int
	Sponsoring    int
	Starred       int

	// achievements: 18-upstream-achievements rewrite. Counters
	// consumed by the Gister / Chatter / Helper badges. Sourced from
	// the always-fetched User query connections (gists,
	// repositoryDiscussions, repositoryDiscussionComments,
	// repositoryDiscussionComments(onlyAnswers: true)).
	Gists               int
	DiscussionsStarted  int
	DiscussionsComments int
	DiscussionAnswers   int
}

// SocialAccount is an account on another site linked on a user's
// profile.
type SocialAccount struct {
	// Provider is GitHub's SocialAccountProvider value, such as
	// MASTODON, or GENERIC for a site GitHub does not recognize.
	Provider    string
	DisplayName string
	URL         string
}

// Organization is the organization-account payload populated by the
// base plugin's runOrganization branch. It mirrors the upstream
// `organization(login)` GraphQL fields the project consumes, including
// the paged member list and the paged repositories accumulator.
type Organization struct {
	Login                    string
	Name                     string
	Description              string
	AvatarURL                string
	CreatedAt                time.Time
	DatabaseID               int
	Location                 string
	WebsiteURL               string
	TwitterUsername          *string
	IsVerified               bool
	Packages                 int
	Sponsoring               int
	SponsorshipsAsMaintainer int
	MembersCount             int
	MembersDenied            bool `json:"-"`
	Members                  []OrgMember
}

// OrgMember is a single organization member entry surfaced by
// runOrganization.
type OrgMember struct {
	Login     string
	Name      string
	AvatarURL string
}

// ComputedConfig captures the core plugin's resolved settings.
type ComputedConfig struct {
	Timezone       TimezoneConfig
	DateTimeLocale DateTimeLocaleConfig
	Animations     bool
	Display        string
	Base64         bool
	DebugFlags     []string
}

// TimezoneConfig records the resolved timezone or the error encountered
// while resolving an unknown IANA name (we keep both fields so the
// engine can surface a warning while still rendering in UTC).
// Location is the loaded zone used by the footer timestamp, habits
// hour/weekday buckets, activity dates and the sponsorships start date.
type TimezoneConfig struct {
	Name     string
	Error    error
	Location *time.Location
}

// Loc returns the resolved location, or UTC when none was resolved.
func (c TimezoneConfig) Loc() *time.Location {
	if c.Location == nil {
		return time.UTC
	}
	return c.Location
}

// TimezoneOf returns the configured location of data.
func TimezoneOf(data *Data) *time.Location {
	return data.Config.Timezone.Loc()
}

// DateTimeLocaleConfig records the locale dates and times are formatted
// in and the error encountered while resolving an unsupported
// config_locale_datetime, so the engine can surface a warning while
// still rendering in the default.
type DateTimeLocaleConfig struct {
	Locale locale.DateTime
	Error  error
}

// DateTimeLocaleOf returns the configured date and time locale of data.
func DateTimeLocaleOf(data *Data) locale.DateTime {
	return data.Config.DateTimeLocale.Locale
}

// TimezoneBound is a plugin result that groups dates by the configured
// timezone. A deferred fixup can set that timezone after every plugin
// has run, so Data.ApplyTimezone regroups such a result's dates once
// the fixups are done.
type TimezoneBound interface {
	ApplyTimezone(location *time.Location)
}

// SetTimezone sets the configured timezone. Goroutine-safe.
func (d *Data) SetTimezone(timezone TimezoneConfig) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.Config.Timezone = timezone
}

// ApplyTimezone calls ApplyTimezone on every plugin result that is
// TimezoneBound with the configured location. Goroutine-safe: it holds
// the write lock, as ApplyTimezone changes the results.
func (d *Data) ApplyTimezone() {
	d.mu.Lock()
	defer d.mu.Unlock()
	location := d.Config.Timezone.Loc()
	for _, result := range d.Plugins {
		if bound, ok := result.(TimezoneBound); ok {
			bound.ApplyTimezone(location)
		}
	}
}

// Computed aggregates derived counters. Filled gradually by the base
// plugin (repositories) and individual plugins.
//
// RepositoryList is the per-node accumulator the M4 base plugin
// produces via batch-halving paging; downstream P1/P2 plugins
// (languages, repositories, achievements, ...) consume it. Repositories
// holds the totals derived from the same connection (count, stargazers,
// forks, ...), kept separate so M1 / M2 code that only reads totals
// stays compiling.
type Computed struct {
	Commits        int
	Repositories   ComputedRepositories
	RepositoryList []Repository
	// AllRepositoryList is RepositoryList with the forks that
	// repositories_forks leaves out.
	AllRepositoryList []Repository

	// Indepth fields are populated lazily by internal/dataprovider
	// when at least one indepth-dependent plugin (isocalendar,
	// calendar, habits, ...) requests them via Provider. They stay
	// zero-value when no consumer triggers the indepth GraphQL call,
	// or when that call returned an error (degraded path).
	TotalCommits         int
	TotalIssues          int
	TotalPullRequests    int
	ContributionCalendar *ContributionCalendar
}

// ComputedRepositories carries the repository-level totals base/run
// produces.
//
// 429 Phase 2: Releases / Packages / DiskUsage / LicensePreference
// surface the per-repo aggregate fields upstream `base.repositories.ejs`
// renders. DiskUsage is in KB (GitHub GraphQL convention); the partial
// promotes to MB / GB / TB via format.FormatDiskKB. LicensePreference
// is the top-N license share, sorted by Count descending.
type ComputedRepositories struct {
	Count             int
	Stargazers        int
	Forks             int
	Releases          int
	Packages          int
	DiskUsage         int
	Watchers          int
	Issues            int
	PullRequests      int
	Languages         map[string]int
	LicensePreference []LicenseShare
	// Deployments is the sum of `deployments.totalCount` across all
	// owned repositories. Feeds the achievements Deployer badge
	// (mirrors upstream `computed.repositories.deployments`).
	Deployments int
	// OwnerWatches and OwnerStars say whether Watchers and Stargazers
	// leave out the user's watches and stars of their own repositories.
	OwnerWatches OwnerCounts
	OwnerStars   OwnerCounts
	// UniqueWatchers and UniqueStargazers list the logins of each
	// repository's watchers and stargazers, so a person counts once
	// however many of the repositories they watch or star. Deferred
	// fixups fill them in, for an organization in every output and for a
	// user in the JSON output; nil until they run. On a user account the
	// user's own login is left out. Watchers and Stargazers stay totals over the repositories.
	UniqueWatchers   *RepositoryLogins
	UniqueStargazers *RepositoryLogins
	// Forked counts the owned repositories that are themselves forks
	// (i.e. node.isFork == true in the GraphQL repositories connection).
	// Distinct from Forks (which sums per-repo forkCount). Surfaced by
	// the base plugin's repositories panel as the "(including N forks)"
	// suffix on the Repositor[y/ies] total — mirrors upstream
	// `computed.repositories.forked`.
	Forked int
}

// OwnerCounts says whether a user's watches or stars of their own
// repositories were left out of ComputedRepositories.Watchers or
// Stargazers.
type OwnerCounts int

const (
	// OwnerCountsNone means there are none to leave out (an organization, the
	// repository template, or no counted repositories).
	OwnerCountsNone OwnerCounts = iota
	// OwnerCountsRemoved means they are left out.
	OwnerCountsRemoved
	// OwnerCountsKept means they are counted, as the token belongs to someone
	// else and the deferred fixup that removes them did not run.
	OwnerCountsKept
	// OwnerCountsIncomplete means the deferred listing of what the user
	// watches or starred failed or stopped at its page cap, so some may
	// still be counted.
	OwnerCountsIncomplete
)

// RepositoryLogins holds, for each repository, the logins of the
// people who watch or starred it, but for the rendered user's own. A
// repository whose list GitHub gave in full is in Complete; one whose
// list stopped early (a failed page, the page cap, or a deferred fixup
// that did not run) is in Incomplete with the logins fetched so far. The
// private repositories whose names are hidden share one entry, keyed by
// PrivateRepoLabel, which is complete only when all of their lists are.
type RepositoryLogins struct {
	Complete   map[string][]string
	Incomplete map[string]PartialLogins
}

// PartialLogins is the part of a repository's login list fetched before
// it stopped. TotalCount is the number of people GitHub reports.
type PartialLogins struct {
	TotalCount int
	Logins     []string
}

// Unique returns the number of distinct logins across every
// repository, and whether every list is complete. The count is exact
// only when complete is true.
func (r *RepositoryLogins) Unique() (count int, complete bool) {
	if r == nil {
		return 0, false
	}
	seen := map[string]struct{}{}
	for _, logins := range r.Complete {
		for _, login := range logins {
			seen[login] = struct{}{}
		}
	}
	for _, partial := range r.Incomplete {
		for _, login := range partial.Logins {
			seen[login] = struct{}{}
		}
	}
	return len(seen), len(r.Incomplete) == 0
}

// LicenseShare is one entry in the License-preference top-N. Name is the
// upstream display label (nickname, else SPDX id, else name). Percent is
// the share of owned repositories whose license maps to Name
// (0..100, never normalised against unlicensed repositories — so the
// figures sum to <= 100 when some repos have no license).
type LicenseShare struct {
	Name    string
	Count   int
	Percent float64
}

// Repository is the per-node entry produced by the base plugin's
// paging loop. Field set mirrors the M4 plugin data model.
type Repository struct {
	// NodeID is the repository's GraphQL node ID, empty for a hidden
	// repository.
	NodeID        string `json:"-"`
	NameWithOwner string
	Description   string
	URL           string
	Visibility    string
	IsFork        bool
	Stars         int
	Forks         int
	Watchers      int
	// CreatedAt is the repository creation timestamp. The repositories
	// plugin renders it as the humanised "created <date>" card label
	// (#466). Zero value means the field was not fetched.
	CreatedAt time.Time
	// Issues / PullRequests are the per-repository totalCount values the
	// repositories card info row surfaces (#466). They mirror upstream
	// repositories.ejs `repository.issues.totalCount` /
	// `repository.pullRequests.totalCount`.
	Issues       int
	PullRequests int
	// Releases is how many releases GitHub counts in the repository.
	Releases int `json:"-"`
	// License is the per-repository license summary (#466). nil when the
	// repository reports no LICENSE file.
	License  *RepositoryLicense
	Language *LanguageStat
	// Languages is the per-language byte breakdown for this repository
	// as reported by GraphQL `repository.languages(first: 8).edges`.
	// Each entry has Size (bytes in this repo) and Name/Color from the
	// linguist palette. Downstream plugins (languages standard mode,
	// achievements) aggregate across all repositories.
	Languages []LanguageStat
	// Hidden is set, and NameWithOwner, Description and URL are empty,
	// for a private repository the provider removed the name of.
	Hidden *HiddenRepository `json:"-"`
}

// IsPrivate reports whether the repository is private. Visibility is
// lowercase from the account list and the REST starred list but
// uppercase from the pinned items query, and empty when unknown.
func (r Repository) IsPrivate() bool { return strings.EqualFold(r.Visibility, "private") }

// RepositoryLicense is the per-repository license summary surfaced by
// the repositories plugin card (#466). It mirrors the GitHub GraphQL
// `licenseInfo` fields upstream `f.license` consumes: the human-friendly
// Nickname is preferred, falling back to SpdxId then Name.
type RepositoryLicense struct {
	Name     string
	SpdxID   string
	Nickname string
}

// Label resolves the display string upstream `f.license` would render:
// when SpdxID is the catch-all "NOASSERTION" it returns Name, otherwise
// it prefers Nickname, then SpdxID, then Name. Returns "" only when all
// three fields are empty.
func (l *RepositoryLicense) Label() string {
	if l == nil {
		return ""
	}
	if l.SpdxID == "NOASSERTION" {
		return l.Name
	}
	if l.Nickname != "" {
		return l.Nickname
	}
	if l.SpdxID != "" {
		return l.SpdxID
	}
	return l.Name
}

// LanguageStat is the primary-language summary surfaced per repository.
// Plugins that need full per-byte language breakdowns (T-041 languages
// standard mode) compute their own from this and additional fetches.
type LanguageStat struct {
	Name  string
	Color string
	Size  int
	Count int
	Value float64
}

// ContributionCalendar mirrors GitHub's contributionCalendar payload
// as surfaced by internal/dataprovider's lazy indepth fetch.
// Downstream plugins (isocalendar, calendar) consume it to compute
// weekly / yearly summaries.
type ContributionCalendar struct {
	TotalContributions int
	Weeks              []ContributionWeek
}

// ContributionWeek holds the seven daily contribution counts for one
// ISO week.
type ContributionWeek struct {
	FirstDay string
	Days     []ContributionDay
}

// ContributionDay is a single calendar day's contribution count.
type ContributionDay struct {
	Date              string
	ContributionCount int
	Weekday           int
	Color             string
}

// Event is one entry of the account's public events feed, as returned
// by Provider.Events. It carries the union of the payload fields the
// event-driven plugins (activity, habits, languages.recent) consume.
type Event struct {
	Type      EventType
	Repo      EventRepo
	CreatedAt time.Time
	Public    bool
	// Actor is the login that triggered the event.
	Actor string
	// PullRequest is the summary GitHub embeds in pull request, review
	// and review comment events; nil for every other event type.
	PullRequest *EventPullRequest
	// CommitSHAs, BeforeSHA and HeadSHA describe a PushEvent: the SHAs
	// of the pushed commits, and the SHAs the ref pointed at before and
	// after the push. GitHub increasingly omits the commit list from the
	// feed, so consumers fall back to the BeforeSHA...HeadSHA compare
	// range when CommitSHAs is empty.
	CommitSHAs []string
	BeforeSHA  string
	HeadSHA    string
	// CommitEmails are the author emails of a PushEvent's commits.
	CommitEmails []string
	// IssueAuthor, CommentAuthor and Member are the logins of the issue
	// author (issue events), the commenter (CommitCommentEvent) and the
	// added member (MemberEvent).
	IssueAuthor   string
	CommentAuthor string
	Member        string
	// Details names what the event acted on. Its titles and URLs name
	// the repository, so the provider leaves it empty for an event whose
	// repository name it removes.
	Details EventDetails
}

// ChangedFile is a file a commit or a push changed, with its added and
// deleted lines.
type ChangedFile struct {
	Filename  string `json:"filename"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// EventDetails holds the payload fields that name what an Event acted
// on: the issue, review, ref, release or fork.
type EventDetails struct {
	// Action is the payload action, such as opened, closed, merged or
	// created; empty for event types whose payload has none.
	Action string
	// Ref is the ref a CreateEvent or DeleteEvent made or removed (a
	// short name, its kind in RefType), or the full ref a PushEvent
	// updated, such as refs/heads/main.
	Ref     string
	RefType string
	// Issue is the issue or pull request an IssuesEvent or
	// IssueCommentEvent concerns; nil for every other event type.
	Issue *EventIssue
	// ReviewState is a PullRequestReviewEvent's review state, such as
	// approved, commented or changes_requested.
	ReviewState string
	// ReleaseName is a ReleaseEvent's release name, or its tag when the
	// release has no name.
	ReleaseName string
	// Forkee is the full name of the repository a ForkEvent created.
	Forkee string
}

// EventIssue is the issue or pull request an issue event concerns.
type EventIssue struct {
	Number int
	Title  string
}

// ShortSHA returns the seven-digit abbreviation of a commit SHA.
func ShortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// EventType is the type of an Event: one of the event types GitHub
// documents for the Events API, or EventTypeOther for any other value.
type EventType string

// EventType values. The named types are those GitHub documents at
// https://docs.github.com/en/rest/using-the-rest-api/github-event-types.
const (
	EventTypeCommitComment            EventType = "CommitCommentEvent"
	EventTypeCreate                   EventType = "CreateEvent"
	EventTypeDelete                   EventType = "DeleteEvent"
	EventTypeDiscussion               EventType = "DiscussionEvent"
	EventTypeFork                     EventType = "ForkEvent"
	EventTypeGollum                   EventType = "GollumEvent"
	EventTypeIssueComment             EventType = "IssueCommentEvent"
	EventTypeIssues                   EventType = "IssuesEvent"
	EventTypeMember                   EventType = "MemberEvent"
	EventTypePublic                   EventType = "PublicEvent"
	EventTypePullRequest              EventType = "PullRequestEvent"
	EventTypePullRequestReview        EventType = "PullRequestReviewEvent"
	EventTypePullRequestReviewComment EventType = "PullRequestReviewCommentEvent"
	EventTypePush                     EventType = "PushEvent"
	EventTypeRelease                  EventType = "ReleaseEvent"
	EventTypeWatch                    EventType = "WatchEvent"
	// EventTypeOther stands for every event type GitHub does not
	// document.
	EventTypeOther EventType = "Other"
)

// documentedEventTypes lists every named EventType except
// EventTypeOther.
var documentedEventTypes = []EventType{
	EventTypeCommitComment, EventTypeCreate, EventTypeDelete, EventTypeDiscussion,
	EventTypeFork, EventTypeGollum, EventTypeIssueComment, EventTypeIssues,
	EventTypeMember, EventTypePublic, EventTypePullRequest, EventTypePullRequestReview,
	EventTypePullRequestReviewComment, EventTypePush, EventTypeRelease, EventTypeWatch,
}

// EventTypes returns the event types GitHub documents, without
// EventTypeOther, so consumers can check they handle each of them.
func EventTypes() []EventType {
	return slices.Clone(documentedEventTypes)
}

// ParseEventType returns the EventType named s. It reports false, with
// EventTypeOther, when s is neither a documented event type nor "Other".
func ParseEventType(s string) (EventType, bool) {
	if t := EventType(s); t == EventTypeOther || slices.Contains(documentedEventTypes, t) {
		return t, true
	}
	return EventTypeOther, false
}

// EventRepo identifies the repository an Event happened in.
type EventRepo struct {
	Name string
	// Hidden is set, and Name is empty, for a private repository the
	// provider removed the name of.
	Hidden *HiddenRepository
}

// EventPullRequest is the pull request summary embedded in a
// PullRequestEvent. The feed rarely populates the diff stats, so
// consumers fetch /repos/{owner}/{repo}/pulls/{Number} when they are
// zero.
type EventPullRequest struct {
	Number int
	// Title and Merged, like the diff stats, are empty in the summary
	// GitHub now embeds, which carries little more than the number.
	Title        string
	Merged       bool
	Additions    int
	Deletions    int
	ChangedFiles int
	// Author is the login that opened the pull request.
	Author string
}

// EventsStatusError reports a non-2xx response from the events feed so
// callers can tell transient (5xx) from permanent (4xx) failures
// without matching error strings.
type EventsStatusError struct {
	Status int
}

func (e *EventsStatusError) Error() string {
	return fmt.Sprintf("events status %d", e.Status)
}

// EventsPartialError reports that the events feed failed after earlier
// pages succeeded. Provider.Events returns those pages' events with it,
// so a caller they already satisfy can use them (see EventsCover).
type EventsPartialError struct {
	Err error
}

func (e *EventsPartialError) Error() string {
	return "events feed incomplete: " + e.Err.Error()
}

func (e *EventsPartialError) Unwrap() error { return e.Err }

// eventsLatency is how late GitHub documents an event can join the feed,
// so a later page can hold events up to this much newer than the
// oldest already fetched.
const eventsLatency = 6 * time.Hour

// EventsCover reports whether events, returned by Provider.Events with
// err, hold the window a caller asked for. With no error they always do.
// After an *EventsPartialError they do when since is set and the events
// already reach back past it, so the unfetched pages hold only older
// events. Any other error never covers.
func EventsCover(events []Event, err error, since time.Time) bool {
	if err == nil {
		return true
	}
	var partial *EventsPartialError
	if !errors.As(err, &partial) || since.IsZero() {
		return false
	}
	var oldest time.Time
	for _, e := range events {
		if !e.CreatedAt.IsZero() && (oldest.IsZero() || e.CreatedAt.Before(oldest)) {
			oldest = e.CreatedAt
		}
	}
	return !oldest.IsZero() && oldest.Add(eventsLatency).Before(since)
}
