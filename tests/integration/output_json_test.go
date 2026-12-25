package integration_test

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/testutil/golden"
)

// updateGolden is the project-wide `-update` flag declared in this
// file. `internal/testutil/golden.Compare*` looks it up via
// `flag.Lookup("update")`, so every golden test in the project
// picks up the same flag without re-declaring it.
var updateGolden = flag.Bool("update", false, "regenerate golden test fixtures from current output")

// TestComputeJSON_OctocatGolden runs engine.Compute against the
// mocked-GraphQL deps from the M1 foundation tests and compares the
// resulting JSON payload to tests/golden/json/octocat.json via the
// M9 shared `golden.CompareJSON` helper.
func TestComputeJSON_OctocatGolden(t *testing.T) {
	t.Parallel()
	engine.SetVersionForTest(t, "test-version")

	deps, _ := newEngineDeps(t, map[string]string{
		"User":                          userOctocat,
		"UserRepositories":              userRepositories250,
		"UserRepositoriesContributedTo": userRepositoriesContributedToOcto,
	})

	res, err := engine.Compute(context.Background(), engine.Request{
		Login:  "octocat",
		Format: "json",
		// The golden was captured with the v2 default-all section
		// gate. v3.0 (#649) requires explicit chrome_* opt-in for
		// the section set; populate base.Run by enabling at least
		// one of activity / community / repositories.
		Inputs: map[string]any{
			"chrome_header":       "yes",
			"chrome_activity":     "yes",
			"chrome_community":    "yes",
			"chrome_repositories": "yes",
			"chrome_metadata":     "yes",
		},
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.MIME != "application/json" {
		t.Fatalf("MIME = %q, want application/json", res.MIME)
	}
	if !json.Valid(res.Output) {
		t.Fatalf("Output is not valid JSON: %s", res.Output)
	}

	golden.CompareJSON(t, res.Output, "json/octocat.json")
}

// TestComputeJSON_NoContributionQueries asserts a JSON render whose
// plugins show no contribution totals fetches none of them: the JSON
// envelope's user needs only the profile.
func TestComputeJSON_NoContributionQueries(t *testing.T) {
	t.Parallel()
	deps, fixture := newEngineDeps(t, map[string]string{
		"User":             userOctocat,
		"UserRepositories": userRepositories250,
	})
	res, err := engine.Compute(context.Background(), engine.Request{
		Login:  "octocat",
		Format: "json",
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	var out struct {
		User map[string]any `json:"user"`
	}
	if err := json.Unmarshal(res.Output, &out); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if f, _ := out.User["followers"].(map[string]any); f["totalCount"] != float64(1555) {
		t.Errorf("user.followers = %v, want {totalCount: 1555}", out.User["followers"])
	}
	if v, ok := out.User["contributionsCollection"]; ok {
		t.Errorf("user.contributionsCollection = %v, want omitted as it was not fetched", v)
	}
	for _, op := range []string{
		"UserContributionCommits",
		"UserContributionPullRequestReviews",
		"UserContributionPullRequests",
		"UserContributionIssues",
		"UserContributionRestricted",
		"UserIsocalendar",
		"UserRepositoriesContributedTo",
	} {
		if n := fixture.opCalls(op); n != 0 {
			t.Errorf("%s called %d times, want 0", op, n)
		}
	}
	if n := fixture.opCalls("User"); n != 1 {
		t.Errorf("User called %d times, want 1", n)
	}
}

// TestComputeJSON_HeaderCalendar asserts the commit calendar the header
// fetched is published once, as upstream's `user.calendar`, and that
// plugins.header, which then publishes nothing, is left out.
func TestComputeJSON_HeaderCalendar(t *testing.T) {
	t.Parallel()
	deps, _ := newEngineDeps(t, map[string]string{
		"User":             userOctocat,
		"UserRepositories": userRepositories250,
		"UserIsocalendar":  p1UserIsocalendar,
	})
	res, err := engine.Compute(context.Background(), engine.Request{
		Login:  "octocat",
		Format: "json",
		Inputs: map[string]any{"chrome_header": "yes"},
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	var out struct {
		User struct {
			Calendar struct {
				ContributionCalendar struct {
					Weeks []struct {
						ContributionDays []map[string]any `json:"contributionDays"`
					} `json:"weeks"`
				} `json:"contributionCalendar"`
			} `json:"calendar"`
		} `json:"user"`
		Plugins map[string]map[string]any `json:"plugins"`
	}
	if err := json.Unmarshal(res.Output, &out); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	days := 0
	for _, w := range out.User.Calendar.ContributionCalendar.Weeks {
		days += len(w.ContributionDays)
	}
	if days != 15 {
		t.Errorf("user.calendar has %d days, want 15", days)
	}
	if v, ok := out.Plugins["header"]; ok {
		t.Errorf("plugins.header = %v, want omitted as it publishes nothing", v)
	}
}

// TestComputeJSON_OrganizationAccount asserts the JSON `account` field
// is "organization" for an organization login, although the request
// carries the default AccountUser, and that `user` holds the
// organization.
func TestComputeJSON_OrganizationAccount(t *testing.T) {
	t.Parallel()
	deps, _ := newEngineDeps(t, map[string]string{
		"Organization":             orgGithub,
		"OrganizationRepositories": orgRepositories12,
	})
	res, err := engine.Compute(context.Background(), engine.Request{
		Login:   "github",
		Format:  "json",
		Account: plugins.AccountUser,
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	var out struct {
		Account string         `json:"account"`
		User    map[string]any `json:"user"`
	}
	if err := json.Unmarshal(res.Output, &out); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if out.Account != "organization" {
		t.Errorf("account = %q, want organization", out.Account)
	}
	// The top-level user is the organization.
	if out.User["login"] != "github" || out.User["name"] != "GitHub" {
		t.Errorf("user = %v, want the github organization", out.User)
	}
	if out.User["description"] != "How people build software." {
		t.Errorf("user.description = %v, want the organization description", out.User["description"])
	}
	if _, ok := out.User["membersWithRole"].(map[string]any); !ok {
		t.Errorf("user.membersWithRole = %v, want {totalCount}", out.User["membersWithRole"])
	}
	if r, _ := out.User["repositories"].(map[string]any); r["totalCount"] != float64(12) {
		t.Errorf("user.repositories = %v, want totalCount 12", out.User["repositories"])
	}
	// Upstream queries the calendar for user accounts only.
	if v, ok := out.User["calendar"]; ok {
		t.Errorf("user.calendar = %v, want omitted for an organization", v)
	}
}

// Keep `updateGolden` referenced — its declaration is the project's
// canonical -update flag (see comment above). Other golden tests
// look it up via flag.Lookup.
var _ = updateGolden

// TestComputeJSON_RepositoriesForks checks repositories_forks reaches
// the shared repository totals: forks stay out of computed.repositories
// unless it is set, as upstream's base fetch.
func TestComputeJSON_RepositoriesForks(t *testing.T) {
	t.Parallel()
	const repos = `{"data":{"user":{"repositories":{"totalCount":2,"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[
		{"databaseId":1,"id":"R1","name":"alpha","nameWithOwner":"octocat/alpha","url":"https://github.com/octocat/alpha","isPrivate":false,"isFork":false,"stargazerCount":100,"forkCount":10,"watchers":{"totalCount":5}},
		{"databaseId":2,"id":"R2","name":"beta","nameWithOwner":"octocat/beta","url":"https://github.com/octocat/beta","isPrivate":false,"isFork":true,"stargazerCount":50,"forkCount":3,"watchers":{"totalCount":2}}
	]}}}}`
	for _, tc := range []struct {
		forks                     any
		count, stargazers, forked float64
	}{
		{nil, 1, 100, 0},
		{"no", 1, 100, 0},
		{"yes", 2, 150, 1},
	} {
		deps, _ := newEngineDeps(t, map[string]string{"User": userOctocat, "UserRepositories": repos})
		inputs := map[string]any{}
		if tc.forks != nil {
			inputs["repositories_forks"] = tc.forks
		}
		res, err := engine.Compute(context.Background(), engine.Request{
			Login:   "octocat",
			Format:  "json",
			Account: plugins.AccountUser,
			Inputs:  inputs,
		}, deps)
		if err != nil {
			t.Fatalf("Compute: %v", err)
		}
		var out struct {
			Computed struct {
				Repositories map[string]any `json:"repositories"`
			} `json:"computed"`
		}
		if err := json.Unmarshal(res.Output, &out); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		r := out.Computed.Repositories
		if r["count"] != tc.count || r["stargazers"] != tc.stargazers || r["forked"] != tc.forked {
			t.Errorf("repositories_forks=%v: computed.repositories = %v, want count %v, stargazers %v, forked %v",
				tc.forks, r, tc.count, tc.stargazers, tc.forked)
		}
	}
}

// TestComputeJSON_BaseIndepth checks base_indepth reaches the contribution
// totals: they are queried once unless it is set, and then once per year
// of account age.
func TestComputeJSON_BaseIndepth(t *testing.T) {
	t.Parallel()
	totals := map[string]struct {
		field string
		count int
	}{
		"UserContributionCommits":            {"totalCommitContributions", 7},
		"UserContributionPullRequestReviews": {"totalPullRequestReviewContributions", 2},
		"UserContributionPullRequests":       {"totalPullRequestContributions", 5},
		"UserContributionIssues":             {"totalIssueContributions", 4},
		"UserContributionRestricted":         {"restrictedContributionsCount", 3},
	}
	// An account in the middle of its third 365-day window.
	const wantWindows = 3
	createdAt := time.Now().UTC().AddDate(0, 0, -(2*365 + 180)).Format(time.RFC3339)
	user := strings.Replace(userOctocat, "2008-01-14T04:33:35Z", createdAt, 1)
	for _, indepth := range []string{"no", "yes"} {
		responses := map[string]string{"User": user, "UserRepositories": userRepositories250}
		for op, total := range totals {
			responses[op] = fmt.Sprintf(`{"data":{"user":{"contributionsCollection":{%q:%d}}}}`, total.field, total.count)
		}
		deps, fixture := newEngineDeps(t, responses)
		wantQueries := 1
		if indepth == "yes" {
			wantQueries = wantWindows
		}
		res, err := engine.Compute(context.Background(), engine.Request{
			Login:   "octocat",
			Format:  "json",
			Account: plugins.AccountUser,
			Inputs:  map[string]any{"chrome_activity": "yes", "base_indepth": indepth},
		}, deps)
		if err != nil {
			t.Fatalf("Compute: %v", err)
		}
		if len(res.Errors) != 0 {
			t.Errorf("base_indepth=%s: errors = %v, want none", indepth, res.Errors)
		}
		var out struct {
			User struct {
				ContributionsCollection map[string]any `json:"contributionsCollection"`
			} `json:"user"`
		}
		if err := json.Unmarshal(res.Output, &out); err != nil {
			t.Fatalf("Unmarshal: %v", err)
		}
		for op, total := range totals {
			if queries := fixture.opCalls(op); queries != wantQueries {
				t.Errorf("base_indepth=%s: %s queried %d times, want %d", indepth, op, queries, wantQueries)
			}
			if got := out.User.ContributionsCollection[total.field]; got != float64(total.count*wantQueries) {
				t.Errorf("base_indepth=%s: %s = %v, want %d", indepth, total.field, got, total.count*wantQueries)
			}
		}
	}
}

// TestComputeJSON_OwnerLeftOut checks the engine runs the deferred
// fixups before the output: the user's watch and star of their own
// repository leave the totals.
func TestComputeJSON_OwnerLeftOut(t *testing.T) {
	t.Parallel()
	const repos = `{"data":{"user":{"repositories":{"totalCount":1,"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[
		{"databaseId":1,"id":"R1","name":"alpha","nameWithOwner":"octocat/alpha","url":"https://github.com/octocat/alpha","isPrivate":false,"isFork":false,"stargazerCount":100,"forkCount":0,"watchers":{"totalCount":10}}
	]}}}}`
	const watching = `{"data":{"user":{"watching":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[{"nameWithOwner":"octocat/alpha"}]}}}}`
	const starred = `{"data":{"user":{"starredRepositories":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[{"nameWithOwner":"octocat/alpha"},{"nameWithOwner":"hubot/beta"}]}}}}`
	deps, _ := newEngineDeps(t, map[string]string{
		"User": userOctocat, "UserRepositories": repos, "UserWatching": watching, "UserStarredNames": starred,
	})
	res, err := engine.Compute(context.Background(), engine.Request{
		Login:   "octocat",
		Format:  "json",
		Account: plugins.AccountUser,
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	var out struct {
		Computed struct {
			Repositories map[string]any `json:"repositories"`
		} `json:"computed"`
	}
	if err := json.Unmarshal(res.Output, &out); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if r := out.Computed.Repositories; r["watchers"] != float64(9) || r["stargazers"] != float64(99) {
		t.Errorf("computed.repositories watchers/stargazers = %v/%v, want 9/99", r["watchers"], r["stargazers"])
	}
}

// TestComputeJSON_WatchersUnique checks the JSON output runs the
// deferred fixups that list the logins before the output:
// computed.uniqueWatchers lists each repository's watchers but the user,
// and counts a person watching both repositories once.
func TestComputeJSON_WatchersUnique(t *testing.T) {
	t.Parallel()
	const repos = `{"data":{"user":{"repositories":{"totalCount":2,"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[
		{"databaseId":1,"id":"R1","name":"alpha","nameWithOwner":"octocat/alpha","url":"https://github.com/octocat/alpha","isPrivate":false,"isFork":false,"stargazerCount":0,"forkCount":0,"watchers":{"totalCount":2}},
		{"databaseId":2,"id":"R2","name":"beta","nameWithOwner":"octocat/beta","url":"https://github.com/octocat/beta","isPrivate":false,"isFork":false,"stargazerCount":0,"forkCount":0,"watchers":{"totalCount":2}}
	]}}}}`
	const watchers = `{"data":{"repository":{"watchers":{"totalCount":2,"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[{"login":"ann"},{"login":"octocat"}]}}}}`
	const watching = `{"data":{"user":{"watching":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[{"nameWithOwner":"octocat/alpha"},{"nameWithOwner":"octocat/beta"}]}}}}`
	const starred = `{"data":{"user":{"starredRepositories":{"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[]}}}}`
	deps, _ := newEngineDeps(t, map[string]string{
		"User": userOctocat, "UserRepositories": repos, "RepositoryWatchers": watchers,
		"UserWatching": watching, "UserStarredNames": starred,
	})
	res, err := engine.Compute(context.Background(), engine.Request{
		Login:   "octocat",
		Format:  "json",
		Account: plugins.AccountUser,
	}, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	var out struct {
		Computed struct {
			Repositories     map[string]any  `json:"repositories"`
			UniqueWatchers   json.RawMessage `json:"uniqueWatchers"`
			UniqueStargazers json.RawMessage `json:"uniqueStargazers"`
		} `json:"computed"`
	}
	if err := json.Unmarshal(res.Output, &out); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	const want = `{"complete":{"octocat/alpha":["ann"],"octocat/beta":["ann"]},"count":1,"incomplete":{}}`
	if string(out.Computed.UniqueWatchers) != want {
		t.Errorf("computed.uniqueWatchers = %s, want %s", out.Computed.UniqueWatchers, want)
	}
	if out.Computed.Repositories["watchers"] != float64(2) {
		t.Errorf("computed.repositories.watchers = %v, want 2, the total over repositories without the user", out.Computed.Repositories["watchers"])
	}
	const wantStargazers = `{"complete":{"octocat/alpha":[],"octocat/beta":[]},"count":0,"incomplete":{}}`
	if string(out.Computed.UniqueStargazers) != wantStargazers {
		t.Errorf("computed.uniqueStargazers = %s, want %s, as neither repository has stargazers", out.Computed.UniqueStargazers, wantStargazers)
	}
}
