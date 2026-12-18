package action

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/render"

	// Side-effect imports register additional plugins for per-plugin tests.
	_ "github.com/mjun0812/github-metrics/internal/plugins/header"
	_ "github.com/mjun0812/github-metrics/internal/plugins/stars"
)

// TestRunCLIWith_PerPlugin_DefaultMode verifies that per-plugin mode
// writes one SVG per enabled plugin to the output directory.
func TestRunCLIWith_PerPlugin_DefaultMode(t *testing.T) {
	outDir := t.TempDir()

	rest := newFakeREST()
	// CLIFlags with no --filename and no --combined → per-plugin mode.
	// We enable header and stars plugins.
	cf := &CLIFlags{
		User:      "octocat",
		Template:  "classic",
		Output:    "svg",
		Filename:  "", // not set → per-plugin mode
		OutputDir: outDir,
		Plugins: map[string]string{
			"plugin_header": "true",
			"plugin_stars":  "true",
		},
	}

	err := runCLIWith(context.Background(), cf, runOptions{
		Env:       []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
		Stdout:    io.Discard,
		OutputDir: outDir,
		BuildDeps: buildTestDeps(t, rest),
	})
	if err != nil {
		t.Fatalf("runCLIWith per-plugin: %v", err)
	}

	// Expect <outDir>/header.svg and <outDir>/stars.svg
	for _, slug := range []string{"header", "stars"} {
		path := filepath.Join(outDir, slug+".svg")
		if _, err := os.Stat(path); err != nil {
			t.Errorf("expected per-plugin file %s; err=%v", path, err)
		}
	}
}

// TestRunCLIWith_FilenameImpliesCombined is the REGRESSION test for #616.
// When --filename foo.svg is explicitly set, the result must be a single
// combined SVG at <outDir>/foo.svg, NOT per-plugin fan-out.
func TestRunCLIWith_FilenameImpliesCombined(t *testing.T) {
	outDir := t.TempDir()

	rest := newFakeREST()
	cf := &CLIFlags{
		User:     "octocat",
		Template: "classic",
		Output:   "svg",
		Filename: "foo.svg", // explicit filename → combined mode
		Plugins:  map[string]string{},
	}

	err := runCLIWith(context.Background(), cf, runOptions{
		Env:       []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
		Stdout:    io.Discard,
		OutputDir: outDir,
		BuildDeps: buildTestDeps(t, rest),
	})
	if err != nil {
		t.Fatalf("runCLIWith filename regression: %v", err)
	}

	// Single REGULAR FILE at outDir/foo.svg — not a directory.
	// The #616 regression mode wrote per-plugin children into outDir/foo.svg/,
	// so os.Stat alone is insufficient (it succeeds on directories too).
	path := filepath.Join(outDir, "foo.svg")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("expected combined file at %s; err=%v", path, err)
	}
	if !info.Mode().IsRegular() {
		t.Fatalf("expected %s to be a regular file (regression #616: per-plugin fan-out treated foo.svg as a directory); mode=%s",
			path, info.Mode())
	}
	if info.Size() == 0 {
		t.Errorf("expected non-empty combined SVG at %s; size=0", path)
	}

	// outDir must contain exactly foo.svg — no per-plugin siblings, no
	// "foo.svg" directory entry.
	entries, rerr := os.ReadDir(outDir)
	if rerr != nil {
		t.Fatalf("read outDir: %v", rerr)
	}
	if len(entries) != 1 || entries[0].Name() != "foo.svg" || entries[0].IsDir() {
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			suffix := ""
			if e.IsDir() {
				suffix = "/"
			}
			names = append(names, e.Name()+suffix)
		}
		t.Errorf("outDir must contain only the file foo.svg; got %v", names)
	}
}

// TestRunCLIWith_PerPlugin_DryrunWritesNothing verifies that dryrun in
// per-plugin mode renders without writing any SVG into the output directory.
func TestRunCLIWith_PerPlugin_DryrunWritesNothing(t *testing.T) {
	outDir := filepath.Join(t.TempDir(), "renders")

	cf := &CLIFlags{
		User:     "octocat",
		Template: "classic",
		Output:   "svg",
		Dryrun:   true,
		Plugins: map[string]string{
			"plugin_header": "true",
			"plugin_stars":  "true",
		},
	}

	err := runCLIWith(context.Background(), cf, runOptions{
		Env:       []string{"GITHUB_TOKEN=ghp_mock_pat_valid"},
		Stdout:    io.Discard,
		OutputDir: outDir,
		BuildDeps: buildTestDeps(t, newFakeREST()),
	})
	if err != nil {
		t.Fatalf("runCLIWith per-plugin dryrun: %v", err)
	}

	if _, err := os.Stat(outDir); !os.IsNotExist(err) {
		t.Errorf("dryrun created output dir %s; stat err=%v", outDir, err)
	}
}

// buildDepsWithGraphQL returns mocked engine.Deps whose GraphQL client
// uses the given transport.
func buildDepsWithGraphQL(gql http.RoundTripper) func(context.Context, *Invocation) (engine.Deps, error) {
	return func(_ context.Context, inv *Invocation) (engine.Deps, error) {
		restClient, rerr := githubapi.NewREST(inv.Token, "http://mock.localhost",
			httpx.Options{Transport: newFakeREST(), DisableRetries: true})
		if rerr != nil {
			return engine.Deps{Now: time.Now}, rerr
		}
		gqlClient, gerr := githubapi.NewGraphQL(inv.Token, "http://mock.localhost/graphql",
			httpx.Options{Transport: gql, DisableRetries: true})
		if gerr != nil {
			return engine.Deps{Now: time.Now}, gerr
		}
		return engine.Deps{REST: restClient, GraphQL: gqlClient, HTTPClient: httpx.NewOffline(), Render: render.NewFakeRenderer(), Now: time.Now}, nil
	}
}

// failingStarsGraphQL serves the fakeGraphQL fixtures but fails the
// starred-repositories query, so the stars plugin returns an error.
type failingStarsGraphQL struct{ fakeGraphQL }

func (f *failingStarsGraphQL) RoundTrip(req *http.Request) (*http.Response, error) {
	reqBody, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if strings.Contains(string(reqBody), "UserStarredRepositories") {
		return mkRespAction(req, http.StatusInternalServerError, nil, `{"message":"boom"}`), nil
	}
	req.Body = io.NopCloser(bytes.NewReader(reqBody))
	return f.fakeGraphQL.RoundTrip(req)
}

// TestRunCLIWith_PerPlugin_DryrunKeepsFailureWarnings verifies that a
// dry run still logs per-plugin render failures while writing no files.
func TestRunCLIWith_PerPlugin_DryrunKeepsFailureWarnings(t *testing.T) {
	// Disabled t.Parallel: swaps the process-wide slog default.
	var logBuf bytes.Buffer
	oldDefault := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(oldDefault) })

	outDir := filepath.Join(t.TempDir(), "renders")
	cf := &CLIFlags{
		User:     "octocat",
		Template: "classic",
		Output:   "svg",
		Dryrun:   true,
		Plugins:  map[string]string{"plugin_stars": "true"},
	}

	err := runCLIWith(context.Background(), cf, runOptions{
		Env:       []string{"GITHUB_TOKEN=ghp_mock_pat_valid"},
		Stdout:    io.Discard,
		OutputDir: outDir,
		BuildDeps: buildDepsWithGraphQL(&failingStarsGraphQL{}),
	})
	if err != nil {
		t.Fatalf("runCLIWith per-plugin dryrun: %v", err)
	}

	if !strings.Contains(logBuf.String(), "per-plugin render failed") || !strings.Contains(logBuf.String(), "plugin=stars") {
		t.Errorf("expected per-plugin failure warning for stars; logs=%s", logBuf.String())
	}
	if _, err := os.Stat(outDir); !os.IsNotExist(err) {
		t.Errorf("dryrun created output dir %s; stat err=%v", outDir, err)
	}
}

// failingCalendarGraphQL serves the fakeGraphQL fixtures but fails the
// contribution calendar query. The header plugin records that failure
// with Data.AppendError and still renders, so it reaches the run as a
// non-fatal plugin error rather than a failed plugin.
type failingCalendarGraphQL struct{ fakeGraphQL }

func (f *failingCalendarGraphQL) RoundTrip(req *http.Request) (*http.Response, error) {
	reqBody, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if strings.Contains(string(reqBody), `"operationName":"UserIsocalendar"`) {
		return mkRespAction(req, http.StatusInternalServerError, nil, `{"message":"boom"}`), nil
	}
	req.Body = io.NopCloser(bytes.NewReader(reqBody))
	return f.fakeGraphQL.RoundTrip(req)
}

// TestRunCLIWith_PerPlugin_PluginErrors verifies that per-plugin mode
// handles the errors plugins record like combined mode: each one is
// logged as a warning while every plugin file is still written, and
// plugins_errors_fatal turns them into a failed run.
func TestRunCLIWith_PerPlugin_PluginErrors(t *testing.T) {
	cases := []struct {
		name      string
		gql       http.RoundTripper
		fatal     string
		wantErr   bool
		wantWarn  bool
		wantFiles []string
	}{
		{name: "no errors", gql: &fakeGraphQL{}, fatal: "no", wantFiles: []string{"header.svg", "stars.svg"}},
		{name: "errors not fatal", gql: &failingCalendarGraphQL{}, fatal: "no", wantWarn: true, wantFiles: []string{"header.svg", "stars.svg"}},
		{name: "errors fatal", gql: &failingCalendarGraphQL{}, fatal: "yes", wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Disabled t.Parallel: swaps the process-wide slog default.
			var logBuf bytes.Buffer
			oldDefault := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
			t.Cleanup(func() { slog.SetDefault(oldDefault) })

			outDir := t.TempDir()
			cf := &CLIFlags{
				User:      "octocat",
				Template:  "classic",
				Output:    "svg",
				OutputDir: outDir,
				Plugins: map[string]string{
					"plugin_header":        "true",
					"plugin_stars":         "true",
					"plugins_errors_fatal": tc.fatal,
				},
			}

			err := runCLIWith(context.Background(), cf, runOptions{
				Env:       []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
				Stdout:    io.Discard,
				OutputDir: outDir,
				BuildDeps: buildDepsWithGraphQL(tc.gql),
			})
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "dataprovider: calendar") {
					t.Fatalf("want the calendar fetch error, got %v", err)
				}
			} else if err != nil {
				t.Fatalf("runCLIWith per-plugin: %v", err)
			}

			logs := logBuf.String()
			gotWarn := strings.Contains(logs, "plugin error (render continued)")
			if gotWarn != tc.wantWarn {
				t.Errorf("plugin error warning logged = %v, want %v; logs=%s", gotWarn, tc.wantWarn, logs)
			}
			if tc.wantWarn && !strings.Contains(logs, "header: ") {
				t.Errorf("warning does not carry the header error; logs=%s", logs)
			}

			entries, rerr := os.ReadDir(outDir)
			if rerr != nil {
				t.Fatalf("read outDir: %v", rerr)
			}
			got := make([]string, 0, len(entries))
			for _, e := range entries {
				got = append(got, e.Name())
			}
			if strings.Join(got, ",") != strings.Join(tc.wantFiles, ",") {
				t.Errorf("files in outDir = %v, want %v", got, tc.wantFiles)
			}
		})
	}
}

// flakyStarsGraphQL serves the fakeGraphQL fixtures but fails the first
// failures starred-repositories queries, so the stars plugin returns a
// retryable error until the run has been attempted failures+1 times.
type flakyStarsGraphQL struct {
	fakeGraphQL
	failures     int32
	starsQueries atomic.Int32
}

func (f *flakyStarsGraphQL) RoundTrip(req *http.Request) (*http.Response, error) {
	reqBody, _ := io.ReadAll(req.Body)
	_ = req.Body.Close()
	if strings.Contains(string(reqBody), "UserStarredRepositories") && f.starsQueries.Add(1) <= f.failures {
		return mkRespAction(req, http.StatusInternalServerError, nil, `{"message":"boom"}`), nil
	}
	req.Body = io.NopCloser(bytes.NewReader(reqBody))
	return f.fakeGraphQL.RoundTrip(req)
}

// TestRunCLIWith_PerPlugin_RetriesFatalPluginErrors verifies that
// per-plugin mode retries the data collection under the retries input
// like combined mode does, and only for a plugin error that
// plugins_errors_fatal made fatal.
func TestRunCLIWith_PerPlugin_RetriesFatalPluginErrors(t *testing.T) {
	cases := []struct {
		name        string
		fatal       string
		failures    int32
		wantErr     bool
		wantQueries int32
		wantFiles   []string
		wantWarn    bool
	}{
		{name: "fatal error recovers on retry", fatal: "yes", failures: 1, wantQueries: 2, wantFiles: []string{"header.svg", "stars.svg"}},
		{name: "fatal error exhausts retries", fatal: "yes", failures: 100, wantErr: true, wantQueries: 3},
		{name: "non-fatal error is not retried", fatal: "no", failures: 100, wantQueries: 1, wantFiles: []string{"header.svg"}, wantWarn: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Disabled t.Parallel: swaps the process-wide slog default.
			var logBuf bytes.Buffer
			oldDefault := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
			t.Cleanup(func() { slog.SetDefault(oldDefault) })

			gql := &flakyStarsGraphQL{failures: tc.failures}
			outDir := t.TempDir()
			cf := &CLIFlags{
				User:      "octocat",
				Template:  "classic",
				Output:    "svg",
				OutputDir: outDir,
				Plugins: map[string]string{
					"plugin_header":        "true",
					"plugin_stars":         "true",
					"plugins_errors_fatal": tc.fatal,
					"retries":              "2",
					"retries_delay":        "0",
				},
			}

			err := runCLIWith(context.Background(), cf, runOptions{
				Env:       []string{"GITHUB_TOKEN=ghp_mock_pat_valid", "INPUT_OUTPUT_ACTION=none"},
				Stdout:    io.Discard,
				OutputDir: outDir,
				BuildDeps: buildDepsWithGraphQL(gql),
			})
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), "stars:") {
					t.Fatalf("want the stars error, got %v", err)
				}
			} else if err != nil {
				t.Fatalf("runCLIWith per-plugin: %v", err)
			}

			if got := gql.starsQueries.Load(); got != tc.wantQueries {
				t.Errorf("starred-repositories queries = %d, want %d", got, tc.wantQueries)
			}
			if gotWarn := strings.Contains(logBuf.String(), "plugin error (render continued)"); gotWarn != tc.wantWarn {
				t.Errorf("plugin error warning logged = %v, want %v; logs=%s", gotWarn, tc.wantWarn, logBuf.String())
			}

			entries, rerr := os.ReadDir(outDir)
			if rerr != nil {
				t.Fatalf("read outDir: %v", rerr)
			}
			got := make([]string, 0, len(entries))
			for _, e := range entries {
				got = append(got, e.Name())
			}
			if strings.Join(got, ",") != strings.Join(tc.wantFiles, ",") {
				t.Errorf("files in outDir = %v, want %v", got, tc.wantFiles)
			}
		})
	}
}
