// Package achievements owns the M4 "achievements" plugin. It converts
// base-aggregated statistics into rank-graded badges per upstream's
// metrics achievements panel.
//
// User accounts rank against the 19-entry userRankTable, which mirrors
// upstream `org_repo/source/plugins/achievements/list/users.mjs`, plus
// Defender, this project's own. The
// six upstream user achievements not adopted are Manager (deprecated
// Projects classic), Verified / Explorer (HTML scraping), Automator /
// Infographile / Octonaut (secret / env-specific badges).
//
// Organization accounts rank against the 9-entry orgRankTable, which
// mirrors upstream `list/organizations.mjs`. Its tenth upstream entry,
// Managers, is not adopted for the same Projects classic reason.
//
// Each entry's value source is a `func(subject) int` so the
// table stays parseable and the lookup happens at run time against
// whichever Data fields the base plugin has already populated.
package achievements

import (
	"context"
	"fmt"
	"math"
	"slices"
	"sort"
	"strings"
	"time"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Name is the canonical plugin slug.
const Name = "achievements"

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
	// SecurityAdvisories lists the advisories behind the Defender
	// achievement. It is nil when they were not fetched.
	SecurityAdvisories []SecurityAdvisory `json:"securityAdvisories,omitempty"`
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

// subject is what a rank-table value function reads: the account's
// data and the run's current time.
type subject struct {
	*plugins.Data
	now time.Time
	// advisories is the number of security advisories crediting the user.
	advisories int
}

// source is the provider data a rank-table value function reads.
type source int

const (
	// sourceProfile is the user's or the organization's profile.
	sourceProfile source = iota
	// sourceContributions is the user's contribution totals.
	sourceContributions
	// sourceRepositories is the repository list and its summary.
	sourceRepositories
	// sourceAdvisories is the security advisories crediting the user, which
	// deferAdvisories fetches.
	sourceAdvisories
)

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
	value       func(subject) int
	description func(value int) string
	// source is what value reads. The achievement is left out when it
	// could not be fetched, rather than ranked as 0.
	source source
}

// userRankTable enumerates the 18 adopted user achievements in
// upstream order, with the thresholds of users.mjs, then this project's
// own.
var userRankTable = []rankSpec{
	{
		id:          "developer",
		title:       "Developer",
		icon:        "repo",
		thresholds:  [4]int{1, 20, 50, 100},
		value:       repositoryCount,
		description: describeRepositories,
		source:      sourceRepositories,
	},
	{
		id:          "forker",
		title:       "Forker",
		icon:        "repo-forked",
		thresholds:  [4]int{1, 5, 10, 20},
		value:       forkCount,
		description: describeForks,
		source:      sourceRepositories,
	},
	{
		id:         "contributor",
		title:      "Contributor",
		icon:       "git-pull-request",
		thresholds: [4]int{1, 200, 500, 1000},
		value: func(d subject) int {
			if d.User == nil {
				return 0
			}
			return d.User.PullRequestsOpened
		},
		description: func(v int) string {
			return fmt.Sprintf("Opened %d pull %s", v, plural(v, "request"))
		},
		source: sourceContributions,
	},
	{
		id:         "reviewer",
		title:      "Reviewer",
		icon:       "eye",
		thresholds: [4]int{1, 200, 500, 1000},
		value: func(d subject) int {
			if d.User == nil {
				return 0
			}
			return d.User.PullRequestsReviewed
		},
		description: func(v int) string {
			return fmt.Sprintf("Reviewed %d pull %s", v, plural(v, "request"))
		},
		source: sourceContributions,
	},
	{
		id:         "packager",
		title:      "Packager",
		icon:       "package",
		thresholds: [4]int{1, 5, 10, 20},
		value: func(d subject) int {
			return d.Computed.Repositories.Packages
		},
		description: describePackages,
		source:      sourceRepositories,
	},
	{
		id:         "gister",
		title:      "Gister",
		icon:       "code",
		thresholds: [4]int{1, 20, 50, 100},
		value: func(d subject) int {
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
		value: func(d subject) int {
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
		value: func(d subject) int {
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
		value: func(d subject) int {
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
		value: func(d subject) int {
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
		source:      sourceRepositories,
	},
	{
		id:          "inspirer",
		title:       "Inspirer",
		icon:        "repo-forked",
		thresholds:  [4]int{1, 100, 500, 1000},
		value:       maxForks,
		description: describeMaxForks,
		source:      sourceRepositories,
	},
	{
		id:          "polyglot",
		title:       "Polyglot",
		icon:        "code-square",
		thresholds:  [4]int{1, 4, 8, 16},
		value:       languageCount,
		description: describeLanguages,
		source:      sourceRepositories,
	},
	{
		id:         "member",
		title:      "Member",
		icon:       "calendar",
		thresholds: [4]int{1, 3, 5, 10},
		value: func(d subject) int {
			if d.User == nil {
				return 0
			}
			return yearsSince(d.now, d.User.CreatedAt)
		},
		description: describeYears,
	},
	{
		id:         "sponsor",
		title:      "Sponsor",
		icon:       "heart",
		thresholds: [4]int{1, 3, 5, 10},
		value: func(d subject) int {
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
		value: func(d subject) int {
			return d.Computed.Repositories.Deployments
		},
		description: func(v int) string {
			return fmt.Sprintf("Performed %d %s across owned repositories", v, plural(v, "deployment"))
		},
		source: sourceRepositories,
	},
	{
		id:         "chatter",
		title:      "Chatter",
		icon:       "comment-discussion",
		thresholds: [4]int{1, 200, 500, 1000},
		value: func(d subject) int {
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
		value: func(d subject) int {
			if d.User == nil {
				return 0
			}
			return d.User.DiscussionAnswers
		},
		description: func(v int) string {
			return fmt.Sprintf("Marked as answer on %d %s", v, plural(v, "discussion"))
		},
	},
	{
		id:         "defender",
		title:      "Defender",
		icon:       "shield",
		thresholds: [4]int{1, 5, 10, 20},
		value:      func(d subject) int { return d.advisories },
		description: func(v int) string {
			if v == 1 {
				return "Credited in 1 security advisory"
			}
			return fmt.Sprintf("Credited in %d security advisories", v)
		},
		source: sourceAdvisories,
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
		source:      sourceRepositories,
	},
	{
		id:          "forkers",
		alias:       "forker",
		title:       "Forkers",
		icon:        "repo-forked",
		thresholds:  [4]int{1, 10, 30, 50},
		value:       forkCount,
		description: describeForks,
		source:      sourceRepositories,
	},
	{
		id:         "packagers",
		alias:      "packager",
		title:      "Packagers",
		icon:       "package",
		thresholds: [4]int{1, 20, 50, 100},
		value: func(d subject) int {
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
		source:      sourceRepositories,
	},
	{
		id:          "inspirers",
		alias:       "inspirer",
		title:       "Inspirers",
		icon:        "repo-forked",
		thresholds:  [4]int{1, 500, 1000, 3000},
		value:       maxForks,
		description: describeMaxForks,
		source:      sourceRepositories,
	},
	{
		id:          "polyglots",
		alias:       "polyglot",
		title:       "Polyglots",
		icon:        "code-square",
		thresholds:  [4]int{1, 8, 16, 32},
		value:       languageCount,
		description: describeLanguages,
		source:      sourceRepositories,
	},
	{
		id:         "sponsors",
		alias:      "sponsor",
		title:      "Sponsors",
		icon:       "heart",
		thresholds: [4]int{1, 5, 10, 20},
		value: func(d subject) int {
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
		value: func(d subject) int {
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
		value: func(d subject) int {
			if d.Organization == nil {
				return 0
			}
			return yearsSince(d.now, d.Organization.CreatedAt)
		},
		description: describeYears,
	},
}

// repositoryCount is the number of public repositories the account owns.
func repositoryCount(d subject) int {
	return d.Computed.Repositories.Count
}

// forkCount counts the account's forks. Upstream counts them with its
// own query, whatever repositories_forks says, so it reads
// AllRepositoryList.
func forkCount(d subject) int {
	count := 0
	for _, repo := range d.Computed.AllRepositoryList {
		if repo.IsFork {
			count++
		}
	}
	return count
}

// maxStars is the stargazer count of the account's most starred repository.
func maxStars(d subject) int {
	count := 0
	for _, repo := range d.Computed.RepositoryList {
		if repo.Stars > count {
			count = repo.Stars
		}
	}
	return count
}

// maxForks is the fork count of the account's most forked repository.
func maxForks(d subject) int {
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
func languageCount(d subject) int {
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
func yearsSince(now, created time.Time) int {
	if created.IsZero() {
		return 0
	}
	years := now.Sub(created).Hours() / (24 * 365.25)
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
	in := parseInputs(pc.Inputs)
	if !pluginutil.TruthyInput(pc.Inputs, "plugin_"+Name) {
		return &Result{
			Skipped:       true,
			SkippedReason: plugins.SkipReasonDisabled,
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
	eff, missing := effectiveData(ctx, pc)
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
	base := subject{Data: eff, now: pc.Now()}
	earned := rank(table, in, base, func(spec rankSpec) bool {
		return spec.source != sourceAdvisories && !missing[spec.source]
	})
	res := &Result{Display: in.display, List: earned.shown(in.limit), Ranks: earned.ranks}
	deferAdvisories(pc, table, in, earned, base, res)
	return res, nil
}

// ranking is the outcome of rank: the achievements that meet the
// threshold, and the rank of every selected one.
type ranking struct {
	list  []Achievement
	ranks map[string]string
}

// rank ranks data against the achievements of table that in selects and
// that accept accepts.
func rank(table []rankSpec, in inputs, data subject, accept func(rankSpec) bool) ranking {
	out := ranking{list: make([]Achievement, 0, len(table)), ranks: make(map[string]string, len(table))}
	for _, spec := range table {
		if !shouldInclude(spec, in) || !accept(spec) {
			continue
		}
		val := spec.value(data)
		grade := rankOf(val, spec.thresholds)
		out.ranks[spec.id] = grade
		if !meetsThreshold(grade, in.threshold) {
			continue
		}
		out.list = append(out.list, Achievement{
			ID:          spec.id,
			Rank:        grade,
			Title:       spec.title,
			Description: spec.description(val),
			Icon:        spec.icon,
			Value:       val,
		})
	}
	return out
}

// shown returns the first limit achievements, or all when limit is 0,
// from the highest rank to the lowest.
func (r ranking) shown(limit int) []Achievement {
	list := slices.Clone(r.list)
	sort.SliceStable(list, func(i, j int) bool {
		ri, rj := rankWeight(list[i].Rank), rankWeight(list[j].Rank)
		if ri != rj {
			return ri > rj
		}
		return list[i].ID < list[j].ID
	})
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}
	return list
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
		display:   normalizeDisplay(pluginutil.ReadStringDefault(in, "plugin_achievements_display")),
		threshold: strings.ToUpper(strings.TrimSpace(pluginutil.ReadStringDefault(in, "plugin_achievements_threshold"))),
		only:      map[string]struct{}{},
		ignored:   map[string]struct{}{},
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
// (#603/#605).
//
// The rank tables' func(*plugins.Data) signatures are preserved so the
// per-achievement specs stay readable; the helper only changes WHERE
// the fields come from.
//
// missing holds the sources that could not be fetched, each failure being
// recorded on pc.Data as retryable. When only the contribution totals failed, User is
// the profile without them.
func effectiveData(ctx context.Context, pc *plugins.PluginContext) (eff *plugins.Data, missing map[source]bool) {
	eff, missing = plugins.NewData(), map[source]bool{}
	// The repositories cannot be fetched without the profile either, and
	// then fail with the same error, which is recorded once.
	recorded := map[string]bool{}
	fail := func(err error, sources ...source) {
		if message := err.Error(); !recorded[message] {
			recorded[message] = true
			pc.Data.AppendError(xerrors.NewRetryableError(fmt.Errorf("%s: %w", Name, err)))
		}
		for _, failed := range sources {
			missing[failed] = true
		}
	}
	eff.Account = pc.Data.Account
	eff.Computed = pc.Data.Computed
	if plugins.IsOrganization(ctx, pc.Provider, pc.Logger) {
		eff.Account = plugins.AccountOrganization
		org, err := pc.Provider.Organization(ctx)
		if err != nil {
			fail(err, sourceProfile)
		}
		eff.Organization = org
	} else {
		prof, err := plugins.ProfileWithContributions(ctx, pc.Provider)
		switch {
		case prof != nil:
			eff.User = prof.User
			if err != nil {
				fail(err, sourceContributions)
			}
		case err != nil:
			fail(err, sourceProfile, sourceContributions)
		}
	}
	if err := fillRepositories(ctx, pc.Provider, &eff.Computed); err != nil {
		fail(err, sourceRepositories)
	}
	return eff, missing
}

// fillRepositories sets the repository summary and lists of computed. The
// provider reads all three in one fetch, so it returns the first error.
func fillRepositories(ctx context.Context, provider plugins.Provider, computed *plugins.Computed) error {
	summary, err := provider.RepositorySummary(ctx)
	if err != nil {
		return err
	}
	if summary != nil {
		computed.Repositories = *summary
	}
	repos, err := provider.Repositories(ctx)
	if err != nil {
		return err
	}
	if repos != nil {
		computed.RepositoryList = repos
	}
	all, err := provider.AllRepositories(ctx)
	if err != nil {
		return err
	}
	if all != nil {
		computed.AllRepositoryList = all
	}
	return nil
}
