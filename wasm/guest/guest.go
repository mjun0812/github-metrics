// Package guest is the Go SDK for github-metrics WASM plugins. A
// plugin is a package main built with
//
//	GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o <slug>.wasm
//
// that calls Register from an init function. The package provides the
// module's exports (alloc, build, render_svg and render_markdown) and
// the JSON handling docs/wasm-plugins.md describes, so a plugin only
// implements Plugin, and MarkdownRenderer for a markdown form.
//
// A c-shared module never runs main, so Register must be called from
// init.
package guest

import (
	"encoding/json"
	"errors"
	"fmt"
)

// Plugin is what a WASM plugin implements.
type Plugin interface {
	// Build returns the plugin result from envelope, the document the
	// json output writes plus the extended fields docs/wasm-plugins.md
	// lists. The result is written under plugins.<slug> in the json
	// output and is what the render methods receive. A nil result skips
	// the plugin.
	Build(envelope json.RawMessage, inputs Inputs) (any, error)
	// RenderSVG returns the section's SVG body, laid out in a 480px
	// wide box with its top at y=0, and the height in px it consumes.
	// The host clips the body to that box. An empty body or a zero
	// height renders nothing.
	RenderSVG(result json.RawMessage, inputs Inputs) (svg string, height int, err error)
}

// MarkdownRenderer is implemented by a Plugin that has a markdown
// form. A plugin without one is embedded in the markdown output as its
// SVG.
type MarkdownRenderer interface {
	// RenderMarkdown returns the section's markdown, limited to what
	// GitHub's sanitizer keeps.
	RenderMarkdown(result json.RawMessage, inputs Inputs) (string, error)
}

// registered is the plugin Register stored, and manifest what its
// options declared.
var (
	registered Plugin
	manifest   Manifest
)

// Manifest is what the module's manifest export declares.
type Manifest struct {
	// Description is a one-line summary of the plugin.
	Description string `json:"description"`
	// Hosts are the hostnames HTTPGet may reach. Enabling the plugin
	// grants access to exactly these, during Build only.
	Hosts []string `json:"hosts"`
}

// Option sets part of the manifest.
type Option func(*Manifest)

// Description sets the plugin's one-line summary.
func Description(text string) Option {
	return func(m *Manifest) { m.Description = text }
}

// Hosts declares the hostnames, such as "api.deps.dev", that HTTPGet
// may reach. The host lists them in its docs and logs, and enabling
// the plugin grants access to them.
func Hosts(hosts ...string) Option {
	return func(m *Manifest) { m.Hosts = append(m.Hosts, hosts...) }
}

// Register sets the module's plugin and manifest. Call it once, from
// init.
func Register(plugin Plugin, opts ...Option) {
	registered = plugin
	manifest = Manifest{Hosts: []string{}}
	for _, opt := range opts {
		opt(&manifest)
	}
}

// HandleManifest returns the manifest export's JSON output.
func HandleManifest() []byte {
	return encode(manifest)
}

// buildRequest is what the build export receives.
type buildRequest struct {
	Envelope json.RawMessage `json:"envelope"`
	Inputs   Inputs          `json:"inputs"`
}

// renderRequest is what the render exports receive.
type renderRequest struct {
	Result json.RawMessage `json:"result"`
	Inputs Inputs          `json:"inputs"`
}

// errNotRegistered is reported when no plugin was registered.
var errNotRegistered = errors.New("guest: no plugin registered; call guest.Register from init")

// HandleBuild runs the build export on its JSON input and returns its
// JSON output: {"result": ...} or {"error": "..."}.
func HandleBuild(input []byte) []byte {
	var req buildRequest
	if err := decode(input, &req); err != nil {
		return encodeError(err)
	}
	result, err := registered.Build(req.Envelope, req.Inputs)
	if err != nil {
		return encodeError(err)
	}
	return encode(map[string]any{"result": result})
}

// HandleRenderSVG runs the render_svg export on its JSON input and
// returns its JSON output: {"svg": "...", "height": n} or
// {"error": "..."}.
func HandleRenderSVG(input []byte) []byte {
	var req renderRequest
	if err := decode(input, &req); err != nil {
		return encodeError(err)
	}
	svg, height, err := registered.RenderSVG(req.Result, req.Inputs)
	if err != nil {
		return encodeError(err)
	}
	return encode(map[string]any{"svg": svg, "height": height})
}

// HandleRenderMarkdown runs the render_markdown export on its JSON
// input and returns its JSON output: {"markdown": "..."},
// {"fallback": true} for a plugin without a markdown form, or
// {"error": "..."}.
func HandleRenderMarkdown(input []byte) []byte {
	var req renderRequest
	if err := decode(input, &req); err != nil {
		return encodeError(err)
	}
	renderer, ok := registered.(MarkdownRenderer)
	if !ok {
		return encode(map[string]any{"fallback": true})
	}
	body, err := renderer.RenderMarkdown(req.Result, req.Inputs)
	if err != nil {
		return encodeError(err)
	}
	return encode(map[string]any{"markdown": body})
}

// decode unmarshals input into req, checking a plugin is registered.
func decode(input []byte, req any) error {
	if registered == nil {
		return errNotRegistered
	}
	if err := json.Unmarshal(input, req); err != nil {
		return fmt.Errorf("guest: decode input: %w", err)
	}
	return nil
}

// encode marshals output, reporting a marshal failure as the error.
func encode(output any) []byte {
	encoded, err := json.Marshal(output)
	if err != nil {
		return encodeError(fmt.Errorf("guest: encode output: %w", err))
	}
	return encoded
}

// encodeError returns the {"error": "..."} output for err.
func encodeError(err error) []byte {
	encoded, marshalErr := json.Marshal(map[string]string{"error": err.Error()})
	if marshalErr != nil {
		return []byte(`{"error":"guest: encode error"}`)
	}
	return encoded
}
