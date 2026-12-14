package dataprovider

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/mjun0812/github-metrics/internal/plugins"
)

// loginsPageSize is the number of logins a watchers page asks for:
// GitHub's largest page, which the stargazers query also fixes.
const loginsPageSize = 100

// loginsMaxPages caps the pages fetched for one repository's watchers
// or stargazers. A repository with more lands in
// RepositoryLogins.Incomplete with the logins fetched so far.
const loginsMaxPages = 50

// errNoRepository reports a watchers or stargazers page with no
// repository in it.
var errNoRepository = errors.New("no repository in the response")

// loginTarget is a repository whose watchers and stargazers
// addUniqueLogins lists.
type loginTarget struct {
	owner, name string
	// key is the repository's entry in plugins.RepositoryLogins: its
	// nameWithOwner, or PrivateRepoLabel when its name is hidden.
	key        string
	stargazers int
	watchers   int
}

// newLoginTarget returns the loginTarget of the repository
// nameWithOwner, which the account-wide list holds as repo.
func newLoginTarget(nameWithOwner string, repo plugins.Repository, stargazers, watchers int) loginTarget {
	owner, name, _ := strings.Cut(nameWithOwner, "/")
	key := nameWithOwner
	if repo.Hidden != nil {
		key = plugins.PrivateRepoLabel
	}
	return loginTarget{owner: owner, name: name, key: key, stargazers: stargazers, watchers: watchers}
}

// loginPage is one page of a watchers or stargazers connection.
type loginPage struct {
	logins    []string
	hasNext   bool
	endCursor *string
}

// loginPageFunc fetches the page of the repository owner/name after
// the cursor after.
type loginPageFunc func(ctx context.Context, owner, name string, after *string) (loginPage, error)

// deferUniqueLogins defers the fixups that list the watchers and
// stargazers of targets into summary, so a person counts once however
// many of the account's repositories they watch or star. They are the
// costliest refinement, so they are queued last. An organization's card
// shows the distinct counts, so they run for every output; a user's
// card counts their own repositories, where the double counting is
// slight, so they run only for the JSON output, which carries the
// lists. On a user account (isUser) the lists leave out the user's own
// login. Until a fixup runs, its list stays nil.
func (p *Provider) deferUniqueLogins(isUser bool, targets []loginTarget, summary *plugins.ComputedRepositories) {
	if summary == nil || len(targets) == 0 {
		return
	}
	exclude := ""
	var formats []string
	if isUser {
		exclude = p.login
		formats = []string{"json"}
	}
	watchers := func(t loginTarget) int { return t.watchers }
	stargazers := func(t loginTarget) int { return t.stargazers }
	p.Defer(plugins.Fixup{
		Name: "unique watchers", Stage: plugins.FixupRefinement, Formats: formats,
		Run: func(ctx context.Context) {
			summary.UniqueWatchers = p.listLogins(ctx, "watchers", targets, watchers, p.watchersPage, exclude)
		},
	})
	p.Defer(plugins.Fixup{
		Name: "unique stargazers", Stage: plugins.FixupRefinement, Formats: formats,
		Run: func(ctx context.Context) {
			summary.UniqueStargazers = p.listLogins(ctx, "stargazers", targets, stargazers, p.stargazersPage, exclude)
		},
	})
}

// loginEntry accumulates the logins of one RepositoryLogins key.
type loginEntry struct {
	logins   map[string]struct{}
	total    int
	complete bool
}

// listLogins fetches the logins of every target with page, kind naming
// them in logs, and leaves exclude, when set, out of the lists. A
// repository whose count is zero needs no request. A page that fails is
// logged and leaves that repository incomplete, as does a list shorter
// than the repository's count: GitHub lists no stargazers to some tokens
// while it still counts them.
func (p *Provider) listLogins(ctx context.Context, kind string, targets []loginTarget, count func(loginTarget) int, page loginPageFunc, exclude string) *plugins.RepositoryLogins {
	entries := map[string]*loginEntry{}
	short := 0
	for _, target := range targets {
		entry := entries[target.key]
		if entry == nil {
			entry = &loginEntry{logins: map[string]struct{}{}, complete: true}
			entries[target.key] = entry
		}
		total := count(target)
		entry.total += total
		if total == 0 {
			continue
		}
		logins, complete, err := fetchLogins(ctx, target, page)
		if err != nil {
			msg := err.Error()
			if target.key == plugins.PrivateRepoLabel {
				msg = strings.ReplaceAll(msg, target.owner+"/"+target.name, plugins.PrivateRepoLabel)
			}
			p.logger.Warn("dataprovider: listing repository "+kind+" failed",
				"repository", target.key, "fetched", len(logins), "err", msg)
		}
		if complete && len(logins) < total {
			complete = false
			short++
		}
		for _, login := range logins {
			entry.logins[login] = struct{}{}
		}
		entry.complete = entry.complete && complete
	}
	if short > 0 {
		p.logger.Warn("dataprovider: GitHub listed fewer repository "+kind+" than it counts; showing the per-repository sum",
			"repositories", short)
	}

	out := &plugins.RepositoryLogins{
		Complete:   map[string][]string{},
		Incomplete: map[string]plugins.PartialLogins{},
	}
	for key, entry := range entries {
		delete(entry.logins, exclude)
		logins := make([]string, 0, len(entry.logins))
		for login := range entry.logins {
			logins = append(logins, login)
		}
		slices.Sort(logins)
		if entry.complete {
			out.Complete[key] = logins
		} else {
			out.Incomplete[key] = plugins.PartialLogins{TotalCount: entry.total, Logins: logins}
		}
	}
	return out
}

// fetchLogins pages the logins of target until the last page or
// loginsMaxPages. complete reports that the last page was reached.
func fetchLogins(ctx context.Context, target loginTarget, page loginPageFunc) (logins []string, complete bool, err error) {
	var after *string
	for range loginsMaxPages {
		got, err := page(ctx, target.owner, target.name, after)
		if err != nil {
			return logins, false, err
		}
		logins = append(logins, got.logins...)
		if !got.hasNext || got.endCursor == nil || *got.endCursor == "" {
			return logins, true, nil
		}
		after = got.endCursor
	}
	return logins, false, nil
}

// watchersPage is the loginPageFunc of a repository's watchers.
func (p *Provider) watchersPage(ctx context.Context, owner, name string, after *string) (loginPage, error) {
	resp, err := p.gql.RepositoryWatchers(ctx, owner, name, loginsPageSize, after)
	if err != nil {
		return loginPage{}, err
	}
	if resp == nil || resp.Repository == nil || resp.Repository.Watchers == nil {
		return loginPage{}, errNoRepository
	}
	conn := resp.Repository.Watchers
	var out loginPage
	for _, node := range conn.Nodes {
		if node != nil && node.Login != "" {
			out.logins = append(out.logins, node.Login)
		}
	}
	if conn.PageInfo != nil {
		out.hasNext, out.endCursor = conn.PageInfo.HasNextPage, conn.PageInfo.EndCursor
	}
	return out, nil
}

// stargazersPage is the loginPageFunc of a repository's stargazers.
func (p *Provider) stargazersPage(ctx context.Context, owner, name string, after *string) (loginPage, error) {
	resp, err := p.gql.RepositoryStargazers(ctx, owner, name, after)
	if err != nil {
		return loginPage{}, err
	}
	if resp == nil || resp.Repository == nil || resp.Repository.Stargazers == nil {
		return loginPage{}, errNoRepository
	}
	conn := resp.Repository.Stargazers
	var out loginPage
	for _, edge := range conn.Edges {
		if edge != nil && edge.Node != nil && edge.Node.Login != "" {
			out.logins = append(out.logins, edge.Node.Login)
		}
	}
	if conn.PageInfo != nil {
		out.hasNext, out.endCursor = conn.PageInfo.HasNextPage, conn.PageInfo.EndCursor
	}
	return out, nil
}
