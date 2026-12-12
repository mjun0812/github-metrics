// Package achievements owns the M4 "achievements" plugin. It converts
// base-aggregated statistics into rank-graded badges per upstream's
// metrics achievements panel.
//
// User accounts rank against the 18-entry userRankTable, which mirrors
// upstream `org_repo/source/plugins/achievements/list/users.mjs`. The
// six upstream user achievements not adopted are Manager (deprecated
// Projects classic), Verified / Explorer (HTML scraping), Automator /
// Infographile / Octonaut (secret / env-specific badges).
//
// Organization accounts rank against the 9-entry orgRankTable, which
// mirrors upstream `list/organizations.mjs`. Its tenth upstream entry,
// Managers, is not adopted for the same Projects classic reason.
//
// Each entry's value source is a `func(*plugins.Data) int` so the
// table stays parseable and the lookup happens at run time against
// whichever Data fields the base plugin has already populated.
package achievements

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Name is the canonical plugin slug.
const Name = "achievements"

// nowFunc is the time source consulted by the "member" achievement's
// year-since-registration calculation. It defaults to time.Now; tests
// overwrite it via SetNowForTest to anchor the rendered value so the
// per-plugin golden does not drift across calendar years.
var (
	nowMu   sync.RWMutex
	nowFunc = time.Now
)

// SetNowForTest overrides the time source used by the "member"
// achievement. The returned function restores the previous value.
func SetNowForTest(fn func() time.Time) func() {
	nowMu.Lock()
	prev := nowFunc
	nowFunc = fn
	nowMu.Unlock()
	return func() {
		nowMu.Lock()
		nowFunc = prev
		nowMu.Unlock()
	}
}

func currentNow() time.Time {
	nowMu.RLock()
	fn := nowFunc
	nowMu.RUnlock()
	return fn()
}

const (
	displayDetailed = "detailed"
	displayCompact  = "compact"
)

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &achievementsPlugin{}

func init() {
	plugins.Register(Plugin)
}

type achievementsPlugin struct{}

func (p *achievementsPlugin) Name() string { return Name }

// Result is the JSON payload published under data.Plugins["achievements"].
type Result struct {
	Skipped       bool              `json:"skipped,omitempty"`
	SkippedReason string            `json:"-"`
	Display       string            `json:"display"`
	List          []Achievement     `json:"list"`
	Ranks         map[string]string `json:"ranks"`
}

// IsSkipped lets the classic dispatcher detect the skipped path
// uniformly across plugins.
func (r *Result) IsSkipped() bool { return r != nil && r.Skipped }

// Achievement is one rank-graded entry.
type Achievement struct {
	ID          string `json:"id"`
	Rank        string `json:"rank"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Icon        string `json:"icon"`
	Value       int    `json:"value"`
}

// rankSpec lists the per-achievement thresholds. The thresholds vector
// is `[C, B, A, S, X-max]` taken verbatim from upstream `users.mjs` /
// `organizations.mjs` `rank(value, [...])` invocations: a value at or
// above `thresholds[3]` ranks S, `[2]..[3)` ranks A, `[1]..[2)` ranks B,
// `[0]..[1)` ranks C, and anything below `thresholds[0]` (i.e. 0)
// ranks X.
type rankSpec struct {
	id string
	// alias is a second name plugin_achievements_only /
	// plugin_achievements_ignored match: the singular user-table id an
	// organization achievement shares its metric with, so a filter
	// written for user accounts also selects the organization badge.
	alias       string
	title       string
	icon        string
	thresholds  [4]int // C, B, A, S minimums
	value       func(*plugins.Data) int
	description func(value int) string
}

// userRankTable enumerates the 18 adopted user achievements in
// upstream order, with the thresholds of users.mjs.
var userRankTable = []rankSpec{
	{
		id:          "developer",
		title:       "Developer",
		icon:        "repo",
		thresholds:  [4]int{1, 20, 50, 100},
		value:       repositoryCount,
		description: describeRepositories,
	},
	{
		id:          "forker",
		title:       "Forker",
		icon:        "repo-forked",
		thresholds:  [4]int{1, 5, 10, 20},
		value:       forkCount,
		description: describeForks,
	},
	{
		id:         "contributor",
		title:      "Contributor",
		icon:       "git-pull-request",
		thresholds: [4]int{1, 200, 500, 1000},
		value: func(d *plugins.Data) int {
			if d.User == nil {
				return 0
			}
			return d.User.PullRequestsOpened
		},
		description: func(v int) string {
			return fmt.Sprintf("Opened %d pull %s", v, plural(v, "request"))
		},
	},
	{
		id:         "reviewer",
		title:      "Reviewer",
		icon:       "eye",
		thresholds: [4]int{1, 200, 500, 1000},
		value: func(d *plugins.Data) int {
			if d.User == nil {
				return 0
			}
			return d.User.PullRequestsReviewed
		},
		description: func(v int) string {
			return fmt.Sprintf("Reviewed %d pull %s", v, plural(v, "request"))
		},
	},
	{
		id:         "packager",
		title:      "Packager",
		icon:       "package",
		thresholds: [4]int{1, 5, 10, 20},
		value: func(d *plugins.Data) int {
			return d.Computed.Repositories.Packages
		},
		description: describePackages,
	},
	{
		id:         "gister",
		title:      "Gister",
		icon:       "code",
		thresholds: [4]int{1, 20, 50, 100},
		value: func(d *plugins.Data) int {
			if d.User == nil {
				return 0
			}
			return d.User.Gists
		},
		description: func(v int) string {
			return fmt.Sprintf("Published %d %s", v, plural(v, "gist"))
		},
	},
	{
		id:         "worker",
		title:      "Worker",
		icon:       "organization",
		thresholds: [4]int{1, 2, 4, 8},
		value: func(d *plugins.Data) int {
			if d.User == nil {
				return 0
			}
			return d.User.Organizations
		},
		description: func(v int) string {
			return fmt.Sprintf("Member of %d %s", v, plural(v, "organization"))
		},
	},
	{
		id:         "stargazer",
		title:      "Stargazer",
		icon:       "star",
		thresholds: [4]int{1, 200, 500, 1000},
		value: func(d *plugins.Data) int {
			if d.User == nil {
				return 0
			}
			return d.User.Starred
		},
		description: func(v int) string {
			return fmt.Sprintf("Starred %d %s", v, pluralY(v, "repositor"))
		},
	},
	{
		id:         "follower",
		title:      "Follower",
		icon:       "person-add",
		thresholds: [4]int{1, 200, 500, 1000},
		value: func(d *plugins.Data) int {
			if d.User == nil {
				return 0
			}
			return d.User.Following
		},
		description: func(v int) string {
			return fmt.Sprintf("Following %d %s", v, plural(v, "user"))
		},
	},
	{
		id:         "influencer",
		title:      "Influencer",
		icon:       "people",
		thresholds: [4]int{1, 200, 500, 1000},
		value: func(d *plugins.Data) int {
			if d.User == nil {
				return 0
			}
			return d.User.Followers
		},
		description: func(v int) string {
			return fmt.Sprintf("Followed by %d %s", v, plural(v, "user"))
		},
	},
	{
		id:          "maintainer",
		title:       "Maintainer",
		icon:        "tools",
		thresholds:  [4]int{1, 1000, 5000, 10000},
		value:       maxStars,
		description: describeMaxStars,
	},
	{
		id:          "inspirer",
		title:       "Inspirer",
		icon:        "repo-forked",
		thresholds:  [4]int{1, 100, 500, 1000},
		value:       maxForks,
		description: describeMaxForks,
	},
	{
		id:          "polyglot",
		title:       "Polyglot",
		icon:        "code-square",
		thresholds:  [4]int{1, 4, 8, 16},
		value:       languageCount,
		description: describeLanguages,
	},
	{
		id:         "member",
		title:      "Member",
		icon:       "calendar",
		thresholds: [4]int{1, 3, 5, 10},
		value: func(d *plugins.Data) int {
			if d.User == nil {
				return 0
			}
			return yearsSince(d.User.CreatedAt)
		},
		description: describeYears,
	},
	{
		id:         "sponsor",
		title:      "Sponsor",
		icon:       "heart",
		thresholds: [4]int{1, 3, 5, 10},
		value: func(d *plugins.Data) int {
			if d.User == nil {
				return 0
			}
			return d.User.Sponsoring
		},
		description: describeSponsoring,
	},
	{
		id:         "deployer",
		title:      "Deployer",
		icon:       "rocket",
		thresholds: [4]int{1, 200, 500, 1000},
		value: func(d *plugins.Data) int {
			return d.Computed.Repositories.Deployments
		},
		description: func(v int) string {
			return fmt.Sprintf("Performed %d %s across owned repositories", v, plural(v, "deployment"))
		},
	},
	{
		id:         "chatter",
		title:      "Chatter",
		icon:       "comment-discussion",
		thresholds: [4]int{1, 200, 500, 1000},
		value: func(d *plugins.Data) int {
			if d.User == nil {
				return 0
			}
			return d.User.DiscussionsStarted + d.User.DiscussionsComments
		},
		description: func(v int) string {
			return fmt.Sprintf("Started or commented on %d %s", v, plural(v, "discussion"))
		},
	},
	{
		id:         "helper",
		title:      "Helper",
		icon:       "comment",
		thresholds: [4]int{1, 20, 50, 100},
		value: func(d *plugins.Data) int {
			if d.User == nil {
				return 0
			}
			return d.User.DiscussionAnswers
		},
		description: func(v int) string {
			return fmt.Sprintf("Marked as answer on %d %s", v, plural(v, "discussion"))
		},
	},
}

// orgRankTable enumerates the 9 adopted organization achievements in
// upstream order, with the ids, titles and thresholds of
// organizations.mjs. The ids are the lowercased upstream titles, which
// plugin_achievements_only / plugin_achievements_ignored match, as do
// the singular user-table aliases of the shared metrics.
var orgRankTable = []rankSpec{
	{
		id:          "developers",
		alias:       "developer",
		title:       "Developers",
		icon:        "repo",
		thresholds:  [4]int{1, 50, 100, 200},
		value:       repositoryCount,
		description: describeRepositories,
	},
	{
		id:          "forkers",
		alias:       "forker",
		title:       "Forkers",
		icon:        "repo-forked",
		thresholds:  [4]int{1, 10, 30, 50},
		value:       forkCount,
		description: describeForks,
	},
	{
		id:         "packagers",
		alias:      "packager",
		title:      "Packagers",
		icon:       "package",
		thresholds: [4]int{1, 20, 50, 100},
		value: func(d *plugins.Data) int {
			if d.Organization == nil {
				return 0
			}
			return d.Organization.Packages
		},
		description: describePackages,
	},
	{
		id:          "maintainers",
		alias:       "maintainer",
		title:       "Maintainers",
		icon:        "tools",
		thresholds:  [4]int{1, 5000, 10000, 30000},
		value:       maxStars,
		description: describeMaxStars,
	},
	{
		id:          "inspirers",
		alias:       "inspirer",
		title:       "Inspirers",
		icon:        "repo-forked",
		thresholds:  [4]int{1, 500, 1000, 3000},
		value:       maxForks,
		description: describeMaxForks,
	},
	{
		id:          "polyglots",
		alias:       "polyglot",
		title:       "Polyglots",
		icon:        "code-square",
		thresholds:  [4]int{1, 8, 16, 32},
		value:       languageCount,
		description: describeLanguages,
	},
	{
		id:         "sponsors",
		alias:      "sponsor",
		title:      "Sponsors",
		icon:       "heart",
		thresholds: [4]int{1, 5, 10, 20},
		value: func(d *plugins.Data) int {
			if d.Organization == nil {
				return 0
			}
			return d.Organization.Sponsoring
		},
		description: describeSponsoring,
	},
	{
		id:         "organization",
		title:      "Organization",
		icon:       "people",
		thresholds: [4]int{1, 100, 500, 1000},
		value: func(d *plugins.Data) int {
			if d.Organization == nil {
				return 0
			}
			return d.Organization.MembersCount
		},
		description: func(v int) string {
			return fmt.Sprintf("Has %d %s", v, plural(v, "member"))
		},
	},
	{
		id:         "member",
		title:      "Member",
		icon:       "calendar",
		thresholds: [4]int{1, 3, 5, 10},
		value: func(d *plugins.Data) int {
			if d.Organization == nil {
				return 0
			}
			return yearsSince(d.Organization.CreatedAt)
		},
		description: describeYears,
	},
}

// repositoryCount is the number of public repositories the account owns.
func repositoryCount(d *plugins.Data) int {
	return d.Computed.Repositories.Count
}

// forkCount counts the account's forks. Upstream counts them with its
// own query, whatever repositories_forks says, so it reads
// AllRepositoryList.
func forkCount(d *plugins.Data) int {
	count := 0
	for _, repo := range d.Computed.AllRepositoryList {
		if repo.IsFork {
			count++
		}
	}
	return count
}

// maxStars is the stargazer count of the account's most starred repository.
func maxStars(d *plugins.Data) int {
	count := 0
	for _, repo := range d.Computed.RepositoryList {
		if repo.Stars > count {
			count = repo.Stars
		}
	}
	return count
}

// maxForks is the fork count of the account's most forked repository.
func maxForks(d *plugins.Data) int {
	count := 0
	for _, repo := range d.Computed.RepositoryList {
		if repo.Forks > count {
			count = repo.Forks
		}
	}
	return count
}

// languageCount is the number of distinct languages across the
// account's repositories.
func languageCount(d *plugins.Data) int {
	seen := map[string]struct{}{}
	for _, repo := range d.Computed.RepositoryList {
		for _, lang := range repo.Languages {
			if lang.Name == "" {
				continue
			}
			seen[lang.Name] = struct{}{}
		}
	}
	return len(seen)
}

// yearsSince returns the whole years between created and now, or 0
// when created is unknown or in the future.
func yearsSince(created time.Time) int {
	if created.IsZero() {
		return 0
	}
	years := currentNow().Sub(created).Hours() / (24 * 365.25)
	if years <= 0 {
		return 0
	}
	return int(math.Floor(years))
}

func describeRepositories(v int) string {
	return fmt.Sprintf("Published %d public %s", v, pluralY(v, "repositor"))
}

func describeForks(v int) string {
	return fmt.Sprintf("Forked %d public %s", v, pluralY(v, "repositor"))
}

func describePackages(v int) string {
	return fmt.Sprintf("Created %d %s", v, plural(v, "package"))
}

func describeMaxStars(v int) string {
	return fmt.Sprintf("Most popular repository has %d %s", v, plural(v, "star"))
}

func describeMaxForks(v int) string {
	return fmt.Sprintf("Most forked repository has %d %s", v, plural(v, "fork"))
}

func describeLanguages(v int) string {
	return fmt.Sprintf("Has used %d programming %s across owned repositories", v, plural(v, "language"))
}

func describeYears(v int) string {
	return fmt.Sprintf("Registered %d %s ago", v, plural(v, "year"))
}

func describeSponsoring(v int) string {
	return fmt.Sprintf("Sponsored %d %s", v, plural(v, "user/organization"))
}

type inputs struct {
	display   string
	threshold string
	only      map[string]struct{}
	ignored   map[string]struct{}
	limit     int
}

func (p *achievementsPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if pc == nil || pc.Data == nil {
		return nil, nil
	}
	in := parseInputs(pc.Inputs)
	if !pluginutil.TruthyInput(pc.Inputs, "plugin_"+Name) {
		return &Result{
			Skipped:       true,
			SkippedReason: "plugin disabled",
			Display:       in.display,
			List:          []Achievement{},
			Ranks:         map[string]string{},
		}, nil
	}
	if reason, skip := plugins.RequireUserMode(pc, Name); skip {
		return &Result{
			Skipped:       true,
			SkippedReason: reason,
			Display:       in.display,
			List:          []Achievement{},
			Ranks:         map[string]string{},
		}, nil
	}
	// effectiveData snapshots the User + repository totals + repository
	// list via the shared dataprovider (#605: replaces the pre-deletion
	// dependency on base having populated pc.Data.Computed.* and
	// pc.Data.User). Value functions then read this synthetic
	// *plugins.Data so the rank table signatures stay untouched.
	eff := effectiveData(ctx, pc)
	if eff.User == nil && eff.Organization == nil && eff.Computed.Repositories.Count == 0 &&
		eff.Computed.TotalCommits == 0 && len(eff.Computed.RepositoryList) == 0 {
		return &Result{
			Skipped:       true,
			SkippedReason: "base data unavailable",
			Display:       in.display,
			List:          []Achievement{},
			Ranks:         map[string]string{},
		}, nil
	}

	table := userRankTable
	if eff.Account == plugins.AccountOrganization {
		table = orgRankTable
	}
	list := make([]Achievement, 0, len(table))
	ranks := make(map[string]string, len(table))
	for _, spec := range table {
		if !shouldInclude(spec, in) {
			continue
		}
		val := spec.value(eff)
		rank := rankOf(val, spec.thresholds)
		ranks[spec.id] = rank
		if !meetsThreshold(rank, in.threshold) {
			continue
		}
		list = append(list, Achievement{
			ID:          spec.id,
			Rank:        rank,
			Title:       spec.title,
			Description: spec.description(val),
			Icon:        spec.icon,
			Value:       val,
		})
	}
	sort.SliceStable(list, func(i, j int) bool {
		ri, rj := rankWeight(list[i].Rank), rankWeight(list[j].Rank)
		if ri != rj {
			return ri > rj
		}
		return list[i].ID < list[j].ID
	})
	if in.limit > 0 && len(list) > in.limit {
		list = list[:in.limit]
	}
	return &Result{Display: in.display, List: list, Ranks: ranks}, nil
}

// shouldInclude applies plugin_achievements_ignored and
// plugin_achievements_only to a spec, matching its id or its alias.
func shouldInclude(spec rankSpec, in inputs) bool {
	if matchesFilter(spec, in.ignored) {
		return false
	}
	if len(in.only) > 0 && !matchesFilter(spec, in.only) {
		return false
	}
	return true
}

// matchesFilter reports whether a filter set names the spec's id or alias.
func matchesFilter(spec rankSpec, names map[string]struct{}) bool {
	if _, ok := names[spec.id]; ok {
		return true
	}
	if spec.alias == "" {
		return false
	}
	_, ok := names[spec.alias]
	return ok
}

// rankOf returns the highest rank whose threshold val meets. The
// thresholds vector lists the C/B/A/S minimums in ascending order
// (mirroring upstream `rank(value, [C, B, A, S, X-max])`).
func rankOf(val int, thresholds [4]int) string {
	switch {
	case val >= thresholds[3]:
		return "S"
	case val >= thresholds[2]:
		return "A"
	case val >= thresholds[1]:
		return "B"
	case val >= thresholds[0]:
		return "C"
	default:
		return "X"
	}
}

func meetsThreshold(rank, threshold string) bool {
	return rankWeight(rank) >= rankWeight(threshold)
}

func rankWeight(r string) int {
	switch r {
	case "S":
		return 4
	case "A":
		return 3
	case "B":
		return 2
	case "C":
		return 1
	case "X":
		return 0
	}
	return 0
}

// plural mirrors upstream `imports.s(value)`: append "s" unless value == 1.
func plural(v int, word string) string {
	if v == 1 {
		return word
	}
	return word + "s"
}

// pluralY mirrors upstream `imports.s(value, "y")`: switch the trailing
// "y" suffix to "ies" when value != 1. The base is supplied without
// the "y" / "ies" tail so callers can write `pluralY(v, "repositor")`.
func pluralY(v int, base string) string {
	if v == 1 {
		return base + "y"
	}
	return base + "ies"
}

func parseInputs(in map[string]any) inputs {
	out := inputs{
		display:   displayDetailed,
		threshold: "C",
		only:      map[string]struct{}{},
		ignored:   map[string]struct{}{},
	}
	if v, ok := in["plugin_achievements_display"]; ok {
		if s, ok := v.(string); ok && s != "" {
			out.display = normalizeDisplay(s)
		}
	}
	if v, ok := in["plugin_achievements_threshold"]; ok {
		if s, ok := v.(string); ok && s != "" {
			out.threshold = strings.ToUpper(strings.TrimSpace(s))
		}
	}
	for _, s := range pluginutil.ReadCSV(in, "plugin_achievements_only") {
		out.only[s] = struct{}{}
	}
	for _, s := range pluginutil.ReadCSV(in, "plugin_achievements_ignored") {
		out.ignored[s] = struct{}{}
	}
	if v, ok := pluginutil.ReadInt(in, "plugin_achievements_limit"); ok {
		out.limit = v
	}
	return out
}

func normalizeDisplay(display string) string {
	switch strings.ToLower(strings.TrimSpace(display)) {
	case displayCompact:
		return displayCompact
	default:
		return displayDetailed
	}
}

// effectiveData builds the synthetic *plugins.Data the achievements
// value functions consult. Its Account is AccountOrganization when the
// login is an organization, which selects orgRankTable. It pulls the
// User or Organization payload, repository totals
// summary, and per-node repository list from the shared dataprovider
// (#603/#605), falling back to the legacy pc.Data fields for unit tests
// that build PluginContext by hand without wiring a Provider.
//
// The rank tables' func(*plugins.Data) signatures are preserved so the
// per-achievement specs stay readable; the helper only changes WHERE
// the fields come from.
func effectiveData(ctx context.Context, pc *plugins.PluginContext) *plugins.Data {
	eff := plugins.NewData()
	if pc == nil {
		return eff
	}
	if pc.Data != nil {
		eff.Account = pc.Data.Account
		// Seed with the legacy fields so test contexts that pre-populate
		// pc.Data still work; Provider-sourced values overwrite below.
		eff.User = pc.Data.User
		eff.Organization = pc.Data.Organization
		eff.Computed = pc.Data.Computed
	}
	if pc.Provider == nil {
		return eff
	}
	if plugins.IsOrganization(ctx, pc.Provider, pc.Logger) {
		eff.Account = plugins.AccountOrganization
		if org, err := pc.Provider.Organization(ctx); err == nil && org != nil {
			eff.Organization = org
		}
	} else if u, err := pc.Provider.UserContributions(ctx); err == nil && u != nil {
		eff.User = u
	}
	if summary, err := pc.Provider.RepositorySummary(ctx); err == nil && summary != nil {
		eff.Computed.Repositories = *summary
	}
	if repos, err := pc.Provider.Repositories(ctx); err == nil && repos != nil {
		eff.Computed.RepositoryList = repos
	}
	if repos, err := pc.Provider.AllRepositories(ctx); err == nil && repos != nil {
		eff.Computed.AllRepositoryList = repos
	}
	return eff
}
