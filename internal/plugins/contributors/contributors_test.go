package contributors_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/contributors"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

func run(t *testing.T, account plugins.AccountKind) *contributors.Result {
	t.Helper()
	data := plugins.NewData()
	data.Account = account
	pc := &plugins.PluginContext{Data: data, Inputs: map[string]any{"plugin_contributors": true}}
	out, err := contributors.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.(*contributors.Result)
}

// TestRun_NonRepositoryAccountSkipped — every account without a repository
// (user, organization, repository account lacking RepoRef) is Skipped with a
// non-empty reason for trace logs.
func TestRun_NonRepositoryAccountSkipped(t *testing.T) {
	t.Parallel()
	for _, account := range []plugins.AccountKind{
		plugins.AccountUser,
		plugins.AccountOrganization,
		plugins.AccountRepository,
	} {
		r := run(t, account)
		if !r.Skipped || r.SkippedReason == "" {
			t.Errorf("account %v: want Skipped with reason; got %+v", account, r)
		}
	}
}

func TestRun_RepositoryContributionsStats(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/hello-world/stats/contributors", http.StatusOK, `[
		{
			"total": 2,
			"weeks": [{"a": 10, "d": 3, "c": 1}, {"a": 5, "d": 2, "c": 1}],
			"author": {"login": "octocat", "avatar_url": "https://avatars.example/octocat.png"}
		},
		{
			"total": 5,
			"weeks": [{"a": 20, "d": 8, "c": 5}],
			"author": {"login": "hubot", "avatar_url": "https://avatars.example/hubot.png"}
		}
	]`)
	data := plugins.NewData()
	data.Account = plugins.AccountRepository
	data.SetRepo(&plugins.Repo{
		Owner:         "octocat",
		OwnerAvatar:   "https://avatars.example/owner.png",
		Name:          "hello-world",
		Contributors:  2,
		DefaultBranch: "main",
	})
	pc := mocks.NewPluginContext(
		t,
		mocks.WithREST(rest),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{
			"plugin_contributors":               true,
			"plugin_contributors_contributions": true,
			"plugin_contributors_sections":      []string{"contributors"},
			"plugin_contributors_ignored":       []string{"hubot"},
		}),
	)

	out, err := contributors.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*contributors.Result)
	if r.Skipped {
		t.Fatalf("repo result should not be skipped: %+v", r)
	}
	if !r.Contributions {
		t.Fatalf("Contributions should mirror plugin_contributors_contributions")
	}
	if r.Base != "main" || r.Head != "master" {
		t.Fatalf("unexpected base/head: %q/%q", r.Base, r.Head)
	}
	if len(r.List) != 1 {
		t.Fatalf("ignored contributor should be filtered; got %+v", r.List)
	}
	got := r.List[0]
	if got.Login != "octocat" || got.AvatarURL == "" || got.Commits != 2 || got.Additions != 15 || got.Deletions != 5 {
		t.Fatalf("unexpected contributor stats: %+v", got)
	}
}

func TestRun_RepositoryStatsFailureKeepsMinimalStub(t *testing.T) {
	// Override the 202 retry backoff so the bounded poll loop runs
	// instantly. Cannot run in parallel because SetSleepFn mutates a
	// package-level hook.
	restore := contributors.SetSleepFn(func(_ context.Context, _ time.Duration) {})
	defer restore()

	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/hello-world/stats/contributors", http.StatusAccepted, `{"message":"Accepted"}`)
	data := plugins.NewData()
	data.Account = plugins.AccountRepository
	data.SetRepo(&plugins.Repo{
		Owner:         "octocat",
		OwnerAvatar:   "https://avatars.example/owner.png",
		Name:          "hello-world",
		Contributors:  1,
		DefaultBranch: "main",
		Activity:      plugins.RepoActivity{RecentCommits: 3},
	})
	pc := mocks.NewPluginContext(
		t,
		mocks.WithREST(rest),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"plugin_contributors": true, "plugin_contributors_contributions": true}),
	)

	out, err := contributors.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*contributors.Result)
	if len(r.List) != 1 || r.List[0].Login != "octocat" || r.List[0].Commits != 3 {
		t.Fatalf("minimal stub should remain available on stats warm-up; got %+v", r.List)
	}
	// 202 Accepted should flag the result so the partial knows to
	// render "stats pending" instead of misleading ++0 --0.
	if !r.StatsPending {
		t.Fatalf("StatsPending should be true when /stats/contributors returns 202; got %+v", r)
	}
	// The bounded poll must have re-requested the endpoint before giving up.
	if got := rest.Calls("/repos/octocat/hello-world/stats/contributors"); got != contributors.StatsPendingMaxAttempts {
		t.Fatalf("expected %d attempts on persistent 202; got %d", contributors.StatsPendingMaxAttempts, got)
	}
}

func TestRun_RepositoryStatsPendingFallsBackToContributorList(t *testing.T) {
	restore := contributors.SetSleepFn(func(_ context.Context, _ time.Duration) {})
	defer restore()

	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/hello-world/stats/contributors", http.StatusAccepted, `{"message":"Accepted"}`)
	rest.OnBody("/repos/octocat/hello-world/contributors", http.StatusOK, `[
		{"login":"alice","avatar_url":"https://avatars.example/alice.png","contributions":8},
		{"login":"bob","avatar_url":"https://avatars.example/bob.png","contributions":3}
	]`)
	data := plugins.NewData()
	data.Account = plugins.AccountRepository
	data.SetRepo(&plugins.Repo{
		Owner:         "octocat",
		OwnerAvatar:   "https://avatars.example/owner.png",
		Name:          "hello-world",
		Contributors:  2,
		DefaultBranch: "main",
		Activity:      plugins.RepoActivity{RecentCommits: 1},
	})
	pc := mocks.NewPluginContext(
		t,
		mocks.WithREST(rest),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"plugin_contributors": true, "plugin_contributors_contributions": true}),
	)

	out, err := contributors.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*contributors.Result)
	if !r.StatsPending {
		t.Fatalf("StatsPending should remain true for stats 202; got %+v", r)
	}
	if got := rest.Calls("/repos/octocat/hello-world/contributors"); got != 1 {
		t.Fatalf("contributors fallback calls = %d, want 1", got)
	}
	if len(r.List) != 2 || r.List[0].Login != "alice" || r.List[0].Commits != 8 {
		t.Fatalf("fallback contributor list not used/sorted: %+v", r.List)
	}
}

// TestRun_RepositoryStatsRetriesPendingThenSucceeds pins #471: GitHub
// returns 202 Accepted (empty body) while it warms the
// /stats/contributors cache. We must poll, not give up immediately, so a
// cold cache still yields the real per-contributor commits/additions/
// deletions instead of the "stats pending" placeholder.
func TestRun_RepositoryStatsRetriesPendingThenSucceeds(t *testing.T) {
	restore := contributors.SetSleepFn(func(_ context.Context, _ time.Duration) {})
	defer restore()

	rest := mocks.NewRESTMux(t)
	path := "/repos/octocat/hello-world/stats/contributors"
	calls := 0
	rest.OnFunc(path, func(_ *http.Request) (int, string, http.Header) {
		calls++
		if calls < 3 {
			// First two requests: GitHub is still computing the cache.
			return http.StatusAccepted, `{"message":"Accepted"}`, nil
		}
		return http.StatusOK, `[
			{
				"total": 7,
				"weeks": [{"a": 30, "d": 11, "c": 4}, {"a": 5, "d": 2, "c": 3}],
				"author": {"login": "octocat", "avatar_url": "https://avatars.example/octocat.png"}
			}
		]`, nil
	})
	data := plugins.NewData()
	data.Account = plugins.AccountRepository
	data.SetRepo(&plugins.Repo{
		Owner:         "octocat",
		OwnerAvatar:   "https://avatars.example/owner.png",
		Name:          "hello-world",
		Contributors:  1,
		DefaultBranch: "main",
	})
	pc := mocks.NewPluginContext(
		t,
		mocks.WithREST(rest),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{"plugin_contributors": true, "plugin_contributors_contributions": true}),
	)

	out, err := contributors.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*contributors.Result)
	if r.StatsPending {
		t.Fatalf("StatsPending must clear once 202 resolves to 200; got %+v", r)
	}
	if calls != 3 {
		t.Fatalf("expected 3 attempts (2x202 + 1x200); got %d", calls)
	}
	if len(r.List) != 1 {
		t.Fatalf("expected one contributor after retry; got %+v", r.List)
	}
	got := r.List[0]
	if got.Login != "octocat" || got.Commits != 7 || got.Additions != 35 || got.Deletions != 13 {
		t.Fatalf("unexpected contributor stats after retry: %+v", got)
	}
}

// TestRun_RepositoryStatsFailureFallsBackToContributorList mirrors the
// 202-path fallback but for the 500 path: when /stats/contributors fails
// (statsStatusFailed), Run must fall back to /repos/{owner}/{repo}/
// contributors, populate Result.List (sorted, ignored-filtered) and leave
// StatsPending false (a hard failure is not a warm-up).
func TestRun_RepositoryStatsFailureFallsBackToContributorList(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/hello-world/stats/contributors", http.StatusInternalServerError, `{"message":"oops"}`)
	rest.OnBody("/repos/octocat/hello-world/contributors", http.StatusOK, `[
		{"login":"alice","avatar_url":"https://avatars.example/alice.png","contributions":8},
		{"login":"hubot","avatar_url":"https://avatars.example/hubot.png","contributions":12},
		{"login":"bob","avatar_url":"https://avatars.example/bob.png","contributions":3}
	]`)
	data := plugins.NewData()
	data.Account = plugins.AccountRepository
	data.SetRepo(&plugins.Repo{
		Owner:         "octocat",
		OwnerAvatar:   "https://avatars.example/owner.png",
		Name:          "hello-world",
		Contributors:  3,
		DefaultBranch: "main",
		Activity:      plugins.RepoActivity{RecentCommits: 1},
	})
	pc := mocks.NewPluginContext(
		t,
		mocks.WithREST(rest),
		mocks.WithData(data),
		mocks.WithInputs(map[string]any{
			"plugin_contributors":               true,
			"plugin_contributors_contributions": true,
			"plugin_contributors_ignored":       []string{"hubot"},
		}),
	)

	out, err := contributors.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*contributors.Result)
	if r.StatsPending {
		t.Fatalf("a hard 500 failure must not flag StatsPending; got %+v", r)
	}
	if got := rest.Calls("/repos/octocat/hello-world/contributors"); got != 1 {
		t.Fatalf("contributors fallback calls = %d, want 1", got)
	}
	// ignored "hubot" filtered out; remaining sorted by commits desc.
	if len(r.List) != 2 || r.List[0].Login != "alice" || r.List[0].Commits != 8 || r.List[1].Login != "bob" {
		t.Fatalf("fallback contributor list not used/filtered/sorted: %+v", r.List)
	}
	if r.Skipped {
		t.Fatalf("/stats/contributors failure must not skip the whole result; got %+v", r)
	}
	// The degradation is recorded once so operators can observe it.
	errs := pc.Data.SnapshotErrors()
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "stats fetch failed") {
		t.Fatalf("SnapshotErrors = %v, want one entry mentioning stats fetch failed", errs)
	}
}

// TestRun_ContributorFallbackFollowsPagination pins the #743 fix: the
// /repos/{owner}/{repo}/contributors fallback must follow the RFC5988
// Link rel="next" header so contributors beyond the first page are not
// silently dropped.
func TestRun_ContributorFallbackFollowsPagination(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/hello-world/stats/contributors", http.StatusInternalServerError, `{"message":"oops"}`)
	rest.OnFunc("/repos/octocat/hello-world/contributors", func(req *http.Request) (int, string, http.Header) {
		if req.URL.Query().Get("page") == "2" {
			return http.StatusOK, `[{"login":"bob","avatar_url":"b","contributions":3}]`, nil
		}
		h := http.Header{"Link": []string{
			`<https://api.github.com/repos/octocat/hello-world/contributors?per_page=100&anon=true&page=2>; rel="next"`,
		}}
		return http.StatusOK, `[{"login":"alice","avatar_url":"a","contributions":8}]`, h
	})
	data := plugins.NewData()
	data.Account = plugins.AccountRepository
	data.SetRepo(&plugins.Repo{Owner: "octocat", Name: "hello-world", Contributors: 2, DefaultBranch: "main"})
	pc := mocks.NewPluginContext(t, mocks.WithREST(rest), mocks.WithData(data), mocks.WithInputs(map[string]any{"plugin_contributors": true}))

	out, err := contributors.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*contributors.Result)
	if got := rest.Calls("/repos/octocat/hello-world/contributors"); got != 2 {
		t.Fatalf("contributors calls = %d, want 2 (page 1 + page 2)", got)
	}
	if len(r.List) != 2 || r.List[0].Login != "alice" || r.List[1].Login != "bob" {
		t.Fatalf("second-page contributor not merged: %+v", r.List)
	}
	// Natural exhaustion (no next Link) is not a degraded state: no
	// page-cap truncation error may be recorded.
	for _, e := range pc.Data.SnapshotErrors() {
		if strings.Contains(e.Error(), "page cap reached") {
			t.Errorf("no page-cap error expected for a fully-walked list; got %q", e.Error())
		}
	}
}

// TestRun_ContributorFallbackCapsPages pins the #743 defensive cap: a
// misbehaving endpoint that always advertises a next page must not spin
// forever — the loop stops at contributorsMaxPages requests.
func TestRun_ContributorFallbackCapsPages(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/hello-world/stats/contributors", http.StatusInternalServerError, `{"message":"oops"}`)
	rest.OnFunc("/repos/octocat/hello-world/contributors", func(_ *http.Request) (int, string, http.Header) {
		h := http.Header{"Link": []string{
			`<https://api.github.com/repos/octocat/hello-world/contributors?per_page=100&anon=true&page=999>; rel="next"`,
		}}
		return http.StatusOK, `[{"login":"alice","avatar_url":"a","contributions":1}]`, h
	})
	data := plugins.NewData()
	data.Account = plugins.AccountRepository
	data.SetRepo(&plugins.Repo{Owner: "octocat", Name: "hello-world", Contributors: 1, DefaultBranch: "main"})
	pc := mocks.NewPluginContext(t, mocks.WithREST(rest), mocks.WithData(data), mocks.WithInputs(map[string]any{"plugin_contributors": true}))

	if _, err := contributors.Plugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if got := rest.Calls("/repos/octocat/hello-world/contributors"); got != contributors.ContributorsMaxPages {
		t.Fatalf("contributors calls = %d, want %d (page cap)", got, contributors.ContributorsMaxPages)
	}
	// The cap-hit truncation must not be silent: an aggregated
	// AppendError surfaces the degraded state (traffic/activity
	// precedent). The stats-failed fallback records its own entry, so
	// scan for the page-cap message rather than pinning the count.
	found := false
	for _, e := range pc.Data.SnapshotErrors() {
		if strings.Contains(e.Error(), "page cap reached") {
			found = true
		}
	}
	if !found {
		t.Errorf("SnapshotErrors should mention the page cap; got %v", pc.Data.SnapshotErrors())
	}
}

func TestPartial_ContributionsDisplayMode(t *testing.T) {
	t.Parallel()
	d := plugins.NewData()
	d.SetPlugin(contributors.Name, &contributors.Result{
		Contributions: true,
		List: []contributors.Contributor{{
			Login:     "octocat",
			AvatarURL: "https://avatars.example/octocat.png",
			Commits:   2,
			Additions: 15,
			Deletions: 5,
		}},
		Sections: []string{"contributors"},
	})
	got, _, err := contributors.Partial(context.Background(), &templates.PartialContext{Data: d})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	// #409 Phase B3: chips render as native SVG — a <g data-login> group,
	// the login as a <text>, and the commit count on a <g
	// class="contributions"> badge with an inline commits octicon. Adds/
	// dels stay in a <g class="label-right"> badge as a Go-specific
	// extension while contributors_contributions is unadopted upstream.
	for _, want := range []string{
		`<g data-login="octocat"`,
		`class="contributions"`,
		`>2</text>`,
		"++15 --5",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in %q", want, got)
		}
	}
	if strings.Contains(got, "octocat2") {
		t.Fatalf("login must not fuse with commit count; got %q", got)
	}
}

func TestPartial_StatsPendingOmitsDiffSpan(t *testing.T) {
	t.Parallel()
	d := plugins.NewData()
	d.SetPlugin(contributors.Name, &contributors.Result{
		Contributions: true,
		StatsPending:  true,
		List: []contributors.Contributor{{
			Login:   "octocat",
			Commits: 3,
		}},
		Sections: []string{"contributors"},
	})
	got, _, err := contributors.Partial(context.Background(), &templates.PartialContext{Data: d})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	// When /stats/contributors stays 202 (StatsPending), the add/del
	// diff span is omitted entirely. The earlier "stats pending" chip
	// was a misleading placeholder, not data the viewer can act on (#471).
	if strings.Contains(got, "stats pending") {
		t.Fatalf("StatsPending must not emit a 'stats pending' chip; got %q", got)
	}
	// Neither the false "++0 --0" nor any add/del diff span may appear.
	if strings.Contains(got, "++") {
		t.Fatalf("StatsPending must omit the add/del diff span; got %q", got)
	}
	// The commit count still carries the contribution signal via the
	// <g class="contributions"> badge.
	if !strings.Contains(got, `class="contributions"`) || !strings.Contains(got, `>3</text>`) {
		t.Fatalf("commit count from minimal stub should still render; got %q", got)
	}
}

func TestPartial_DefaultDisplayHidesContributionNumbers(t *testing.T) {
	t.Parallel()
	d := plugins.NewData()
	d.SetPlugin(contributors.Name, &contributors.Result{
		Contributions: false,
		List: []contributors.Contributor{{
			Login:     "octocat",
			Commits:   2,
			Additions: 15,
			Deletions: 5,
		}},
		Sections: []string{"contributors"},
	})
	got, _, err := contributors.Partial(context.Background(), &templates.PartialContext{Data: d})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	for _, notWant := range []string{"2 commits", "++15 --5", `class="contributions"`} {
		if strings.Contains(got, notWant) {
			t.Fatalf("did not expect %q in %q", notWant, got)
		}
	}
	if strings.Contains(got, `class="label-right"`) {
		t.Fatalf("default display should hide numeric chips; got %q", got)
	}
	if !strings.Contains(got, "octocat") {
		t.Fatalf("default display should keep contributor row: %q", got)
	}
}

// TestRun_PluginDisabled_Skipped covers the gate-off path: without a
// truthy `plugin_contributors` input, Run must Skip before issuing any
// REST call in repository mode, and must not log the user-mode WARN.
func TestRun_PluginDisabled_Skipped(t *testing.T) {
	t.Parallel()
	t.Run("repository mode issues no REST call", func(t *testing.T) {
		t.Parallel()
		rest := mocks.NewRESTMux(t)
		data := plugins.NewData()
		data.Account = plugins.AccountRepository
		data.SetRepo(&plugins.Repo{Owner: "octocat", Name: "hello-world", Contributors: 2, DefaultBranch: "main"})
		pc := mocks.NewPluginContext(t, mocks.WithREST(rest), mocks.WithData(data))

		out, err := contributors.Plugin.Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		r := out.(*contributors.Result)
		if !r.Skipped || r.SkippedReason != "plugin disabled" {
			t.Errorf("Skipped = %v, SkippedReason = %q; want true, %q", r.Skipped, r.SkippedReason, "plugin disabled")
		}
		if n := rest.TotalCalls(); n != 0 {
			t.Errorf("REST calls = %d, want 0", n)
		}
	})
	t.Run("user mode logs no mode warning", func(t *testing.T) {
		t.Parallel()
		var logs bytes.Buffer
		data := plugins.NewData()
		data.Account = plugins.AccountUser
		pc := &plugins.PluginContext{
			Data:   data,
			Inputs: map[string]any{},
			Logger: slog.New(slog.NewTextHandler(&logs, nil)),
		}

		out, err := contributors.Plugin.Run(context.Background(), pc)
		if err != nil {
			t.Fatalf("Run: %v", err)
		}
		r := out.(*contributors.Result)
		if !r.Skipped || r.SkippedReason != "plugin disabled" {
			t.Errorf("Skipped = %v, SkippedReason = %q; want true, %q", r.Skipped, r.SkippedReason, "plugin disabled")
		}
		if logs.Len() != 0 {
			t.Errorf("unexpected log output: %s", logs.String())
		}
	})
}

// TestRun_InheritsUsersIgnored asserts plugin_contributors_ignored is
// extended by the global users_ignored, whose default ignores the usual
// bots until users_ignored is set.
func TestRun_InheritsUsersIgnored(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name   string
		inputs map[string]any
		want   string
	}{
		{"default users_ignored", map[string]any{}, "octocat,hubot"},
		{"explicit users_ignored", map[string]any{"users_ignored": "HUBOT"}, "octocat,dependabot[bot]"},
		{"both lists", map[string]any{"users_ignored": "hubot", "plugin_contributors_ignored": "octocat"}, "dependabot[bot]"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rest := mocks.NewRESTMux(t)
			rest.OnBody("/repos/octocat/hello-world/stats/contributors", http.StatusOK, `[
				{"total": 3, "weeks": [{"a": 1, "d": 0, "c": 3}], "author": {"login": "octocat"}},
				{"total": 2, "weeks": [{"a": 1, "d": 0, "c": 2}], "author": {"login": "hubot"}},
				{"total": 1, "weeks": [{"a": 1, "d": 0, "c": 1}], "author": {"login": "dependabot[bot]"}}
			]`)
			data := plugins.NewData()
			data.Account = plugins.AccountRepository
			data.SetRepo(&plugins.Repo{Owner: "octocat", Name: "hello-world", Contributors: 3, DefaultBranch: "main"})
			inputs := map[string]any{"plugin_contributors": true}
			for k, v := range tc.inputs {
				inputs[k] = v
			}
			pc := mocks.NewPluginContext(t, mocks.WithREST(rest), mocks.WithData(data), mocks.WithInputs(inputs))
			out, err := contributors.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run: %v", err)
			}
			list := out.(*contributors.Result).List
			logins := make([]string, 0, len(list))
			for _, c := range list {
				logins = append(logins, c.Login)
			}
			if got := strings.Join(logins, ","); got != tc.want {
				t.Errorf("contributors = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestSections_Default(t *testing.T) {
	t.Parallel()
	got := contributors.Sections(map[string]any{})
	if want := []string{"contributors"}; !slices.Equal(got, want) {
		t.Errorf("Sections = %v; want %v", got, want)
	}
}
