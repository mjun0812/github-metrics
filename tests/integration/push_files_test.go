package integration_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/engine"
	_ "github.com/mjun0812/github-metrics/internal/plugins/habits"
	_ "github.com/mjun0812/github-metrics/internal/plugins/languages"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// TestCompute_PushFilesFetchedOnce asserts the habits and
// languages.recent sections of one card share the changed files of each
// commit and push.
func TestCompute_PushFilesFetchedOnce(t *testing.T) {
	t.Parallel()
	const (
		commitPath  = "/repos/octocat/alpha/commits/c1"
		comparePath = "/repos/octocat/alpha/compare/aaa...bbb"
	)
	created := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	push := func(payload string) string {
		return `{"type":"PushEvent","public":true,"repo":{"name":"octocat/alpha"},"created_at":"` + created + `","payload":` + payload + `}`
	}
	var rest *mocks.RESTMux
	deps, _ := newEngineDepsWithREST(t, "octocat", map[string]string{
		"User":             userOctocat,
		"UserRepositories": userRepositories250,
	}, func(mux *mocks.RESTMux) {
		rest = mux
		mux.OnBody("/users/octocat/events", 200, "["+push(`{"commits":[{"sha":"c1"}]}`)+","+push(`{"before":"aaa","head":"bbb"}`)+"]")
		mux.OnBody(commitPath, 200, `{"files":[{"filename":"main.go","additions":60,"deletions":0}]}`)
		mux.OnBody(comparePath, 200, `{"total_commits":2,"files":[{"filename":"lib.py","additions":40,"deletions":0}]}`)
	})
	res, err := engine.Compute(context.Background(), engine.Request{
		Login:    "octocat",
		Template: "classic",
		Format:   "json",
		Inputs: map[string]any{
			"plugin_habits":             "yes",
			"plugin_habits_charts":      "yes",
			"plugin_languages":          "yes",
			"plugin_languages_sections": "recently-used",
			"chrome_header":             false,
			"chrome_activity":           false,
			"chrome_community":          false,
			"chrome_repositories":       false,
		},
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("Result.Errors = %v", res.Errors)
	}
	var output struct {
		Plugins struct {
			Habits struct {
				Linguist struct {
					Ordered []struct {
						Name string `json:"name"`
					} `json:"ordered"`
				} `json:"linguist"`
			} `json:"habits"`
			Recent struct {
				Commits int `json:"commits"`
				Total   int `json:"total"`
			} `json:"languages.recent"`
		} `json:"plugins"`
	}
	if err := json.Unmarshal(res.Output, &output); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if languages := output.Plugins.Habits.Linguist.Ordered; len(languages) != 2 || languages[0].Name != "Go" || languages[1].Name != "Python" {
		t.Errorf("habits languages = %+v, want Go and Python", languages)
	}
	if recent := output.Plugins.Recent; recent.Commits != 3 || recent.Total != 100 {
		t.Errorf("languages.recent = %+v, want 3 commits and 100 lines", recent)
	}
	for _, path := range []string{commitPath, comparePath} {
		if calls := rest.Calls(path); calls != 1 {
			t.Errorf("requests for %s = %d, want 1", path, calls)
		}
	}
}
