package mocks_test

import (
	"context"
	"net/http"
	"testing"

	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

func TestRESTMux_UnknownPath_Returns404(t *testing.T) {
	t.Parallel()
	mux := mocks.NewRESTMux(t)
	req := newGET("/unregistered")
	resp, err := mux.RoundTrip(req)
	if err != nil {
		t.Fatalf("RoundTrip: %v", err)
	}
	if resp.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, want 404", resp.StatusCode)
	}
	_ = resp.Body.Close()
}

func newGET(path string) *http.Request {
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet,
		"http://mock.localhost"+path, nil)
	return req
}
