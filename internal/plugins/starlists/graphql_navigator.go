package starlists

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"

	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/privacy"
)

// graphqlClient is the minimal interface that graphqlNavigator needs.
// *githubapi.GraphQL satisfies it; tests can supply a stub.
type graphqlClient interface {
	UserLists(ctx context.Context, login string, listsFirst, itemsFirst int) (*githubapi.UserListsResponse, error)
	UserListItems(ctx context.Context, id string, first int, after *string) (*githubapi.UserListItemsResponse, error)
}

// listItemsPage is GitHub's largest page of a connection.
const listItemsPage = 100

// nextPage is where a list's items continue past the page UserLists
// returned: the list's node id and the cursor after that page.
type nextPage struct {
	id    string
	after string
}

// graphqlNavigator is the production Navigator. It pulls the whole
// starlists payload (lists + their items) in a single GraphQL round
// trip via `user.lists`, then caches the result so the plugin's
// FetchLists / FetchRepos pair returns immediately on the second call.
//
// GitHub exposes `user.lists` natively (confirmed May 2026 PoC); we
// no longer need a headless browser to scrape the lists landing page
// or each detail page.
type graphqlNavigator struct {
	client     graphqlClient
	login      string
	listsFirst int
	itemsFirst int
	private    *privacy.Repos
	logger     *slog.Logger

	once  sync.Once
	mu    sync.Mutex
	lists []Starlist
	byURL map[string][]ListedRepository
	// more holds, by list URL, where the items continue for a list
	// UserLists did not return in full. FetchRepos pages through them.
	more map[string]nextPage
	err  error
}

// NewGraphQLNavigator returns a Navigator backed by the project's
// GraphQL client. login must match the user the plugin is rendering
// for. listsFirst caps the number of lists fetched; itemsFirst caps
// the items per list (GitHub's GraphQL `first` limit is 100).
// Private repositories are named by their alias (privacy.Alias), from
// private. A repository on a later page that GitHub gives no ID for is
// warned about on logger, as Run warns about the first page's.
func NewGraphQLNavigator(client graphqlClient, login string, listsFirst, itemsFirst int, private *privacy.Repos, logger *slog.Logger) Navigator {
	if listsFirst <= 0 {
		listsFirst = 10
	}
	if itemsFirst <= 0 {
		itemsFirst = 50
	}
	return &graphqlNavigator{
		client:     client,
		login:      login,
		listsFirst: listsFirst,
		itemsFirst: itemsFirst,
		byURL:      map[string][]ListedRepository{},
		more:       map[string]nextPage{},
		private:    private,
		logger:     logger,
	}
}

// load fetches once and populates the cache. Subsequent calls return
// the cached error (if any) or no-op.
func (n *graphqlNavigator) load(ctx context.Context) error {
	n.once.Do(func() {
		resp, err := n.client.UserLists(ctx, n.login, n.listsFirst, n.itemsFirst)
		if err != nil {
			n.err = fmt.Errorf("starlists: graphql user.lists: %w", err)
			return
		}
		if resp == nil || resp.User == nil || resp.User.Lists == nil {
			// User has no lists (or the field is null) — leave the
			// cache empty so FetchLists returns an empty slice.
			return
		}
		out := make([]Starlist, 0, len(resp.User.Lists.Nodes))
		for _, node := range resp.User.Lists.Nodes {
			if node == nil {
				continue
			}
			// Use the list name as a stable cache key. GitHub starlist
			// names are user-defined but unique within a user's lists.
			url := starlistKey(n.login, node.Name)
			desc := ""
			if node.Description != nil {
				desc = *node.Description
			}
			count := 0
			repos := []ListedRepository{}
			var repositories []Repository
			if node.Items != nil {
				count = node.Items.TotalCount
				if page := node.Items.PageInfo; page != nil && page.HasNextPage && page.EndCursor != nil {
					n.more[url] = nextPage{id: node.Id, after: *page.EndCursor}
				}
				for _, item := range node.Items.Nodes {
					if item == nil {
						continue
					}
					// Only Repository fragments contribute to the repo
					// list — other concrete types (none today) are
					// silently dropped.
					if repo, ok := item.(*githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnectionNodesRepository); ok && repo != nil {
						name, databaseID := n.repoName(repo.NameWithOwner, repo.FullDatabaseId, repo.IsPrivate)
						if name != "" {
							listed := ListedRepository{Name: name, IsPrivate: repo.IsPrivate}
							if lang := repo.PrimaryLanguage; lang != nil {
								listed.Language, listed.Color = lang.Name, deref(lang.Color)
							}
							repos = append(repos, listed)
						}
						repoDesc := ""
						if repo.Description != nil && !privacy.IsAlias(name) {
							repoDesc = *repo.Description
						}
						repositories = append(repositories, Repository{
							Name:        name,
							Description: repoDesc,
							IsPrivate:   repo.IsPrivate,
							DatabaseID:  databaseID,
						})
					}
				}
			}
			n.byURL[url] = repos
			out = append(out, Starlist{
				Name:         node.Name,
				Description:  desc,
				Count:        count,
				Repositories: repositories,
				URL:          url,
			})
		}
		n.lists = out
	})
	return n.err
}

// starlistKey returns a stable URL-shaped key for a starlist. The
// shape matches the legacy browser navigator's output
// (`/stars/<login>/lists/<slug>`) so consumers — and tests — can keep
// using the URL field as a cache key without changes.
func starlistKey(login, name string) string {
	return fmt.Sprintf("/stars/%s/lists/%s", login, name)
}

// FetchLists implements Navigator. The url argument is ignored — the
// navigator already knows the login it was constructed for.
func (n *graphqlNavigator) FetchLists(ctx context.Context, _ string) ([]Starlist, error) {
	if err := n.load(ctx); err != nil {
		return nil, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]Starlist, len(n.lists))
	copy(out, n.lists)
	return out, nil
}

// FetchRepos implements Navigator. It looks up the cached repo list
// for the requested URL — populated by the same GraphQL call as
// FetchLists — and pages through any items past that first page, so
// every repository in the list is returned, as upstream reads every
// page of a list for its languages.
func (n *graphqlNavigator) FetchRepos(ctx context.Context, listURL string) ([]ListedRepository, error) {
	if err := n.load(ctx); err != nil {
		return nil, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	repos, ok := n.byURL[listURL]
	if !ok {
		// The plugin always feeds URLs back that came from FetchLists,
		// so a miss here is a programming error — surface it.
		return nil, fmt.Errorf("starlists: no cached repos for %q", listURL)
	}
	if page, more := n.more[listURL]; more {
		rest, err := n.fetchRest(ctx, page)
		if err != nil {
			return nil, err
		}
		repos = append(repos, rest...)
		n.byURL[listURL] = repos
		delete(n.more, listURL)
	}
	out := make([]ListedRepository, len(repos))
	copy(out, repos)
	return out, nil
}

// fetchRest pages through a list's items from page to the end. A page
// without the list or its items, as when the list was deleted or made
// inaccessible after its first page, is an error, so the list is not
// taken as complete.
func (n *graphqlNavigator) fetchRest(ctx context.Context, page nextPage) ([]ListedRepository, error) {
	var repos []ListedRepository
	after := &page.after
	for after != nil {
		resp, err := n.client.UserListItems(ctx, page.id, listItemsPage, after)
		if err != nil {
			return nil, fmt.Errorf("starlists: graphql list items: %w", err)
		}
		if resp == nil || resp.Node == nil {
			return nil, errors.New("starlists: graphql list items: list not found")
		}
		list, ok := (*resp.Node).(*githubapi.UserListItemsNodeUserList)
		if !ok || list == nil || list.Items == nil {
			return nil, errors.New("starlists: graphql list items: no items")
		}
		for _, item := range list.Items.Nodes {
			repo, ok := item.(*githubapi.UserListItemsNodeUserListItemsUserListItemsConnectionNodesRepository)
			if !ok || repo == nil {
				continue
			}
			name, databaseID := n.repoName(repo.NameWithOwner, repo.FullDatabaseId, repo.IsPrivate)
			if name == "" {
				continue
			}
			plugins.WarnMissingDatabaseID(n.logger, Name, name, databaseID)
			listed := ListedRepository{Name: name, IsPrivate: repo.IsPrivate}
			if lang := repo.PrimaryLanguage; lang != nil {
				listed.Language, listed.Color = lang.Name, deref(lang.Color)
			}
			repos = append(repos, listed)
		}
		after = nil
		if info := list.Items.PageInfo; info != nil && info.HasNextPage {
			after = info.EndCursor
		}
	}
	return repos, nil
}

// repoName returns the name a listed repository is shown by, a private
// one's alias (privacy.Alias), and its GitHub ID, "" when GitHub gives
// none.
func (n *graphqlNavigator) repoName(nameWithOwner string, fullDatabaseID *string, isPrivate bool) (string, string) {
	databaseID := deref(fullDatabaseID)
	if isPrivate && nameWithOwner != "" {
		return n.private.Name(nameWithOwner, databaseID, true), databaseID
	}
	return nameWithOwner, databaseID
}

// deref returns *value, or "" when value is nil.
func deref(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

// Ensure graphqlNavigator implements Navigator at compile time.
var _ Navigator = (*graphqlNavigator)(nil)
