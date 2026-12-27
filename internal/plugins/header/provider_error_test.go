package header_test

import (
	"context"
	"errors"
	"testing"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/header"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// TestHeader_ProviderErrorRecordedOnData verifies a plugin-local Provider
// failure is threaded onto the shared Data accumulator (#781) so
// engine.collectPluginErrors surfaces it in the run log and honours
// plugins_errors_fatal, instead of it living only on Result.Error.
func TestHeader_ProviderErrorRecordedOnData(t *testing.T) {
	sentinel := errors.New("resource limit")
	mock := dataprovidertest.NewCountingMock()
	mock.ProfileFn = func(context.Context) (*plugins.Profile, error) { return nil, sentinel }

	pc := mocks.NewPluginContext(t, mocks.WithInputs(map[string]any{
		"user":          "octocat",
		"chrome_header": "yes",
	}))
	pc.Provider = mock

	got, err := header.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run must not propagate plugin-local errors, got %v", err)
	}
	r := got.(*header.Result)
	if !errors.Is(r.Error, sentinel) {
		t.Errorf("Result.Error = %v, want wraps sentinel", r.Error)
	}
	errs := pc.Data.SnapshotErrors()
	var retryable *xerrors.RetryableError
	if len(errs) != 1 || !errors.Is(errs[0], sentinel) || !errors.As(errs[0], &retryable) {
		t.Errorf("Data.SnapshotErrors() = %v, want one retryable entry wrapping sentinel", errs)
	}
}

// TestHeader_FetchesOnlyContributedTo verifies the header fills the one
// contribution total it shows, ContributedTo, without fetching the
// others through UserContributions.
func TestHeader_FetchesOnlyContributedTo(t *testing.T) {
	mock := dataprovidertest.NewCountingMock()
	mock.ContributedToFn = func(context.Context) (int, error) { return 42, nil }
	mock.UserContributionsFn = func(context.Context) (*plugins.User, error) {
		t.Error("UserContributions must not be called")
		return nil, errors.New("unexpected")
	}

	pc := mocks.NewPluginContext(t, mocks.WithInputs(map[string]any{
		"user":          "octocat",
		"chrome_header": "yes",
	}))
	pc.Provider = mock

	got, err := header.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	r := got.(*header.Result)
	if r.Error != nil {
		t.Fatalf("Result.Error = %v", r.Error)
	}
	if n := r.Profile.User.ContributedTo; n != 42 {
		t.Errorf("ContributedTo = %d, want 42", n)
	}
}

// TestHeader_OrganizationSkipsCommitCalendar verifies the header does not
// request the user-scoped commit calendar for an organization profile,
// so an organization render records no calendar error.
func TestHeader_OrganizationSkipsCommitCalendar(t *testing.T) {
	mock := dataprovidertest.NewCountingMock()
	mock.ProfileFn = func(context.Context) (*plugins.Profile, error) {
		return &plugins.Profile{
			Kind:         plugins.ProfileKindOrganization,
			Organization: &plugins.Organization{Login: "octo-org"},
		}, nil
	}
	calls := 0
	mock.CommitCalendarFn = func(context.Context) (*plugins.ContributionCalendar, error) {
		calls++
		return nil, errors.New("user not found")
	}

	pc := mocks.NewPluginContext(t, mocks.WithInputs(map[string]any{
		"user":          "octo-org",
		"chrome_header": "yes",
	}))
	pc.Provider = mock

	got, err := header.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	result := got.(*header.Result)
	if calls != 0 {
		t.Errorf("CommitCalendar called %d times, want 0 for an organization", calls)
	}
	if result.Error != nil || result.CommitCalendar != nil {
		t.Errorf("Result = {Error: %v, CommitCalendar: %v}, want both nil", result.Error, result.CommitCalendar)
	}
	if errs := pc.Data.SnapshotErrors(); len(errs) != 0 {
		t.Errorf("Data.SnapshotErrors() = %v, want none", errs)
	}
	if result.Profile == nil || result.Profile.Organization == nil {
		t.Errorf("Result.Profile = %+v, want the organization profile", result.Profile)
	}
}
