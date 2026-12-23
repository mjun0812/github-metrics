package integration_test

import (
	"context"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/plugins"
	_ "github.com/mjun0812/github-metrics/internal/plugins/releases"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// withReleases returns the GraphQL fixture body with the repository name
// counting two releases.
func withReleases(body, name string) string {
	nameField := `"nameWithOwner": "` + name + `",`
	return strings.Replace(body, nameField, nameField+` "releases": {"totalCount": 2},`, 1)
}

// releasesREST answers the two releases of octocat/alpha and
// octocat/hello-world. octocat/beta counts none, so a request for its
// releases gets a 404, which fails the section.
func releasesREST(mux *mocks.RESTMux) {
	const withAssets = `[
		{"tag_name":"v1.1.0","draft":false,"published_at":"2026-03-01T00:00:00Z","assets":[{"name":"cli","download_count":1200}]},
		{"tag_name":"v1.0.0","draft":false,"published_at":"2026-01-01T00:00:00Z","assets":[{"name":"cli","download_count":300}]}
	]`
	mux.OnBody("/repos/octocat/alpha/releases", 200, withAssets)
	mux.OnBody("/repos/octocat/hello-world/releases", 200, withAssets)
}

// TestRepositoryTemplate_Releases asserts the repository template draws
// the release downloads of its one repository and tags the result as
// repository mode.
func TestRepositoryTemplate_Releases(t *testing.T) {
	t.Parallel()
	for _, format := range []string{"svg", "json"} {
		t.Run(format, func(t *testing.T) {
			t.Parallel()
			deps, _ := newEngineDepsWithREST(t, "octocat", map[string]string{
				"User":             userOctocat,
				"UserRepositories": userRepositories250,
				"Repository":       withReleases(repositoryHelloWorld, "octocat/hello-world"),
			}, releasesREST)
			res, err := engine.Compute(context.Background(), engine.Request{
				Login:    "octocat",
				Repo:     "hello-world",
				Account:  plugins.AccountRepository,
				Template: "repository",
				Format:   format,
				Inputs:   map[string]any{"user": "octocat", "repo": "hello-world", "plugin_releases": true},
			}, deps)
			if err != nil {
				t.Fatalf("Compute: %v", err)
			}
			if len(res.Errors) != 0 {
				t.Fatalf("Result.Errors = %v", res.Errors)
			}
			if format == "json" {
				if mode := modeOf(t, res.Output, "releases"); mode != plugins.ModeRepo {
					t.Errorf("plugins.releases.mode = %q, want %q", mode, plugins.ModeRepo)
				}
				return
			}
			for _, want := range []string{`data-section="releases"`, ">Release downloads<", ">1.5k downloads<", ">2 releases<", ">octocat/hello-world<"} {
				if !strings.Contains(string(res.Output), want) {
					t.Errorf("card lacks %q", want)
				}
			}
		})
	}
}

// TestComputeReleases renders the section through the engine on the
// classic template.
func TestComputeReleases(t *testing.T) {
	t.Parallel()
	deps, _ := newEngineDepsWithREST(t, "octocat", map[string]string{
		"User":             userOctocat,
		"UserRepositories": withReleases(userRepositories250, "octocat/alpha"),
	}, releasesREST)
	res, err := engine.Compute(context.Background(), engine.Request{
		Login:    "octocat",
		Template: "classic",
		Format:   "svg",
		Inputs: map[string]any{
			"plugin_releases":     "yes",
			"chrome_header":       false,
			"chrome_activity":     false,
			"chrome_community":    false,
			"chrome_repositories": false,
		},
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("Result.Errors = %v", res.Errors)
	}
	for _, want := range []string{`data-section="releases"`, ">1.5k downloads<", ">1 repository<", ">octocat/alpha<", ">v1.1.0<"} {
		if !strings.Contains(string(res.Output), want) {
			t.Errorf("card lacks %q", want)
		}
	}
}
