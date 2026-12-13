package githubapi_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

func newRESTWithMock(t *testing.T, mock *githubapi.MockTransport) *githubapi.REST {
	t.Helper()
	rest, err := githubapi.NewREST(config.NewToken("ghp_aaaaa"), "", httpx.Options{
		Transport:      mock,
		DisableRetries: true,
	})
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	return rest
}

func TestNewREST_RejectsFineGrainedToken(t *testing.T) {
	t.Parallel()

	_, err := githubapi.NewREST(config.NewToken("github_pat_xxx"), "", httpx.Options{})
	if err == nil {
		t.Fatalf("expected error for fine-grained token")
	}
	var ie *xerrors.InputError
	if !xerrors.As(err, &ie) {
		t.Fatalf("expected *InputError, got %T", err)
	}
}

func TestNewREST_AcceptsClassicTokenAndSetsAuthHeader(t *testing.T) {
	t.Parallel()

	mock := githubapi.NewMockTransport()
	mock.SetJSON("GET", "/rate_limit", `{
		"resources": {
			"core":    {"limit":5000,"used":1,"remaining":4999,"reset":1700000000},
			"graphql": {"limit":5000,"used":0,"remaining":5000,"reset":1700000000},
			"search":  {"limit":30,"used":0,"remaining":30,"reset":1700000000}
		},
		"rate": {"limit":5000,"used":1,"remaining":4999,"reset":1700000000}
	}`)

	rest := newRESTWithMock(t, mock)
	if rest.TokenKind() != githubapi.TokenClassic {
		t.Fatalf("TokenKind = %v, want TokenClassic", rest.TokenKind())
	}

	rl, err := rest.RateLimit(context.Background())
	if err != nil {
		t.Fatalf("RateLimit: %v", err)
	}
	if rl.Resources.Core.Limit != 5000 {
		t.Errorf("Core.Limit = %d", rl.Resources.Core.Limit)
	}
	if !rl.Resources.Core.Reset.Equal(time.Unix(1700000000, 0).UTC()) {
		t.Errorf("Core.Reset = %v", rl.Resources.Core.Reset)
	}

	calls := mock.Calls()
	if len(calls) != 1 {
		t.Fatalf("expected 1 call, got %d", len(calls))
	}
	if calls[0].Path != "/rate_limit" {
		t.Errorf("path = %q", calls[0].Path)
	}
	auth := calls[0].Header.Get("Authorization")
	if auth != "token ghp_aaaaa" {
		t.Errorf("Authorization header = %q", auth)
	}
	if calls[0].Header.Get("X-GitHub-Api-Version") != "2022-11-28" {
		t.Errorf("missing X-GitHub-Api-Version header")
	}
}

func TestNewREST_NotNeededOmitsAuthorizationHeader(t *testing.T) {
	t.Parallel()

	mock := githubapi.NewMockTransport()
	mock.SetJSON("GET", "/rate_limit", `{"resources":{"core":{"limit":60,"used":0,"remaining":60,"reset":0},"graphql":{"limit":0,"used":0,"remaining":0,"reset":0},"search":{"limit":10,"used":0,"remaining":10,"reset":0}},"rate":{"limit":60,"used":0,"remaining":60,"reset":0}}`)

	rest, err := githubapi.NewREST(config.NewToken("NOT_NEEDED"), "", httpx.Options{Transport: mock, DisableRetries: true})
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	if _, err := rest.RateLimit(context.Background()); err != nil {
		t.Fatalf("RateLimit: %v", err)
	}
	calls := mock.Calls()
	if calls[0].Header.Get("Authorization") != "" {
		t.Errorf("NOT_NEEDED should not send Authorization header")
	}
}

func TestNewREST_MockedTokenPanicsOnRealGitHub(t *testing.T) {
	t.Parallel()

	// inner transport explicitly nil; the guard must panic before consulting it.
	rest, err := githubapi.NewREST(
		config.NewToken("MOCKED_TOKEN"),
		"https://api.github.com", // real production URL
		httpx.Options{DisableRetries: true},
	)
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	defer func() {
		if r := recover(); r == nil {
			t.Fatalf("expected panic for MOCKED_TOKEN to real host")
		} else if s, ok := r.(string); !ok || !strings.Contains(s, "MOCKED_TOKEN") {
			t.Fatalf("unexpected panic value: %v", r)
		}
	}()
	_, _ = rest.RateLimit(context.Background())
}

// TestNewREST_TrimsTrailingSlashFromBaseURL verifies a github_api_rest
// ending in "/" does not double the slash before each request path.
func TestNewREST_TrimsTrailingSlashFromBaseURL(t *testing.T) {
	t.Parallel()
	mock := githubapi.NewMockTransport()
	mock.SetJSON("GET", "/rate_limit", `{"resources":{}}`)
	rest, err := githubapi.NewREST(config.NewToken("ghp_aaaaa"), "https://ghe.example/", httpx.Options{
		Transport:      mock,
		DisableRetries: true,
	})
	if err != nil {
		t.Fatalf("NewREST: %v", err)
	}
	if _, err := rest.RateLimit(context.Background()); err != nil {
		t.Fatalf("RateLimit: %v", err)
	}
	if calls := mock.Calls(); len(calls) != 1 || calls[0].Path != "/rate_limit" {
		t.Errorf("calls = %+v, want one GET /rate_limit", calls)
	}
}

// TestREST_DeleteSendsAuthenticatedBodylessRequest verifies Delete sends
// a DELETE to the path with the client's credentials and no body, and
// hands back a refusal's status and body for the caller to read.
func TestREST_DeleteSendsAuthenticatedBodylessRequest(t *testing.T) {
	t.Parallel()
	mock := githubapi.NewMockTransport()
	mock.Set("DELETE", "/repos/o/r/git/refs/heads/feature", githubapi.MockResponse{
		Status: http.StatusUnprocessableEntity,
		Body:   []byte(`{"message":"Reference does not exist"}`),
	})
	rest := newRESTWithMock(t, mock)
	body, resp, err := rest.Delete(context.Background(), "/repos/o/r/git/refs/heads/feature", nil)
	if err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if resp.StatusCode != http.StatusUnprocessableEntity || string(body) != `{"message":"Reference does not exist"}` {
		t.Errorf("status, body = %d, %s; want the 422 refusal", resp.StatusCode, body)
	}
	calls := mock.Calls()
	if len(calls) != 1 || calls[0].Method != http.MethodDelete || calls[0].Path != "/repos/o/r/git/refs/heads/feature" {
		t.Fatalf("calls = %+v, want one DELETE of the ref", calls)
	}
	if len(calls[0].Body) != 0 || calls[0].Header.Get("Authorization") != "token ghp_aaaaa" {
		t.Errorf("body = %q, Authorization = %q; want no body and the token", calls[0].Body, calls[0].Header.Get("Authorization"))
	}
}

// TestNewREST_RejectsMalformedBaseURL verifies an explicit
// github_api_rest that names no http(s) server is an input error at
// construction, so no request (and no token) is sent anywhere.
func TestNewREST_RejectsMalformedBaseURL(t *testing.T) {
	t.Parallel()
	for _, base := range []string{"/", "ghe.example/api/v3", "ftp://ghe.example", "https://", "http://[::1"} {
		_, err := githubapi.NewREST(config.NewToken("ghp_aaaaa"), base, httpx.Options{DisableRetries: true})
		var inputErr *xerrors.InputError
		if !errors.As(err, &inputErr) || inputErr.Field != "github_api_rest" {
			t.Errorf("NewREST(%q) err = %v, want a github_api_rest input error", base, err)
		}
	}
	for _, base := range []string{"https://ghe.example/api/v3", "http://localhost:8080/"} {
		if _, err := githubapi.NewREST(config.NewToken("ghp_aaaaa"), base, httpx.Options{DisableRetries: true}); err != nil {
			t.Errorf("NewREST(%q): %v", base, err)
		}
	}
}
