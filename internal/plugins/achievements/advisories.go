package achievements

import (
	"context"
	"errors"
	"maps"
	"slices"

	"github.com/mjun0812/github-metrics/internal/githubhtml"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// SecurityAdvisory is an advisory of the GitHub Advisory Database that
// credits the user.
type SecurityAdvisory = githubhtml.SecurityAdvisory

// deferAdvisories queues the fixup that adds the achievements of table
// ranked from the security advisories crediting the user to res, which
// ranks from the rest of the data as earned. Those are read from a
// github.com page, so a failure is logged and not recorded as an error:
// a change of that page cannot fail a run with plugins_errors_fatal. The
// achievements are then left out.
func deferAdvisories(pc *plugins.PluginContext, table []rankSpec, in inputs, earned ranking, base subject, res *Result) {
	if base.User == nil || base.User.Login == "" || !pluginutil.UsesGitHubDotCom(pc.Inputs) ||
		!slices.ContainsFunc(table, func(spec rankSpec) bool {
			return spec.source == sourceAdvisories && shouldInclude(spec, in)
		}) {
		return
	}
	pc.Provider.Defer(plugins.Fixup{
		Name:  "security advisory credits",
		Stage: plugins.FixupMissingData,
		Run: func(ctx context.Context) {
			credits, err := pc.Provider.AdvisoryCredits(ctx)
			logCreditsError(pc, base.User.Login, credits, err)
			if credits == nil {
				return
			}
			base.advisories = credits.Total
			added := rank(table, in, base, func(spec rankSpec) bool { return spec.source == sourceAdvisories })
			all := ranking{list: slices.Concat(earned.list, added.list), ranks: maps.Clone(earned.ranks)}
			maps.Copy(all.ranks, added.ranks)
			res.List, res.Ranks = all.shown(in.limit), all.ranks
			res.SecurityAdvisories = credits.List
		},
	})
}

// logCreditsError logs why credits are unavailable, or incomplete when
// they are not nil.
func logCreditsError(pc *plugins.PluginContext, login string, credits *githubhtml.AdvisoryCredits, err error) {
	switch {
	case err == nil || pc.Logger == nil:
	case errors.Is(err, httpx.ErrOffline):
		pc.Logger.Debug("achievements: security advisory credits not fetched on mocked data", "login", login)
	case credits == nil:
		pc.Logger.Warn("achievements: security advisory credits unavailable; leaving the achievement out",
			"login", login, "err", err)
	default:
		pc.Logger.Warn("achievements: the list of security advisory credits is incomplete",
			"login", login, "listed", len(credits.List), "total", credits.Total, "err", err)
	}
}
