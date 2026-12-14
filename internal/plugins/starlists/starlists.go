// Package starlists owns the M4 "starlists" plugin. It uses GitHub's
// `user.lists` GraphQL field (verified live, May 2026) to fetch
// starlists + their items in one round trip. No headless browser
// required.
//
// Same Navigator-based test seam as the topics plugin: production code
// uses graphqlNavigator from graphql_navigator.go; non-network tests
// substitute a fake.
package starlists

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"sort"
	"strings"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Name is the canonical plugin slug.
const Name = "starlists"

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &starlistsPlugin{shuffle: rand.Shuffle}

func init() {
	plugins.Register(Plugin)
}

type starlistsPlugin struct {
	// shuffle reorders each list's repositories when
	// plugin_starlists_shuffle_repositories is set; tests replace it to
	// get a fixed order.
	shuffle func(n int, swap func(i, j int))
}

func (p *starlistsPlugin) Name() string { return Name }

// Result is the JSON payload published under data.Plugins["starlists"].
// Field set mirrors data-model E-024.
type Result struct {
	Skipped       bool       `json:"skipped,omitempty"`
	SkippedReason string     `json:"-"`
	List          []Starlist `json:"list"`
	Languages     bool       `json:"languages,omitempty"`
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (r *Result) IsSkipped() bool { return r != nil && r.Skipped }

// Starlist is one starlist entry. When the user requested per-list
// language analysis (_languages=true), Languages holds the aggregated
// breakdown across the list's repositories.
type Starlist struct {
	Name         string                 `json:"name"`
	Description  string                 `json:"description"`
	Count        int                    `json:"count"`
	Languages    []plugins.LanguageStat `json:"languages,omitempty"`
	Repositories []Repository           `json:"repositories,omitempty"`
	URL          string                 `json:"-"` // internal: used by language analysis
	Repos        []ListedRepository     `json:"-"` // internal: repos extracted from detail page
}

// Repository is one repo card rendered inside a starlist (upstream EJS
// `<div class="repositories">` block). It carries only the fields the
// user.lists GraphQL items already project — name + description; no
// extra per-repo fetch is performed. IsPrivate is kept internal so
// private repos can be dropped before render unless repositories_private
// is show.
type Repository struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	IsPrivate   bool   `json:"-"`
}

// ListedRepository is a repository of a starlist with its primary
// language, which language analysis counts, as upstream does.
type ListedRepository struct {
	Name      string
	Language  string
	Color     string
	IsPrivate bool
}

// Navigator abstracts the upstream-data fetch so non-network tests can
// inject a fake. FetchLists returns the list overview; FetchRepos
// enumerates a single list's repos for language analysis. The
// production implementation is graphqlNavigator (single GraphQL query
// answers both — see graphql_navigator.go).
type Navigator interface {
	FetchLists(ctx context.Context, url string) ([]Starlist, error)
	FetchRepos(ctx context.Context, listURL string) ([]ListedRepository, error)
}

// NavigatorKey is the inputs map slot tests use to inject a fake
// Navigator. Production code never sets this — the plugin falls back to
// pc.Render.
const NavigatorKey = "_test_starlists_navigator"

type starlistsInputs struct {
	limit             int
	limitRepositories int
	languages         bool
	hidePrivate       bool
	excludePrivate    bool
	shuffle           bool
}

func (p *starlistsPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if pc == nil || pc.Data == nil {
		return nil, nil
	}
	in := parseInputs(pc.Inputs)

	// Gate on the user-facing `plugin_starlists` input so the plugin
	// stays silent (no Data.Errors entries) when never requested.
	if !pluginutil.Truthy(pc.Inputs["plugin_starlists"]) {
		return &Result{
			Skipped:       true,
			SkippedReason: plugins.SkipReasonDisabled,
			List:          []Starlist{},
			Languages:     in.languages,
		}, nil
	}

	if reason, skip := plugins.RequireUserMode(pc, Name); skip {
		return &Result{
			Skipped:       true,
			SkippedReason: reason,
			List:          []Starlist{},
			Languages:     in.languages,
		}, nil
	}

	// Star lists belong to users; organizations have none.
	if reason, skip := plugins.RequireUserAccount(ctx, pc, Name); skip {
		return &Result{
			Skipped:       true,
			SkippedReason: reason,
			List:          []Starlist{},
			Languages:     in.languages,
		}, nil
	}

	if !pluginutil.ExtrasEnabled(pc.Inputs, "extras.metrics.run.puppeteer.scrapping") {
		return &Result{
			Skipped:       true,
			SkippedReason: "puppeteer scrapping disabled via extras",
			List:          []Starlist{},
			Languages:     in.languages,
		}, nil
	}

	login := pluginutil.LoginFromInputs(pc.Inputs)
	if login == "" {
		return &Result{
			Skipped:       true,
			SkippedReason: "no login",
			List:          []Starlist{},
			Languages:     in.languages,
		}, nil
	}

	nav := pickNavigator(pc, login, in)
	if nav == nil {
		// The GraphQL client is absent (test harnesses with no API
		// dep). Skip cleanly and record a retryable error so the
		// engine surfaces the degraded path on Result.Errors.
		pc.Data.AppendError(xerrors.NewRetryableError(
			fmt.Errorf("starlists: graphql client not available"),
		))
		return &Result{
			Skipped:       true,
			SkippedReason: "graphql client not available",
			List:          []Starlist{},
			Languages:     in.languages,
		}, nil
	}

	url := fmt.Sprintf("https://github.com/stars/%s/lists", login)
	list, err := nav.FetchLists(ctx, url)
	if err != nil {
		return nil, xerrors.NewRetryableError(fmt.Errorf("starlists: %w", err))
	}

	if in.limit > 0 && len(list) > in.limit {
		list = list[:in.limit]
	}

	for i := range list {
		repos := list[i].Repositories
		if in.shuffle {
			// Upstream shuffles the whole list before the limit, so each
			// run can show different repositories.
			repos = slices.Clone(repos)
			p.shuffle(len(repos), func(left, right int) { repos[left], repos[right] = repos[right], repos[left] })
		}
		list[i].Repositories = limitRepositories(repos, in.limitRepositories, in.hidePrivate)
	}

	if in.languages {
		analyzeLanguages(ctx, pc, list, nav, in.excludePrivate)
	}

	// Stable sort by name for deterministic output.
	sort.SliceStable(list, func(i, j int) bool {
		return strings.ToLower(list[i].Name) < strings.ToLower(list[j].Name)
	})

	return &Result{
		List:      list,
		Languages: in.languages,
	}, nil
}

// analyzeLanguages drills into each starlist via Navigator.FetchRepos
// and counts its repositories by primary language, as upstream does:
// each language's Size is how many of the list's repositories use it.
// With excludePrivate (repositories_private: exclude), private
// repositories are not counted.
func analyzeLanguages(ctx context.Context, pc *plugins.PluginContext, list []Starlist, nav Navigator, excludePrivate bool) {
	for i := range list {
		select {
		case <-ctx.Done():
			return
		default:
		}
		repos, err := nav.FetchRepos(ctx, list[i].URL)
		if err != nil {
			pc.Data.AppendError(fmt.Errorf("starlists: list %q: %w", list[i].Name, err))
			continue
		}
		list[i].Repos = repos

		totals := map[string]*plugins.LanguageStat{}
		for _, repo := range repos {
			if repo.Language == "" || (excludePrivate && repo.IsPrivate) {
				continue
			}
			agg, ok := totals[repo.Language]
			if !ok {
				agg = &plugins.LanguageStat{Name: repo.Language}
				totals[repo.Language] = agg
			}
			if agg.Color == "" {
				agg.Color = repo.Color
			}
			agg.Size++
			agg.Count++
		}
		// Convert to slice, sorted by Size desc, name asc.
		stats := make([]plugins.LanguageStat, 0, len(totals))
		var total int
		for _, s := range totals {
			stats = append(stats, *s)
			total += s.Size
		}
		sort.SliceStable(stats, func(a, b int) bool {
			if stats[a].Size != stats[b].Size {
				return stats[a].Size > stats[b].Size
			}
			return stats[a].Name < stats[b].Name
		})
		if total > 0 {
			for j := range stats {
				stats[j].Value = float64(stats[j].Size) / float64(total)
			}
		}
		list[i].Languages = stats
	}
}

// limitRepositories drops private repos when hidePrivate is set then
// truncates to limit, so 0 keeps none, as upstream. Returns nil when
// nothing survives so the partial omits the
// `<div class="repositories">` wrapper entirely.
func limitRepositories(repos []Repository, limit int, hidePrivate bool) []Repository {
	if len(repos) == 0 {
		return nil
	}
	out := repos
	if hidePrivate {
		out = out[:0:0]
		for _, r := range repos {
			if r.IsPrivate {
				continue
			}
			out = append(out, r)
		}
	}
	if len(out) > max(limit, 0) {
		out = out[:max(limit, 0)]
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// pickNavigator returns the test-injected Navigator if present.
// Otherwise it constructs a graphqlNavigator on top of pc.GraphQL;
// nil when pc.GraphQL is unset (test harnesses without GraphQL
// wiring).
func pickNavigator(pc *plugins.PluginContext, login string, in starlistsInputs) Navigator {
	if pc != nil && pc.Inputs != nil {
		if v, ok := pc.Inputs[NavigatorKey]; ok {
			if n, ok := v.(Navigator); ok {
				return n
			}
		}
	}
	if pc == nil || pc.GraphQL == nil {
		return nil
	}
	// Shuffling picks from a whole page of repositories, as upstream
	// does from the first page of a list; 100 is GitHub's largest page.
	// A whole page is also fetched when private repositories are
	// dropped before the limit, and for language analysis, which
	// upstream runs over every repository in a list.
	itemsFirst := in.limitRepositories
	if in.shuffle || in.hidePrivate || in.languages {
		itemsFirst = 100
	}
	return NewGraphQLNavigator(pc.GraphQL, login, in.limit, itemsFirst, in.hidePrivate)
}

func parseInputs(in map[string]any) starlistsInputs {
	out := starlistsInputs{
		limit:             pluginutil.DefaultInt("plugin_starlists_limit"),
		limitRepositories: pluginutil.DefaultInt("plugin_starlists_limit_repositories"),
		languages:         false,
		shuffle:           true,
	}
	if v, ok := pluginutil.ReadInt(in, "plugin_starlists_limit"); ok {
		out.limit = v
	}
	if v, ok := pluginutil.ReadInt(in, "plugin_starlists_limit_repositories"); ok {
		out.limitRepositories = v
	}
	if v, ok := in["plugin_starlists_languages"]; ok {
		out.languages = pluginutil.Truthy(v)
	}
	if v, ok := in["plugin_starlists_shuffle_repositories"]; ok {
		out.shuffle = pluginutil.Truthy(v)
	}
	out.hidePrivate = pluginutil.HidePrivate(in)
	mode, err := pluginutil.ReadPrivateMode(in)
	out.excludePrivate = err == nil && mode == pluginutil.PrivateExclude
	return out
}
