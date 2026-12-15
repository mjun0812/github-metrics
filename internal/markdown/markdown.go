// Package markdown renders the "markdown" output format
// (docs/scope.md §2.3): GitHub-flavored markdown with inline HTML,
// whose links stay clickable in a README where an SVG card's cannot.
//
// A plugin opts in by registering a [PartialFunc] from its init(). A
// plugin without one is embedded through `<img>` as its per-plugin SVG
// when the caller wrote one, and left out otherwise.
//
// The HTML a partial emits must survive GitHub's sanitizer: `<a>`,
// `<img>`, `<table>`, `<sub>`, `<b>` and similar are kept, while
// `<map>`, `style` attributes and `data:` URIs are not.
package markdown

import (
	"context"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
	"sync"

	"github.com/mjun0812/github-metrics/internal/templates"
)

// PartialFunc renders one plugin's markdown section. "" renders nothing.
type PartialFunc func(ctx context.Context, pc *templates.PartialContext) (string, error)

var (
	registryMu sync.RWMutex
	registry   = map[string]PartialFunc{}
)

// Register adds the markdown partial of the plugin slug. A later call
// with the same slug replaces the earlier one.
func Register(slug string, fn PartialFunc) {
	registryMu.Lock()
	defer registryMu.Unlock()
	registry[slug] = fn
}

// Lookup returns the markdown partial registered for slug.
func Lookup(slug string) (PartialFunc, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	fn, ok := registry[slug]
	return fn, ok
}

// Escape escapes text for an HTML or markdown context. Besides the
// HTML specials it escapes the characters markdown would read as
// emphasis, code or a link, so a repository description renders as
// written.
func Escape(text string) string {
	escaped := html.EscapeString(text)
	return markdownSpecials.Replace(escaped)
}

var markdownSpecials = strings.NewReplacer(
	`\`, `&#92;`,
	"`", `&#96;`,
	`*`, `&#42;`,
	`_`, `&#95;`,
	`[`, `&#91;`,
	`]`, `&#93;`,
	`|`, `&#124;`,
)

// GitHubURL joins path segments onto https://github.com, escaping each.
// A segment holding "owner/repo" is split so the slash stays a
// separator.
func GitHubURL(segments ...string) string {
	var b strings.Builder
	b.WriteString("https://github.com")
	for _, segment := range segments {
		for part := range strings.SplitSeq(segment, "/") {
			if part == "" {
				continue
			}
			b.WriteByte('/')
			b.WriteString(url.PathEscape(part))
		}
	}
	return b.String()
}

// WithQuery appends the query parameters to rawURL.
func WithQuery(rawURL string, params url.Values) string {
	if len(params) == 0 {
		return rawURL
	}
	return rawURL + "?" + params.Encode()
}

// Link renders an `<a>` element around already-escaped inner HTML.
func Link(href, inner string) string {
	return fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(href), inner)
}

// Image renders an `<img>` element of the given square size. An empty
// src renders nothing.
func Image(src, alt string, size int) string {
	if src == "" {
		return ""
	}
	return fmt.Sprintf(`<img src="%s" alt="%s" width="%d" height="%d">`,
		html.EscapeString(src), html.EscapeString(alt), size, size)
}

// Section is one rendered plugin section.
type Section struct {
	Slug string
	Body string
}

// marker returns the start or end comment that brackets a section.
func marker(slug, edge string) string {
	return "<!-- github-metrics:" + slug + ":" + edge + " -->"
}

// wrap brackets body in its section's start / end markers.
func wrap(slug, body string) string {
	return marker(slug, "start") + "\n" + body + "\n" + marker(slug, "end")
}

// AllSlug is the template marker slug that stands for the default
// document: every section, in plugin order.
const AllSlug = "all"

// Assemble builds the markdown document from the rendered sections.
// With an empty tmpl it joins every section, each bracketed by its
// markers. Otherwise it fills tmpl's markers: a
// `<!-- github-metrics:<slug> -->` marker, or the text between a
// `:start` / `:end` pair, is replaced by the bracketed section, so the
// output can be the template of the next run. A marker naming no
// rendered section is left bracketing nothing.
func Assemble(sections []Section, tmpl string) string {
	bySlug := make(map[string]string, len(sections)+1)
	parts := make([]string, 0, len(sections))
	for _, section := range sections {
		bySlug[section.Slug] = section.Body
		parts = append(parts, wrap(section.Slug, section.Body))
	}
	all := strings.Join(parts, "\n\n")
	if tmpl == "" {
		return all + "\n"
	}
	bySlug[AllSlug] = all

	content := func(slug string) string {
		if slug == AllSlug {
			return all
		}
		return bySlug[slug]
	}
	replaced := pairMarker.ReplaceAllStringFunc(tmpl, func(match string) string {
		sub := pairMarker.FindStringSubmatch(match)
		if sub[1] != sub[3] {
			return match
		}
		return wrapOrEmpty(sub[1], content(sub[1]))
	})
	return singleMarker.ReplaceAllStringFunc(replaced, func(match string) string {
		slug := singleMarker.FindStringSubmatch(match)[1]
		return wrapOrEmpty(slug, content(slug))
	})
}

// wrapOrEmpty brackets body in its markers, or keeps the bare pair when
// body is empty so a later run can still fill it.
func wrapOrEmpty(slug, body string) string {
	if body == "" {
		return marker(slug, "start") + "\n" + marker(slug, "end")
	}
	return wrap(slug, body)
}

var (
	pairMarker   = regexp.MustCompile(`(?s)<!--\s*github-metrics:([a-z0-9-]+):start\s*-->(.*?)<!--\s*github-metrics:([a-z0-9-]+):end\s*-->`)
	singleMarker = regexp.MustCompile(`<!--\s*github-metrics:([a-z0-9-]+)\s*-->`)
)

// SVGEmbed renders the `<img>` that embeds a plugin's per-plugin SVG.
func SVGEmbed(slug, path string) string {
	return fmt.Sprintf(`<img src="%s" alt="%s" width="480">`,
		html.EscapeString(path), html.EscapeString(slug))
}

// Render renders the sections of the enabled plugins listed in order.
// enabled reports whether a plugin is on and has a non-skipped result.
// An external plugin (templates.ExternalRenderer) renders through its
// result's RenderMarkdown, and a plugin with a markdown partial
// through the partial. A plugin with neither, or whose RenderMarkdown
// has no markdown form, is embedded through svgPath when that reports
// a file, and listed in omitted otherwise. An external plugin whose
// RenderMarkdown fails is logged and treated as having no markdown
// form.
func Render(
	ctx context.Context,
	pc *templates.PartialContext,
	order []string,
	enabled func(slug string) bool,
	svgPath func(slug string) (string, bool),
) (sections []Section, omitted []string, err error) {
	for _, slug := range order {
		if !enabled(slug) {
			continue
		}
		if renderer, ok := templates.ExternalRenderer(pc, slug); ok {
			body, rendered, rerr := renderer.RenderMarkdown(ctx)
			if rerr != nil && pc.Logger != nil {
				pc.Logger.Warn("external plugin markdown failed; embedding its SVG", "plugin", slug, "err", rerr)
			}
			if rerr == nil && rendered {
				if body != "" {
					sections = append(sections, Section{Slug: slug, Body: body})
				}
				continue
			}
		} else if fn, ok := Lookup(slug); ok {
			body, ferr := fn(ctx, pc)
			if ferr != nil {
				return nil, nil, fmt.Errorf("markdown: plugin %q: %w", slug, ferr)
			}
			if body != "" {
				sections = append(sections, Section{Slug: slug, Body: body})
			}
			continue
		}
		if svgPath != nil {
			if path, ok := svgPath(slug); ok {
				sections = append(sections, Section{Slug: slug, Body: SVGEmbed(slug, path)})
				continue
			}
		}
		omitted = append(omitted, slug)
	}
	return sections, omitted, nil
}
