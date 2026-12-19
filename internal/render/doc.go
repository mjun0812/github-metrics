// Package render implements the resvg-backed SVG rasterization, the
// pure-Go svg.Hash, the SVG decoration pipeline (octicon / CSS purge /
// XML format), and the small Renderer interface that engine.Compute
// consumes. Rasterization runs resvg compiled to WebAssembly and
// embedded in the binary (package internal/wasm), or an external resvg
// binary when the module was not embedded or METRICS_RESVG_PATH names
// one. The resvg-dependent tests skip when neither is available.
package render
