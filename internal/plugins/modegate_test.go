package plugins

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
)

func TestRequireMode(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		require  func(*PluginContext, string) (string, bool)
		repoMode bool
		wantSkip bool
	}{
		{"user-only plugin in repo mode skips", RequireUserMode, true, true},
		{"user-only plugin in user mode passes", RequireUserMode, false, false},
		{"repo-only plugin in user mode skips", RequireRepoMode, false, true},
		{"repo-only plugin in repo mode passes", RequireRepoMode, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pc := &PluginContext{Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Data: NewData()}
			if tc.repoMode {
				pc.Data.SetRepo(&Repo{Owner: "o", Name: "r"})
			}
			reason, skip := tc.require(pc, "x")
			if skip != tc.wantSkip {
				t.Fatalf("skip = %v, want %v", skip, tc.wantSkip)
			}
			if (reason != "") != tc.wantSkip {
				t.Fatalf("reason = %q, want non-empty only when skipped", reason)
			}
		})
	}
}

// profileProvider answers Profile with a fixed result; the embedded
// Provider is nil, so any other method panics.
type profileProvider struct {
	Provider
	profile *Profile
	err     error
}

func (stub profileProvider) Profile(context.Context) (*Profile, error) { return stub.profile, stub.err }

func TestIsOrganization(t *testing.T) {
	t.Parallel()
	tests := map[string]struct {
		provider Provider
		want     bool
		warns    bool
	}{
		"user": {provider: profileProvider{
			profile: &Profile{Kind: ProfileKindUser, User: &User{Login: "octocat"}},
		}},
		"organization": {provider: profileProvider{
			profile: &Profile{Kind: ProfileKindOrganization, Organization: &Organization{Login: "octo-org"}},
		}, want: true},
		"lookup error": {provider: profileProvider{err: errors.New("lookup failed")}, warns: true},
		"no provider":  {},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var logs strings.Builder
			logger := slog.New(slog.NewTextHandler(&logs, nil))
			if got := IsOrganization(context.Background(), tc.provider, logger); got != tc.want {
				t.Errorf("IsOrganization = %v, want %v", got, tc.want)
			}
			warned := strings.Contains(logs.String(), "level=WARN") && strings.Contains(logs.String(), "lookup failed")
			if warned != tc.warns {
				t.Errorf("warning logged = %v, want %v; logs: %s", warned, tc.warns, logs.String())
			}
		})
	}
}
