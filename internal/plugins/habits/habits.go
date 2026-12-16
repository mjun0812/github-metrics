// Package habits owns the M4 "habits" plugin. It derives "when do
// you commit" stats from the account's recent events feed. The full
// upstream behavior also analyzes commit diffs (lines / indent /
// chars per line) — the M4 MVP wires the day/hour histograms from
// PushEvents only, and exposes the input surface for the diff-based
// facts as a follow-up (commit-diff fetching lands alongside US3).
package habits

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	enry "github.com/go-enry/go-enry/v2"

	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Name is the canonical plugin slug.
const Name = "habits"

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &habitsPlugin{}

func init() {
	plugins.Register(Plugin)
}

type habitsPlugin struct{}

func (p *habitsPlugin) Name() string { return Name }

// Result is the JSON payload published under data.Plugins["habits"].
type Result struct {
	Skipped       bool          `json:"skipped,omitempty"`
	SkippedReason string        `json:"-"`
	Days          int           `json:"days"`
	FactsEnabled  bool          `json:"factsEnabled"`
	ChartsEnabled bool          `json:"chartsEnabled"`
	Facts         HabitFacts    `json:"facts"`
	Charts        HabitCharts   `json:"charts"`
	Linguist      HabitLinguist `json:"linguist"`
	From          int           `json:"from"`
	Trim          bool          `json:"trim"`
	// pushTimes holds when each push Charts counts was made.
	pushTimes []time.Time
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (r *Result) IsSkipped() bool { return r != nil && r.Skipped }

// HabitFacts holds the diff-derived statistics. In M4 MVP these are
// zero-valued because commit-diff fetching is deferred.
type HabitFacts struct {
	LinesPerCommit float64 `json:"linesPerCommit"`
	CharsPerLine   float64 `json:"charsPerLine"`
	CommitsPerDay  float64 `json:"commitsPerDay"`
	IndentStyle    string  `json:"indentStyle"`
}

// HabitCharts holds the per-hour and per-weekday push event histogram.
type HabitCharts struct {
	Hours [24]int `json:"hours"`
	Days  [7]int  `json:"days"`
}

// HabitLinguist holds the "Language activity" breakdown derived from the
// files touched by recent PushEvent commits. Mirrors upstream's
// `plugins.habits.linguist` ({available, ordered}). Available is false
// when no analyzable files were found, which keeps the section out of the
// SVG exactly like upstream's `linguist.available` gate.
type HabitLinguist struct {
	Available bool            `json:"available"`
	Ordered   []LanguageShare `json:"ordered"`
}

// LanguageShare is one (language, share) pair in the Language activity
// chart. Share is the 0..1 fraction of analyzed bytes attributed to the
// language, matching upstream's `linguist.ordered` entries.
type LanguageShare struct {
	Name  string  `json:"name"`
	Share float64 `json:"share"`
}

type rawCommitFile struct {
	Filename  string `json:"filename"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
}

// Run pages the account's events feed looking for PushEvent activity, then
// bins each event into the 24-hour and 7-day histograms. Returns
// Skipped when no events surface so the partial stays out of the SVG.
func (p *habitsPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	factsEnabled := pluginutil.ReadBoolDefault(pc.Inputs, "plugin_habits_facts")
	chartsEnabled := pluginutil.ReadBoolDefault(pc.Inputs, "plugin_habits_charts")
	skipped := func(reason string) *Result {
		return &Result{
			Skipped:       true,
			SkippedReason: reason,
			FactsEnabled:  factsEnabled,
			ChartsEnabled: chartsEnabled,
		}
	}
	if !pluginutil.TruthyInput(pc.Inputs, "plugin_"+Name) {
		return skipped(plugins.SkipReasonDisabled), nil
	}
	if reason, skip := plugins.RequireUserMode(pc, Name); skip {
		return skipped(reason), nil
	}
	if pluginutil.LoginFromInputs(pc.Inputs) == "" {
		return skipped("no login"), nil
	}
	from := pluginutil.ReadIntDefault(pc.Inputs, "plugin_habits_from")
	days := pluginutil.ReadIntDefault(pc.Inputs, "plugin_habits_days")
	trim := pluginutil.ReadBool(pc.Inputs, "plugin_habits_trim")
	langLimit := pluginutil.ReadIntDefault(pc.Inputs, "plugin_habits_languages_limit")
	langThreshold := readPercent(pc.Inputs, "plugin_habits_languages_threshold")

	events, err := pushEvents(ctx, pc, from)
	if err != nil {
		// Treat REST failure as Skipped rather than retryable per
		// contract §2 "Skipped=true, SkippedReason='no recent commits'"
		// for any absence of usable input. Engine still surfaces
		// transport errors via Data.Errors plumbing if needed.
		//nolint:nilerr // intentional: REST failure maps to Skipped
		return skipped("events fetch failed"), nil
	}
	skippedRepos := pluginutil.ReadSkippedRepos(pc.Inputs, "plugin_habits_skipped")
	events = slices.DeleteFunc(events, func(e plugins.Event) bool {
		return skippedRepos.HasEvent(e.Repo)
	})
	if len(events) == 0 {
		return skipped("no recent commits"), nil
	}

	cutoff := time.Now().UTC().AddDate(0, 0, -days)
	pushTimes := make([]time.Time, 0, len(events))
	commitsInWindow := 0
	windowEvents := make([]plugins.Event, 0, len(events))
	for _, e := range events {
		if e.CreatedAt.IsZero() {
			continue
		}
		pushTimes = append(pushTimes, e.CreatedAt)
		if e.CreatedAt.After(cutoff) {
			commitsInWindow++
			windowEvents = append(windowEvents, e)
		}
	}

	facts := HabitFacts{
		IndentStyle: "spaces", // upstream-compat default; real detection lands with diff fetching
	}
	if days > 0 {
		facts.CommitsPerDay = float64(commitsInWindow) / float64(days)
	}

	// Language activity ("linguist"): mirrors upstream habits/index.mjs,
	// which reuses the languages `recent` analyzer to attribute the files
	// touched by in-window PushEvent commits to a language, then renders
	// the share breakdown. Only computed when charts are enabled, matching
	// upstream's `if (charts && extras(...))` gate.
	var linguist HabitLinguist
	if chartsEnabled {
		linguist = computeLinguist(ctx, pc, windowEvents, langLimit, langThreshold)
	}

	result := &Result{
		Days:          days,
		FactsEnabled:  factsEnabled,
		ChartsEnabled: chartsEnabled,
		Facts:         facts,
		Linguist:      linguist,
		From:          from,
		Trim:          trim,
		pushTimes:     pushTimes,
	}
	result.ApplyTimezone(plugins.TimezoneOf(pc.Data))
	return result, nil
}

// ApplyTimezone implements plugins.TimezoneBound: it fills Charts with
// the pushes counted by their hour and weekday in location, as upstream
// shifts created_at by data.config.timezone.offset.
func (r *Result) ApplyTimezone(location *time.Location) {
	var charts HabitCharts
	for _, pushed := range r.pushTimes {
		local := pushed.In(location)
		charts.Hours[local.Hour()]++
		// time.Weekday: Sunday=0 ... Saturday=6, matching upstream's
		// getDay() indexing.
		charts.Days[int(local.Weekday())]++
	}
	r.Charts = charts
}

// computeLinguist walks the files changed by the supplied in-window
// PushEvents, attributes their additions+deletions byte volume to a
// language via go-enry, and returns the ordered share breakdown.
//
// It mirrors upstream's recent-language analyzer: byte counts per
// language, normalized to a 0..1 share of the analyzed total, sorted
// descending, filtered by threshold, then truncated to limit. Available
// is reported true only when at least one analyzable file surfaced, so
// the partial drops the section (like upstream's `linguist.available`)
// when nothing usable was fetched.
//
// Per-commit fetch failures are best-effort: a single miss is recorded on
// Data.Errors and skipped rather than aborting the whole walk.
func computeLinguist(ctx context.Context, pc *plugins.PluginContext, events []plugins.Event, limit int, threshold float64) HabitLinguist {
	totals := map[string]int{}
	accumulate := func(files []rawCommitFile) {
		for _, f := range files {
			lang := enry.GetLanguage(f.Filename, nil)
			if lang == "" {
				continue
			}
			bytes := f.Additions + f.Deletions
			if bytes <= 0 {
				continue
			}
			totals[lang] += bytes
		}
	}

	for _, e := range events {
		if e.Repo.Name == "" && e.Repo.Hidden == nil {
			continue
		}
		// A hidden repository is fetched by ID, and e.FetchError words
		// its fetch errors without its name, its ID or its commits.
		repoPath := "/repos/" + e.Repo.Name
		if hidden := e.Repo.Hidden; hidden != nil {
			repoPath = hidden.RESTPath()
		}
		if shas := e.CommitSHAs; len(shas) > 0 {
			for _, sha := range shas {
				files, err := fetchCommitFiles(ctx, pc, repoPath, sha)
				if err != nil {
					pc.Data.AppendError(e.FetchError(fmt.Errorf("habits: commit %s/%s: %w", e.Repo.Label(), sha, err)))
					continue
				}
				accumulate(files)
			}
			continue
		}
		files, err := fetchPushFiles(ctx, pc, repoPath, e.BeforeSHA, e.HeadSHA)
		if err != nil {
			pc.Data.AppendError(e.FetchError(fmt.Errorf("habits: push %s: %w", e.Repo.Label(), err)))
			continue
		}
		accumulate(files)
	}

	totalBytes := 0
	for _, n := range totals {
		totalBytes += n
	}
	if totalBytes == 0 {
		return HabitLinguist{Available: false, Ordered: []LanguageShare{}}
	}

	ordered := make([]LanguageShare, 0, len(totals))
	for name, n := range totals {
		ordered = append(ordered, LanguageShare{
			Name:  name,
			Share: float64(n) / float64(totalBytes),
		})
	}
	// Sort by share desc, then name asc for deterministic ties.
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].Share != ordered[j].Share {
			return ordered[i].Share > ordered[j].Share
		}
		return ordered[i].Name < ordered[j].Name
	})
	// Apply threshold filter (upstream: `value > threshold`).
	if threshold > 0 {
		filtered := ordered[:0:0]
		for _, ls := range ordered {
			if ls.Share > threshold {
				filtered = append(filtered, ls)
			}
		}
		ordered = filtered
	}
	// Apply display limit (upstream: `slice(0, limit || Infinity)`).
	if limit > 0 && len(ordered) > limit {
		ordered = ordered[:limit]
	}

	return HabitLinguist{Available: true, Ordered: ordered}
}

// pushEvents returns the PushEvents among the first limit events of the
// account's events feed (plugins.Provider.Events), as upstream. limit
// defaults to 100. The charts read every one of them, so a feed that
// failed before limit events is an error.
func pushEvents(ctx context.Context, pc *plugins.PluginContext, limit int) ([]plugins.Event, error) {
	if limit <= 0 {
		limit = 100
	}
	events, err := pc.Provider.Events(ctx, limit)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(slices.Clone(events), func(e plugins.Event) bool {
		return e.Type != plugins.EventTypePush
	}), nil
}

// rawCommit is the subset of {repoPath}/commits/{sha} we consume.
type rawCommit struct {
	Files []rawCommitFile `json:"files"`
}

// rawCompare is the subset of the /compare response we consume.
type rawCompare struct {
	Files []rawCommitFile `json:"files"`
}

// fetchCommitFiles loads the per-file change list for a single commit
// of the repository at the REST path repoPath.
func fetchCommitFiles(ctx context.Context, pc *plugins.PluginContext, repoPath, sha string) ([]rawCommitFile, error) {
	path := repoPath + "/commits/" + sha
	body, resp, err := pc.REST.Get(ctx, path, nil)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, fmt.Errorf("habits: nil response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("habits: status %d", resp.StatusCode)
	}
	var c rawCommit
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, fmt.Errorf("habits: decode commit: %w", err)
	}
	return c.Files, nil
}

// fetchPushFiles resolves the files changed by a push via the compare API
// ({repoPath}/compare/{before}...{head}), which aggregates the
// additions/deletions across the pushed range without depending on
// payload.commits (which GitHub frequently omits from the events feed).
// New-branch pushes carry an all-zero `before`, so fall back to the head
// commit alone. Mirrors languages.recent's fetchPushFiles.
func fetchPushFiles(ctx context.Context, pc *plugins.PluginContext, repoPath, before, head string) ([]rawCommitFile, error) {
	if head == "" {
		return nil, nil
	}
	if pluginutil.IsZeroSHA(before) {
		return fetchCommitFiles(ctx, pc, repoPath, head)
	}
	path := fmt.Sprintf("%s/compare/%s...%s", repoPath, before, head)
	body, resp, err := pc.REST.Get(ctx, path, nil)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, fmt.Errorf("habits: nil response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("habits: status %d", resp.StatusCode)
	}
	var c rawCompare
	if err := json.Unmarshal(body, &c); err != nil {
		return nil, fmt.Errorf("habits: decode compare: %w", err)
	}
	return c.Files, nil
}

// readPercent parses a "N%" string input into a 0..1 fraction, mirroring
// upstream's `Number(threshold.replace(/%$/, "")) / 100`. Missing /
// unparsable values yield 0 (no threshold).
func readPercent(in map[string]any, key string) float64 {
	v, ok := in[key]
	if !ok {
		return 0
	}
	s, ok := v.(string)
	if !ok {
		// Numeric inputs are treated as already-percent values.
		switch x := v.(type) {
		case float64:
			return x / 100
		case int:
			return float64(x) / 100
		}
		return 0
	}
	s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "%"))
	if s == "" {
		return 0
	}
	n, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return 0
	}
	return n / 100
}
