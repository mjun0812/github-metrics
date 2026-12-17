package httpx

import (
	"errors"
	"net/http"
)

// ErrOffline is the error every request of a [NewOffline] client fails
// with.
var ErrOffline = errors.New("httpx: offline: run on mocked data")

// NewOffline returns a Client for runs on mocked data. It never reaches
// the network: every request fails with [ErrOffline].
func NewOffline() *Client {
	return New(Options{Transport: offlineTransport{}, DisableRetries: true})
}

type offlineTransport struct{}

func (offlineTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, ErrOffline
}
