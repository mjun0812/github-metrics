package header_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/githubhtml"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/header"
	"github.com/mjun0812/github-metrics/internal/templates"
	"github.com/mjun0812/github-metrics/internal/testutil/mocks"
)

// providerStub is a hand-rolled plugins.Provider double scoped to the
// BasePartial tests. The shared dataprovidertest.CountingMock is not
// used here because BasePartial only exercises Profile + CommitCalendar
// and the per-call error injection these tests need is more direct
// with a stub.
type providerStub struct {
	profile    *plugins.Profile
	profileErr error
	cal        *plugins.ContributionCalendar
	calErr     error
}

func (p *providerStub) Profile(context.Context) (*plugins.Profile, error) {
	return p.profile, p.profileErr
}

func (p *providerStub) CommitCalendar(context.Context) (*plugins.ContributionCalendar, error) {
	return p.cal, p.calErr
}

func (p *providerStub) User(context.Context) (*plugins.User, error) { return nil, nil }

func (p *providerStub) UserContributions(context.Context) (*plugins.User, error) {
	if p.profile == nil {
		return nil, p.profileErr
	}
	return p.profile.User, p.profileErr
}

func (p *providerStub) CachedUserContributions() (*plugins.User, bool) { return nil, false }

func (p *providerStub) CachedContributedTo() (int, bool) { return 0, false }

func (p *providerStub) ProfilePage(context.Context) (*githubhtml.ProfilePage, error) {
	return &githubhtml.ProfilePage{}, nil
}

func (p *providerStub) AdvisoryCredits(context.Context) (*githubhtml.AdvisoryCredits, error) {
	return &githubhtml.AdvisoryCredits{}, nil
}

func (p *providerStub) StarredTopics(context.Context, string) ([]githubhtml.Topic, error) {
	return nil, nil
}

func (p *providerStub) CachedProfilePage() (*githubhtml.ProfilePage, bool) { return nil, false }

func (p *providerStub) PublicOrganizations(context.Context) ([]string, error) {
	return nil, nil
}

func (p *providerStub) CachedEvents() ([]plugins.Event, bool) { return nil, false }

func (p *providerStub) CachedCommitCalendar() (*plugins.ContributionCalendar, bool) {
	return nil, false
}

func (p *providerStub) ContributedTo(context.Context) (int, error) {
	if p.profile == nil || p.profile.User == nil {
		return 0, p.profileErr
	}
	return p.profile.User.ContributedTo, p.profileErr
}

func (p *providerStub) Organization(context.Context) (*plugins.Organization, error) {
	return nil, nil
}

func (p *providerStub) Repositories(context.Context) ([]plugins.Repository, error) { return nil, nil }

func (p *providerStub) AllRepositories(context.Context) ([]plugins.Repository, error) {
	return nil, nil
}

func (p *providerStub) RepositorySummary(context.Context) (*plugins.ComputedRepositories, error) {
	return nil, nil
}
func (p *providerStub) Repo(context.Context) (*plugins.Repo, error) { return nil, nil }

func (p *providerStub) Events(context.Context, int) ([]plugins.Event, error) { return nil, nil }

func (p *providerStub) CommitFiles(context.Context, plugins.EventRepo, string) ([]plugins.ChangedFile, error) {
	return nil, nil
}

func (p *providerStub) PushFiles(context.Context, plugins.Event) ([]plugins.ChangedFile, int, error) {
	return nil, 0, nil
}

func (p *providerStub) ContributedRepositories(context.Context, int) ([]plugins.Repository, error) {
	return nil, nil
}

func (p *providerStub) CloneHidden(context.Context, *plugins.HiddenRepository, string, plugins.CloneFunc) (string, error) {
	return "", nil
}

func (p *providerStub) Defer(plugins.Fixup) {}

func (p *providerStub) RefineRepositorySummary(context.Context) {}

// newPC returns a minimal PartialContext seeded with the given Data.
func newPC(d *plugins.Data) *templates.PartialContext {
	return &templates.PartialContext{Data: d, Provider: dataprovidertest.FromData(d), Now: time.Now}
}

// putResult writes a *header.Result under data.Plugins[header.Name] so
// header.Partial sees it on lookup.
func putResult(d *plugins.Data, r *header.Result) {
	d.SetPlugin(header.Name, r)
}

// TestPartial_EmptyWithoutIdentity — the partial renders nothing when the
// plugin entry or profile is missing, or when the user / organization has
// neither login nor name.
func TestPartial_EmptyWithoutIdentity(t *testing.T) {
	t.Parallel()
	for name, res := range map[string]*header.Result{
		"missing plugin entry": nil,
		"nil profile":          {},
		"empty user": {Profile: &plugins.Profile{
			Kind: plugins.ProfileKindUser,
			User: &plugins.User{},
		}},
		"nil organization": {Profile: &plugins.Profile{Kind: plugins.ProfileKindOrganization}},
		"empty organization": {Profile: &plugins.Profile{
			Kind:         plugins.ProfileKindOrganization,
			Organization: &plugins.Organization{},
		}},
	} {
		d := plugins.NewData()
		if res != nil {
			putResult(d, res)
		}
		got, _, err := header.Partial(context.Background(), newPC(d))
		if err != nil || got != "" {
			t.Errorf("%s: Partial = %q, %v; want \"\", nil", name, got, err)
		}
	}
}

// TestPartial_UserPopulatedEscapesName verifies the user-mode header
// emits <g data-section="header">, escapes the display name, and
// inlines the avatar URL.
func TestPartial_UserPopulatedEscapesName(t *testing.T) {
	t.Parallel()
	d := plugins.NewData()
	putResult(d, &header.Result{
		Profile: &plugins.Profile{
			Kind: plugins.ProfileKindUser,
			User: &plugins.User{
				Login:     "octocat",
				Name:      "<Octo & cat>",
				AvatarURL: "https://example/x.png",
			},
		},
	})
	got, _, err := header.Partial(context.Background(), newPC(d))
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	for _, want := range []string{
		`data-section="header"`,
		"&lt;Octo &amp; cat&gt;",
		`href="https://example/x.png"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in output: %s", want, got)
		}
	}
}

// TestPartial_UserCountersAndAge anchors the joined / followers /
// following / contributed-to rows together with a 14-day calendar.
func TestPartial_UserCountersAndAge(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC))

	// Build a 14-day calendar so the mini calendar emits a non-empty row.
	week := plugins.ContributionWeek{
		Days: []plugins.ContributionDay{
			{Date: "2026-01-01", ContributionCount: 1, Color: "#196127"},
			{Date: "2026-01-02", ContributionCount: 2, Color: "#196127"},
			{Date: "2026-01-03", ContributionCount: 0, Color: "#ebedf0"},
			{Date: "2026-01-04", ContributionCount: 3, Color: "#196127"},
			{Date: "2026-01-05", ContributionCount: 4, Color: "#196127"},
			{Date: "2026-01-06", ContributionCount: 5, Color: "#196127"},
			{Date: "2026-01-07", ContributionCount: 6, Color: "#196127"},
		},
	}
	cal := &plugins.ContributionCalendar{Weeks: []plugins.ContributionWeek{week, week}}

	d := plugins.NewData()
	putResult(d, &header.Result{
		Profile: &plugins.Profile{
			Kind: plugins.ProfileKindUser,
			User: &plugins.User{
				Login:         "octocat",
				Name:          "Octo",
				AvatarURL:     "https://example/x.png",
				CreatedAt:     time.Date(2008, 1, 14, 4, 33, 35, 0, time.UTC),
				Followers:     1555,
				Following:     617,
				ContributedTo: 42,
			},
		},
		CommitCalendar: cal,
	})

	pc := newPC(d)
	pc.Now = clock
	got, _, err := header.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	for _, want := range []string{
		`data-block="header-counters"`,
		"Joined GitHub 18 years ago",
		"Followed by 1.6k users",
		"Contributed to 42 repositories",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in output: %s", want, got)
		}
	}
	// Following lives in the base community stats, not the header.
	if strings.Contains(got, "Following") {
		t.Errorf("header must not render Following: %s", got)
	}
}

// TestPartial_ContributedToSingular checks the singular noun form.
func TestPartial_ContributedToSingular(t *testing.T) {
	t.Parallel()
	d := plugins.NewData()
	putResult(d, &header.Result{
		Profile: &plugins.Profile{
			Kind: plugins.ProfileKindUser,
			User: &plugins.User{
				Login:         "octocat",
				ContributedTo: 1,
			},
		},
	})
	got, _, err := header.Partial(context.Background(), newPC(d))
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	if !strings.Contains(got, "Contributed to 1 repository") {
		t.Errorf("expected singular 'repository', got: %s", got)
	}
}

// TestPartial_HidesZeroCounters confirms zero followers / following /
// contributed-to do not surface rows.
func TestPartial_HidesZeroCounters(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC))

	d := plugins.NewData()
	putResult(d, &header.Result{
		Profile: &plugins.Profile{
			Kind: plugins.ProfileKindUser,
			User: &plugins.User{
				Login:     "freshie",
				CreatedAt: time.Date(2025, 11, 14, 0, 0, 0, 0, time.UTC),
			},
		},
	})
	pc := newPC(d)
	pc.Now = clock
	got, _, err := header.Partial(context.Background(), pc)
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	if !strings.Contains(got, "Joined GitHub 2 months ago") {
		t.Errorf("missing Joined GitHub label: %s", got)
	}
	for _, hidden := range []string{"Followed by", "Following ", "Contributed to"} {
		if strings.Contains(got, hidden) {
			t.Errorf("zero counter should be hidden but found %q: %s", hidden, got)
		}
	}
}

// TestPartial_OrgRenders verifies the organization branch emits the
// header section with name + avatar.
func TestPartial_OrgRenders(t *testing.T) {
	t.Parallel()
	d := plugins.NewData()
	putResult(d, &header.Result{
		Profile: &plugins.Profile{
			Kind: plugins.ProfileKindOrganization,
			Organization: &plugins.Organization{
				Login:     "octolabs",
				Name:      "Octo Labs",
				AvatarURL: "https://example/org.png",
			},
		},
	})
	got, _, err := header.Partial(context.Background(), newPC(d))
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	for _, want := range []string{
		`data-section="header"`,
		">Octo Labs</text>",
		`href="https://example/org.png"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in org output: %s", want, got)
		}
	}
	// Org branch never emits the counter row.
	if strings.Contains(got, `data-block="header-counters"`) {
		t.Errorf("org header should not emit counters block: %s", got)
	}
}

// TestBasePartial_ChromeHeaderGate (#640) verifies that BasePartial
// returns ("", nil) when `chrome_header` is off and another `chrome_*`
// key is declared. A populated plugin Result + Provider must not
// bypass the gate.
func TestBasePartial_ChromeHeaderGate(t *testing.T) {
	t.Parallel()
	d := plugins.NewData()
	putResult(d, &header.Result{
		Profile: &plugins.Profile{
			Kind: plugins.ProfileKindUser,
			User: &plugins.User{Login: "octocat", Name: "Octo"},
		},
	})
	pc := &templates.PartialContext{
		Data:     d,
		Provider: dataprovidertest.FromData(d),
		Inputs:   map[string]any{"chrome_metadata": "yes"},
		Now:      time.Now,
	}
	got, _, err := header.BasePartial(context.Background(), pc)
	if err != nil || got != "" {
		t.Fatalf("BasePartial(no chrome_header) = %q, %v; want \"\", nil", got, err)
	}
}

// TestBasePartial_LegacyPluginBaseEnables verifies the v2 compat path:
// `plugin_base=yes` alone (no chrome_* declared) still pulls the
// identity card in.
func TestBasePartial_LegacyPluginBaseEnables(t *testing.T) {
	t.Parallel()
	d := plugins.NewData()
	putResult(d, &header.Result{
		Profile: &plugins.Profile{
			Kind: plugins.ProfileKindUser,
			User: &plugins.User{Login: "octocat", Name: "Octo"},
		},
	})
	pc := &templates.PartialContext{
		Data:     d,
		Provider: dataprovidertest.FromData(d),
		Inputs:   map[string]any{"plugin_base": "yes"},
		Now:      time.Now,
	}
	got, _, err := header.BasePartial(context.Background(), pc)
	if err != nil {
		t.Fatalf("BasePartial: %v", err)
	}
	if !strings.Contains(got, `data-section="header"`) {
		t.Errorf("legacy plugin_base=yes should render header; got:\n%s", got)
	}
}

// TestBasePartial_UsesPluginResult mirrors the plugin-result entry of
// Partial: when data.Plugins["header"] is populated, BasePartial
// reuses it instead of touching the Provider.
func TestBasePartial_UsesPluginResult(t *testing.T) {
	t.Parallel()
	d := plugins.NewData()
	putResult(d, &header.Result{
		Profile: &plugins.Profile{
			Kind: plugins.ProfileKindUser,
			User: &plugins.User{
				Login:     "octocat",
				Name:      "Octo",
				AvatarURL: "https://example/x.png",
			},
		},
	})
	// Provider would panic if consulted (nil method bodies on the
	// stub return nil errors, so a sentinel is the clearest signal).
	prov := &providerStub{profileErr: errors.New("must not be called")}
	pc := &templates.PartialContext{
		Data:     d,
		Provider: prov,
		Inputs:   map[string]any{"chrome_header": "yes"},
		Now:      time.Now,
	}
	got, _, err := header.BasePartial(context.Background(), pc)
	if err != nil {
		t.Fatalf("BasePartial: %v", err)
	}
	for _, want := range []string{
		`data-section="header"`,
		`>Octo</text>`,
		`href="https://example/x.png"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in output: %s", want, got)
		}
	}
}

// TestBasePartial_LazyFetchSuccess exercises the Provider path: no
// plugin Result published, so BasePartial calls Profile and
// CommitCalendar via the Provider.
func TestBasePartial_LazyFetchSuccess(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC))

	week := plugins.ContributionWeek{
		Days: []plugins.ContributionDay{
			{Date: "2026-01-07", ContributionCount: 1, Color: "#196127"},
		},
	}
	prov := &providerStub{
		profile: &plugins.Profile{
			Kind: plugins.ProfileKindUser,
			User: &plugins.User{
				Login:     "octocat",
				Name:      "Octo",
				AvatarURL: "https://example/x.png",
				CreatedAt: time.Date(2008, 1, 14, 0, 0, 0, 0, time.UTC),
			},
		},
		cal: &plugins.ContributionCalendar{Weeks: []plugins.ContributionWeek{week}},
	}
	pc := &templates.PartialContext{
		Data:     plugins.NewData(),
		Provider: prov,
		Inputs:   map[string]any{"chrome_header": "yes"},
		Now:      clock,
	}
	got, _, err := header.BasePartial(context.Background(), pc)
	if err != nil {
		t.Fatalf("BasePartial: %v", err)
	}
	for _, want := range []string{
		`data-section="header"`,
		`>Octo</text>`,
		`Joined GitHub 18 years ago`,
		`data-block="calendar-grid"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in lazy output: %s", want, got)
		}
	}
}

// TestBasePartial_ProfileErrorSkips returns ("", nil) when Provider
// Profile fails; matches Partial's silent-skip contract.
func TestBasePartial_ProfileErrorSkips(t *testing.T) {
	t.Parallel()
	prov := &providerStub{profileErr: errors.New("boom")}
	pc := &templates.PartialContext{
		Data:     plugins.NewData(),
		Provider: prov,
		Inputs:   map[string]any{"chrome_header": "yes"},
		Now:      time.Now,
	}
	got, _, err := header.BasePartial(context.Background(), pc)
	if err != nil || got != "" {
		t.Fatalf("BasePartial(profile err) = %q, %v; want \"\", nil", got, err)
	}
}

// TestBasePartial_CalendarErrorDegrades renders the header chrome
// without the contribution row when the calendar fetch fails.
func TestBasePartial_CalendarErrorDegrades(t *testing.T) {
	t.Parallel()
	clock := mocks.FixedClock(time.Date(2026, 1, 14, 0, 0, 0, 0, time.UTC))

	prov := &providerStub{
		profile: &plugins.Profile{
			Kind: plugins.ProfileKindUser,
			User: &plugins.User{
				Login:     "octocat",
				Name:      "Octo",
				CreatedAt: time.Date(2024, 1, 14, 0, 0, 0, 0, time.UTC),
			},
		},
		calErr: errors.New("api down"),
	}
	pc := &templates.PartialContext{
		Data:     plugins.NewData(),
		Provider: prov,
		Inputs:   map[string]any{"chrome_header": "yes"},
		Now:      clock,
	}
	got, _, err := header.BasePartial(context.Background(), pc)
	if err != nil {
		t.Fatalf("BasePartial: %v", err)
	}
	if !strings.Contains(got, `data-section="header"`) {
		t.Errorf("header chrome missing on calendar degradation: %s", got)
	}
	if strings.Contains(got, `data-block="calendar-grid"`) {
		t.Errorf("calendar row should be omitted on calendar error: %s", got)
	}
}
