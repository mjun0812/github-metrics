package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/base"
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

	body, err := engine.MarshalWithProvider(context.Background(), data, dataprovidertest.FromData(data))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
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

// TestMarshal_OmitEmpty asserts struct fields tagged omitempty are left
// out when empty, as encoding/json leaves them out, while untagged and
// non-empty fields stay, and a struct field is never empty.
func TestMarshal_OmitEmpty(t *testing.T) {
	t.Parallel()

	type inner struct {
		Value int `json:"value"`
	}
	type result struct {
		EmptyString string         `json:"emptyString,omitempty"`
		EmptySlice  []string       `json:"emptySlice,omitempty"`
		EmptyMap    map[string]int `json:"emptyMap,omitempty"`
		NilPointer  *inner         `json:"nilPointer,omitempty"`
		False       bool           `json:"false,omitempty"`
		Zero        int            `json:"zero,omitempty"`
		ZeroStruct  inner          `json:"zeroStruct,omitempty"`
		Kept        string         `json:"kept,omitempty"`
		Untagged    int
		Unnamed     int    `json:",omitempty"`
		Plain       string `json:"plain"`
	}
	data := plugins.NewData()
	data.Plugins["sample"] = &result{EmptySlice: []string{}, EmptyMap: map[string]int{}, Kept: "x"}

	body, err := engine.MarshalWithProvider(context.Background(), data, dataprovidertest.FromData(data))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got struct {
		Plugins map[string]map[string]any `json:"plugins"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	sample := got.Plugins["sample"]
	for _, key := range []string{"emptyString", "emptySlice", "emptyMap", "nilPointer", "false", "zero", "unnamed", ""} {
		if value, ok := sample[key]; ok {
			t.Errorf("empty omitempty field %q = %v, want it left out", key, value)
		}
	}
	for _, key := range []string{"zeroStruct", "kept", "untagged", "plain"} {
		if _, ok := sample[key]; !ok {
			t.Errorf("field %q missing from %v", key, sample)
		}
	}
}

// TestMarshal_UniqueLogins publishes the login lists of watchers and
// stargazers beside the per-repository sums, with the distinct count
// only when every list is complete, and leaves them out while they were
// not fetched.
func TestMarshal_UniqueLogins(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.Computed.Repositories.Watchers = 5
	data.Computed.Repositories.UniqueWatchers = &plugins.RepositoryLogins{
		Complete: map[string][]string{"octocat/alpha": {"ann", "octocat"}, "octocat/beta": {"octocat"}, "octocat/gamma": {}},
	}
	data.Computed.Repositories.UniqueStargazers = &plugins.RepositoryLogins{
		Complete:   map[string][]string{"octocat/alpha": {"ann"}},
		Incomplete: map[string]plugins.PartialLogins{"octocat/beta": {TotalCount: 300, Logins: []string{"bob"}}},
	}
	body, err := engine.MarshalWithProvider(context.Background(), data, dataprovidertest.FromData(data))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	var got struct {
		Computed map[string]json.RawMessage `json:"computed"`
	}
	if err = json.Unmarshal(body, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for key, want := range map[string]string{
		"uniqueWatchers":   `{"complete":{"octocat/alpha":["ann","octocat"],"octocat/beta":["octocat"],"octocat/gamma":[]},"count":2,"incomplete":{}}`,
		"uniqueStargazers": `{"complete":{"octocat/alpha":["ann"]},"incomplete":{"octocat/beta":{"logins":["bob"],"totalCount":300}}}`,
	} {
		if string(got.Computed[key]) != want {
			t.Errorf("computed.%s = %s, want %s", key, got.Computed[key], want)
		}
	}
	if !strings.Contains(string(got.Computed["repositories"]), `"watchers":5`) {
		t.Errorf("computed.repositories = %s, want the per-repository sum watchers 5", got.Computed["repositories"])
	}

	body, err = engine.MarshalWithProvider(context.Background(), plugins.NewData(), dataprovidertest.FromData(plugins.NewData()))
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	if strings.Contains(string(body), "unique") {
		t.Errorf("output without fetched lists has login lists: %s", body)
	}
}

func TestMarshal_TimezoneError(t *testing.T) {
	t.Parallel()

	data := plugins.NewData()
	data.Config.Timezone.Name = "UTC"
	data.Config.Timezone.Error = errors.New("invalid timezone: Not/AZone")

	body, _ := engine.MarshalWithProvider(context.Background(), data, dataprovidertest.FromData(data))
	if !strings.Contains(string(body), `"invalid timezone: Not/AZone"`) {
		t.Fatalf("timezone error not surfaced into errors[]: %s", body)
	}
}

func TestMarshal_TokenNeverLeaks(t *testing.T) {
	t.Parallel()

	data := plugins.NewData()
	data.SetPlugin("traffic", config.NewToken("ghp_secret_value"))

	body, _ := engine.MarshalWithProvider(context.Background(), data, dataprovidertest.FromData(data))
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

	body, _ := engine.MarshalWithProvider(context.Background(), data, dataprovidertest.FromData(data))
	if !strings.Contains(string(body), `"2025-01-01T00:30:00Z"`) {
		t.Fatalf("time not serialized as RFC 3339: %s", body)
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
	body, _ := engine.MarshalWithProvider(context.Background(), data, dataprovidertest.FromData(data))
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
