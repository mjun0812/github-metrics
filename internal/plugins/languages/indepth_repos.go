package languages

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"strings"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// contributedRepositoriesLimit is how many repositories the user
// contributed to are analyzed: one page, GitHub's largest, as upstream's
// default `repositories` limit of 100 gives.
const contributedRepositoriesLimit = 100

// indepthTarget is one repository the indepth analysis clones.
type indepthTarget struct {
	repo plugins.Repository
	// cloneURL, when set, is cloned as given instead of
	// repo.CloneURL().
	cloneURL string
	// commits, when set, is the git rev-list range whose commits are
	// analyzed, instead of the whole branch.
	commits string
}

// customRepositoryPattern is upstream's analyzer pattern for an
// plugin_languages_indepth_custom entry: owner/name, then an optional
// @branch and :commits range. A URL matches it too, with "https:" as
// the owner.
var customRepositoryPattern = regexp.MustCompile(`^([\s\S]+?)/([\s\S]+?)(?:@([\s\S]+?)(?::([\s\S]+))?)?$`)

// indepthTargets returns the repositories the indepth analysis clones,
// in upstream's order: the account's repositories, then in user mode
// the repositories on other accounts the user committed to, both less
// those plugin_languages_skipped and repositories_skipped name, then the
// plugin_languages_indepth_custom entries, which the skipped lists do
// not filter. A repository listed twice is analyzed once, as
// targetKey identifies it; a hidden repository is known by its ID, so a
// custom entry naming it is analyzed again. A failure to list the
// contributed repositories is returned, with the other repositories.
func indepthTargets(ctx context.Context, pc *plugins.PluginContext, owned []plugins.Repository, logger *slog.Logger) ([]indepthTarget, error) {
	skipped := pluginutil.ReadSkippedRepos(pc.Inputs, "plugin_languages_skipped")
	seen := map[any]struct{}{}
	var targets []indepthTarget
	add := func(target indepthTarget, filtered bool) {
		key := targetKey(target)
		if _, dup := seen[key]; dup {
			return
		}
		if filtered && skipped.HasRepository(target.repo) {
			return
		}
		seen[key] = struct{}{}
		targets = append(targets, target)
	}
	for _, repo := range owned {
		add(indepthTarget{repo: repo}, true)
	}
	contributed, err := contributedRepositories(ctx, pc)
	for _, repo := range contributed {
		add(indepthTarget{repo: repo}, true)
	}
	for index, entry := range pluginutil.ReadCSV(pc.Inputs, "plugin_languages_indepth_custom") {
		target, ok := customTarget(entry, index+1, logger)
		if ok {
			add(target, false)
		}
	}
	return targets, err
}

// githubURLPattern matches the URL of a repository on GitHub, as a
// custom entry may give it, capturing its owner/name.
var githubURLPattern = regexp.MustCompile(`(?i)^https?://(?:www\.)?github\.com/([^/]+/[^/]+?)(?:\.git)?/?$`)

// targetKey identifies the repository of target. A repository on
// GitHub is known by its owner/name, case ignored as GitHub ignores it,
// whether a custom entry gives its URL or its name. Another URL is known
// as given, as a host may tell paths apart by case. A hidden repository
// is known by its ID or, without one, by its Hidden value, which the
// provider makes once per repository.
func targetKey(target indepthTarget) any {
	if hidden := target.repo.Hidden; hidden != nil {
		if hidden.ID == "" {
			return hidden
		}
		return "id:" + hidden.ID
	}
	if target.cloneURL == "" {
		return "github:" + strings.ToLower(target.repo.NameWithOwner)
	}
	if match := githubURLPattern.FindStringSubmatch(target.cloneURL); match != nil {
		return "github:" + strings.ToLower(match[1])
	}
	return "url:" + target.cloneURL
}

// contributedRepositories lists the repositories on other accounts that
// the user committed to, in user mode only, as the provider gives them.
// Without a provider it lists none.
func contributedRepositories(ctx context.Context, pc *plugins.PluginContext) ([]plugins.Repository, error) {
	if pc.Provider == nil || !userMode(ctx, pc) {
		return nil, nil
	}
	repos, err := pc.Provider.ContributedRepositories(ctx, contributedRepositoriesLimit)
	if err != nil {
		return nil, fmt.Errorf("contributed repositories: %w", err)
	}
	return repos, nil
}

// userMode reports whether the analysis is of a user account: not of a
// single repository, nor of an organization, which has no contributed
// repositories. pc.Provider must be set.
func userMode(ctx context.Context, pc *plugins.PluginContext) bool {
	if plugins.AggregationMode(pc.Data) == plugins.ModeRepo {
		return false
	}
	if repo, _ := pc.Inputs["repo"].(string); strings.TrimSpace(repo) != "" {
		return false
	}
	profile, err := pc.Provider.Profile(ctx)
	return err == nil && profile != nil && profile.Kind == plugins.ProfileKindUser
}

// customTarget parses one plugin_languages_indepth_custom entry: an
// owner/name on GitHub, or the URL of a repository hosted anywhere,
// cloned as given, then an optional @branch and :commits range. Its
// default branch is analyzed, limited to the :commits range. The branch
// is not checked out, as upstream's analyzer does not check it out
// either (it runs `git branch`, which only lists branches), so a branch
// given is warned about. Warnings name the entry by its position in the
// list, as the log is as public as the workflow run.
func customTarget(entry string, position int, logger *slog.Logger) (indepthTarget, bool) {
	match := customRepositoryPattern.FindStringSubmatch(entry)
	if match == nil {
		logger.Warn("languages.indepth: custom repository not understood, skipped", "entry", position)
		return indepthTarget{}, false
	}
	name := match[1] + "/" + match[2]
	if match[3] != "" {
		logger.Warn("languages.indepth: custom repository branch is not checked out, its default branch is analyzed",
			"entry", position)
	}
	target := indepthTarget{repo: plugins.Repository{NameWithOwner: name}, commits: match[4]}
	if lower := strings.ToLower(name); strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://") {
		target.cloneURL = name
	}
	return target, true
}
