package dataprovider

import (
	"context"
	"errors"

	"github.com/mjun0812/github-metrics/internal/plugins"
)

// ownerReposMaxPages caps the pages of 100 repositories countOwned
// reads of what the user watches or starred. Past it the owner's
// remaining watches or stars stay in the totals.
const ownerReposMaxPages = 50

// repoNamesPage is one page of repository names, with the cursor of
// the next page when there is one.
type repoNamesPage struct {
	names []string
	next  *string
}

// repoNamesPageFunc fetches the page of names after the cursor after.
type repoNamesPageFunc func(ctx context.Context, after *string) (repoNamesPage, error)

// ownerCounts says whether the totals of the user's repositories named
// in counted leave out the user's watches and stars of them: a token
// of the user's own gave both on every page, and otherwise they stay
// counted until the fixups deferOwnerFixups queues run.
func ownerCounts(tokenOwner bool, counted []string) plugins.OwnerCounts {
	switch {
	case len(counted) == 0:
		return plugins.OwnerCountsNone
	case tokenOwner:
		return plugins.OwnerCountsRemoved
	default:
		return plugins.OwnerCountsKept
	}
}

// deferOwnerFixups queues the fixups that leave the user's watches and
// stars of the repositories named in counted out of summary: removeOwned
// over what the user watches, then over what they starred. The watches
// go first, as that list is usually much shorter and the owner watches
// most of their repositories by default. It queues none when a token of
// the user's own already gave both. It only queues, as plugins may be
// reading summary: the fixups write to it after they finish.
func (p *Provider) deferOwnerFixups(tokenOwner bool, counted []string, summary *plugins.ComputedRepositories) {
	if ownerCounts(tokenOwner, counted) != plugins.OwnerCountsKept {
		return
	}
	names := make(map[string]struct{}, len(counted))
	for _, name := range counted {
		names[name] = struct{}{}
	}
	p.Defer(plugins.Fixup{Name: "owner watches", Stage: plugins.FixupRefinement, Run: func(ctx context.Context) {
		p.removeOwned(ctx, "watcher", names, p.watchingPage, &summary.Watchers, &summary.OwnerWatches)
	}})
	p.Defer(plugins.Fixup{Name: "owner stars", Stage: plugins.FixupRefinement, Run: func(ctx context.Context) {
		p.removeOwned(ctx, "stargazer", names, p.starredPage, &summary.Stargazers, &summary.OwnerStars)
	}})
}

// removeOwned is the fixup that lowers *total by the repositories of
// names that page lists, what the user watches or starred, and sets
// *status to OwnerCountsRemoved, or OwnerCountsIncomplete when a page
// failed or the page cap stopped the listing with what was found so far
// left out.
func (p *Provider) removeOwned(ctx context.Context, kind string, names map[string]struct{}, page repoNamesPageFunc, total *int, status *plugins.OwnerCounts) {
	owned, complete := p.countOwned(ctx, kind, names, page)
	*total = max(*total-owned, 0)
	*status = plugins.OwnerCountsRemoved
	if !complete {
		*status = plugins.OwnerCountsIncomplete
	}
}

// countOwned pages the names page gives and returns how many are in
// counted, kind ("watcher" or "stargazer") naming the total in logs, and whether it read every
// page. A failed page ends the count with what was found.
func (p *Provider) countOwned(ctx context.Context, kind string, counted map[string]struct{}, page repoNamesPageFunc) (owned int, complete bool) {
	var after *string
	for range ownerReposMaxPages {
		got, err := page(ctx, after)
		if err != nil {
			p.warnOwnerCounted(kind, "listing failed", "found", owned, "err", err)
			return owned, false
		}
		for _, name := range got.names {
			if _, ok := counted[name]; ok {
				owned++
			}
		}
		if got.next == nil || *got.next == "" {
			return owned, true
		}
		after = got.next
	}
	p.warnOwnerCounted(kind, "the listing stopped at its page cap", "pages", ownerReposMaxPages, "found", owned)
	return owned, false
}

// warnOwnerCounted warns that the total of kind ("watcher" or
// "stargazer") may still count some of the user's watches or stars of
// their own repositories, for reason, with args as further log
// attributes.
func (p *Provider) warnOwnerCounted(kind, reason string, args ...any) {
	p.logger.Warn("dataprovider: the "+kind+" total may not exactly match a render made with the user's own token, "+
		"as it may still count the user as a "+kind+" of some of their own repositories ("+reason+"); "+
		"a token of the rendered user avoids this", append([]any{"login", p.login}, args...)...)
}

// errOwnerListMissing is the error of a page of the repositories the
// user watches or starred that GitHub answered without the list.
var errOwnerListMissing = errors.New("GitHub returned no repository list")

// watchingPage is the repoNamesPageFunc of the repositories the user
// watches.
func (p *Provider) watchingPage(ctx context.Context, after *string) (repoNamesPage, error) {
	resp, err := p.gql.UserWatching(ctx, p.login, after)
	if err != nil {
		return repoNamesPage{}, err
	}
	if resp == nil || resp.User == nil || resp.User.Watching == nil {
		return repoNamesPage{}, errOwnerListMissing
	}
	conn := resp.User.Watching
	var out repoNamesPage
	for _, node := range conn.Nodes {
		if node != nil {
			out.names = append(out.names, node.NameWithOwner)
		}
	}
	if conn.PageInfo != nil && conn.PageInfo.HasNextPage {
		out.next = conn.PageInfo.EndCursor
	}
	return out, nil
}

// starredPage is the repoNamesPageFunc of the repositories the user
// starred.
func (p *Provider) starredPage(ctx context.Context, after *string) (repoNamesPage, error) {
	resp, err := p.gql.UserStarredNames(ctx, p.login, after)
	if err != nil {
		return repoNamesPage{}, err
	}
	if resp == nil || resp.User == nil || resp.User.StarredRepositories == nil {
		return repoNamesPage{}, errOwnerListMissing
	}
	conn := resp.User.StarredRepositories
	var out repoNamesPage
	for _, node := range conn.Nodes {
		if node != nil {
			out.names = append(out.names, node.NameWithOwner)
		}
	}
	if conn.PageInfo != nil && conn.PageInfo.HasNextPage {
		out.next = conn.PageInfo.EndCursor
	}
	return out, nil
}
