package engine

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"strings"

	"github.com/mjun0812/github-metrics/internal/markdown"
	"github.com/mjun0812/github-metrics/internal/render"
	"github.com/mjun0812/github-metrics/internal/templates"
)

// PerPluginResult holds the rendering output for one plugin in per-plugin mode.
type PerPluginResult struct {
	Plugin string
	Output []byte
	Error  error
}

// ComputePerPlugin runs the full plugin data-collection stage once (via
// Compute with no template), then renders each plugin enabled in
// req.Inputs (plugin_<slug>=truthy) into a standalone SVG file.
// Plugin-local failures are recorded in PerPluginResult.Error and skip
// only that plugin's file; other plugins continue. The errors plugins
// recorded during data collection are returned like Result.Errors, and
// req.Die makes the first one fatal as it does in Compute.
//
// Design decision: single Compute pass + partial-render per plugin (efficient).
// Running Compute N times would re-fetch GitHub API data N times.
func ComputePerPlugin(ctx context.Context, req Request, deps Deps) ([]*PerPluginResult, []error, error) {
	run, err := computePerPlugin(ctx, req, deps, "svg")
	if err != nil {
		return nil, nil, err
	}
	return run.results, run.res.Errors, nil
}

// MarkdownBundle is the output of [ComputeMarkdownBundle]: the
// per-plugin SVGs and the markdown document that embeds them.
type MarkdownBundle struct {
	SVGs     []*PerPluginResult
	Markdown []byte
	// Embedded lists, in plugin order, the plugins the markdown embeds
	// through `<img>` as their SVG. A section the markdown template has
	// no marker for is not embedded.
	Embedded []string
}

// ComputeMarkdownBundle renders the per-plugin SVGs as
// [ComputePerPlugin] does, then the markdown document from the same
// data. A plugin with a markdown partial renders as markdown; any other
// is embedded through `<img>` as its SVG, at svgDir + "<slug>.svg"
// (svgDir is the SVG directory relative to the markdown file, "" or
// ending in "/"). A plugin whose SVG failed is left out.
func ComputeMarkdownBundle(ctx context.Context, req Request, deps Deps, svgDir string) (*MarkdownBundle, []error, error) {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	// Reject a template without markdown output before fetching data.
	if tmpl, ok := templates.Get(perPluginTemplateName(req)); ok {
		if err := tmpl.Check(req.Inputs, string(req.Account), "markdown"); err != nil {
			return nil, nil, fmt.Errorf("engine: ComputeMarkdownBundle: %w", err)
		}
	}
	run, err := computePerPlugin(ctx, req, deps, "markdown")
	if err != nil {
		return nil, nil, err
	}
	written := make(map[string]bool, len(run.results))
	for _, pr := range run.results {
		written[pr.Plugin] = pr.Error == nil && len(pr.Output) > 0
	}
	var rendered []string
	svgPath := func(slug string) (string, bool) {
		if !written[slug] {
			return "", false
		}
		rendered = append(rendered, slug)
		return svgDir + slug + ".svg", true
	}
	pcPartial := &templates.PartialContext{
		Inputs:   req.Inputs,
		Logger:   deps.Logger,
		Data:     run.res.Data,
		Provider: run.res.Provider,
		Now:      deps.Now,
	}
	doc, err := renderMarkdown(ctx, req, deps, run.tmpl, pcPartial, svgPath)
	if err != nil {
		return nil, nil, err
	}
	var embedded []string
	for _, slug := range rendered {
		if strings.Contains(doc, markdown.SVGEmbed(slug, svgDir+slug+".svg")) {
			embedded = append(embedded, slug)
		}
	}
	return &MarkdownBundle{SVGs: run.results, Markdown: []byte(doc), Embedded: embedded}, run.res.Errors, nil
}

// perPluginRun is what computePerPlugin produced: the collected data,
// the template it rendered with and one result per enabled plugin.
type perPluginRun struct {
	res     *Result
	tmpl    templates.Template
	results []*PerPluginResult
}

// computePerPlugin collects the data once and renders each enabled
// plugin into a standalone SVG. The deferred fixups run for
// fixupFormat, the format of the document the SVGs end up in: svg, or
// markdown when a markdown document embeds them.
func computePerPlugin(ctx context.Context, req Request, deps Deps, fixupFormat string) (*perPluginRun, error) {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}

	// The template is looked up before any data is fetched, so an
	// unknown name fails without spending API requests.
	templateName := perPluginTemplateName(req)
	tmpl, tmplErr := templates.MustGet(templateName)
	if tmplErr != nil {
		return nil, fmt.Errorf("engine: ComputePerPlugin: template %q: %w", templateName, tmplErr)
	}

	// Stage 1+2: data collection without rendering (no template + json format
	// skips the dispatchOutput template-render stage but still runs core + RunPlugins).
	dataReq := req
	dataReq.Template = ""
	dataReq.Format = "json"
	dataReq.fixupFormat = fixupFormat
	res, err := Compute(ctx, dataReq, deps)
	if err != nil {
		return nil, fmt.Errorf("engine: ComputePerPlugin: data collection: %w", err)
	}

	// Determine the set of plugins to render.
	targets := resolvePerPluginTargets(req.Inputs)

	// #409 Phase C: per-plugin partials emit native SVG with a
	// Go-computed height, so there is no measurement pass — the
	// per-plugin path emits SVG directly and never rasterizes.
	stages := buildPipelineStages(ctx, req.Inputs, deps.HTTPClient)

	results := make([]*PerPluginResult, 0, len(targets))
	for _, slug := range targets {
		pr := renderOnePlugin(ctx, slug, req, deps, tmpl, res, stages)
		results = append(results, pr)
	}
	return &perPluginRun{res: res, tmpl: tmpl, results: results}, nil
}

// perPluginTemplateName is the template per-plugin renders use:
// req.Template, or classic when it names none.
func perPluginTemplateName(req Request) string {
	if req.Template == "" {
		return "classic"
	}
	return req.Template
}

// renderOnePlugin renders a single plugin's partial into a standalone SVG.
func renderOnePlugin(
	ctx context.Context,
	slug string,
	req Request,
	deps Deps,
	tmpl templates.Template,
	res *Result,
	stages []render.PipelineStage,
) *PerPluginResult {
	pr := &PerPluginResult{Plugin: slug}

	// Check for plugin-level error recorded during data collection.
	if raw, present := res.Data.GetPlugin(slug); present {
		if e, isErr := raw.(error); isErr {
			pr.Error = fmt.Errorf("plugin %q failed during data collection: %w", slug, e)
			return pr
		}
	}

	// Build single-plugin inputs: disable all other plugin gates,
	// disable base sections and metadata footer via base="".
	singleInputs := singlePluginInputs(req.Inputs, slug)

	pcPartial := &templates.PartialContext{
		Inputs:   singleInputs,
		Logger:   deps.Logger,
		Data:     res.Data,
		Provider: res.Provider,
		Now:      deps.Now,
	}

	rendered, rerr := tmpl.Run(ctx, pcPartial)
	if rerr != nil {
		pr.Error = fmt.Errorf("engine: per-plugin render %q: %w", slug, rerr)
		return pr
	}

	// Decoration pipeline (octicon replacement, image inlining, CSS/XML opt).
	decorated, stageErrs := render.Apply(stages, rendered)
	for _, e := range stageErrs {
		deps.Logger.Warn("engine: per-plugin pipeline stage error", "plugin", slug, "err", e)
	}

	// #409 Phase C: the partial's native SVG already carries its final
	// Go-computed height, so no resize pass is needed — emit the
	// decorated SVG directly.
	pr.Output = []byte(render.EnsureTrailingNewline(decorated))
	return pr
}

// resolvePerPluginTargets returns the sorted list of plugin slugs to render.
// Collects every top-level `plugin_<slug>` gate that is truthy in inputs.
func resolvePerPluginTargets(inputs map[string]any) []string {
	var out []string
	for k, v := range inputs {
		if !strings.HasPrefix(k, "plugin_") {
			continue
		}
		// Top-level gate only (plugin_<slug>, not plugin_<slug>_<opt>).
		rest := strings.TrimPrefix(k, "plugin_")
		if strings.Contains(rest, "_") {
			continue
		}
		if perPluginIsTruthy(v) {
			out = append(out, rest)
		}
	}
	sort.Strings(out)
	return out
}

// singlePluginInputs returns a copy of inputs modified so that:
//   - only the target plugin's gate (plugin_<slug>) is truthy,
//   - all other top-level plugin gates are disabled,
//   - every chrome section is explicitly off (#640) so a leaked
//     chrome_X from the caller does not pull extra chrome into the
//     per-plugin SVG.
func singlePluginInputs(inputs map[string]any, slug string) map[string]any {
	out := make(map[string]any, len(inputs)+8)
	for k, v := range inputs {
		if strings.HasPrefix(k, "plugin_") {
			rest := strings.TrimPrefix(k, "plugin_")
			if !strings.Contains(rest, "_") {
				// Top-level gate: enable only the target.
				if rest == slug {
					out[k] = true
				} else {
					out[k] = false
				}
				continue
			}
		}
		out[k] = v
	}
	// Enable the target plugin gate (in case it was absent from inputs).
	out["plugin_"+slug] = true
	// Suppress every chrome section explicitly so a caller-supplied
	// chrome_X=yes cannot leak into the per-plugin SVG.
	for _, section := range []string{
		"chrome_header", "chrome_activity", "chrome_community",
		"chrome_repositories", "chrome_metadata", "chrome_introduction",
	} {
		out[section] = false
	}
	return out
}

// perPluginIsTruthy mirrors the action package helper; duplicated here to
// avoid importing the action package (which imports engine — import cycle).
func perPluginIsTruthy(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		s := strings.ToLower(strings.TrimSpace(x))
		return s == "true" || s == "yes" || s == "1" || s == "on"
	case int:
		return x != 0
	case float64:
		return x != 0
	}
	return false
}
