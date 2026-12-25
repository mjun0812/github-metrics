# Rendering

Output comes in 6 formats: **SVG / PNG / JPEG / JSON / YAML / Markdown**. Since v4.0.0 (#409), rendering is completely browser-free, with no runtime dependency on Chromium / chromedp. The SVG's height is finalized on the Go side, and only rasterization (PNG / JPEG) is delegated to `resvg`. Binaries built with `mise run build` run resvg inside the process as an embedded WebAssembly module; binaries built without the module (plain `go build` / `go install`) need an external `resvg` binary ([SS4.1](#41-embedded-module-external-binary-and-fonts)).

## Table of Contents

- [1. Pipeline overview](#1-pipeline-overview)
- [2. Partials and height finalization](#2-partials-and-height-finalization)
- [3. Decoration pipeline (`render.Apply`)](#3-decoration-pipeline-renderapply)
- [4. resvg rasterization](#4-resvg-rasterization)
- [5. padding](#5-padding)
- [6. JSON output](#6-json-output)
- [7. Markdown output](#7-markdown-output)
- [8. SVG hash (data-changed detection)](#8-svg-hash-data-changed-detection)

---

## 1. Pipeline overview

After plugin execution, `engine.Compute` outputs according to `format` via `dispatchOutput` in `engine/dispatch.go`.

- **json**: Serializes `data` with `MarshalWithProvider` ([SS6](#6-json-output)).
- **markdown**: The template's `RunMarkdown` ([SS7](#7-markdown-output)).
- **svg / png / jpeg**:
  1. `template.Run(ctx, pc)` stacks the partials vertically and generates a single SVG string ([SS2](#2-partials-and-height-finalization)).
  2. It passes through the decoration stages of `render.Apply` in order (octicon substitution -> image inlining -> optional CSS purge / XML formatting) ([SS3](#3-decoration-pipeline-renderapply)).
  3. **svg**: The height is already finalized at generation time, so no rasterizer is called; `render.PadSVG` applies `config_padding` and the result is returned ([SS5](#5-padding)).
  4. **png / jpeg**: The finalized SVG is rasterized by `render.Renderer.Resize` (resvg by default) ([SS4](#4-resvg-rasterization)).

Templates are implemented in Go code, not EJS. Some places retain the `lowlighter/metrics` `.ejs` filenames in comments, but these are just for tracking the porting source; no EJS engine exists at runtime.

## 2. Partials and height finalization

`lowlighter/metrics` measured the rendered height using headless Chromium, measuring the HTML inside `foreignObject`. This port does not use a browser; instead, **each partial reports its own consumed height**:

```go
// internal/templates/template.go
type PartialFunc func(ctx context.Context, pc *PartialContext) (markup string, height int, err error)
```

- `height > 0`: The exact number of px consumed by that partial (native SVG).
- `height == 0`: Height not reported. The markup is still emitted, but sections with `height <= 0` are skipped with a warning during stacking.

`StackSections` in `internal/templates/chrome` accumulates each partial's reported height, arranges them vertically with `<g transform="translate(0,y)">`, and the template writes the finalized value directly into the root `<svg height>` (there is no `height="99999"` placeholder or measurement pass).

The SVG primitives (`WrapSection` / `SVGText` / `SVGField`, etc.) live in `internal/templates/chrome/svg.go`, and new partials should reuse them. Text width is measured by `internal/render/fontmetrics` (embedded Liberation Sans). Since the fallback font in the viewing browser can be up to ~13.5% wider, elements with fixed widths should take ~14% of headroom. See the "Rendering" section of AGENTS.md for implementation notes.

## 3. Decoration pipeline (`render.Apply`)

`render.Apply(stages, svg)` applies `PipelineStage` in order. Each stage is a best-effort chain that passes its input to the next stage even on error, and the caller decides whether the collected errors are fatal (`internal/render/pipeline.go`).

| Stage                       | Description                                                                                     | File              |
| --------------------------- | ----------------------------------------------------------------------------------------------- | ----------------- |
| octicon                     | Replaces `:octicon-<name>-<size>:` with an embedded SVG (data from `assets/octicons/data.json`) | `octicon.go`      |
| image inline                | Fetches remote / local images and inlines them as `data:` URIs                                  | `image_inline.go` |
| CSS optimization (optional) | Purges selectors that do not appear in the HTML and minifies with `tdewolff/minify`             | `css.go`          |
| XML formatting (optional)   | Re-indents and formats the `<svg>`                                                              | `xml_format.go`   |

Only octicon emoji are supported. SVGO-equivalent SVG optimization and twemoji / gemoji substitution are not adopted ([`scope.md`](scope.md#33-other-non-adopted-items)).

## 4. resvg rasterization

PNG / JPEG rasterize the finalized SVG with resvg (`internal/render/resvg.go`, `render.NewResvg`). The resvg command-line program is compiled to WebAssembly (`wasm32-wasip1`) and embedded in the binary; `internal/wasm` runs it in-process with [wazero](https://github.com/tetratelabs/wazero), a pure-Go runtime, so neither cgo nor a resvg binary is needed.

- **PNG**: Passes the SVG to resvg on stdin and receives the PNG on stdout (`rasterizePNG`), whether resvg is the embedded module or an external binary. Since the generated SVG already has images inlined as base64, a resources-dir is not needed.
- **Resolution**: PNG/JPEG are rasterized at `render.RasterScale` (= 2) scale (`--zoom 2`). The SVG coordinate system's 480px width becomes a 960px output width. This is to prevent blurriness on high-DPI (Retina) displays; when embedding at the card's native size, specify the display width as in `<img width="480">`.
- **JPEG**: Since resvg does not output JPEG, it is first converted to PNG and then re-encoded with Go's standard `image/jpeg`.
- **SVG**: Not rasterized. `Resize` with `Convert: svg` only applies padding, but the engine calls `render.PadSVG`, the same step, directly for SVG output.

### 4.1 Embedded module, external binary, and fonts

- Resolution order: `ResvgOpts.ExecPath` -> environment variable `METRICS_RESVG_PATH` -> the embedded module -> `resvg` on `PATH`. An external binary is stat-checked at construction time; when there is neither a module nor a binary, construction errors out immediately (`*InputError`) to prevent silent degradation.
- **Building the module**: the module is not in the repository. `mise run resvg-wasm` (a dependency of `mise run build` / `mise run test`) runs `scripts/build-resvg-wasm.sh`, which downloads the pinned resvg crate from crates.io, verifies its checksum, and builds it into the gitignored `internal/wasm/resvg/`, from where `//go:embed` picks it up. The script also writes `NOTICES.txt` there, the license texts of the crates compiled into the module (generated with cargo-about), which is embedded too and shipped with releases and the Docker image. The resvg program requires its `memmap-fonts` feature, but WASI cannot memory-map files, so the script removes that requirement and builds without the feature; fonts are read into memory instead. A binary built without the module (plain `go build`, `go install`) uses an external binary.
- **Font flags are mandatory**. Since the generated SVG's font stack ends with CSS generic families (`sans-serif` / `monospace`), map them to the Liberation family with `--sans-serif-family "Liberation Sans"`, etc. Without this mapping, resvg silently skips all `<text>` elements.
- **Fonts of the embedded module**: WebAssembly cannot reach the system font database, so the module runs with `--skip-system-fonts` and loads fonts from read-only directory mounts (`internal/render/fontdirs.go`): the Liberation Sans / Serif / Mono files embedded in `internal/render/fontmetrics` (the same files used for measurement), then, when the SVG contains characters beyond ASCII (or numeric character references), the OS font directories the native resvg would search (on Linux `/usr/share/fonts`, `/usr/local/share/fonts`, `~/.fonts`, `~/.local/share/fonts`). The system directories supply CJK and emoji glyphs; the Docker image installs Noto for them. resvg reads every mounted font on each run, so an all-ASCII card skips the system directories and renders with the embedded fonts only. An external binary loads the system fonts itself.
- Given the same fonts, the module and the native binary of the same version produce byte-identical PNGs (`TestResvgWasm_MatchesBinary`). The module is slower: compiling it takes about a second once per process, and a card then takes roughly 20-400 ms.
- resvg does not interpret `var()` / `:root` / `:not`, etc. Colors are output as literal `fill` / `stroke` attributes (`@keyframes` are ignored and drawn with the inline final value, so animation CSS such as for gauges may be left as-is).

Local testing uses `mise run test` or, for the rasterizer tests alone, `mise run test-resvg`.

## 5. padding

`config_padding` supports the `lowlighter/metrics`-compatible `"<absolute> + <relative>%"` format (`internal/render/padding.go`). It was originally meant to absorb browser measurement error, but now that measurement is gone, the default is `0`, which is effectively a no-op. Only when a non-trivial padding is specified does it arithmetically rewrite the root `<svg>`'s width / height / viewBox.

`render.PadSVG` does the rewrite for SVG output, and `Resize` does it for PNG / JPEG output before rasterizing. Both apply to combined-mode output (`engine.Compute`). SVG files in per-plugin mode (`ComputePerPlugin`) are written as they come out of the decoration stages, so padding is not applied to them.

## 6. JSON output

Serializes and returns `data` (MIME `application/json`). The JSON keys of plugin results are fixed via each plugin's struct tags to match `lowlighter/metrics` (`data.plugins.<name>`).

These fields have no upstream counterpart:

- `user.company` and `user.socialAccounts`: the company and the linked accounts of the profile.
- `user.orcid`: the URL of the ORCID iD the profile shows. It is left out when the profile shows none or the profile page could not be read.
- `user.organizations.nodes`: the logins of the organizations the user is publicly a member of, in alphabetical order. `user.organizations.totalCount` can be higher, as it counts the private memberships the token can see; those are not listed. The list is left out when it could not be fetched.
- `plugins.achievements.securityAdvisories`: the advisories behind the Defender achievement, each with its `ghsaId`, its `cveId` if it has one, `summary`, `severity`, `publishedAt` and `url`.

## 7. Markdown output

`config_output: markdown` (classic template only; [`scope.md` §2.3](scope.md#23-markdown-output)) writes GitHub-flavored markdown whose links stay clickable in a README. It needs no rasterizer.

- `classic` implements `templates.MarkdownTemplate`. `RunMarkdown` walks the enabled plugins in `partials.PluginPartialOrder`; the chrome sections have no markdown form.
- A plugin registers a markdown partial with `markdown.Register` (`internal/markdown`) from its `init()`. `notable` (`internal/plugins/notable/markdown.go`) is one: a table with a row per entry, each public repository linked to the rendered user's commits (`/commits?author=`), pull requests and issues in it. `repositories` (`internal/plugins/repositories/markdown.go`) lists the repositories its SVG card shows (`cardRepositories`), with links to each one's stargazers, forks, issues and pull requests; hidden private repositories are left out. `activity` (`internal/plugins/activity/markdown.go`) lists its events in a sentence per event type, worded after upstream's, linking the repository, the issue or pull request, the created branch or tag and the fork; an event in a private repository keeps the card's line, the verb and the repository's name, without links or titles. The pull request titles the card does not show are fetched for the markdown output too.
- Any other plugin is embedded as `<img src="<dir>/<slug>.svg" width="480">`. `engine.ComputeMarkdownBundle` renders the SVGs as `ComputePerPlugin` does, then the markdown from the same data. In per-plugin mode `<dir>` is the path from the markdown file to `output_dir`. In combined mode it is `markdown_cache` (default `.cache`), relative to the markdown file's directory: the action writes the SVGs into it, and the committer commits all of them with the markdown in one commit (`internal/action/committer_tree.go`): the git data API builds the commit, and GraphQL `updateRefs` moves the branch to it only while the branch still points at the tip the commit was built on. When the branch moves during the commit and its new tip does not already hold every file, a retry commits on that tip only if it descends from the old one and its new commits left those files alone (or wrote the same content); otherwise the run fails rather than overwrite them or restore a rewound branch. `engine.Compute` alone renders no SVGs, so its markdown leaves such plugins out with a warning.
- Partials emit only HTML that GitHub's sanitizer keeps (`<a>`, `<img>`, `<table>`, `<sub>`, `<b>`, `<br>`). Text goes through `markdown.Escape`; URLs are built with `markdown.GitHubURL` / `WithQuery`. Avatars stay remote URLs, which GitHub proxies: `data:` URIs are stripped.
- Each section is bracketed by `<!-- github-metrics:<slug>:start -->` / `:end` markers. With the `markdown` input's template file, `markdown.Assemble` fills that file's single markers or pairs, and `all` stands for every section; the output can be the next run's template, so `markdown` and `filename` may name the same file.
- An explicit `filename` keeps per-plugin mode for markdown output: it names the markdown file, relative to the working directory, while the SVGs still go to `output_dir`.

## 8. SVG hash (data-changed detection)

Used to determine commit eligibility for `output_condition=data-changed` (`internal/render/svg_hash.go`, `Hash`).

- Hashes the outer HTML of the SVG, with the footer (`<g data-section="metadata">`) removed, using MD5 (32-character hex).
- Differences confined to the footer alone (timezone / version / generated time) produce the same hash.
- The implementation is pure Go (`goquery` + `crypto/md5`). There is no rasterizer dependency.
