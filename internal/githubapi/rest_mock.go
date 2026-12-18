package githubapi

import (
	"io"
	"net/http"
	"strings"

	"github.com/mjun0812/github-metrics/internal/httpx"
)

// mockRESTBaseURL is a host the offline demo never resolves.
const mockRESTBaseURL = "http://mock.localhost"

// NewMockREST serves the offline demo without a network. Every request
// is answered 200 with a JSON null, which decodes to the zero value,
// as [NewMockGraphQL] leaves operations without a fixture.
func NewMockREST() *REST {
	header := http.Header{}
	header.Set("Accept", "application/vnd.github+json")
	return &REST{
		client:    httpx.New(httpx.Options{Transport: nullJSONTransport{}, DisableRetries: true}),
		baseURL:   mockRESTBaseURL,
		tokenKind: TokenMocked,
		header:    header,
	}
}

type nullJSONTransport struct{}

func (nullJSONTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	header := http.Header{}
	header.Set("Content-Type", "application/json")
	return &http.Response{
		Status:     "200 OK",
		StatusCode: http.StatusOK,
		Proto:      "HTTP/1.1",
		ProtoMajor: 1,
		ProtoMinor: 1,
		Header:     header,
		Body:       io.NopCloser(strings.NewReader("null")),
		Request:    req,
	}, nil
}
