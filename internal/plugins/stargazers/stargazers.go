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
	"strings"
	"sync"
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
// Worldmap is populated when plugin_stargazers_worldmap is truthy and
// nil otherwise.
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
}

// ChartPoint is one data point on the stargazers chart.
type ChartPoint struct {
	Date  time.Time `json:"date"`
	Count int       `json:"count"`
	New   int       `json:"new,omitempty"`
}

// daysInput is the input naming the chart window in days.
const daysInput = "plugin_stargazers_days"

var (
	nowMu   sync.RWMutex
	nowFunc = func() time.Time { return time.Now().UTC() }
)

// SetNowForTest overrides the stargazers clock and returns a restore function.
func SetNowForTest(fn func() time.Time) func() {
	nowMu.Lock()
	old := nowFunc
	nowFunc = fn
	nowMu.Unlock()
	return func() {
		nowMu.Lock()
		nowFunc = old
		nowMu.Unlock()
	}
}

func currentNow() time.Time {
	nowMu.RLock()
	fn := nowFunc
	nowMu.RUnlock()
	return fn()
}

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

// Run builds the stargazers chart and, when requested, the worldmap
// variant, as upstream does: it pages through every stargazer of each
// repository in the account's repository list (the base plugin's list,
// honouring repositories_forks; the single target repository in
// repository mode), buckets the star dates into daily counts, and
// geocodes each stargazer's declared location for the worldmap. A
// private repository whose name is hidden is read through the REST API
// by its ID instead, which gives star dates but no locations. The
// cumulative series ends at the stargazer total of that same list.
//
// Two legacy inputs are silently accepted for backward compatibility
// with upstream configs: `plugin_stargazers_worldmap_token` (a Google
// Maps API key upstream — irrelevant here since the geocoder is
// offline) and `plugin_stargazers_worldmap_sample` (a subsampling knob
// upstream that only mattered for API cost — no-op here because
// geocoding is free and deterministic).
func (p *stargazersPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if pc == nil || pc.Data == nil {
		return nil, nil
	}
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
	if pc.GraphQL == nil {
		base.Skipped = true
		base.SkippedReason = "GraphQL client unavailable"
		return base, nil
	}
	repos, err := repositoryList(ctx, pc)
	if err != nil {
		base.Skipped = true
		base.SkippedReason = "repository list unavailable"
		pc.Data.AppendError(xerrors.NewRetryableError(err))
		return base, nil
	}
	total := 0
	var stars []Stargazer
	for _, repo := range repos {
		total += repo.Stars
		var repoStars []Stargazer
		if repo.Hidden != nil {
			repoStars, err = fetchHiddenStargazers(ctx, pc.REST, repo.Hidden)
		} else {
			repoStars, err = fetchStargazers(ctx, pc.GraphQL, repo.NameWithOwner)
		}
		if err != nil {
			base.Skipped = true
			base.SkippedReason = "GraphQL fetch failed"
			pc.Data.AppendError(xerrors.NewRetryableError(err))
			return base, nil
		}
		stars = append(stars, repoStars...)
	}
	base.Charts.Series = buildSeriesAt(stars, total, currentNow().UTC(), stargazersDays(ctx, pc))
	if isTruthy(pc.Inputs["plugin_stargazers_worldmap"]) {
		base.Worldmap = buildWorldmap(stars, pc)
	}
	return base, nil
}

// repositoryList returns the account's repository list from the shared
// data provider, falling back to pc.Data.Computed.RepositoryList when no
// provider is wired (unit tests that build the context by hand).
func repositoryList(ctx context.Context, pc *plugins.PluginContext) ([]plugins.Repository, error) {
	if pc.Provider == nil {
		return pc.Data.Computed.RepositoryList, nil
	}
	return pc.Provider.Repositories(ctx)
}

// stargazersClient is the GraphQL call fetchStargazers pages through.
type stargazersClient interface {
	RepositoryStargazers(ctx context.Context, owner, name string, after *string) (*githubapi.RepositoryStargazersResponse, error)
}

// fetchStargazers returns every stargazer of the repository named
// "owner/name", oldest first, paging 100 at a time until GitHub reports
// no further page. A name without an owner, or a repository GitHub does
// not return, yields no stargazers.
func fetchStargazers(ctx context.Context, client stargazersClient, nameWithOwner string) ([]Stargazer, error) {
	owner, name, ok := strings.Cut(nameWithOwner, "/")
	if !ok || owner == "" || name == "" {
		return nil, nil
	}
	var out []Stargazer
	var cursor *string
	for {
		resp, err := client.RepositoryStargazers(ctx, owner, name, cursor)
		if err != nil {
			return nil, err
		}
		if resp == nil || resp.Repository == nil || resp.Repository.Stargazers == nil {
			return out, nil
		}
		conn := resp.Repository.Stargazers
		for _, edge := range conn.Edges {
			if edge == nil {
				continue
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
		page := conn.PageInfo
		if page == nil || !page.HasNextPage || page.EndCursor == nil || len(conn.Edges) == 0 {
			return out, nil
		}
		cursor = page.EndCursor
	}
}

// hiddenStargazersPerPage is the REST page size, GitHub's largest.
const hiddenStargazersPerPage = 100

// fetchHiddenStargazers returns every stargazer of a private repository
// whose name is hidden, oldest first, from the REST API by its ID. The
// REST list carries star dates and logins but no locations, so these
// stargazers add to the chart and not to the worldmap. Errors word the
// repository as hidden.Error does. Without a REST client it returns no
// stargazers.
func fetchHiddenStargazers(ctx context.Context, rest *githubapi.REST, hidden *plugins.HiddenRepository) ([]Stargazer, error) {
	if rest == nil {
		return nil, nil
	}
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

// LookupLocationForSample is an internal helper exposed only so the
// gen-worldmap-sample tool can resolve fixture locations through the
// exact same offline geocoder the plugin uses at runtime. It should
// not be called by other plugins.
func LookupLocationForSample(location string) (geo.Location, bool) {
	return geo.Default().Lookup(location)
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
			if pc != nil && pc.Logger != nil {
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
	age := int(currentNow().Sub(created).Hours() / 24)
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
// the card is drawn for: from the data provider's profile, else from
// pc.Data (unit tests that build the context by hand), else the zero
// time.
func accountCreatedAt(ctx context.Context, pc *plugins.PluginContext) time.Time {
	if pc.Provider != nil {
		if prof, err := pc.Provider.Profile(ctx); err == nil && prof != nil {
			if created := profileCreatedAt(prof.User, prof.Organization); !created.IsZero() {
				return created
			}
		}
	}
	return profileCreatedAt(pc.Data.User, pc.Data.Organization)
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
// cumulative series that ends at total, the stargazer count of the
// repository list. The total is read before the stargazers are fetched,
// so a star given in between can leave it below the stargazers fetched;
// the series then ends at the fetched count instead, which keeps every
// earlier day at zero or more.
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
