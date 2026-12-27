package releases_test

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/releases"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// release is one entry of a REST releases page.
type release struct {
	tag       string
	published string
	draft     bool
	assets    []int
}

// releasesPage returns the REST body listing entries, each asset
// carrying the given download count.
func releasesPage(entries ...release) string {
	items := make([]string, len(entries))
	for idx, entry := range entries {
		assets := make([]string, len(entry.assets))
		for assetIdx, downloads := range entry.assets {
			assets[assetIdx] = `{"name":"asset` + strconv.Itoa(assetIdx) + `","download_count":` + strconv.Itoa(downloads) + `}`
		}
		published := "null"
		if !entry.draft {
			published = `"` + entry.published + `"`
		}
		items[idx] = `{"tag_name":"` + entry.tag + `","draft":` + strconv.FormatBool(entry.draft) +
			`,"published_at":` + published + `,"assets":[` + strings.Join(assets, ",") + `]}`
	}
	return "[" + strings.Join(items, ",") + "]"
}

var testNow = time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)

// run runs the plugin over repos, answered by rest, at testNow.
func run(t *testing.T, rest *mocks.RESTMux, repos []plugins.Repository, inputs map[string]any) (*releases.Result, *plugins.Data) {
	t.Helper()
	data := plugins.NewData()
	data.Computed.RepositoryList = repos
	pc := mocks.NewPluginContext(
		t,
		mocks.WithNow(mocks.FixedClock(testNow)),
		mocks.WithREST(rest),
		mocks.WithData(data),
		mocks.WithInputs(inputs),
	)
	pc.Provider = dataprovidertest.FromData(data)
	out, err := releases.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result, ok := out.(*releases.Result)
	if !ok {
		t.Fatalf("Run returned %T, want *releases.Result", out)
	}
	return result, data
}

func enabled() map[string]any {
	return map[string]any{"user": "octocat", "plugin_releases": true}
}

// named returns public repositories that GitHub counts a release in.
func named(names ...string) []plugins.Repository {
	repos := make([]plugins.Repository, len(names))
	for idx, name := range names {
		repos[idx] = plugins.Repository{NameWithOwner: name, Visibility: "public", Releases: 1}
	}
	return repos
}

func TestRun_TotalsSumAssetDownloads(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/alpha/releases", http.StatusOK, releasesPage(
		release{tag: "v1.1.0-rc1", published: "2026-11-02T00:00:00Z", assets: []int{3}},
		release{tag: "v2.0.0", draft: true, assets: []int{100}},
		release{tag: "v1.0.0", published: "2026-10-01T00:00:00Z", assets: []int{10, 5}},
	))
	rest.OnBody("/repos/octocat/beta/releases", http.StatusOK, releasesPage(
		release{tag: "v0.1.0", published: "2026-09-01T00:00:00Z", assets: []int{7}},
	))
	rest.OnBody("/repos/octocat/gamma/releases", http.StatusOK, "[]")

	result, data := run(t, rest, named("octocat/alpha", "octocat/beta", "octocat/gamma"), enabled())

	if result.Skipped {
		t.Fatalf("Skipped (%s), errors %v", result.SkippedReason, data.SnapshotErrors())
	}
	if want := (releases.Totals{Downloads: 25, Releases: 3, Repositories: 2}); result.Total != want {
		t.Errorf("Total = %+v, want %+v", result.Total, want)
	}
}

func TestRun_ReadsPagesUntilAShortOne(t *testing.T) {
	t.Parallel()
	full := make([]release, 100)
	for idx := range full {
		full[idx] = release{tag: "v0." + strconv.Itoa(idx), published: "2026-01-01T00:00:00Z", assets: []int{1}}
	}
	rest := mocks.NewRESTMux(t)
	rest.OnFunc("/repos/octocat/alpha/releases", func(req *http.Request) (int, string, http.Header) {
		if got := req.URL.Query().Get("per_page"); got != "100" {
			t.Errorf("per_page = %q, want 100", got)
		}
		switch req.URL.Query().Get("page") {
		case "1":
			return http.StatusOK, releasesPage(full...), nil
		case "2":
			return http.StatusOK, releasesPage(release{tag: "v1.0", published: "2026-02-01T00:00:00Z", assets: []int{5}}), nil
		}
		return http.StatusOK, "[]", nil
	})
	rest.OnBody("/repos/octocat/beta/releases", http.StatusOK, releasesPage(
		release{tag: "v0.1.0", published: "2026-09-01T00:00:00Z", assets: []int{7}},
	))

	result, _ := run(t, rest, named("octocat/alpha", "octocat/beta"), enabled())

	if calls := rest.Calls("/repos/octocat/alpha/releases"); calls != 2 {
		t.Errorf("requests for the 101 releases = %d, want 2 pages", calls)
	}
	if calls := rest.Calls("/repos/octocat/beta/releases"); calls != 1 {
		t.Errorf("requests for the single short page = %d, want 1", calls)
	}
	if want := (releases.Totals{Downloads: 112, Releases: 102, Repositories: 2}); result.Total != want {
		t.Errorf("Total = %+v, want %+v", result.Total, want)
	}
}

func TestRun_RepositoriesRankedByDownloads(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	one := func(downloads int) string {
		return releasesPage(release{tag: "v1", published: "2026-05-01T00:00:00Z", assets: []int{downloads}})
	}
	rest.OnBody("/repos/octocat/low/releases", http.StatusOK, one(5))
	rest.OnBody("/repos/octocat/tie-b/releases", http.StatusOK, one(20))
	rest.OnBody("/repos/octocat/tie-a/releases", http.StatusOK, one(20))
	rest.OnBody("/repos/octocat/source-only/releases", http.StatusOK, releasesPage(
		release{tag: "v1", published: "2026-05-01T00:00:00Z"},
	))
	// The newest release is neither first nor last in the page.
	rest.OnBody("/repos/octocat/high/releases", http.StatusOK, releasesPage(
		release{tag: "v2", published: "2026-02-01T00:00:00Z", assets: []int{10}},
		release{tag: "v3", published: "2026-03-01T00:00:00Z", assets: []int{4, 6}},
		release{tag: "v1", published: "2026-01-01T00:00:00Z", assets: []int{30}},
	))

	result, _ := run(t, rest, named("octocat/low", "octocat/tie-b", "octocat/source-only", "octocat/high", "octocat/tie-a"), enabled())

	want := []releases.RepositoryDownloads{
		{Name: "octocat/high", Releases: 3, Downloads: 50, Latest: "v3"},
		{Name: "octocat/tie-a", Releases: 1, Downloads: 20, Latest: "v1"},
		{Name: "octocat/tie-b", Releases: 1, Downloads: 20, Latest: "v1"},
		{Name: "octocat/low", Releases: 1, Downloads: 5, Latest: "v1"},
	}
	if len(result.Repositories) != len(want) {
		t.Fatalf("Repositories = %+v, want %+v", result.Repositories, want)
	}
	for idx, row := range want {
		if result.Repositories[idx] != row {
			t.Errorf("Repositories[%d] = %+v, want %+v", idx, result.Repositories[idx], row)
		}
	}
	if result.Total.Repositories != 5 {
		t.Errorf("Total.Repositories = %d, want 5: a repository without downloads still has a release", result.Total.Repositories)
	}
}

func TestRun_MonthsCoverTheLastTwelve(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/alpha/releases", http.StatusOK, releasesPage(
		release{tag: "v6", published: "2026-12-01T08:00:00Z", assets: []int{1}},
		release{tag: "v5", published: "2026-03-10T00:00:00Z", assets: []int{5}},
		release{tag: "v4", published: "2026-01-01T00:00:00Z", assets: []int{20}},
		release{tag: "v3", published: "2025-12-31T23:59:59Z", assets: []int{10}},
		release{tag: "v2", published: "2025-06-15T00:00:00Z", assets: []int{100}},
	))
	rest.OnBody("/repos/octocat/beta/releases", http.StatusOK, releasesPage(
		release{tag: "v1", published: "2026-03-20T00:00:00Z", assets: []int{7}},
	))

	result, _ := run(t, rest, named("octocat/alpha", "octocat/beta"), enabled())

	if len(result.Months) != 12 {
		t.Fatalf("Months has %d entries, want 12: %+v", len(result.Months), result.Months)
	}
	// January to December 2026: the two releases of 2025 only raise the totals.
	downloads := []int{20, 0, 12, 0, 0, 0, 0, 0, 0, 0, 0, 1}
	totals := []int{130, 130, 142, 142, 142, 142, 142, 142, 142, 142, 142, 143}
	for idx, month := range result.Months {
		wantMonth := time.Date(2026, time.Month(idx+1), 1, 0, 0, 0, 0, time.UTC)
		if !month.Month.Equal(wantMonth) || month.Downloads != downloads[idx] || month.Total != totals[idx] {
			t.Errorf("Months[%d] = %+v, want %s downloads=%d total=%d", idx, month, wantMonth.Format("2006-01"), downloads[idx], totals[idx])
		}
	}
	if result.Total.Downloads != 143 {
		t.Errorf("Total.Downloads = %d, want 143, the last month's total", result.Total.Downloads)
	}
}

func TestRun_RepositoryWithoutReleasesMakesNoRequest(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/alpha/releases", http.StatusOK, releasesPage(
		release{tag: "v1", published: "2026-05-01T00:00:00Z", assets: []int{9}},
	))
	repos := append(
		named("octocat/alpha"),
		plugins.Repository{NameWithOwner: "octocat/empty", Visibility: "public"},
		plugins.Repository{Visibility: "private", Hidden: &plugins.HiddenRepository{ID: "4242"}},
	)

	result, data := run(t, rest, repos, enabled())

	if result.Skipped {
		t.Fatalf("Skipped (%s), errors %v", result.SkippedReason, data.SnapshotErrors())
	}
	if calls := rest.TotalCalls(); calls != 1 {
		t.Errorf("REST requests = %d, want 1, for the repository with a release", calls)
	}
	if want := (releases.Totals{Downloads: 9, Releases: 1, Repositories: 1}); result.Total != want {
		t.Errorf("Total = %+v, want %+v", result.Total, want)
	}
}

func TestRun_DisabledMakesNoRequest(t *testing.T) {
	t.Parallel()
	for name, inputs := range map[string]map[string]any{
		"default": {"user": "octocat"},
		"no":      {"user": "octocat", "plugin_releases": "no"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			rest := mocks.NewRESTMux(t)
			rest.OnBody("/repos/octocat/alpha/releases", http.StatusOK, "[]")

			result, _ := run(t, rest, named("octocat/alpha"), inputs)

			if !result.Skipped || result.SkippedReason != plugins.SkipReasonDisabled {
				t.Errorf("Skipped = %v (%q), want skipped as disabled", result.Skipped, result.SkippedReason)
			}
			if calls := rest.TotalCalls(); calls != 0 {
				t.Errorf("REST requests = %d, want none", calls)
			}
		})
	}
}

func TestRun_FailedRepositorySkipsTheSection(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/alpha/releases", http.StatusOK, releasesPage(
		release{tag: "v1", published: "2026-05-01T00:00:00Z", assets: []int{9}},
	))
	rest.OnBody("/repos/octocat/beta/releases", http.StatusInternalServerError, `{"message":"boom"}`)

	result, data := run(t, rest, named("octocat/alpha", "octocat/beta"), enabled())

	if !result.Skipped {
		t.Errorf("Result = %+v, want skipped: a total missing one repository would read as the whole", result)
	}
	if errs := data.SnapshotErrors(); len(errs) != 1 || !strings.Contains(errs[0].Error(), "releases: ") {
		t.Errorf("recorded errors = %v, want exactly one, naming the plugin", errs)
	}
	data.SetPlugin(releases.Name, result)
	markup, height, err := releases.Partial(context.Background(), &templates.PartialContext{Data: data, Inputs: enabled()})
	if err != nil || markup != "" || height != 0 {
		t.Errorf("Partial = (%q, %d, %v), want nothing drawn", markup, height, err)
	}
}

func TestRun_HiddenRepositoryReadsRESTByID(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repositories/4242/releases", http.StatusOK, releasesPage(
		release{tag: "v1", published: "2026-05-01T00:00:00Z", assets: []int{9}},
	))
	rest.OnBody("/repos/octocat/alpha/releases", http.StatusOK, releasesPage(
		release{tag: "v1", published: "2026-05-01T00:00:00Z", assets: []int{2}},
	))
	repos := append(named("octocat/alpha"), plugins.Repository{
		Visibility: "private", Releases: 1, Hidden: &plugins.HiddenRepository{ID: "4242"},
	})

	result, data := run(t, rest, repos, enabled())

	if result.Skipped {
		t.Fatalf("Skipped (%s), errors %v", result.SkippedReason, data.SnapshotErrors())
	}
	if calls := rest.Calls("/repositories/4242/releases"); calls != 1 {
		t.Errorf("requests by repository ID = %d, want 1", calls)
	}
	if want := (releases.Totals{Downloads: 11, Releases: 2, Repositories: 2}); result.Total != want {
		t.Errorf("Total = %+v, want %+v", result.Total, want)
	}
	if len(result.Repositories) != 1 || result.Repositories[0].Name != "octocat/alpha" {
		t.Errorf("Repositories = %+v, want only octocat/alpha", result.Repositories)
	}
}

func TestRun_HiddenRepositoryErrorHidesID(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repositories/4242/releases", http.StatusInternalServerError, `{"message":"boom"}`)
	repos := []plugins.Repository{{Visibility: "private", Releases: 1, Hidden: &plugins.HiddenRepository{ID: "4242"}}}

	result, data := run(t, rest, repos, enabled())

	if !result.Skipped {
		t.Errorf("Result = %+v, want skipped", result)
	}
	errs := data.SnapshotErrors()
	if len(errs) == 0 {
		t.Fatal("want a recorded error")
	}
	for _, recorded := range errs {
		if strings.Contains(recorded.Error(), "4242") {
			t.Errorf("error %q names the hidden repository's ID", recorded)
		}
	}
}

func TestRun_PrivateRepositoryRows(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode    string
		wantRow bool
	}{
		{"", false},
		{"hide", false},
		{"show", true},
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			t.Parallel()
			rest := mocks.NewRESTMux(t)
			rest.OnBody("/repos/octocat/alpha/releases", http.StatusOK, releasesPage(
				release{tag: "v1", published: "2026-05-01T00:00:00Z", assets: []int{2}},
			))
			rest.OnBody("/repos/octocat/secret/releases", http.StatusOK, releasesPage(
				release{tag: "v1", published: "2026-05-01T00:00:00Z", assets: []int{9}},
			))
			repos := append(named("octocat/alpha"), plugins.Repository{NameWithOwner: "octocat/secret", Visibility: "private", Releases: 1})
			inputs := enabled()
			if tc.mode != "" {
				inputs["repositories_private"] = tc.mode
			}

			result, _ := run(t, rest, repos, inputs)

			hasRow := false
			for _, row := range result.Repositories {
				hasRow = hasRow || row.Name == "octocat/secret"
			}
			if hasRow != tc.wantRow {
				t.Errorf("row for the private repository = %v, want %v (%+v)", hasRow, tc.wantRow, result.Repositories)
			}
			if want := (releases.Totals{Downloads: 11, Releases: 2, Repositories: 2}); result.Total != want {
				t.Errorf("Total = %+v, want %+v", result.Total, want)
			}
		})
	}
}

func TestRun_RepositoryMode(t *testing.T) {
	t.Parallel()
	rest := mocks.NewRESTMux(t)
	rest.OnBody("/repos/octocat/hello-world/releases", http.StatusOK, releasesPage(
		release{tag: "v1", published: "2026-05-01T00:00:00Z", assets: []int{4}},
	))
	data := plugins.NewData()
	data.Repo = &plugins.Repo{Owner: "octocat", Name: "hello-world"}
	data.Computed.RepositoryList = named("octocat/hello-world")
	pc := mocks.NewPluginContext(t, mocks.WithREST(rest), mocks.WithData(data), mocks.WithInputs(enabled()))
	pc.Provider = dataprovidertest.FromData(data)

	out, err := releases.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := out.(*releases.Result)
	if result.Mode != plugins.ModeRepo || result.Total.Downloads != 4 {
		t.Errorf("Mode = %q, Total = %+v, want repo mode with 4 downloads", result.Mode, result.Total)
	}
}
