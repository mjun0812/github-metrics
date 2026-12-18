package sponsorships_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/sponsorships"
	"github.com/mjun0812/github-metrics/internal/templates"
)

func run(t *testing.T, inputs map[string]any) *sponsorships.Result {
	t.Helper()
	data := plugins.NewData()
	pc := &plugins.PluginContext{Data: data, Provider: dataprovidertest.FromData(data), Inputs: inputs, Now: time.Now}
	out, err := sponsorships.Plugin.Run(context.Background(), pc)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.(*sponsorships.Result)
}

func TestRun_DefaultEmpty(t *testing.T) {
	t.Parallel()
	r := run(t, nil)
	if !r.Skipped || r.SkippedReason != plugins.SkipReasonDisabled {
		t.Errorf("Skipped = %v, SkippedReason = %q; want true, %q", r.Skipped, r.SkippedReason, plugins.SkipReasonDisabled)
	}
	if r.Active == nil || len(r.Active) != 0 {
		t.Errorf("Active should be a non-nil empty slice; got %#v", r.Active)
	}
}

// partialFor renders the partial against a Data carrying the given
// Result and user login. Mirrors how the classic dispatcher invokes it.
func partialFor(t *testing.T, r *sponsorships.Result, login string) string {
	t.Helper()
	data := plugins.NewData()
	data.User = &plugins.User{Login: login}
	data.SetPlugin(sponsorships.Name, r)
	out, _, err := sponsorships.Partial(context.Background(), &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	return out
}

// TestPartial_AmountFormatting checks the en-US USD formatting of
// non-zero, thousands-separated amounts.
func TestPartial_AmountFormatting(t *testing.T) {
	t.Parallel()
	r := &sponsorships.Result{
		Active:   []sponsorships.Sponsored{},
		Sections: []string{"amount"},
		Amount:   1234.5,
	}
	out := partialFor(t, r, "octocat")
	if !strings.Contains(out, `>$1,234.50</tspan>`) {
		t.Errorf("expected $1,234.50 in output\ngot: %s", out)
	}
	// Only the amount section requested: no goal-text line.
	if strings.Contains(out, "helped funding the work of") {
		t.Errorf("amount-only sections should not render the sponsorships branch\ngot: %s", out)
	}
}

// TestPartial_SponsorshipsOnly verifies the sponsorships branch can run
// without the amount section (no heart image emitted).
func TestPartial_SponsorshipsOnly(t *testing.T) {
	t.Parallel()
	r := &sponsorships.Result{
		Active:   []sponsorships.Sponsored{{Login: "alice", Type: "user"}},
		Sections: []string{"sponsorships"},
	}
	out := partialFor(t, r, "octocat")
	if strings.Contains(out, "hearts_around.png") {
		t.Errorf("sponsorships-only output should not include the amount heart image\ngot: %s", out)
	}
	if !strings.Contains(out, "helped funding the work of 1 user and organizations.") {
		t.Errorf("expected singular goal text for 1 sponsorship\ngot: %s", out)
	}
	if !strings.Contains(out, `href="https://github.com/alice.png?size=64"`) {
		t.Errorf("expected alice avatar img\ngot: %s", out)
	}
}

// TestPartial_StartedUsesConfiguredTimezone checks that the "since" date
// renders in config_timezone rather than UTC.
func TestPartial_StartedUsesConfiguredTimezone(t *testing.T) {
	t.Parallel()
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Fatalf("LoadLocation: %v", err)
	}
	started := time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)
	data := plugins.NewData()
	data.User = &plugins.User{Login: "octocat"}
	data.Config.Timezone = plugins.TimezoneConfig{Name: "Asia/Tokyo", Location: tokyo}
	data.SetPlugin(sponsorships.Name, &sponsorships.Result{
		Active:   []sponsorships.Sponsored{},
		Sections: []string{"amount"},
		Amount:   10,
		Started:  &started,
	})
	out, _, err := sponsorships.Partial(context.Background(), &templates.PartialContext{Data: data, Provider: dataprovidertest.FromData(data), Now: time.Now})
	if err != nil {
		t.Fatalf("Partial: %v", err)
	}
	// The flow layout emits each word of the date as its own bold tspan.
	if !strings.Contains(out, ">1</tspan> <tspan font-weight=\"bold\">January</tspan> <tspan font-weight=\"bold\">2027.") ||
		strings.Contains(out, ">December</tspan>") {
		t.Errorf("started date not rendered in Asia/Tokyo:\n%s", out)
	}
}
