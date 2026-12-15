package engine

import (
	"context"
	"errors"
	"fmt"
	"strings"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/render"
	"github.com/mjun0812/github-metrics/internal/templates"
)

// outputFormat is the format dispatchOutput writes: req.Format, else
// the template's first format, else json.
func outputFormat(req Request, tmpl templates.Template) string {
	switch {
	case req.Format != "":
		return req.Format
	case tmpl != nil && tmpl.Metadata() != nil && len(tmpl.Metadata().Formats) > 0:
		return tmpl.Metadata().Formats[0]
	default:
		return "json"
	}
}

// dispatchOutput routes Request.Format through the right marshaller
// and returns the (Output, MIME) pair Compute records in Result.
//
// Behavior:
//
//   - empty Format: defaults to Template.Metadata().Formats[0] when a
//     template is registered; "json" otherwise.
//   - "json": [Marshal](data) → application/json.
//   - "yaml": the json document re-encoded as YAML → application/yaml.
//   - "svg": tmpl.Run + decoration stages, returned verbatim (the
//     template already wrote a Go-computed height — no rasterizer).
//   - "png" / "jpeg": the SVG path plus a resvg rasterization. Renderer
//     comes from deps.Render; nil triggers a lazy *render.Resvg
//     construction.
//   - "markdown": the template's [templates.MarkdownTemplate] output.
//     A single file has no per-plugin SVGs to embed, so plugins without
//     a markdown partial are left out with a warning.
//   - anything else: *UnsupportedFormatError.
//
// Stage-level errors (decoration, rasterization) are appended to
// res.Errors and the call falls through to a best-effort response:
// SVG path returns the decorated SVG, PNG/JPEG path returns
// (nil, "") so the caller can detect the failure via the empty
// Output.
func dispatchOutput(
	ctx context.Context,
	req Request,
	deps Deps,
	tmpl templates.Template,
	data *plugins.Data,
	pcPartial *templates.PartialContext,
	res *Result,
) ([]byte, string, error) {
	format := outputFormat(req, tmpl)
	switch format {
	case "json", "yaml":
		var provider plugins.Provider
		if pcPartial != nil {
			provider = pcPartial.Provider
		}
		body, err := marshalEnabled(ctx, data, provider, req.Inputs)
		if err != nil {
			return nil, "", fmt.Errorf("engine: marshal json: %w", err)
		}
		if format == "yaml" {
			body, err = jsonToYAML(body)
			if err != nil {
				return nil, "", err
			}
			return body, YAMLMIME, nil
		}
		return append(body, '\n'), "application/json", nil

	case "markdown":
		doc, err := renderMarkdown(ctx, req, deps, tmpl, pcPartial, nil)
		if err != nil {
			return nil, "", err
		}
		return []byte(doc), MarkdownMIME, nil

	case "svg", "png", "jpeg":
		if tmpl == nil {
			return nil, "", xerrors.NewInputError("template",
				fmt.Errorf("format %q requires a registered template", format))
		}
		rendered, err := tmpl.Run(ctx, pcPartial)
		if err != nil {
			return nil, "", fmt.Errorf("engine: template %q run: %w", req.Template, err)
		}

		// Stage 2-4: decoration pipeline. US3 wires the actual
		// stages; here we keep an empty slice so the chain is
		// observable but a no-op.
		decorated, stageErrs := render.Apply(buildPipelineStages(ctx, req.Inputs, imageFetcher(deps)), rendered)
		for _, e := range stageErrs {
			deps.Logger.Warn("engine: pipeline stage error", "err", e)
			if res != nil {
				res.Errors = append(res.Errors, e)
			}
		}

		// #409 Phase C: the SVG height is now computed in Go — the
		// template sums each native-SVG partial's self-reported height
		// and writes the root `<svg height>` directly. There is no
		// measurement pass, so the svg path skips the Renderer entirely
		// and returns the decorated SVG verbatim.
		pad := stringSliceInput(req.Inputs, "config_padding")
		if format == "svg" {
			return []byte(render.EnsureTrailingNewline(render.PadSVG(decorated, pad, deps.Logger))), "image/svg+xml", nil
		}

		// Stage 5 (PNG/JPEG only): rasterize via the Renderer interface
		// (resvg). #409 Phase D removed the browser from this path too.
		renderer, err := obtainRenderer(deps)
		if err != nil {
			deps.Logger.Warn("engine: renderer init failed; cannot rasterize",
				"format", format, "err", err)
			if res != nil {
				res.Errors = append(res.Errors, xerrors.NewRetryableError(
					fmt.Errorf("engine: renderer init: %w", err),
				))
			}
			return nil, "", nil
		}

		// #409 Phase D: the upstream `config_padding` default ("0, 8 + 11%")
		// dropped to 0. That 8px + 11% cushion existed only to absorb the
		// browser's foreignObject height-measurement error; resvg
		// rasterizes the SVG at its now-exact Go-computed height, so no
		// cushion is needed. A caller-supplied `config_padding` is still
		// honored (parsed by render.parsePadding, applied by applyPadding).
		out, err := renderer.Resize(ctx, decorated, render.ResizeOpts{
			Convert: format,
			Padding: pad,
		})
		if err != nil {
			deps.Logger.Warn("engine: rasterize failed",
				"format", format, "err", err)
			if res != nil {
				res.Errors = append(res.Errors, fmt.Errorf("engine: resize: %w", err))
			}
			return nil, "", nil
		}
		return out.Body, out.MIME, nil

	default:
		return nil, "", xerrors.NewUnsupportedFormatError(format, errors.New("engine: dispatch"))
	}
}

// MarkdownMIME is the MIME type of "markdown" output.
const MarkdownMIME = "text/markdown; charset=utf-8"

// renderMarkdown runs tmpl's markdown renderer with req.MarkdownTemplate
// and svgPath, logging the plugins it had to leave out.
func renderMarkdown(
	ctx context.Context,
	req Request,
	deps Deps,
	tmpl templates.Template,
	pcPartial *templates.PartialContext,
	svgPath func(slug string) (string, bool),
) (string, error) {
	mdTmpl, ok := tmpl.(templates.MarkdownTemplate)
	if !ok {
		return "", xerrors.NewUnsupportedFormatError("markdown",
			fmt.Errorf("template %q has no markdown output", req.Template))
	}
	doc, omitted, err := mdTmpl.RunMarkdown(ctx, pcPartial, templates.MarkdownOptions{
		SVGPath:  svgPath,
		Template: req.MarkdownTemplate,
	})
	if err != nil {
		return "", fmt.Errorf("engine: template %q markdown: %w", req.Template, err)
	}
	if len(omitted) > 0 {
		deps.Logger.Warn("engine: plugins without a markdown form left out of the markdown output; "+
			"per-plugin mode embeds them as SVG images",
			"plugins", omitted)
	}
	return doc, nil
}

// obtainRenderer returns the configured Renderer when deps.Render is
// non-nil. When nil, a fresh *render.Resvg is constructed. resvg holds
// no long-lived resources (it shells out per call), so there is
// nothing for the caller to close.
func obtainRenderer(deps Deps) (render.Renderer, error) {
	if deps.Render != nil {
		return deps.Render, nil
	}
	return render.NewResvg(render.ResvgOpts{Logger: deps.Logger})
}

// buildPipelineStages assembles the decoration stages applied between
// Template.Run and Renderer.Resize. The chain is fixed-order:
//
//  1. octicon       — always enabled. Replaces `:octicon-<name>(-<size>)?:`
//     placeholders with the embedded SVG fragment.
//  2. image-inline  — only when an ImageFetcher is available (i.e. an
//     HTTP client is wired). Rewrites remote `<img src="http(s)://...">`
//     avatars / icons into self-contained `data:` URIs so the SVG
//     renders on GitHub's camo proxy and offline.
//  3. css           — when the "css" optimization pass is requested.
//     Purges unused selectors and minifies the surviving rules.
//  4. xml           — when the "xml" optimization pass is requested.
//     Re-indents the document with two-space indentation.
//
// A pass is "requested" when the upstream `optimize` input lists it
// (default "css, xml") or the explicit `svg.optimize.<pass>` boolean is
// truthy — see [optimizeEnabled]. Honoring the `optimize` input here is
// what wires the upstream default through: the action / CLI loader only
// ever produces the `optimize` key, never the `svg.optimize.*` form.
//
// Each stage is best-effort: errors land in res.Errors (via Apply)
// and the input is forwarded unchanged to the next stage so a
// localized failure does not break the SVG.
func buildPipelineStages(ctx context.Context, inputs map[string]any, fetcher render.ImageFetcher) []render.PipelineStage {
	stages := []render.PipelineStage{
		{Name: "octicon", Run: render.ReplaceOcticons},
	}
	if fetcher != nil {
		stages = append(stages, render.InlineImagesStage(ctx, fetcher))
	}
	if optimizeEnabled(inputs, "css") {
		stages = append(stages, render.PipelineStage{Name: "css", Run: render.OptimizeCSS})
	}
	if optimizeEnabled(inputs, "xml") {
		stages = append(stages, render.PipelineStage{Name: "xml", Run: render.FormatXML})
	}
	return stages
}

// optimizeEnabled reports whether the named optimization pass should
// run. The wired passes are "css" and "xml"; "svg" (SVGO) is accepted
// by the input grammar but not yet implemented, so buildPipelineStages
// never queries it. It accepts two input shapes and OR's them:
//
//   - the upstream `optimize` input — a comma-separated list normalized
//     to []string (metadata default "css, xml"); this is the only form
//     the action / CLI input loader emits, so it carries the real
//     upstream default into the render pipeline.
//   - the explicit `svg.optimize.<pass>` boolean — set directly by
//     integration tests and advanced callers that bypass the loader.
//
// Either form turning the pass on is sufficient.
func optimizeEnabled(inputs map[string]any, pass string) bool {
	if asBool(inputs, "svg.optimize."+pass) {
		return true
	}
	// The `optimize` input may arrive as a normalized []string
	// ({"css","xml"}) or as a raw comma-separated string ("css,xml")
	// when it comes straight from an INPUT_OPTIMIZE env var, so split
	// each element defensively before matching.
	for _, p := range stringSliceInput(inputs, "optimize") {
		for part := range strings.SplitSeq(p, ",") {
			if strings.EqualFold(strings.TrimSpace(part), pass) {
				return true
			}
		}
	}
	return false
}

// imageFetcher adapts deps.HTTPClient to the render.ImageFetcher
// interface the inline stage consumes. It returns a nil interface when
// no HTTP client is wired (e.g. the mocked-data path), which the
// pipeline reads as "skip image inlining" — guarding against the
// typed-nil interface trap that a direct *httpx.Client assignment would
// hit.
func imageFetcher(deps Deps) render.ImageFetcher {
	if deps.HTTPClient == nil {
		return nil
	}
	return deps.HTTPClient
}

// asBool inspects the normalized Inputs map for a boolean-shaped
// value at `key`. The upstream-compatible input loader produces real
// bool values, but we also tolerate the truthy strings "true" and
// "1" so the dispatch survives test fixtures that bypass the loader.
func asBool(inputs map[string]any, key string) bool {
	if inputs == nil {
		return false
	}
	switch v := inputs[key].(type) {
	case bool:
		return v
	case string:
		return v == "true" || v == "1"
	default:
		return false
	}
}

// stringSliceInput extracts a slice-of-strings input from the
// normalized Inputs map. The upstream input shapes can be either a
// single string or a list; we hand both forms unchanged to the
// downstream Resize call which knows how to interpret them
// (parsePadding handles both).
func stringSliceInput(inputs map[string]any, key string) []string {
	if inputs == nil {
		return nil
	}
	v, ok := inputs[key]
	if !ok {
		return nil
	}
	switch tv := v.(type) {
	case []string:
		out := make([]string, len(tv))
		copy(out, tv)
		return out
	case string:
		if tv == "" {
			return nil
		}
		return []string{tv}
	case []any:
		out := make([]string, 0, len(tv))
		for _, x := range tv {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	default:
		return nil
	}
}
