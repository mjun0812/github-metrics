// Package topics owns the M4 "topics" plugin. It shows the user's
// starred topics, which GitHub's APIs do not list, so
// plugins.Provider.StarredTopics reads them from the user's
// github.com/stars page (internal/githubhtml).
package topics

import (
	"context"
	"errors"
	"fmt"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/githubhtml"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Name is the canonical plugin slug.
const Name = "topics"

// Plugin is the singleton registered with the global plugin registry.
var Plugin plugins.Plugin = &topicsPlugin{}

func init() {
	plugins.Register(Plugin)
}

type topicsPlugin struct{}

func (p *topicsPlugin) Name() string { return Name }

// Result is the JSON payload published under data.Plugins["topics"].
// Field set mirrors data-model E-023.
type Result struct {
	Skipped       bool    `json:"skipped,omitempty"`
	SkippedReason string  `json:"-"`
	List          []Topic `json:"list"`
	Mode          string  `json:"mode"`
	Limit         int     `json:"limit"`
	Sort          string  `json:"sort"`
}

// IsSkipped lets the classic dispatcher detect the skipped path.
func (r *Result) IsSkipped() bool { return r != nil && r.Skipped }

// Topic is one entry in the starred-topics list.
type Topic = githubhtml.Topic

type topicsInputs struct {
	mode  string
	limit int
	sort  string
}

func (p *topicsPlugin) Run(ctx context.Context, pc *plugins.PluginContext) (any, error) {
	in := parseInputs(pc.Inputs)

	// Gate: the user must enable the plugin via `plugin_topics`. Without
	// this gate the plugin would always run and pollute Result.Errors
	// with failed fetches even when topics was never requested.
	if !pluginutil.Truthy(pc.Inputs["plugin_topics"]) {
		return &Result{
			Skipped:       true,
			SkippedReason: plugins.SkipReasonDisabled,
			List:          []Topic{},
			Mode:          in.mode,
			Limit:         in.limit,
			Sort:          in.sort,
		}, nil
	}

	if reason, skip := plugins.RequireUserMode(pc, Name); skip {
		return &Result{
			Skipped:       true,
			SkippedReason: reason,
			List:          []Topic{},
			Mode:          in.mode,
			Limit:         in.limit,
			Sort:          in.sort,
		}, nil
	}

	// Starred topics come from a user's stars; organizations have none.
	if reason, skip := plugins.RequireUserAccount(ctx, pc, Name); skip {
		return &Result{
			Skipped:       true,
			SkippedReason: reason,
			List:          []Topic{},
			Mode:          in.mode,
			Limit:         in.limit,
			Sort:          in.sort,
		}, nil
	}

	if !pluginutil.ExtrasEnabled(pc.Inputs, "extras.metrics.run.puppeteer.scrapping") {
		return &Result{
			Skipped:       true,
			SkippedReason: "puppeteer scrapping disabled via extras",
			List:          []Topic{},
			Mode:          in.mode,
			Limit:         in.limit,
			Sort:          in.sort,
		}, nil
	}

	if pluginutil.LoginFromInputs(pc.Inputs) == "" {
		return &Result{
			Skipped:       true,
			SkippedReason: "no login",
			List:          []Topic{},
			Mode:          in.mode,
			Limit:         in.limit,
			Sort:          in.sort,
		}, nil
	}

	// Ordering is delegated to the page itself (#672): the stars/topics
	// page implements all three declared sort methods server-side, so we
	// pass the mapped parameter and preserve the returned order, exactly
	// like upstream's browser-based navigation did.
	list, err := pc.Provider.StarredTopics(ctx, pageSortParam(in.sort))
	if err != nil {
		wrapped := fmt.Errorf("topics: %w", err)
		if errors.Is(err, githubhtml.ErrNoTopics) {
			return nil, wrapped
		}
		// Network errors (timeouts, transient 5xx, context cancellation)
		// are surfaced as *RetryableError so the engine can retry or
		// expose them on Result.Errors per contract §3.6.
		return nil, xerrors.NewRetryableError(wrapped)
	}

	if in.limit > 0 && len(list) > in.limit {
		removed := len(list) - in.limit
		list = list[:in.limit:in.limit]
		// Upstream appends an "and N more..." pseudo-label after
		// truncation (visible in docs/original_examples). Labels mode
		// only — the icons renderer has nothing to draw for it.
		if renderType(in.mode) == "labels" {
			list = append(list, Topic{Name: fmt.Sprintf("and %d more...", removed)})
		}
	}

	return &Result{
		List:  list,
		Mode:  in.mode,
		Limit: in.limit,
		Sort:  in.sort,
	}, nil
}

// pageSortParam maps the declared plugin_topics_sort values
// (assets/plugins/topics/metadata.yml: stars / activity / starred) to
// the sort parameter of github.com/stars/{user}/topics. Unknown values
// fall back to the declared default "stars" (#672).
func pageSortParam(sort string) string {
	switch sort {
	case "activity":
		return "updated" // "Recently active"
	case "starred":
		return "created" // "Recently starred"
	default: // "stars" and unknown values → "Most stars"
		return "stars"
	}
}

func parseInputs(in map[string]any) topicsInputs {
	// Defaults mirror assets/plugins/topics/metadata.yml (mode: starred,
	// sort: stars). The previous mode default "icons" diverged from the
	// declared contract (#672): ParseInputs does not inject metadata
	// defaults, so this literal IS the effective default.
	out := topicsInputs{
		mode:  pluginutil.ReadStringDefault(in, "plugin_topics_mode"),
		limit: pluginutil.DefaultInt("plugin_topics_limit"),
		sort:  pluginutil.ReadStringDefault(in, "plugin_topics_sort"),
	}
	if v, ok := pluginutil.ReadInt(in, "plugin_topics_limit"); ok {
		out.limit = v
	}
	return out
}
