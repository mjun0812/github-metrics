package action

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/mjun0812/github-metrics/internal/engine"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"

	_ "github.com/mjun0812/github-metrics/internal/plugins/activity"
)

func TestRun_GitHubAPIRequestLog_Combined(t *testing.T) {
	server, calls := serveRequestLogGitHub(t, false)
	opts := requestLogRunOptions(t, server)
	opts.Env = append(opts.Env, "INPUT_COMBINED=yes", "INPUT_OUTPUT_ACTION=commit")
	engine.SetVersionForTest(t, "1.0.0")

	logs := captureRequestLogs(t)
	if err := runWith(t.Context(), opts); err != nil {
		t.Fatalf("runWith: %v", err)
	}

	for _, request := range []string{
		"GET /", "GET /rate_limit", "GET /repos/mjun0812/github-metrics/releases/latest",
		"GET /avatar.png", "GET /repos/octocat/metrics/contents/github-metrics.svg",
		"PUT /repos/octocat/metrics/contents/github-metrics.svg",
	} {
		if got := calls(request); got != 1 {
			t.Errorf("%s: got %d calls, want 1", request, got)
		}
	}
	assertGitHubAPIRequestLog(t, logs, 1, 2)
}

func TestRun_GitHubAPIRequestLog_PerPlugin(t *testing.T) {
	server, _ := serveRequestLogGitHub(t, false)
	opts := requestLogRunOptions(t, server)
	opts.Env = append(opts.Env, "INPUT_OUTPUT_ACTION=none", "INPUT_OUTPUT_DIR="+opts.OutputDir)

	logs := captureRequestLogs(t)
	if err := runWith(t.Context(), opts); err != nil {
		t.Fatalf("runWith: %v", err)
	}
	for _, filename := range []string{"activity.svg", "header.svg"} {
		if _, err := os.Stat(filepath.Join(opts.OutputDir, filename)); err != nil {
			t.Errorf("expected output %s: %v", filename, err)
		}
	}
	assertGitHubAPIRequestLog(t, logs, 1, 3)
}

func TestRun_GitHubAPIRequestLog_RetriesAndFailure(t *testing.T) {
	server, _ := serveRequestLogGitHub(t, true)
	opts := requestLogRunOptions(t, server)
	opts.Env = append(opts.Env, "INPUT_COMBINED=yes", "INPUT_OUTPUT_ACTION=none",
		"INPUT_PLUGINS_ERRORS_FATAL=yes", "INPUT_RETRIES=1", "INPUT_RETRIES_DELAY=0")

	logs := captureRequestLogs(t)
	var retryable *xerrors.RetryableError
	if err := runWith(t.Context(), opts); !errors.As(err, &retryable) {
		t.Fatalf("expected generation failure, got %v", err)
	}
	// Both generation attempts send one failing REST request and three GraphQL
	// requests: the failed User request, its HTTP retry, and Organization.
	assertGitHubAPIRequestLog(t, logs, 2, 6)
}

func TestRun_GitHubAPIRequestLog_Zero(t *testing.T) {
	t.Setenv("GITHUB_OUTPUT", "")
	logs := captureRequestLogs(t)
	err := runWith(t.Context(), runOptions{
		Env:       []string{"INPUT_USER=octocat", "INPUT_USE_MOCKED_DATA=yes", "INPUT_COMBINED=yes", "INPUT_DRYRUN=yes"},
		Stderr:    io.Discard,
		OutputDir: t.TempDir(),
		BuildDeps: func(context.Context, *Invocation) (engine.Deps, error) { return engine.MockedDeps(), nil },
	})
	if err != nil {
		t.Fatalf("runWith: %v", err)
	}
	assertGitHubAPIRequestLog(t, logs, 0, 0)
}

func requestLogRunOptions(t *testing.T, server *httptest.Server) runOptions {
	t.Helper()
	t.Setenv("GITHUB_OUTPUT", "")
	return runOptions{
		Env: []string{
			"INPUT_USER=octocat", "INPUT_TOKEN=ghp_mock_pat_valid", "GITHUB_REPOSITORY=octocat/metrics",
			"INPUT_PLUGIN_ACTIVITY=yes", "INPUT_PLUGIN_HEADER=yes",
			"INPUT_GITHUB_API_REST=" + server.URL, "INPUT_GITHUB_API_GRAPHQL=" + server.URL,
		},
		Stderr:    io.Discard,
		OutputDir: t.TempDir(),
		BuildDeps: defaultBuildDeps,
	}
}

func serveRequestLogGitHub(t *testing.T, failGeneration bool) (*httptest.Server, func(string) int) {
	t.Helper()
	var mutex sync.Mutex
	calls := map[string]int{}
	userQueries := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		mutex.Lock()
		defer mutex.Unlock()
		calls[request.Method+" "+request.URL.Path]++
		w.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/":
			w.Header().Set("X-OAuth-Scopes", "repo")
			_, _ = io.WriteString(w, "{}")
		case "/rate_limit":
			_, _ = io.WriteString(w, newFakeREST().rateBody)
		case "/repos/mjun0812/github-metrics/releases/latest":
			_, _ = io.WriteString(w, `{"tag_name":"v2.0.0"}`)
		case "/repos/octocat/metrics/contents/github-metrics.svg":
			if request.Method == http.MethodPut {
				w.WriteHeader(http.StatusCreated)
				_, _ = io.WriteString(w, `{"content":{"sha":"deadbeef"}}`)
				return
			}
			http.NotFound(w, request)
		case "/orgs/octocat/events":
			if failGeneration {
				http.Error(w, "events unavailable", http.StatusServiceUnavailable)
				return
			}
			_, _ = io.WriteString(w, "[]")
		case "/graphql":
			var query struct {
				OperationName string `json:"operationName"`
			}
			if err := json.NewDecoder(request.Body).Decode(&query); err != nil {
				t.Errorf("decode GraphQL request: %v", err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			switch query.OperationName {
			case "User":
				userQueries++
				if failGeneration && userQueries%2 == 1 {
					w.Header().Set("Retry-After", "0")
					http.Error(w, "profile temporarily unavailable", http.StatusServiceUnavailable)
					return
				}
				_, _ = io.WriteString(w, `{"data":{"user":null}}`)
			case "Organization":
				_, _ = fmt.Fprintf(w, `{"data":{"organization":{"login":"octocat","avatarUrl":"http://%s/avatar.png"}}}`, request.Host)
			case "OrganizationRepositories":
				_, _ = io.WriteString(w, `{"data":{"organization":{"repositories":{"nodes":[],"pageInfo":{"hasNextPage":false}}}}}`)
			default:
				t.Errorf("unexpected GraphQL query: %s", query.OperationName)
				w.WriteHeader(http.StatusBadRequest)
			}
		case "/avatar.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = io.WriteString(w, "avatar")
		default:
			t.Errorf("unexpected request: %s %s", request.Method, request.URL)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(server.Close)
	return server, func(request string) int {
		mutex.Lock()
		defer mutex.Unlock()
		return calls[request]
	}
}

func captureRequestLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var logs bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })
	return &logs
}

func assertGitHubAPIRequestLog(t *testing.T, logs *bytes.Buffer, rest, graphql int) {
	t.Helper()
	matches := 0
	for line := range strings.SplitSeq(strings.TrimSpace(logs.String()), "\n") {
		if line == "" {
			continue
		}
		var record struct {
			Message string `json:"msg"`
			Level   string `json:"level"`
			Total   *int   `json:"total"`
			REST    *int   `json:"rest"`
			GraphQL *int   `json:"graphql"`
		}
		if err := json.Unmarshal([]byte(line), &record); err != nil {
			t.Fatalf("decode log record %q: %v", line, err)
		}
		if record.Message != "GitHub API requests" {
			continue
		}
		matches++
		if record.Level != "INFO" || record.Total == nil || *record.Total != rest+graphql ||
			record.REST == nil || *record.REST != rest || record.GraphQL == nil || *record.GraphQL != graphql {
			t.Errorf("want INFO with total=%d rest=%d graphql=%d, got %s", rest+graphql, rest, graphql, line)
		}
	}
	if matches != 1 {
		t.Errorf("got %d GitHub API requests records, want 1\n%s", matches, logs)
	}
}
