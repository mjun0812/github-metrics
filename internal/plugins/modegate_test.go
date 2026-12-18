package plugins

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestRequireMode(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name       string
		require    func(*PluginContext, string) (string, bool)
		repoMode   bool
		wantReason string
	}{
		{"user-only plugin in repo mode skips", RequireUserMode, true, SkipReasonRepository},
		{"user-only plugin in user mode passes", RequireUserMode, false, ""},
		{"repo-only plugin in user mode skips", RequireRepoMode, false, SkipReasonNotRepository},
		{"repo-only plugin in repo mode passes", RequireRepoMode, true, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var logs strings.Builder
			pc := &PluginContext{Logger: slog.New(slog.NewTextHandler(&logs, nil)), Data: NewData(), Now: time.Now}
			if tc.repoMode {
				pc.Data.SetRepo(&Repo{Owner: "o", Name: "r"})
			}
			reason, skip := tc.require(pc, "x")
			if skip != (tc.wantReason != "") || reason != tc.wantReason {
				t.Fatalf("require = %q, %v; want %q", reason, skip, tc.wantReason)
			}
			// A skip warns once with its reason; a pass logs nothing.
			if skip && !strings.Contains(logs.String(), "level=WARN msg=\""+tc.wantReason+"\"") {
				t.Errorf("no warning for the skip: %s", logs.String())
			}
			if !skip && logs.Len() != 0 {
				t.Errorf("logged for a pass: %s", logs.String())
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

func TestRequireUserAccount(t *testing.T) {
	t.Parallel()
	user := profileProvider{profile: &Profile{Kind: ProfileKindUser, User: &User{Login: "octocat"}}}
	org := profileProvider{profile: &Profile{Kind: ProfileKindOrganization, Organization: &Organization{Login: "octo-org"}}}
	tests := map[string]struct {
		provider   Provider
		wantReason string
	}{
		"user":         {provider: user},
		"organization": {provider: org, wantReason: SkipReasonOrganization},
		"no provider":  {},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var logs strings.Builder
			pc := &PluginContext{Logger: slog.New(slog.NewTextHandler(&logs, nil)), Data: NewData(), Provider: tc.provider, Now: time.Now}
			reason, skip := RequireUserAccount(context.Background(), pc, "x")
			if skip != (tc.wantReason != "") || reason != tc.wantReason {
				t.Fatalf("RequireUserAccount = %q, %v; want %q", reason, skip, tc.wantReason)
			}
			// A skip warns once with its reason; a pass logs nothing.
			if skip && !strings.Contains(logs.String(), "level=WARN msg=\""+tc.wantReason+"\"") {
				t.Errorf("no warning for the skip: %s", logs.String())
			}
			if !skip && logs.Len() != 0 {
				t.Errorf("logged for a pass: %s", logs.String())
			}
		})
	}
}
