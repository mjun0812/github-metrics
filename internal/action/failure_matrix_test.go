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
	"sync"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/render"
)

// failureMatrixREST returns deterministic GitHub API failures keyed
// per scenario. Each scenario reproduces a case where the committer
// fails: the Run pipeline MUST return the error so the workflow fails,
// as upstream.
type failureMatrixREST struct {
	mu   sync.Mutex
	name string
}

func (f *failureMatrixREST) RoundTrip(req *http.Request) (*http.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	path := req.URL.Path
	method := req.Method

	h := http.Header{"Content-Type": []string{"application/json"}}
	rateBody := `{"resources":{"core":{"remaining":5000,"limit":5000,"reset":0},"graphql":{"remaining":5000,"limit":5000,"reset":0},"search":{"remaining":30,"limit":30,"reset":0}}}`

	// Always-OK plumbing endpoints (token scopes + rate limit).
	switch path {
	case "", "/":
		h.Set("X-OAuth-Scopes", "repo")
		return mkRespFailure(req, http.StatusOK, h, "{}"), nil
	case "/rate_limit":
		return mkRespFailure(req, http.StatusOK, h, rateBody), nil
	}

	// Scenario-specific failure injection.
	switch f.name {
	case "commit_API_403_branch_protection":
		if method == http.MethodPut && strings.Contains(path, "/contents/") {
			return mkRespFailure(req, http.StatusForbidden, h,
				`{"message":"protected branch hook declined"}`), nil
		}
	case "pr_creation_422_conflict":
		if method == http.MethodPost && strings.HasSuffix(path, "/pulls") {
			return mkRespFailure(req, http.StatusUnprocessableEntity, h,
				`{"message":"Validation Failed"}`), nil
		}
	case "merge_409_conflict":
		if strings.HasSuffix(path, "/merge") {
			return mkRespFailure(req, http.StatusConflict, h,
				`{"message":"Pull Request is not mergeable"}`), nil
		}
	}

	// Permissive defaults so other steps proceed and reach the failure.
	switch {
	case strings.HasSuffix(path, "/repos/o/r"):
		return mkRespFailure(req, http.StatusOK, h, `{"default_branch":"main"}`), nil
	case method == http.MethodGet && strings.Contains(path, "/git/ref/heads/"):
		return mkRespFailure(req, http.StatusNotFound, h, `{"message":"Not Found"}`), nil
	case method == http.MethodGet && strings.Contains(path, "/git/refs/heads/"):
		branch := strings.TrimPrefix(path, "/repos/o/r/git/refs/heads/")
		if branch == "main" {
			return mkRespFailure(req, http.StatusOK, h, `{"object":{"sha":"tipsha"}}`), nil
		}
		return mkRespFailure(req, http.StatusNotFound, h, `{}`), nil
	case method == http.MethodPost && strings.HasSuffix(path, "/git/refs"):
		return mkRespFailure(req, http.StatusCreated, h, `{"ref":"refs/heads/x","object":{"sha":"x"}}`), nil
	case method == http.MethodGet && strings.Contains(path, "/contents/"):
		return mkRespFailure(req, http.StatusNotFound, h, `{}`), nil
	case method == http.MethodPut && strings.Contains(path, "/contents/"):
		return mkRespFailure(req, http.StatusCreated, h, `{"content":{"sha":"abc"}}`), nil
	case method == http.MethodPost && strings.HasSuffix(path, "/pulls"):
		return mkRespFailure(req, http.StatusCreated, h, `{"number":42,"html_url":"https://github.com/o/r/pull/42"}`), nil
	}
	return mkRespFailure(req, http.StatusOK, h, "{}"), nil
}

func mkRespFailure(req *http.Request, status int, h http.Header, body string) *http.Response {
	return &http.Response{
		StatusCode: status,
		Status:     http.StatusText(status),
		Header:     h,
		Body:       io.NopCloser(strings.NewReader(body)),
		Request:    req,
	}
}

// TestAction_OutputAction_FailureWarning_Matrix covers 3 deterministic
// committer failures: each MUST fail the run (Run returns the error, so
// the wrapping main exits non-zero), as upstream.
func TestAction_OutputAction_FailureWarning_Matrix(t *testing.T) {
	cases := []struct {
		name         string
		action       string
		wantWarnHint string
		wantURL      bool // the pull request exists, so metrics_url names it
	}{
		{"commit_API_403_branch_protection", "commit", "putContents", false},
		{"pr_creation_422_conflict", "pull-request", "create PR", false},
		{"merge_409_conflict", "pull-request-merge", "merge PR", true},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			// Capture slog output to assert the Warn line.
			var logBuf bytes.Buffer
			oldDefault := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))
			t.Cleanup(func() { slog.SetDefault(oldDefault) })

			outputFile := filepath.Join(t.TempDir(), "github_output")
			t.Setenv("GITHUB_OUTPUT", outputFile)
			restTransport := &failureMatrixREST{name: tc.name}
			err := runWith(context.Background(), runOptions{
				Env: []string{
					"GITHUB_REPOSITORY=o/r",
					"GITHUB_ACTOR=octocat",
					"GITHUB_RUN_ID=12345",
					"INPUT_USER=octocat",
					"INPUT_TOKEN=ghp_mock_pat_valid",
					"INPUT_DRYRUN=no",
					"INPUT_OUTPUT_ACTION=" + tc.action,
					// Combined mode: the committer only runs in
					// single-file mode; per-plugin mode skips commits.
					"INPUT_COMBINED=yes",
				},
				Stderr:    io.Discard,
				OutputDir: t.TempDir(),
				BuildDeps: buildFailureMatrixDeps(t, restTransport),
			})
			if err == nil || !strings.Contains(err.Error(), tc.wantWarnHint) {
				t.Fatalf("Run err = %v, want the committer failure (%q)", err, tc.wantWarnHint)
			}
			outputs, _ := os.ReadFile(outputFile)
			if got := strings.Contains(string(outputs), "metrics_url=https://github.com/o/r/pull/42"); got != tc.wantURL {
				t.Errorf("metrics_url of pull request 42 written = %v, want %v; outputs:\n%s", got, tc.wantURL, outputs)
			}
		})
	}
}

func buildFailureMatrixDeps(t *testing.T, transport http.RoundTripper) func(context.Context, *Invocation) (engine.Deps, error) {
	t.Helper()
	return func(_ context.Context, inv *Invocation) (engine.Deps, error) {
		restClient, err := githubapi.NewREST(inv.Token, "http://mock.localhost",
			httpx.Options{Transport: transport, DisableRetries: true})
		if err != nil {
			return engine.Deps{Now: time.Now}, err
		}
		gqlClient, err := githubapi.NewGraphQL(inv.Token, "http://mock.localhost/graphql",
			httpx.Options{Transport: &fakeGraphQL{}, DisableRetries: true})
		if err != nil {
			return engine.Deps{Now: time.Now}, err
		}
		return engine.Deps{
			REST:       restClient,
			GraphQL:    gqlClient,
			HTTPClient: httpx.NewOffline(),
			Render:     render.NewFakeRenderer(),
			Now:        time.Now,
		}, nil
	}
}
