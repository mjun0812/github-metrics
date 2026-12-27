# Adopted Scope and Decisions

This project is a Go port of only a **subset** of the [`lowlighter/metrics`](https://github.com/lowlighter/metrics) (Node.js / EJS). This document records the finalized decisions on "what was adopted and what was not adopted." CLAUDE.md references this document as the source of truth for adoption decisions.

Before starting work on a new feature, always check this document to confirm whether the target is within the adopted scope. The presence of unadopted features is detected in CI by `tests/compliance/compliance_test.go` (see [§4](#4-compliance-gate)).

---

## 1. Runtime forms

- Only two forms are adopted: **GitHub Action** and **CLI**.
- **The Web instance is not adopted** ([§3.1](#31-web-instance-formerly-m5)).

A single binary (`cmd/metrics-cli`) serves as both the Action and the CLI.

## 2. Adopted plugins

Shared data fetching is consolidated in the lazy / memoized Provider in `internal/dataprovider`, and each plugin reads user / repository data from there.

### 2.1 Foundation plugins (always present, not part of the gallery)

| slug   | role                                                                                                             |
| ------ | ---------------------------------------------------------------------------------------------------------------- |
| `core` | Injects configuration (`config_*`) and runs the parallel execution runner for each plugin                        |
| `base` | Summary panel for activity+community / repositories. An opt-in plugin that reads only from `dataprovider` (#625) |

> The former `base` plugin (which also handled shared data fetching) was dismantled in #605; data fetching was split out to `dataprovider`, the identity card to the `header` plugin (#602), and the summary panel to the current `base`, reintroduced in #625.

### 2.2 User-visible plugins (21)

The 21 plugins corresponding to the README gallery and `docs/plugins/*.md`. 19 are ports of upstream plugins:

`header`, `languages` (with `recent` / `indepth` submodes), `activity`, `achievements`, `repositories`, `isocalendar`, `calendar`, `habits`, `stars`, `people`, `notable`, `contributors`, `reactions`, `sponsors`, `sponsorships`, `stargazers`, `traffic`, `topics`, `starlists`

Two are this project's own, with no upstream counterpart: `effort` (estimates of the development effort behind the account's repositories) and `releases` (downloads of the assets attached to the repositories' releases).

`achievements` adds one achievement upstream does not have: Defender, for the security advisories that credit the user.

`header` is an opt-in plugin that renders the identity card (avatar / name / stats). It can be individually included / excluded when embedding the SVG (#602).

For each plugin's inputs, outputs, and required scopes, see the auto-generated pages under [`docs/plugins/`](plugins/). For the list of data fetching methods (REST / GraphQL / HTML scraping / local computation), see [`github-api-data-sources.md`](github-api-data-sources.md).

> The `projects` plugin was adopted once but was removed in #670 as unused.

### 2.3 Markdown output

`config_output: markdown` is adopted as an output format of the `classic` template. It exists for links: GitHub shows an SVG through `<img>`, so links inside the card cannot be clicked, while links in a README's markdown can.

- The output is GitHub-flavored markdown with inline HTML limited to what GitHub's sanitizer keeps (`<a>`, `<img>`, `<table>`, `<sub>`, ...). No `<map>`, no `data:` URIs, no styles.
- A plugin that registers a markdown partial (`internal/markdown`) renders as markdown with links. `notable` links each repository to the rendered user's commits, pull requests and issues in it; `repositories` lists the repositories its card shows, linked to each one's stargazers, forks, issues and pull requests; `activity` lists its events with links to the repository, the issue or pull request, the created ref and the fork, while an event in a private repository shows only the verb and the repository's name, unlinked.
- Every other enabled plugin is embedded as its SVG through `<img>`; with a `markdown` template, only the sections it has markers for. In per-plugin mode the SVG is its per-plugin file in `output_dir`. In combined mode it is written to `markdown_cache` (default `.cache`, relative to the markdown file), as upstream, and the committer commits the markdown file and those SVGs in one commit.
- The `markdown` input names an optional local template file. Its `<!-- github-metrics:<slug> -->` markers, or `:start` / `:end` pairs, are replaced by that section; generated sections keep their pairs so the output can be used as the template of the next run.
- Upstream's EJS markdown templates, `embed()`, remote template URLs and `markdown-pdf` stay unadopted ([§3.3](#33-other-non-adopted-items)).

### 2.4 WASM plugins

Sections outside the adopted plugins come from WASM plugins: WebAssembly modules the workflow lists in `plugins_wasm`, run in a sandbox with no file access ([wasm-plugins.md](wasm-plugins.md)). The feature is experimental: its interface may change, break or be removed in any release without notice. WASM plugins answer the safety concern of §3.3's community plugins: a module reads only the data the JSON output carries and the inputs scoped to it, returns markup the host checks, and is a local file, never fetched.

- A module receives the envelope the JSON output writes, plus the bio, repository list and fetched events, and an `inputs` object of its own inputs. It fetches no GitHub data; the built-in plugins fetch it.
- A module reaches the network only if its manifest declares hosts, and then only those hosts: HTTPS GET without a token, during its build only. The workflow allows that access with `plugins_wasm_network`, off by default, and the docs, `metrics-cli --wasm-info` and the run's log list the hosts. Such a module gets no private repository names, non-public events, built-in plugin results or errors in its envelope, and only its own inputs.
- A module gets private repository data, and the inputs a `metadata.yml` declares less every token and `plugins_wasm`, only when the workflow sets `plugins_wasm_private` (off by default) and the module declares no hosts. Otherwise it gets the public-only envelope and only its own inputs (`plugin_<slug>` and `plugin_<slug>_*`). It never sees the GitHub tokens or another WASM plugin's inputs, such as that plugin's API token.
- `plugins_wasm`, `plugins_wasm_network` and `plugins_wasm_private` are workflow-only: the file the `config` input names cannot set them, so a file in the checkout cannot choose which modules run, let them reach the network or give them private data.
- Plugins that need an external service (§3.2) stay unadopted as built-in plugins; a WASM plugin that declares the service's host can call it.
- The WASM plugins under `wasm/plugins` are demonstrators of the interface, not supported plugins: no release ships their modules. A user who wants one copies its source into their own repository and builds it there; attribution to this repository is appreciated.

WASM plugins are part of the reason the upstream plugins in §3.2 and §3.3 stay out of the built-in set: a user who wants one can build it as a WASM plugin, keeping its maintenance outside this project. The repository has two demonstrators: `introduction` (`wasm/plugins/introduction`), a port of upstream's plugin of that name that uses only the envelope, and `depsdev` (`wasm/plugins/depsdev`), which calls the deps.dev API to show the packages published from the account's repositories.

### 2.5 Date and time locale

`config_locale_datetime` is adopted although upstream has no such input: upstream formats every date and time in fixed English (`Intl.DateTimeFormat("en-GB")`, `toDateString()`). It takes a BCP 47 tag matched to the closest locale in `internal/locale`, whose patterns and month / weekday names are CLDR data from `github.com/go-playground/locales`. The default, `en-001` (International English, `6 Oct 2024`, `2:00 pm`), replaces upstream's per-card English layouts.

- It changes how dates and times of day are written, not the language of the card: labels and relative ages ("3 days ago") stay English.
- Numbers (decimal separators, percentages, currency) are not covered; a locale for them would be a separate input.
- Only left-to-right locales are offered, as SVG `<text>` gets no bidi layout. PNG / JPEG output draws a date only in scripts the rasterizer's fonts cover: the Docker image ships Liberation (Latin, Greek, Cyrillic) and Noto CJK, but no Thai font.

## 3. Features not adopted (implementation prohibited)

### 3.1 Web instance (formerly M5)

The full set of features that expose metrics over HTTP, including an HTTP server / OAuth / Insights HTML / rate limiter / control endpoint.

**Reason for non-adoption**: judged to have high operational cost and to be unnecessary for README badge usage (the Action and CLI satisfy the purpose).

Adding `terminal` / `markdown` etc. templates to `internal/templates/` is also prohibited, as it would conflict with this decision (gated by `TestCompliance_M7_TemplateInvariant`). The `markdown` output format of the classic template ([§2.3](#23-markdown-output)) is not a template and does not add one.

### 3.2 Social / external API plugins (formerly M8)

The group of plugins that require the user to prepare tokens / keys for external services. None of these are adopted:

`wakatime`, `pagespeed`, `posts`, `rss`, `stackoverflow`, `leetcode`, `anilist`, `music`, `steam`, `tweets`,
`crypto`, `nightscout`, `stock`, `chess`, `splatoon`, `fortune`, `poopmap`, `screenshot`, `16personalities`

**Reason for non-adoption**: increases external service dependencies, which is not worth the maintenance cost, and strays from the project's original purpose of handling GitHub data. A user who wants one can build it as a WASM plugin ([§2.4](#24-wasm-plugins)).

### 3.3 Other non-adopted items

A user who wants one of the upstream plugins below can build it as a WASM plugin ([§2.4](#24-wasm-plugins)), as the repository's `introduction` demonstrator is, as far as the data it needs is in the envelope or available from a declared host without GitHub credentials. A plugin that reads private GitHub data the envelope lacks, such as `code` on private source, cannot be rebuilt this way.

| Feature                                                                               | Reason for non-adoption                                                       |
| ------------------------------------------------------------------------------------- | ----------------------------------------------------------------------------- |
| `lines` / `gists` / `followup` / `discussions` / `skyline` / `support` plugins        | Low necessity, heavy API rate consumption, or deprecated `lowlighter/metrics` |
| `code` plugin                                                                         | Risk of private code leakage                                                  |
| EJS markdown templates / Markdown-PDF output                                          | Code execution in templates; PDF generation would reintroduce a browser       |
| Community plugin / dynamic template fetching (WASM plugins: [§2.4](#24-wasm-plugins)) | Safety / maintenance cost                                                     |
| SVGO-equivalent SVG optimization                                                      | CSS purge + XML formatting is sufficient                                      |

The only adopted output formats are **SVG / PNG / JPEG / JSON / YAML / Markdown** (YAML is the JSON data dump re-encoded; Markdown: [§2.3](#23-markdown-output)). See [`rendering.md`](rendering.md) for details.

## 4. Compliance gate

The following automated tests enforce the adopted scope in CI. A failure signals that an unadopted feature has crept in and must be addressed immediately:

- `TestCompliance_M4_AdoptedPlugins`: the set of directories under `internal/plugins/` exactly matches the list of adopted plugins.
- `TestNoUnadoptedPluginReference`: no unadopted plugin slug is present in production code (excluding comments).
- `TestCompliance_M7_TemplateInvariant`: `internal/templates/` contains only `classic` / `repository` (Markdown output is a format of `classic`, not a template).
- `TestCompliance_DocsPluginPagesMatchAdoptedSet`: `docs/plugins/*.md` matches the set of 21 user-visible plugins.
- `TestNoRemovedSentinelComments`: `// removed:` style removal-history comments must not be written.

## 5. Completion history

| Milestone | Content                                                                                                                                                              | Release             |
| --------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------- |
| M1-M10    | Go port MVP from `lowlighter/metrics` (foundation → classic / JSON → rendering → 19 plugins → Action/CLI → repository template → test infrastructure → distribution) | v1.0.0 (2026-05-18) |
| #409      | Full migration to browser-free rendering with native SVG + resvg, eliminating chromedp / Chromium                                                                    | v4.0.0 (2026-07-09) |

The original order of the porting phases was `M1 → M2 → M3 → M4 → M6 → M7 → M9 → M10` (M5 / M8 are missing numbers because they were not adopted). The decision log for #409 is recorded in issue #409 and sub-issues #682-#695.
