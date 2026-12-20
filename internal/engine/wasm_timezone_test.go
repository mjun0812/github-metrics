package engine_test

import (
	"context"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/engine"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// profileTransport serves a profile page showing UTC+08:00 to every
// request.
type profileTransport struct{}

func (profileTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	page := `<html><body><ul><li itemprop="localTime">` +
		`<profile-timezone data-hours-ahead-of-utc="8.0">(UTC)</profile-timezone></li></ul></body></html>`
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": {"text/html"}},
		Body:       io.NopCloser(strings.NewReader(page)),
		Request:    req,
	}, nil
}

// TestCompute_WASMSeesProfileTimezone verifies that a WASM plugin's
// envelope carries the timezone the profile fixup sets, the one the
// rest of the output uses, rather than the UTC in place before it.
func TestCompute_WASMSeesProfileTimezone(t *testing.T) {
	t.Parallel()
	module := filepath.Join(t.TempDir(), "probe.wasm")
	build := exec.Command("go", "build", "-buildmode=c-shared", "-o", module, "../wasmplugin/testdata/probe")
	build.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build probe: %v\n%s", err, output)
	}

	deps := engine.MockedDeps()
	deps.HTTPClient = httpx.New(httpx.Options{Transport: profileTransport{}, DisableRetries: true})
	req := engine.Request{
		Login:  "octocat",
		Format: "json",
		Inputs: map[string]any{
			"user":              "octocat",
			"use_mocked_data":   true,
			"plugins_wasm":      module,
			"plugin_probe":      true,
			"plugin_probe_mode": "timezone",
		},
	}
	res, err := engine.Compute(context.Background(), req, deps)
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if got := res.Data.Config.Timezone.Name; got != "UTC+08:00" {
		t.Fatalf("Config.Timezone.Name = %q, want UTC+08:00 from the profile", got)
	}
	value, ok := res.Data.GetPlugin("probe")
	if !ok {
		t.Fatal("probe result missing")
	}
	publisher, ok := value.(plugins.Publisher)
	if !ok {
		t.Fatalf("probe result = %#v, want a plugins.Publisher", value)
	}
	published, _ := publisher.Published().(map[string]any)
	if got := published["timezone"]; got != "UTC+08:00" {
		t.Errorf("timezone in the WASM envelope = %v, want UTC+08:00", got)
	}
}
