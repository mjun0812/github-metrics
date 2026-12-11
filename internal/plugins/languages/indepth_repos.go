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
	// cloneURL, when set, is cloned as given instead of the URL
	// repoCloneURL derives from repo.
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
// not filter. A repository listed twice is analyzed once. A failure to
// list the contributed repositories is returned, with the other
// repositories.
func indepthTargets(ctx context.Context, pc *plugins.PluginContext, owned []plugins.Repository, logger *slog.Logger) ([]indepthTarget, error) {
	skipped := pluginutil.ReadSkippedRepos(pc.Inputs, "plugin_languages_skipped")
	seen := map[string]struct{}{}
	var targets []indepthTarget
	add := func(target indepthTarget, filtered bool) {
		key := strings.ToLower(target.repo.NameWithOwner)
		if _, dup := seen[key]; dup {
			return
		}
		if filtered && pluginutil.RepoSkipped(pc.Data.PrivateRepos(), target.repo.NameWithOwner, skipped) {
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
	for _, entry := range pluginutil.ReadCSV(pc.Inputs, "plugin_languages_indepth_custom") {
		target, ok := customTarget(entry, logger)
		if ok {
			add(target, false)
		}
	}
	return targets, err
}

// contributedRepositories lists the repositories on other accounts that
// the user committed to, in user mode only. A private one is named by
// its alias (plugins.Repository.Redact), and repositories_skip_private
// leaves private ones out. Without a GraphQL client it lists none.
func contributedRepositories(ctx context.Context, pc *plugins.PluginContext) ([]plugins.Repository, error) {
	login := pluginutil.LoginFromInputs(pc.Inputs)
	if pc.GraphQL == nil || login == "" || !userMode(ctx, pc) {
		return nil, nil
	}
	resp, err := pc.GraphQL.UserContributedRepositories(ctx, login, contributedRepositoriesLimit)
	if err != nil {
		return nil, fmt.Errorf("contributed repositories: %w", err)
	}
	if resp == nil || resp.User == nil || resp.User.RepositoriesContributedTo == nil {
		return nil, nil
	}
	skipPrivate := pluginutil.Truthy(pc.Inputs["repositories_skip_private"])
	nodes := resp.User.RepositoriesContributedTo.Nodes
	repos := make([]plugins.Repository, 0, len(nodes))
	for _, node := range nodes {
		if node == nil || (skipPrivate && node.IsPrivate) {
			continue
		}
		repo := plugins.Repository{NameWithOwner: node.NameWithOwner, URL: node.Url, Visibility: "public"}
		if node.IsPrivate {
			repo.Visibility = "private"
		}
		if node.FullDatabaseId != nil {
			repo.DatabaseID = *node.FullDatabaseId
		}
		if node.Languages != nil {
			for _, edge := range node.Languages.Edges {
				if edge != nil && edge.Node != nil {
					repo.Languages = append(repo.Languages, plugins.LanguageStat{
						Name: edge.Node.Name, Color: derefColor(edge.Node.Color), Size: edge.Size,
					})
				}
			}
		}
		repos = append(repos, repo.Redact(pc.Data.PrivateRepos()))
	}
	return repos, nil
}

// userMode reports whether the analysis is of a user account: not of a
// single repository, nor of an organization, which has no contributed
// repositories. Without a provider the account is taken to be a user.
func userMode(ctx context.Context, pc *plugins.PluginContext) bool {
	if plugins.AggregationMode(pc.Data) == plugins.ModeRepo {
		return false
	}
	if repo, _ := pc.Inputs["repo"].(string); strings.TrimSpace(repo) != "" {
		return false
	}
	if pc.Provider == nil {
		return true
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
// given is warned about.
func customTarget(entry string, logger *slog.Logger) (indepthTarget, bool) {
	match := customRepositoryPattern.FindStringSubmatch(entry)
	if match == nil {
		logger.Warn("languages.indepth: custom repository not understood, skipped", "entry", entry)
		return indepthTarget{}, false
	}
	name := match[1] + "/" + match[2]
	if match[3] != "" {
		logger.Warn("languages.indepth: custom repository branch is not checked out, its default branch is analyzed",
			"repository", name, "branch", match[3])
	}
	target := indepthTarget{repo: plugins.Repository{NameWithOwner: name}, commits: match[4]}
	if strings.HasPrefix(name, "https://") || strings.HasPrefix(name, "http://") {
		target.cloneURL = name
	}
	return target, true
}

func derefColor(color *string) string {
	if color == nil {
		return ""
	}
	return *color
}
