package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/mjun0812/github-metrics/internal/config"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// MarshalWithProvider serializes Data into the upstream-compatible JSON
// shape, sourcing the user / organization / repository totals from the
// dataprovider (#603/#605).
//
// The wire format mirrors upstream lowlighter/metrics output keys
// (account, user, config, computed, plugins, errors) while normalizing
// Go-only details (time.Time → RFC 3339, Token → "(provided)" mask,
// maps with non-string keys → [{key,value}] arrays, sets → sorted
// slices). Cycles in Data.Plugins[*] are replaced with the literal
// string "[Circular]" so the call never panics on pathological inputs.
func MarshalWithProvider(ctx context.Context, data *plugins.Data, provider plugins.Provider) ([]byte, error) {
	return json.Marshal(buildEnvelope(ctx, data, provider, envelopeOptions{}))
}

// marshalEnabled is MarshalWithProvider for a computed request: only
// the plugins its inputs enable are written, as upstream writes
// data.plugins[name] only for a plugin whose input is set.
func marshalEnabled(ctx context.Context, data *plugins.Data, provider plugins.Provider, inputs map[string]any) ([]byte, error) {
	return json.Marshal(buildEnvelope(ctx, data, provider, envelopeOptions{enabled: enabledBy(inputs)}))
}

// enabledBy is the envelopeOptions.enabled filter that keeps the
// plugins inputs enable.
func enabledBy(inputs map[string]any) func(name string, result any) bool {
	return func(name string, result any) bool { return pluginEnabled(inputs, name, result) }
}

// PluginEnvelope is the JSON document a WASM plugin's build function
// receives: the envelope the json output writes for inputs, with the
// account's bio, the repository list and the events fetched so far
// added. A list or field nothing fetched is left out. publicOnly, for a
// plugin that can send what it reads over the network, leaves out
// private repositories, non-public events, a private repository card's
// repo, every built-in plugin's result, and the errors, which can name
// private repositories.
func PluginEnvelope(
	ctx context.Context, data *plugins.Data, provider plugins.Provider, inputs map[string]any, publicOnly bool,
) ([]byte, error) {
	return json.Marshal(buildEnvelope(ctx, data, provider, envelopeOptions{
		enabled: enabledBy(inputs), extended: true, publicOnly: publicOnly,
	}))
}

// envelopeOptions tunes buildEnvelope.
type envelopeOptions struct {
	// enabled filters the plugins written; nil writes them all.
	enabled func(name string, result any) bool
	// extended adds what PluginEnvelope documents.
	extended bool
	// publicOnly leaves private repositories out of the extended list.
	publicOnly bool
}

// pluginEnabled reports whether the plugin_<name> input enables the
// plugin that produced result. A sub-plugin such as languages.indepth,
// which upstream folds into its parent, is written when the parent is
// enabled and the sub-plugin itself did not skip.
func pluginEnabled(inputs map[string]any, name string, result any) bool {
	parent, _, sub := strings.Cut(name, ".")
	if !pluginutil.TruthyInput(inputs, "plugin_"+parent) {
		return false
	}
	if sr, ok := result.(interface{ IsSkipped() bool }); sub && ok && sr.IsSkipped() {
		return false
	}
	return true
}

// buildEnvelope assembles the top-level JSON shape from Data. Each
// branch normalizes its value via cycleDetector.normalize so the
// resulting map can be marshalled by encoding/json without further
// preprocessing. The user/repositories totals for the user and computed
// branches come from provider, so the JSON output reflects the
// canonical Provider-resolved values.
//
// opts selects the plugins written and the extended fields.
func buildEnvelope(
	ctx context.Context, data *plugins.Data, provider plugins.Provider, opts envelopeOptions,
) map[string]any {
	envelope := map[string]any{}
	cd := newCycleDetector()
	envelope["account"] = string(data.Account)

	var user *plugins.User
	withTotals := false
	var repoSummary plugins.ComputedRepositories
	if u, ok := provider.CachedUserContributions(); ok && u != nil {
		user, withTotals = u, true
	} else if u, err := provider.User(ctx); err == nil && u != nil {
		user = u
	}
	if s, err := provider.RepositorySummary(ctx); err == nil && s != nil {
		repoSummary = *s
	}
	// Mirror core.Plugin's zero-init: a nil Languages map marshals as
	// `null` in JSON, which breaks downstream consumers that expect an
	// object. The Provider's RepositorySummary does not populate this
	// field, so default it to an empty map at the JSON boundary.
	if repoSummary.Languages == nil {
		repoSummary.Languages = map[string]int{}
	}

	// The top-level `user` is the account: the user, or for an
	// organization the organization, as upstream's data.user is.
	var recent []plugins.ContributionDay
	if cal, ok := provider.CachedCommitCalendar(); ok {
		recent = recentDays(cal)
	}
	account := userToMap(user, withTotals, recent)
	if fields, ok := account.(map[string]any); ok {
		fields["repositories"] = accountRepositories(repoSummary)
		if n, ok := provider.CachedContributedTo(); ok {
			fields["repositoriesContributedTo"] = map[string]any{"totalCount": n}
		}
		if page, ok := provider.CachedProfilePage(); ok && page.ORCID != "" {
			fields["orcid"] = page.ORCID
		}
		if logins, err := provider.PublicOrganizations(ctx); err == nil {
			fields["organizations"] = organizationsToMap(user.Organizations, logins)
		}
	}
	if account == nil {
		if o, err := provider.Organization(ctx); err == nil && o != nil {
			om := orgToMap(o)
			om["repositories"] = accountRepositories(repoSummary)
			account = om
		}
	}
	if opts.extended {
		extendEnvelope(ctx, envelope, account, user, provider, cd, opts.publicOnly, data.RepoRef())
	}
	envelope["user"] = account
	if r := data.RepoRef(); r != nil && (!opts.publicOnly || !r.IsPrivate) {
		// M7: emit `data.repo` only when the repository template
		// populated it. Classic-template runs omit the field entirely
		// (golden classic shape stays unchanged).
		envelope["repo"] = repoToMap(r)
	}
	envelope["config"] = configToMap(data.Config)
	computed := plugins.Computed{
		Commits:              data.Computed.Commits,
		Repositories:         repoSummary,
		RepositoryList:       data.Computed.RepositoryList,
		TotalCommits:         data.Computed.TotalCommits,
		TotalIssues:          data.Computed.TotalIssues,
		TotalPullRequests:    data.Computed.TotalPullRequests,
		ContributionCalendar: data.Computed.ContributionCalendar,
	}
	envelope["computed"] = computedToMap(computed)

	plugins := map[string]any{}
	for name, raw := range data.Plugins {
		// Built-in results can name private repositories in many
		// shapes, so a public-only envelope carries none of them.
		if opts.publicOnly {
			break
		}
		if opts.enabled != nil && !opts.enabled(name, raw) {
			continue
		}
		value := cd.normalize(raw)
		// A plugin whose result has no published fields adds nothing.
		if m, ok := value.(map[string]any); ok && len(m) == 0 {
			continue
		}
		// A Publisher (plugins.Publisher, a name the local plugins map
		// shadows here) that publishes nothing is skipped.
		if _, ok := raw.(interface{ Published() any }); ok && value == nil {
			continue
		}
		plugins[name] = value
	}
	envelope["plugins"] = plugins

	errs := make([]map[string]string, 0, len(data.Errors)+1)
	if opts.publicOnly {
		envelope["errors"] = errs
		return envelope
	}
	for _, e := range data.Errors {
		if e == nil {
			continue
		}
		errs = append(errs, map[string]string{"error": e.Error()})
	}
	if data.Config.Timezone.Error != nil {
		errs = append(errs, map[string]string{"error": data.Config.Timezone.Error.Error()})
	}
	if data.Config.DateTimeLocale.Error != nil {
		errs = append(errs, map[string]string{"error": data.Config.DateTimeLocale.Error.Error()})
	}
	envelope["errors"] = errs
	return envelope
}

// extendEnvelope adds PluginEnvelope's fields to envelope: the user's
// bio on account, and the repository list and the cached events when
// provider has them. publicOnly leaves private repositories out of the
// list, including the private repository of a repository card, which
// the list carries without its visibility so the built-in plugins show
// it.
func extendEnvelope(
	ctx context.Context, envelope map[string]any, account any, user *plugins.User, provider plugins.Provider,
	cd *cycleDetector, publicOnly bool, card *plugins.Repo,
) {
	if m, ok := account.(map[string]any); ok && user != nil {
		m["bio"] = user.Bio
	}
	if repos, err := provider.Repositories(ctx); err == nil {
		if publicOnly {
			privateCard := ""
			if card != nil && card.IsPrivate {
				privateCard = card.Owner + "/" + card.Name
			}
			repos = slices.DeleteFunc(slices.Clone(repos), func(repo plugins.Repository) bool {
				return repo.IsPrivate() || repo.Hidden != nil ||
					(privateCard != "" && strings.EqualFold(repo.NameWithOwner, privateCard))
			})
		}
		envelope["repositories"] = cd.normalize(repos)
	}
	if events, ok := provider.CachedEvents(); ok {
		if publicOnly {
			events = slices.DeleteFunc(slices.Clone(events), func(event plugins.Event) bool { return !event.Public })
		}
		envelope["events"] = cd.normalize(events)
	}
}

// userToMap renders the User in upstream's data.user shape: scalar
// fields under their GraphQL names and connections as {totalCount}.
// The contribution totals are fetched only when a plugin shows them, so
// unless withTotals says they were, contributionsCollection is left out
// instead of reading as 0. calendar holds the recent days of a commit
// calendar a plugin already fetched, with no weeks otherwise, as
// upstream writes it when its calendar query fails. The caller adds
// repositoriesContributedTo when it was fetched.
func userToMap(u *plugins.User, withTotals bool, recent []plugins.ContributionDay) any {
	if u == nil {
		return nil
	}
	m := map[string]any{
		"databaseId":               u.DatabaseID,
		"name":                     u.Name,
		"login":                    u.Login,
		"location":                 u.Location,
		"createdAt":                u.CreatedAt.UTC().Format(time.RFC3339),
		"avatarUrl":                u.AvatarURL,
		"websiteUrl":               u.WebsiteURL,
		"twitterUsername":          u.TwitterUsername,
		"company":                  u.Company,
		"socialAccounts":           socialAccountsToMap(u.SocialAccounts),
		"packages":                 totalCount(u.Packages),
		"starredRepositories":      totalCount(u.Starred),
		"watching":                 totalCount(u.Watching),
		"sponsorshipsAsSponsor":    totalCount(u.Sponsoring),
		"sponsorshipsAsMaintainer": totalCount(u.SponsorshipsAsMaintainer),
		"followers":                totalCount(u.Followers),
		"following":                totalCount(u.Following),
		"issueComments":            totalCount(u.IssueComments),
		"organizations":            totalCount(u.Organizations),
	}
	if withTotals {
		m["contributionsCollection"] = map[string]any{
			"totalCommitContributions":            u.Commits,
			"restrictedContributionsCount":        u.RestrictedContributions,
			"totalIssueContributions":             u.IssuesOpened,
			"totalPullRequestContributions":       u.PullRequestsOpened,
			"totalPullRequestReviewContributions": u.PullRequestsReviewed,
		}
	}
	m["calendar"] = map[string]any{
		"contributionCalendar": map[string]any{"weeks": calendarWeeks(recent)},
	}
	return m
}

// socialAccountsToMap renders the accounts linked on the profile as the
// GraphQL connection they come from.
func socialAccountsToMap(accounts []plugins.SocialAccount) map[string]any {
	nodes := make([]any, 0, len(accounts))
	for _, account := range accounts {
		nodes = append(nodes, map[string]any{
			"provider":    account.Provider,
			"displayName": account.DisplayName,
			"url":         account.URL,
		})
	}
	return map[string]any{"totalCount": len(nodes), "nodes": nodes}
}

// organizationsToMap renders the user's organizations: total is
// GitHub's count, which includes the private memberships the token can
// see, while nodes lists only the public ones, given by login.
func organizationsToMap(total int, logins []string) map[string]any {
	nodes := make([]any, 0, len(logins))
	for _, login := range logins {
		nodes = append(nodes, map[string]any{"login": login})
	}
	return map[string]any{"totalCount": total, "nodes": nodes}
}

// recentDays returns the last 15 days of cal: upstream's
// data.user.calendar asks for 14 days ago through today, and GitHub
// includes both ends.
func recentDays(cal *plugins.ContributionCalendar) []plugins.ContributionDay {
	var days []plugins.ContributionDay
	for _, w := range cal.Weeks {
		days = append(days, w.Days...)
	}
	if len(days) > 15 {
		days = days[len(days)-15:]
	}
	return days
}

// calendarWeeks groups days into GitHub's Sunday-first weeks.
func calendarWeeks(days []plugins.ContributionDay) []any {
	weeks := []any{}
	start := 0
	for i := range days {
		if i+1 == len(days) || days[i+1].Weekday == 0 {
			week := make([]any, 0, i+1-start)
			for _, d := range days[start : i+1] {
				week = append(week, map[string]any{"color": d.Color})
			}
			weeks = append(weeks, map[string]any{"contributionDays": week})
			start = i + 1
		}
	}
	return weeks
}

// orgToMap renders the Organization in upstream's data.user shape for
// an organization account, plus its description, which upstream does
// not fetch.
func orgToMap(o *plugins.Organization) map[string]any {
	return map[string]any{
		"databaseId":               o.DatabaseID,
		"name":                     o.Name,
		"login":                    o.Login,
		"description":              o.Description,
		"location":                 o.Location,
		"createdAt":                o.CreatedAt.UTC().Format(time.RFC3339),
		"avatarUrl":                o.AvatarURL,
		"websiteUrl":               o.WebsiteURL,
		"isVerified":               o.IsVerified,
		"twitterUsername":          o.TwitterUsername,
		"packages":                 totalCount(o.Packages),
		"sponsorshipsAsSponsor":    totalCount(o.Sponsoring),
		"sponsorshipsAsMaintainer": totalCount(o.SponsorshipsAsMaintainer),
		"membersWithRole":          totalCount(o.MembersCount),
	}
}

// accountRepositories renders upstream's data.user.repositories totals.
// diskUsage is in kilobytes, as GitHub reports it.
func accountRepositories(r plugins.ComputedRepositories) map[string]any {
	return map[string]any{"totalCount": r.Count, "totalDiskUsage": r.DiskUsage}
}

func totalCount(n int) map[string]any {
	return map[string]any{"totalCount": n}
}

// repoToMap renders the M7 `data.repo` envelope field. Snake_case
// keys match the upstream `template.mjs:14-17` convention so JSON
// consumers porting from lowlighter/metrics see the same shape.
func repoToMap(r *plugins.Repo) map[string]any {
	if r == nil {
		return nil
	}
	out := map[string]any{
		"owner":                      r.Owner,
		"owner_avatar":               r.OwnerAvatar,
		"name":                       r.Name,
		"name_with_owner":            r.Owner + "/" + r.Name,
		"description":                r.Description,
		"stargazers":                 r.Stargazers,
		"forks":                      r.Forks,
		"contributors":               r.Contributors,
		"is_archived":                r.IsArchived,
		"default_branch":             r.DefaultBranch,
		"license_name":               r.LicenseName,
		"sponsorships_as_maintainer": r.SponsorshipsAsMaintainer,
		"activity": map[string]any{
			"recent_commits":     r.Activity.RecentCommits,
			"open_issues":        r.Activity.OpenIssues,
			"open_pull_requests": r.Activity.OpenPullRequests,
		},
	}
	if r.PrimaryLanguage != "" {
		out["primary_language"] = map[string]any{
			"name":  r.PrimaryLanguage,
			"color": r.PrimaryLanguageColor,
		}
	}
	return out
}

func configToMap(c plugins.ComputedConfig) map[string]any {
	tz := map[string]any{
		"name":  c.Timezone.Name,
		"error": errString(c.Timezone.Error),
	}
	dateLocale := map[string]any{
		"name":  c.DateTimeLocale.Locale.Name(),
		"error": errString(c.DateTimeLocale.Error),
	}
	return map[string]any{
		"timezone":       tz,
		"datetimeLocale": dateLocale,
		"animations":     c.Animations,
		"display":        c.Display,
		"base64":         c.Base64,
		"debugFlags":     c.DebugFlags,
	}
}

func computedToMap(c plugins.Computed) map[string]any {
	r := c.Repositories
	out := map[string]any{
		"commits": c.Commits,
		"repositories": map[string]any{
			"count":        r.Count,
			"stargazers":   r.Stargazers,
			"forks":        r.Forks,
			"releases":     r.Releases,
			"watchers":     r.Watchers,
			"issues":       r.Issues,
			"pullRequests": r.PullRequests,
			"languages":    r.Languages,
			"forked":       r.Forked,
			"deployments":  r.Deployments,
		},
		"licenses": licensesToMap(r.LicensePreference),
	}
	if r.UniqueWatchers != nil {
		out["uniqueWatchers"] = repositoryLoginsToMap(r.UniqueWatchers)
	}
	if r.UniqueStargazers != nil {
		out["uniqueStargazers"] = repositoryLoginsToMap(r.UniqueStargazers)
	}
	return out
}

// repositoryLoginsToMap renders the login lists of watchers or
// stargazers: `complete` maps each repository to all of
// its logins, `incomplete` maps each repository whose list stopped
// early to {totalCount, logins} with the logins fetched, and `count`,
// the number of distinct logins, is present only when every list is
// complete.
func repositoryLoginsToMap(r *plugins.RepositoryLogins) map[string]any {
	incomplete := make(map[string]any, len(r.Incomplete))
	for repo, partial := range r.Incomplete {
		incomplete[repo] = map[string]any{"totalCount": partial.TotalCount, "logins": partial.Logins}
	}
	completeLists := make(map[string]any, len(r.Complete))
	for repo, logins := range r.Complete {
		completeLists[repo] = logins
	}
	out := map[string]any{"complete": completeLists, "incomplete": incomplete}
	if count, complete := r.Unique(); complete {
		out["count"] = count
	}
	return out
}

// licensesToMap renders upstream's computed.licenses: the most used
// license and the repository count of each of the top licenses (the
// repository summary keeps only the top 5), keyed by display name.
func licensesToMap(shares []plugins.LicenseShare) map[string]any {
	used := map[string]any{}
	favorite := ""
	for i, l := range shares {
		if i == 0 {
			favorite = l.Name
		}
		used[l.Name] = l.Count
	}
	return map[string]any{"favorite": favorite, "used": used}
}

func errString(err error) any {
	if err == nil {
		return nil
	}
	return err.Error()
}

// cycleDetector walks an arbitrary value tree, breaking pointer/map/
// slice cycles by replacing the second visit of a node with the
// literal string "[Circular]". Visited keys are reflect.Value.Pointer
// values; unaddressable composite values short-circuit conservatively
// to the same sentinel.
type cycleDetector struct {
	seen map[uintptr]struct{}
}

func newCycleDetector() *cycleDetector {
	return &cycleDetector{seen: map[uintptr]struct{}{}}
}

// circular is the sentinel value emitted when a cycle is detected.
const circular = "[Circular]"

func (c *cycleDetector) normalize(v any) any {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case string, bool, int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64, float32, float64:
		return x
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	case error:
		return map[string]string{"error": x.Error()}
	case config.Token:
		return x.String()
	case plugins.Publisher:
		return c.normalize(x.Published())
	}
	rv := reflect.ValueOf(v)
	return c.normalizeReflect(rv)
}

func (c *cycleDetector) normalizeReflect(rv reflect.Value) any {
	if !rv.IsValid() {
		return nil
	}
	switch rv.Kind() {
	case reflect.Pointer, reflect.Interface:
		if rv.IsNil() {
			return nil
		}
		ptr := rv.Pointer()
		if _, seen := c.seen[ptr]; seen {
			return circular
		}
		c.seen[ptr] = struct{}{}
		defer delete(c.seen, ptr)
		return c.normalizeReflect(rv.Elem())
	case reflect.Map:
		return c.normalizeMap(rv)
	case reflect.Slice, reflect.Array:
		return c.normalizeSlice(rv)
	case reflect.Struct:
		return c.normalizeStruct(rv)
	case reflect.String:
		return rv.String()
	case reflect.Bool:
		return rv.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int()
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint()
	case reflect.Float32, reflect.Float64:
		return rv.Float()
	default:
		return fmt.Sprintf("%v", rv.Interface())
	}
}

func (c *cycleDetector) normalizeMap(rv reflect.Value) any {
	if rv.IsNil() {
		return nil
	}
	ptr := rv.Pointer()
	if _, seen := c.seen[ptr]; seen {
		return circular
	}
	c.seen[ptr] = struct{}{}
	defer delete(c.seen, ptr)

	// String-keyed maps stay as JSON objects. Other key types collapse
	// to []{key,value} arrays sorted by key for determinism.
	if rv.Type().Key().Kind() == reflect.String {
		out := map[string]any{}
		iter := rv.MapRange()
		for iter.Next() {
			out[iter.Key().String()] = c.normalize(iter.Value().Interface())
		}
		return out
	}

	type kv struct {
		Key   any `json:"key"`
		Value any `json:"value"`
	}
	pairs := make([]kv, 0, rv.Len())
	iter := rv.MapRange()
	for iter.Next() {
		pairs = append(pairs, kv{
			Key:   c.normalize(iter.Key().Interface()),
			Value: c.normalize(iter.Value().Interface()),
		})
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		return fmt.Sprintf("%v", pairs[i].Key) < fmt.Sprintf("%v", pairs[j].Key)
	})
	return pairs
}

func (c *cycleDetector) normalizeSlice(rv reflect.Value) any {
	if rv.Kind() == reflect.Slice && rv.IsNil() {
		return nil
	}
	if rv.Kind() == reflect.Slice {
		ptr := rv.Pointer()
		if _, seen := c.seen[ptr]; seen {
			return circular
		}
		c.seen[ptr] = struct{}{}
		defer delete(c.seen, ptr)
	}
	out := make([]any, rv.Len())
	for i := 0; i < rv.Len(); i++ {
		out[i] = c.normalize(rv.Index(i).Interface())
	}
	return out
}

func (c *cycleDetector) normalizeStruct(rv reflect.Value) any {
	t := rv.Type()
	switch v := rv.Interface().(type) {
	case time.Time:
		return v.UTC().Format(time.RFC3339)
	case config.Token:
		return v.String()
	}
	out := map[string]any{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() {
			continue
		}
		name, omitEmpty := jsonField(f)
		if name == "-" {
			continue
		}
		val := rv.Field(i)
		if omitEmpty && isEmptyValue(val) {
			continue
		}
		out[name] = c.normalize(val.Interface())
	}
	return out
}

// jsonField resolves the JSON-side name for a struct field, and whether
// its tag asks for the field to be left out when empty, reading
// `json:"name,omitempty"` as encoding/json does. A tag without a name
// leaves the lowerCamelCase rendering of the Go field name.
func jsonField(f reflect.StructField) (string, bool) {
	name, options, _ := strings.Cut(f.Tag.Get("json"), ",")
	if name == "" {
		name = lowerFirst(f.Name)
	}
	return name, slices.Contains(strings.Split(options, ","), "omitempty")
}

// isEmptyValue reports whether v is empty in encoding/json's omitempty
// sense: false, 0, a nil pointer or interface, or an array, map, slice
// or string of length zero. A struct is never empty.
func isEmptyValue(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Array, reflect.Map, reflect.Slice, reflect.String:
		return v.Len() == 0
	case reflect.Bool,
		reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Uintptr,
		reflect.Float32, reflect.Float64,
		reflect.Interface, reflect.Pointer:
		return v.IsZero()
	}
	return false
}

func lowerFirst(s string) string {
	if s == "" {
		return s
	}
	r := []rune(s)
	if r[0] >= 'A' && r[0] <= 'Z' {
		r[0] = r[0] - 'A' + 'a'
	}
	return string(r)
}
