// Package integration_test covers the M7 per-plugin Mode-tag contract:
// under the repository template, the reused plugins tag `mode` on
// their Result.
package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// modeOf extracts the per-plugin `mode` field from the marshalled
// engine Result. We use the JSON envelope instead of a typed result
// per plugin so this single test scales across all 6 affected
// plugins without 6 type assertions.
func modeOf(t *testing.T, raw []byte, slug string) string {
	t.Helper()
	var env struct {
		Plugins map[string]struct {
			Mode string `json:"mode"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		t.Fatalf("decode envelope: %v", err)
	}
	if env.Plugins == nil {
		return ""
	}
	return env.Plugins[slug].Mode
}

// TestRepoMode_TagModeRepo (M7 contract §5): under the repository
// template, at least one of the 6 mode-tagging plugins (activity,
// contributors, languages, people, sponsors, stargazers) reaches its
// success path and tags `mode == "repo"`.
func TestRepoMode_TagModeRepo(t *testing.T) {
	t.Parallel()
	deps, _ := newEngineDeps(t, map[string]string{
		"User":             userOctocat,
		"UserRepositories": userRepositories250,
		"Repository":       repositoryHelloWorld,
	})
	res, err := engine.Compute(context.Background(), engine.Request{
		Login:    "octocat",
		Repo:     "hello-world",
		Account:  plugins.AccountRepository,
		Template: "repository",
		Format:   "json",
		// The JSON lists only enabled plugins, as upstream's does.
		Inputs: map[string]any{
			"user": "octocat", "repo": "hello-world",
			"plugin_activity": true, "plugin_contributors": true, "plugin_languages": true,
			"plugin_people": true, "plugin_sponsors": true, "plugin_stargazers": true,
		},
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	any := false
	for _, slug := range []string{
		"activity", "contributors", "languages",
		"people", "sponsors", "stargazers",
	} {
		if modeOf(t, res.Output, slug) == "repo" {
			any = true
			break
		}
	}
	if !any {
		t.Errorf("no plugin tagged Mode=\"repo\" — mode-tagging contract not exercised")
	}
}

// TestRepoMode_NamesFromGitHub replaces user and repo inputs that do
// not exactly match the repository GitHub returns with its names under
// the repository template, with a warning, so the card shows GitHub's
// owner.
func TestRepoMode_NamesFromGitHub(t *testing.T) {
	t.Parallel()
	deps, _ := newEngineDeps(t, map[string]string{"User": userOctocat, "Repository": repositoryHelloWorld})
	var logs bytes.Buffer
	deps.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	res, err := engine.Compute(context.Background(), engine.Request{
		Login:    "OctoCat",
		Repo:     "Hello-World",
		Account:  plugins.AccountRepository,
		Template: "repository",
		Format:   "json",
		Inputs:   map[string]any{"user": "OctoCat", "repo": "Hello-World"},
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if repo := res.Data.RepoRef(); repo == nil || repo.Owner != "octocat" || repo.Name != "hello-world" {
		t.Errorf("repo = %+v, want octocat/hello-world", repo)
	}
	if prov, ok := res.Provider.(*dataprovider.Provider); !ok || prov.Login() != "octocat" {
		t.Errorf("provider login = %v, want octocat", res.Provider)
	}
	if !strings.Contains(logs.String(), "do not exactly match the repository GitHub returns") ||
		!strings.Contains(logs.String(), "repository=OctoCat/Hello-World") {
		t.Errorf("log has no warning for the user and repo inputs:\n%s", logs.String())
	}
}
