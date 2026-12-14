package githubapi_test

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"syscall"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

func TestRequestCounts_TransportRetry(t *testing.T) {
	t.Parallel()

	var received atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/events" && received.Add(1) == 1 {
			// A reused connection that drops before responding is retried by net/http.
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Errorf("hijack connection: %v", err)
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			_ = conn.Close()
			return
		}
		_, _ = io.WriteString(w, "[]")
	}))
	t.Cleanup(server.Close)

	rest, err := githubapi.NewREST(config.NewToken("ghp_mock_pat_valid"), server.URL, httpx.Options{DisableRetries: true})
	if err != nil {
		t.Fatalf("new REST client: %v", err)
	}
	ctx := t.Context()
	// Prime the connection pool before starting request tracking.
	if _, _, err := rest.Get(ctx, "/prime", nil); err != nil {
		t.Fatalf("prime connection: %v", err)
	}
	ctx, counts := githubapi.WithRequestCounts(ctx)
	if _, _, err := rest.Get(ctx, "/events", nil); err != nil {
		t.Fatalf("get events: %v", err)
	}
	if got := received.Load(); got != 2 {
		t.Fatalf("server received %d requests for events, want 2", got)
	}
	if restCount, graphqlCount := counts.Totals(); restCount != 2 || graphqlCount != 0 {
		t.Errorf("recorded rest=%d graphql=%d, want rest=2 graphql=0", restCount, graphqlCount)
	}
}

func TestRequestCounts_ConnectionRefused(t *testing.T) {
	t.Parallel()

	transport := &http.Transport{
		DialContext: func(context.Context, string, string) (net.Conn, error) {
			return nil, syscall.ECONNREFUSED
		},
	}
	rest, err := githubapi.NewREST(config.NewToken("ghp_mock_pat_valid"), "http://127.0.0.1", httpx.Options{
		Transport:      transport,
		DisableRetries: true,
	})
	if err != nil {
		t.Fatalf("new REST client: %v", err)
	}
	ctx, counts := githubapi.WithRequestCounts(t.Context())
	if _, _, err := rest.Get(ctx, "/events", nil); !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatalf("get events: got %v, want connection refused", err)
	}
	if restCount, graphqlCount := counts.Totals(); restCount != 0 || graphqlCount != 0 {
		t.Errorf("recorded rest=%d graphql=%d, want rest=0 graphql=0", restCount, graphqlCount)
	}
}
