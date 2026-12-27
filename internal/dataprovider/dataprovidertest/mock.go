// Package dataprovidertest provides test-only helpers for the
// dataprovider package. Keeping these types in a sub-package that no
// production code imports ensures they are not linked into release
// binaries, even though they need to be reused from _test.go files
// across multiple plugin packages (which prevents them from living in
// a single _test.go file).
package dataprovidertest

import (
	"context"
	"errors"
	"slices"
	"sync"

	"github.com/mjun0812/github-metrics/internal/githubhtml"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// CountingMock implements plugins.Provider for plugin unit tests.
//
// All methods return zero-value non-error responses by default. Use the
// setter fields to override individual return values for plugins that
// branch on the returned data.
type CountingMock struct {
	// Optional overrides. nil means return a zero-value non-error result.
	ProfileFn             func(ctx context.Context) (*plugins.Profile, error)
	UserFn                func(ctx context.Context) (*plugins.User, error)
	UserContributionsFn   func(ctx context.Context) (*plugins.User, error)
	CachedUserContribFn   func() (*plugins.User, bool)
	ContributedToFn       func(ctx context.Context) (int, error)
	CachedContribToFn     func() (int, bool)
	PublicOrganizationsFn func(ctx context.Context) ([]string, error)
	OrganizationFn        func(ctx context.Context) (*plugins.Organization, error)
	RepositoriesFn        func(ctx context.Context) ([]plugins.Repository, error)
	ProfilePageFn         func(ctx context.Context) (*githubhtml.ProfilePage, error)
	CachedProfilePageFn   func() (*githubhtml.ProfilePage, bool)
	AdvisoryCreditsFn     func(ctx context.Context) (*githubhtml.AdvisoryCredits, error)
	StarredTopicsFn       func(ctx context.Context, sort string) ([]githubhtml.Topic, error)
	// AllRepositoriesFn defaults to Repositories.
	AllRepositoriesFn         func(ctx context.Context) ([]plugins.Repository, error)
	RepositorySummaryFn       func(ctx context.Context) (*plugins.ComputedRepositories, error)
	CommitCalendarFn          func(ctx context.Context) (*plugins.ContributionCalendar, error)
	CachedCalendarFn          func() (*plugins.ContributionCalendar, bool)
	RepoFn                    func(ctx context.Context) (*plugins.Repo, error)
	EventsFn                  func(ctx context.Context, limit int) ([]plugins.Event, error)
	CachedEventsFn            func() ([]plugins.Event, bool)
	CommitFilesFn             func(ctx context.Context, repo plugins.EventRepo, sha string) ([]plugins.ChangedFile, error)
	PushFilesFn               func(ctx context.Context, push plugins.Event) ([]plugins.ChangedFile, int, error)
	ContributedRepositoriesFn func(ctx context.Context, limit int) ([]plugins.Repository, error)
	CloneHiddenFn             func(ctx context.Context, hidden *plugins.HiddenRepository, dst string, clone plugins.CloneFunc) (string, error)

	deferredMu sync.Mutex
	deferred   []plugins.Fixup
}

// NewCountingMock returns a CountingMock with all optional overrides unset.
func NewCountingMock() *CountingMock {
	return &CountingMock{}
}

// Profile implements plugins.Provider.
func (m *CountingMock) Profile(ctx context.Context) (*plugins.Profile, error) {
	if m.ProfileFn != nil {
		return m.ProfileFn(ctx)
	}
	// Return a stub user profile so plugins that branch on nil can proceed.
	return &plugins.Profile{
		Kind: plugins.ProfileKindUser,
		User: &plugins.User{Login: "testuser"},
	}, nil
}

// User implements plugins.Provider.
func (m *CountingMock) User(ctx context.Context) (*plugins.User, error) {
	if m.UserFn != nil {
		return m.UserFn(ctx)
	}
	return &plugins.User{Login: "testuser"}, nil
}

// UserContributions implements plugins.Provider. Unless overridden it
// returns the user from Profile.
func (m *CountingMock) UserContributions(ctx context.Context) (*plugins.User, error) {
	if m.UserContributionsFn != nil {
		return m.UserContributionsFn(ctx)
	}
	prof, err := m.Profile(ctx)
	if err != nil || prof == nil {
		return nil, err
	}
	return prof.User, nil
}

// CachedUserContributions implements plugins.Provider. Unless
// overridden it reports nothing cached.
func (m *CountingMock) CachedUserContributions() (*plugins.User, bool) {
	if m.CachedUserContribFn != nil {
		return m.CachedUserContribFn()
	}
	return nil, false
}

// ContributedTo implements plugins.Provider. Unless overridden it
// returns the ContributedTo of the user from Profile.
func (m *CountingMock) ContributedTo(ctx context.Context) (int, error) {
	if m.ContributedToFn != nil {
		return m.ContributedToFn(ctx)
	}
	prof, err := m.Profile(ctx)
	if err != nil || prof == nil || prof.User == nil {
		return 0, err
	}
	return prof.User.ContributedTo, nil
}

// CachedContributedTo implements plugins.Provider. Unless overridden it
// reports nothing cached.
func (m *CountingMock) CachedContributedTo() (int, bool) {
	if m.CachedContribToFn != nil {
		return m.CachedContribToFn()
	}
	return 0, false
}

// ProfilePage implements plugins.Provider. Unless overridden it returns
// a page that shows nothing.
func (m *CountingMock) ProfilePage(ctx context.Context) (*githubhtml.ProfilePage, error) {
	if m.ProfilePageFn != nil {
		return m.ProfilePageFn(ctx)
	}
	return &githubhtml.ProfilePage{}, nil
}

// AdvisoryCredits implements plugins.Provider. Unless overridden it
// returns no credits.
func (m *CountingMock) AdvisoryCredits(ctx context.Context) (*githubhtml.AdvisoryCredits, error) {
	if m.AdvisoryCreditsFn != nil {
		return m.AdvisoryCreditsFn(ctx)
	}
	return &githubhtml.AdvisoryCredits{}, nil
}

// StarredTopics implements plugins.Provider.
func (m *CountingMock) StarredTopics(ctx context.Context, sort string) ([]githubhtml.Topic, error) {
	if m.StarredTopicsFn != nil {
		return m.StarredTopicsFn(ctx, sort)
	}
	return []githubhtml.Topic{}, nil
}

// CachedProfilePage implements plugins.Provider. Unless overridden it
// reports nothing cached.
func (m *CountingMock) CachedProfilePage() (*githubhtml.ProfilePage, bool) {
	if m.CachedProfilePageFn != nil {
		return m.CachedProfilePageFn()
	}
	return nil, false
}

// PublicOrganizations implements plugins.Provider.
func (m *CountingMock) PublicOrganizations(ctx context.Context) ([]string, error) {
	if m.PublicOrganizationsFn != nil {
		return m.PublicOrganizationsFn(ctx)
	}
	return []string{}, nil
}

// Organization implements plugins.Provider.
func (m *CountingMock) Organization(ctx context.Context) (*plugins.Organization, error) {
	if m.OrganizationFn != nil {
		return m.OrganizationFn(ctx)
	}
	return &plugins.Organization{Login: "testorg"}, nil
}

// Repositories implements plugins.Provider.
func (m *CountingMock) Repositories(ctx context.Context) ([]plugins.Repository, error) {
	if m.RepositoriesFn != nil {
		return m.RepositoriesFn(ctx)
	}
	return []plugins.Repository{}, nil
}

// AllRepositories implements plugins.Provider.
func (m *CountingMock) AllRepositories(ctx context.Context) ([]plugins.Repository, error) {
	if m.AllRepositoriesFn != nil {
		return m.AllRepositoriesFn(ctx)
	}
	return m.Repositories(ctx)
}

// RefineRepositorySummary implements plugins.Provider: it does nothing,
// as the mock's summary has no fixups.
func (m *CountingMock) RefineRepositorySummary(context.Context) {}

// RepositorySummary implements plugins.Provider.
func (m *CountingMock) RepositorySummary(ctx context.Context) (*plugins.ComputedRepositories, error) {
	if m.RepositorySummaryFn != nil {
		return m.RepositorySummaryFn(ctx)
	}
	return &plugins.ComputedRepositories{}, nil
}

// CachedCommitCalendar implements plugins.Provider. Unless overridden
// it reports nothing cached.
func (m *CountingMock) CachedCommitCalendar() (*plugins.ContributionCalendar, bool) {
	if m.CachedCalendarFn != nil {
		return m.CachedCalendarFn()
	}
	return nil, false
}

// CachedEvents implements plugins.Provider. Unless overridden it
// reports nothing cached.
func (m *CountingMock) CachedEvents() ([]plugins.Event, bool) {
	if m.CachedEventsFn != nil {
		return m.CachedEventsFn()
	}
	return nil, false
}

// CommitCalendar implements plugins.Provider.
func (m *CountingMock) CommitCalendar(ctx context.Context) (*plugins.ContributionCalendar, error) {
	if m.CommitCalendarFn != nil {
		return m.CommitCalendarFn(ctx)
	}
	return &plugins.ContributionCalendar{}, nil
}

// Repo implements plugins.Provider.
func (m *CountingMock) Repo(ctx context.Context) (*plugins.Repo, error) {
	if m.RepoFn != nil {
		return m.RepoFn(ctx)
	}
	return nil, nil
}

// Events implements plugins.Provider.
func (m *CountingMock) Events(ctx context.Context, limit int) ([]plugins.Event, error) {
	if m.EventsFn != nil {
		return m.EventsFn(ctx, limit)
	}
	return []plugins.Event{}, nil
}

// CommitFiles implements plugins.Provider.
func (m *CountingMock) CommitFiles(ctx context.Context, repo plugins.EventRepo, sha string) ([]plugins.ChangedFile, error) {
	if m.CommitFilesFn != nil {
		return m.CommitFilesFn(ctx, repo, sha)
	}
	return nil, nil
}

// PushFiles implements plugins.Provider.
func (m *CountingMock) PushFiles(ctx context.Context, push plugins.Event) ([]plugins.ChangedFile, int, error) {
	if m.PushFilesFn != nil {
		return m.PushFilesFn(ctx, push)
	}
	return nil, 0, nil
}

// ContributedRepositories implements plugins.Provider.
func (m *CountingMock) ContributedRepositories(ctx context.Context, limit int) ([]plugins.Repository, error) {
	if m.ContributedRepositoriesFn != nil {
		return m.ContributedRepositoriesFn(ctx, limit)
	}
	return nil, nil
}

// CloneHidden implements plugins.Provider.
func (m *CountingMock) CloneHidden(ctx context.Context, hidden *plugins.HiddenRepository, dst string, clone plugins.CloneFunc) (string, error) {
	if m.CloneHiddenFn != nil {
		return m.CloneHiddenFn(ctx, hidden, dst, clone)
	}
	return "", errors.New("dataprovidertest: CloneHidden not configured")
}

// Defer implements plugins.Provider: it queues fixup for RunDeferred.
func (m *CountingMock) Defer(fixup plugins.Fixup) {
	m.deferredMu.Lock()
	defer m.deferredMu.Unlock()
	m.deferred = append(m.deferred, fixup)
}

// RunDeferred runs the fixups Defer queued for format, also those they
// queue, by stage then in queue order, as the dataprovider's
// RunDeferred does.
func (m *CountingMock) RunDeferred(ctx context.Context, format string) {
	for {
		m.deferredMu.Lock()
		fixup, ok := plugins.NextFixup(&m.deferred)
		m.deferredMu.Unlock()
		if !ok {
			return
		}
		if len(fixup.Formats) == 0 || slices.Contains(fixup.Formats, format) {
			fixup.Run(ctx)
		}
	}
}

// FromData returns a CountingMock that answers from data, read at call
// time: an organization profile and Organization from
// data.Organization when it is set, else a user profile from
// data.User; User from data.User; Repositories from
// data.Computed.RepositoryList; AllRepositories from
// data.Computed.AllRepositoryList when it is set, else from
// Repositories; RepositorySummary from data.Computed.Repositories; and
// CommitCalendar from data.Computed.ContributionCalendar. It suits
// tests that build their inputs on a plugins.Data.
func FromData(data *plugins.Data) *CountingMock {
	mock := NewCountingMock()
	mock.ProfileFn = func(context.Context) (*plugins.Profile, error) {
		if data.Organization != nil {
			return &plugins.Profile{Kind: plugins.ProfileKindOrganization, Organization: data.Organization}, nil
		}
		return &plugins.Profile{Kind: plugins.ProfileKindUser, User: data.User}, nil
	}
	mock.UserFn = func(context.Context) (*plugins.User, error) {
		return data.User, nil
	}
	mock.OrganizationFn = func(context.Context) (*plugins.Organization, error) {
		return data.Organization, nil
	}
	mock.RepositoriesFn = func(context.Context) ([]plugins.Repository, error) {
		return data.Computed.RepositoryList, nil
	}
	mock.AllRepositoriesFn = func(context.Context) ([]plugins.Repository, error) {
		if data.Computed.AllRepositoryList != nil {
			return data.Computed.AllRepositoryList, nil
		}
		return data.Computed.RepositoryList, nil
	}
	mock.RepositorySummaryFn = func(context.Context) (*plugins.ComputedRepositories, error) {
		summary := data.Computed.Repositories
		return &summary, nil
	}
	mock.CommitCalendarFn = func(context.Context) (*plugins.ContributionCalendar, error) {
		return data.Computed.ContributionCalendar, nil
	}
	return mock
}
