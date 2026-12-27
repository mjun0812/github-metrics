// Package base owns the "base" plugin — the activity / community and
// repositories summary panels that originally lived inside the upstream
// `base` chrome. The pre-refactor base plugin was deleted by #623 along
// with its EJS partials; this plugin restores the missing visual
// surface as an opt-in plugin that reads exclusively from the shared
// dataprovider.Provider so the refactor wins (no fetching duplication)
// stay intact.
//
// Two partials are registered statically alongside `introduction`:
//
//   - base.activity+community — activity counters (commits / PRs / issues
//     / comments) + community stats (orgs / sponsoring / starred /
//     watching / following).
//   - base.repositories — the repositories summary (license preference /
//     releases / packages / disk usage / sponsors / stargazers / forks /
//     watchers).
//
// Failure model: errors from Provider are plugin-local. A failed Profile
// or RepositorySummary call records the error on both Result.Error (for
// inspection) and the shared Data accumulator via recordError, then
// returns the Result with a nil error so the engine keeps rendering other
// plugins. Threading it onto Data is what lets engine.collectPluginErrors
// log the failure and honour plugins_errors_fatal.
package base

import (
	"context"
	"errors"
	"fmt"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
)

// Name is the canonical plugin slug.
const Name = "base"

// Plugin is the singleton registered in the global plugin registry.
var Plugin plugins.Plugin = &basePlugin{}

func init() {
	plugins.Register(Plugin)
}

type basePlugin struct{}

func (*basePlugin) Name() string { return Name }

// Result is stored under data.Plugins["base"]. It snapshots the
// aggregated counters the partials render so they can emit their
// fragments without re-querying Provider.
type Result struct {
	// Profile and RepositorySummary are what the partials render. They
	// are not published: the JSON top-level `user` and `computed` carry
	// them, as upstream's data.user and data.computed do.
	Profile           *plugins.Profile              `json:"-"`
	RepositorySummary *plugins.ComputedRepositories `json:"-"`
	// ContributionsMissing is set when the contribution totals could not
	// be fetched. Profile then holds 0 for them, and the Activity column
	// leaves their rows out.
	ContributionsMissing bool `json:"-"`
	// Error records plugin-local failures so callers can surface them
	// without stopping the render pipeline.
	Error error `json:"-"`
}

// IsSkipped satisfies the classic dispatcher SkippableResult interface.
// The base plugin uses static partials (not the plugin partial
// dispatcher), so this exists purely for the SetPlugin contract — the
// partials guard themselves on nil Result / nil Profile / nil Summary.
func (r *Result) IsSkipped() bool { return r == nil }

// Run fetches Profile and RepositorySummary from Provider and packs
// them into a Result. On Provider error the failure is recorded on the
// Result and the populated Result is returned (with nil error) so
// core.RunPlugins stores it under data.Plugins["base"] and the render
// pipeline keeps going.
//
// The runner (internal/plugins/core.RunPlugins) unconditionally writes
// pc.Data.SetPlugin(Name, result) using whatever this function returns,
// so we must NOT call SetPlugin from inside Run — a nil return would
// overwrite the error-state Result and silently drop the failure.
func (*basePlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	// Auto-enable (#640): skip the Profile / RepositorySummary fetches
	// when the user did not opt into any of the chrome panels the base
	// plugin populates. The legacy `plugin_base=yes` master switch is
	// honoured as v2 compat while no chrome_* input is declared.
	if !runEnabledForInputs(pc.Inputs) {
		return &Result{}, nil
	}

	res := &Result{}

	profile, err := plugins.ProfileWithContributions(ctx, pc.Provider)
	if err != nil {
		res.Error = err
		recordError(pc, err)
		if profile == nil {
			return res, nil //nolint:nilerr // plugin-local failure: recordError threads it onto Data.Errors; returning nil lets the partial degrade without aborting the render.
		}
		res.ContributionsMissing = true
	}
	res.Profile = profile

	summary, err := pc.Provider.RepositorySummary(ctx)
	if err != nil {
		res.Error = errors.Join(res.Error, err)
		recordError(pc, err)
		return res, nil //nolint:nilerr // same plugin-local failure contract; do not propagate so other plugins still render.
	}
	res.RepositorySummary = summary
	if repositoriesEnabledForInputs(pc.Inputs) {
		pc.Provider.RefineRepositorySummary(ctx)
	}

	return res, nil
}

// recordError threads a plugin-local Provider failure onto the shared
// Data error accumulator so engine.collectPluginErrors surfaces it in the
// run log and honours plugins_errors_fatal. Without this the failure
// would live only on Result.Error (json:"-"), invisible to logs, the
// error list, and the exit code.
func recordError(pc *plugins.PluginContext, err error) {
	if err == nil {
		return
	}
	pc.Data.AppendError(xerrors.NewRetryableError(fmt.Errorf("%s: %w", Name, err)))
}
