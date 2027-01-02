// Package stargazers owns the "stargazers" plugin.
//
// It surfaces two variants: the base cumulative / daily-increment
// chart (classic / graph), and the "worldmap" origins map that plots
// each stargazer's declared location on a Natural Earth base map. The
// worldmap uses the offline geocoder in internal/geo — no external API
// is contacted at render time.
package stargazers

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/geo"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/metadata"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Name is the canonical plugin slug.
const Name = "stargazers"

const (
	chartsTypeClassic  = "classic"
	chartsTypeGraph    = "graph"
	chartsTypeChartist = "chartist"
)

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &stargazersPlugin{}

func init() {
	plugins.Register(Plugin)
}

type stargazersPlugin struct{}

func (p *stargazersPlugin) Name() string { return Name }

// Result is the JSON payload published under data.Plugins["stargazers"].
// Worldmap is present when requested and at least one location resolves.
type Result struct {
	Skipped       bool                `json:"skipped,omitempty"`
	SkippedReason string              `json:"-"`
	Mode          string              `json:"mode,omitempty"`
	List          []Stargazer         `json:"list"`
	Charts        StargazersCharts    `json:"charts"`
	Worldmap      *StargazersWorldmap `json:"worldmap,omitempty"`
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (r *Result) IsSkipped() bool { return r != nil && r.Skipped }

// Stargazer represents one starrer.
type Stargazer struct {
	Login     string    `json:"login"`
	StarredAt time.Time `json:"starredAt"`
	Location  string    `json:"location"`
}

// StargazersCharts is the chart data slice.
type StargazersCharts struct {
	Type   string       `json:"type"`
	Series []ChartPoint `json:"series"`
	// Unlisted counts stars on repositories where GitHub returns no
	// history. Their dates are unknown, so they are excluded from Series.
	Unlisted int `json:"unlisted,omitempty"`
}

// ChartPoint is one data point on the stargazers chart.
type ChartPoint struct {
	Date  time.Time `json:"date"`
	Count int       `json:"count"`
	New   int       `json:"new,omitempty"`
}

// daysInput is the input naming the chart window in days.
const daysInput = "plugin_stargazers_days"

// StargazersWorldmap carries the geocoded stargazer origins used by
// the worldmap variant. Points are deduplicated by (lat,lng) — each
// entry represents a unique location and its Count is the number of
// stargazers whose profile resolved there.
type StargazersWorldmap struct {
	Points []WorldmapPoint `json:"points"`
}

// WorldmapPoint is one aggregated marker on the worldmap.
type WorldmapPoint struct {
	// Location is the resolved place label (city or country name)
	// preserved for tooltip / debugging use. Not necessarily unique.
	Location string `json:"location"`
	// Lat / Lng are the geocoded coordinates. Two stargazers that
	// resolved to the same coordinates share one WorldmapPoint.
	Lat float64 `json:"lat"`
	Lng float64 `json:"lng"`
	// Count is the number of stargazers mapped to this point.
	Count int `json:"count"`
}

// Run counts daily stars for the chart window. The worldmap needs
// locations from all dates. Hidden repositories are fetched by ID
// through REST, which supplies dates but no locations.
func (p *stargazersPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	base := &Result{
		Mode:   plugins.AggregationMode(pc.Data),
		List:   []Stargazer{},
		Charts: StargazersCharts{Type: selectedChartsType(pc.Inputs), Series: []ChartPoint{}},
	}
	if !isTruthy(pc.Inputs["plugin_stargazers"]) {
		base.Skipped = true
		base.SkippedReason = plugins.SkipReasonDisabled
		return base, nil
	}
	repos, err := repositoryList(ctx, pc)
	if err != nil {
		base.Skipped = true
		base.SkippedReason = "repository list unavailable"
		pc.Data.AppendError(xerrors.NewRetryableError(fmt.Errorf("%s: %w", Name, err)))
		return base, nil
	}
	now := pc.Now().UTC()
	days := stargazersDays(ctx, pc)
	worldmap := isTruthy(pc.Inputs["plugin_stargazers_worldmap"])
	var since time.Time
	if !worldmap {
		since = dayStart(now).AddDate(0, 0, 1-days)
	}
	firstPages, err := fetchFirstPages(ctx, pc.GraphQL, repos)
	if err != nil {
		return skipFetch(pc, base, err), nil
	}
	total := 0
	var stars []Stargazer
	for _, repo := range repos {
		if repo.Stars == 0 {
			continue
		}
		repoTotal := repo.Stars
		var repoStars []Stargazer
		if repo.Hidden != nil {
			repoStars, err = fetchHiddenStargazers(ctx, pc.REST, repo.Hidden)
			if err == nil && len(repoStars) == 0 {
				base.Charts.Unlisted += repo.Stars
				continue
			}
		} else {
			page := firstPages[repo.NodeID]
			// Check before filtering by date. A nonempty page of old
			// stars still gives a valid baseline for the chart window.
			if page == nil || len(page.Edges) == 0 {
				base.Charts.Unlisted += repo.Stars
				continue
			}
			repoStars, repoTotal, err = fetchStargazers(ctx, pc.GraphQL, repo, page, since)
		}
		if err != nil {
			return skipFetch(pc, base, err), nil
		}
		total += repoTotal
		stars = append(stars, repoStars...)
	}
	if base.Charts.Unlisted > 0 && total == 0 {
		return base, nil
	}
	base.Charts.Series = buildSeriesAt(stars, total, now, days)
	if worldmap {
		base.Worldmap = buildWorldmap(stars, pc)
	}
	return base, nil
}

// repositoryList returns the account's repository list from the shared
// data provider.
func repositoryList(ctx context.Context, pc *plugins.PluginContext) ([]plugins.Repository, error) {
	return pc.Provider.Repositories(ctx)
}

// skipFetch marks result skipped for err, a failed stargazers request,
// and records err as retryable.
func skipFetch(pc *plugins.PluginContext, result *Result, err error) *Result {
	result.Skipped = true
	result.SkippedReason = "GraphQL fetch failed"
	pc.Data.AppendError(xerrors.NewRetryableError(fmt.Errorf("%s: %w", Name, err)))
	return result
}

// firstPagesBatch is how many repositories one query reads the first
// stargazers page of. Each page holds up to 100 stargazers, and GitHub
// ends a query that takes longer than 10 seconds.
const firstPagesBatch = 10

// fetchFirstPages returns the newest page of stargazers of every starred
// repository in repos that is not hidden, by node ID.
func fetchFirstPages(ctx context.Context, client *githubapi.GraphQL, repos []plugins.Repository) (map[string]*githubapi.StargazersPage, error) {
	var ids []string
	for _, repo := range repos {
		if repo.Stars > 0 && repo.Hidden == nil {
			ids = append(ids, repo.NodeID)
		}
	}
	pages := make(map[string]*githubapi.StargazersPage, len(ids))
	for batch := range slices.Chunk(ids, firstPagesBatch) {
		resp, err := client.RepositoriesStargazers(ctx, batch)
		if err != nil {
			return nil, err
		}
		for _, node := range resp.Nodes {
			if node == nil {
				continue
			}
			if repo, ok := (*node).(*githubapi.RepositoriesStargazersNodesRepository); ok {
				pages[repo.Id] = repo.Stargazers
			}
		}
	}
	return pages, nil
}

// fetchStargazers returns the stargazers of repo since the given time and
// its total, following the pages after page, its newest one. A zero since
// includes all dates.
func fetchStargazers(
	ctx context.Context, client *githubapi.GraphQL, repo plugins.Repository, page *githubapi.StargazersPage, since time.Time,
) ([]Stargazer, int, error) {
	// Use the total from the same page as the newest stars. Later
	// additions are outside the history covered by its cursor.
	total := page.TotalCount
	owner, name, _ := strings.Cut(repo.NameWithOwner, "/")
	var out []Stargazer
	for {
		for _, edge := range page.Edges {
			if edge == nil {
				continue
			}
			if edge.StarredAt.Before(since) {
				return out, total, nil
			}
			star := Stargazer{StarredAt: edge.StarredAt}
			if edge.Node != nil {
				star.Login = edge.Node.Login
				if edge.Node.Location != nil {
					star.Location = *edge.Node.Location
				}
			}
			out = append(out, star)
		}
		info := page.PageInfo
		if info == nil || !info.HasNextPage || info.EndCursor == nil || len(page.Edges) == 0 {
			return out, total, nil
		}
		resp, err := client.RepositoryStargazers(ctx, owner, name, info.EndCursor)
		if err != nil {
			return nil, 0, err
		}
		if resp.Repository == nil || resp.Repository.Stargazers == nil {
			return out, total, nil
		}
		page = resp.Repository.Stargazers
	}
}

// hiddenStargazersPerPage is the REST page size, GitHub's largest.
const hiddenStargazersPerPage = 100

// fetchHiddenStargazers returns every stargazer of a private repository
// whose name is hidden, oldest first, from the REST API by its ID. The
// REST list carries star dates and logins but no locations, so these
// stargazers add to the chart and not to the worldmap. Errors word the
// repository as hidden.Error does.
func fetchHiddenStargazers(ctx context.Context, rest *githubapi.REST, hidden *plugins.HiddenRepository) ([]Stargazer, error) {
	// The star media type adds starred_at to each entry.
	header := http.Header{"Accept": []string{"application/vnd.github.star+json"}}
	var out []Stargazer
	for page := 1; ; page++ {
		path := fmt.Sprintf("%s/stargazers?per_page=%d&page=%d", hidden.RESTPath(), hiddenStargazersPerPage, page)
		body, resp, err := rest.Get(ctx, path, header)
		if err != nil {
			return nil, hidden.Error(err)
		}
		if resp == nil {
			return nil, hidden.Error(fmt.Errorf("GET %s: no response", path))
		}
		if resp.StatusCode != http.StatusOK {
			return nil, hidden.Error(fmt.Errorf("GET %s: status %d", path, resp.StatusCode))
		}
		var entries []struct {
			StarredAt time.Time `json:"starred_at"`
			User      *struct {
				Login string `json:"login"`
			} `json:"user"`
		}
		if err := json.Unmarshal(body, &entries); err != nil {
			return nil, hidden.Error(fmt.Errorf("GET %s: decode: %w", path, err))
		}
		for _, entry := range entries {
			star := Stargazer{StarredAt: entry.StarredAt}
			if entry.User != nil {
				star.Login = entry.User.Login
			}
			out = append(out, star)
		}
		if len(entries) < hiddenStargazersPerPage {
			return out, nil
		}
	}
}

// buildWorldmap turns the fetched stargazers into a deduplicated list
// of WorldmapPoints. Each stargazer's location is normalized and
// resolved through the offline geocoder; unresolvable entries are
// dropped silently (they are the majority — most GitHub users leave
// location empty).
func buildWorldmap(stars []Stargazer, pc *plugins.PluginContext) *StargazersWorldmap {
	geocoder := geo.Default()
	// Dedupe by rounded lat/lng so nearby markers merge — the map is
	// 480×240 px and sub-degree precision is invisible at that scale.
	type key struct{ lat, lng float64 }
	agg := map[key]*WorldmapPoint{}
	// Dedupe by unique stargazer login within a single run so a user
	// starring several of the owner's repos still contributes exactly
	// one marker weight — otherwise a mildly popular repo owner would
	// see spurious clustering.
	seenLogin := map[string]struct{}{}
	for _, star := range stars {
		if star.Login != "" {
			if _, ok := seenLogin[star.Login]; ok {
				continue
			}
			seenLogin[star.Login] = struct{}{}
		}
		loc := strings.TrimSpace(star.Location)
		if loc == "" {
			continue
		}
		resolved, ok := geocoder.Lookup(loc)
		if !ok {
			if pc.Logger != nil {
				pc.Logger.Debug("stargazers.worldmap: geocode miss", "location", loc)
			}
			continue
		}
		k := key{
			lat: roundCoord(resolved.Lat),
			lng: roundCoord(resolved.Lng),
		}
		if p, exists := agg[k]; exists {
			p.Count++
			continue
		}
		agg[k] = &WorldmapPoint{
			Location: loc,
			Lat:      k.lat,
			Lng:      k.lng,
			Count:    1,
		}
	}
	if len(agg) == 0 {
		return nil
	}
	out := make([]WorldmapPoint, 0, len(agg))
	for _, p := range agg {
		out = append(out, *p)
	}
	sortWorldmapPoints(out)
	return &StargazersWorldmap{Points: out}
}

// roundCoord rounds a coordinate to two decimals so slightly different
// city entries collapse into one marker.
func roundCoord(v float64) float64 {
	return float64(int(v*100+sign(v)*0.5)) / 100
}

func sign(v float64) float64 {
	if v < 0 {
		return -1
	}
	return 1
}

// sortWorldmapPoints orders points by descending Count, then by lat and
// lng, so a stable JSON serialization is produced.
func sortWorldmapPoints(pts []WorldmapPoint) {
	// Small N, insertion sort keeps output deterministic without
	// pulling in sort.SliceStable's allocations.
	for i := 1; i < len(pts); i++ {
		for j := i; j > 0 && worldmapLess(pts[j], pts[j-1]); j-- {
			pts[j-1], pts[j] = pts[j], pts[j-1]
		}
	}
}

func worldmapLess(a, b WorldmapPoint) bool {
	if a.Count != b.Count {
		return a.Count > b.Count
	}
	if a.Lat != b.Lat {
		return a.Lat < b.Lat
	}
	return a.Lng < b.Lng
}

// stargazersDays resolves `plugin_stargazers_days`: the number of daily
// buckets ending today. Zero (and a negative value, below the metadata
// minimum) means the account's age in whole days, as upstream computes
// it from `data.user.createdAt`, held to the input's metadata maximum.
// When the creation date is unknown, or the account is less than a day
// old, the window falls back to the default and to a single day
// respectively.
func stargazersDays(ctx context.Context, pc *plugins.PluginContext) int {
	days := pluginutil.ReadIntDefault(pc.Inputs, daysInput)
	if days > 0 {
		return days
	}
	created := accountCreatedAt(ctx, pc)
	if created.IsZero() {
		return pluginutil.DefaultInt(daysInput)
	}
	age := int(pc.Now().Sub(created).Hours() / 24)
	if age < 0 {
		age = -age
	}
	age = max(age, 1)
	if limit := metadata.Inputs()[daysInput].Max; limit != nil {
		age = min(age, int(*limit))
	}
	return age
}

// accountCreatedAt returns the creation date of the user or organization
// the card is drawn for, from the data provider's profile, else the
// zero time.
func accountCreatedAt(ctx context.Context, pc *plugins.PluginContext) time.Time {
	prof, err := pc.Provider.Profile(ctx)
	if err != nil || prof == nil {
		return time.Time{}
	}
	return profileCreatedAt(prof.User, prof.Organization)
}

// profileCreatedAt returns the creation date of user, else of org, else
// the zero time.
func profileCreatedAt(user *plugins.User, org *plugins.Organization) time.Time {
	switch {
	case user != nil:
		return user.CreatedAt
	case org != nil:
		return org.CreatedAt
	}
	return time.Time{}
}

// buildSeriesAt buckets the star dates into a daily window of the given
// number of days ending on now's day, and accumulates them into a
// cumulative series. The total can lag the fetched stars, particularly
// for hidden repositories whose total comes from the repository list.
// Keep the initial count nonnegative in that case.
func buildSeriesAt(stars []Stargazer, total int, now time.Time, days int) []ChartPoint {
	total = max(total, len(stars))
	end := dayStart(now.UTC())
	start := end.AddDate(0, 0, -(days - 1))
	daily := map[string]int{}
	windowStars := 0
	for _, star := range stars {
		starred := dayStart(star.StarredAt.UTC())
		if starred.Before(start) || starred.After(end) {
			continue
		}
		daily[dayKey(starred)]++
		windowStars++
	}
	out := make([]ChartPoint, 0, days)
	cum := total - windowStars
	for i := range days {
		day := start.AddDate(0, 0, i)
		newStars := daily[dayKey(day)]
		cum += newStars
		out = append(out, ChartPoint{Date: day, Count: cum, New: newStars})
	}
	return out
}

func dayStart(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func dayKey(t time.Time) string {
	return dayStart(t).Format("2006-01-02")
}

func isTruthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "true" || s == "1" || s == "yes"
	}
	return false
}

// selectedChartsType resolves the user-supplied
// `plugin_stargazers_charts_type` input into a canonical chart type.
//
// The resolution is a switch keyed on the lower-cased, trimmed input so
// new aliases can be added with a single extra case. Unknown or empty
// values fall back to the upstream default `classic`.
//
// `chartist` is deprecated upstream and treated as an alias of `graph`
// (see metadata.yml). Existing configs that still pass `chartist` will
// continue to work without any change.
func selectedChartsType(inputs map[string]any) string {
	raw, ok := inputs["plugin_stargazers_charts_type"]
	if !ok {
		return chartsTypeClassic
	}
	s, ok := raw.(string)
	if !ok {
		return chartsTypeClassic
	}
	switch strings.ToLower(strings.TrimSpace(s)) {
	case chartsTypeGraph, chartsTypeChartist:
		return chartsTypeGraph
	default:
		return chartsTypeClassic
	}
}
