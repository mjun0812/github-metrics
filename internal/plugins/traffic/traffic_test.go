package traffic_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/traffic"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

func newREST(t *testing.T, mux *githubapi.MockTransport) *githubapi.REST {
	t.Helper()
	rest, err := githubapi.NewREST(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost",
		httpx.Options{Transport: mux, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	return rest
}

func scopeMux(scopes string) *githubapi.MockTransport {
	mux := githubapi.NewMockTransport()
	h := http.Header{}
	if scopes != "" {
		h.Set("X-OAuth-Scopes", scopes)
	}
	mux.Set("GET", "/", githubapi.MockResponse{Status: http.StatusOK, Header: h, Body: []byte(`{}`)})
	return mux
}

func TestRun_NoRepoScope_Skipped(t *testing.T) {
	t.Parallel()
	mux := scopeMux("read:user")
	data := plugins.NewData()
	pc := &plugins.PluginContext{
		Data:     data,
		Provider: dataprovidertest.FromData(data),
		Inputs:   map[string]any{"plugin_traffic": true},
		REST:     newREST(t, mux),
		Now:      time.Now,
	}
	out, _ := traffic.Plugin.Run(context.Background(), pc)
	r := out.(*traffic.Result)
	if !r.Skipped {
		t.Errorf("expected Skipped without repo scope")
	}
	if !r.HideEmpty {
		t.Errorf("HideEmpty should default to true even on the skipped path; got false")
	}
}

// TestRun_HideEmpty_ExplicitFalse verifies `plugin_traffic_hide_empty:
// "no"` and `false` both turn off the filter (so legacy callers can
// re-enable the pre-#412 behaviour).
func TestRun_HideEmpty_ExplicitFalse(t *testing.T) {
	t.Parallel()
	for _, v := range []any{"no", false} {
		mux := scopeMux("repo")
		data := plugins.NewData()
		pc := &plugins.PluginContext{
			Data:     data,
			Provider: dataprovidertest.FromData(data),
			Inputs:   map[string]any{"plugin_traffic": true, "plugin_traffic_hide_empty": v},
			REST:     newREST(t, mux),
			Now:      time.Now,
		}
		out, _ := traffic.Plugin.Run(context.Background(), pc)
		r := out.(*traffic.Result)
		if r.HideEmpty {
			t.Errorf("HideEmpty for input %v (%T) = true, want false", v, v)
		}
	}
}

// TestRun_RepositoriesErrorIsRecorded checks a failed repository list
// skips the plugin and is recorded as retryable, instead of reading as
// no views.
func TestRun_RepositoriesErrorIsRecorded(t *testing.T) {
	t.Parallel()
	sentinel := errors.New("resource limit")
	provider := dataprovidertest.NewCountingMock()
	provider.RepositoriesFn = func(context.Context) ([]plugins.Repository, error) { return nil, sentinel }
	pc := &plugins.PluginContext{
		Data: plugins.NewData(), Provider: provider, Inputs: map[string]any{"plugin_traffic": true},
		REST: newREST(t, scopeMux("repo")), Now: time.Now,
	}
	out, err := traffic.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if r := out.(*traffic.Result); !r.Skipped {
		t.Errorf("Result = %+v, want it skipped", r)
	}
	errs := pc.Data.SnapshotErrors()
	var retryable *xerrors.RetryableError
	if len(errs) != 1 || !errors.Is(errs[0], sentinel) || !errors.As(errs[0], &retryable) || !strings.Contains(errs[0].Error(), "traffic: ") {
		t.Errorf("SnapshotErrors = %v, want one retryable entry wrapping sentinel and naming the plugin", errs)
	}
}

func TestRun_WithRepoScope_AggregatesViews(t *testing.T) {
	t.Parallel()
	mux := scopeMux("repo")
	mux.SetJSON("GET", "/repos/octocat/alpha/traffic/views", `{"count":100,"uniques":40}`)
	mux.SetJSON("GET", "/repos/octocat/beta/traffic/views", `{"count":50,"uniques":20}`)

	data := plugins.NewData()
	data.Computed.RepositoryList = []plugins.Repository{
		{NameWithOwner: "octocat/alpha"},
		{NameWithOwner: "octocat/beta"},
	}
	pc := &plugins.PluginContext{Data: data, Provider: dataprovidertest.FromData(data), Inputs: map[string]any{"plugin_traffic": true}, REST: newREST(t, mux), Now: time.Now}
	out, _ := traffic.Plugin.Run(context.Background(), pc)
	r := out.(*traffic.Result)
	if r.Skipped {
		t.Fatalf("unexpected Skipped: %+v", r)
	}
	if r.Total.Count != 150 || r.Total.Uniques != 60 {
		t.Errorf("Total = %+v, want {Count:150,Uniques:60}", r.Total)
	}
	if len(r.Views) != 2 {
		t.Errorf("Views len = %d, want 2", len(r.Views))
	}
	if errs := pc.Data.SnapshotErrors(); len(errs) != 0 {
		t.Errorf("SnapshotErrors len = %d, want 0; errors: %v", len(errs), errs)
	}
}

// TestRun_DisplayLimit_KeepsJSONComplete checks
// plugin_traffic_display_limit leaves the JSON payload as it is without
// the input: every repository, and no field for the limit.
func TestRun_DisplayLimit_KeepsJSONComplete(t *testing.T) {
	t.Parallel()
	mux := scopeMux("repo")
	mux.SetJSON("GET", "/repos/octocat/alpha/traffic/views", `{"count":100,"uniques":40}`)
	mux.SetJSON("GET", "/repos/octocat/beta/traffic/views", `{"count":50,"uniques":20}`)

	data := plugins.NewData()
	data.Computed.RepositoryList = []plugins.Repository{
		{NameWithOwner: "octocat/alpha"},
		{NameWithOwner: "octocat/beta"},
	}
	pc := &plugins.PluginContext{Data: data, Provider: dataprovidertest.FromData(data), Inputs: map[string]any{
		"plugin_traffic":               true,
		"plugin_traffic_display_limit": 1,
	}, REST: newREST(t, mux), Now: time.Now}
	out, err := traffic.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	got, err := json.Marshal(out)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	want := `{"views":{"octocat/alpha":{"count":100,"uniques":40},"octocat/beta":{"count":50,"uniques":20}},` +
		`"total":{"count":150,"uniques":60},"hide_empty":true}`
	if string(got) != want {
		t.Errorf("JSON = %s\nwant   %s", got, want)
	}
}

// TestRun_SkippedRepositories asserts plugin_traffic_skipped and the
// global repositories_skipped drop repositories before their views are
// fetched, without changing the shared repository list.
func TestRun_SkippedRepositories(t *testing.T) {
	t.Parallel()
	mux := scopeMux("repo")
	mux.SetJSON("GET", "/repos/octocat/alpha/traffic/views", `{"count":100,"uniques":40}`)
	mux.SetJSON("GET", "/repos/octocat/beta/traffic/views", `{"count":50,"uniques":20}`)
	mux.SetJSON("GET", "/repos/octocat/gamma/traffic/views", `{"count":7,"uniques":3}`)

	data := plugins.NewData()
	data.Computed.RepositoryList = []plugins.Repository{
		{NameWithOwner: "octocat/alpha"},
		{NameWithOwner: "octocat/Beta"},
		{NameWithOwner: "octocat/gamma"},
	}
	pc := &plugins.PluginContext{Data: data, Provider: dataprovidertest.FromData(data), Inputs: map[string]any{
		"plugin_traffic":         true,
		"plugin_traffic_skipped": "beta",
		"repositories_skipped":   "octocat/gamma",
	}, REST: newREST(t, mux), Now: time.Now}
	out, err := traffic.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*traffic.Result)
	if r.Total.Count != 100 || len(r.Views) != 1 {
		t.Errorf("Total = %+v, Views = %v; want octocat/alpha only", r.Total, r.Views)
	}
	for _, c := range mux.Calls() {
		if c.Path != "/repos/octocat/alpha/traffic/views" && strings.HasSuffix(c.Path, "/traffic/views") {
			t.Errorf("fetched views for skipped repository: %s", c.Path)
		}
	}
	if n := len(data.Computed.RepositoryList); n != 3 || data.Computed.RepositoryList[2].NameWithOwner != "octocat/gamma" {
		t.Errorf("shared RepositoryList changed: %+v", data.Computed.RepositoryList)
	}
}

func TestRun_NoRepositories_EmptyButNotSkipped(t *testing.T) {
	t.Parallel()
	mux := scopeMux("repo")
	data := plugins.NewData()
	pc := &plugins.PluginContext{
		Data: data, Provider: dataprovidertest.FromData(data), Inputs: map[string]any{"plugin_traffic": true}, REST: newREST(t, mux),
		Now: time.Now,
	}
	out, _ := traffic.Plugin.Run(context.Background(), pc)
	r := out.(*traffic.Result)
	if r.Skipped {
		t.Errorf("empty RepositoryList should yield empty (non-Skipped) result")
	}
	if r.Total.Count != 0 {
		t.Errorf("Total.Count = %d, want 0", r.Total.Count)
	}
}

// newRESTNoRetry builds a REST client with retries disabled so that
// rate-limit Retry-After headers do not block the test for tens of
// seconds.
func newRESTNoRetry(t *testing.T, mux *githubapi.MockTransport) *githubapi.REST {
	t.Helper()
	rest, err := githubapi.NewREST(
		config.NewToken("MOCKED_TOKEN"),
		"http://mock.localhost",
		httpx.Options{Transport: mux, DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	return rest
}

// TestRun_DropClassification verifies that a repo whose views cannot be
// fetched is dropped without skipping the card, and that exactly one
// aggregated error names the matching bucket (rate limited / forbidden /
// failed). DisableRetries keeps rate-limit Retry-After headers from
// blocking the test; the httpx error handler then surfaces the 403 as a
// *httpx.RateLimitedError.
func TestRun_DropClassification(t *testing.T) {
	t.Parallel()
	rlHeader := http.Header{}
	rlHeader.Set("Retry-After", "1")
	rlHeader.Set("Content-Type", "application/json")
	cases := []struct {
		name      string
		alpha     githubapi.MockResponse
		want      string
		wantCount string
		notWant   string
	}{
		{"rate limited", githubapi.MockResponse{Status: http.StatusForbidden, Header: rlHeader, Body: []byte(`{"message":"rate limited"}`)}, "rate limit", "1/2", "forbidden"},
		{"plain forbidden", githubapi.MockResponse{Status: http.StatusForbidden, Body: []byte(`{"message":"forbidden"}`)}, "forbidden", "1/2", "rate limit"},
		{"server error", githubapi.MockResponse{Status: http.StatusInternalServerError, Body: []byte(`{"message":"internal server error"}`)}, "(failed)", "1/2", "forbidden"},
		{"decode failure", githubapi.MockResponse{Status: http.StatusOK, Body: []byte(`not-json`)}, "(failed)", "1/2", "forbidden"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			mux := scopeMux("repo")
			mux.Set("GET", "/repos/octocat/alpha/traffic/views", tc.alpha)
			mux.SetJSON("GET", "/repos/octocat/beta/traffic/views", `{"count":50,"uniques":20}`)
			data := plugins.NewData()
			data.Computed.RepositoryList = []plugins.Repository{
				{NameWithOwner: "octocat/alpha"},
				{NameWithOwner: "octocat/beta"},
			}
			pc := &plugins.PluginContext{Data: data, Provider: dataprovidertest.FromData(data), Inputs: map[string]any{"plugin_traffic": true}, REST: newRESTNoRetry(t, mux), Now: time.Now}
			out, err := traffic.Plugin.Run(context.Background(), pc)
			if err != nil {
				t.Fatalf("Run returned error: %v", err)
			}
			r := out.(*traffic.Result)
			if r.Skipped {
				t.Fatalf("result should not be Skipped")
			}
			if _, ok := r.Views["octocat/beta"]; !ok {
				t.Errorf("octocat/beta should still be present in Views")
			}
			if _, ok := r.Views["octocat/alpha"]; ok {
				t.Errorf("octocat/alpha should be dropped from Views")
			}
			errs := data.SnapshotErrors()
			if len(errs) != 1 {
				t.Fatalf("SnapshotErrors len = %d, want 1; errors: %v", len(errs), errs)
			}
			msg := errs[0].Error()
			if !strings.Contains(msg, tc.want) || !strings.Contains(msg, tc.wantCount) {
				t.Errorf("error should contain %q and %q; got %q", tc.want, tc.wantCount, msg)
			}
			if strings.Contains(msg, tc.notWant) {
				t.Errorf("error must not contain %q; got %q", tc.notWant, msg)
			}
		})
	}
}

func TestRun_PluginDisabled_Skipped(t *testing.T) {
	t.Parallel()
	result := mocks.RunDisabledPlugin(t, traffic.Plugin).(*traffic.Result)
	if !result.Skipped || result.SkippedReason != "plugin disabled" {
		t.Errorf("Skipped = %v, reason = %q, want plugin disabled", result.Skipped, result.SkippedReason)
	}
}

// TestRun_PrivateRepositoryViews asserts a private repository's views
// count toward Total either way but get their own Views row only when
// repositories_private is show.
func TestRun_PrivateRepositoryViews(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		mode    string
		wantRow bool
	}{
		{"", false},
		{"show", true},
	} {
		t.Run("mode="+tc.mode, func(t *testing.T) {
			t.Parallel()
			mux := scopeMux("repo")
			mux.SetJSON("GET", "/repos/octocat/alpha/traffic/views", `{"count":100,"uniques":40}`)
			mux.SetJSON("GET", "/repos/octocat/secret/traffic/views", `{"count":50,"uniques":20}`)
			data := plugins.NewData()
			data.Computed.RepositoryList = []plugins.Repository{
				{NameWithOwner: "octocat/alpha", Visibility: "public"},
				{NameWithOwner: "octocat/secret", Visibility: "private"},
			}
			inputs := map[string]any{"plugin_traffic": true}
			if tc.mode != "" {
				inputs["repositories_private"] = tc.mode
			}
			out, _ := traffic.Plugin.Run(context.Background(), &plugins.PluginContext{Data: data, Provider: dataprovidertest.FromData(data), Inputs: inputs, REST: newREST(t, mux), Now: time.Now})
			r := out.(*traffic.Result)
			if _, ok := r.Views["octocat/secret"]; ok != tc.wantRow {
				t.Errorf("Views has octocat/secret = %v, want %v (Views = %v)", ok, tc.wantRow, r.Views)
			}
			if _, ok := r.Views["octocat/alpha"]; !ok {
				t.Errorf("Views = %v, want the public octocat/alpha row", r.Views)
			}
			if want := (traffic.TrafficView{Count: 150, Uniques: 60}); r.Total != want {
				t.Errorf("Total = %+v, want %+v", r.Total, want)
			}
		})
	}
}
