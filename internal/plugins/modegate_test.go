package plugins

import (
	"context"
	"errors"
	"io"
	"log/slog"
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
	lookupErr := errors.New("lookup failed")
	tests := map[string]struct {
		pc      *PluginContext
		want    bool
		wantErr error
	}{
		"user": {pc: &PluginContext{Provider: profileProvider{
			profile: &Profile{Kind: ProfileKindUser, User: &User{Login: "octocat"}},
		}}},
		"organization": {pc: &PluginContext{Provider: profileProvider{
			profile: &Profile{Kind: ProfileKindOrganization, Organization: &Organization{Login: "octo-org"}},
		}}, want: true},
		"lookup error": {pc: &PluginContext{Provider: profileProvider{err: lookupErr}}, wantErr: lookupErr},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			got, err := IsOrganization(context.Background(), tc.pc)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Errorf("IsOrganization = %v, want %v", got, tc.want)
			}
		})
	}
}
