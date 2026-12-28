# Contributing to github-metrics

Thanks for your interest in contributing. This document covers the
development workflow, test categories, and asset-regeneration paths.
For the user-facing project overview, see [`README.md`](README.md);
for the migration story from upstream, see
[`docs/migration-to-go.md`](docs/migration-to-go.md).

## Scope discipline

This project is a **subset port** of [lowlighter/metrics](https://github.com/lowlighter/metrics).
The user-facing list of supported and unported features lives in
[`docs/migration-to-go.md`](docs/migration-to-go.md). CI gates in
[`tests/compliance/compliance_test.go`](tests/compliance/compliance_test.go)
enforce the adopted plugin set so that unported slugs cannot sneak into
production code.

Concretely, the following are **out of scope** and will be rejected:

- Web instance / OAuth / Insights HTML
- Social and external-API plugins (`anilist`, `leetcode`, `chess`,
  `wakatime`, etc. — 19 slugs)
- Community plugin / template extensions
- PDF / Markdown output formats

If you have a use case that needs one of these, please open a discussion
issue first.

## Development quickstart

The developer tooling is managed with [mise](https://mise.jdx.dev/).
Activate mise in your shell so the pinned tools are on `PATH` for the git
hooks and for commands such as `go test`. Follow the
[shell setup guide](https://mise.jdx.dev/shell-setup.html) to add the
activation line for your shell to its startup file, for example
`eval "$(mise activate bash)"` for Bash. Running `mise activate` on its own
only prints the script.

```sh
git clone https://github.com/mjun0812/github-metrics.git
cd github-metrics

# Install the developer tooling pinned in mise.toml, the same versions
# CI uses (Go, gofumpt, golangci-lint, govulncheck, lefthook, oxfmt,
# typos, arbitre, shellcheck, rumdl, agnix).
mise install

# Wire the lefthook git hooks so format + lint + `go mod tidy` run
# automatically on every `git commit`. The hooks run the same binaries
# CI runs, so a failing commit is the same failure CI would report.
mise run hooks-install

# Build, test, and lint.
mise run build
mise run test
mise run lint
```

`mise tasks` lists every task with a description. They are defined in
`mise-tasks/`, a directory mise reads by default.

To run the full pre-commit pipeline manually (e.g. before pushing a
branch with stacked commits):

```sh
mise run hooks-run
```

To bypass the hooks for a single commit (do not make a habit):

```sh
git commit --no-verify
```

## Toolchain

`mise.toml` pins the version of every tool below, and
`.github/workflows/go-ci.yml` installs from it through `jdx/mise-action`,
so bumping a version there updates local hooks and CI together.

| Tool          | Used by                                                              |
| ------------- | -------------------------------------------------------------------- |
| Go            | builds and tests; `go.mod` sets the minimum language version (1.26)  |
| golangci-lint | `mise run lint`, `lefthook.yml`, `go-ci.yml`                         |
| ast-grep      | `mise run lint`, `lefthook.yml`, `go-ci.yml`                         |
| gofumpt       | `lefthook.yml`                                                       |
| govulncheck   | `mise run lint`, `go-ci.yml`                                         |
| lefthook      | the git hooks defined in `lefthook.yml`                              |
| oxfmt         | formats Markdown, YAML, and JSON in `lefthook.yml` and `go-ci.yml`   |
| typos         | spell checks in `mise run lint`, `lefthook.yml` and `go-ci.yml`      |
| arbitre       | `mise run lint`, `lefthook.yml`, `go-ci.yml`                         |
| shellcheck    | `mise run lint`, `lefthook.yml`, `go-ci.yml`, and arbitre            |
| rumdl         | `mise run lint`, `lefthook.yml`, `go-ci.yml`, Markdown lint tests    |
| agnix         | `mise run lint`, `lefthook.yml`, `go-ci.yml`                         |
| Rust          | `mise run resvg-wasm` (with the `wasm32-wasip1` target), `go-ci.yml` |
| wasm-opt      | shrinks the resvg module in `mise run resvg-wasm` (binaryen)         |
| cargo-about   | license notices of the crates in the resvg module                    |

agnix has no Intel macOS build, so mise skips it there; run the hooks with
`LEFTHOOK_EXCLUDE=agnix`, and skip the last step of `mise run lint`.

oxfmt skips the files listed in `.oxfmtrc.json`: generated output
(`action.yml`, `docs/plugins/`, and the root `README.md` / `README_ja.md`,
whose plugins gallery is generated), upstream `assets/`, test fixtures, and
GraphQL. No Node, Python, or Ruby toolchain is required;
mise installs oxfmt as a native binary through its aqua backend.

Go is also pinned in places mise does not reach: `GO_VERSION` in
`.github/workflows/release.yml` and `.github/workflows/regen-doc-samples.yml`,
and the `golang:<version>-bookworm` container image of the `test-race` job
in `go-ci.yml`. Bump them together with `go` in `mise.toml`. Likewise
Rust is pinned in the `Dockerfile`'s `rust:<version>-bookworm` stage; bump
it with `rust` in `mise.toml`, and cargo-about is pinned there too
(`CARGO_ABOUT_VERSION` and its checksums); bump it with
`github:EmbarkStudios/cargo-about`.

### The embedded resvg module

PNG / JPEG output runs resvg compiled to WebAssembly and embedded in the
binary (`internal/wasm`). Neither the module nor resvg's
source is in the repository: `mise run resvg-wasm` runs
`scripts/build-resvg-wasm.sh`, which downloads the resvg crate pinned
there from crates.io, checks its checksum, and builds it into the
gitignored `internal/wasm/resvg/`, along with `NOTICES.txt`,
the license texts of the crates compiled into it, which cargo-about
generates from `scripts/resvg-wasm/about.toml` and `about.hbs`.
`mise run build`, `mise run test`
and the other tasks that build or test the binaries run it first when
the module is missing or its build inputs have changed.

A plain `go build` or `go install` without the module still works: the
binary falls back to a `resvg` executable named by `METRICS_RESVG_PATH`
or found on `PATH`, and fails PNG / JPEG output with an error when there
is none. Setting `METRICS_RESVG_PATH` also selects an external binary
when the module is embedded.

To move to a new resvg release, change `RESVG_VERSION` and
`RESVG_CRATE_SHA256` in the script (the checksum is the `cksum` of that
version in the crates.io index) and `RESVG_VERSION` in the `test-resvg`
job of `go-ci.yml`. If the new release brings in a crate under a license
missing from `accepted` in `about.toml`, or changes a license file that
`about.toml` clarifies, the build fails until `about.toml` is updated.

## Test categories

A plain `go test ./...` deliberately keeps four categories optional so a
clean checkout passes on a stock Go toolchain. CI runs all of them.

### resvg tests

The PNG / JPEG rasterization tests and the `tests/visual` golden-SVG
regression suite need resvg: the embedded module, or a resvg binary.
They skip when neither is available. `mise run test` builds the module
first, so they run there.

`mise run test-resvg` runs only these tests. With a resvg binary of the
same version as the module on `PATH` or in `METRICS_RESVG_PATH`, it also
checks that the module and the binary render the golden cards to
identical PNGs:

```sh
cargo install resvg --version 0.47.0 --locked
mise run test-resvg
```

### Markdown lint tests

gen-plugin-docs' test lints the plugin pages, READMEs and WASM plugin
guides it renders, and the markdown tests of the activity, effort,
notable and repositories plugins lint their sections, with rumdl. Their
configurations, `docs.rumdl.toml` and `output.rumdl.toml` in
`internal/testutil/mdlint`, extend `.rumdl.toml`. They skip when rumdl
is not on `PATH`, unless `METRICS_REQUIRE_RUMDL=1`, as CI sets.

### heavy tests

The `languages` plugin's `recent` and `indepth` sub-modes pull in
go-enry and go-git; their fixture-heavy tests are gated behind
`//go:build heavy`.

```sh
mise run test-heavy
```

### live HTML tests

`internal/githubhtml` reads github.com pages for data GitHub's APIs do
not expose. Its `TestLive` tests check every parser against the real
pages as part of `mise run test`, so that needs the network, but no
token. `go test -short ./...` skips them. Add one with every new parser.

In CI, the [live-html workflow](.github/workflows/live-html.yml) runs them
on every pull request, on pushes to `main` and once a day. It is not a
required check, because an outage or an HTML change on github.com fails it
whatever the pull request changes.

### docker-smoke tests

The production Dockerfile smoke test (build + `--help` invocation +
image-size assertion) is gated behind `//go:build docker_smoke` and
requires docker on PATH.

```sh
mise run docker-smoke
```

To try the image by hand, build it and render the mocked octocat card,
which needs no token:

```sh
docker build -t ghcr.io/mjun0812/github-metrics:dev .
mise run docker-run-cli
```

In CI, the [docker-build workflow](.github/workflows/docker-build.yml)
builds the image and runs similar checks, plus rasterizing a golden
card inside the image with `svg2png`. It runs on pull requests targeting
`main` that change the `Dockerfile`, `.dockerignore`, `go.mod` /
`go.sum`, `internal/tools/svg2png`, the resvg module's build script and
configuration, the docker-build or release workflows, or this smoke
test. Changes to other Go source alone do not
trigger it; run it by hand from the Actions tab
(`gh workflow run docker-build.yml --ref <branch>`) when you need it.

## Golden files

The integration SVG / JSON goldens, the per-plugin partial goldens and
the SVG hash golden are regenerated together:

```sh
mise run update-golden
```

An SVG golden is rewritten only when it differs beyond the footer
timestamp, so `git status` afterwards lists exactly the goldens whose
content changed. To look at the result, `mise run golden-png` rasterizes
the classic and repository goldens to `bin/golden-png/`.

## Releasing

The maintainer release procedure is split into three steps — dry-run
gate, tag push, and post-release verification. Run
`mise run release-dry-run` before pushing a tag to catch issues early; the
dry run does not exercise the GHCR push, the GitHub Release, or the
`action.yml` pinning below.

`action.yml` pinning is automated: after the image is published and
the GitHub Release exists, `release.yml` commits an `action.yml`
regenerated with `VERSION=<tag>` (`image: 'docker://ghcr.io/...:<tag>'`)
on top of the tagged commit and force-moves the pushed tag (and the
`vMAJOR` floating tag for stable releases) to that commit. Do not
commit a pinned `action.yml` to main. The GHCR package must be public,
because `uses:` callers pull the image without credentials.

The [`scripts/release-verify.sh`](scripts/release-verify.sh) helper
covers the post-release manifest / signature / checksum checks. Its
`action.yml` check reads the working tree, so run it from a checkout
of the released tag (`git fetch --tags --force && git checkout <tag>`).

```sh
mise run release-dry-run
```

## Asset regeneration

### Octicons

`assets/octicons/data.json` is generated from the npm-published
`@primer/octicons` build. To refresh it (when bumping the upstream
version):

```sh
npm install --no-save @primer/octicons
mise run gen-octicons
```

`mise run verify-octicons` re-runs the generator and diffs the result —
useful as a CI gate when the upstream version pin advances.

### GeoNames city table

The stargazers worldmap geocodes locations offline against
`internal/geo/cities15000.tsv`, a trimmed copy of the GeoNames
`cities15000` dump, with its CC BY 4.0 attribution in
`internal/geo/NOTICE.txt`. Both are committed and written together by
`scripts/build-geonames.sh`. To refresh them:

```sh
mise run gen-geonames
```

GeoNames publishes a new dump every day and keeps no old ones, so the
script records the export date and the zip's SHA-256 in `NOTICE.txt`,
and keeps the zip in `.cache/geonames/` under that checksum.
`mise run verify-geonames` rebuilds both files from that zip and fails if
they differ; it needs the zip, so it runs only where the refresh was
made (or with `GEONAMES_ZIP` pointing at a copy). Review the diff
before committing: `TestCityAliases_TargetsExist` in `internal/geo`
fails if a city that `cityAliases` points at was renamed or dropped.

### `action.yml`

`action.yml` is auto-generated from `assets/plugins/<slug>/metadata.yml`
plus the core inputs by `internal/tools/gen-action-yml`. The lefthook
`action-yml-drift` hook re-runs the generator on every commit and
fails if the committed file would drift.

```sh
mise run gen-action-yml          # default (image: 'Dockerfile')
VERSION=v1.0.0 mise run gen-action-yml   # release pin (image: 'docker://...')
```

Commit only the default output. `release.yml` generates the release pin
itself when a tag is pushed (see [Releasing](#releasing)).

### Regenerating plugin docs + example SVGs

`docs/plugins/*.md` and the README's plugins-gallery block are
auto-generated from `assets/plugins/<slug>/metadata.yml`. Example SVGs
under `docs/examples/` are regenerated by the `regen-doc-samples`
workflow, which renders them with the published (or branch-built)
image and opens a draft PR with the diff. Do not edit them by hand:

```sh
gh workflow run regen-doc-samples.yml -f branch=main
```

Without `-f branch=...` the workflow uses the published `latest` image.
`mise run docs-samples` (below) is the local alternative.

#### Prerequisites

- `GITHUB_TOKEN` exported (classic PAT with `public_repo` minimum;
  `read:user` / `read:org` / `read:project` if the corresponding
  plugin is enabled for the sample render — see the per-plugin doc
  pages for scope notes).
- No local rasterizer needed: the binaries in the docker image embed
  resvg, so sample rendering rasterizes inside the container.
- Docker image `github-metrics:local` built from this checkout with
  `docker build -t github-metrics:local .`.

#### Markdown only (cheap, no token needed)

```sh
mise run docs
```

Refreshes `docs/plugins/*.md` from each plugin's `metadata.yml` and
updates the README plugins-gallery AUTOGEN block, whose cards and their
texts are listed in `internal/tools/gen-plugin-docs/gallery.go`. Human-authored
zones between `<!-- AUTOGEN_START: ... -->` markers are preserved
byte-identically across re-runs.

#### Japanese translations (`docs/plugins/<slug>.ja.md`)

Every plugin needs a Japanese page. Add the plugin description and a
description for every input to `assets/plugins/<slug>/metadata_ja.yml`.
Use `assets/plugins/languages/metadata_ja.yml` as an example. Types,
defaults, scopes and other machine-readable fields come from `metadata.yml`.

Run `mise run docs` to regenerate both pages and the README galleries. Translate
any hand-written sections in `docs/plugins/<slug>.ja.md` as well.

#### Sample SVGs (needs token + docker)

```sh
mise run docs-samples
```

Renders the SVG (plus a PNG derived from it) for every entry in
`scripts/samples.json` into `docs/examples/`: the per-plugin samples,
their sub-mode variants, `plugin-base`, `metrics-classic`, and the
repository-mode samples.

#### One-shot regeneration

```sh
mise run docs-examples
```

Convenience task that runs `docs-samples` then `docs` in the correct
order (SVGs first so the gallery references valid files).

#### Lint

```sh
mise run docs-lint
```

The Documentation workflow runs this check with Go, Hugo and Python 3.
It rejects incomplete translations and stale generated pages or galleries.
It also builds the site and checks that every guide and plugin page has an
English and Japanese version, a working language switch and valid local
links, images and anchors.

#### Verification after a regeneration round

```sh
git diff --stat docs/plugins/ docs/examples/ README.md
mise run test
mise run lint
mise run hooks-run
```

The compliance test `TestCompliance_DocsPluginPagesMatchAdoptedSet`
will fail if a generated `docs/plugins/<slug>.md` page is missing or
if an unadopted slug snuck into the directory.

#### End-to-end verify from a clean checkout

```sh
git clean -fdx        # destroys local edits — be careful
mise run docs-examples
git status            # expect: only docs/examples/, docs/plugins/ and README.md changes
```

Use this before tagging a release to confirm the generator output is
reproducible from `metadata.yml` alone (no hand-edited files leaked
into the gen path).

### Documentation site

Run `bash site/build.sh server` from the repository root after `mise install`.
Open the URL printed by Hugo. Restart the command after changing the source
Markdown because the script prepares a copy under `site/content/` at startup.
Use `bash site/build.sh --minify` for the production build in `site/public/`.

Edit the root READMEs, `docs/*.md`, or the plugin sources described above.
Pair `name.md` with `name.ja.md` in `docs/`. The script maps the two root
READMEs to Hugo's home pages and uses each first H1 as the page title.
Keep Markdown links relative so they work on GitHub too.

The [Pages workflow](.github/workflows/pages.yml) builds pull requests and
deploys pushes to `main` when the changed files match its `paths` filter.
To republish without a matching change, run **Documentation** manually on
`main` from the Actions tab.

Select
**GitHub Actions** under **Settings → Pages → Build and deployment** before
the first deployment.

## Project layout

```text
cmd/metrics-cli/   GitHub Action / CLI entry point
internal/             All non-public packages (logger, errors,
                      format, config, httpx, githubapi, plugins,
                      templates, plugins/core, ...)
internal/testutil/    Shared mocks + golden file helpers (test-only)
assets/               Embedded plugin / template metadata
                      (vendored from ./org_repo via scripts/sync-assets.sh)
Dockerfile            Production image (multi-stage; builds and embeds resvg)
scripts/              release-verify.sh and other maintainer helpers
tests/                Fixtures, golden files, compliance + integration tests
docs/migration-to-go.md   User-facing migration guide
docs/architecture.md      Architecture overview
docs/rendering.md         Rendering pipeline
docs/configuration.md     Inputs & configuration
docs/scope.md             Adopted / skipped feature scope
docs/github-api-data-sources.md  Per-plugin data-source reference
```

`internal/` is the standard Go visibility boundary — nothing under it
is part of a public API. The project intentionally does **not** ship a
`pkg/` directory; the Action / CLI binaries are the only public
surfaces.

## Commit and PR conventions

- **Conventional Commits** — `feat:` / `fix:` / `chore:` / `docs:` /
  `test:` etc. The subject line is short and concrete; vague verbs
  like "update" or "fix" without context are rejected.
- **Semantic Versioning** — git tags use the `vX.Y.Z` form;
  pre-release suffixes follow SemVer 2.0.0 (e.g. `v1.0.0-rc1`).
- **PR description** — explain _why_, not _what_. Link to the issue or
  discussion that drove the change. Compatibility-relevant changes
  (input naming, output DOM structure, scope) must call out the impact
  explicitly so reviewers can gate on it.

## Reporting bugs / requesting features

- **Bug**: open an issue with a minimal repro (workflow YAML or CLI
  command + observed vs expected output).
- **Feature request**: please first check
  [`docs/migration-to-go.md`](docs/migration-to-go.md) §3 — many
  upstream features are intentionally unported. If your request is
  for an unported feature, the answer is likely to remain "out of
  scope" but open an issue and the maintainer will review.
- **Security issue**: please email the maintainer directly rather
  than opening a public issue.

## License

By contributing you agree that your contributions are licensed under
the project's [MIT License](LICENSE).
