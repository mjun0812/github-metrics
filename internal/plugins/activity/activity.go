// Package activity owns the M4 "activity" plugin.
// It walks the account's public events feed (plugins.Provider.Events)
// and surfaces a typed timeline of recent activity for the classic SVG.
package activity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"sort"
	"strings"
	"time"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
	"github.com/mjun0812/github-metrics/internal/privacy"
)

// Name is the canonical plugin slug.
const Name = "activity"

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &activityPlugin{}

func init() {
	plugins.Register(Plugin)
}

type activityPlugin struct{}

func (p *activityPlugin) Name() string { return Name }

// Result is the JSON payload the plugin publishes under
// data.Plugins["activity"]. Field set mirrors upstream
// data.plugins.activity.
type Result struct {
	Skipped       bool            `json:"skipped,omitempty"`
	SkippedReason string          `json:"-"`
	Mode          string          `json:"mode,omitempty"`
	Events        []ActivityEvent `json:"events"`
	Days          int             `json:"days"`
}

// IsSkipped lets the classic dispatcher detect the skipped path
// uniformly across plugins.
func (result *Result) IsSkipped() bool { return result != nil && result.Skipped }

// ForJSON leaves the events of private repositories out of Events under privacy.Omit.
func (result *Result) ForJSON(mode privacy.Mode) any {
	if result == nil || mode != privacy.Omit {
		return result
	}
	shown := *result
	shown.Events = plugins.OmitPrivate(result.Events, func(event ActivityEvent) string { return event.Repo })
	return &shown
}

// ActivityEvent mirrors one entry from the upstream events array.
type ActivityEvent struct {
	Type       plugins.EventType `json:"type"`
	Repo       string            `json:"repo"`
	Date       time.Time         `json:"date"`
	Visibility Visibility        `json:"visibility"`
	// Files and Lines carry pull-request diff stats for
	// PullRequestEvent entries, mirroring upstream
	// data.plugins.activity.events[].{files,lines}. They stay nil for
	// event types that do not expose diff stats so the template can
	// decide whether to render the "N files changed ++A --D" line.
	Files *EventFiles `json:"files,omitempty"`
	Lines *EventLines `json:"lines,omitempty"`

	// prNumber is the GitHub number of a PullRequestEvent's pull
	// request. It travels with the event because the feed is not ordered
	// by created_at, so the sort moves events.
	prNumber int
	// prBase is the REST path of the pull request's repository, by ID
	// when it is private, as its name is then an alias.
	prBase string
}

// EventFiles mirrors upstream event.files (PR change counts).
type EventFiles struct {
	Changed int `json:"changed"`
}

// EventLines mirrors upstream event.lines (PR additions/deletions).
type EventLines struct {
	Added   int `json:"added"`
	Deleted int `json:"deleted"`
}

// rawPullRequest carries the PR diff stats and PR number GitHub embeds
// in a PullRequestEvent payload.
//
// ⚠ The events API (`/users/{login}/events`) embeds only a *summary* of
// the pull request — `additions`, `deletions`, and `changed_files` are
// not populated there (they live on the full PR object). We keep the
// fields here for the rare case GitHub returns them, but rely on
// `Number` to fetch the full PR via `/repos/{owner}/{repo}/pulls/{num}`
// when the embedded summary lacks the diff stats.
type rawPullRequest struct {
	Number       int `json:"number"`
	Additions    int `json:"additions"`
	Deletions    int `json:"deletions"`
	ChangedFiles int `json:"changed_files"`
}

type inputs struct {
	limit      int
	load       int
	days       int
	visibility visibilityFilter
	skipped    pluginutil.RepoSet // repositories to drop
	ignored    ignoreSet
	filter     map[category]struct{} // event categories to keep; nil keeps all
}

func (p *activityPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if pc == nil || pc.Data == nil {
		return nil, nil
	}
	if !pluginutil.TruthyInput(pc.Inputs, "plugin_"+Name) {
		return &Result{Skipped: true, SkippedReason: "plugin disabled", Events: []ActivityEvent{}}, nil
	}
	if reason, skip := plugins.RequireUserMode(pc, Name); skip {
		return &Result{Skipped: true, SkippedReason: reason, Events: []ActivityEvent{}}, nil
	}
	if pc.REST == nil {
		return &Result{Skipped: true, SkippedReason: "REST client unavailable"}, nil
	}
	if pluginutil.LoginFromInputs(pc.Inputs) == "" {
		return &Result{Skipped: true, SkippedReason: "no login"}, nil
	}
	if pc.Provider == nil {
		return &Result{Skipped: true, SkippedReason: "data provider unavailable"}, nil
	}
	in, err := parseInputs(pc.Inputs)
	if err != nil {
		return nil, err
	}
	// repositories_skip_private (#656) is a cross-plugin filter, but the
	// activity feed is event-based (not fed by the provider repo list),
	// so the dataprovider-level filter cannot cover it. Forcing
	// visibility=public keeps private repo names out of the timeline.
	if pluginutil.Truthy(pc.Inputs["repositories_skip_private"]) {
		in.visibility = showPublic
	}
	// plugin_activity_days 0 lists events of any age. The zero cutoff
	// tells EventsCover that no window bounds the feed, so a feed that
	// failed part way stays an error.
	var cutoff time.Time
	if in.days > 0 {
		cutoff = time.Now().UTC().AddDate(0, 0, -in.days)
	}

	raws, err := pc.Provider.Events(ctx, in.load)
	// A feed that failed part way still serves when it reaches back past
	// the days this card lists.
	if err != nil && !plugins.EventsCover(raws, err, cutoff) {
		// 5xx and network timeouts are transient — surface as
		// *RetryableError so the engine records them on Result.Errors
		// per contract §2.5. Permanent failures (4xx, malformed login)
		// stay as regular errors so the engine does not retry them.
		wrapped := fmt.Errorf("activity: %w", err)
		if isTransientFetchError(err) {
			return nil, xerrors.NewRetryableError(wrapped)
		}
		return nil, wrapped
	}

	// Phase 1: filter + classify events. The PR diff-stat fetch is
	// deferred to Phase 3 (after truncation) so we never spend REST
	// budget on events that get dropped by limit.
	events := make([]ActivityEvent, 0, len(raws))
	for _, raw := range raws {
		if pluginutil.RepoSkipped(pc.Data.PrivateRepos(), raw.Repo.Name, in.skipped) {
			continue
		}
		if !in.keepsCategory(raw.Type) || in.ignored.ignores(raw) {
			continue
		}
		vis := visibilityOf(raw.Public)
		if !in.visibility.keeps(vis) {
			continue
		}
		if !raw.CreatedAt.IsZero() && raw.CreatedAt.Before(cutoff) {
			continue
		}
		ae := ActivityEvent{
			Type:       raw.Type,
			Repo:       raw.Repo.Name,
			Date:       raw.CreatedAt,
			Visibility: vis,
		}
		// PullRequestEvent: capture embedded summary now, defer the
		// /pulls/{number} fallback fetch until after sort + truncate so
		// only the kept events spend REST budget.
		if raw.Type == plugins.EventTypePullRequest && raw.PullRequest != nil {
			pr := raw.PullRequest
			ae.prNumber = pr.Number
			ae.prBase = raw.Repo.RESTPath()
			if pr.Additions != 0 || pr.Deletions != 0 || pr.ChangedFiles != 0 {
				// Rare: GitHub did populate the embedded stats.
				ae.Files = &EventFiles{Changed: pr.ChangedFiles}
				ae.Lines = &EventLines{Added: pr.Additions, Deleted: pr.Deletions}
			}
		}
		events = append(events, ae)
	}

	// Phase 2: sort + truncate to display limit. Doing this before the
	// PR detail fetch (Phase 3) caps the fallback API spend at `limit`
	// calls — not `load` (300). Without truncation the activity plugin
	// alone would burn ~300 REST calls per run in the worst case.
	sort.SliceStable(events, func(i, j int) bool {
		return events[i].Date.After(events[j].Date)
	})
	if len(events) > in.limit {
		events = events[:in.limit]
	}

	// Phase 3: fetch PR diff stats for kept events that lack them, with
	// dedup by (repo, number). The same PR can surface as several
	// PullRequestEvent rows (opened / synchronize / closed) — fetching
	// /pulls/{n} once and reusing the result keeps the REST spend at
	// O(unique PRs in window) rather than O(events). Surface a single
	// aggregated AppendError if any fetch hits rate-limit, mirroring
	// the #531 surface-degradation contract.
	type prKey struct {
		repo   string
		number int
	}
	type prStats struct {
		additions, deletions, changedFiles int
	}
	cache := make(map[prKey]prStats)
	var droppedRateLimit, droppedOther int
	var lastRLE *httpx.RateLimitedError
	for i := range events {
		if events[i].prNumber <= 0 || events[i].Files != nil {
			continue
		}
		key := prKey{repo: events[i].Repo, number: events[i].prNumber}
		stats, cached := cache[key]
		if !cached {
			additions, deletions, changedFiles, err := fetchPullRequestStats(ctx, pc, events[i].prBase, key.number)
			if err != nil {
				var rle *httpx.RateLimitedError
				if errors.As(err, &rle) {
					droppedRateLimit++
					lastRLE = rle
				} else {
					droppedOther++
				}
				continue // leave Files/Lines nil; partial skips the line.
			}
			stats = prStats{additions: additions, deletions: deletions, changedFiles: changedFiles}
			cache[key] = stats
		}
		events[i].Files = &EventFiles{Changed: stats.changedFiles}
		events[i].Lines = &EventLines{Added: stats.additions, Deleted: stats.deletions}
	}
	if droppedRateLimit > 0 {
		pc.Data.AppendError(fmt.Errorf("activity: PR diff stats unavailable for %d PR(s) (rate limited): %w",
			droppedRateLimit, lastRLE))
	}
	if droppedOther > 0 {
		pc.Data.AppendError(fmt.Errorf("activity: PR diff stats unavailable for %d PR(s) (fetch failed)",
			droppedOther))
	}

	return &Result{
		Mode:   plugins.AggregationMode(pc.Data),
		Events: events,
		Days:   in.days,
	}, nil
}

// fetchPullRequestStats fetches the diff stats for a single PR via
// `/repos/{owner}/{repo}/pulls/{number}`. The events API embeds only a
// PR summary (base/head/id/number/url) and leaves additions/deletions/
// changed_files at zero — without this fallback the rendered card shows
// "0 files changed ++0 --0" which defeats the activity card's purpose.
//
// Returns (additions, deletions, changedFiles, error). The error is the
// raw transport / decode / status failure so callers can errors.As it
// against *httpx.RateLimitedError to distinguish rate-limit drops from
// other failures (#531 surface-degradation contract).
func fetchPullRequestStats(ctx context.Context, pc *plugins.PluginContext, base string, number int) (int, int, int, error) {
	if pc == nil || pc.REST == nil {
		return 0, 0, 0, fmt.Errorf("nil REST client")
	}
	if number <= 0 {
		return 0, 0, 0, fmt.Errorf("invalid PR number %d", number)
	}
	if base == "" {
		return 0, 0, 0, fmt.Errorf("repository without REST path")
	}
	path := fmt.Sprintf("%s/pulls/%d", base, number)
	body, resp, err := pc.REST.Get(ctx, path, nil)
	if err != nil {
		return 0, 0, 0, err
	}
	if resp == nil {
		return 0, 0, 0, fmt.Errorf("nil response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Pass the response through ClassifyRateLimit so a 403/429 with
		// rate-limit headers surfaces as *httpx.RateLimitedError. Other
		// 4xx/5xx stay as plain fetchStatusError.
		if rle := httpx.ClassifyRateLimit(resp); rle != nil {
			return 0, 0, 0, rle
		}
		return 0, 0, 0, &fetchStatusError{status: resp.StatusCode}
	}
	var pr rawPullRequest
	if err := json.Unmarshal(body, &pr); err != nil {
		return 0, 0, 0, fmt.Errorf("decode PR: %w", err)
	}
	return pr.Additions, pr.Deletions, pr.ChangedFiles, nil
}

func parseInputs(in map[string]any) (inputs, error) {
	out := inputs{
		// Display limit. 5 matches upstream's metadata default
		// (assets/plugins/activity/metadata.yml plugin_activity_limit)
		// — the previous 100 rendered an over-long timeline (every event
		// in the 14-day window) instead of the short recent-activity card.
		limit:   5,
		load:    300,
		days:    14,
		skipped: pluginutil.ReadSkippedRepos(in, "plugin_activity_skipped"),
		ignored: pluginutil.ReadIgnoredUsers(in, "plugin_activity_ignored"),
	}
	// Non-positive limit/load would panic downstream (events[:limit]
	// slicing, make(..., 0, load)); keep the defaults instead.
	if v, ok := pluginutil.ReadInt(in, "plugin_activity_limit"); ok && v > 0 {
		out.limit = v
	}
	if v, ok := pluginutil.ReadInt(in, "plugin_activity_load"); ok && v > 0 {
		out.load = v
	}
	if v, ok := pluginutil.ReadInt(in, "plugin_activity_days"); ok {
		out.days = v
	}
	visibility, err := parseVisibility(in["plugin_activity_visibility"])
	if err != nil {
		return inputs{}, err
	}
	out.visibility = visibility
	filter, err := parseFilter(pluginutil.ReadCSV(in, "plugin_activity_filter"))
	if err != nil {
		return inputs{}, err
	}
	out.filter = filter
	return out, nil
}

// Visibility is whether an event happened in a public or a private
// repository.
type Visibility string

// Visibility values.
const (
	VisibilityPublic  Visibility = "public"
	VisibilityPrivate Visibility = "private"
)

func visibilityOf(public bool) Visibility {
	if public {
		return VisibilityPublic
	}
	return VisibilityPrivate
}

// visibilityFilter is the plugin_activity_visibility input: which
// events to keep by their Visibility.
type visibilityFilter string

const (
	showAll     visibilityFilter = "all"
	showPublic  visibilityFilter = "public"
	showPrivate visibilityFilter = "private"
)

// parseVisibility validates plugin_activity_visibility, ignoring case.
// It defaults to showAll, the metadata default: private events are
// surfaced whenever the token can see them, like upstream.
func parseVisibility(v any) (visibilityFilter, error) {
	text, ok := v.(string)
	if !ok && v != nil {
		return "", fmt.Errorf("activity: plugin_activity_visibility: want a string, got %T", v)
	}
	if text = strings.TrimSpace(text); text == "" {
		return showAll, nil
	}
	f := visibilityFilter(strings.ToLower(text))
	switch f {
	case showAll, showPublic, showPrivate:
		return f, nil
	}
	return "", fmt.Errorf("activity: plugin_activity_visibility: unknown value %q (want one of %s, %s, %s)",
		text, showAll, showPublic, showPrivate)
}

func (f visibilityFilter) keeps(v Visibility) bool {
	return f == showAll || string(f) == string(v)
}

// fetchStatusError carries the HTTP status code surfaced by the
// /repos/{owner}/{repo}/pulls/{number} fallback fetch so callers can
// distinguish transient (5xx) from permanent (4xx) failures without
// scraping error strings.
type fetchStatusError struct {
	status int
}

func (e *fetchStatusError) Error() string {
	return fmt.Sprintf("events status %d", e.status)
}

// isTransientFetchError reports whether err represents a retryable
// failure. A typed *fetchStatusError carries the HTTP status code
// directly (>= 500 = transient, 4xx = permanent). Other shapes — most
// notably retryablehttp's "giving up after N attempt(s)" wrapper that
// surfaces after the httpx layer exhausts its 5xx retries — are
// treated as transient too. Permanent shapes (4xx + non-network
// errors) stay permanent so the engine does not retry them.
func isTransientFetchError(err error) bool {
	var statusErr *fetchStatusError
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
	// retryablehttp surfaces post-exhaustion 5xx as a wrapped error
	// containing "giving up after"; httpx discards the underlying
	// response so we string-match the marker. Same approach base.go
	// uses for its paging-retry detection.
	if msg := err.Error(); strings.Contains(msg, "giving up after") {
		return true
	}
	return false
}
