// Package dataprovider is the lazy + memoized profile fetcher
// introduced by #603. It replaces the eagerly-populated
// pc.Data.User / pc.Data.Organization / pc.Data.Computed.RepositoryList
// fields with on-demand accessors plugins call when they actually need
// the data.
//
// Every method but SetLogin is safe for concurrent use: in-flight calls
// collapse via golang.org/x/sync/singleflight, and both first-success
// and first-error outcomes are cached forever so subsequent calls return
// without touching the network. The lifetime of a Provider matches a single
// engine.Compute request; tests construct their own via New or supply
// the plugins.Provider interface directly.
package dataprovider

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"golang.org/x/sync/singleflight"

	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/githubhtml"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// Cache keys used internally by the singleflight + sync.Map memoizer.
const (
	keyProfile     = "profile"
	keyUserContrib = "userContributions"
	keyContribTo   = "contributedTo"
	keyPublicOrgs  = "publicOrganizations"
	keyProfilePage = "profilePage"
	keyAdvisories  = "advisoryCredits"
	// keyTopics prefixes the sort order of the starred topics.
	keyTopics       = "topics:"
	keyRepositories = "repositories"
	keyCommits      = "commits"
	keyRepo         = "repo"
	// keyChanges prefixes the REST path of a commit or a comparison.
	keyChanges = "changes:"
)

// Provider concretely implements the plugins.Provider interface. It is
// constructed once per engine.Compute call via New and shared across
// every plugin goroutine.
type Provider struct {
	login string
	// loginSet records that SetLogin replaced login.
	loginSet bool
	// repo is the single repository name for the M7 repository template
	// (Account == AccountRepository). Empty for the classic user /
	// organization templates. When set, Repositories / RepositorySummary
	// synthesize their result from the single Repo() fetch instead of
	// paging the account-wide connection.
	repo   string
	gql    *githubapi.GraphQL
	rest   *githubapi.REST
	logger *slog.Logger
	// html reads github.com pages; see Options.HTTPClient.
	html *githubhtml.Client

	// skipPrivate (repositories_private: exclude), when true, instructs
	// the repository paging fetch (fetchOneRepoPage) to drop nodes with
	// isPrivate == true before they reach the accumulator. Repo-mode
	// (synthesizeRepoResult) bypasses the filter — the user explicitly
	// named the repo.
	skipPrivate bool
	// includeForks keeps forks in Repositories and RepositorySummary.
	includeForks bool
	// indepth makes UserContributions count the account's lifetime.
	indepth bool
	// hidePrivate removes the names of private repositories; see
	// Options.HidePrivate.
	hidePrivate bool
	skippedBy   func(nameWithOwner string) []string
	// hiddenClones maps each hidden repository the repository list
	// returned to where CloneHidden clones it from. It is keyed by the
	// pointer Repository.Hidden carries, so no two hidden repositories
	// share an entry, whatever their IDs.
	hiddenClones sync.Map // *plugins.HiddenRepository -> hiddenClone

	group singleflight.Group
	cache sync.Map // string -> *result

	events eventsFeed

	// fixups are the deferred fixups Defer queued for RunDeferred.
	fixupsMu sync.Mutex
	fixups   []plugins.Fixup
	// runMu lets one RunDeferred run at a time.
	runMu sync.Mutex
	// refineOnce queues the fixups of RefineRepositorySummary once.
	refineOnce sync.Once
}

// Options carries optional Provider configuration. Use the zero value
// when no overrides are needed.
type Options struct {
	// HTTPClient reads github.com pages, without the token; what is read
	// from them fails when it is nil.
	HTTPClient *httpx.Client
	// SkipPrivate, when true, drops isPrivate repositories during the
	// account-wide paging fetch so every consumer plugin sees only the
	// public subset, and leaves the private contributions the token
	// cannot read uncounted. Has no effect on the
	// repository of the repository template.
	SkipPrivate bool
	// IncludeForks keeps forks in the account-wide repository list and
	// totals (repositories_forks); AllRepositories has them either way.
	IncludeForks bool
	// Indepth (base_indepth) makes UserContributions total commits, pull
	// requests, reviews and issues over the account's lifetime instead of
	// the trailing year, at up to five queries per year of account age.
	Indepth bool
	// HidePrivate (repositories_private: hide or exclude) removes the
	// name, owner, description and URL of every private repository in
	// the account-wide list and the events feed, which then carry a
	// plugins.HiddenRepository. The repository the repository template
	// names keeps its name.
	HidePrivate bool
	// SkippedBy returns the inputs inheriting repositories_skipped that
	// name a repository, for HiddenRepository.SkippedBy. nil skips none.
	SkippedBy func(nameWithOwner string) []string
}

// result is the cached value behind a cache key. Both Value and Err are
// stored so a permanent failure short-circuits subsequent calls
// (matching the spec: "result cached forever (success OR error)").
type result struct {
	value any
	err   error
}

// New returns a Provider that fetches the profile of login via gql/rest.
// repo is the single repository name for the M7 repository template;
// pass "" for the classic user / organization templates. logger may be
// nil; callers typically pass the engine's logger. opts carries
// optional behavior toggles (e.g. SkipPrivate); pass Options{} when no
// overrides are needed.
func New(login, repo string, gql *githubapi.GraphQL, rest *githubapi.REST, logger *slog.Logger, opts Options) *Provider {
	if logger == nil {
		logger = slog.Default()
	}
	return &Provider{
		login:        login,
		repo:         repo,
		gql:          gql,
		rest:         rest,
		logger:       logger,
		html:         githubhtml.New(opts.HTTPClient, logger),
		skipPrivate:  opts.SkipPrivate,
		includeForks: opts.IncludeForks,
		indepth:      opts.Indepth,
		hidePrivate:  opts.HidePrivate,
		skippedBy:    opts.SkippedBy,
	}
}

// hidden returns what plugins get of the private repository
// nameWithOwner, whose GitHub ID is id.
func (p *Provider) hidden(nameWithOwner, id string) *plugins.HiddenRepository {
	hidden := &plugins.HiddenRepository{ID: id}
	if p.skippedBy != nil {
		hidden.SkippedBy = p.skippedBy(nameWithOwner)
	}
	return hidden
}

// hideRepository removes the node ID, name, description and URL of repo, a
// private repository of the account-wide list whose GitHub ID
// (fullDatabaseId) is id, while HidePrivate is set, keeping its clone
// URL for CloneHidden.
func (p *Provider) hideRepository(repo plugins.Repository, id *string) plugins.Repository {
	if !p.hidePrivate || !repo.IsPrivate() {
		return repo
	}
	repo.Hidden = p.hidden(repo.NameWithOwner, derefString(id))
	p.hiddenClones.Store(repo.Hidden, hiddenClone{name: repo.NameWithOwner, url: repo.CloneURL()})
	repo.NodeID, repo.NameWithOwner, repo.Description, repo.URL = "", "", "", ""
	return repo
}

// hiddenClone is where CloneHidden clones a hidden repository from.
type hiddenClone struct {
	name string
	url  string
}

// CloneHidden implements plugins.Provider.
func (p *Provider) CloneHidden(ctx context.Context, hidden *plugins.HiddenRepository, dst string, clone plugins.CloneFunc) (string, error) {
	v, ok := p.hiddenClones.Load(hidden)
	if !ok {
		return "", errors.New("dataprovider: not a repository of the account")
	}
	src := v.(hiddenClone)
	dir, err := clone(ctx, dst, src.url)
	if err != nil {
		return "", errors.New(strings.ReplaceAll(err.Error(), src.name, plugins.PrivateRepoLabel))
	}
	return dir, nil
}

// ErrWrongAccountKind is returned by Provider.User / Provider.Organization
// when the resolved profile is for the other kind. Callers can use
// errors.Is for branch-specific fallback.
var ErrWrongAccountKind = errors.New("dataprovider: profile is the wrong account kind")

// Login returns the login the provider fetches the data of.
func (p *Provider) Login() string { return p.login }

// SetLogin replaces the login given to New with the login GitHub
// stores for it. It fails when called again. It is not safe for
// concurrent use: the engine calls it before any plugin runs.
func (p *Provider) SetLogin(login string) error {
	if p.loginSet {
		return fmt.Errorf("dataprovider: SetLogin(%q) after the login was already replaced with %q", login, p.login)
	}
	p.login, p.loginSet = login, true
	return nil
}

// Profile resolves the user-or-organization profile. The discriminated
// union returned by Profile is the canonical entry point: callers that
// already know they need a User / Organization should reach for the
// typed accessors below instead.
func (p *Provider) Profile(ctx context.Context) (*plugins.Profile, error) {
	v, err := p.memoize(ctx, keyProfile, func(ctx context.Context) (any, error) {
		return p.fetchProfile(ctx)
	})
	if err != nil {
		return nil, err
	}
	return v.(*plugins.Profile), nil
}

// User returns the User payload when the resolved profile is a user
// account. Returns ErrWrongAccountKind wrapped with the actual kind
// when the login resolves to an organization.
func (p *Provider) User(ctx context.Context) (*plugins.User, error) {
	prof, err := p.Profile(ctx)
	if err != nil {
		return nil, err
	}
	if prof.Kind != plugins.ProfileKindUser || prof.User == nil {
		return nil, fmt.Errorf("%w: want user, got %s", ErrWrongAccountKind, prof.Kind)
	}
	return prof.User, nil
}

// UserContributions returns User with the contribution totals filled
// in, fetching them on the first call.
func (p *Provider) UserContributions(ctx context.Context) (*plugins.User, error) {
	v, err := p.memoize(ctx, keyUserContrib, func(ctx context.Context) (any, error) {
		u, err := p.User(ctx)
		if err != nil {
			return nil, err
		}
		out := *u
		if err := p.hydrateContributions(ctx, &out); err != nil {
			return nil, fmt.Errorf("dataprovider: user(%q) contributions: %w", p.login, err)
		}
		return &out, nil
	})
	if err != nil {
		return nil, err
	}
	return v.(*plugins.User), nil
}

// CachedUserContributions returns the UserContributions result when a
// call already succeeded, without fetching.
func (p *Provider) CachedUserContributions() (*plugins.User, bool) {
	cached, ok := p.cache.Load(keyUserContrib)
	if !ok {
		return nil, false
	}
	r := cached.(*result)
	if r.err != nil {
		return nil, false
	}
	u, ok := r.value.(*plugins.User)
	return u, ok
}

// contributedTo is the memoized ContributedTo outcome; fetched is false
// when GitHub could not count the total.
type contributedTo struct {
	n       int
	fetched bool
}

// ContributedTo returns the user's repositoriesContributedTo total,
// fetching it on the first call. It is best effort: that field trips
// GitHub's resource limit on high-activity accounts, so a failure logs
// a warning and returns 0 (the header hides the counter row).
func (p *Provider) ContributedTo(ctx context.Context) (int, error) {
	v, err := p.memoize(ctx, keyContribTo, func(ctx context.Context) (any, error) {
		if _, err := p.User(ctx); err != nil {
			return nil, err
		}
		resp, err := p.gql.UserRepositoriesContributedTo(ctx, p.login)
		if err != nil {
			p.logger.Warn("dataprovider: repositoriesContributedTo unavailable; hiding contributed-to counter",
				"login", p.login, "err", err)
			return contributedTo{}, nil
		}
		if resp == nil || resp.User == nil || resp.User.RepositoriesContributedTo == nil {
			return contributedTo{}, nil
		}
		return contributedTo{n: resp.User.RepositoriesContributedTo.TotalCount, fetched: true}, nil
	})
	if err != nil {
		return 0, err
	}
	return v.(contributedTo).n, nil
}

// PublicOrganizations implements plugins.Provider. A failed fetch logs
// a warning.
func (p *Provider) PublicOrganizations(ctx context.Context) ([]string, error) {
	v, err := p.memoize(ctx, keyPublicOrgs, func(ctx context.Context) (any, error) {
		logins, err := p.fetchPublicOrganizations(ctx)
		if err != nil {
			p.logger.Warn("dataprovider: public organizations unavailable; leaving their list out",
				"login", p.login, "err", err)
			return nil, err
		}
		return logins, nil
	})
	if err != nil {
		return nil, err
	}
	return v.([]string), nil
}

// ContributedRepositories implements plugins.Provider. As in
// Repositories, repositories_private exclude leaves private ones out and
// hide removes their names.
func (p *Provider) ContributedRepositories(ctx context.Context, limit int) ([]plugins.Repository, error) {
	resp, err := p.gql.UserContributedRepositories(ctx, p.login, limit)
	if err != nil {
		return nil, err
	}
	if resp == nil || resp.User == nil || resp.User.RepositoriesContributedTo == nil {
		return nil, nil
	}
	nodes := resp.User.RepositoriesContributedTo.Nodes
	repos := make([]plugins.Repository, 0, len(nodes))
	for _, node := range nodes {
		if node == nil || (p.skipPrivate && node.IsPrivate) {
			continue
		}
		repo := plugins.Repository{NameWithOwner: node.NameWithOwner, URL: node.Url, Visibility: "public"}
		if node.IsPrivate {
			repo.Visibility = "private"
		}
		if node.Languages != nil {
			for _, edge := range node.Languages.Edges {
				if edge != nil && edge.Node != nil {
					repo.Languages = append(repo.Languages, plugins.LanguageStat{
						Name: edge.Node.Name, Color: derefString(edge.Node.Color), Size: edge.Size,
					})
				}
			}
		}
		repos = append(repos, p.hideRepository(repo, node.FullDatabaseId))
	}
	return repos, nil
}

// CachedContributedTo returns the ContributedTo total when a call
// already fetched it, without fetching.
func (p *Provider) CachedContributedTo() (int, bool) {
	cached, ok := p.cache.Load(keyContribTo)
	if !ok {
		return 0, false
	}
	r := cached.(*result)
	c, ok := r.value.(contributedTo)
	if r.err != nil || !ok || !c.fetched {
		return 0, false
	}
	return c.n, true
}

// Organization returns the Organization payload when the resolved
// profile is an organization account. Returns ErrWrongAccountKind when
// the login resolves to a user.
func (p *Provider) Organization(ctx context.Context) (*plugins.Organization, error) {
	prof, err := p.Profile(ctx)
	if err != nil {
		return nil, err
	}
	if prof.Kind != plugins.ProfileKindOrganization || prof.Organization == nil {
		return nil, fmt.Errorf("%w: want organization, got %s", ErrWrongAccountKind, prof.Kind)
	}
	return prof.Organization, nil
}

// Repositories returns the per-node accumulator the M4 repository
// paging loop produces. Independent of Profile: callers may invoke it
// without first resolving the profile, and the result is cached
// independently so a Profile failure does not poison the repository
// cache (and vice versa).
func (p *Provider) Repositories(ctx context.Context) ([]plugins.Repository, error) {
	res, err := p.repoResult(ctx)
	if err != nil {
		return nil, err
	}
	return res.repos, nil
}

// AllRepositories returns Repositories with the forks that
// repositories_forks leaves out, for plugins with their own fork input.
func (p *Provider) AllRepositories(ctx context.Context) ([]plugins.Repository, error) {
	res, err := p.repoResult(ctx)
	if err != nil {
		return nil, err
	}
	return res.all, nil
}

// RepositorySummary returns the aggregated repository totals (count,
// stargazers, forks, watchers, releases, packages, disk usage,
// deployments, and the top-N license preference) computed across the
// account-wide repository connection. In repository-template mode it
// returns the single-repo totals synthesized from Repo. Shares the
// memoized paging result with Repositories so the connection is walked
// at most once.
func (p *Provider) RepositorySummary(ctx context.Context) (*plugins.ComputedRepositories, error) {
	res, err := p.repoResult(ctx)
	if err != nil {
		return nil, err
	}
	return res.summary, nil
}

// RefineRepositorySummary implements plugins.Provider: it queues, once,
// the deferred fixups that leave the user's own watches and stars out of
// the summary's totals, then those that list its distinct watchers and
// stargazers. A failed repository fetch queues none, as does
// repository-template mode.
func (p *Provider) RefineRepositorySummary(ctx context.Context) {
	res, err := p.repoResult(ctx)
	if err != nil || res.refine == nil {
		return
	}
	p.refineOnce.Do(res.refine)
}

// repoResult memoizes the combined repository list + summary under a
// single cache key so Repositories and RepositorySummary collapse onto
// one paging walk. In repository-template mode it synthesizes both from
// the single Repo fetch.
func (p *Provider) repoResult(ctx context.Context) (*repoResult, error) {
	v, err := p.memoize(ctx, keyRepositories, func(ctx context.Context) (any, error) {
		if p.repo != "" {
			return p.synthesizeRepoResult(ctx)
		}
		return p.fetchRepoResult(ctx)
	})
	if err != nil {
		return nil, err
	}
	return v.(*repoResult), nil
}

// Repo returns the single repository payload for the M7 repository
// template. Returns (nil, nil) when the Provider is not in repository
// mode (p.repo == "") so callers can distinguish "not repo mode" from a
// fetch error.
func (p *Provider) Repo(ctx context.Context) (*plugins.Repo, error) {
	if p.repo == "" {
		return nil, nil
	}
	v, err := p.memoize(ctx, keyRepo, func(ctx context.Context) (any, error) {
		return p.fetchRepo(ctx)
	})
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}
	return v.(*plugins.Repo), nil
}

// CommitCalendar returns the aggregated contribution-calendar payload
// sourced from the indepth GraphQL query. Returns nil with a nil error
// when the upstream returned no calendar (organization accounts, fresh
// users) so callers can branch on absence without distinguishing it
// from a transient failure.
func (p *Provider) CommitCalendar(ctx context.Context) (*plugins.ContributionCalendar, error) {
	v, err := p.memoize(ctx, keyCommits, func(ctx context.Context) (any, error) {
		return p.fetchCommitCalendar(ctx)
	})
	if err != nil {
		return nil, err
	}
	if v == nil {
		return nil, nil
	}
	return v.(*plugins.ContributionCalendar), nil
}

// CachedCommitCalendar returns the CommitCalendar payload when a call
// already fetched it, without fetching.
func (p *Provider) CachedCommitCalendar() (*plugins.ContributionCalendar, bool) {
	cached, ok := p.cache.Load(keyCommits)
	if !ok {
		return nil, false
	}
	r := cached.(*result)
	c, ok := r.value.(*plugins.ContributionCalendar)
	if r.err != nil || !ok || c == nil {
		return nil, false
	}
	return c, true
}

// memoize collapses concurrent callers for key, then caches the
// outcome (success or error) permanently. Subsequent callers short
// circuit through the cache without re-entering singleflight.
//
// One exception: context.Canceled / context.DeadlineExceeded are NOT
// cached. Such errors describe a property of the in-flight caller's
// ctx (it was canceled or timed out), not of the upstream resource —
// caching them would poison the Provider for the rest of the request
// scope, including callers that arrived later with a fresh ctx. The
// caller that observed the cancellation still gets the error; the next
// caller re-enters the fetch under its own ctx.
func (p *Provider) memoize(ctx context.Context, key string, fn func(context.Context) (any, error)) (any, error) {
	if cached, ok := p.cache.Load(key); ok {
		r := cached.(*result)
		return r.value, r.err
	}
	v, err, _ := p.group.Do(key, func() (any, error) {
		// Re-check after winning the singleflight to honour any
		// concurrent writer (singleflight de-dupes in-flight calls
		// only; a parallel caller that finished first has already
		// stored the cached result).
		if cached, ok := p.cache.Load(key); ok {
			r := cached.(*result)
			return r.value, r.err
		}
		val, fetchErr := fn(ctx)
		if fetchErr != nil && (errors.Is(fetchErr, context.Canceled) || errors.Is(fetchErr, context.DeadlineExceeded)) {
			// Skip cache.Store so a later caller with a fresh ctx
			// can re-enter the fetch. The current caller still
			// receives fetchErr below.
			return val, fetchErr
		}
		p.cache.Store(key, &result{value: val, err: fetchErr})
		return val, fetchErr
	})
	return v, err
}
