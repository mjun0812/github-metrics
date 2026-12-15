// Package templates defines the Template contract used by the engine
// to render a request into one of the supported output formats. The
// concrete templates (classic, repository) implement this interface
// from their own packages; the registry below is how they advertise
// themselves to the engine.
package templates

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"slices"
	"sort"
	"sync"

	xerrors "github.com/mjun0812/github-metrics/internal/errors"
	"github.com/mjun0812/github-metrics/internal/plugins"
	"github.com/mjun0812/github-metrics/internal/plugins/pluginutil"
)

// Template is the contract every renderer implements.
type Template interface {
	Name() string
	Metadata() *TemplateMetadata
	FS() fs.FS
	Check(q map[string]any, account, format string) error
	Run(ctx context.Context, pc *PartialContext) (string, error)
}

// PartialFunc is the signature each partial (header, activity,
// repositories, ...) implements. Functions are meant to be idempotent.
//
// Return values:
//
//   - markup: the SVG/HTML fragment the partial owns (unchanged from the
//     original contract; "" is the canonical "render nothing" signal).
//   - height: the vertical space in px the partial's markup consumes when
//     it is a self-laying-out native SVG partial (Phase B1+, #409).
//     Height reporting semantics:
//     0    = "not self-reported" — the partial is still HTML inside the
//     outer foreignObject, so its height is decided by HTML flow and
//     must be measured externally (the current state of every partial).
//     >0   = the exact number of vertical px this partial consumes; the
//     template may sum these to size the root <svg> once every
//     partial reports (Phase C removes the outer foreignObject).
//   - err: a rendering error; callers abort the whole render on non-nil.
//
// Every partial shares this one signature: an unconverted (HTML) partial
// returns height 0, and a converted (native SVG) partial returns its real
// height through the same return position. There is no separate API for
// the two states.
type PartialFunc func(ctx context.Context, pc *PartialContext) (markup string, height int, err error)

// PartialContext carries the data a partial needs to render its slice
// of the SVG/Markdown output. Helpers (octicon/twemoji/gemoji) land in
// M3; the field is nil-safe for M1 callers.
type PartialContext struct {
	Inputs map[string]any
	Logger *slog.Logger
	Data   *plugins.Data
	// Provider is the lazy + memoized dataprovider (#603) the engine
	// constructs per request. Partials read the resolved user /
	// organization / repository via Provider rather than the legacy
	// pc.Data fields. Nil-safe: unit tests that build PartialContext
	// by hand without wiring a Provider fall back to pc.Data fields.
	Provider plugins.Provider
}

// AllowedFormats is the set of output formats. "markdown" is a format
// of the classic template (docs/scope.md §2.3); terminal / markdown
// templates are not adopted.
var AllowedFormats = map[string]struct{}{
	"svg":      {},
	"png":      {},
	"jpeg":     {},
	"json":     {},
	"yaml":     {},
	"markdown": {},
}

// MarkdownOptions tunes [MarkdownTemplate.RunMarkdown].
type MarkdownOptions struct {
	// SVGPath reports the path, relative to the markdown file, of the
	// per-plugin SVG written for slug. A plugin without a markdown
	// partial is embedded through `<img>` when it reports ok, and left
	// out otherwise. Nil leaves every such plugin out.
	SVGPath func(slug string) (path string, ok bool)
	// Template is the text of the markdown template file. Empty
	// renders the default document: every section, in plugin order.
	Template string
}

// MarkdownTemplate is implemented by templates that render the
// "markdown" output format.
type MarkdownTemplate interface {
	// RunMarkdown renders the markdown document. omitted lists the
	// enabled plugins that have neither a markdown partial nor an SVG
	// to embed.
	RunMarkdown(ctx context.Context, pc *PartialContext, opts MarkdownOptions) (doc string, omitted []string, err error)
}

// CheckFormat returns an UnsupportedFormatError when format is not in
// the supported set declared by metadata. Templates may invoke this
// from their own Check methods to share the validation.
func CheckFormat(meta *TemplateMetadata, format string) error {
	if format == "" {
		return nil
	}
	for _, f := range meta.Formats {
		if f == format {
			return nil
		}
	}
	return xerrors.NewUnsupportedFormatError(format, fmt.Errorf("template supports: %v", meta.Formats))
}

// CheckAccount returns nil when account is in meta.Supports, or an
// InputError otherwise. Templates that need additional shape checks
// (e.g. "repository" template requires q[repo]) layer their own logic
// on top of this helper.
func CheckAccount(meta *TemplateMetadata, account string) error {
	if account == "" || len(meta.Supports) == 0 {
		return nil
	}
	for _, s := range meta.Supports {
		if s == account {
			return nil
		}
	}
	return xerrors.NewInputError("account", fmt.Errorf("template supports: %v", meta.Supports))
}

// ExternalRenderer returns the renderer of the plugin slug when it is
// one Data.ExternalPlugins lists, its plugin_<slug> input is truthy
// and its result renders itself and was not skipped.
func ExternalRenderer(pc *PartialContext, slug string) (plugins.SectionRenderer, bool) {
	if pc == nil || pc.Data == nil || !pluginutil.TruthyInput(pc.Inputs, "plugin_"+slug) {
		return nil, false
	}
	if !slices.Contains(pc.Data.ExternalPlugins(), slug) {
		return nil, false
	}
	raw, present := pc.Data.GetPlugin(slug)
	if !present {
		return nil, false
	}
	if skipper, ok := raw.(interface{ IsSkipped() bool }); ok && skipper.IsSkipped() {
		return nil, false
	}
	renderer, ok := raw.(plugins.SectionRenderer)
	return renderer, ok
}

// IsExternal reports whether slug names a plugin Data.ExternalPlugins
// lists. A template skips its own partial of that name, as the
// external plugin's section takes its place.
func IsExternal(pc *PartialContext, slug string) bool {
	return pc != nil && pc.Data != nil && slices.Contains(pc.Data.ExternalPlugins(), slug)
}

// Registry plumbing -----------------------------------------------------

var (
	registryMu sync.RWMutex
	registry   = map[string]Template{}
)

// Register adds t to the registry. Duplicate names panic, matching the
// plugin registry's contract.
func Register(t Template) {
	registryMu.Lock()
	defer registryMu.Unlock()
	name := t.Name()
	if name == "" {
		panic("templates: Register called with empty name")
	}
	if _, ok := registry[name]; ok {
		panic(fmt.Sprintf("templates: %q registered twice", name))
	}
	registry[name] = t
}

// Get returns the registered template by name.
func Get(name string) (Template, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	t, ok := registry[name]
	return t, ok
}

// MustGet returns the template or a *NotFoundError so callers can
// branch with errors.As. Used by engine.Compute (T057).
func MustGet(name string) (Template, error) {
	if t, ok := Get(name); ok {
		return t, nil
	}
	return nil, xerrors.NewNotFoundError("template:"+name, nil)
}

// Each iterates registered templates in name-sorted order.
func Each(fn func(name string, t Template) error) error {
	registryMu.RLock()
	keys := make([]string, 0, len(registry))
	for k := range registry {
		keys = append(keys, k)
	}
	clone := make(map[string]Template, len(registry))
	for k, v := range registry {
		clone[k] = v
	}
	registryMu.RUnlock()
	sort.Strings(keys)
	for _, k := range keys {
		if err := fn(k, clone[k]); err != nil {
			return err
		}
	}
	return nil
}

// Reset clears the registry. Tests only.
func Reset() {
	registryMu.Lock()
	defer registryMu.Unlock()
	registry = map[string]Template{}
}
