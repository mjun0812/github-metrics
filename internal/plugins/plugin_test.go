package plugins_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// fakePlugin implements plugins.Plugin for tests.
type fakePlugin struct {
	name string
	run  func(ctx context.Context, pc *plugins.PluginContext) (any, error)
}

func (f *fakePlugin) Name() string { return f.name }
func (f *fakePlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if f.run == nil {
		return nil, nil
	}
	return f.run(ctx, pc)
}

func resetRegistry(t *testing.T) {
	t.Helper()
	t.Cleanup(func() { plugins.Reset() })
	plugins.Reset()
}

func TestRegister_InvalidPanics(t *testing.T) {
	for name, register := range map[string]func(){
		"duplicate name": func() {
			plugins.Register(&fakePlugin{name: "alpha"})
			plugins.Register(&fakePlugin{name: "alpha"})
		},
		"empty name": func() { plugins.Register(&fakePlugin{name: ""}) },
	} {
		t.Run(name, func(t *testing.T) {
			resetRegistry(t)
			defer func() {
				if r := recover(); r == nil {
					t.Fatalf("expected panic")
				}
			}()
			register()
		})
	}
}

func TestEach_IteratesInSortedOrder(t *testing.T) {
	resetRegistry(t)

	for _, name := range []string{"charlie", "alpha", "bravo"} {
		plugins.Register(&fakePlugin{name: name})
	}
	var seen []string
	if err := plugins.Each(func(name string, _ plugins.Plugin) error {
		seen = append(seen, name)
		return nil
	}); err != nil {
		t.Fatalf("Each: %v", err)
	}
	want := []string{"alpha", "bravo", "charlie"}
	if len(seen) != len(want) {
		t.Fatalf("seen = %v, want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("seen[%d] = %q, want %q", i, seen[i], want[i])
		}
	}
}

// TestProfileWithContributions verifies a user profile carries the
// UserContributions user, while an organization profile and a Profile
// error pass through without fetching contributions, and that a
// contributions error comes with the profile without them.
func TestProfileWithContributions(t *testing.T) {
	t.Parallel()
	withTotals := &plugins.User{Login: "octocat", Commits: 7}
	errProfile := errors.New("profile failed")
	errContrib := errors.New("contributions failed")
	org := &plugins.Profile{Kind: plugins.ProfileKindOrganization, Organization: &plugins.Organization{Login: "octo-org"}}

	cases := []struct {
		name        string
		profile     *plugins.Profile
		profileErr  error
		contribErr  error
		wantCommits int
		wantKind    plugins.ProfileKind
		wantErr     error
		wantContrib int
	}{
		{"user", &plugins.Profile{Kind: plugins.ProfileKindUser, User: &plugins.User{Login: "octocat"}}, nil, nil, 7, plugins.ProfileKindUser, nil, 1},
		{"organization", org, nil, nil, 0, plugins.ProfileKindOrganization, nil, 0},
		{"profile error", nil, errProfile, nil, 0, "", errProfile, 0},
		{"contributions error", &plugins.Profile{Kind: plugins.ProfileKindUser, User: &plugins.User{Login: "octocat"}}, nil, errContrib, 0, plugins.ProfileKindUser, errContrib, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			contribCalls := 0
			m := dataprovidertest.NewCountingMock()
			m.ProfileFn = func(context.Context) (*plugins.Profile, error) { return tc.profile, tc.profileErr }
			m.UserContributionsFn = func(context.Context) (*plugins.User, error) {
				contribCalls++
				if tc.contribErr != nil {
					return nil, tc.contribErr
				}
				return withTotals, nil
			}
			got, err := plugins.ProfileWithContributions(context.Background(), m)
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("err = %v, want %v", err, tc.wantErr)
			}
			if contribCalls != tc.wantContrib {
				t.Errorf("UserContributions calls = %d, want %d", contribCalls, tc.wantContrib)
			}
			if tc.profileErr != nil {
				if got != nil {
					t.Errorf("profile = %+v, want nil", got)
				}
				return
			}
			if got.Kind != tc.wantKind {
				t.Errorf("Kind = %q, want %q", got.Kind, tc.wantKind)
			}
			if tc.wantKind == plugins.ProfileKindUser && got.User.Commits != tc.wantCommits {
				t.Errorf("Commits = %d, want %d", got.User.Commits, tc.wantCommits)
			}
			if tc.wantKind == plugins.ProfileKindOrganization && got != org {
				t.Errorf("organization profile = %+v, want it passed through unchanged", got)
			}
		})
	}
}
