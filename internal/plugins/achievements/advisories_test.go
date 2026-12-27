package achievements_test

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mjun0812/github-metrics/internal/dataprovider/dataprovidertest"
	"github.com/mjun0812/github-metrics/internal/githubhtml"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/achievements"
)

// creditsRun is an achievements run whose provider answers
// AdvisoryCredits with credits and err.
type creditsRun struct {
	credits *githubhtml.AdvisoryCredits
	err     error

	fetches int
	data    *plugins.Data
	logs    bytes.Buffer
}

// run returns the result as collected, before the deferred fixups, and
// its fixups, which complete it.
func (r *creditsRun) run(t *testing.T, inputs map[string]any) (result *achievements.Result, fixups func()) {
	t.Helper()
	r.data = octocatData()
	merged := map[string]any{"plugin_achievements": true}
	for key, value := range inputs {
		merged[key] = value
	}
	provider := dataprovidertest.FromData(r.data)
	provider.AdvisoryCreditsFn = func(context.Context) (*githubhtml.AdvisoryCredits, error) {
		r.fetches++
		return r.credits, r.err
	}
	out, err := achievements.Plugin.Run(context.Background(), &plugins.PluginContext{
		Inputs: merged, Data: r.data, Provider: provider, Now: time.Now, Logger: slog.New(slog.NewTextHandler(&r.logs, nil)),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	return out.(*achievements.Result), func() { provider.RunDeferred(context.Background(), "svg") }
}

func ids(list []achievements.Achievement) string {
	names := make([]string, 0, len(list))
	for _, achievement := range list {
		names = append(names, achievement.ID)
	}
	return strings.Join(names, " ")
}

// TestDefender_AddedByFixup checks the credits are fetched only by the
// fixup, which puts Defender in its place by rank within the limit.
func TestDefender_AddedByFixup(t *testing.T) {
	t.Parallel()
	advisories := []achievements.SecurityAdvisory{{GHSAID: "GHSA-4jwc-w2hc-78qv", CVEID: "CVE-2024-47609"}}
	run := &creditsRun{credits: &githubhtml.AdvisoryCredits{Total: 25, List: advisories}}
	result, fixups := run.run(t, map[string]any{
		"plugin_achievements_only": "influencer,defender,helper", "plugin_achievements_limit": "2",
	})
	if got := ids(result.List); got != "influencer helper" || run.fetches != 0 {
		t.Fatalf("before the fixup: %q after %d fetches, want influencer and helper after none", got, run.fetches)
	}
	fixups()
	if got := ids(result.List); got != "defender influencer" {
		t.Errorf("List = %q, want defender and influencer, both S", got)
	}
	if got := result.List[0]; got.Value != 25 || got.Rank != "S" || got.Description != "Credited in 25 security advisories" {
		t.Errorf("defender = %+v", got)
	}
	if len(result.Ranks) != 3 || result.Ranks["helper"] != "B" || result.Ranks["defender"] != "S" {
		t.Errorf("Ranks = %v", result.Ranks)
	}
	if len(result.SecurityAdvisories) != 1 || result.SecurityAdvisories[0] != advisories[0] || run.logs.Len() != 0 {
		t.Errorf("SecurityAdvisories = %+v, logs = %s", result.SecurityAdvisories, run.logs.String())
	}
}

// TestDefender_NoCredits checks a user without credits ranks X, which
// the default threshold hides.
func TestDefender_NoCredits(t *testing.T) {
	t.Parallel()
	run := &creditsRun{credits: &githubhtml.AdvisoryCredits{}}
	result, fixups := run.run(t, map[string]any{"plugin_achievements_only": "defender"})
	fixups()
	if len(result.List) != 0 || result.Ranks["defender"] != "X" || run.logs.Len() != 0 {
		t.Errorf("List = %+v, Ranks = %v, logs = %s", result.List, result.Ranks, run.logs.String())
	}
}

// TestDefender_Unavailable checks a failed fetch leaves the achievement
// out with a warning and no error, and the others as they were.
func TestDefender_Unavailable(t *testing.T) {
	t.Parallel()
	run := &creditsRun{err: errors.New("status 500")}
	result, fixups := run.run(t, map[string]any{"plugin_achievements_only": "defender,helper"})
	fixups()
	if ids(result.List) != "helper" || len(result.Ranks) != 1 || len(run.data.Errors) != 0 ||
		!strings.Contains(run.logs.String(), "level=WARN") {
		t.Errorf("List = %+v, Ranks = %v, Errors = %v, logs = %s", result.List, result.Ranks, run.data.Errors, run.logs.String())
	}
}

// TestDefender_Partial checks the total stands with an incomplete list.
func TestDefender_Partial(t *testing.T) {
	t.Parallel()
	run := &creditsRun{
		credits: &githubhtml.AdvisoryCredits{Total: 30, List: make([]achievements.SecurityAdvisory, 25)},
		err:     errors.New("status 500"),
	}
	result, fixups := run.run(t, map[string]any{"plugin_achievements_only": "defender"})
	fixups()
	if len(result.List) != 1 || result.List[0].Value != 30 || len(result.SecurityAdvisories) != 25 ||
		!strings.Contains(run.logs.String(), "incomplete") {
		t.Errorf("result = %+v, logs = %s", result, run.logs.String())
	}
}

// TestDefender_NotFetched checks nothing is fetched when the achievement
// is filtered out or the API is not github.com's.
func TestDefender_NotFetched(t *testing.T) {
	t.Parallel()
	for name, inputs := range map[string]map[string]any{
		"ignored":    {"plugin_achievements_ignored": "defender"},
		"not only":   {"plugin_achievements_only": "developer"},
		"enterprise": {"github_api_rest": "https://ghe.example.com/api/v3"},
	} {
		run := &creditsRun{credits: &githubhtml.AdvisoryCredits{Total: 1}}
		result, fixups := run.run(t, inputs)
		fixups()
		if _, ranked := result.Ranks["defender"]; ranked || run.fetches != 0 {
			t.Errorf("%s: fetched %d times, Ranks = %v", name, run.fetches, result.Ranks)
		}
	}
}
