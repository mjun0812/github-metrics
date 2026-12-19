// Package reactions owns the M4 "reactions" plugin. It aggregates the
// per-emoji reaction content on the user's issues + issue comments via
// GraphQL and renders the upstream 8-emoji gauge panel.
//
// Upstream (lowlighter/metrics) additionally covers discussions and
// discussion comments; those arms require extra scopes / a separate
// query surface and are deferred. The two issue-side sources reproduce
// the same gauge layout and per-content aggregation.
package reactions

import (
	"context"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubapi"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Name is the canonical plugin slug.
const Name = "reactions"

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &reactionsPlugin{}

func init() {
	plugins.Register(Plugin)
}

type reactionsPlugin struct{}

func (p *reactionsPlugin) Name() string { return Name }

// Reaction is the per-content aggregate published for one emoji
// category. Mirrors upstream's `list[content]` entry.
type Reaction struct {
	// Value is the raw number of reactions with this content.
	Value int `json:"value"`
	// Percentage is value / total reactions (absolute share).
	Percentage float64 `json:"percentage"`
	// Score drives the gauge arc: value / total in "absolute" display
	// mode, or value / max in "relative" display mode.
	Score float64 `json:"score"`
}

// Result is the JSON payload published under data.Plugins["reactions"].
type Result struct {
	Skipped       bool   `json:"skipped,omitempty"`
	SkippedReason string `json:"-"`
	// List is the per-content aggregate keyed by the GraphQL
	// ReactionContent enum (HEART, THUMBS_UP, ...).
	List map[string]Reaction `json:"list"`
	// Total is the total number of reactions collected.
	Total int `json:"total"`
	// Comments is the number of comments scanned (drives the header).
	Comments int `json:"comments"`
	// Details mirrors upstream `plugin_reactions_details`: the ordered
	// detail fields to render under each gauge (count / percentage).
	Details []string `json:"details,omitempty"`
	// Days is the comment maximum age (0 = disabled).
	Days int `json:"days"`
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (r *Result) IsSkipped() bool { return r != nil && r.Skipped }

// Run issues a single GraphQL call to collect per-emoji reaction content
// across the user's issues and issue comments, then aggregates them into
// the upstream per-content list with value / percentage / score.
func (p *reactionsPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	if !pluginutil.TruthyInput(pc.Inputs, "plugin_"+Name) {
		return &Result{Skipped: true, SkippedReason: plugins.SkipReasonDisabled}, nil
	}
	if reason, skip := plugins.RequireUserMode(pc, Name); skip {
		return &Result{Skipped: true, SkippedReason: reason}, nil
	}
	// The reactions query reads user(login:), which organizations lack.
	if reason, skip := plugins.RequireUserAccount(ctx, pc, Name); skip {
		return &Result{Skipped: true, SkippedReason: reason}, nil
	}
	login := pluginutil.LoginFromInputs(pc.Inputs)
	if login == "" {
		return &Result{Skipped: true, SkippedReason: "no login"}, nil
	}
	// Upstream defaults: plugin_reactions_limit=200 (issue comments),
	// plugin_reactions_limit_issues=100, plugin_reactions_days=0.
	commentsLimit := pluginutil.ReadIntDefault(pc.Inputs, "plugin_reactions_limit")
	issuesLimit := pluginutil.ReadIntDefault(pc.Inputs, "plugin_reactions_limit_issues")
	// GitHub's GraphQL connections reject first > 100 with
	// EXCESSIVE_PAGINATION and a negative first outright, either of
	// which fails the entire UserReactions query and blanks the card.
	// The upstream plugin_reactions_limit default is 200, so clamp both
	// connection sizes to the 0..100 range GitHub accepts. (#472)
	commentsLimit = min(max(commentsLimit, 0), 100)
	issuesLimit = min(max(issuesLimit, 0), 100)
	days := pluginutil.ReadIntDefault(pc.Inputs, "plugin_reactions_days")
	display := readDisplay(pc.Inputs)
	details := readDetails(pc.Inputs, pc.Logger)

	// Like upstream, a limit of 0 skips that connection; with both at 0
	// there is nothing to fetch.
	var resp *githubapi.UserReactionsResponse
	if issuesLimit > 0 || commentsLimit > 0 {
		var err error
		resp, err = pc.GraphQL.UserReactions(ctx, login, issuesLimit, commentsLimit)
		if err != nil {
			return nil, xerrors.NewRetryableError(fmt.Errorf("reactions: %w", err))
		}
	}

	r := &Result{
		List:    map[string]Reaction{},
		Days:    days,
		Details: details,
	}
	if resp == nil || resp.User == nil {
		return r, nil
	}

	// Collect raw reaction contents and count scanned comments.
	// Like upstream, reactions by ignored users are dropped; a reaction
	// whose user is gone (deleted account) is kept.
	ignored := pluginutil.ReadIgnoredUsers(pc.Inputs, "plugin_reactions_ignored")
	isIgnored := func(login string) bool {
		_, ok := ignored[strings.ToLower(login)]
		return ok
	}
	counts := map[string]int{}
	comments := 0
	if resp.User.IssueComments != nil {
		for _, n := range resp.User.IssueComments.Nodes {
			if n == nil {
				continue
			}
			comments++
			if n.Reactions == nil {
				continue
			}
			for _, react := range n.Reactions.Nodes {
				if react == nil || (react.User != nil && isIgnored(react.User.Login)) {
					continue
				}
				counts[string(react.Content)]++
			}
		}
	}
	if resp.User.Issues != nil {
		for _, n := range resp.User.Issues.Nodes {
			if n == nil {
				continue
			}
			comments++
			if n.Reactions == nil {
				continue
			}
			for _, react := range n.Reactions.Nodes {
				if react == nil || (react.User != nil && isIgnored(react.User.Login)) {
					continue
				}
				counts[string(react.Content)]++
			}
		}
	}
	r.Comments = comments

	// Total reactions and per-content max (for relative display mode).
	total := 0
	max := 0
	for _, v := range counts {
		total += v
		if v > max {
			max = v
		}
	}
	r.Total = total

	for key, value := range counts {
		entry := Reaction{Value: value}
		if total > 0 {
			entry.Percentage = float64(value) / float64(total)
		}
		switch {
		case display == "relative" && max > 0:
			entry.Score = float64(value) / float64(max)
		case total > 0:
			entry.Score = float64(value) / float64(total)
		}
		r.List[key] = entry
	}

	return r, nil
}

// readDisplay returns the normalized plugin_reactions_display value
// ("absolute" or "relative"); defaults to "absolute" like upstream.
func readDisplay(in map[string]any) string {
	v, ok := in["plugin_reactions_display"].(string)
	if !ok {
		return pluginutil.DefaultString("plugin_reactions_display")
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "relative":
		return "relative"
	default:
		return pluginutil.DefaultString("plugin_reactions_display")
	}
}

// readDetails parses plugin_reactions_details (comma-separated array of
// "count" / "percentage", in priority order). Unknown values are
// dropped; at most two entries are kept (primary + secondary). The
// deprecated true and false, as a boolean or as an item, read as
// percentage and as nothing, with a warning.
func readDetails(in map[string]any, logger *slog.Logger) []string {
	v, ok := in["plugin_reactions_details"]
	if !ok {
		return nil
	}
	var raw []string
	if enabled, ok := v.(bool); ok {
		raw = []string{fmt.Sprint(enabled)}
	} else {
		raw = pluginutil.ReadCSV(in, "plugin_reactions_details")
	}
	out := make([]string, 0, 2)
	for _, item := range raw {
		detail := strings.ToLower(strings.TrimSpace(item))
		if detail == "true" || detail == "false" {
			if logger != nil {
				logger.Warn("reactions: plugin_reactions_details true/false is deprecated; use percentage, or leave it unset",
					"value", detail)
			}
			if detail == "false" {
				continue
			}
			detail = "percentage"
		}
		if (detail == "count" || detail == "percentage") && len(out) < 2 && !slices.Contains(out, detail) {
			out = append(out, detail)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
