package httpx_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/httpx"
)

// warnLogger returns a logger that records Warn and above as text.
func warnLogger() (*slog.Logger, *bytes.Buffer) {
	var buf bytes.Buffer
	return slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})), &buf
}

// hasRecord reports whether one log line contains every fragment.
func hasRecord(logs string, fragments ...string) bool {
	for line := range strings.Lines(logs) {
		found := true
		for _, fragment := range fragments {
			if !strings.Contains(line, fragment) {
				found = false
				break
			}
		}
		if found {
			return true
		}
	}
	return false
}

// A failed response that is retried is logged at Warn with its status,
// even when the retry succeeds, so recovered failures stay visible.
func TestClient_LogsRetriedStatusAtWarn(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) <= 2 {
			http.Error(writer, "bad gateway", http.StatusBadGateway)
			return
		}
		_, _ = io.WriteString(writer, "ok")
	}))
	defer srv.Close()

	logger, buf := warnLogger()
	client := httpx.New(httpx.Options{Logger: logger, MaxRetries: 2, MinBackoff: time.Millisecond, MaxBackoff: time.Millisecond})
	body, response, err := client.Get(context.Background(), srv.URL, nil)
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if calls.Load() != 3 || response.StatusCode != http.StatusOK || string(body) != "ok" {
		t.Errorf("got %d calls, HTTP %d, %q, want success on third call", calls.Load(), response.StatusCode, body)
	}
	got := buf.String()
	if !hasRecord(got, "level=WARN", `msg="retrying request"`, "status: 502") {
		t.Errorf("no Warn retry record with the 502 status:\n%s", got)
	}
	if strings.Contains(got, "performing request") {
		t.Errorf("per-request debug record logged at Warn:\n%s", got)
	}
}

type failOnceTransport struct {
	calls atomic.Int32
	inner http.RoundTripper
}

func (transport *failOnceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if transport.calls.Add(1) == 1 {
		return nil, errors.New("connection reset by peer")
	}
	return transport.inner.RoundTrip(req)
}

// A transport error that is retried is logged at Warn with the error.
func TestClient_LogsRetriedTransportErrorAtWarn(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(writer, "ok")
	}))
	defer srv.Close()

	logger, buf := warnLogger()
	client := httpx.New(httpx.Options{
		Logger:     logger,
		Transport:  &failOnceTransport{inner: http.DefaultTransport},
		MaxRetries: 2, MinBackoff: time.Millisecond, MaxBackoff: time.Millisecond,
	})
	if _, _, err := client.Get(context.Background(), srv.URL, nil); err != nil {
		t.Fatalf("Get: %v", err)
	}
	got := buf.String()
	if !hasRecord(got, "level=WARN", `msg="request failed"`, "connection reset by peer") {
		t.Errorf("no Warn record with the transport error:\n%s", got)
	}
	if !hasRecord(got, "level=WARN", `msg="retrying request"`) {
		t.Errorf("no Warn retry record:\n%s", got)
	}
}
