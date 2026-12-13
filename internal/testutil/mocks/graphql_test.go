package mocks_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

func TestGraphQLMux_UnknownOpName_TFatalf(t *testing.T) {
	t.Parallel()
	res := testing.RunTests(func(_, _ string) (bool, error) { return true, nil },
		[]testing.InternalTest{
			{
				Name: "Subtest_UnknownOpName",
				F: func(st *testing.T) {
					mux := mocks.NewGraphQLMux(st)
					mux.OnBody("Known", 200, "{}")
					_, _ = mux.RoundTrip(newGQLReq(`{"operationName":"Missing","variables":{}}`))
				},
			},
		})
	if res {
		t.Error("subtest should have failed (no handler for Missing) — t.Fatalf did not trigger")
	}
}

func newGQLReq(body string) *http.Request {
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodPost,
		"http://mock.localhost/graphql", strings.NewReader(body))
	return req
}
