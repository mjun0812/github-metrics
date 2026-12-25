package core_test

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider"
	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/core"
)

// profilePage is a trimmed profile page showing the local time with the
// UTC offset hoursAhead.
func profilePage(hoursAhead string) string {
	return `<html><body><ul>
<li class="vcard-detail" itemprop="localTime"><span class="p-label"> 10:53
<profile-timezone class="color-fg-muted d-inline" data-hours-ahead-of-utc="` + hoursAhead + `">(UTC)</profile-timezone>
</span></li></ul></body></html>`
}

// pageTransport serves page with status to every request and records
// the URLs requested.
type pageTransport struct {
	status int
	page   string

	mu   sync.Mutex
	urls []string
}

func (transport *pageTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	transport.mu.Lock()
	transport.urls = append(transport.urls, req.URL.String())
	transport.mu.Unlock()
	return &http.Response{
		StatusCode: transport.status,
		Status:     http.StatusText(transport.status),
		Header:     http.Header{"Content-Type": {"text/html"}},
		Body:       io.NopCloser(strings.NewReader(transport.page)),
		Request:    req,
	}, nil
}

func (transport *pageTransport) requested() []string {
	transport.mu.Lock()
	defer transport.mu.Unlock()
	return append([]string(nil), transport.urls...)
}

// runCoreWithFixups runs core and then the fixups it queued, serving
// every page request from transport with a client that retries as in
// production, and returns the plugin context and what was logged.
func runCoreWithFixups(t *testing.T, account plugins.AccountKind, inputs map[string]any, transport *pageTransport) (*plugins.PluginContext, string) {
	t.Helper()
	return runCoreWithFixupsFor(t, account, inputs, transport, "svg")
}

// runCoreWithFixupsFor is runCoreWithFixups for an output in format.
func runCoreWithFixupsFor(
	t *testing.T, account plugins.AccountKind, inputs map[string]any, transport *pageTransport, format string,
) (*plugins.PluginContext, string) {
	t.Helper()
	data := plugins.NewData()
	data.Account = account
	provider := dataprovidertest.NewCountingMock()
	login, _ := inputs["user"].(string)
	var logs bytes.Buffer
	pc := &plugins.PluginContext{
		Inputs:   inputs,
		Logger:   slog.New(slog.NewTextHandler(&logs, nil)),
		Data:     data,
		Provider: provider,
		Now:      time.Now,
	}
	provider.ProfilePageFn = dataprovider.New(login, "", nil, nil, nil, dataprovider.Options{
		HTTPClient: httpx.New(httpx.Options{
			Transport:  transport,
			MinBackoff: time.Millisecond,
			MaxBackoff: time.Millisecond,
		}),
	}).ProfilePage
	if _, err := core.Plugin.Run(context.Background(), pc); err != nil {
		t.Fatalf("core.Run: %v", err)
	}
	provider.RunDeferred(context.Background(), format)
	return pc, logs.String()
}

func TestCore_ProfileTimezone_DefaultsToProfileOffset(t *testing.T) {
	t.Parallel()

	for hoursAhead, want := range map[string]struct {
		name      string
		offset    int
		suggested string
	}{
		"8.0":   {"UTC+08:00", 8 * 3600, "Etc/GMT-8"},
		"5.5":   {"UTC+05:30", 5*3600 + 1800, "UTC+05:30"},
		"5.75":  {"UTC+05:45", 5*3600 + 2700, "UTC+05:45"},
		"-3.5":  {"UTC-03:30", -(3*3600 + 1800), "UTC-03:30"},
		"-10.0": {"UTC-10:00", -10 * 3600, "Etc/GMT+10"},
		"0.0":   {"UTC", 0, "UTC"},
	} {
		t.Run(hoursAhead, func(t *testing.T) {
			t.Parallel()
			transport := &pageTransport{status: http.StatusOK, page: profilePage(hoursAhead)}
			pc, logs := runCoreWithFixups(t, plugins.AccountUser, map[string]any{"user": "octo cat"}, transport)

			timezone := pc.Data.Config.Timezone
			if timezone.Name != want.name || timezone.Error != nil {
				t.Fatalf("Timezone = %q (err %v), want %q", timezone.Name, timezone.Error, want.name)
			}
			if _, offset := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC).In(timezone.Loc()).Zone(); offset != want.offset {
				t.Fatalf("offset = %d, want %d", offset, want.offset)
			}
			if got := transport.requested(); len(got) != 1 || got[0] != "https://github.com/octo%20cat" {
				t.Fatalf("requested %v, want the profile page once", got)
			}
			if !strings.Contains(logs, "level=WARN") || !strings.Contains(logs, "Set config_timezone") ||
				!strings.Contains(logs, "set it to UTC to turn off this detection and warning") ||
				!strings.Contains(logs, "suggested_config_timezone="+want.suggested) {
				t.Fatalf("logs = %q, want a warning to set config_timezone, suggesting %s", logs, want.suggested)
			}
		})
	}
}

// TestCore_ProfileTimezone_IgnoresScrapingExtra checks that the
// deferred fetch runs when the puppeteer scrapping extra is off.
func TestCore_ProfileTimezone_IgnoresScrapingExtra(t *testing.T) {
	t.Parallel()

	transport := &pageTransport{status: http.StatusOK, page: profilePage("8.0")}
	inputs := map[string]any{"user": "octocat", "extras.metrics.run.puppeteer.scrapping": false}
	pc, _ := runCoreWithFixups(t, plugins.AccountUser, inputs, transport)
	if got := pc.Data.Config.Timezone.Name; got != "UTC+08:00" {
		t.Fatalf("Timezone.Name = %q, want UTC+08:00", got)
	}
}

func TestCore_ProfileTimezone_FallsBackToUTC(t *testing.T) {
	t.Parallel()

	for name, transport := range map[string]*pageTransport{
		"no timezone shown": {status: http.StatusOK, page: `<html><body><li itemprop="localTime"></li></body></html>`},
		"invalid offset":    {status: http.StatusOK, page: profilePage("ahead")},
		"offset too large":  {status: http.StatusOK, page: profilePage("15.0")},
		"rate limited":      {status: http.StatusTooManyRequests},
		"server error":      {status: http.StatusBadGateway},
		"not found":         {status: http.StatusNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			pc, _ := runCoreWithFixups(t, plugins.AccountUser, map[string]any{"user": "octocat"}, transport)
			timezone := pc.Data.Config.Timezone
			if timezone.Name != "UTC" || timezone.Error != nil || timezone.Loc() != time.UTC {
				t.Fatalf("Timezone = %+v, want UTC with no error", timezone)
			}
			if got := transport.requested(); len(got) != 1 {
				t.Fatalf("requested %v, want the profile page once", got)
			}
		})
	}
}

func TestCore_ProfileTimezone_NotFetched(t *testing.T) {
	t.Parallel()

	for name, testCase := range map[string]struct {
		account plugins.AccountKind
		inputs  map[string]any
	}{
		"config_timezone set": {plugins.AccountUser, map[string]any{"user": "octocat", "config_timezone": "Asia/Tokyo"}},
		"config_timezone UTC": {plugins.AccountUser, map[string]any{"user": "octocat", "config_timezone": "UTC"}},
		"organization":        {plugins.AccountOrganization, map[string]any{"user": "github"}},
		"repository":          {plugins.AccountRepository, map[string]any{"user": "octocat", "repo": "hello-world"}},
		"no login":            {plugins.AccountUser, map[string]any{}},
		"enterprise rest":     {plugins.AccountUser, map[string]any{"user": "octocat", "github_api_rest": "https://ghe.example.com/api/v3"}},
		"enterprise graphql":  {plugins.AccountUser, map[string]any{"user": "octocat", "github_api_graphql": "https://ghe.example.com/api"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			transport := &pageTransport{status: http.StatusOK, page: profilePage("8.0")}
			pc, _ := runCoreWithFixups(t, testCase.account, testCase.inputs, transport)
			if got := transport.requested(); len(got) != 0 {
				t.Fatalf("requested %v, want no profile fetch", got)
			}
			want := "UTC"
			if configured, ok := testCase.inputs["config_timezone"].(string); ok {
				want = configured
			}
			if pc.Data.Config.Timezone.Name != want {
				t.Fatalf("Timezone.Name = %q, want %q", pc.Data.Config.Timezone.Name, want)
			}
		})
	}
}

// TestCore_ProfileORCID_Fetch checks when the profile page is read for
// the ORCID iD, and that the timezone fixup shares that read.
func TestCore_ProfileORCID_Fetch(t *testing.T) {
	t.Parallel()

	for name, testCase := range map[string]struct {
		account plugins.AccountKind
		inputs  map[string]any
		format  string
		want    int
	}{
		"json shares the timezone's read": {plugins.AccountUser, map[string]any{"user": "octocat"}, "json", 1},
		"json with config_timezone":       {plugins.AccountUser, map[string]any{"user": "octocat", "config_timezone": "UTC"}, "json", 1},
		"svg":                             {plugins.AccountUser, map[string]any{"user": "octocat", "config_timezone": "UTC"}, "svg", 0},
		"svg with a WASM plugin": {
			plugins.AccountUser, map[string]any{"user": "octocat", "config_timezone": "UTC", "plugins_wasm": "a.wasm", "plugin_a": "yes"}, "svg", 1,
		},
		"svg with a disabled WASM plugin": {
			plugins.AccountUser, map[string]any{"user": "octocat", "config_timezone": "UTC", "plugins_wasm": "a.wasm"}, "svg", 0,
		},
		"svg with an invalid WASM entry": {
			plugins.AccountUser, map[string]any{"user": "octocat", "config_timezone": "UTC", "plugins_wasm": "a.txt", "plugin_a": "yes"}, "svg", 0,
		},
		"organization": {plugins.AccountOrganization, map[string]any{"user": "github"}, "json", 0},
		"enterprise": {
			plugins.AccountUser, map[string]any{"user": "octocat", "github_api_rest": "https://ghe.example.com/api/v3"}, "json", 0,
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			transport := &pageTransport{status: http.StatusOK, page: profilePage("8.0")}
			runCoreWithFixupsFor(t, testCase.account, testCase.inputs, transport, testCase.format)
			if got := transport.requested(); len(got) != testCase.want {
				t.Errorf("requested %v, want %d requests", got, testCase.want)
			}
		})
	}
}
