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
	"net/url"
	"sort"
	"strings"
	"time"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/httpx"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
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
func (r *Result) IsSkipped() bool { return r != nil && r.Skipped }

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

	// The fields below mirror upstream's per-type event fields, and each
	// is empty for the event types upstream does not give it. Actor is
	// the login that triggered the event.
	Actor string `json:"actor,omitempty"`
	// Action is the payload action of pull request, issue, release and
	// star events. A pull request closed by a merge reads "merged".
	Action string `json:"action,omitempty"`
	// User is the author of the issue or pull request an issue, pull
	// request, review or comment event concerns, the commenter of a
	// commit comment, or the member a MemberEvent added.
	User string `json:"user,omitempty"`
	// Number and Title identify the issue or pull request.
	Number int    `json:"number,omitempty"`
	Title  string `json:"title,omitempty"`
	// Review is a PullRequestReviewEvent's review state.
	Review string `json:"review,omitempty"`
	// On is what a comment event comments on: issue, pr or commit.
	On string `json:"on,omitempty"`
	// Ref is the ref a CreateEvent or DeleteEvent made or removed.
	Ref *EventRef `json:"ref,omitempty"`
	// Branch is the branch a PushEvent updated.
	Branch string `json:"branch,omitempty"`
	// Name is a ReleaseEvent's release name.
	Name string `json:"name,omitempty"`
	// Forked is the full name of the repository a ForkEvent created.
	Forked string `json:"forked,omitempty"`

	// prNumber is the number of the pull request a pull request, review
	// or review comment event concerns, used to fetch its details. It
	// travels with the event because the feed is not ordered by
	// created_at, so the sort moves events.
	prNumber int
}

// diffStats returns the pull request diff stats of the event: the files
// changed and the lines added and deleted. ok is false when the event
// carries none.
func (e ActivityEvent) diffStats() (changed, added, deleted int, ok bool) {
	if e.Files == nil || e.Lines == nil {
		return 0, 0, 0, false
	}
	return e.Files.Changed, e.Lines.Added, e.Lines.Deleted, true
}

// EventRef mirrors upstream event.ref (a created or deleted ref).
type EventRef struct {
	Name string `json:"name"`
	Type string `json:"type"`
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

// rawPullRequest is the part of `/repos/{owner}/{repo}/pulls/{number}`
// the activity card uses.
//
// ⚠ The events API embeds only a *summary* of the pull request (its
// number, URL, head and base): no title, no author, and no
// `additions`, `deletions` or `changed_files`. Those come from the
// full pull request fetched by number.
type rawPullRequest struct {
	Number       int    `json:"number"`
	Title        string `json:"title"`
	Merged       bool   `json:"merged"`
	Additions    int    `json:"additions"`
	Deletions    int    `json:"deletions"`
	ChangedFiles int    `json:"changed_files"`
	User         struct {
		Login string `json:"login"`
	} `json:"user"`
}

type inputs struct {
	limit      int
	load       int
	days       int
	visibility visibilityFilter
	skipped    pluginutil.SkippedRepos // repositories to drop
	ignored    ignoreSet
	filter     map[category]struct{} // event categories to keep; nil keeps all
}

func (p *activityPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if pc == nil || pc.Data == nil {
		return nil, nil
	}
	if !pluginutil.TruthyInput(pc.Inputs, "plugin_"+Name) {
		return &Result{Skipped: true, SkippedReason: plugins.SkipReasonDisabled, Events: []ActivityEvent{}}, nil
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
	// The activity feed is event-based (not fed by the provider repo
	// list) and only lists events, so hide and exclude both force
	// visibility=public to keep private repo names out of the timeline;
	// plugin_activity_visibility applies only under show.
	if pluginutil.HidePrivate(pc.Inputs) {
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
		if in.skipped.HasEvent(raw.Repo) {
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
			Actor:      raw.Actor,
		}
		describe(&ae, raw)
		// Pull request, review and review comment events: capture the
		// embedded summary now, and defer the /pulls/{number} fetch until
		// after sort + truncate so only the kept events spend REST budget.
		if pr := raw.PullRequest; pr != nil && ae.Repo != "" && pullRequestEvent(raw.Type) {
			ae.prNumber = pr.Number
			ae.Number = pr.Number
			ae.Title = pr.Title
			ae.User = pr.Author
			if raw.Type == plugins.EventTypePullRequest {
				if pr.Additions != 0 || pr.Deletions != 0 || pr.ChangedFiles != 0 {
					// Rare: GitHub did populate the embedded stats.
					ae.Files = &EventFiles{Changed: pr.ChangedFiles}
					ae.Lines = &EventLines{Added: pr.Additions, Deleted: pr.Deletions}
				}
				if ae.Action == "closed" && pr.Merged {
					ae.Action = "merged"
				}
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

	// Phase 3: the pull request of each kept pull request, review and
	// review comment event gives its title, author and, on pull request
	// events, diff stats. Fetching them is deferred until every plugin
	// has collected its data: the diff stats, which the card shows, for
	// every output, then the titles and authors, which only the JSON and
	// markdown outputs show.
	res := &Result{
		Mode:   plugins.AggregationMode(pc.Data),
		Events: events,
		Days:   in.days,
	}
	details := &pullDetails{pc: pc, res: res, cache: map[prKey]rawPullRequest{}, failed: map[prKey]error{}}
	pc.Provider.Defer(plugins.Fixup{
		Name:  "activity pull request stats",
		Stage: plugins.FixupMissingData,
		Run: func(ctx context.Context) {
			details.fill(ctx, "stats", func(event *ActivityEvent) bool {
				return event.Type == plugins.EventTypePullRequest && event.Files == nil
			})
		},
	})
	pc.Provider.Defer(plugins.Fixup{
		Name:    "activity pull request titles",
		Stage:   plugins.FixupMissingData,
		Formats: []string{"json", "markdown"},
		Run: func(ctx context.Context) {
			details.fill(ctx, "titles", func(event *ActivityEvent) bool { return event.Title == "" })
		},
	})
	return res, nil
}

// prKey identifies a pull request.
type prKey struct {
	repo   string
	number int
}

// pullDetails fills in the events of res from their pull requests, in
// deferred fixups that share cache and failed, the error of each pull
// request whose fetch failed, which they do not fetch again.
type pullDetails struct {
	pc     *plugins.PluginContext
	res    *Result
	cache  map[prKey]rawPullRequest
	failed map[prKey]error
}

// fill fetches the pull request of each event of a pull request that
// wants selects as missing the details named what. It fetches each
// (repo, number) once across fills, as the same pull request can surface
// as several rows (opened / reviewed / merged), so the REST spend is
// O(unique PRs in window) rather than O(events). It sets the title,
// author and, on pull request events, the merged action and diff stats.
// An event whose fetch fails, in this fill or an earlier one, keeps the
// details it has and the partial skips its details line; fill then
// records one aggregated error saying what is unavailable for how many
// pull requests, mirroring the #531 surface-degradation contract.
func (d *pullDetails) fill(ctx context.Context, what string, wants func(*ActivityEvent) bool) {
	var droppedRateLimit, droppedOther int
	var lastRLE *httpx.RateLimitedError
	dropped := map[prKey]struct{}{}
	for i := range d.res.Events {
		event := &d.res.Events[i]
		if event.prNumber <= 0 || !wants(event) {
			continue
		}
		key := prKey{repo: event.Repo, number: event.prNumber}
		err, failed := d.failed[key]
		pull, cached := d.cache[key]
		if !cached && !failed {
			pull, err = fetchPullRequest(ctx, d.pc, key.repo, key.number)
			if err == nil {
				d.cache[key] = pull
			} else {
				d.failed[key] = err
			}
		}
		if err != nil {
			if _, counted := dropped[key]; counted {
				continue
			}
			dropped[key] = struct{}{}
			var rle *httpx.RateLimitedError
			if errors.As(err, &rle) {
				droppedRateLimit++
				lastRLE = rle
			} else {
				droppedOther++
			}
			continue
		}
		applyPullRequest(event, pull)
	}
	if droppedRateLimit > 0 {
		d.pc.Data.AppendError(fmt.Errorf("activity: PR %s unavailable for %d PR(s) (rate limited): %w",
			what, droppedRateLimit, lastRLE))
	}
	if droppedOther > 0 {
		d.pc.Data.AppendError(fmt.Errorf("activity: PR %s unavailable for %d PR(s) (fetch failed)",
			what, droppedOther))
	}
}

// applyPullRequest sets the details pull gives on event: the title,
// the author and, on a pull request event, the merged action and the
// diff stats it lacks.
func applyPullRequest(event *ActivityEvent, pull rawPullRequest) {
	event.Title = pull.Title
	if pull.User.Login != "" {
		event.User = pull.User.Login
	}
	if event.Type != plugins.EventTypePullRequest {
		return
	}
	if event.Action == "closed" && pull.Merged {
		event.Action = "merged"
	}
	if event.Files == nil {
		event.Files = &EventFiles{Changed: pull.ChangedFiles}
		event.Lines = &EventLines{Added: pull.Additions, Deleted: pull.Deletions}
	}
}

// fetchPullRequest fetches a single PR via
// `/repos/{owner}/{repo}/pulls/{number}`. The events API embeds only a
// PR summary (base/head/id/number/url), with no title or author and
// additions/deletions/changed_files at zero — without this fetch the
// rendered card shows "0 files changed ++0 --0" which defeats the
// activity card's purpose.
//
// The error is the raw transport / decode / status failure so callers
// can errors.As it against *httpx.RateLimitedError to distinguish
// rate-limit drops from other failures (#531 surface-degradation
// contract).
func fetchPullRequest(ctx context.Context, pc *plugins.PluginContext, repo string, number int) (rawPullRequest, error) {
	if pc == nil || pc.REST == nil {
		return rawPullRequest{}, fmt.Errorf("nil REST client")
	}
	if number <= 0 {
		return rawPullRequest{}, fmt.Errorf("invalid PR number %d", number)
	}
	owner, name, ok := splitRepo(repo)
	if !ok {
		return rawPullRequest{}, fmt.Errorf("invalid repo %q", repo)
	}
	path := fmt.Sprintf("/repos/%s/%s/pulls/%d",
		url.PathEscape(owner), url.PathEscape(name), number)
	body, resp, err := pc.REST.Get(ctx, path, nil)
	if err != nil {
		return rawPullRequest{}, err
	}
	if resp == nil {
		return rawPullRequest{}, fmt.Errorf("nil response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// Pass the response through ClassifyRateLimit so a 403/429 with
		// rate-limit headers surfaces as *httpx.RateLimitedError. Other
		// 4xx/5xx stay as plain fetchStatusError.
		if rle := httpx.ClassifyRateLimit(resp); rle != nil {
			return rawPullRequest{}, rle
		}
		return rawPullRequest{}, &fetchStatusError{status: resp.StatusCode}
	}
	var pull rawPullRequest
	if err := json.Unmarshal(body, &pull); err != nil {
		return rawPullRequest{}, fmt.Errorf("decode PR: %w", err)
	}
	return pull, nil
}

// pullRequestEvent reports whether events of eventType concern a pull
// request whose details the card fetches.
func pullRequestEvent(eventType plugins.EventType) bool {
	switch eventType {
	case plugins.EventTypePullRequest, plugins.EventTypePullRequestReview, plugins.EventTypePullRequestReviewComment:
		return true
	}
	return false
}

// describe sets the upstream per-type fields of event from raw, apart
// from those that come from the pull request fetched by number.
func describe(event *ActivityEvent, raw plugins.Event) {
	details := raw.Details
	switch raw.Type {
	case plugins.EventTypePullRequest, plugins.EventTypeWatch:
		event.Action = details.Action
	case plugins.EventTypeRelease:
		event.Action = details.Action
		event.Name = details.ReleaseName
	case plugins.EventTypePullRequestReview:
		event.Review = details.ReviewState
	case plugins.EventTypePullRequestReviewComment:
		event.On = "pr"
	case plugins.EventTypeIssues:
		event.Action = details.Action
		describeIssue(event, raw)
	case plugins.EventTypeIssueComment:
		event.On = "issue"
		describeIssue(event, raw)
	case plugins.EventTypeCommitComment:
		event.On = "commit"
		event.User = raw.CommentAuthor
	case plugins.EventTypeCreate, plugins.EventTypeDelete:
		if details.Ref != "" || details.RefType != "" {
			event.Ref = &EventRef{Name: details.Ref, Type: details.RefType}
		}
	case plugins.EventTypePush:
		event.Branch = strings.TrimPrefix(details.Ref, "refs/heads/")
		if event.Branch == details.Ref {
			event.Branch = ""
		}
	case plugins.EventTypeMember:
		event.User = raw.Member
	case plugins.EventTypeFork:
		event.Forked = details.Forkee
	}
}

// describeIssue sets the issue fields of an issue or issue comment event.
func describeIssue(event *ActivityEvent, raw plugins.Event) {
	event.User = raw.IssueAuthor
	if issue := raw.Details.Issue; issue != nil {
		event.Number = issue.Number
		event.Title = issue.Title
	}
}

// splitRepo parses "owner/name" into its parts. Returns ok=false when
// the input is not the canonical two-segment form.
func splitRepo(repo string) (string, string, bool) {
	i := strings.IndexByte(repo, '/')
	if i <= 0 || i == len(repo)-1 {
		return "", "", false
	}
	return repo[:i], repo[i+1:], true
}

func parseInputs(in map[string]any) (inputs, error) {
	out := inputs{
		limit:   pluginutil.DefaultInt("plugin_activity_limit"),
		load:    pluginutil.DefaultInt("plugin_activity_load"),
		days:    pluginutil.DefaultInt("plugin_activity_days"),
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
// It defaults to the metadata default, all: private events are
// surfaced whenever the token can see them, like upstream.
func parseVisibility(v any) (visibilityFilter, error) {
	text, ok := v.(string)
	if !ok && v != nil {
		return "", fmt.Errorf("activity: plugin_activity_visibility: want a string, got %T", v)
	}
	if text = strings.TrimSpace(text); text == "" {
		text = pluginutil.DefaultString("plugin_activity_visibility")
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
