package wasmplugin_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mjun0812/github-metrics/internal/wasmplugin"
)

// redirectTransport sends every request to server, keeping its path,
// so a test can answer for any declared host.
type redirectTransport struct {
	server *httptest.Server
}

func (rt redirectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	target, err := url.Parse(rt.server.URL)
	if err != nil {
		return nil, err
	}
	clone := req.Clone(req.Context())
	clone.URL.Scheme = target.Scheme
	clone.URL.Host = target.Host
	clone.Host = req.URL.Host
	return http.DefaultTransport.RoundTrip(clone)
}

// failingTransport fails every request without reaching a server.
type failingTransport struct{}

func (failingTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, errors.New("connection refused")
}

// startProbeServer answers the probe's requests and counts them.
func startProbeServer(t *testing.T) (*httptest.Server, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		hits.Add(1)
		if req.Header.Get("User-Agent") != "github-metrics" || req.Header.Get("Authorization") != "" {
			http.Error(writer, "unexpected headers", http.StatusBadRequest)
			return
		}
		switch req.URL.Path {
		case "/redirect-out":
			http.Redirect(writer, req, "https://evil.example.test/x", http.StatusFound)
		case "/redirect-out-keyed":
			http.Redirect(writer, req, "https://evil.example.test/x?key=secret#section", http.StatusFound)
		case "/redirect-in":
			http.Redirect(writer, req, "https://other.example.test/ok", http.StatusFound)
		case "/binary":
			_, _ = writer.Write([]byte{0xff, 0xfe, 0x00, 'a'})
		case "/limited":
			writer.WriteHeader(http.StatusTooManyRequests)
		default:
			_, _ = io.WriteString(writer, `{"host":"`+req.Host+`","path":"`+req.URL.Path+`"}`)
		}
	}))
	t.Cleanup(server.Close)
	return server, &hits
}

// fetchProbe builds the probe in fetch mode for target through network.
func fetchProbe(t *testing.T, module *wasmplugin.Module, network *wasmplugin.Network, target string) map[string]any {
	t.Helper()
	inputs := map[string]any{"plugin_probe": "yes", "plugin_probe_mode": "fetch", "plugin_probe_url": target}
	res, err := module.Build(context.Background(), []byte(`{}`), inputs, network, false)
	if err != nil {
		t.Fatalf("Build(%s): %v", target, err)
	}
	published, _ := res.Published().(map[string]any)
	return published
}

func TestModule_Manifest(t *testing.T) {
	t.Parallel()
	info := loadProbe(t).Info()
	if info.Slug != "probe" || !info.Markdown || info.Manifest.Description != "Exercises the WASM plugin host" {
		t.Errorf("Info = %+v", info)
	}
	if hosts := info.Manifest.Hosts; len(hosts) != 2 || hosts[0] != "other.example.test" || hosts[1] != "probe.example.test" {
		t.Errorf("hosts = %v, want the declared hosts sorted", hosts)
	}
}

func TestNetwork_DeclaredHostsOnly(t *testing.T) {
	t.Parallel()
	module := loadProbe(t)
	server, hits := startProbeServer(t)
	network := wasmplugin.NewNetwork(nil, wasmplugin.NetworkOptions{Transport: redirectTransport{server: server}})

	got := fetchProbe(t, module, network, "https://probe.example.test/data")
	if got["status"] != float64(200) || got["body"] != `{"host":"probe.example.test","path":"/data"}` || got["same"] != true {
		t.Fatalf("declared host: %v", got)
	}
	if hits.Load() != 1 {
		t.Errorf("server saw %d requests for one URL fetched twice, want 1 (cached)", hits.Load())
	}

	for target, want := range map[string]string{
		"https://evil.example.test/x":             "not declared",
		"http://probe.example.test/x":             "only https",
		"https://probe.example.test:8443/x":       "only port 443",
		"https://user:pw@probe.example.test/x":    "credentials",
		"https://probe.example.test/redirect-out": "not declared",
	} {
		got := fetchProbe(t, module, network, target)
		if msg, _ := got["error"].(string); !strings.Contains(msg, want) {
			t.Errorf("%s: outcome %v, want an error naming %q", target, got, want)
		}
	}

	if got := fetchProbe(t, module, network, "https://probe.example.test/redirect-in"); got["body"] != `{"host":"other.example.test","path":"/ok"}` {
		t.Errorf("redirect to a declared host: %v", got)
	}
	if got := fetchProbe(t, module, network, "https://probe.example.test/binary"); got["bodyHex"] != "fffe0061" {
		t.Errorf("binary body: %v, want the bytes unchanged", got)
	}
	if got := fetchProbe(t, module, network, "https://probe.example.test/x?key=secret"); strings.Contains(fmt.Sprint(got), "secret") {
		t.Errorf("response %v echoes the query", got)
	}
	if got := fetchProbe(t, module, network, "https://evil.example.test/x?key=secret"); strings.Contains(fmt.Sprint(got), "secret") || got["error"] == nil {
		t.Errorf("refused request %v: want an error without the query", got)
	}
	if got := fetchProbe(t, module, network, "https://probe.example.test/limited"); got["status"] != float64(http.StatusTooManyRequests) {
		t.Errorf("429 response: %v, want the status passed to the guest", got)
	}
}

// A module can return the error of a failed request, which the run's log
// then shows. The error keeps the URL's scheme, host and path and the
// reason, and never the query or fragment, which may hold an API key.
func TestNetwork_FailedRequestErrorOmitsQuery(t *testing.T) {
	t.Parallel()
	module := loadProbe(t)
	server, _ := startProbeServer(t)

	failing := wasmplugin.NewNetwork(nil, wasmplugin.NetworkOptions{Transport: failingTransport{}})
	got := fetchProbe(t, module, failing, "https://probe.example.test/v1/data?key=secret#section")
	msg, _ := got["error"].(string)
	for _, want := range []string{"https://probe.example.test/v1/data", "connection refused"} {
		if !strings.Contains(msg, want) {
			t.Errorf("transport failure: error %q, want it to contain %q", msg, want)
		}
	}
	if strings.Contains(msg, "secret") || strings.Contains(msg, "section") {
		t.Errorf("transport failure: error %q holds the query or fragment", msg)
	}

	redirecting := wasmplugin.NewNetwork(nil, wasmplugin.NetworkOptions{Transport: redirectTransport{server: server}})
	got = fetchProbe(t, module, redirecting, "https://probe.example.test/redirect-out-keyed")
	msg, _ = got["error"].(string)
	if !strings.Contains(msg, "not declared") {
		t.Errorf("refused redirect: error %q, want the host named as not declared", msg)
	}
	if strings.Contains(msg, "secret") || strings.Contains(msg, "section") {
		t.Errorf("refused redirect: error %q holds the query or fragment", msg)
	}
}

func TestNetwork_RefusedOutsideBuild(t *testing.T) {
	t.Parallel()
	module := loadProbe(t)
	server, hits := startProbeServer(t)

	if got := fetchProbe(t, module, nil, "https://probe.example.test/x"); !strings.Contains(got["error"].(string), "only available during build") {
		t.Errorf("nil network: %v", got)
	}
	disabled := wasmplugin.NewNetwork(nil, wasmplugin.NetworkOptions{Transport: redirectTransport{server: server}, Disabled: "test"})
	if got := fetchProbe(t, module, disabled, "https://probe.example.test/x"); !strings.Contains(got["error"].(string), "disabled") {
		t.Errorf("disabled network: %v", got)
	}

	network := wasmplugin.NewNetwork(nil, wasmplugin.NetworkOptions{Transport: redirectTransport{server: server}})
	inputs := map[string]any{"plugin_probe": "yes", "plugin_probe_mode": "fetch", "plugin_probe_url": "https://probe.example.test/x"}
	res, err := module.Build(context.Background(), []byte(`{}`), inputs, network, false)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	before := hits.Load()
	svg, _, err := res.RenderSVG(context.Background())
	if err != nil || !strings.Contains(svg, "only available during build") {
		t.Errorf("render_svg fetch: %q, %v; want the request refused", svg, err)
	}
	if hits.Load() != before {
		t.Error("render_svg reached the network")
	}
}

func TestNetwork_CallLimit(t *testing.T) {
	t.Parallel()
	module := loadProbe(t)
	network := wasmplugin.NewNetwork(nil, wasmplugin.NetworkOptions{})
	inputs := map[string]any{"plugin_probe": "yes", "plugin_probe_mode": "flood"}
	res, err := module.Build(context.Background(), []byte(`{}`), inputs, network, false)
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	published, _ := res.Published().(map[string]any)
	if published["answered"] != float64(200) {
		t.Errorf("answered %v of 300 refused calls, want 200 before http_get stops answering", published["answered"])
	}
}
