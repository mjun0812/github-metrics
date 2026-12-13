package integration_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// startGitHubMock returns an httptest.Server that answers the minimal
// REST + GraphQL surface the unified action.Run pipeline hits during
// a dryrun:
//
//	GET /                 → token scopes (X-OAuth-Scopes: repo)
//	GET /rate_limit       → 5000 remaining
//	POST /graphql         → canned User / UserRepositories payloads
//
// Anything else returns 200 + `{}` so unexpected plugin calls don't
// fail the test loudly — the test is about CLI plumbing, not plugin
// fidelity (those are covered in plugin-specific suites).
func startGitHubMock(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/rate_limit", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"resources":{"core":{"remaining":5000,"limit":5000,"reset":0},"graphql":{"remaining":5000,"limit":5000,"reset":0},"search":{"remaining":30,"limit":30,"reset":0}}}`)
	})
	mux.HandleFunc("/graphql", func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = r.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case bytes.Contains(body, []byte(`"operationName":"User"`)):
			_, _ = io.WriteString(w, `{"data":{"user":{"databaseId":1,"id":"u","login":"octocat","name":"The Octocat","avatarUrl":"https://x","createdAt":"2008-01-14T04:33:35Z"}}}`)
		case bytes.Contains(body, []byte(`"operationName":"UserRepositories"`)):
			_, _ = io.WriteString(w, `{"data":{"user":{"repositories":{"totalCount":0,"pageInfo":{"hasNextPage":false,"endCursor":null},"nodes":[]}}}}`)
		default:
			_, _ = io.WriteString(w, `{"data":{}}`)
		}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-OAuth-Scopes", "repo")
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// TestCLI_FilenameWritesSingleCombinedSVG locks the pre-#606 CLI
// compatibility contract: an explicit --filename foo.svg writes exactly
// that combined SVG file and must not fan out into per-plugin files.
func TestCLI_FilenameWritesSingleCombinedSVG(t *testing.T) {
	t.Parallel()
	srv := startGitHubMock(t)

	dir := t.TempDir()
	outfile := filepath.Join(dir, "metrics.svg")
	cfg := filepath.Join(dir, "inputs.yaml")
	body := fmt.Sprintf(`user: octocat
template: classic
output: svg
filename: %s
output_action: none
use_mocked_data: true
github_api_rest: %s
github_api_graphql: %s/graphql
`, outfile, srv.URL, srv.URL)
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatalf("write yaml: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(
		ctx, actionBin, //nolint:gosec // actionBin is an absolute path from TestMain
		"--config", cfg,
	)
	cmd.Env = append(stripGitHubActionsEnv(os.Environ()), "GITHUB_TOKEN=ghp_mock_pat_valid")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("metrics-cli run: %v\nstderr=%s", err, stderr.String())
	}

	raw, err := os.ReadFile(outfile)
	if err != nil {
		t.Fatalf("read output file: %v", err)
	}
	out := string(raw)
	if !strings.Contains(out, "<svg") || !strings.Contains(out, "</svg>") {
		t.Fatalf("output file is not an SVG: %q", trunc(out, 400))
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("ReadDir: %v", err)
	}
	var files []string
	for _, entry := range entries {
		if !entry.IsDir() {
			files = append(files, entry.Name())
		}
	}
	if len(files) != 2 || files[0] != "inputs.yaml" || files[1] != "metrics.svg" {
		t.Fatalf("--filename should write only metrics.svg beside inputs.yaml; got files=%v", files)
	}
}

func TestCLI_ConfigYAML_Equivalence(t *testing.T) {
	t.Parallel()
	srv := startGitHubMock(t)

	// Each pair contains a YAML fragment (must not duplicate baseline
	// keys) + an equivalent extra flag set. The two MUST produce the
	// same SVG body (mocked deps → deterministic).
	pairs := []struct {
		name      string
		yamlExtra string
		flagArgs  []string
	}{
		{
			name:      "baseline_noop",
			yamlExtra: "",
			flagArgs:  nil,
		},
		{
			name:      "plugin_languages_false",
			yamlExtra: "plugins:\n  languages: false\n",
			flagArgs:  []string{"--plugin", "plugin_languages=false"},
		},
	}

	for _, tc := range pairs {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fromYAML := stripVolatile(runCLIWithYAML(t, srv.URL, tc.yamlExtra))
			fromFlags := stripVolatile(runCLIWithFlags(t, srv.URL, tc.flagArgs))
			if !strings.Contains(fromYAML, "<svg") || !strings.Contains(fromYAML, "</svg>") {
				t.Fatalf("incomplete SVG on stdout: %q", trunc(fromYAML, 400))
			}
			if fromYAML != fromFlags {
				t.Errorf("equivalence broken (yaml vs flags): len yaml=%d, flags=%d", len(fromYAML), len(fromFlags))
			}
		})
	}
}

// volatileLastUpdated matches the classic footer's "Last updated
// <timestamp> ... with mjun0812/github-metrics@<ver>" span. The timestamp is
// captured from the wall clock at render time (classic.go uses
// time.Now()), so two back-to-back subprocesses can straddle a
// one-second boundary and diverge on that byte range alone.
var volatileLastUpdated = regexp.MustCompile(`Last updated [^<]+`)

// stripVolatile masks the footer timestamp so the YAML-vs-flags
// equivalence assertion compares only config-derived bytes. The
// timestamp is config-independent, so masking it preserves the
// equivalence check while removing the sole nondeterministic field —
// mirroring the golden/content suites' svg_normalize helper.
func stripVolatile(svg string) string {
	return volatileLastUpdated.ReplaceAllString(svg, "Last updated __MASKED__")
}

func runCLIWithYAML(t *testing.T, apiBase, yamlExtra string) string {
	t.Helper()
	dir := t.TempDir()
	cfg := filepath.Join(dir, "inputs.yaml")
	body := fmt.Sprintf(`user: octocat
template: classic
output: svg
filename: '-'
dryrun: true
use_mocked_data: true
github_api_rest: %s
github_api_graphql: %s/graphql
%s`, apiBase, apiBase, yamlExtra)
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatalf("write yaml: %v", err)
	}
	return execCLI(t, "--config", cfg)
}

func runCLIWithFlags(t *testing.T, apiBase string, extra []string) string {
	t.Helper()
	args := make([]string, 0, 17+len(extra))
	args = append(
		args,
		"--user", "octocat",
		"--template", "classic",
		"--output", "svg",
		"--filename", "-",
		"--dryrun",
		"--plugin", "use_mocked_data=true",
		"--plugin", "github_api_rest="+apiBase,
		"--plugin", "github_api_graphql="+apiBase+"/graphql",
	)
	args = append(args, extra...)
	return execCLI(t, args...)
}

func execCLI(t *testing.T, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, actionBin, args...) //nolint:gosec // actionBin from TestMain
	cmd.Env = append(stripGitHubActionsEnv(os.Environ()), "GITHUB_TOKEN=ghp_mock_pat_valid")
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("metrics-cli: %v\nstderr=%s", err, stderr.String())
	}
	return stdout.String()
}

func trunc(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
