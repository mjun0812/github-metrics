// Package repositories owns the M4 "repositories" plugin. It filters,
// sorts, and presents the user's repository list — the data the base
// plugin's paging loop already produced into
// pc.Data.Computed.RepositoryList.
//
// MVP scope (Phase 3 US1):
//   - Featured: filter by `_forks` / `_skipped` and sort by stars.
//   - Pinned: the first `_pinned` repositories the rendered account
//     pinned that are not explicitly featured, as upstream.
//   - Starred: the `_starred` count of the user's own repositories
//     with the most stars, as upstream.
//   - Random: the `_random` count of the user's own repositories, in
//     shuffled order, as upstream.
//
// Inputs accepted for upstream-compat but NOT yet wired in this MVP:
//   - `plugin_repositories_affiliations`: parsed but ignored. Base
//     surfaces OWNER repositories regardless. Future US2 work will
//     route this through a dedicated GraphQL query.
//
// `_order` orders the sections, not the repositories in them; the
// partial applies it.
package repositories

import (
	"context"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Name is the canonical plugin slug.
const Name = "repositories"

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &repositoriesPlugin{shuffle: rand.Shuffle}

func init() {
	plugins.Register(Plugin)
}

type repositoriesPlugin struct {
	// shuffle orders the Random section; tests replace it to get a
	// fixed order.
	shuffle func(n int, swap func(i, j int))
}

func (p *repositoriesPlugin) Name() string { return Name }

// Result is the JSON payload published under data.Plugins["repositories"].
type Result struct {
	Skipped       bool                 `json:"skipped,omitempty"`
	SkippedReason string               `json:"-"`
	Featured      []plugins.Repository `json:"featured"`
	Pinned        []plugins.Repository `json:"pinned,omitempty"`
	Starred       []plugins.Repository `json:"starred,omitempty"`
	Random        []plugins.Repository `json:"random,omitempty"`
	// Order lists the lowercased section names of
	// plugin_repositories_order, in display order.
	Order []string `json:"-"`
}

// IsSkipped lets the classic dispatcher (and any duck-typed consumer)
// detect the skipped path uniformly across plugins.
func (r *Result) IsSkipped() bool { return r != nil && r.Skipped }

type inputs struct {
	order        []string
	pinned       int
	starred      int
	random       int
	includeForks bool
	skipped      pluginutil.SkippedRepos
	affiliations map[string]struct{}
	// featured pins specific repositories to the Featured set, matching
	// upstream's `plugin_repositories_featured` (comma-separated
	// "owner/repo" or bare "repo" against the current login). Empty
	// means "auto-pick from owner-affiliated repos" (Go extension).
	featured []string
	limit    int
	// hidePrivate leaves private repositories out of every section
	// unless repositories_private is show.
	hidePrivate bool
}

func (p *repositoriesPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if pc == nil || pc.Data == nil {
		return nil, nil
	}
	if !pluginutil.TruthyInput(pc.Inputs, "plugin_"+Name) {
		return &Result{
			Skipped:       true,
			SkippedReason: plugins.SkipReasonDisabled,
			Featured:      []plugins.Repository{},
		}, nil
	}
	if reason, skip := plugins.RequireUserMode(pc, Name); skip {
		return &Result{
			Skipped:       true,
			SkippedReason: reason,
			Featured:      []plugins.Repository{},
		}, nil
	}
	repos := resolveRepositoryList(ctx, pc)
	if len(repos) == 0 {
		return &Result{
			Skipped:       true,
			SkippedReason: "no repositories",
			Featured:      []plugins.Repository{},
		}, nil
	}
	in := parseInputs(pc.Inputs)

	// The `affiliations` input is accepted by parseInputs for upstream-
	// compat but does not gate filtering in this MVP — base only
	// surfaces OWNER repositories today, so post-filtering would be a
	// no-op. The dedicated US2 GraphQL fragment will wire this up; the
	// package doc lists this carve-out.
	filtered := make([]plugins.Repository, 0, len(repos))
	for _, r := range repos {
		if !in.includeForks && r.IsFork {
			continue
		}
		if in.skipped.HasRepository(r) {
			continue
		}
		if in.hidePrivate && r.IsPrivate() {
			continue
		}
		filtered = append(filtered, r)
	}

	sortByStars(filtered)
	// Featured selection:
	//   - explicit list via `plugin_repositories_featured`: pick those
	//     names in the order they were specified (matches upstream
	//     `index.mjs` Featured loop). Bare `repo` resolves against the
	//     current login.
	//   - empty list: auto-list every owner-affiliated repo (Go
	//     extension), truncated to `in.limit`.
	featured := filtered
	if len(in.featured) > 0 {
		featured = selectFeatured(filtered, in.featured, resolveUserFromProvider(ctx, pc))
	} else if in.limit > 0 && len(featured) > in.limit {
		featured = featured[:in.limit]
	}

	res := &Result{Featured: featured, Order: in.order}
	// processed holds the repositories already shown in an earlier
	// section, which the starred and random sections skip, as upstream.
	processed := map[string]struct{}{}
	if len(in.featured) > 0 {
		markProcessed(processed, featured)
	}
	if in.pinned > 0 {
		// When the GraphQL client is unavailable (test paths /
		// dryrun-no-token CLI) the Featured repositories stand in for the
		// pinned ones, counted and de-duplicated in the same way.
		if pc.GraphQL == nil {
			res.Pinned = takeUnprocessed(featured, in.pinned, processed)
		} else {
			pinned, perr := fetchPinned(ctx, pc, in.hidePrivate)
			if perr != nil {
				pc.Data.AppendError(xerrors.NewRetryableError(perr))
				res.Pinned = nil
			} else {
				res.Pinned = takeUnprocessed(pinned, in.pinned, processed)
				// As upstream, pinned repositories past the count stay out
				// of the starred and random sections too.
				markProcessed(processed, pinned)
			}
		}
	}
	if in.starred > 0 {
		res.Starred = pickStarred(repos, in.starred, in.includeForks, in.hidePrivate, processed)
	}
	if in.random > 0 {
		shuffled := slices.Clone(filtered)
		p.shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		res.Random = takeUnprocessed(shuffled, in.random, processed)
	}
	return res, nil
}

// starredCandidatesExtra is how many repositories beyond the requested
// count upstream's starred query fetches, so that ones already shown
// can be skipped.
const starredCandidatesExtra = 10

// starredCandidatesMax is the largest page upstream's starred query
// fetches.
const starredCandidatesMax = 100

// pickStarred returns up to count of the user's repositories with the
// most stars, forks included only when includeForks is set and private
// repositories left out when hidePrivate is set, skipping those in
// processed. Like upstream it considers only the min(count+10, 100)
// repositories with the most stars.
func pickStarred(repos []plugins.Repository, count int, includeForks, hidePrivate bool, processed map[string]struct{}) []plugins.Repository {
	candidates := make([]plugins.Repository, 0, len(repos))
	for _, repo := range repos {
		if (repo.IsFork && !includeForks) || (hidePrivate && repo.IsPrivate()) {
			continue
		}
		candidates = append(candidates, repo)
	}
	sortByStars(candidates)
	candidates = candidates[:min(len(candidates), count+starredCandidatesExtra, starredCandidatesMax)]
	return takeUnprocessed(candidates, count, processed)
}

// takeUnprocessed returns, in order, up to count repositories from
// candidates that are not in processed, and adds them to processed.
func takeUnprocessed(candidates []plugins.Repository, count int, processed map[string]struct{}) []plugins.Repository {
	picked := []plugins.Repository{}
	for _, repo := range candidates {
		if len(picked) >= count {
			break
		}
		if _, seen := processed[repo.NameWithOwner]; seen {
			continue
		}
		processed[repo.NameWithOwner] = struct{}{}
		picked = append(picked, repo)
	}
	return picked
}

// markProcessed adds every repository in shown to processed.
func markProcessed(processed map[string]struct{}, shown []plugins.Repository) {
	for _, repo := range shown {
		processed[repo.NameWithOwner] = struct{}{}
	}
}

// sortByStars orders repos most-starred first, breaking ties by
// NameWithOwner.
func sortByStars(repos []plugins.Repository) {
	sort.SliceStable(repos, func(i, j int) bool {
		if repos[i].Stars != repos[j].Stars {
			return repos[i].Stars > repos[j].Stars
		}
		return repos[i].NameWithOwner < repos[j].NameWithOwner
	})
}

// selectFeatured implements upstream's
// `plugin_repositories_featured` semantics: keep the entries from
// `pool` whose `NameWithOwner` matches one of the requested ids, in
// the order the user listed them. Each id may be `owner/repo` or a
// bare `repo` (which resolves against the current login).
//
// Unknown ids are silently skipped (matches upstream — it tries to
// fetch them via a dedicated GraphQL call that simply returns no
// node if absent, after which the loop ignores it).
func selectFeatured(pool []plugins.Repository, ids []string, user *plugins.User) []plugins.Repository {
	if len(ids) == 0 {
		return pool
	}
	login := ""
	if user != nil {
		login = user.Login
	}
	index := make(map[string]plugins.Repository, len(pool))
	for _, r := range pool {
		index[r.NameWithOwner] = r
	}
	out := make([]plugins.Repository, 0, len(ids))
	for _, raw := range ids {
		nwo := raw
		if !strings.Contains(raw, "/") && login != "" {
			nwo = login + "/" + raw
		}
		if r, ok := index[nwo]; ok {
			out = append(out, r)
		}
	}
	return out
}

func parseInputs(in map[string]any) inputs {
	out := inputs{
		pinned:       pluginutil.ReadIntDefault(in, "plugin_repositories_pinned"),
		limit:        pluginutil.ReadIntDefault(in, "plugin_repositories_batch"),
		affiliations: map[string]struct{}{},
		skipped:      pluginutil.ReadSkippedRepos(in, "plugin_repositories_skipped"),
	}
	order := pluginutil.DefaultCSV("plugin_repositories_order")
	if _, ok := in["plugin_repositories_order"]; ok {
		order = pluginutil.ReadCSV(in, "plugin_repositories_order")
	}
	for _, section := range order {
		out.order = append(out.order, strings.ToLower(section))
	}
	out.starred, _ = pluginutil.ReadInt(in, "plugin_repositories_starred")
	out.random, _ = pluginutil.ReadInt(in, "plugin_repositories_random")
	if v, ok := in["plugin_repositories_forks"]; ok {
		out.includeForks = pluginutil.Truthy(v)
	}
	for _, s := range pluginutil.ReadCSV(in, "plugin_repositories_affiliations") {
		out.affiliations[strings.ToUpper(s)] = struct{}{}
	}
	out.featured = pluginutil.ReadCSV(in, "plugin_repositories_featured")
	out.hidePrivate = pluginutil.HidePrivate(in)
	return out
}

// fetchPinned reads the repositories the rendered account pinned on its
// profile: user.pinnedItems for a user, organization.pinnedItems for an
// organization, since user(login:) does not resolve an organization.
// Gist nodes (the other PinnableItem variant) are skipped, and private
// repositories too with hidePrivate.
func fetchPinned(ctx context.Context, pc *plugins.PluginContext, hidePrivate bool) ([]plugins.Repository, error) {
	login := pluginutil.LoginFromInputs(pc.Inputs)
	var pinned []*githubapi.PinnedRepository
	if plugins.IsOrganization(ctx, pc.Provider, pc.Logger) {
		resp, err := pc.GraphQL.OrganizationPinnedItems(ctx, login, pinnedFetchCount)
		if err != nil {
			return nil, err
		}
		if resp.Organization != nil && resp.Organization.PinnedItems != nil {
			for _, node := range resp.Organization.PinnedItems.Nodes {
				if repo, ok := node.(*githubapi.OrganizationPinnedItemsOrganizationPinnedItemsPinnableItemConnectionNodesRepository); ok {
					pinned = append(pinned, &repo.PinnedRepository)
				}
			}
		}
	} else {
		resp, err := pc.GraphQL.UserPinnedItems(ctx, login, pinnedFetchCount)
		if err != nil {
			return nil, err
		}
		if resp.User != nil && resp.User.PinnedItems != nil {
			for _, node := range resp.User.PinnedItems.Nodes {
				if repo, ok := node.(*githubapi.UserPinnedItemsUserPinnedItemsPinnableItemConnectionNodesRepository); ok {
					pinned = append(pinned, &repo.PinnedRepository)
				}
			}
		}
	}
	out := make([]plugins.Repository, 0, len(pinned))
	for _, repo := range pinned {
		if hidePrivate && repo.IsPrivate {
			continue
		}
		out = append(out, pinnedToRepository(repo))
	}
	return out, nil
}

// pinnedFetchCount is how many pinned repositories upstream fetches,
// GitHub's limit on pinned items.
const pinnedFetchCount = 6

func pinnedToRepository(r *githubapi.PinnedRepository) plugins.Repository {
	desc := ""
	if r.Description != nil {
		desc = *r.Description
	}
	repo := plugins.Repository{
		NameWithOwner: r.NameWithOwner,
		Description:   desc,
		URL:           r.Url,
		IsFork:        r.IsFork,
		CreatedAt:     r.CreatedAt,
		Stars:         r.StargazerCount,
		Forks:         r.ForkCount,
	}
	if r.IsPrivate {
		repo.Visibility = "PRIVATE"
	} else {
		repo.Visibility = "PUBLIC"
	}
	if r.Issues != nil {
		repo.Issues = r.Issues.TotalCount
	}
	if r.PullRequests != nil {
		repo.PullRequests = r.PullRequests.TotalCount
	}
	if r.LicenseInfo != nil {
		license := &plugins.RepositoryLicense{Name: r.LicenseInfo.Name}
		if r.LicenseInfo.SpdxId != nil {
			license.SpdxID = *r.LicenseInfo.SpdxId
		}
		if r.LicenseInfo.Nickname != nil {
			license.Nickname = *r.LicenseInfo.Nickname
		}
		repo.License = license
	}
	if r.PrimaryLanguage != nil {
		color := ""
		if r.PrimaryLanguage.Color != nil {
			color = *r.PrimaryLanguage.Color
		}
		repo.Language = &plugins.LanguageStat{Name: r.PrimaryLanguage.Name, Color: color}
	}
	return repo
}

// resolveRepositoryList reads the paged repository accumulator via the
// shared dataprovider (#603), falling back to
// pc.Data.Computed.RepositoryList for unit tests that build
// PluginContext by hand without wiring a Provider.
//
// In repository-template mode (Account == AccountRepository) the
// Provider's Repositories accessor already returns the synthesized
// single-element list wrapping the target repo (see
// dataprovider.synthesizeRepoResult), so callers can dispatch through
// Provider in both modes without a special case.
func resolveRepositoryList(ctx context.Context, pc *plugins.PluginContext) []plugins.Repository {
	if pc == nil {
		return nil
	}
	if pc.Provider != nil {
		// plugin_repositories_forks, not repositories_forks, decides
		// whether this plugin shows forks, as upstream.
		if repos, err := pc.Provider.AllRepositories(ctx); err == nil && repos != nil {
			return repos
		}
	}
	if pc.Data != nil {
		return pc.Data.Computed.RepositoryList
	}
	return nil
}

// resolveUserFromProvider reads the user profile via the shared
// dataprovider (#603), falling back to pc.Data.User for unit tests
// that build PluginContext by hand without wiring a Provider.
func resolveUserFromProvider(ctx context.Context, pc *plugins.PluginContext) *plugins.User {
	if pc == nil {
		return nil
	}
	if pc.Provider != nil {
		if u, err := pc.Provider.User(ctx); err == nil && u != nil {
			return u
		}
	}
	if pc.Data != nil {
		return pc.Data.User
	}
	return nil
}
