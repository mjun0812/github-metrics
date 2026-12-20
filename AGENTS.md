# github-metrics

Go port of a subset of [lowlighter/metrics](https://github.com/lowlighter/metrics), shipped as a GitHub Action and a CLI. The adopted scope is recorded in [docs/scope.md](docs/scope.md); check it before adding a feature.

## Rendering

Cards are native SVG, rasterized by resvg; there is no browser. resvg is compiled to WebAssembly and embedded in the binary: the build and test tasks (`mise run build`, `mise run test`) build it into the gitignored `internal/wasm/resvg/` first, and plain `go build` / `go test` work without it (rasterizer tests skip). Details are in [docs/rendering.md](docs/rendering.md).

- Reuse the SVG primitives in `internal/templates/chrome/svg.go` in new partials.
- Measure text with `internal/render/fontmetrics`. Fallback fonts in viewers' browsers run up to ~13.5% wider, so give fixed-width elements ~14% headroom (`chipLabelSafety` / `achValueSafety` are precedents) and center overflow-prone text with `text-anchor="middle"`.
- Emit colors as literal `fill` / `stroke` attributes: resvg does not resolve `var()`.
- A section is clipped to the card width (480px) and to the height its partial reports. Content past either edge disappears instead of overflowing, so clamp sizes and account for every pixel of height.
- "chrome" in `chrome_*` inputs and `internal/templates/chrome` means the card's frame, not the browser.

## Conventions

- The action clamps every number input to its `assets/plugins/<plugin>/metadata.yml` min/max and logs a warning (`internal/action/bounds.go`), so plugins do not add limits of their own. Read defaults from that file with `pluginutil.Default*` / `Read*Default` instead of hard-coding them. A zero keeps the meaning upstream gives it (`zero: disable` lifts the limit). Cap a GraphQL connection's `first` at 100, GitHub's largest page.
- Code comments describe the current behavior, never what was removed.
- Use descriptive variable names. The `varnamelen` linter rejects most single-letter names; the only exceptions are the limited cases whitelisted in `.golangci.yml`. Avoid two-letter names too.
- Update `docs/examples/` only through the regen-doc-samples workflow, which regenerates it.
