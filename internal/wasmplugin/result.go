package wasmplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/mjun0812/github-metrics/internal/metadata"
)

const (
	// maxSectionHeight caps the height a render_svg call may report.
	maxSectionHeight = 4096
)

// sectionMarker matches the start of the comments that bracket a
// section of the markdown output. A module may not write one: a stray
// marker would corrupt the document when it is the template of a later
// run.
var sectionMarker = regexp.MustCompile(`<!--\s*github-metrics:`)

// buildInput is what build receives.
type buildInput struct {
	Envelope json.RawMessage `json:"envelope"`
	Inputs   map[string]any  `json:"inputs"`
}

// buildOutput is what build returns. A null or absent result skips the
// plugin.
type buildOutput struct {
	Result json.RawMessage `json:"result"`
	Error  string          `json:"error"`
}

func (out *buildOutput) guestError() string { return out.Error }

// renderInput is what render_svg and render_markdown receive.
type renderInput struct {
	Result json.RawMessage `json:"result"`
	Inputs map[string]any  `json:"inputs"`
}

// svgOutput is what render_svg returns.
type svgOutput struct {
	SVG    string `json:"svg"`
	Height int    `json:"height"`
	Error  string `json:"error"`
}

func (out *svgOutput) guestError() string { return out.Error }

// markdownOutput is what render_markdown returns. Fallback asks for the
// section to be embedded as its SVG instead.
type markdownOutput struct {
	Markdown string `json:"markdown"`
	Fallback bool   `json:"fallback"`
	Error    string `json:"error"`
}

func (out *markdownOutput) guestError() string { return out.Error }

// PluginInputs returns the inputs the WASM plugin slug receives: its
// own, plugin_<slug> and every plugin_<slug>_* input, and unless
// ownOnly is set, every input a metadata.yml declares except tokens and
// plugins_wasm. Inputs no metadata.yml declares belong to WASM plugins,
// so another WASM plugin's inputs, such as its API token, are left out.
// ownOnly is for a plugin that gets no private repository data
// (Module.PublicOnly): declared inputs such as repo or
// repositories_skipped can name private repositories.
func PluginInputs(inputs map[string]any, slug string, ownOnly bool) map[string]any {
	return pluginInputs(inputs, slug, metadata.Inputs(), ownOnly)
}

// pluginInputs is PluginInputs with the declared inputs given.
func pluginInputs(inputs map[string]any, slug string, declared map[string]metadata.Input, ownOnly bool) map[string]any {
	gate := "plugin_" + slug
	out := map[string]any{}
	for key, value := range inputs {
		if key == gate || strings.HasPrefix(key, gate+"_") {
			out[key] = value
			continue
		}
		if ownOnly {
			continue
		}
		if decl, ok := declared[key]; ok && decl.Type != "token" && key != InputKey {
			out[key] = value
		}
	}
	return out
}

// Build calls the module's build with envelope, the JSON document
// engine.PluginEnvelope produces, and the plugin's inputs taken from
// inputs: only its own when PublicOnly(allowPrivate) holds. Its requests to the hosts its manifest declares go through
// network; a nil network refuses them.
func (m *Module) Build(
	ctx context.Context, envelope []byte, inputs map[string]any, network *Network, allowPrivate bool,
) (*Result, error) {
	own := PluginInputs(inputs, m.Slug, m.PublicOnly(allowPrivate))
	var out buildOutput
	session := newSession(m, network)
	defer session.logSummary()
	if err := m.callJSON(ctx, ExportBuild, buildInput{Envelope: envelope, Inputs: own}, &out, session); err != nil {
		return nil, err
	}
	res := &Result{module: m, inputs: own}
	trimmed := bytes.TrimSpace(out.Result)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return res, nil
	}
	res.raw = trimmed
	if err := json.Unmarshal(trimmed, &res.published); err != nil {
		return nil, fmt.Errorf("wasm plugin %s: build result: %w", m.Slug, err)
	}
	return res, nil
}

// Result is the result of a WASM plugin's build. It implements
// plugins.SectionRenderer and plugins.Publisher, so the templates render
// it and the json output writes the value build returned.
type Result struct {
	module    *Module
	inputs    map[string]any
	raw       json.RawMessage
	published any
}

// IsSkipped reports whether build returned no result, which leaves the
// plugin out of every output.
func (res *Result) IsSkipped() bool { return res.raw == nil }

// Published implements plugins.Publisher: the value build returned.
func (res *Result) Published() any { return res.published }

// Inputs returns a copy of the plugin inputs build received.
func (res *Result) Inputs() map[string]any { return maps.Clone(res.inputs) }

// RenderSVG implements plugins.SectionRenderer. It calls render_svg and
// returns its markup and the height it reports, capped at
// maxSectionHeight. Markup that is not well-formed XML is an error, as
// it would break the whole card.
func (res *Result) RenderSVG(ctx context.Context) (string, int, error) {
	if res.IsSkipped() {
		return "", 0, nil
	}
	module := res.module
	var out svgOutput
	if err := module.callJSON(ctx, ExportRenderSVG, renderInput{Result: res.raw, Inputs: res.inputs}, &out, newSession(module, nil)); err != nil {
		return "", 0, err
	}
	if out.SVG == "" || out.Height <= 0 {
		return "", 0, nil
	}
	if err := checkWellFormed(out.SVG); err != nil {
		return "", 0, fmt.Errorf("wasm plugin %s: render_svg markup: %w", module.Slug, err)
	}
	height := out.Height
	if height > maxSectionHeight {
		module.logger.Warn("wasm plugin section height capped", "plugin", module.Slug, "height", height, "max", maxSectionHeight)
		height = maxSectionHeight
	}
	return out.SVG, height, nil
}

// RenderMarkdown implements plugins.SectionRenderer. It reports ok
// false, for the section to be embedded as its SVG, when the module
// has no render_markdown or asks for the fallback.
func (res *Result) RenderMarkdown(ctx context.Context) (string, bool, error) {
	module := res.module
	if res.IsSkipped() || !module.markdown {
		return "", false, nil
	}
	var out markdownOutput
	if err := module.callJSON(ctx, ExportRenderMarkdown, renderInput{Result: res.raw, Inputs: res.inputs}, &out, newSession(module, nil)); err != nil {
		return "", false, err
	}
	if out.Fallback {
		return "", false, nil
	}
	if sectionMarker.MatchString(out.Markdown) {
		return "", false, fmt.Errorf("wasm plugin %s: render_markdown output contains a github-metrics section marker", module.Slug)
	}
	return strings.TrimSpace(out.Markdown), true, nil
}

// openElement is an element checkWellFormed has opened and not yet
// closed.
type openElement struct {
	name     xml.Name
	prefixes []string // declared by the element's xmlns:prefix attributes
}

// checkWellFormed reports an error unless the card can embed markup as
// it is. Beyond being a well-formed XML fragment, which closes only the
// elements it opens, it has no XML declaration (a processing instruction
// whose target is xml in any case) or directive, which are valid only at
// the start of a document, and it declares every namespace prefix it
// uses, as the card declares none.
func checkWellFormed(markup string) error {
	decoder := xml.NewDecoder(strings.NewReader(markup))
	decoder.Strict = true
	// RawToken keeps each name's prefix as written, where Token replaces
	// a declared prefix with its URI and so cannot tell the two apart.
	var open []openElement
	for {
		token, err := decoder.RawToken()
		if errors.Is(err, io.EOF) {
			if len(open) > 0 {
				return fmt.Errorf("element <%s> is not closed", open[len(open)-1].name.Local)
			}
			return nil
		}
		if err != nil {
			return err
		}
		switch token := token.(type) {
		case xml.ProcInst:
			if strings.EqualFold(token.Target, "xml") {
				return fmt.Errorf("XML declaration <?%s?> is not allowed", token.Target)
			}
		case xml.Directive:
			return errors.New("directive <!...> is not allowed")
		case xml.StartElement:
			element := openElement{name: token.Name}
			for _, attr := range token.Attr {
				if attr.Name.Space == "xmlns" {
					element.prefixes = append(element.prefixes, attr.Name.Local)
				}
			}
			open = append(open, element)
			if err := checkPrefix(open, token.Name); err != nil {
				return err
			}
			for _, attr := range token.Attr {
				if err := checkPrefix(open, attr.Name); err != nil {
					return err
				}
			}
		case xml.EndElement:
			if len(open) == 0 || open[len(open)-1].name != token.Name {
				return fmt.Errorf("unexpected end element </%s>", token.Name.Local)
			}
			open = open[:len(open)-1]
		}
	}
}

// checkPrefix reports an error if name has a namespace prefix that none
// of the open elements declares. The xml and xmlns prefixes are always
// bound.
func checkPrefix(open []openElement, name xml.Name) error {
	prefix := name.Space
	if prefix == "" || prefix == "xml" || prefix == "xmlns" {
		return nil
	}
	for _, element := range open {
		if slices.Contains(element.prefixes, prefix) {
			return nil
		}
	}
	return fmt.Errorf("namespace prefix %q is not declared", prefix)
}
