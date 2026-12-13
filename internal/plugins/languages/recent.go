// Package languages — recent.go implements the "languages.recent"
// sub-mode of the M4 languages plugin. It walks PushEvents from the
// account's events feed (plugins.Provider.Events), fetches the changed file lists from
// /repos/<owner>/<name>/commits/<sha> (or the compare API for pushes
// without payload.commits), runs each filename through
// go-enry, and aggregates byte counts per language using the same
// favorites/other split as standard mode.
//
// The runtime is unconditionally compiled (no build tag) so the plugin
// registry sees a "languages.recent" entry on every build. The heavy
// test fixtures sit behind //go:build heavy in recent_heavy_test.go.
package languages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net"
	"slices"
	"sort"
	"strings"
	"time"

	enry "github.com/go-enry/go-enry/v2"
	enrydata "github.com/go-enry/go-enry/v2/data"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// RecentName is the canonical plugin slug for the recent sub-mode.
const RecentName = "languages.recent"

// RecentPlugin is the singleton registered with the global plugin
// registry. It runs the recent-mode aggregation against the account's
// events feed.
var RecentPlugin plugins.Plugin = &recentPlugin{}

func init() {
	plugins.Register(RecentPlugin)
}

type recentPlugin struct{}

func (p *recentPlugin) Name() string { return RecentName }

// RecentResult is the JSON payload published under
// data.Plugins["languages.recent"]. Field set mirrors data-model E-011.
type RecentResult struct {
	Skipped       bool                   `json:"skipped,omitempty"`
	SkippedReason string                 `json:"-"`
	Favorites     []plugins.LanguageStat `json:"favorites"`
	Other         plugins.LanguageStat   `json:"other"`
	Days          int                    `json:"days"`
	Load          int                    `json:"load"`
	Total         int                    `json:"total"`
	Files         int                    `json:"files"`
	Commits       int                    `json:"commits"`
	Latest        int                    `json:"latest"`
	Repos         []string               `json:"repos"`
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (r *RecentResult) IsSkipped() bool { return r != nil && r.Skipped }

type recentInputs struct {
	days       int
	load       int
	categories map[string]struct{}
	sections   []string
	// pluginInputs is reused to keep alias / ignored / skipped handling
	// in sync with standard mode.
	standard inputs
}

func (p *recentPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if pc == nil || pc.Data == nil {
		return nil, nil
	}
	in := parseRecentInputs(pc.Inputs)
	// Gate on `plugin_languages` truthy + sections containing
	// "recently-used". The plugin shares a top-level slug with standard
	// mode, so it only fires when both the languages dispatcher and the
	// recently-used section flag are on.
	if !pluginutil.Truthy(pc.Inputs["plugin_languages"]) {
		return &RecentResult{
			Skipped:       true,
			SkippedReason: "plugin_languages not enabled",
			Favorites:     []plugins.LanguageStat{},
			Days:          in.days,
			Load:          in.load,
			Repos:         []string{},
		}, nil
	}
	if !slices.Contains(in.sections, "recently-used") {
		return &RecentResult{
			Skipped:       true,
			SkippedReason: "recently-used section not requested",
			Favorites:     []plugins.LanguageStat{},
			Days:          in.days,
			Load:          in.load,
			Repos:         []string{},
		}, nil
	}
	if !pluginutil.ExtrasEnabled(pc.Inputs, "extras.metrics.run.linguist") {
		return &RecentResult{
			Skipped:       true,
			SkippedReason: "linguist disabled via extras",
			Favorites:     []plugins.LanguageStat{},
			Days:          in.days,
			Load:          in.load,
			Repos:         []string{},
		}, nil
	}
	if pc.REST == nil {
		return &RecentResult{
			Skipped:       true,
			SkippedReason: "REST client unavailable",
			Favorites:     []plugins.LanguageStat{},
			Days:          in.days,
			Load:          in.load,
			Repos:         []string{},
		}, nil
	}
	if recentLoginFromInputs(pc.Inputs) == "" {
		return &RecentResult{
			Skipped:       true,
			SkippedReason: "no login",
			Favorites:     []plugins.LanguageStat{},
			Days:          in.days,
			Load:          in.load,
			Repos:         []string{},
		}, nil
	}
	if pc.Provider == nil {
		return &RecentResult{
			Skipped:       true,
			SkippedReason: "data provider unavailable",
			Favorites:     []plugins.LanguageStat{},
			Days:          in.days,
			Load:          in.load,
			Repos:         []string{},
		}, nil
	}

	// plugin_languages_recent_days 0 keeps pushes of any age. The zero
	// cutoff tells EventsCover that no window bounds the feed, so a feed
	// that failed part way stays an error.
	var cutoff time.Time
	if in.days > 0 {
		cutoff = time.Now().UTC().AddDate(0, 0, -in.days)
	}

	pushes, err := pushEvents(ctx, pc, in.load, cutoff)
	if err != nil {
		wrapped := fmt.Errorf("languages.recent: %w", err)
		if isTransientFetchError(err) {
			return nil, xerrors.NewRetryableError(wrapped)
		}
		return nil, wrapped
	}

	// Per-language accumulator. The standard-mode alias / ignored maps
	// apply here so users get one consistent view across modes.
	type acc struct {
		size  int
		count int
		color string
	}
	totals := map[string]*acc{}
	seenRepos := map[string]struct{}{}
	repos := []string{}
	// Upstream stats.recent counters: total edited bytes, edited files
	// (summed per commit / push), analysed commits.
	var totalEdited, editedFiles, commitCount int
	var oldest time.Time
	// accumulate folds a commit/push file list into the per-language byte
	// totals, applying the standard-mode alias / ignored / category
	// filters so recent mode stays consistent with most-used mode.
	accumulate := func(files []rawCommitFile) {
		editedFiles += len(files)
		for _, f := range files {
			if n := f.Additions + f.Deletions; n > 0 {
				totalEdited += n
			}
			lang := enry.GetLanguage(f.Filename, nil)
			if lang == "" {
				continue
			}
			lang = canonicalLanguage(lang, in.standard.aliases)
			if _, drop := in.standard.ignored[lang]; drop {
				continue
			}
			if !categoryAllowed(lang, in.categories) {
				continue
			}
			bytes := f.Additions + f.Deletions
			if bytes <= 0 {
				continue
			}
			a, ok := totals[lang]
			if !ok {
				a = &acc{}
				totals[lang] = a
			}
			a.size += bytes
			a.count++
			if a.color == "" {
				a.color = colorFor(lang, in.standard.colors)
			}
		}
	}

	// A push to a hidden repository still counts toward the languages,
	// but the repository is fetched by ID and named in neither Repos nor
	// the fetch errors.
	for _, pe := range pushes {
		if pe.CreatedAt.Before(cutoff) || in.standard.skipped.HasEvent(pe.Repo) {
			continue
		}
		repoPath := "/repos/" + pe.Repo.Name
		fetchError := func(err error) error { return err }
		if hidden := pe.Repo.Hidden; hidden != nil {
			repoPath, fetchError = hidden.RESTPath(), hidden.Error
		}
		if _, seen := seenRepos[pe.Repo.Name]; !seen && pe.Repo.Hidden == nil {
			seenRepos[pe.Repo.Name] = struct{}{}
			repos = append(repos, pe.Repo.Name)
		}
		oldest = pe.CreatedAt
		// Prefer the explicit per-commit list when the events payload
		// still carries it. GitHub increasingly omits payload.commits
		// (leaving only before/head); in that case resolve the pushed
		// range through the compare API, mirroring the gh-metrics fork
		// of upstream metrics.
		if shas := pe.CommitSHAs; len(shas) > 0 {
			for _, sha := range shas {
				files, err := fetchCommitFiles(ctx, pc, repoPath, sha)
				if err != nil {
					// Best-effort: a single commit miss should not abort
					// the whole walk. Record once on Data.Errors so
					// callers can see the degraded path.
					pc.Data.AppendError(fetchError(fmt.Errorf("languages.recent: commit %s/%s: %w", pe.Repo.Label(), sha, err)))
					continue
				}
				commitCount++
				accumulate(files)
			}
			continue
		}
		files, pushCommits, err := fetchPushFiles(ctx, pc, repoPath, pe.BeforeSHA, pe.HeadSHA)
		if err != nil {
			// Best-effort: a single push miss should not abort the walk.
			pc.Data.AppendError(fetchError(fmt.Errorf("languages.recent: push %s (%s..%s): %w",
				pe.Repo.Label(), shortSHA(pe.BeforeSHA), shortSHA(pe.HeadSHA), err)))
			continue
		}
		commitCount += pushCommits
		accumulate(files)
	}
	latest := 0
	if !oldest.IsZero() {
		latest = int(math.Round(time.Since(oldest).Hours() / 24))
	}

	totalBytes := 0
	for _, a := range totals {
		totalBytes += a.size
	}
	if totalBytes == 0 {
		// PushEvent 0 件 / no analyzable files → empty Favorites, NOT
		// skipped per contract §1.6.
		return &RecentResult{
			Favorites: []plugins.LanguageStat{},
			Days:      in.days,
			Load:      len(pushes),
			Repos:     repos,
		}, nil
	}

	stats := make([]plugins.LanguageStat, 0, len(totals))
	for name, a := range totals {
		stats = append(stats, plugins.LanguageStat{
			Name:  name,
			Color: a.color,
			Size:  a.size,
			Count: a.count,
			Value: float64(a.size) / float64(totalBytes),
		})
	}
	sort.SliceStable(stats, func(i, j int) bool {
		if stats[i].Size != stats[j].Size {
			return stats[i].Size > stats[j].Size
		}
		return stats[i].Name < stats[j].Name
	})

	limit := in.standard.limit
	if limit <= 0 || limit > len(stats) {
		limit = len(stats)
	}
	favorites := append([]plugins.LanguageStat(nil), stats[:limit]...)
	other := plugins.LanguageStat{Name: "Other", Color: "#cccccc"}
	if in.standard.other && limit < len(stats) {
		for _, s := range stats[limit:] {
			other.Size += s.Size
			other.Count += s.Count
		}
		other.Value = float64(other.Size) / float64(totalBytes)
	}

	return &RecentResult{
		Favorites: favorites,
		Other:     other,
		Days:      in.days,
		Load:      len(pushes),
		Total:     totalEdited,
		Files:     editedFiles,
		Commits:   commitCount,
		Latest:    latest,
		Repos:     repos,
	}, nil
}

// --- REST plumbing ---------------------------------------------------

type rawCommitFile struct {
	Filename  string `json:"filename"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

type rawCommit struct {
	Files []rawCommitFile `json:"files"`
}

// pushEvents returns the PushEvents among the first load events of the
// account's events feed (plugins.Provider.Events), as upstream. A feed
// that failed part way still serves when it reaches back past cutoff.
func pushEvents(ctx context.Context, pc *plugins.PluginContext, load int, cutoff time.Time) ([]plugins.Event, error) {
	events, err := pc.Provider.Events(ctx, load)
	if err != nil && !plugins.EventsCover(events, err, cutoff) {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(events), func(e plugins.Event) bool {
		return e.Type != plugins.EventTypePush
	}), nil
}

// fetchCommitFiles loads the files a commit changed in the repository
// at the REST path repoPath.
func fetchCommitFiles(ctx context.Context, pc *plugins.PluginContext, repoPath, sha string) ([]rawCommitFile, error) {
	path := repoPath + "/commits/" + sha
	body, resp, err := pc.REST.Get(ctx, path, nil)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, errors.New("languages.recent: nil response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, &recentFetchStatusError{status: resp.StatusCode}
	}
	var c rawCommit
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, fmt.Errorf("languages.recent: decode commit: %w", err)
	}
	return c.Files, nil
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

// rawCompare is the subset of the /compare response we consume: the
// aggregated file list across the pushed range.
type rawCompare struct {
	TotalCommits int             `json:"total_commits"`
	Files        []rawCommitFile `json:"files"`
}

// fetchPushFiles resolves the files changed by a push via the compare API
// ({repoPath}/compare/{before}...{head}), which aggregates
// additions/deletions across every commit in the pushed range. This
// avoids depending on payload.commits, which GitHub frequently omits from
// the events feed. New-branch pushes carry an all-zero `before` with
// nothing to diff from, so fall back to the head commit alone. The int
// result is the number of commits the push covers.
func fetchPushFiles(ctx context.Context, pc *plugins.PluginContext, repoPath, before, head string) ([]rawCommitFile, int, error) {
	if head == "" {
		return nil, 0, nil
	}
	if pluginutil.IsZeroSHA(before) {
		files, err := fetchCommitFiles(ctx, pc, repoPath, head)
		return files, 1, err
	}
	path := fmt.Sprintf("%s/compare/%s...%s", repoPath, before, head)
	body, resp, err := pc.REST.Get(ctx, path, nil)
	if err != nil {
		return nil, 0, err
	}
	if resp == nil {
		return nil, 0, errors.New("languages.recent: nil response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, 0, &recentFetchStatusError{status: resp.StatusCode}
	}
	var c rawCompare
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, 0, fmt.Errorf("languages.recent: decode compare: %w", err)
	}
	return c.Files, c.TotalCommits, nil
}

// --- input parsing ---------------------------------------------------

func parseRecentInputs(in map[string]any) recentInputs {
	out := recentInputs{
		days:       pluginutil.DefaultInt("plugin_languages_recent_days"),
		load:       pluginutil.DefaultInt("plugin_languages_recent_load"),
		categories: map[string]struct{}{},
		sections:   pluginutil.DefaultCSV("plugin_languages_sections"),
		standard:   parseInputs(in),
	}
	if v, ok := pluginutil.ReadInt(in, "plugin_languages_recent_days"); ok {
		out.days = v
	}
	// Non-positive load would panic in pushEvents
	// (make(..., 0, load)); keep the default instead.
	if v, ok := pluginutil.ReadInt(in, "plugin_languages_recent_load"); ok && v > 0 {
		out.load = v
	}
	cats := pluginutil.ReadCSV(in, "plugin_languages_recent_categories")
	if len(cats) == 0 {
		cats = pluginutil.DefaultCSV("plugin_languages_recent_categories")
	}
	for _, c := range cats {
		out.categories[strings.ToLower(c)] = struct{}{}
	}
	if v, ok := in["plugin_languages_sections"]; ok {
		out.sections = pluginutil.ReadCSVValue(v)
		if len(out.sections) == 0 {
			out.sections = pluginutil.DefaultCSV("plugin_languages_sections")
		}
	}
	return out
}

func recentLoginFromInputs(in map[string]any) string {
	return pluginutil.LoginFromInputs(in)
}

func categoryAllowed(lang string, allowed map[string]struct{}) bool {
	if len(allowed) == 0 {
		return true
	}
	info, err := enry.GetLanguageInfo(lang)
	if err != nil {
		return false
	}
	cat := strings.ToLower(typeToString(info.Type))
	_, ok := allowed[cat]
	return ok
}

func typeToString(t enrydata.Type) string {
	switch t {
	case enrydata.TypeProgramming:
		return "programming"
	case enrydata.TypeMarkup:
		return "markup"
	case enrydata.TypeProse:
		return "prose"
	case enrydata.TypeData:
		return "data"
	default:
		return "unknown"
	}
}

func colorFor(lang string, overrides map[string]string) string {
	if c, ok := overrides[lang]; ok {
		return c
	}
	info, err := enry.GetLanguageInfo(lang)
	if err != nil {
		return ""
	}
	return info.Color
}

// --- error classification --------------------------------------------

type recentFetchStatusError struct {
	status int
}

func (e *recentFetchStatusError) Error() string {
	return fmt.Sprintf("languages.recent: status %d", e.status)
}

func isTransientFetchError(err error) bool {
	var statusErr *recentFetchStatusError
	if errors.As(err, &statusErr) {
		return statusErr.status >= 500
	}
	var eventsErr *plugins.EventsStatusError
	if errors.As(err, &eventsErr) {
		return eventsErr.Status >= 500
	}
	var netErr net.Error
	if errors.As(err, &netErr) && netErr.Timeout() {
		return true
	}
	if msg := err.Error(); strings.Contains(msg, "giving up after") {
		return true
	}
	return false
}
