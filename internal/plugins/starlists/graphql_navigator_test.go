package starlists_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/plugins/starlists"
	"github.com/mjun0812/github-metrics/internal/privacy"
)

// fakeGQL implements the minimal graphqlClient surface used by
// graphqlNavigator (which is unexported, hence the interface is also
// unexported). We exercise the navigator via NewGraphQLNavigator.
type fakeGQL struct {
	calls int
	resp  *githubapi.UserListsResponse
	err   error
	// pages answers UserListItems by the cursor it is called with.
	pages map[string]*githubapi.UserListItemsResponse
	after []string
}

func (f *fakeGQL) UserLists(_ context.Context, _ string, _, _ int) (*githubapi.UserListsResponse, error) {
	f.calls++
	if f.err != nil {
		return nil, f.err
	}
	return f.resp, nil
}

func (f *fakeGQL) UserListItems(_ context.Context, _ string, _ int, after *string) (*githubapi.UserListItemsResponse, error) {
	f.after = append(f.after, *after)
	return f.pages[*after], nil
}

func strPtr(s string) *string { return &s }

func sampleResponse() *githubapi.UserListsResponse {
	mkRepo := func(nwo string, stars int) *githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnectionNodesRepository {
		return &githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnectionNodesRepository{
			NameWithOwner:  nwo,
			StargazerCount: stars,
		}
	}
	return &githubapi.UserListsResponse{
		User: &githubapi.UserListsUser{
			Lists: &githubapi.UserListsUserListsUserListConnection{
				TotalCount: 2,
				Nodes: []*githubapi.UserListsUserListsUserListConnectionNodesUserList{
					{
						Name:        "👍 Nice",
						Description: strPtr("My picks"),
						Items: &githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnection{
							TotalCount: 2,
							Nodes: []githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnectionNodesUserListItems{
								mkRepo("octocat/repo-a", 10),
								mkRepo("octocat/repo-b", 5),
							},
						},
					},
					{
						Name: "Backend",
						Items: &githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnection{
							TotalCount: 1,
							Nodes: []githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnectionNodesUserListItems{
								mkRepo("octocat/svc", 7),
							},
						},
					},
				},
			},
		},
	}
}

// TestGraphQLNavigator_FetchListsAndRepos drives both Navigator methods
// off a single fake GraphQL response and verifies the cache: the
// second call must not hit the client again.
func TestGraphQLNavigator_FetchListsAndRepos(t *testing.T) {
	t.Parallel()
	gql := &fakeGQL{resp: sampleResponse()}
	nav := starlists.NewGraphQLNavigator(gql, "octocat", 10, 50, nil, nil)

	lists, err := nav.FetchLists(context.Background(), "")
	if err != nil {
		t.Fatalf("FetchLists: %v", err)
	}
	if len(lists) != 2 {
		t.Fatalf("len(lists) = %d, want 2; %+v", len(lists), lists)
	}
	if lists[0].Name != "👍 Nice" {
		t.Errorf("lists[0].Name = %q, want emoji-prefixed", lists[0].Name)
	}
	if lists[0].Count != 2 {
		t.Errorf("lists[0].Count = %d, want 2", lists[0].Count)
	}
	if lists[0].Description != "My picks" {
		t.Errorf("lists[0].Description = %q, want 'My picks'", lists[0].Description)
	}

	repos, err := nav.FetchRepos(context.Background(), lists[0].URL)
	if err != nil {
		t.Fatalf("FetchRepos: %v", err)
	}
	if len(repos) != 2 {
		t.Fatalf("len(repos) = %d, want 2", len(repos))
	}
	if repos[0].Name != "octocat/repo-a" {
		t.Errorf("repos[0] = %q, want octocat/repo-a", repos[0].Name)
	}

	// Second FetchLists must not re-call the client (cache hit).
	_, _ = nav.FetchLists(context.Background(), "")
	_, _ = nav.FetchRepos(context.Background(), lists[1].URL)
	if gql.calls != 1 {
		t.Errorf("graphql client called %d times, want 1 (cache miss)", gql.calls)
	}
}

// TestGraphQLNavigator_Error propagates the GraphQL error to the
// caller and caches the failure (do not retry).
func TestGraphQLNavigator_Error(t *testing.T) {
	t.Parallel()
	gql := &fakeGQL{err: errors.New("502 bad gateway")}
	nav := starlists.NewGraphQLNavigator(gql, "octocat", 10, 50, nil, nil)

	_, err := nav.FetchLists(context.Background(), "")
	if err == nil {
		t.Fatalf("expected error")
	}
	_, err2 := nav.FetchRepos(context.Background(), "/stars/octocat/lists/whatever")
	if err2 == nil {
		t.Fatalf("expected error on second call as well")
	}
	if gql.calls != 1 {
		t.Errorf("calls = %d, want 1 (error must be cached)", gql.calls)
	}
}

// TestGraphQLNavigator_NilUser is the empty-user path: the API
// returned no error but the user has no starlists. Both methods
// return empty / miss without erroring.
func TestGraphQLNavigator_NilUser(t *testing.T) {
	t.Parallel()
	gql := &fakeGQL{resp: &githubapi.UserListsResponse{}}
	nav := starlists.NewGraphQLNavigator(gql, "octocat", 10, 50, nil, nil)
	lists, err := nav.FetchLists(context.Background(), "")
	if err != nil {
		t.Fatalf("FetchLists: %v", err)
	}
	if len(lists) != 0 {
		t.Errorf("len(lists) = %d, want 0", len(lists))
	}
}

// TestGraphQLNavigator_PrivateRepositoryNamedByAlias asserts a private
// repository in a list is named by its alias, without its description,
// in both the list's repositories and its repository names.
func TestGraphQLNavigator_PrivateRepositoryNamedByAlias(t *testing.T) {
	t.Parallel()
	resp := sampleResponse()
	secret := resp.User.Lists.Nodes[0].Items.Nodes[1].(*githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnectionNodesRepository)
	secret.IsPrivate, secret.FullDatabaseId, secret.Description = true, strPtr("42"), strPtr("internal")
	private := privacy.New(privacy.Redact)
	nav := starlists.NewGraphQLNavigator(&fakeGQL{resp: resp}, "octocat", 10, 50, private, nil)

	lists, err := nav.FetchLists(context.Background(), "")
	if err != nil {
		t.Fatalf("FetchLists: %v", err)
	}
	got := lists[0].Repositories
	if len(got) != 2 || got[0].Name != "octocat/repo-a" || got[1].Name != "(private 42)" || got[1].Description != "" {
		t.Errorf("Repositories = %+v, want octocat/repo-a and (private 42) without description", got)
	}
	repos, err := nav.FetchRepos(context.Background(), lists[0].URL)
	if err != nil {
		t.Fatalf("FetchRepos: %v", err)
	}
	if want := []starlists.ListedRepository{{Name: "octocat/repo-a"}, {Name: "(private 42)", IsPrivate: true}}; !slices.Equal(repos, want) {
		t.Errorf("FetchRepos = %+v, want %+v", repos, want)
	}
	shown := (&starlists.Result{List: lists}).ForJSON(privacy.Omit).(*starlists.Result)
	if len(shown.List[0].Repositories) != 1 || len(lists[0].Repositories) != 2 {
		t.Errorf("omit: Repositories = %+v, want only octocat/repo-a, leaving the result as it was", shown.List[0].Repositories)
	}
}

// itemsPage builds a UserListItems page of repositories, each written
// "owner/name:Language", continuing at next when it is not empty.
func itemsPage(next string, repos ...string) *githubapi.UserListItemsResponse {
	nodes := make([]githubapi.UserListItemsNodeUserListItemsUserListItemsConnectionNodesUserListItems, 0, len(repos))
	for _, repo := range repos {
		name, lang, _ := strings.Cut(repo, ":")
		node := &githubapi.UserListItemsNodeUserListItemsUserListItemsConnectionNodesRepository{NameWithOwner: name}
		if lang != "" {
			node.PrimaryLanguage = &githubapi.UserListItemsNodeUserListItemsUserListItemsConnectionNodesRepositoryPrimaryLanguage{Name: lang, Color: strPtr("#" + lang)}
		}
		nodes = append(nodes, node)
	}
	info := &githubapi.UserListItemsNodeUserListItemsUserListItemsConnectionPageInfo{}
	if next != "" {
		info.HasNextPage, info.EndCursor = true, strPtr(next)
	}
	var node githubapi.UserListItemsNode = &githubapi.UserListItemsNodeUserList{
		Items: &githubapi.UserListItemsNodeUserListItemsUserListItemsConnection{PageInfo: info, Nodes: nodes},
	}
	return &githubapi.UserListItemsResponse{Node: &node}
}

// TestGraphQLNavigator_FetchReposPagesPastFirstPage asserts FetchRepos
// returns every repository of a list longer than the page UserLists
// returned, with its primary language, paging from that page's cursor,
// while FetchLists keeps only the first page.
func TestGraphQLNavigator_FetchReposPagesPastFirstPage(t *testing.T) {
	t.Parallel()
	resp := sampleResponse()
	first := resp.User.Lists.Nodes[0]
	first.Id = "UL_1"
	first.Items.PageInfo = &githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnectionPageInfo{HasNextPage: true, EndCursor: strPtr("c1")}
	first.Items.Nodes[0].(*githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnectionNodesRepository).PrimaryLanguage = &githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnectionNodesRepositoryPrimaryLanguage{Name: "Go", Color: strPtr("#Go")}
	fake := &fakeGQL{resp: resp, pages: map[string]*githubapi.UserListItemsResponse{
		"c1": itemsPage("c2", "octocat/repo-c:Rust"),
		"c2": itemsPage("", "octocat/repo-d"),
	}}
	nav := starlists.NewGraphQLNavigator(fake, "octocat", 10, 2, nil, nil)
	lists, err := nav.FetchLists(context.Background(), "")
	if err != nil {
		t.Fatalf("FetchLists: %v", err)
	}
	repos, err := nav.FetchRepos(context.Background(), lists[0].URL)
	if err != nil {
		t.Fatalf("FetchRepos: %v", err)
	}
	want := []starlists.ListedRepository{
		{Name: "octocat/repo-a", Language: "Go", Color: "#Go"},
		{Name: "octocat/repo-b"},
		{Name: "octocat/repo-c", Language: "Rust", Color: "#Rust"},
		{Name: "octocat/repo-d"},
	}
	if !slices.Equal(repos, want) {
		t.Errorf("FetchRepos = %+v, want %+v", repos, want)
	}
	if want := []string{"c1", "c2"}; !slices.Equal(fake.after, want) {
		t.Errorf("UserListItems cursors = %v, want %v", fake.after, want)
	}
	if len(lists[0].Repositories) != 2 {
		t.Errorf("FetchLists repositories = %d, want the first page's 2", len(lists[0].Repositories))
	}
	again, err := nav.FetchRepos(context.Background(), lists[0].URL)
	if err != nil || len(again) != 4 || len(fake.after) != 2 {
		t.Errorf("second FetchRepos = %v, %v after %d page fetches; want the 4 cached repositories, no new fetch", again, err, len(fake.after))
	}
	if other, _ := nav.FetchRepos(context.Background(), lists[1].URL); len(other) != 1 || len(fake.after) != 2 {
		t.Errorf("complete list FetchRepos = %v after %d page fetches; want 1 repository, no fetch", other, len(fake.after))
	}
}

// TestGraphQLNavigator_PagedPrivateRepositoryNamedByAlias asserts a
// private repository on a later page of a list is named by its alias.
func TestGraphQLNavigator_PagedPrivateRepositoryNamedByAlias(t *testing.T) {
	t.Parallel()
	resp := sampleResponse()
	first := resp.User.Lists.Nodes[0]
	first.Id = "UL_1"
	first.Items.PageInfo = &githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnectionPageInfo{HasNextPage: true, EndCursor: strPtr("c1")}
	page := itemsPage("", "octocat/secret-plan:Go", "octocat/repo-c")
	secret := (*page.Node).(*githubapi.UserListItemsNodeUserList).Items.Nodes[0].(*githubapi.UserListItemsNodeUserListItemsUserListItemsConnectionNodesRepository)
	secret.IsPrivate, secret.FullDatabaseId = true, strPtr("43")
	fake := &fakeGQL{resp: resp, pages: map[string]*githubapi.UserListItemsResponse{"c1": page}}
	var logs bytes.Buffer
	nav := starlists.NewGraphQLNavigator(fake, "octocat", 10, 2, privacy.New(privacy.Redact), slog.New(slog.NewTextHandler(&logs, nil)))
	lists, err := nav.FetchLists(context.Background(), "")
	if err != nil {
		t.Fatalf("FetchLists: %v", err)
	}
	repos, err := nav.FetchRepos(context.Background(), lists[0].URL)
	if err != nil {
		t.Fatalf("FetchRepos: %v", err)
	}
	want := []starlists.ListedRepository{
		{Name: "octocat/repo-a"},
		{Name: "octocat/repo-b"},
		{Name: "(private 43)", Language: "Go", Color: "#Go", IsPrivate: true},
		{Name: "octocat/repo-c"},
	}
	if !slices.Equal(repos, want) {
		t.Errorf("FetchRepos = %+v, want %+v", repos, want)
	}
	if got := logs.String(); strings.Count(got, "GitHub gave no repository ID") != 1 || !strings.Contains(got, "repo=octocat/repo-c") {
		t.Errorf("want one missing ID warning, for octocat/repo-c:\n%s", got)
	}
}

// TestGraphQLNavigator_FetchReposMissingPageFails asserts a later page
// without the list, or without its items, fails FetchRepos instead of
// returning the list cut short.
func TestGraphQLNavigator_FetchReposMissingPageFails(t *testing.T) {
	t.Parallel()
	var noItems githubapi.UserListItemsNode = &githubapi.UserListItemsNodeUserList{}
	for name, page := range map[string]*githubapi.UserListItemsResponse{
		"no list":  {},
		"no items": {Node: &noItems},
	} {
		resp := sampleResponse()
		first := resp.User.Lists.Nodes[0]
		first.Id = "UL_1"
		first.Items.PageInfo = &githubapi.UserListsUserListsUserListConnectionNodesUserListItemsUserListItemsConnectionPageInfo{HasNextPage: true, EndCursor: strPtr("c1")}
		nav := starlists.NewGraphQLNavigator(&fakeGQL{resp: resp, pages: map[string]*githubapi.UserListItemsResponse{"c1": page}}, "octocat", 10, 2, nil, nil)
		lists, err := nav.FetchLists(context.Background(), "")
		if err != nil {
			t.Fatalf("%s: FetchLists: %v", name, err)
		}
		if repos, err := nav.FetchRepos(context.Background(), lists[0].URL); err == nil {
			t.Errorf("%s: FetchRepos = %+v, want an error", name, repos)
		}
	}
}
