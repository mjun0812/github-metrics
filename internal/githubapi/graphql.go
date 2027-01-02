package githubapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Khan/genqlient/graphql"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/httpx"
	fixtures "github.com/mjun0812/github-metrics/tests/fixtures/github/graphql"
)

//go:generate go run ../tools/gen-graphql

// DefaultGraphQLURL is the production GraphQL endpoint.
const DefaultGraphQLURL = "https://api.github.com/graphql"

// GraphQL wraps the genqlient client with the project's standard
// transport (retryable HTTP + MOCKED_TOKEN panic guard) and exposes
// the typed query methods that plugins consume.
type GraphQL struct {
	client     graphql.Client
	httpClient *http.Client
	baseURL    string
	tokenKind  TokenKind
}

// NewMockGraphQL serves the offline demo without an HTTP transport.
func NewMockGraphQL() *GraphQL {
	return &GraphQL{client: fixtures.Client{}, tokenKind: TokenMocked}
}

// NewGraphQL constructs the GraphQL client. The token is validated and
// classified up front; for TokenMocked the transport is wrapped in
// [newMockedGuard] so any request that escapes to a real GitHub host
// fails loudly (FR-017). customBaseURL gets /graphql appended to its
// path when the path does not end with it.
func NewGraphQL(token config.Token, customBaseURL string, opts httpx.Options) (*GraphQL, error) {
	if err := ValidateToken(token.Reveal()); err != nil {
		return nil, err
	}
	kind := ClassifyToken(token.Reveal())
	if kind == TokenMocked {
		opts.Transport = newMockedGuard(opts.Transport)
	}

	opts.ObserveAttempt = graphqlRequest.record

	base := graphQLEndpoint(customBaseURL)

	// Wrap the project's retryable http.Client with a header-injecting
	// RoundTripper so every outbound GraphQL request gets the standard
	// Authorization and Accept headers without callers having to know.
	inner := httpx.New(opts).HTTPClient()
	authedClient := &http.Client{
		Transport: &graphqlAuthTransport{
			inner: inner.Transport,
			token: token,
			kind:  kind,
		},
		Timeout: inner.Timeout,
	}

	// Wrap the stock genqlient client in emptyDataGuardClient so a
	// GitHub reply of `{"data": null}` (secondary rate limit / abuse
	// heuristic) surfaces as ErrEmptyGraphQLResponse instead of being
	// swallowed as a zero-valued success (#732).
	return &GraphQL{
		client:     newEmptyDataGuardClient(graphql.NewClient(base, authedClient)),
		httpClient: authedClient,
		baseURL:    base,
		tokenKind:  kind,
	}, nil
}

// graphQLEndpoint returns the GraphQL endpoint for base, appending
// /graphql to its path when the path does not already end with it, as
// upstream's octokit does for github_api_graphql; a query string or
// fragment stays after the path. "" gives DefaultGraphQLURL.
func graphQLEndpoint(base string) string {
	if base == "" {
		return DefaultGraphQLURL
	}
	path, queryAndFragment := base, ""
	if queryStart := strings.IndexAny(base, "?#"); queryStart >= 0 {
		path, queryAndFragment = base[:queryStart], base[queryStart:]
	}
	path = strings.TrimRight(path, "/")
	if strings.HasSuffix(path, "/graphql") {
		return path + queryAndFragment
	}
	return path + "/graphql" + queryAndFragment
}

// Client exposes the underlying genqlient client.
func (g *GraphQL) Client() graphql.Client { return g.client }

// BaseURL returns the configured GraphQL endpoint.
func (g *GraphQL) BaseURL() string { return g.baseURL }

// TokenKind reports how the credential classified.
func (g *GraphQL) TokenKind() TokenKind { return g.tokenKind }

// User fetches the typed [UserUser] payload by login.
func (g *GraphQL) User(ctx context.Context, login string) (*UserResponse, error) {
	return User(ctx, g.client, login)
}

// Organization fetches the typed [OrganizationOrganization] payload by login.
func (g *GraphQL) Organization(ctx context.Context, login string) (*OrganizationResponse, error) {
	return Organization(ctx, g.client, login)
}

// OrganizationBasic fetches the public identity fields of an
// organization: the subset of [GraphQL.Organization] every token can
// read. A GitHub Actions installation token (a workflow's GITHUB_TOKEN)
// is refused fields such as membersWithRole, and GraphQL's non-null
// propagation then nulls out the whole organization object, so the full
// query answers errors with no data for it. The profile lookup falls
// back to this query before concluding the login does not exist.
func (g *GraphQL) OrganizationBasic(ctx context.Context, login string) (*OrganizationBasicResponse, error) {
	return OrganizationBasic(ctx, g.client, login)
}

// Repository fetches the typed [RepositoryRepository] payload for a
// single owner/name pair. Used by the M7 base plugin's repository
// fetch path.
func (g *GraphQL) Repository(ctx context.Context, login, repo string) (*RepositoryResponse, error) {
	return Repository(ctx, g.client, login, repo)
}

// RepositoryLanguages fetches the next page by node ID so private
// repository names are not needed for pagination.
func (g *GraphQL) RepositoryLanguages(ctx context.Context, id, after string) (*LanguagePage, error) {
	response, err := RepositoryLanguages(ctx, g.client, id, after)
	if err != nil {
		return nil, err
	}
	if response.Node != nil {
		if repo, ok := (*response.Node).(*RepositoryLanguagesNodeRepository); ok && repo.Languages != nil {
			return repo.Languages, nil
		}
	}
	return nil, errors.New("missing repository language page")
}

// UserRepositories returns up to `first` owner-affiliated repositories
// for the given login, starting after the `after` cursor (or from the
// beginning when after is nil). Callers thread the
// `pageInfo.endCursor` from one response into the next to walk the
// entire connection; the base plugin's repositories.go does so with a
// batch-halving retry strategy that mirrors upstream. tokenOwner, set
// when the token belongs to login, adds whether the token's owner watches
// and starred each repository.
func (g *GraphQL) UserRepositories(ctx context.Context, login string, first int, after *string, tokenOwner bool) (*UserRepositoriesResponse, error) {
	return UserRepositories(ctx, g.client, login, first, after, tokenOwner)
}

// UserWatching fetches a page of 100 of the repositories login watches,
// from the `after` cursor.
func (g *GraphQL) UserWatching(ctx context.Context, login string, after *string) (*UserWatchingResponse, error) {
	return UserWatching(ctx, g.client, login, after)
}

// UserStarredNames fetches a page of the names of 100 of the
// repositories login starred, from the `after` cursor.
func (g *GraphQL) UserStarredNames(ctx context.Context, login string, after *string) (*UserStarredNamesResponse, error) {
	return UserStarredNames(ctx, g.client, login, after)
}

// OrganizationRepositories is the organization-side equivalent of
// [UserRepositories]. The `after` cursor is threaded for paging the
// same way.
func (g *GraphQL) OrganizationRepositories(ctx context.Context, login string, first int, after *string) (*OrganizationRepositoriesResponse, error) {
	return OrganizationRepositories(ctx, g.client, login, first, after)
}

// RepositoryWatchers fetches a page of the logins watching the
// repository owner/name, first at most 100, from the `after` cursor.
func (g *GraphQL) RepositoryWatchers(ctx context.Context, owner, name string, first int, after *string) (*RepositoryWatchersResponse, error) {
	return RepositoryWatchers(ctx, g.client, owner, name, first, after)
}

// OrganizationMembers fetches a page of an organization's members. The
// `after` cursor enables paging. size bounds the fetched avatar
// resolution via avatarUrl(size:) so embedded base64 stays small.
func (g *GraphQL) OrganizationMembers(ctx context.Context, login string, first, size int, after *string) (*OrganizationMembersResponse, error) {
	return OrganizationMembers(ctx, g.client, login, first, size, after)
}

// UserContributionCommits fetches the commit-contribution total of the
// window from..to, at most a year long, or of the trailing year when both
// are nil. GitHub counts whole UTC days, so windows that meet within a
// day both count that day. Split into its own query operation because
// GitHub's per-request resource limit on the contributionsCollection
// subtree rejects two or more aggregate fields in a single request.
func (g *GraphQL) UserContributionCommits(ctx context.Context, login string, from, to *time.Time) (*UserContributionCommitsResponse, error) {
	return UserContributionCommits(ctx, g.client, login, from, to)
}

// UserContributionPullRequestReviews fetches the
// pull-request-review-contribution total. It takes the same window, and
// is isolated for the same reason, as [GraphQL.UserContributionCommits].
func (g *GraphQL) UserContributionPullRequestReviews(ctx context.Context, login string, from, to *time.Time) (*UserContributionPullRequestReviewsResponse, error) {
	return UserContributionPullRequestReviews(ctx, g.client, login, from, to)
}

// UserContributionPullRequests fetches the pull-request-contribution
// total. It takes the same window, and is isolated for the same reason,
// as [GraphQL.UserContributionCommits].
func (g *GraphQL) UserContributionPullRequests(ctx context.Context, login string, from, to *time.Time) (*UserContributionPullRequestsResponse, error) {
	return UserContributionPullRequests(ctx, g.client, login, from, to)
}

// UserContributionIssues fetches the issue-contribution total.
// It takes the same window, and is isolated for the same reason, as
// [GraphQL.UserContributionCommits].
func (g *GraphQL) UserContributionIssues(ctx context.Context, login string, from, to *time.Time) (*UserContributionIssuesResponse, error) {
	return UserContributionIssues(ctx, g.client, login, from, to)
}

// UserContributionRestricted fetches the number of contributions, of every
// kind, in private repositories the token cannot read. It takes the same
// window, and is isolated for the same reason, as
// [GraphQL.UserContributionCommits].
func (g *GraphQL) UserContributionRestricted(ctx context.Context, login string, from, to *time.Time) (*UserContributionRestrictedResponse, error) {
	return UserContributionRestricted(ctx, g.client, login, from, to)
}

// UserRepositoriesContributedTo fetches the "contributed to N
// repositories" counter. Isolated into its own request because on
// high-activity accounts this single field also trips GitHub's
// per-request resource limit; callers treat a failure as a hidden
// counter rather than a profile-wide error.
func (g *GraphQL) UserRepositoriesContributedTo(ctx context.Context, login string) (*UserRepositoriesContributedToResponse, error) {
	return UserRepositoriesContributedTo(ctx, g.client, login)
}

// UserIsocalendar fetches the contribution calendar for an explicit
// from/to window. The isocalendar plugin issues it in 4-week chunks
// (mirroring upstream) so GitHub normalizes each chunk's heatmap colors
// against the chunk-local maximum instead of the whole-year maximum
// (see #467).
func (g *GraphQL) UserIsocalendar(ctx context.Context, login string, from, to time.Time) (*UserIsocalendarResponse, error) {
	return UserIsocalendar(ctx, g.client, login, from, to)
}

// UserStarredRepositories fetches the user's most-recently starred
// repositories (most-recent first). Consumed by the "stars" plugin.
func (g *GraphQL) UserStarredRepositories(ctx context.Context, login string, first int) (*UserStarredRepositoriesResponse, error) {
	return UserStarredRepositories(ctx, g.client, login, first)
}

// UserReactions fetches the per-emoji reaction content (and totalCount)
// across the user's issues and issue comments. Consumed by the
// "reactions" plugin. The reactions connection is paginated with
// last: 100 because GitHub rejects a bare nodes selection on a
// connection without a first/last argument (see #472). A first of 0 or
// less leaves that connection out of the query.
func (g *GraphQL) UserReactions(ctx context.Context, login string, issuesFirst, commentsFirst int) (*UserReactionsResponse, error) {
	return UserReactions(ctx, g.client, login, issuesFirst, commentsFirst, issuesFirst > 0, commentsFirst > 0)
}

// UserFollowers fetches a page of the user's followers and of whom they
// follow, each only when asked for and after its own cursor. Consumed
// by the "people" plugin. size bounds the fetched avatar resolution via
// avatarUrl(size:) so embedded base64 stays small.
func (g *GraphQL) UserFollowers(ctx context.Context, login string, first, size int, followers bool, followersAfter *string, following bool, followingAfter *string) (*UserFollowersResponse, error) {
	return UserFollowers(ctx, g.client, login, first, size, followers, followersAfter, following, followingAfter)
}

// ViewerSponsors fetches sponsorshipsAsMaintainer (active + past) and
// sponsorsListing.activeGoal. Consumed by the "sponsors" plugin (spec 013).
func (g *GraphQL) ViewerSponsors(ctx context.Context, activeFirst, pastFirst int) (*ViewerSponsorsResponse, error) {
	return ViewerSponsors(ctx, g.client, activeFirst, pastFirst)
}

// ViewerSponsorships fetches sponsorshipsAsSponsor (the maintainers
// the viewer is currently sponsoring). Consumed by the "sponsorships"
// plugin (spec 013).
func (g *GraphQL) ViewerSponsorships(ctx context.Context, first int) (*ViewerSponsorshipsResponse, error) {
	return ViewerSponsorships(ctx, g.client, first)
}

// UserNotable fetches the repositories a user contributed to on other
// users'/organizations' accounts, ordered by stargazers, for the
// "notable" plugin (issue #447). `types` selects the contribution kinds
// (commit / pull_request / issue) and `self` (upstream
// plugin_notable_self, default no) controls whether the user's own
// repositories are included.
func (g *GraphQL) UserNotable(ctx context.Context, login string, first int, after *string, types []RepositoryContributionType, self *bool) (*UserNotableResponse, error) {
	return UserNotable(ctx, g.client, login, first, after, types, self)
}

// UserContributedRepositories fetches the first repositories on other
// accounts that login committed to, most recently updated first. The
// languages plugin's indepth analysis clones them.
func (g *GraphQL) UserContributedRepositories(ctx context.Context, login string, first int) (*UserContributedRepositoriesResponse, error) {
	return UserContributedRepositories(ctx, g.client, login, first)
}

// RepositoriesStargazers fetches the first page of up to 100 stargazers,
// newest first, of each repository with one of the given node IDs.
// Consumed by the "stargazers" plugin.
func (g *GraphQL) RepositoriesStargazers(ctx context.Context, ids []string) (*RepositoriesStargazersResponse, error) {
	return RepositoriesStargazers(ctx, g.client, ids)
}

// RepositoryStargazers fetches one page of up to 100 stargazers of
// owner/name, newest first, starting after the given cursor (nil for the
// first page). Consumed by the "stargazers" plugin.
func (g *GraphQL) RepositoryStargazers(ctx context.Context, owner, name string, after *string) (*RepositoryStargazersResponse, error) {
	return RepositoryStargazers(ctx, g.client, owner, name, after)
}

// UserPinnedItems fetches the repositories a user pinned on their
// profile, for the "repositories" plugin's Pinned slot.
func (g *GraphQL) UserPinnedItems(ctx context.Context, login string, first int) (*UserPinnedItemsResponse, error) {
	return UserPinnedItems(ctx, g.client, login, first)
}

// OrganizationPinnedItems fetches the repositories an organization
// pinned on its profile, for the "repositories" plugin's Pinned slot.
func (g *GraphQL) OrganizationPinnedItems(ctx context.Context, login string, first int) (*OrganizationPinnedItemsResponse, error) {
	return OrganizationPinnedItems(ctx, g.client, login, first)
}

// UserLists fetches the user's starlists (user.lists) and their items
// in a single round-trip. Consumed by the "starlists" plugin (spec 014).
func (g *GraphQL) UserLists(ctx context.Context, login string, listsFirst, itemsFirst int) (*UserListsResponse, error) {
	return UserLists(ctx, g.client, login, listsFirst, itemsFirst)
}

// UserListItems fetches a page of a starlist's items by the list's node
// id. The `after` cursor enables paging past the first page UserLists
// returns.
func (g *GraphQL) UserListItems(ctx context.Context, id string, first int, after *string) (*UserListItemsResponse, error) {
	return UserListItems(ctx, g.client, id, first, after)
}

// graphqlAuthTransport adds the Authorization and Accept headers that
// every GitHub GraphQL request needs. inner may be nil, in which case
// http.DefaultTransport is used.
type graphqlAuthTransport struct {
	inner http.RoundTripper
	token config.Token
	kind  TokenKind
}

// RoundTrip implements http.RoundTripper.
func (t *graphqlAuthTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req2 := req.Clone(req.Context())
	if req2.Header == nil {
		req2.Header = http.Header{}
	}
	if req2.Header.Get("Accept") == "" {
		req2.Header.Set("Accept", "application/vnd.github+json")
	}
	// GitHub rejects requests carrying the Go default User-Agent
	// ("Go-http-client/1.1") as bot/abuse traffic with a 403 (no GraphQL
	// errors body, just {"data":null}). The REST client sets a real UA
	// via httpx, but genqlient's GraphQL transport otherwise sends none —
	// so every base/plugin GraphQL call went out unidentified and got
	// blocked. Set the project UA here to match the REST client.
	if req2.Header.Get("User-Agent") == "" {
		req2.Header.Set("User-Agent", httpx.DefaultUserAgent)
	}
	if t.kind == TokenClassic || t.kind == TokenMocked {
		if req2.Header.Get("Authorization") == "" {
			req2.Header.Set("Authorization", "bearer "+t.token.Reveal())
		}
	}
	inner := t.inner
	if inner == nil {
		inner = http.DefaultTransport
	}
	return inner.RoundTrip(req2)
}
