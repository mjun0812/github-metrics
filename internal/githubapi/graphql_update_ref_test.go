package githubapi_test

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

// TestGraphQL_UpdateRef classifies the updateRefs answers: success only
// with the payload, a refusal on GraphQL errors, a rate limit on a
// RATE_LIMITED error or HTTP 429, and an unknown outcome otherwise.
func TestGraphQL_UpdateRef(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name                     string
		status                   int
		body                     string
		wantErr                  bool
		wantRefused, wantLimited bool
		wantStatus               int
	}{
		{name: "applied", body: `{"data":{"updateRefs":{"clientMutationId":null}}}`},
		{name: "refused", body: `{"data":{"updateRefs":null},"errors":[{"message":"Expected refs/heads/main to point to abc"}]}`, wantErr: true, wantRefused: true},
		{name: "rate limited", body: `{"data":null,"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`, wantErr: true, wantLimited: true},
		{name: "null payload", body: `{"data":{"updateRefs":null}}`, wantErr: true},
		{name: "null data", body: `{"data":null}`, wantErr: true},
		{name: "undecodable", body: `<html>`, wantErr: true},
		{name: "429", status: http.StatusTooManyRequests, body: `{}`, wantErr: true, wantLimited: true, wantStatus: http.StatusTooManyRequests},
		{name: "403", status: http.StatusForbidden, body: `{"message":"Resource not accessible"}`, wantErr: true, wantStatus: http.StatusForbidden},
		{name: "502", status: http.StatusBadGateway, body: `{}`, wantErr: true, wantStatus: http.StatusBadGateway},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			transport := &graphqlMockTransport{body: tc.body, statusCode: tc.status}
			gql := newGraphQLWithMock(t, transport)
			err := gql.UpdateRef(context.Background(), "R_repo", "refs/heads/main", "abc", "def")
			if !tc.wantErr {
				if err != nil {
					t.Fatalf("UpdateRef: %v", err)
				}
				return
			}
			var refUpdateErr *githubapi.RefUpdateError
			if !errors.As(err, &refUpdateErr) {
				t.Fatalf("err = %v, want *RefUpdateError", err)
			}
			if refUpdateErr.Refused != tc.wantRefused || refUpdateErr.RateLimited != tc.wantLimited || refUpdateErr.Status != tc.wantStatus {
				t.Errorf("err = %+v, want Refused %v, RateLimited %v, Status %d",
					refUpdateErr, tc.wantRefused, tc.wantLimited, tc.wantStatus)
			}
			if transport.captured == nil || transport.captured.Header.Get("Authorization") != "bearer ghp_test" {
				t.Errorf("request missing the token")
			}
		})
	}
}

// TestGraphQL_UpdateRef_RateLimitReset verifies that a RATE_LIMITED
// answer with the rate-limit headers carries their reset time as a
// *httpx.RateLimitedError.
func TestGraphQL_UpdateRef_RateLimitReset(t *testing.T) {
	t.Parallel()
	reset := time.Now().Add(3 * time.Minute).Unix()
	transport := &graphqlMockTransport{
		body: `{"data":null,"errors":[{"type":"RATE_LIMITED","message":"API rate limit exceeded"}]}`,
		header: http.Header{
			"X-Ratelimit-Remaining": {"0"},
			"X-Ratelimit-Reset":     {strconv.FormatInt(reset, 10)},
		},
	}
	err := newGraphQLWithMock(t, transport).UpdateRef(context.Background(), "R_repo", "refs/heads/main", "abc", "def")
	var rateLimitErr *httpx.RateLimitedError
	if !errors.As(err, &rateLimitErr) || rateLimitErr.RetryAt.Unix() != reset {
		t.Errorf("err = %v, want a RateLimitedError resetting at %d", err, reset)
	}
	var refUpdateErr *githubapi.RefUpdateError
	if !errors.As(err, &refUpdateErr) || !refUpdateErr.RateLimited {
		t.Errorf("err = %v, want RateLimited", err)
	}
}
