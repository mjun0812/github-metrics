package integration_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// wasmBio is the bio the mock serves for the introduction WASM plugin.
const wasmBio = "Builds <things> & *stars*"

// startBioMock answers the GitHub API for a run with a bio on the user.
// The run uses it with a token instead of use_mocked_data, which answers
// from the offline demo's fixtures without asking the API.
func startBioMock(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/rate_limit", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"resources":{"core":{"remaining":5000,"limit":5000,"reset":0},"graphql":{"remaining":5000,"limit":5000,"reset":0},"search":{"remaining":30,"limit":30,"reset":0}}}`)
	})
	mux.HandleFunc("/graphql", func(w http.ResponseWriter, req *http.Request) {
		body, _ := io.ReadAll(req.Body)
		_ = req.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case bytes.Contains(body, []byte(`"operationName":"User"`)):
			bio, _ := json.Marshal(wasmBio)
			_, _ = fmt.Fprintf(w, `{"data":{"user":{"databaseId":1,"id":"u","login":"octocat","name":"The Octocat","bio":%s,"avatarUrl":"http://%s/avatar.png","createdAt":"2008-01-14T04:33:35Z"}}}`, bio, req.Host)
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

// buildIntroductionWASM builds the introduction WASM plugin into dir.
func buildIntroductionWASM(t *testing.T, dir string) string {
	t.Helper()
	root, err := findRepoRoot()
	if err != nil {
		t.Fatalf("locate repo root: %v", err)
	}
	out := filepath.Join(dir, "introduction.wasm")
	cmd := exec.Command("go", "build", "-buildmode=c-shared", "-o", out, "./wasm/plugins/introduction") //nolint:gosec // constant package path
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("build introduction.wasm: %v\n%s", err, output)
	}
	return out
}

// TestWASMPlugin_Introduction runs the introduction WASM plugin through
// metrics-cli and checks each output format carries its section.
func TestWASMPlugin_Introduction(t *testing.T) {
	t.Parallel()
	srv := startBioMock(t)
	dir := t.TempDir()
	module := buildIntroductionWASM(t, dir)

	run := func(t *testing.T, output, filename string) string {
		t.Helper()
		outfile := filepath.Join(dir, filename)
		cfg := filepath.Join(dir, output+".yaml")
		body := fmt.Sprintf(`user: octocat
template: classic
output: %s
filename: %s
combined: true
output_action: none
github_api_rest: %s
github_api_graphql: %s/graphql
plugins_wasm: %s
plugin_introduction: yes
`, output, outfile, srv.URL, srv.URL, module)
		if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
			t.Fatalf("write yaml: %v", err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, actionBin, "--config", cfg) //nolint:gosec // actionBin is an absolute path from TestMain
		cmd.Env = append(stripGitHubActionsEnv(os.Environ()), "GITHUB_TOKEN=ghp_mock_pat_valid")
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			t.Fatalf("metrics-cli run: %v\nstderr=%s", err, stderr.String())
		}
		raw, err := os.ReadFile(outfile)
		if err != nil {
			t.Fatalf("read output: %v\nstderr=%s", err, stderr.String())
		}
		return string(raw)
	}

	t.Run("json", func(t *testing.T) {
		var doc struct {
			Plugins map[string]struct {
				Mode  string `json:"mode"`
				Title bool   `json:"title"`
				Text  string `json:"text"`
			} `json:"plugins"`
		}
		raw := run(t, "json", "metrics.json")
		if err := json.Unmarshal([]byte(raw), &doc); err != nil {
			t.Fatalf("decode json: %v\n%s", err, trunc(raw, 400))
		}
		got, ok := doc.Plugins["introduction"]
		if !ok || got.Mode != "user" || !got.Title || got.Text != wasmBio {
			t.Fatalf("plugins.introduction = %+v (present %v), want user mode with the bio", got, ok)
		}
	})

	t.Run("svg", func(t *testing.T) {
		svg := run(t, "svg", "metrics.svg")
		for _, want := range []string{`data-plugin="introduction"`, `data-section="introduction"`, "About me", "Builds &lt;things&gt; &amp; *stars*"} {
			if !strings.Contains(svg, want) {
				t.Errorf("svg lacks %q:\n%s", want, trunc(svg, 2000))
			}
		}
	})

	t.Run("markdown", func(t *testing.T) {
		doc := run(t, "markdown", "metrics.md")
		want := "<!-- github-metrics:introduction:start -->\n### About me\n\nBuilds &lt;things&gt; &amp; &#42;stars&#42;\n<!-- github-metrics:introduction:end -->"
		if !strings.Contains(doc, want) {
			t.Errorf("markdown lacks the introduction section:\n%s", doc)
		}
	})
}
