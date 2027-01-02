package plugins

import (
	"context"
	"log/slog"
)

// Skipped reasons shared by every plugin. A plugin sets one of these as
// its Result.SkippedReason, so a skip reads the same whichever plugin
// reports it.
const (
	// SkipReasonDisabled: the plugin's plugin_<slug> gate is off.
	SkipReasonDisabled = "plugin disabled"
	// SkipReasonOrganization: the plugin supports user accounts only
	// and the rendered login is an organization ([RequireUserAccount]).
	SkipReasonOrganization = "not applicable to organizations"
	// SkipReasonRepository: the plugin does not support the repository
	// template ([RequireUserMode]).
	SkipReasonRepository = "not applicable to repositories"
	// SkipReasonNotRepository: the plugin supports the repository
	// template only ([RequireRepoMode]).
	SkipReasonNotRepository = "only applicable to repositories"
)

// ModeGate centralizes the "plugin X only supports account-mode Y"
// guard that every per-plugin Run() needs at the top of its body.
//
// Each adopted plugin is meaningful in either user mode, repository
// mode, or both. The engine itself does not refuse to dispatch a
// plugin against the "wrong" mode — historically the plugins silently
// emitted empty / chrome-only output when invoked under a mode they
// did not cover. That produced byte-identical repository-mode docs
// samples for 14 of the 19 adopted plugins (e.g. an
// `--template repository --plugin plugin_achievements=yes` render that
// was byte-identical to the plain `--template repository` chrome).
// The mode gate surfaces this state to operators with one log line and
// to downstream renderers with one of the constant SkipReason* values.
//
// The helpers (RequireUserMode / RequireRepoMode / RequireUserAccount)
// do not know the concrete Result struct — every plugin has its own —
// so they return (reason, skip). The plugin maps the reason into its
// own Result.SkippedReason field and returns from Run().

// RequireUserMode returns SkipReasonRepository and skip=true
// when the engine populated Data.Repo (i.e. we are rendering the
// repository template), since plugins that aggregate per-user signals
// have nothing meaningful to compute against a single repository.
// Call it after the plugin's disabled check: an enabled plugin the
// template cannot serve is a configuration mistake, so the helper logs
// one WARN line via pc.Logger (or slog.Default when Logger is nil), as
// [RequireUserAccount] does. It records no error, so the run does not
// fail on it.
//
// slug must be the canonical plugin name (e.g. "achievements"). The
// caller passes its own Name constant.
//
// Usage:
//
//	if reason, skip := plugins.RequireUserMode(pc, Name); skip {
//	    return &Result{Skipped: true, SkippedReason: reason}, nil
//	}
func RequireUserMode(pc *PluginContext, slug string) (string, bool) {
	if pc.Data.RepoRef() == nil {
		return "", false
	}
	loggerFor(pc).Warn(SkipReasonRepository, "plugin", slug, "mode", "repository", "supported", "user")
	return SkipReasonRepository, true
}

// RequireRepoMode is the mirror of RequireUserMode: it returns
// SkipReasonNotRepository and skip=true when the engine did NOT
// populate Data.Repo (i.e. we are rendering the classic / user
// template) for a plugin that only has meaning against a single
// repository (today: contributors).
func RequireRepoMode(pc *PluginContext, slug string) (string, bool) {
	if pc.Data.RepoRef() != nil {
		return "", false
	}
	loggerFor(pc).Warn(SkipReasonNotRepository, "plugin", slug, "mode", "user", "supported", "repository")
	return SkipReasonNotRepository, true
}

// RequireUserAccount returns SkipReasonOrganization and skip=true when
// the rendered login is an organization ([IsOrganization]), for a
// plugin whose data exists for user accounts only. Call it after the
// plugin's disabled check: an enabled plugin the account cannot serve
// is a configuration mistake, so it logs one WARN line. It records no
// error, so the run does not fail on it.
func RequireUserAccount(ctx context.Context, pc *PluginContext, slug string) (string, bool) {
	logger := loggerFor(pc)
	if !IsOrganization(ctx, pc.Provider, logger) {
		return "", false
	}
	logger.Warn(SkipReasonOrganization, "plugin", slug, "account", "organization", "supported", "user")
	return SkipReasonOrganization, true
}

// loggerFor returns pc.Logger when non-nil, falling back to
// slog.Default().
func loggerFor(pc *PluginContext) *slog.Logger {
	if pc.Logger != nil {
		return pc.Logger
	}
	return slog.Default()
}

// RendersTokenOwner reports whether the rendered login is the user the
// token belongs to. Then the fields GitHub gives about the
// token's owner (viewerHasStarred, viewerSubscription, ...) describe
// the rendered user. It reads provider's memoized profile and reports
// false when there is no provider or the lookup failed.
func RendersTokenOwner(ctx context.Context, provider Provider) bool {
	if provider == nil {
		return false
	}
	prof, err := provider.Profile(ctx)
	if err != nil || prof == nil {
		return false
	}
	return prof.Kind == ProfileKindUser && prof.User != nil && prof.User.OwnsToken
}

// IsOrganization reports whether the rendered login is known to be an
// organization. It reads provider's memoized profile; when there is no
// provider, or that lookup failed (logged as a warning to logger, or
// slog.Default() when nil), it reports false, treating the login as a
// user as the engine does, so user plugins still run their own queries.
func IsOrganization(ctx context.Context, provider Provider, logger *slog.Logger) bool {
	return OrganizationProfile(ctx, provider, logger) != nil
}

// OrganizationProfile returns the organization for plugins that also
// need its fields. A failed lookup follows the engine's user default.
func OrganizationProfile(ctx context.Context, provider Provider, logger *slog.Logger) *Organization {
	if provider == nil {
		return nil
	}
	prof, err := provider.Profile(ctx)
	if err != nil {
		if logger == nil {
			logger = slog.Default()
		}
		logger.Warn("profile lookup failed; treating the login as a user", "err", err)
		return nil
	}
	if prof == nil || prof.Kind != ProfileKindOrganization {
		return nil
	}
	return prof.Organization
}
