package dataprovider_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

func TestRepositoryLanguagePages(t *testing.T) {
	t.Parallel()
	const node = `{"id":"R_tool","name":"tool","nameWithOwner":"octocat/tool","languages":{
		"pageInfo":{"hasNextPage":true,"endCursor":"next"},
		"edges":[{"size":42,"node":{"name":"Go","color":"#00ADD8"}}]}}`
	const connection = `{"totalCount":1,"pageInfo":{"hasNextPage":false},"nodes":[` + node + `]}`
	for operation, response := range map[string]string{
		"UserRepositories":            `{"data":{"user":{"repositories":` + connection + `}}}`,
		"OrganizationRepositories":    `{"data":{"organization":{"repositories":` + connection + `}}}`,
		"UserContributedRepositories": `{"data":{"user":{"repositoriesContributedTo":` + connection + `}}}`,
		"Repository":                  `{"data":{"repository":` + node + `}}`,
	} {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()
			transport := newOwnerTransport(false)
			transport.bodies[operation] = response
			transport.bodies["RepositoryLanguages"] = `{"data":{"node":{"__typename":"Repository","languages":{
				"pageInfo":{"hasNextPage":false},
				"edges":[{"size":310,"node":{"name":"Rust","color":"#dea584"}}]}}}}`
			provider := newProviderWith(t, transport)
			switch operation {
			case "OrganizationRepositories":
				transport.bodies["User"] = userNotFoundBody
				transport.bodies["Organization"] = orgResponseBody
			case "Repository":
				provider = newProviderWithRepo(t, "tool", transport)
			}
			var repos []plugins.Repository
			var err error
			if operation == "UserContributedRepositories" {
				repos, err = provider.ContributedRepositories(t.Context(), 1)
			} else {
				repos, err = provider.Repositories(t.Context())
			}
			if err != nil || len(repos) != 1 {
				t.Fatalf("repositories = %v, err = %v", repos, err)
			}
			languages := repos[0].Languages
			if len(languages) != 2 || languages[0].Name != "Go" || languages[0].Size != 42 ||
				languages[1].Name != "Rust" || languages[1].Size != 310 || languages[1].Color != "#dea584" {
				t.Fatalf("languages = %+v, want Go and Rust from both pages", languages)
			}
			first := transport.sent(operation)
			if len(first) != 1 || !strings.Contains(first[0], "languages(first: 100)") {
				t.Fatal("expected a full first page of languages with the repository query")
			}
			following := transport.sent("RepositoryLanguages")
			if len(following) != 1 {
				t.Fatalf("got %d follow-up requests, want 1", len(following))
			}
			var request struct{ Variables struct{ ID, After string } }
			if err := json.Unmarshal([]byte(following[0]), &request); err != nil {
				t.Fatal(err)
			}
			if request.Variables.ID != "R_tool" || request.Variables.After != "next" {
				t.Fatalf("follow-up variables = %+v", request.Variables)
			}
		})
	}
}

func TestLanguagePageFailureDoesNotRetryRepositoryBatch(t *testing.T) {
	t.Parallel()
	const repositories = `{"data":{"user":{"repositories":{
		"pageInfo":{"hasNextPage":false},"nodes":[{"id":"R_tool","nameWithOwner":"octocat/tool",
		"languages":{"pageInfo":{"hasNextPage":true,"endCursor":"next"},
		"edges":[{"size":42,"node":{"name":"Go"}}]}}]}}}}`
	for _, sample := range []struct {
		status int
		body   string
	}{
		{http.StatusOK, `{"data":{"node":null}}`},
		{http.StatusBadGateway, ""},
		{http.StatusGatewayTimeout, ""},
	} {
		t.Run(http.StatusText(sample.status), func(t *testing.T) {
			t.Parallel()
			transport := mocks.NewGraphQLMux(t)
			transport.OnBody("User", http.StatusOK, userResponseBody)
			transport.OnBody("UserRepositories", http.StatusOK, repositories)
			transport.OnBody("RepositoryLanguages", sample.status, sample.body)
			logger, _ := warnLog()
			provider := newProviderHTTPRetry(t, transport, logger)
			repos, err := provider.Repositories(t.Context())
			if err == nil || len(repos) != 0 {
				t.Fatalf("expected a failed fetch, got repositories=%v err=%v", repos, err)
			}
			for _, operation := range []string{"UserRepositories", "RepositoryLanguages"} {
				if calls := transport.Calls(operation); calls != 1 {
					t.Errorf("%s requested %d times, want 1", operation, calls)
				}
			}
		})
	}
}
