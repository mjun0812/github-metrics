package action

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/httpx"
)

func fakeRESTClient(t *testing.T, rest *fakeREST) *githubapi.REST {
	t.Helper()
	client, err := githubapi.NewREST(config.NewToken("ghp_mock_pat_valid"), "http://mock.localhost",
		httpx.Options{Transport: rest, DisableRetries: true})
	if err != nil {
		t.Fatal(err)
	}
	return client
}

// TestResolveLogin pins upstream's account for an empty user input:
// the token owner, else the repository owner, else an error. A user
// given is kept without asking for the token owner, and mocked data
// does not ask for it.
func TestResolveLogin(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		inv       Invocation
		userLogin string
		userBody  string
		status    int
		want      string
		wantErr   error
		wantCalls int
	}{
		{name: "token owner", inv: Invocation{RepoOwner: "octo-org"}, userLogin: "octocat", want: "octocat", wantCalls: 1},
		{name: "repository owner when the token cannot read its owner", inv: Invocation{RepoOwner: "octo-org"}, want: "octo-org", wantCalls: 1},
		{name: "repository owner when GET /user has no login", inv: Invocation{RepoOwner: "octo-org"}, userBody: `{"login":""}`, want: "octo-org", wantCalls: 1},
		{name: "repository owner when GET /user is not JSON", inv: Invocation{RepoOwner: "octo-org"}, userBody: `<html>`, want: "octo-org", wantCalls: 1},
		{name: "repository owner when GET /user fails", inv: Invocation{RepoOwner: "octo-org"}, userBody: `{"login":"octocat"}`, status: 404, want: "octo-org", wantCalls: 1},
		{name: "neither", inv: Invocation{}, wantErr: errLoginUnresolved, wantCalls: 1},
		{name: "user given", inv: Invocation{Login: "mona", RepoOwner: "octo-org"}, userLogin: "octocat", want: "mona"},
		{name: "mocked data", inv: Invocation{UseMockedData: true, RepoOwner: "octo-org"}, userLogin: "octocat", want: "octo-org"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rest := newFakeREST()
			rest.userLogin = tc.userLogin
			rest.userBody = tc.userBody
			rest.userStatus = tc.status
			inv := tc.inv
			err := resolveLogin(context.Background(), &inv, fakeRESTClient(t, rest))
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if inv.Login != tc.want {
				t.Errorf("Login = %q, want %q", inv.Login, tc.want)
			}
			if rest.userCalls != tc.wantCalls {
				t.Errorf("GET /user calls = %d, want %d", rest.userCalls, tc.wantCalls)
			}
		})
	}
}

// TestRunWith_AccountIsTokenOwner asserts a run without a user input
// renders the token owner, not GITHUB_ACTOR.
func TestRunWith_AccountIsTokenOwner(t *testing.T) {
	// Not parallel: it swaps the default logger.
	var logs bytes.Buffer
	oldDefault := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, nil)))
	t.Cleanup(func() { slog.SetDefault(oldDefault) })
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "github_output"))

	rest := newFakeREST()
	rest.userLogin = "octocat"
	err := runWith(context.Background(), runOptions{
		Env: []string{
			"GITHUB_REPOSITORY=octo-org/test-repo",
			"GITHUB_ACTOR=collaborator",
			"INPUT_TOKEN=ghp_mock_pat_valid",
			"INPUT_DRYRUN=yes",
			"INPUT_OUTPUT_ACTION=none",
			"INPUT_USE_MOCKED_DATA=false",
			"INPUT_COMBINED=yes",
		},
		Stderr:    io.Discard,
		OutputDir: t.TempDir(),
		BuildDeps: buildTestDeps(t, rest),
	})
	if err != nil {
		t.Fatalf("runWith: %v", err)
	}
	if !strings.Contains(logs.String(), `msg="GitHub account" login=octocat source="token owner"`) {
		t.Errorf("account not the token owner:\n%s", logs.String())
	}
}
