package integration_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/mjun0812/github-metrics/internal/engine"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// userRepositoriesOnePrivate pages two public repositories and one
// private one.
const userRepositoriesOnePrivate = `{
	"data": {
		"user": {
			"repositories": {
				"totalCount": 3,
				"pageInfo": {"hasNextPage": false, "endCursor": null},
				"nodes": [
					{"databaseId": 1, "id": "R_kgDOA", "name": "alpha", "nameWithOwner": "octocat/alpha", "url": "https://github.com/octocat/alpha", "isPrivate": false, "isFork": false, "stargazerCount": 100, "forkCount": 10, "watchers": {"totalCount": 5}},
					{"databaseId": 2, "id": "R_kgDOB", "name": "beta", "nameWithOwner": "octocat/beta", "url": "https://github.com/octocat/beta", "isPrivate": false, "isFork": false, "stargazerCount": 50, "forkCount": 3, "watchers": {"totalCount": 2}},
					{"databaseId": 3, "id": "R_kgDOC", "name": "secret", "nameWithOwner": "octocat/secret", "url": "https://github.com/octocat/secret", "isPrivate": true, "isFork": false, "stargazerCount": 7, "forkCount": 0, "watchers": {"totalCount": 1}}
				]
			}
		}
	}
}`

// TestCompute_RepositoriesPrivateUnknownValue asserts an unknown
// repositories_private value fails the run as an input error before any
// plugin fetches data.
func TestCompute_RepositoriesPrivateUnknownValue(t *testing.T) {
	t.Parallel()
	deps, fixture := newEngineDeps(t, map[string]string{
		"User":             userOctocat,
		"UserRepositories": userRepositoriesOnePrivate,
	})
	_, err := engine.Compute(context.Background(), engine.Request{
		Login:  "octocat",
		Format: "json",
		Inputs: map[string]any{"repositories_private": "bogus"},
	}, deps)
	var inputErr *xerrors.InputError
	if !errors.As(err, &inputErr) || inputErr.Field != "repositories_private" {
		t.Fatalf("Compute error = %v, want an InputError for repositories_private", err)
	}
	if n := fixture.calls.Load(); n != 0 {
		t.Errorf("GraphQL calls = %d, want 0 before the input is rejected", n)
	}
}

// TestCompute_RepositoriesPrivateTotals asserts private repositories
// count toward the account totals unless repositories_private is
// exclude.
func TestCompute_RepositoriesPrivateTotals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		inputs map[string]any
		count  float64
	}{
		{"unset", map[string]any{}, 3},
		{"show", map[string]any{"repositories_private": "show"}, 3},
		{"exclude", map[string]any{"repositories_private": "exclude"}, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			deps, _ := newEngineDeps(t, map[string]string{
				"User":             userOctocat,
				"UserRepositories": userRepositoriesOnePrivate,
			})
			res, err := engine.Compute(context.Background(), engine.Request{
				Login:  "octocat",
				Format: "json",
				Inputs: tc.inputs,
			}, deps)
			if err != nil {
				t.Fatalf("Compute: %v", err)
			}
			var out struct {
				Computed struct {
					Repositories struct {
						Count      float64 `json:"count"`
						Stargazers float64 `json:"stargazers"`
					} `json:"repositories"`
				} `json:"computed"`
			}
			if err := json.Unmarshal(res.Output, &out); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if got := out.Computed.Repositories.Count; got != tc.count {
				t.Errorf("computed.repositories.count = %v, want %v", got, tc.count)
			}
			wantStars := 157.0
			if tc.count == 2 {
				wantStars = 150
			}
			if got := out.Computed.Repositories.Stargazers; got != wantStars {
				t.Errorf("computed.repositories.stargazers = %v, want %v", got, wantStars)
			}
		})
	}
}

// repositorySecret is the Repository response for a private repository
// the repository template names.
const repositorySecret = `{
  "data": {
    "repository": {
      "databaseId": 9001,
      "id": "R_secret",
      "name": "secret",
      "nameWithOwner": "octocat/secret",
      "isPrivate": true,
      "description": "explicitly requested",
      "stargazerCount": 7,
      "forkCount": 0,
      "watchers": { "totalCount": 1 },
      "isArchived": false,
      "primaryLanguage": null,
      "licenseInfo": null,
      "defaultBranchRef": { "name": "main" },
      "owner": { "__typename": "User", "login": "octocat", "avatarUrl": "https://avatars.githubusercontent.com/u/12345?v=4" },
      "issues": { "totalCount": 0 },
      "pullRequests": { "totalCount": 0 }
    }
  }
}`

// TestCompute_RepositoryTemplateShowsPrivateTarget asserts the
// repository template renders the private repository it names, whatever
// repositories_private says.
func TestCompute_RepositoryTemplateShowsPrivateTarget(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"", "exclude"} {
		t.Run("mode="+mode, func(t *testing.T) {
			t.Parallel()
			deps, _ := newEngineDepsWithREST(t, "octocat", map[string]string{
				"User":             userOctocat,
				"UserRepositories": userRepositoriesOnePrivate,
				"Repository":       repositorySecret,
			}, func(mux *mocks.RESTMux) {
				scopes := http.Header{}
				scopes.Set("X-OAuth-Scopes", "repo")
				mux.OnHeader("/", http.StatusOK, `{}`, scopes)
				mux.OnBody("/repos/octocat/secret/traffic/views", http.StatusOK, `{"count":12,"uniques":3}`)
			})
			inputs := map[string]any{"user": "octocat", "repo": "secret", "plugin_traffic": "yes"}
			if mode != "" {
				inputs["repositories_private"] = mode
			}
			res, err := engine.Compute(context.Background(), engine.Request{
				Login:    "octocat",
				Repo:     "secret",
				Account:  plugins.AccountRepository,
				Template: "repository",
				Format:   "json",
				Inputs:   inputs,
			}, deps)
			if err != nil {
				t.Fatalf("Compute: %v", err)
			}
			var out struct {
				Repo struct {
					NameWithOwner string `json:"name_with_owner"`
				} `json:"repo"`
				Plugins struct {
					Traffic struct {
						Views map[string]any `json:"views"`
					} `json:"traffic"`
				} `json:"plugins"`
			}
			if err := json.Unmarshal(res.Output, &out); err != nil {
				t.Fatalf("Unmarshal: %v", err)
			}
			if out.Repo.NameWithOwner != "octocat/secret" {
				t.Errorf("repo.name_with_owner = %q, want octocat/secret", out.Repo.NameWithOwner)
			}
			if _, ok := out.Plugins.Traffic.Views["octocat/secret"]; !ok {
				t.Errorf("plugins.traffic.views = %v, want the octocat/secret row", out.Plugins.Traffic.Views)
			}
		})
	}
}
