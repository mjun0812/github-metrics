package engine_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/base"
	"github.com/mjun0812/github-metrics/internal/privacy"
)

func TestMarshal_TopLevelShape(t *testing.T) {
	t.Parallel()

	data := plugins.NewData()
	data.Account = plugins.AccountUser
	data.User = &plugins.User{Login: "octocat", Name: "The Octocat", AvatarURL: "https://example/x.png", Followers: 5, Commits: 9}
	data.Computed.Repositories.Count = 250
	data.Computed.Repositories.Stargazers = 150
	data.Computed.Repositories.Forks = 13
	data.Computed.Repositories.DiskUsage = 640
	data.Computed.Repositories.Deployments = 3
	data.Computed.Repositories.LicensePreference = []plugins.LicenseShare{{Name: "MIT", Count: 4}, {Name: "Apache-2.0", Count: 2}}
	data.Plugins["base"] = &base.Result{Profile: &plugins.Profile{}, RepositorySummary: &data.Computed.Repositories}

	body, err := engine.Marshal(data)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if !json.Valid(body) {
		t.Fatalf("Marshal produced invalid JSON: %s", body)
	}
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}

	wantTopKeys := []string{"account", "user", "config", "computed", "plugins", "errors"}
	for _, k := range wantTopKeys {
		if _, ok := got[k]; !ok {
			t.Errorf("top-level key %q missing", k)
		}
	}
	if got["account"] != "user" {
		t.Errorf("account = %v", got["account"])
	}
	user, _ := got["user"].(map[string]any)
	if user["login"] != "octocat" {
		t.Errorf("user.login = %v", user["login"])
	}
	if user["avatarUrl"] != "https://example/x.png" {
		t.Errorf("user.avatarUrl = %v", user["avatarUrl"])
	}
	if f, _ := user["followers"].(map[string]any); f["totalCount"] != float64(5) {
		t.Errorf("user.followers = %v, want {totalCount: 5}", user["followers"])
	}
	if cal, _ := json.Marshal(user["calendar"]); string(cal) != `{"contributionCalendar":{"weeks":[]}}` {
		t.Errorf("user.calendar = %s, want no weeks", cal)
	}
	for _, k := range []string{"contributionsCollection", "repositoriesContributedTo"} {
		if _, ok := user[k]; ok {
			t.Errorf("user.%s present, want omitted", k)
		}
	}
	computed, _ := got["computed"].(map[string]any)
	repos, _ := computed["repositories"].(map[string]any)
	if repos["count"].(float64) != 250 {
		t.Errorf("computed.repositories.count = %v", repos["count"])
	}
	if repos["deployments"] != float64(3) {
		t.Errorf("computed.repositories.deployments = %v, want 3", repos["deployments"])
	}
	if lic, _ := json.Marshal(computed["licenses"]); string(lic) != `{"favorite":"MIT","used":{"Apache-2.0":2,"MIT":4}}` {
		t.Errorf("computed.licenses = %s", lic)
	}
	if r, _ := json.Marshal(user["repositories"]); string(r) != `{"totalCount":250,"totalDiskUsage":640}` {
		t.Errorf("user.repositories = %s", r)
	}
	if _, ok := got["plugins"].(map[string]any)["base"]; ok {
		t.Error("plugins.base present, want omitted as it publishes nothing")
	}
}

func TestMarshal_TimezoneError(t *testing.T) {
	t.Parallel()

	data := plugins.NewData()
	data.Config.Timezone.Name = "UTC"
	data.Config.Timezone.Error = errors.New("invalid timezone: Not/AZone")

	body, _ := engine.Marshal(data)
	if !strings.Contains(string(body), `"invalid timezone: Not/AZone"`) {
		t.Fatalf("timezone error not surfaced into errors[]: %s", body)
	}
}

func TestMarshal_TokenNeverLeaks(t *testing.T) {
	t.Parallel()

	data := plugins.NewData()
	data.SetPlugin("traffic", config.NewToken("ghp_secret_value"))

	body, _ := engine.Marshal(data)
	if strings.Contains(string(body), "ghp_secret_value") {
		t.Fatalf("Token raw value leaked into JSON: %s", body)
	}
	if !strings.Contains(string(body), `"(provided)"`) {
		t.Fatalf("expected (provided) placeholder, got: %s", body)
	}
}

func TestMarshal_TimeAsRFC3339(t *testing.T) {
	t.Parallel()

	data := plugins.NewData()
	data.SetPlugin("ts", time.Date(2025, 1, 1, 0, 30, 0, 0, time.UTC))

	body, _ := engine.Marshal(data)
	if !strings.Contains(string(body), `"2025-01-01T00:30:00Z"`) {
		t.Fatalf("time not serialized as RFC 3339: %s", body)
	}
}

func TestMarshal_NilDataReturnsEmptyEnvelope(t *testing.T) {
	t.Parallel()

	body, err := engine.Marshal(nil)
	if err != nil {
		t.Fatalf("Marshal(nil): %v", err)
	}
	var got map[string]any
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got["account"] != "" {
		t.Errorf("expected empty account for nil data, got %v", got["account"])
	}
}

func TestMarshal_NonStringKeyMapBecomesPairs(t *testing.T) {
	t.Parallel()

	data := plugins.NewData()
	data.SetPlugin("by-id", map[int]string{
		3: "c",
		1: "a",
		2: "b",
	})
	body, _ := engine.Marshal(data)
	var got struct {
		Plugins map[string]any `json:"plugins"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	pairs, ok := got.Plugins["by-id"].([]any)
	if !ok {
		t.Fatalf("expected []pair for non-string-key map, got %T", got.Plugins["by-id"])
	}
	if len(pairs) != 3 {
		t.Fatalf("len = %d", len(pairs))
	}
	first := pairs[0].(map[string]any)
	if first["key"].(float64) != 1 {
		t.Fatalf("pairs not sorted by key (expected 1 first): %v", pairs)
	}
}

// TestMarshal_PrivateErrors asserts that unless
// plugin_repositories_indepth_json_private is on, a top-level error
// about a private repository is reported by its plugin name only,
// without the repository or commit, in every mode, while other errors
// keep their message.
func TestMarshal_PrivateErrors(t *testing.T) {
	t.Parallel()
	hidden := []string{`"languages.recent: failed for a private repository"`, `"failed for a private repository"`, `"habits: rate limited"`}
	for _, test := range []struct {
		mode        privacy.Mode
		jsonPrivate bool
		want        []string
		notWant     []string
	}{
		{privacy.GitHubID, false, hidden, []string{"(private 9001)", "(private #482139075)", "abc1234", "octocat/secret"}},
		{privacy.Slug, false, hidden, []string{"(private #482139075)", "abc1234", "octocat/secret"}},
		{
			privacy.GitHubID, true,
			[]string{`"languages.recent: commit (private 9001)/abc1234: not found"`, `"habits: rate limited"`},
			[]string{"octocat/secret", "failed for a private repository"},
		},
		{
			privacy.Slug, true,
			[]string{`"languages.recent: commit octocat/secret/abc1234: not found"`},
			[]string{"failed for a private repository"},
		},
	} {
		private := privacy.New(test.mode)
		private.SetJSONPrivate(test.jsonPrivate)
		private.Name("octocat/secret", "9001", true)
		data := plugins.NewData()
		data.SetPrivateRepos(private)
		data.AppendError(errors.New("languages.recent: commit octocat/secret/abc1234: not found"))
		data.AppendError(errors.New("(private #482139075) failed"))
		data.AppendError(errors.New("habits: rate limited"))

		body, err := engine.Marshal(data)
		if err != nil {
			t.Fatalf("%s/%v: Marshal: %v", test.mode, test.jsonPrivate, err)
		}
		for _, want := range test.want {
			if !strings.Contains(string(body), want) {
				t.Errorf("%s/%v: JSON lacks %s: %s", test.mode, test.jsonPrivate, want, body)
			}
		}
		for _, notWant := range test.notWant {
			if strings.Contains(string(body), notWant) {
				t.Errorf("%s/%v: JSON has %s: %s", test.mode, test.jsonPrivate, notWant, body)
			}
		}
	}
}
