package dataprovider

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/vektah/gqlparser/v2/gqlerror"

	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// recentContributionDays is the trailing-day window the header / repository
// mini calendar renders (upstream core/index.mjs slice(-14)).
const recentContributionDays = 14

// calendarWindowDays bounds each contributionsCollection(from,to) calendar
// slice used to reconstruct the trailing year. GitHub applies a
// per-request resource limit to the contributionsCollection subtree, so
// the full-year calendar is fetched as consecutive windows of at most
// this width and the returned weeks are concatenated. 13 weeks
// (~3 months) leaves generous headroom under the observed node limit,
// which is undocumented and may shrink further. It is a whole number of
// weeks so — combined with a Sunday-aligned start — every window boundary
// lands on a week edge and no calendar week is split across two windows
// (which would render as a broken mid-year column).
const calendarWindowDays = 13 * 7

// defaultRepoBatch matches the upstream `plugin_repositories_batch`
// default and is used as the initial paging size when no per-Provider
// override is configured.
const defaultRepoBatch = 100

// licensePreferenceTopN caps the License-preference slice surfaced in
// the repository summary. Mirrors the cap the legacy base plugin used.
const licensePreferenceTopN = 5

// repoResult bundles the per-node repository accumulator together with
// the aggregated totals so Repositories and RepositorySummary can share
// a single memoized paging walk.
type repoResult struct {
	repos   []plugins.Repository
	summary *plugins.ComputedRepositories
	// all is repos with the forks repositories_forks leaves out.
	all []plugins.Repository
	// refine queues the deferred fixups that make summary's watcher and
	// stargazer totals exact, then those that list its distinct watchers
	// and stargazers; nil when there are none.
	refine func()
}

// fetchProfile discovers whether p.login refers to a user or an
// organization account. The current implementation issues the user
// query first; on a `not found` style failure it falls back to the
// organization query. This mirrors the base plugin's branching
// (organization branch only ran when AccountKind == Organization) while
// removing the engine-supplied hint dependency.
func (p *Provider) fetchProfile(ctx context.Context) (*plugins.Profile, error) {
	if p.login == "" {
		return nil, fmt.Errorf("dataprovider: empty login")
	}

	userResp, userErr := p.gql.User(ctx, p.login)
	if userErr == nil && userResp != nil && userResp.User != nil {
		return &plugins.Profile{
			Kind: plugins.ProfileKindUser,
			User: userFromGraphQL(userResp.User),
		}, nil
	}

	// If the user lookup failed transiently or timed out, surface that
	// directly so callers see the real cause instead of a misleading
	// "organization not found".
	if userErr != nil && (isTransient(userErr) || queryTooHeavy(userErr)) {
		return nil, fmt.Errorf("dataprovider: user(%q): %w", p.login, userErr)
	}

	orgResp, orgErr := p.gql.Organization(ctx, p.login)
	if orgErr == nil && orgResp != nil && orgResp.Organization != nil {
		return &plugins.Profile{
			Kind:         plugins.ProfileKindOrganization,
			Organization: organizationFromGraphQL(orgResp.Organization),
		}, nil
	}

	// A denied non-null field can null out the whole organization.
	if membersDenied, retry := deniedOrganizationFields(orgErr); retry {
		basicResp, basicErr := p.gql.OrganizationBasic(ctx, p.login)
		if basicErr != nil {
			orgErr = fmt.Errorf("%w; OrganizationBasic: %w", orgErr, basicErr)
		} else if basicResp.Organization != nil {
			p.logger.Warn(
				"dataprovider: the token cannot read every organization profile field; member, package and sponsor counts stay 0",
				"login", p.login, "err", orgErr)
			organization := organizationBasicFromGraphQL(basicResp.Organization)
			organization.MembersDenied = membersDenied
			return &plugins.Profile{Kind: plugins.ProfileKindOrganization, Organization: organization}, nil
		}
	}

	if userErr != nil {
		// Name both causes: the user error alone reads as "no such
		// account" when the login is an organization the token could
		// not read. Both are wrapped so memoize's context-error
		// exemption still sees a canceled organization lookup.
		if orgErr != nil {
			return nil, fmt.Errorf("dataprovider: user(%q): %w; organization(%q): %w", p.login, userErr, p.login, orgErr)
		}
		return nil, fmt.Errorf("dataprovider: user(%q): %w", p.login, userErr)
	}
	if orgErr != nil {
		return nil, fmt.Errorf("dataprovider: organization(%q): %w", p.login, orgErr)
	}
	return nil, fmt.Errorf("dataprovider: %q: account not found", p.login)
}

// deniedOrganizationFields permits a smaller query only when every error
// denies access to a field it omits. genqlient keeps the path and message
// but drops GitHub's top-level error type.
func deniedOrganizationFields(err error) (membersDenied, retry bool) {
	failures, ok := errors.AsType[gqlerror.List](err)
	if !ok {
		return false, false
	}
	for _, failure := range failures {
		if failure.Message != "Resource not accessible by integration" {
			return false, false
		}
		switch failure.Path.String() {
		case "organization.membersWithRole":
			membersDenied = true
		case "organization.packages", "organization.sponsorshipsAsSponsor", "organization.sponsorshipsAsMaintainer":
			continue
		default:
			return false, false
		}
	}
	return membersDenied, true
}

// userFromGraphQL converts the genqlient-generated user payload into
// the plugins.User shape downstream code consumes. The activity
// aggregates (Commits / PullRequestsReviewed / PullRequestsOpened /
// IssuesOpened) and RecentContributions are filled separately by
// UserContributions from the split contributionsCollection queries, and
// ContributedTo by ContributedTo.
func userFromGraphQL(u *githubapi.UserUser) *plugins.User {
	if u == nil {
		return nil
	}
	return &plugins.User{
		Login:                    u.Login,
		OwnsToken:                u.OwnsToken,
		Name:                     derefString(u.Name),
		Bio:                      derefString(u.Bio),
		AvatarURL:                u.AvatarUrl,
		CreatedAt:                u.CreatedAt,
		DatabaseID:               derefInt(u.DatabaseId),
		Location:                 derefString(u.Location),
		WebsiteURL:               derefString(u.WebsiteUrl),
		TwitterUsername:          u.TwitterUsername,
		Company:                  derefString(u.Company),
		SocialAccounts:           socialAccounts(u),
		Packages:                 totalCount(u.Packages),
		Followers:                connTotalFollowers(u),
		Following:                connTotalFollowing(u),
		Watching:                 connTotalWatching(u),
		SponsorshipsAsMaintainer: connTotalSponsorMaintainer(u),
		IssueComments:            connTotalIssueComments(u),
		Organizations:            connTotalOrganizations(u),
		Sponsoring:               connTotalSponsorshipsAsSponsor(u),
		Starred:                  connTotalStarred(u),
		Gists:                    connTotalGists(u),
		DiscussionsStarted:       connTotalDiscussionsStarted(u),
		DiscussionsComments:      connTotalDiscussionsComments(u),
		DiscussionAnswers:        connTotalDiscussionAnswers(u),
	}
}

// hydrateContributions fills the activity aggregates (commits / reviews /
// PRs / issues) and the trailing mini-calendar days on user. GitHub
// rejects a contributionsCollection selection that combines two or more
// aggregate fields
// (RESOURCE_LIMITS_EXCEEDED nulls the whole user), so each aggregate is
// fetched as its own single-field query and the calendar is
// reconstructed from windowed slices. The requests are issued
// sequentially: concurrent GraphQL requests on a single token trip
// GitHub's secondary rate limit (observed deterministically on Actions
// runners), and GitHub's guidance is to keep GraphQL calls serial.
//
// The aggregates cover the trailing year, or with Options.Indepth the
// account's lifetime, summed over lifetimeWindows.
//
// The aggregates are load-bearing: any failure fails UserContributions so
// the caller surfaces a real error rather than silently zeroed or partial
// counters. The private contributions and the calendar are optional: a
// failure logs a warning and leaves them out, unless ctx is done, which
// is an error so that a later call fetches everything again.
func (p *Provider) hydrateContributions(ctx context.Context, user *plugins.User) error {
	if user == nil {
		return nil
	}
	windows := []contributionWindow{{}}
	if p.indepth && !user.CreatedAt.IsZero() {
		windows = lifetimeWindows(user.CreatedAt, time.Now())
	}
	for _, total := range p.contributionTotals(user) {
		sum, err := total.sum(ctx, windows)
		if err != nil {
			if !total.optional {
				return err
			}
			// err itself may not be a context error, and memoize keeps
			// every other error for good.
			if ctxErr := ctx.Err(); ctxErr != nil {
				return ctxErr
			}
			p.logger.Warn("dataprovider: private contributions unavailable; leaving them out of the commit total",
				"login", p.login, "err", err)
		}
		*total.dst = sum
	}
	cal, err := p.CommitCalendar(ctx)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		p.logger.Warn("dataprovider: commit calendar unavailable; leaving the recent days out",
			"login", p.login, "err", err)
	}
	if cal != nil {
		user.RecentContributions = recentDaysFromWeeks(cal.Weeks, recentContributionDays)
	}
	return nil
}

// contributionWindow is the from..to range of a contributionsCollection
// query. The zero value selects GitHub's default, the trailing year.
type contributionWindow struct {
	from, to *time.Time
}

// contributionTotal is one contributionsCollection aggregate: fetch reads
// it for a window and dst is the user counter it fills.
type contributionTotal struct {
	fetch func(ctx context.Context, from, to *time.Time) (int, error)
	dst   *int
	// optional totals stay 0 when a query fails instead of failing
	// UserContributions.
	optional bool
}

// sum adds the aggregate up over windows. It returns 0 with the error of
// the first window that fails, never a partial sum.
func (t contributionTotal) sum(ctx context.Context, windows []contributionWindow) (int, error) {
	sum := 0
	for _, window := range windows {
		count, err := t.fetch(ctx, window.from, window.to)
		if err != nil {
			return 0, err
		}
		sum += count
	}
	return sum, nil
}

// contributionsError returns err, or an error for a response without a
// contributionsCollection when err is nil, so that a missing total never
// reads as 0.
func contributionsError(err error) error {
	if err != nil {
		return err
	}
	return errors.New("GitHub returned no contributionsCollection")
}

// contributionTotals lists the aggregates hydrateContributions fills on
// user. repositories_private: exclude leaves out RestrictedContributions,
// the contributions in private repositories the token cannot read.
func (p *Provider) contributionTotals(user *plugins.User) []contributionTotal {
	totals := []contributionTotal{
		{dst: &user.Commits, fetch: func(ctx context.Context, from, to *time.Time) (int, error) {
			resp, err := p.gql.UserContributionCommits(ctx, p.login, from, to)
			if err != nil || resp == nil || resp.User == nil || resp.User.ContributionsCollection == nil {
				return 0, contributionsError(err)
			}
			return resp.User.ContributionsCollection.TotalCommitContributions, nil
		}},
		{dst: &user.PullRequestsReviewed, fetch: func(ctx context.Context, from, to *time.Time) (int, error) {
			resp, err := p.gql.UserContributionPullRequestReviews(ctx, p.login, from, to)
			if err != nil || resp == nil || resp.User == nil || resp.User.ContributionsCollection == nil {
				return 0, contributionsError(err)
			}
			return resp.User.ContributionsCollection.TotalPullRequestReviewContributions, nil
		}},
		{dst: &user.PullRequestsOpened, fetch: func(ctx context.Context, from, to *time.Time) (int, error) {
			resp, err := p.gql.UserContributionPullRequests(ctx, p.login, from, to)
			if err != nil || resp == nil || resp.User == nil || resp.User.ContributionsCollection == nil {
				return 0, contributionsError(err)
			}
			return resp.User.ContributionsCollection.TotalPullRequestContributions, nil
		}},
		{dst: &user.IssuesOpened, fetch: func(ctx context.Context, from, to *time.Time) (int, error) {
			resp, err := p.gql.UserContributionIssues(ctx, p.login, from, to)
			if err != nil || resp == nil || resp.User == nil || resp.User.ContributionsCollection == nil {
				return 0, contributionsError(err)
			}
			return resp.User.ContributionsCollection.TotalIssueContributions, nil
		}},
	}
	if !p.skipPrivate {
		totals = append(totals, contributionTotal{dst: &user.RestrictedContributions, optional: true, fetch: func(ctx context.Context, from, to *time.Time) (int, error) {
			resp, err := p.gql.UserContributionRestricted(ctx, p.login, from, to)
			if err != nil || resp == nil || resp.User == nil || resp.User.ContributionsCollection == nil {
				return 0, contributionsError(err)
			}
			return resp.User.ContributionsCollection.RestrictedContributionsCount, nil
		}})
	}
	return totals
}

// lifetimeWindowDays is the width of a lifetimeWindows window. GitHub
// rejects a contributionsCollection window longer than a year.
const lifetimeWindowDays = 365

// lifetimeWindows splits the time from createdAt to now into consecutive
// windows of lifetimeWindowDays. GitHub also counts commits dated before
// the account was created, so for an account younger than GitHub's
// trailing year the windows start with that year: the lifetime total is
// never below the trailing year's. That year starts on a Sunday, up to a
// week before the day a year ago (observed 2026-12-27).
//
// GitHub counts every contribution of a UTC day a window touches (observed
// 2026-12-25), so the start is snapped back to midnight and each window
// ends a millisecond before the next begins: no day is counted twice. When
// a window would begin at now, it is only that instant, which still counts
// the day.
func lifetimeWindows(createdAt, now time.Time) []contributionWindow {
	from, now := createdAt.UTC(), now.UTC()
	if trailingYear := now.AddDate(-1, 0, -7); trailingYear.Before(from) {
		from = trailingYear
	}
	from = time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	var windows []contributionWindow
	for !from.After(now) {
		start, next := from, from.AddDate(0, 0, lifetimeWindowDays)
		end := next.Add(-time.Millisecond)
		if end.After(now) {
			end = now
		}
		windows = append(windows, contributionWindow{from: &start, to: &end})
		from = next
	}
	return windows
}

// organizationFromGraphQL converts the org payload into plugins.Organization.
// Members are NOT fetched here — the consumer (organization people plugin)
// pages through that connection separately. We populate the static header
// fields only.
func organizationFromGraphQL(o *githubapi.OrganizationOrganization) *plugins.Organization {
	if o == nil {
		return nil
	}
	return &plugins.Organization{
		Login:                    o.Login,
		Name:                     derefString(o.Name),
		Description:              derefString(o.Description),
		AvatarURL:                o.AvatarUrl,
		CreatedAt:                o.CreatedAt,
		DatabaseID:               derefInt(o.DatabaseId),
		Location:                 derefString(o.Location),
		WebsiteURL:               derefString(o.WebsiteUrl),
		TwitterUsername:          o.TwitterUsername,
		IsVerified:               o.IsVerified,
		Packages:                 totalCount(o.Packages),
		Sponsoring:               totalCount(o.SponsorshipsAsSponsor),
		SponsorshipsAsMaintainer: totalCount(o.SponsorshipsAsMaintainer),
		MembersCount:             totalCount(o.MembersWithRole),
	}
}

// organizationBasicFromGraphQL converts the fallback identity-only org
// payload into plugins.Organization. The connection counts the full
// query carries (packages, sponsorships, members) stay 0: the fallback
// runs for tokens that are refused those fields.
func organizationBasicFromGraphQL(o *githubapi.OrganizationBasicOrganization) *plugins.Organization {
	if o == nil {
		return nil
	}
	return &plugins.Organization{
		Login:           o.Login,
		Name:            derefString(o.Name),
		Description:     derefString(o.Description),
		AvatarURL:       o.AvatarUrl,
		CreatedAt:       o.CreatedAt,
		DatabaseID:      derefInt(o.DatabaseId),
		Location:        derefString(o.Location),
		WebsiteURL:      derefString(o.WebsiteUrl),
		TwitterUsername: o.TwitterUsername,
		IsVerified:      o.IsVerified,
	}
}

// totalCount returns c's totalCount, or 0 when GitHub returned no
// connection.
func totalCount[T any, C interface {
	*T
	GetTotalCount() int
}](c C) int {
	if c == nil {
		return 0
	}
	return c.GetTotalCount()
}

// fetchRepoResult drives the repository paging loop and folds the
// per-node accumulator + aggregated totals into a repoResult. Mirrors
// the base plugin's prior populateRepositories: on full completion it
// returns the accumulator with a nil error. On any other failure it
// returns the partial result gathered so far together with a non-nil
// error.
//
// A page that fails because the query is too heavy (queryTooHeavy) is
// fetched again with the batch halved
// (100→50→25→12→6→3→1). The batch never grows back: the size that
// worked is kept for the rest of the walk, as later pages cost about
// the same. A page that still fails at batch=1 ends the walk: by then
// GitHub has failed a page at every batch size, so another round is
// unlikely to succeed soon, and every remaining page would cost a
// request per repository.
//
// Pages are fetched WithoutRetryOn 502 and 504, the statuses of
// GitHub's GraphQL timeout, so the first one halves the batch at once
// instead of repeating a query that cannot finish in time. Other
// failures (500, 503, transport errors, rate limits) get the HTTP
// client's retries with backoff, then end the walk: a smaller page does
// not help while GitHub is unavailable.
//
// Observed 2026-12-10 against api.github.com, for a user with 1697
// repositories:
//   - Before WithoutRetryOn, a page of 100 hit GitHub's GraphQL
//     timeout (502 Bad Gateway after ~10-11s) on all five HTTP-level
//     attempts, spending about a minute repeating a query that could
//     not succeed.
//   - Every page cost ~150ms per repository whatever its size, so a
//     page of ~65 or more crosses the ~10s limit and page size barely
//     changes throughput; each timed-out page wastes ~11s instead.
//   - Halving (100 failed, then 34 pages of 50 at ~7.6s each) took 270s
//     of paging. Shrinking by 3/4 instead took 290s: 100, 75 and one of
//     56 timed out before it settled at 42. Halving fails fewest pages.
//   - In a later run both 100 and 50 timed out (502 after ~11s each), and
//     68 pages of 25 took ~4.1s each (~165ms per repository): the cost
//     varies between runs, so no fixed starting batch is always safe.
func (p *Provider) fetchRepoResult(ctx context.Context) (*repoResult, error) {
	prof, err := p.Profile(ctx)
	if err != nil {
		return nil, err
	}
	isUser := prof.Kind == plugins.ProfileKindUser
	state := &repoPagingState{batch: defaultRepoBatch, tokenOwner: isUser && prof.User != nil && prof.User.OwnsToken}

	for {
		pageCtx := httpx.WithoutRetryOn(ctx, http.StatusBadGateway, http.StatusGatewayTimeout)
		pageStart := time.Now()
		hasNext, endCursor, ferr := p.fetchOneRepoPage(pageCtx, isUser, state)
		elapsed := time.Since(pageStart).Round(time.Millisecond)
		if ferr == nil {
			p.logger.Debug("dataprovider: repositories page fetched",
				"login", p.login, "batch", state.batch, "elapsed", elapsed, "fetched", len(state.acc))
			if !hasNext || endCursor == nil || *endCursor == "" {
				res := state.result()
				res.refine = func() {
					if isUser {
						p.deferOwnerFixups(state.tokenOwner, state.counted, res.summary)
					}
					p.deferUniqueLogins(isUser, state.loginTargets, res.summary)
				}
				return res, nil
			}
			cursor := *endCursor
			state.cursor = &cursor
			continue
		}
		// A smaller repository batch cannot shrink a single repository's
		// language query. Replaying the batch could also double-count it.
		if errors.Is(ferr, errLanguagePage) || !queryTooHeavy(ferr) {
			return state.result(), fmt.Errorf("dataprovider: repositories(%q): %w", p.login, ferr)
		}
		if state.batch == 1 {
			return state.result(), fmt.Errorf("dataprovider: repositories(%q): page failed at batch=1 after %v: %w", p.login, elapsed, ferr)
		}
		next := max(state.batch/2, 1)
		p.logger.Warn("dataprovider: repositories page failed; halving batch",
			"login", p.login, "batch", state.batch, "next_batch", next, "elapsed", elapsed, "err", ferr)
		state.batch = next
	}
}

// synthesizeRepoResult builds a one-element repoResult from the single
// Repo fetch for repository-template mode, mirroring the legacy
// base.runRepository synthesis (upstream template.mjs:14-17). User-
// centric plugins (languages / activity / stargazers / ...) then operate
// in repo scope without special-casing.
//
// SkipPrivate (repositories_private: exclude) is intentionally NOT
// honoured here: the user explicitly named the target repo via
// `--repo owner/name`, so dropping it would silently erase the single
// repo they asked for. The filter only governs the implicit
// account-wide paging walk (fetchOneRepoPage).
func (p *Provider) synthesizeRepoResult(ctx context.Context) (*repoResult, error) {
	r, err := p.fetchRepo(ctx)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return &repoResult{repos: nil, summary: &plugins.ComputedRepositories{}}, nil
	}
	syntheticRepo := plugins.Repository{
		NodeID:        r.NodeID,
		NameWithOwner: r.Owner + "/" + r.Name,
		Description:   r.Description,
		Stars:         r.Stargazers,
		Forks:         r.Forks,
		Watchers:      r.Watchers,
		Releases:      r.Releases,
		Languages:     append([]plugins.LanguageStat(nil), r.Languages...),
	}
	if r.PrimaryLanguage != "" {
		lang := plugins.LanguageStat{
			Name:  r.PrimaryLanguage,
			Color: r.PrimaryLanguageColor,
		}
		syntheticRepo.Language = &lang
		if len(syntheticRepo.Languages) == 0 {
			syntheticRepo.Languages = []plugins.LanguageStat{{
				Name:  r.PrimaryLanguage,
				Color: r.PrimaryLanguageColor,
				Size:  1,
			}}
		}
	}
	return &repoResult{
		repos: []plugins.Repository{syntheticRepo},
		all:   []plugins.Repository{syntheticRepo},
		summary: &plugins.ComputedRepositories{
			Count:      1,
			Stargazers: r.Stargazers,
			Forks:      r.Forks,
			Watchers:   r.Watchers,
		},
	}, nil
}

// repoPagingState is dataprovider's equivalent of the legacy base
// pagingState. It carries the per-node accumulator and the totals
// aggregated alongside it (stargazers / forks / watchers / releases /
// packages / disk usage / deployments / issues / pull requests /
// license buckets).
type repoPagingState struct {
	batch  int
	cursor *string
	acc    []plugins.Repository
	// all is acc with the forks repositories_forks leaves out, which
	// skippedForks counts.
	all          []plugins.Repository
	skippedForks int
	// loginTargets are the repositories of acc whose watchers and
	// stargazers the deferUniqueLogins fixup lists.
	loginTargets []loginTarget

	// tokenOwner is set when the token belongs to the rendered user, so
	// the pages carry viewerSubscription / viewerHasStarred.
	tokenOwner bool
	// counted holds the nameWithOwner of each repository of a user's
	// acc, for deferOwnerFixups.
	counted []string
	// ownerWatched and ownerStarred count the repositories of acc the
	// rendered user watches and starred, from the pages of a token of
	// their own, which result leaves out of the watcher and stargazer
	// totals.
	ownerWatched int
	ownerStarred int

	count         int
	stargazers    int
	forks         int
	forked        int
	watchers      int
	releases      int
	packages      int
	diskUsage     int
	deployments   int
	issues        int
	pullRequests  int
	licenseCounts map[string]int
	// licensedRepos counts repositories that reported a non-nil
	// licenseInfo.name. It is the denominator for the LicensePreference
	// percentage so the figures sum to 100% across the licensed subset.
	licensedRepos int
}

// result snapshots the accumulator + totals into a repoResult.
func (s *repoPagingState) result() *repoResult {
	owner := ownerCounts(s.tokenOwner, s.counted)
	return &repoResult{
		repos: s.acc,
		all:   s.all,
		summary: &plugins.ComputedRepositories{
			Count:             s.count - s.skippedForks,
			Stargazers:        max(s.stargazers-s.ownerStarred, 0),
			Forks:             s.forks,
			Forked:            s.forked,
			Watchers:          max(s.watchers-s.ownerWatched, 0),
			Releases:          s.releases,
			Packages:          s.packages,
			DiskUsage:         s.diskUsage,
			Deployments:       s.deployments,
			Issues:            s.issues,
			PullRequests:      s.pullRequests,
			LicensePreference: topLicenseShares(s.licenseCounts, s.licensedRepos, licensePreferenceTopN),
			OwnerWatches:      owner,
			OwnerStars:        owner,
		},
	}
}

func (p *Provider) fetchOneRepoPage(ctx context.Context, isUser bool, state *repoPagingState) (bool, *string, error) {
	if isUser {
		resp, err := p.gql.UserRepositories(ctx, p.login, state.batch, state.cursor, state.tokenOwner)
		if err != nil {
			return false, nil, err
		}
		if resp == nil || resp.User == nil || resp.User.Repositories == nil {
			return false, nil, nil
		}
		conn := resp.User.Repositories
		if state.count == 0 {
			state.count = conn.TotalCount
		}
		for _, node := range conn.Nodes {
			if node == nil {
				continue
			}
			// repositories_private: exclude drops private nodes before
			// they reach the accumulator so both Computed.RepositoryList
			// AND every aggregate counter reflect the public subset.
			// The totalCount above is the unfiltered server-side total,
			// so while filtering it is overwritten with len(state.all)
			// at the end to match the visible list; otherwise it stays
			// the server-side total.
			if p.skipPrivate && node.IsPrivate {
				continue
			}
			repo := p.hideRepository(repositoryFromUserNode(node), node.FullDatabaseId)
			repo.Languages, err = p.repositoryLanguages(ctx, node.Id, node.Languages)
			if err != nil {
				return false, nil, err
			}
			state.all = append(state.all, repo)
			// repositories_forks: as upstream's base fetch, forks stay out
			// of the list and every total unless the input is set.
			if node.IsFork && !p.includeForks {
				state.skippedForks++
				continue
			}
			state.acc = append(state.acc, repo)
			state.counted = append(state.counted, node.NameWithOwner)
			if node.ViewerSubscription != nil && *node.ViewerSubscription == githubapi.SubscriptionStateSubscribed {
				state.ownerWatched++
			}
			if node.ViewerHasStarred {
				state.ownerStarred++
			}
			state.loginTargets = append(state.loginTargets, newLoginTarget(node.NameWithOwner, repo, node.StargazerCount, totalCount(node.Watchers)))
			state.stargazers += node.StargazerCount
			state.forks += node.ForkCount
			if node.IsFork {
				state.forked++
			}
			if node.Watchers != nil {
				state.watchers += node.Watchers.TotalCount
			}
			if node.Issues != nil {
				state.issues += node.Issues.TotalCount
			}
			if node.PullRequests != nil {
				state.pullRequests += node.PullRequests.TotalCount
			}
			if node.Releases != nil {
				state.releases += node.Releases.TotalCount
			}
			if node.Packages != nil {
				state.packages += node.Packages.TotalCount
			}
			if node.DiskUsage != nil {
				state.diskUsage += *node.DiskUsage
			}
			if node.Deployments != nil {
				state.deployments += node.Deployments.TotalCount
			}
			if node.LicenseInfo != nil && node.LicenseInfo.Name != "" {
				if state.licenseCounts == nil {
					state.licenseCounts = map[string]int{}
				}
				state.licenseCounts[licenseLabel(node.LicenseInfo.Name, node.LicenseInfo.SpdxId, node.LicenseInfo.Nickname)]++
				state.licensedRepos++
			}
		}
		if p.skipPrivate {
			state.count = len(state.all)
		}
		pi := conn.PageInfo
		return pi.HasNextPage, pi.EndCursor, nil
	}
	resp, err := p.gql.OrganizationRepositories(ctx, p.login, state.batch, state.cursor)
	if err != nil {
		return false, nil, err
	}
	if resp == nil || resp.Organization == nil || resp.Organization.Repositories == nil {
		return false, nil, nil
	}
	conn := resp.Organization.Repositories
	if state.count == 0 {
		state.count = conn.TotalCount
	}
	for _, node := range conn.Nodes {
		if node == nil {
			continue
		}
		// repositories_private: exclude, see the symmetric user-branch
		// comment above. Same rationale — drop private nodes before
		// the accumulator so both list and aggregates exclude them.
		if p.skipPrivate && node.IsPrivate {
			continue
		}
		repo := p.hideRepository(repositoryFromOrgNode(node), node.FullDatabaseId)
		repo.Languages, err = p.repositoryLanguages(ctx, node.Id, node.Languages)
		if err != nil {
			return false, nil, err
		}
		state.all = append(state.all, repo)
		// repositories_forks: as upstream's base fetch, forks stay out
		// of the list and every total unless the input is set.
		if node.IsFork && !p.includeForks {
			state.skippedForks++
			continue
		}
		state.acc = append(state.acc, repo)
		state.loginTargets = append(state.loginTargets, newLoginTarget(node.NameWithOwner, repo, node.StargazerCount, totalCount(node.Watchers)))
		state.stargazers += node.StargazerCount
		state.forks += node.ForkCount
		if node.IsFork {
			state.forked++
		}
		if node.Watchers != nil {
			state.watchers += node.Watchers.TotalCount
		}
		if node.Issues != nil {
			state.issues += node.Issues.TotalCount
		}
		if node.PullRequests != nil {
			state.pullRequests += node.PullRequests.TotalCount
		}
		if node.Releases != nil {
			state.releases += node.Releases.TotalCount
		}
		if node.Packages != nil {
			state.packages += node.Packages.TotalCount
		}
		if node.DiskUsage != nil {
			state.diskUsage += *node.DiskUsage
		}
		if node.Deployments != nil {
			state.deployments += node.Deployments.TotalCount
		}
		if node.LicenseInfo != nil && node.LicenseInfo.Name != "" {
			if state.licenseCounts == nil {
				state.licenseCounts = map[string]int{}
			}
			state.licenseCounts[licenseLabel(node.LicenseInfo.Name, node.LicenseInfo.SpdxId, node.LicenseInfo.Nickname)]++
			state.licensedRepos++
		}
	}
	if p.skipPrivate {
		state.count = len(state.all)
	}
	pi := conn.PageInfo
	return pi.HasNextPage, pi.EndCursor, nil
}

var errLanguagePage = errors.New("dataprovider: repository languages")

// The display limit applies after summing bytes across repositories.
// Each connection must be exhausted even when only one bar will be shown.
func (p *Provider) repositoryLanguages(ctx context.Context, nodeID string, page *githubapi.LanguagePage) ([]plugins.LanguageStat, error) {
	var languages []plugins.LanguageStat
	for page != nil {
		for _, edge := range page.Edges {
			if edge == nil || edge.Node == nil {
				continue
			}
			languages = append(languages, plugins.LanguageStat{
				Name: edge.Node.Name, Color: derefString(edge.Node.Color), Size: edge.Size,
			})
		}
		info := page.PageInfo
		if info == nil || !info.HasNextPage || info.EndCursor == nil {
			break
		}
		next, err := p.gql.RepositoryLanguages(ctx, nodeID, *info.EndCursor)
		if err != nil {
			return nil, fmt.Errorf("%w: %w", errLanguagePage, err)
		}
		page = next
	}
	return languages, nil
}

// fetchCommitCalendar reconstructs the trailing-year contribution
// calendar from windowed contributionsCollection(from,to) queries and
// returns it. nil with a nil error when the payload is absent
// (organization profile, fresh user account). A single whole-year
// selection is rejected by GitHub's per-request resource limit, so the
// year is split into consecutive windows of at most calendarWindowDays
// and the returned weeks are concatenated. TotalContributions is
// reconstructed as the sum of the per-day counts (no day appears in two
// windows because each window ends one millisecond before the next
// begins).
func (p *Provider) fetchCommitCalendar(ctx context.Context) (*plugins.ContributionCalendar, error) {
	weeks, err := p.fetchCalendarWeeks(ctx, time.Now().UTC())
	if err != nil {
		return nil, fmt.Errorf("dataprovider: calendar(%q): %w", p.login, err)
	}
	if len(weeks) == 0 {
		return nil, nil
	}
	total := 0
	for _, w := range weeks {
		for _, d := range w.Days {
			total += d.ContributionCount
		}
	}
	return &plugins.ContributionCalendar{
		TotalContributions: total,
		Weeks:              weeks,
	}, nil
}

// fetchCalendarWeeks pages the trailing year ending at now in
// calendarWindowDays-wide windows and concatenates the returned weeks.
func (p *Provider) fetchCalendarWeeks(ctx context.Context, now time.Time) ([]plugins.ContributionWeek, error) {
	var weeks []plugins.ContributionWeek
	for _, w := range calendarWindows(now) {
		resp, err := p.gql.UserIsocalendar(ctx, p.login, w[0], w[1])
		if err != nil {
			return nil, err
		}
		if resp == nil || resp.User == nil || resp.User.ContributionsCollection == nil ||
			resp.User.ContributionsCollection.ContributionCalendar == nil {
			continue
		}
		weeks = append(weeks, weeksFromIsocalendar(resp.User.ContributionsCollection.ContributionCalendar.Weeks)...)
	}
	return weeks, nil
}

// calendarWindows splits the trailing year ending at now into
// consecutive [from, to] ranges of calendarWindowDays each. The start is
// snapped back to the previous Sunday at UTC midnight (mirroring GitHub's
// Sunday-first calendar weeks, as isocalendar does) and each window is a
// whole number of weeks, so every window boundary falls on a Sunday and
// no calendar week is split across two windows. Each range ends one
// millisecond before the next begins so GitHub never reports a boundary
// day in two adjacent windows.
func calendarWindows(now time.Time) [][2]time.Time {
	now = now.UTC()
	start := previousSundayUTC(now.AddDate(-1, 0, 0))
	var out [][2]time.Time
	for from := start; from.Before(now); {
		to := from.AddDate(0, 0, calendarWindowDays)
		if to.After(now) {
			to = now
		}
		out = append(out, [2]time.Time{from, to.Add(-time.Millisecond)})
		from = to
	}
	return out
}

// previousSundayUTC snaps t back to the most recent Sunday at 00:00:00
// UTC so calendar windows align with GitHub's Sunday-first weeks.
func previousSundayUTC(t time.Time) time.Time {
	t = t.UTC()
	t = t.AddDate(0, 0, -int(t.Weekday()))
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// isTransient reports whether err is a failure that repeating the same
// GraphQL request later can succeed past: a 500 or 503
// (httpx.StatusError.Transient). A query too heavy for GitHub's time
// limit is not transient; see queryTooHeavy.
//
// Note: githubapi.ErrEmptyGraphQLResponse is deliberately excluded. GitHub
// emits the `{"data": null}` shape from its secondary rate limit path (see
// #732); the block self-heals on the server side and additional retries
// (batch-halving or otherwise) only add load to the exact quota that just
// rejected us. Propagate the error instead so the plugin can surface a
// real signal.
func isTransient(err error) bool {
	if err == nil {
		return false
	}
	var serr *httpx.StatusError
	return errors.As(err, &serr) && serr.Transient()
}

// queryTooHeavy reports whether err is GitHub giving up on a GraphQL
// query that ran past its execution time limit (about 10s). Repeating
// the query fails the same way; asking for less (a smaller page) can
// succeed. GitHub reports it as a 502 Bad Gateway, or 504 Gateway
// Timeout, after about 10s.
//
// A 200 response with an empty or cut-off body fails genqlient's JSON
// decode with a bare io.EOF (or io.ErrUnexpectedEOF). Observed 2026-12-10
// against api.github.com: after a page of 100 repositories hit the
// timeout (502), the batch-50 request failed this way about 11s later,
// which looks like the same limit.
//
// A network timeout, the HTTP client's own deadline expiring before
// GitHub answered, is counted too: a query too slow to finish is its
// likely cause.
func queryTooHeavy(err error) bool {
	var nerr net.Error
	if errors.As(err, &nerr) && nerr.Timeout() {
		return true
	}
	var serr *httpx.StatusError
	if errors.As(err, &serr) {
		return serr.StatusCode == http.StatusBadGateway || serr.StatusCode == http.StatusGatewayTimeout
	}
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}
