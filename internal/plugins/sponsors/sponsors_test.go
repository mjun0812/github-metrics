package sponsors_test

import (
	"context"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/sponsors"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

func newREST(t *testing.T, scopes string) *githubapi.REST {
	t.Helper()
	mux := githubapi.NewMockTransport()
	h := http.Header{}
	if scopes != "" {
		h.Set("X-OAuth-Scopes", scopes)
	}
	mux.Set("GET", "/", githubapi.MockResponse{Status: http.StatusOK, Header: h, Body: []byte(`{}`)})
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

// noSponsorsGraphQL answers the sponsors query with no viewer.
func noSponsorsGraphQL(t *testing.T) *githubapi.GraphQL {
	t.Helper()
	mux := mocks.NewGraphQLMux(t)
	mux.OnBody("ViewerSponsors", http.StatusOK, `{"data":{"viewer":null}}`)
	return mocks.NewGraphQL(t, mux)
}

func run(t *testing.T, scopes string) *sponsors.Result {
	t.Helper()
	data := plugins.NewData()
	pc := &plugins.PluginContext{
		Data:     data,
		Provider: dataprovidertest.FromData(data),
		Inputs:   map[string]any{"plugin_sponsors": true},
		REST:     newREST(t, scopes),
		GraphQL:  noSponsorsGraphQL(t),
		Now:      time.Now,
	}
	out, err := sponsors.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.(*sponsors.Result)
}

func TestRun_DefaultsWithoutUserScopes(t *testing.T) {
	t.Parallel()
	result := run(t, "repo")
	if result.Skipped {
		t.Fatalf("unexpected skip with repo scope: %s", result.SkippedReason)
	}
	if !slices.Equal(result.Sections, []string{"goal", "list", "about"}) {
		t.Errorf("unexpected default sections: %v", result.Sections)
	}
	if result.Size != 24 || result.Title != "Sponsor Me!" {
		t.Errorf("unexpected default size and title: %d, %q", result.Size, result.Title)
	}
}

// TestRun_SizeReadsStringInput pins the #661 fix: Action mode delivers
// plugin_sponsors_size as a string (INPUT_* env), which the previous
// bare v.(int) assertion silently ignored (size stayed at 24).
func TestRun_SizeReadsStringInput(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	pc := &plugins.PluginContext{
		Data:     data,
		Provider: dataprovidertest.FromData(data),
		Inputs:   map[string]any{"plugin_sponsors": true, "plugin_sponsors_size": "48"},
		REST:     newREST(t, "read:user, read:org"),
		GraphQL:  noSponsorsGraphQL(t),
		Now:      time.Now,
	}
	out, err := sponsors.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := out.(*sponsors.Result)
	if r.Size != 48 {
		t.Errorf("Size = %d, want 48 (string input honored)", r.Size)
	}
}

// TestRun_RepoMode_Skipped verifies the mode gate (RequireUserMode):
// in repository mode the per-user sponsors section has nothing to render, so
// it Skips. This is the mode gate, NOT an OAuth scope gate.
func TestRun_RepoMode_Skipped(t *testing.T) {
	t.Parallel()
	data := plugins.NewData()
	data.SetRepo(&plugins.Repo{Owner: "mjun0812", Name: "github-metrics"})
	pc := &plugins.PluginContext{Data: data, Provider: dataprovidertest.FromData(data), Inputs: map[string]any{"plugin_sponsors": true}, Now: time.Now}
	out, _ := sponsors.Plugin.Run(context.Background(), pc)
	r := out.(*sponsors.Result)
	if !r.Skipped {
		t.Errorf("repository mode should Skip the user-mode sponsors section; got %+v", r)
	}
}

func TestRun_PluginDisabled_Skipped(t *testing.T) {
	t.Parallel()
	result := mocks.RunDisabledPlugin(t, sponsors.Plugin).(*sponsors.Result)
	if !result.Skipped || result.SkippedReason != "plugin disabled" {
		t.Errorf("Skipped = %v, reason = %q, want plugin disabled", result.Skipped, result.SkippedReason)
	}
}
