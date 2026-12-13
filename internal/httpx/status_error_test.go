package httpx_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/httpx"
)

// A 5xx that survives every retry must surface as a typed *StatusError
// so callers (dataprovider batch halving) can classify it.
func TestClient_Exhausted5xxWrapsStatusError(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(writer, "bad gateway", http.StatusBadGateway)
	}))
	defer srv.Close()

	client := httpx.New(httpx.Options{MaxRetries: 1, MinBackoff: time.Millisecond, MaxBackoff: time.Millisecond})
	_, response, err := client.Get(context.Background(), srv.URL, nil)
	var serr *httpx.StatusError
	if !errors.As(err, &serr) {
		t.Fatalf("err = %v, want *httpx.StatusError", err)
	}
	if serr.StatusCode != http.StatusBadGateway || serr.Status != "502 Bad Gateway" {
		t.Errorf("StatusError = %+v, want 502 Bad Gateway", serr)
	}
	if count := calls.Load(); count != 2 {
		t.Errorf("requests = %d, want 2 (one retry)", count)
	}
	var limited *httpx.RateLimitedError
	if response != nil || errors.As(err, &limited) {
		t.Errorf("expected no response and no rate limit, got %v, %v", response, err)
	}
}

func TestStatusError_Error(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  httpx.StatusError
		want string
	}{
		{httpx.StatusError{StatusCode: 502, Status: "502 Bad Gateway"}, "status 502 Bad Gateway"},
		{httpx.StatusError{StatusCode: 502}, "status 502"},
	} {
		if got := tc.err.Error(); got != tc.want {
			t.Errorf("Error() = %q, want %q", got, tc.want)
		}
	}
}

// Only statuses that repeating the same request can succeed past are
// transient. 502 and 504 are how GitHub's GraphQL API reports a query
// over its time limit, which fails the same way when repeated.
func TestStatusError_Transient(t *testing.T) {
	t.Parallel()
	for code, want := range map[int]bool{
		http.StatusInternalServerError:           true,
		http.StatusBadGateway:                    false,
		http.StatusServiceUnavailable:            true,
		http.StatusGatewayTimeout:                false,
		http.StatusNotImplemented:                false,
		http.StatusHTTPVersionNotSupported:       false,
		http.StatusNetworkAuthenticationRequired: false,
		http.StatusNotFound:                      false,
	} {
		if got := (&httpx.StatusError{StatusCode: code}).Transient(); got != want {
			t.Errorf("Transient(%d) = %v, want %v", code, got, want)
		}
	}
}

// WithoutRetryOn makes the first response with a listed status fail at
// once with a *StatusError instead of being retried.
func TestClient_WithoutRetryOnFailsOnFirstListedStatus(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(writer, "bad gateway", http.StatusBadGateway)
	}))
	defer srv.Close()

	client := httpx.New(httpx.Options{MaxRetries: 3, MinBackoff: time.Millisecond, MaxBackoff: time.Millisecond})
	_, _, err := client.Get(httpx.WithoutRetryOn(context.Background(), http.StatusBadGateway, http.StatusGatewayTimeout), srv.URL, nil)
	var serr *httpx.StatusError
	if !errors.As(err, &serr) || serr.StatusCode != http.StatusBadGateway {
		t.Fatalf("err = %v, want *httpx.StatusError 502", err)
	}
	if count := calls.Load(); count != 1 {
		t.Errorf("requests = %d, want 1", count)
	}
}

// WithoutRetryOn only stops retries of the listed statuses: a transport
// error is still retried.
func TestClient_WithoutRetryOnStillRetriesTransportErrors(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(writer, "ok")
	}))
	defer srv.Close()

	tr := &failOnceTransport{inner: http.DefaultTransport}
	client := httpx.New(httpx.Options{Transport: tr, MaxRetries: 2, MinBackoff: time.Millisecond, MaxBackoff: time.Millisecond})
	if _, _, err := client.Get(httpx.WithoutRetryOn(context.Background(), http.StatusBadGateway), srv.URL, nil); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if count := tr.calls.Load(); count != 2 {
		t.Errorf("round trips = %d, want 2 (one retry)", count)
	}
}

// WithoutRetryOn only stops retries of the listed statuses: another 5xx
// is still retried.
func TestClient_WithoutRetryOnStillRetriesOtherStatuses(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		if calls.Add(1) == 1 {
			http.Error(writer, "unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = io.WriteString(writer, "ok")
	}))
	defer srv.Close()

	client := httpx.New(httpx.Options{MaxRetries: 2, MinBackoff: time.Millisecond, MaxBackoff: time.Millisecond})
	ctx := httpx.WithoutRetryOn(context.Background(), http.StatusBadGateway, http.StatusGatewayTimeout)
	if _, _, err := client.Get(ctx, srv.URL, nil); err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("requests = %d, want 2 (the 503 retried)", got)
	}
}

// A 501 Not Implemented is not retried: the server does not support the
// request, so repeating it cannot help.
func TestClient_NotImplementedIsNotRetried(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		http.Error(writer, "not implemented", http.StatusNotImplemented)
	}))
	defer srv.Close()

	client := httpx.New(httpx.Options{MaxRetries: 3, MinBackoff: time.Millisecond, MaxBackoff: time.Millisecond})
	_, _, err := client.Get(context.Background(), srv.URL, nil)
	var serr *httpx.StatusError
	if !errors.As(err, &serr) || serr.StatusCode != http.StatusNotImplemented {
		t.Fatalf("err = %v, want *httpx.StatusError 501", err)
	}
	if got := calls.Load(); got != 1 {
		t.Errorf("requests = %d, want 1", got)
	}
}
