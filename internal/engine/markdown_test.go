package engine_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/mjun0812/github-metrics/internal/engine"
	xerrors "github.com/mjun0812/github-metrics/internal/errors"

	_ "github.com/mjun0812/github-metrics/internal/templates/repository"
)

// markdownTestInputs enables two plugins that have no markdown partial.
// Under mocked data header has a result and languages is skipped.
func markdownTestInputs() map[string]any {
	return map[string]any{
		"user":             "octocat",
		"use_mocked_data":  true,
		"plugin_header":    true,
		"plugin_languages": true,
	}
}

// TestComputeMarkdownBundle_EmbedsPerPluginSVGs verifies that a plugin
// without a markdown partial is embedded as its per-plugin SVG under
// svgDir, that a skipped plugin is left out, and that the SVGs are
// returned.
func TestComputeMarkdownBundle_EmbedsPerPluginSVGs(t *testing.T) {
	t.Parallel()
	bundle, _, err := engine.ComputeMarkdownBundle(context.Background(), engine.Request{
		Login: "octocat", Format: "markdown", Inputs: markdownTestInputs(),
	}, newPerPluginTestDeps(), "renders/")
	if err != nil {
		t.Fatalf("ComputeMarkdownBundle: %v", err)
	}
	if len(bundle.SVGs) != 2 {
		t.Fatalf("SVGs = %d, want 2", len(bundle.SVGs))
	}
	want := "<!-- github-metrics:header:start -->\n" +
		`<img src="renders/header.svg" alt="header" width="480">` +
		"\n<!-- github-metrics:header:end -->\n"
	if got := string(bundle.Markdown); got != want {
		t.Errorf("markdown =\n%q\nwant\n%q", got, want)
	}
}

// TestComputeMarkdownBundle_FillsTemplate verifies that the template's
// markers are filled and its other text kept.
func TestComputeMarkdownBundle_FillsTemplate(t *testing.T) {
	t.Parallel()
	bundle, _, err := engine.ComputeMarkdownBundle(context.Background(), engine.Request{
		Login: "octocat", Format: "markdown", Inputs: markdownTestInputs(),
		MarkdownTemplate: "# Hello\n\n<!-- github-metrics:header -->\n\n<!-- github-metrics:languages -->\n",
	}, newPerPluginTestDeps(), "")
	if err != nil {
		t.Fatalf("ComputeMarkdownBundle: %v", err)
	}
	want := "# Hello\n\n<!-- github-metrics:header:start -->\n" +
		`<img src="header.svg" alt="header" width="480">` +
		"\n<!-- github-metrics:header:end -->\n\n" +
		"<!-- github-metrics:languages:start -->\n<!-- github-metrics:languages:end -->\n"
	if got := string(bundle.Markdown); got != want {
		t.Errorf("markdown =\n%q\nwant\n%q", got, want)
	}
}

// TestComputeMarkdownBundle_RejectsTemplateWithoutMarkdown verifies the
// repository template, which has no markdown output, is refused.
func TestComputeMarkdownBundle_RejectsTemplateWithoutMarkdown(t *testing.T) {
	t.Parallel()
	_, _, err := engine.ComputeMarkdownBundle(context.Background(), engine.Request{
		Login: "octocat", Repo: "hello-world", Template: "repository", Account: "repository",
		Format: "markdown", Inputs: markdownTestInputs(),
	}, newPerPluginTestDeps(), "")
	var unsupported *xerrors.UnsupportedFormatError
	if !errors.As(err, &unsupported) {
		t.Errorf("err = %v, want UnsupportedFormatError", err)
	}
}

// TestCompute_MarkdownCombinedLeavesOutSVGOnlyPlugins verifies that a
// single markdown file, having no per-plugin SVGs to embed, leaves out
// plugins without a markdown partial.
func TestCompute_MarkdownCombinedLeavesOutSVGOnlyPlugins(t *testing.T) {
	t.Parallel()
	res, err := engine.Compute(context.Background(), engine.Request{
		Login: "octocat", Template: "classic", Format: "markdown", Inputs: markdownTestInputs(),
	}, newPerPluginTestDeps())
	if err != nil {
		t.Fatalf("Compute: %v", err)
	}
	if res.MIME != engine.MarkdownMIME {
		t.Errorf("MIME = %q, want %q", res.MIME, engine.MarkdownMIME)
	}
	if strings.Contains(string(res.Output), "<img") {
		t.Errorf("combined markdown embeds an SVG:\n%s", res.Output)
	}
}
