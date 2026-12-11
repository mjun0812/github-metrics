// Package notable owns the M4 "notable" plugin. The Go port mirrors
// upstream source/plugins/notable: it lists the repositories the page
// user contributed to on *other* users'/organizations' accounts
// (user.repositoriesContributedTo), defaulting to organization-owned
// repositories only and excluding the user's own repositories. See
// issue #447.
package notable

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/privacy"
)

// Name is the canonical plugin slug.
const Name = "notable"

// defaultLimit caps the number of aggregated contributions rendered.
const defaultLimit = 5

// notablePageSize is the per-page count requested from
// repositoriesContributedTo (upstream defaults to 100 via
// repositories.batch). The connection is already ordered by stargazers
// descending so the most notable contributions surface first.
const notablePageSize = 100

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &notablePlugin{}

func init() {
	plugins.Register(Plugin)
}

type notablePlugin struct{}

func (p *notablePlugin) Name() string { return Name }

// Result is the JSON payload published under data.Plugins["notable"].
type Result struct {
	Skipped       bool             `json:"skipped,omitempty"`
	SkippedReason string           `json:"-"`
	List          []NotableContrib `json:"list"`
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (result *Result) IsSkipped() bool { return result != nil && result.Skipped }

// ForJSON leaves the entries of private repositories out of List: an
// owner's entry is kept while it is shown for a public repository.
func (result *Result) ForJSON(private *privacy.Repos) any {
	if result == nil {
		return result
	}
	shown := *result
	shown.List = make([]NotableContrib, 0, len(result.List))
	for _, entry := range result.List {
		if !entry.private {
			shown.List = append(shown.List, entry)
		}
	}
	return &shown
}

// NotableContrib mirrors one entry from the upstream notable
// contributions list. Each entry renders an avatar + chip label and,
// in indepth mode, additional gauge visualizations for the
// per-repository commit / star / issue / pull counters. See
// source/plugins/notable/index.mjs and source/templates/classic/
// partials/notable.ejs.
type NotableContrib struct {
	// Name is the rendered chip label (without the leading "@").
	// Upstream uses the owner segment (handle.split("/").shift(), e.g.
	// "@huggingface") by default, or the full "owner/repo" handle when
	// plugin_notable_repositories is enabled.
	Name string `json:"name"`
	// AvatarURL is the owner avatar shown on the chip.
	AvatarURL string `json:"avatar,omitempty"`
	// Organization marks the chip as an organization (upstream toggles
	// the `organization` avatar CSS class accordingly).
	Organization bool `json:"organization,omitempty"`

	Login   string `json:"login"`
	Repo    string `json:"repo"`
	Title   string `json:"title"`
	Type    string `json:"type"`
	Indepth bool   `json:"indepth"`

	Description    string `json:"description,omitempty"`
	StargazerCount int    `json:"stargazerCount,omitempty"`
	ForkCount      int    `json:"forkCount,omitempty"`

	// Indepth-only per-repository statistics. The Go port populates
	// these from the GraphQL connection where available; user-specific
	// commit attribution (upstream's REST-derived percentage /
	// maintainer flag) is not computed, so gauges only render when the
	// counters are non-zero.
	Commits    int     `json:"commits,omitempty"`
	Issues     int     `json:"issues,omitempty"`
	Pulls      int     `json:"pulls,omitempty"`
	Maintainer bool    `json:"maintainer,omitempty"`
	Percentage float64 `json:"percentage,omitempty"`

	// private is set while every repository of the entry is private;
	// Repo, Title and Description are then those of a private
	// repository, so Repo and Title are its alias (privacy.Alias)
	// unless private repositories are shown.
	private bool
}

// notableRepoNode is the generated GraphQL node type for one
// repositoriesContributedTo entry.
type notableRepoNode = githubapi.UserNotableUserRepositoriesContributedToRepositoryConnectionNodesRepository

// Run wires user.repositoriesContributedTo(orderBy:STARGAZERS DESC) for
// the notable plugin. It honors the upstream owner-type / self /
// contribution-type / repository-label inputs (issue #447).
func (p *notablePlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if pc == nil || pc.Data == nil {
		return nil, nil
	}
	indepth := pluginutil.Truthy(pc.Inputs["plugin_notable_indepth"])
	base := &Result{List: []NotableContrib{}}
	if reason, skip := plugins.RequireUserMode(pc, Name); skip {
		base.Skipped = true
		base.SkippedReason = reason
		return base, nil
	}
	if pc.GraphQL == nil || !pluginutil.Truthy(pc.Inputs["plugin_notable"]) {
		base.Skipped = true
		base.SkippedReason = "GraphQL client unavailable"
		return base, nil
	}
	login := pluginutil.LoginFromInputs(pc.Inputs)
	if login == "" {
		base.Skipped = true
		base.SkippedReason = "user login unavailable"
		return base, nil
	}

	from := ownerTypeFilter(pc.Inputs)    // default "organization"
	self := includeSelf(pc.Inputs)        // default false (exclude own repos)
	types := contributionTypes(pc.Inputs) // default [COMMIT]
	useHandle := pluginutil.Truthy(pc.Inputs["plugin_notable_repositories"])
	skipped := pluginutil.ReadSkippedRepos(pc.Inputs, "plugin_notable_skipped")
	filter := stringInput(pc.Inputs, "plugin_notable_filter")
	limit := notableLimit(pc.Inputs)
	// repositories_skip_private (#656) is a cross-plugin filter;
	// repositoriesContributedTo is fetched here (not via the provider
	// repo list), so the node-level isPrivate check happens locally.
	skipPrivate := pluginutil.Truthy(pc.Inputs["repositories_skip_private"])

	nodes, truncated, err := fetchNotableRepos(ctx, pc.GraphQL, login, types, &self)
	if err != nil {
		base.Skipped = true
		base.SkippedReason = "GraphQL fetch failed"
		pc.Data.AppendError(xerrors.NewRetryableError(err))
		return base, nil
	}
	if truncated {
		// Surface the degraded state (traffic/activity precedent) so
		// operators can distinguish a complete list from a page-capped one.
		pc.Data.AppendError(fmt.Errorf("notable: contributions beyond %d repositories unavailable (page cap reached)", notableMaxPages*notablePageSize))
	}
	base.List = collectNotable(nodes, indepth, from, useHandle, skipped, filter, limit, skipPrivate, pc.Data.PrivateRepos(), pc.Logger)
	return base, nil
}

// notableMaxPages caps how many repositoriesContributedTo pages the
// plugin walks so a user with thousands of contributions cannot spin an
// unbounded fetch loop. 10 pages * notablePageSize (100) = 1000 repos,
// far beyond any realistic notable render (default limit 5).
const notableMaxPages = 10

// fetchNotableRepos walks repositoriesContributedTo (ordered by
// STARGAZERS DESC) following pageInfo.hasNextPage / endCursor, mirroring
// upstream source/plugins/notable/index.mjs's do-while paging. It stops
// at the last page or notableMaxPages, whichever comes first; truncated
// reports the cap-hit case (more pages remained unfetched).
func fetchNotableRepos(
	ctx context.Context,
	gql *githubapi.GraphQL,
	login string,
	types []githubapi.RepositoryContributionType,
	self *bool,
) (nodes []*notableRepoNode, truncated bool, err error) {
	var cursor *string
	for page := 0; page < notableMaxPages; page++ {
		resp, err := gql.UserNotable(ctx, login, notablePageSize, cursor, types, self)
		if err != nil {
			return nil, false, err
		}
		if resp == nil || resp.User == nil || resp.User.RepositoriesContributedTo == nil {
			return nodes, false, nil
		}
		conn := resp.User.RepositoriesContributedTo
		nodes = append(nodes, conn.Nodes...)
		if conn.PageInfo == nil || !conn.PageInfo.HasNextPage || conn.PageInfo.EndCursor == nil {
			return nodes, false, nil
		}
		cursor = conn.PageInfo.EndCursor
	}
	return nodes, true, nil
}

func collectNotable(
	nodes []*notableRepoNode,
	indepth bool,
	from string,
	useHandle bool,
	skipped pluginutil.RepoSet,
	filter string,
	limit int,
	skipPrivate bool,
	private *privacy.Repos,
	logger *slog.Logger,
) []NotableContrib {
	// Aggregate by chip key (owner segment by default, full handle when
	// plugin_notable_repositories is enabled), mirroring upstream's
	// Map-based dedup so multiple repositories under one owner collapse
	// into a single owner chip.
	order := make([]string, 0, len(nodes))
	byKey := make(map[string]*NotableContrib, len(nodes))

	for _, node := range nodes {
		if node == nil {
			continue
		}
		// repositories_skip_private: drop private contributions entirely.
		if skipPrivate && node.IsPrivate {
			continue
		}
		// from filter: all / organization / user via isInOrganization.
		if !ownerTypeMatches(from, node.IsInOrganization) {
			continue
		}
		// skipped filter: drop repositories by name or owner/repo handle.
		if skipped.Has(node.NameWithOwner) {
			continue
		}
		if filter != "" && !matchFilter(filter, map[string]any{
			"name":     node.NameWithOwner,
			"user":     notableOwnerLogin(node),
			"stars":    node.StargazerCount,
			"watchers": watcherCount(node),
			"forks":    node.ForkCount,
		}) {
			continue
		}

		// A private repository's name is redacted here, before it
		// reaches the result; its description is left out.
		repoName := private.Name(node.NameWithOwner, derefString(node.FullDatabaseId), node.IsPrivate)
		plugins.WarnMissingDatabaseID(logger, "notable", repoName, derefString(node.FullDatabaseId))
		desc := ""
		if node.Description != nil && !privacy.IsAlias(repoName) {
			desc = *node.Description
		}
		// Entries are grouped by owner, or by repository, whose real
		// name keeps it apart from any other; it is shown as name. A
		// private repository shown under its alias has its own entry,
		// without its owner, so it is not tied to the owner.
		owner, avatar := notableOwnerLogin(node), notableOwnerAvatar(node)
		key, name := owner, owner
		hidden := privacy.IsAlias(repoName)
		if useHandle || hidden {
			key, name = node.NameWithOwner, repoName
		}
		if hidden {
			owner, avatar = "", ""
		}
		if existing, ok := byKey[key]; ok {
			if indepth {
				existing.Commits += notableCommitCount(node.DefaultBranchRef)
				existing.Issues += issueCount(node)
				existing.Pulls += pullCount(node)
			}
			// An owner shown for a private repository is shown for its
			// first public one instead, whatever their order.
			if existing.private && !node.IsPrivate {
				existing.Repo, existing.Title, existing.Description = repoName, repoName, desc
				existing.StargazerCount, existing.ForkCount = node.StargazerCount, node.ForkCount
				existing.private = false
			}
			continue
		}

		contrib := NotableContrib{
			Name:           name,
			AvatarURL:      avatar,
			Organization:   node.IsInOrganization,
			Login:          owner,
			Repo:           repoName,
			Title:          repoName,
			Type:           "owner",
			Indepth:        indepth,
			Description:    desc,
			StargazerCount: node.StargazerCount,
			ForkCount:      node.ForkCount,
			private:        node.IsPrivate,
		}
		if indepth {
			contrib.Commits = notableCommitCount(node.DefaultBranchRef)
			contrib.Issues = issueCount(node)
			contrib.Pulls = pullCount(node)
		}
		byKey[key] = &contrib
		order = append(order, key)
	}

	out := make([]NotableContrib, 0, len(order))
	for _, k := range order {
		out = append(out, *byKey[k])
	}
	if indepth {
		sortIndepth(out)
	}
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// sortIndepth mirrors upstream's indepth ordering: maintainers first,
// then by descending contribution percentage. A stable sort keeps the
// underlying STARGAZERS-DESC order for ties.
func sortIndepth(list []NotableContrib) {
	sort.SliceStable(list, func(i, j int) bool {
		if list[i].Maintainer != list[j].Maintainer {
			return list[i].Maintainer
		}
		return list[i].Percentage > list[j].Percentage
	})
}

// ownerTypeFilter reads plugin_notable_from (default "organization").
func ownerTypeFilter(in map[string]any) string {
	v := strings.ToLower(strings.TrimSpace(stringInput(in, "plugin_notable_from")))
	switch v {
	case "all", "organization", "user":
		return v
	default:
		return "organization"
	}
}

// ownerTypeMatches applies the from filter to a repository's
// isInOrganization flag.
func ownerTypeMatches(from string, isOrg bool) bool {
	switch from {
	case "all":
		return true
	case "user":
		return !isOrg
	default: // organization
		return isOrg
	}
}

// includeSelf reads plugin_notable_self (default no = exclude own repos).
func includeSelf(in map[string]any) bool {
	return pluginutil.Truthy(in["plugin_notable_self"])
}

// contributionTypes reads plugin_notable_types (default "commit"),
// mapping the comma-separated slugs to the GraphQL enum.
func contributionTypes(in map[string]any) []githubapi.RepositoryContributionType {
	// ReadCSV normalizes every input shape — comma string (INPUT_* env),
	// []string (YAML config), and []any (INPUTS JSON, #664).
	raw := strings.Join(pluginutil.ReadCSV(in, "plugin_notable_types"), ",")
	if raw == "" {
		raw = "commit"
	}
	out := make([]githubapi.RepositoryContributionType, 0, 3)
	seen := make(map[githubapi.RepositoryContributionType]struct{}, 3)
	for _, tok := range strings.Split(raw, ",") {
		var contribType githubapi.RepositoryContributionType
		switch strings.ToLower(strings.TrimSpace(tok)) {
		case "commit":
			contribType = githubapi.RepositoryContributionTypeCommit
		case "pull_request":
			contribType = githubapi.RepositoryContributionTypePullRequest
		case "issue":
			contribType = githubapi.RepositoryContributionTypeIssue
		default:
			continue
		}
		if _, dup := seen[contribType]; dup {
			continue
		}
		seen[contribType] = struct{}{}
		out = append(out, contribType)
	}
	if len(out) == 0 {
		out = append(out, githubapi.RepositoryContributionTypeCommit)
	}
	return out
}

// notableLimit reads plugin_notable_limit (default 5). ReadInt handles
// the string / float64 shapes that INPUT_* env and INPUTS JSON deliver
// (#661) — a bare v.(int) only ever matched YAML-config values.
func notableLimit(in map[string]any) int {
	if n, ok := pluginutil.ReadInt(in, "plugin_notable_limit"); ok && n > 0 {
		return n
	}
	return defaultLimit
}

// stringInput returns the string value for key, or "".
func stringInput(in map[string]any, key string) string {
	if in == nil {
		return ""
	}
	if v, ok := in[key].(string); ok {
		return v
	}
	return ""
}

func notableOwnerLogin(n *notableRepoNode) string {
	if n == nil {
		return ""
	}
	if n.Owner != nil {
		if login := n.Owner.GetLogin(); login != "" {
			return login
		}
	}
	owner, _, ok := strings.Cut(n.NameWithOwner, "/")
	if ok {
		return owner
	}
	return ""
}

// notableOwnerAvatar returns the owner avatar URL projected by the
// UserNotable query (avatarUrl(size: 64)).
func notableOwnerAvatar(n *notableRepoNode) string {
	if n == nil || n.Owner == nil {
		return ""
	}
	return n.Owner.GetAvatarUrl()
}

func notableCommitCount(ref *githubapi.UserNotableUserRepositoriesContributedToRepositoryConnectionNodesRepositoryDefaultBranchRef) int {
	if ref == nil || ref.Target == nil || *ref.Target == nil {
		return 0
	}
	commit, ok := (*ref.Target).(*githubapi.UserNotableUserRepositoriesContributedToRepositoryConnectionNodesRepositoryDefaultBranchRefTargetCommit)
	if !ok || commit.History == nil {
		return 0
	}
	return commit.History.TotalCount
}

func watcherCount(n *notableRepoNode) int {
	if n == nil || n.Watchers == nil {
		return 0
	}
	return n.Watchers.TotalCount
}

func issueCount(n *notableRepoNode) int {
	if n == nil || n.Issues == nil {
		return 0
	}
	return n.Issues.TotalCount
}

func pullCount(n *notableRepoNode) int {
	if n == nil || n.PullRequests == nil {
		return 0
	}
	return n.PullRequests.TotalCount
}

func derefString(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
