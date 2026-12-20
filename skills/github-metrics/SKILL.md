---
name: github-metrics
description: Configure and generate GitHub profile or repository metric cards with github-metrics (mjun0812/github-metrics). Use when the user asks to create or update a GitHub profile README metrics card, set up a repository metrics card, write a github-metrics GitHub Actions workflow or --config YAML, choose plugins or input options, migrate from lowlighter/metrics, or render SVG/PNG/JPEG/JSON/YAML/Markdown metrics via CLI, Docker, or GitHub Actions. Do not use for authoring custom WASM plugins, running a lowlighter/metrics web server, or configuring other README stats tools (such as github-readme-stats or streak-stats).
---

# github-metrics

`github-metrics` (`mjun0812/github-metrics`) is a Go reimplementation of a subset of `lowlighter/metrics`. A single binary (`metrics-cli`) runs as a **GitHub Action**, a **standalone CLI**, or a **Docker** container, rendering native SVG (and PNG/JPEG via embedded resvg) without Node.js or a headless browser.

## Workflow

1. **Clarify the target and delivery mode.** Identify:
   - Target: user or organization profile (`template: classic`, default) vs. a single repository (`template: repository`).
   - Delivery: GitHub Actions workflow (inline `with:` or `config:` YAML), local CLI, or Docker.
   - Output mode & format: per-plugin SVGs (default) vs. single combined file (`combined: "yes"`), and format (`svg`, `png`, `jpeg`, `json`, `yaml`, or `markdown` for clickable README links).
   - Data visibility: public-only (`github.token`) vs. private repos or extra scopes (PAT secret such as `METRICS_TOKEN`), and `repositories_private` (`hide` default, `show`, or `exclude`).

2. **Select built-in plugins.** Read [references/catalog.md](references/catalog.md) to pick from the 20 user-visible plugins plus `base`, checking `Supports`, required `Scopes`, and native `Markdown` support.
   - If the user asks for an unadopted feature (listed under [Out-of-Scope Features](#out-of-scope-features)), state that `github-metrics` does not ship it as a built-in feature. For custom sections or external API data, mention the experimental WASM plugin interface (`plugins_wasm` in [references/core-inputs.md](references/core-inputs.md)); authoring WASM modules is outside this skill.

3. **Read only the needed option references.** Open the specific `references/plugins/<slug>.md` file(s) listed in [References](#references) for chosen plugins (typically 1–3 files) and [references/core-inputs.md](references/core-inputs.md) for global `config_*`, `chrome_*`, `output_*`, and `committer_*` inputs.
   - Only emit keys documented in those references. Never invent options or emit removed/unimplemented keys.

4. **Author configuration and README snippets.** Follow the matching pattern in [references/workflows.md](references/workflows.md) (Actions `with:` / `config:` YAML, CLI, Docker, Profile README per-plugin/combined, Linked Markdown, or `repository` template).

5. **Validate and render when tools are available.** If `metrics-cli` or Docker is available, verify the configuration before finishing. For live rendering, export `GITHUB_TOKEN` (for example `GITHUB_TOKEN="$(gh auth token)"`); run `metrics-cli --help` to check flags in the installed version. To verify YAML typing, input names, and SVG rendering without a GitHub token, run with mocked data:

```sh
metrics-cli --no-env --config path/to/metrics.yaml \
  --plugin use_mocked_data=true --dryrun --filename - > /tmp/metrics-preview.svg
```

## Core Rules and Pitfalls

### Input Resolution and Authentication

- **Precedence (highest to lowest):** CLI flags (`--user`, `--template`, `--repo`, `--plugin key=value`, `--output`, `--filename`, `--output-dir`, `--combined`, `--config`, `--dryrun`) > `--config` / `config:` YAML > `INPUT_<UPPER>` / `INPUTS` JSON > `metadata.yml` defaults. Pass `--no-env` to skip the environment layer.
- **Token passing:**
  - GitHub Actions: pass `with.token` (`${{ secrets.METRICS_TOKEN }}` for full metrics or `${{ github.token }}` for public data).
  - CLI / Docker: export `GITHUB_TOKEN` in the environment. There is **no** `--token` flag.
- **Repository template:** Always pass owner and repository separately (`user: <owner>`, `repo: <name>`, `template: repository`; CLI `--template repository --user <owner> --repo <name>` without an `owner/` prefix in `--repo`). Use `combined: "yes"` for a single card.

### Output Modes: Per-Plugin vs. Combined

- **Per-plugin mode (default):** Writes `<output_dir>/<plugin>.svg` (default `./metrics-renders/`). The built-in committer does **not** commit multiple files, so workflows **must** set `output_action: none` and commit `output_dir` in a subsequent step.
- **Combined mode (`combined: "yes"`):** Renders all enabled plugins into one file at `filename` (default `github-metrics.*`, where `*` expands to the output format extension). Required for `output_action: commit` or `pull-request*` with `permissions: contents: write`. Setting a non-default `filename` (including `-`) or `config_output: json` / `yaml` also enables combined mode automatically.

### Linked Markdown (`config_output: markdown`)

- `markdown` is an **output format** of the `classic` template (`config_output: markdown`), not a template (`template: markdown` does not exist).
- Only four plugins render native clickable Markdown: `activity`, `effort`, `notable`, and `repositories`. All other enabled plugins are embedded as `<img>` SVGs (from `output_dir` in per-plugin mode, or `markdown_cache` — default `.cache` — in combined mode).
- Place markers in the target file (`<!-- github-metrics:<slug> -->`, `:start`/`:end` pairs, or `<!-- github-metrics:all -->`) and point both `markdown` and `filename` at the same file (for example `README.md`).
- In per-plugin mode with `config_output: markdown`, set `output_action: none` and commit both the markdown file and `output_dir` in a follow-up step. In combined mode, `output_action: commit` commits the markdown file and `markdown_cache` SVGs together.

### `--config` and Workflow `config:` YAML Rules

- **Nesting expansion:** Top-level keys pass through verbatim; `output:` maps to `config_output`, `config:` to `config_*`, `plugins:` to `plugin_*`, and `committer:` to `committer_*`.
- **Strict typing:**
  - Quote strings that YAML would parse as numbers or booleans (for example `user: "12345"`).
  - Arrays accept comma-separated strings (`css, xml`) or YAML sequences (`[css, xml]`), not multi-line `|` blocks.
  - Omit keys to keep defaults; a key with an empty/null value fails the run.
- **Workflow `config:` security restrictions (GitHub Actions only):**
  - Requires `actions/checkout` before the metrics step, and the path (including symlinks) must stay inside the workspace.
  - A workflow `config:` file **cannot** set `token`, `committer_token`, `github_api_rest`, `github_api_graphql`, `dryrun`, `filename`, `output_dir`, `markdown_cache`, `plugins_wasm`, `plugins_wasm_network`, or `plugins_wasm_private`, and cannot override `output_action: none` set in `with:`. Keep those keys in `with:`. CLI `--config` does not have these restrictions.
  - Avoid setting the same input to different non-default values in both `with:` and `config:`.

### Frame Toggles (`chrome_*`) and Privacy

- `chrome_*` (`chrome_header`, `chrome_activity`, `chrome_community`, `chrome_repositories`, `chrome_metadata`, `chrome_introduction`) controls SVG card frame sections, not a web browser.
- Legacy `base: header,repositories` and `plugin_base_<section>` inputs are removed. Use `plugin_header: "yes"` or individual `chrome_*` booleans (and `plugin_base` only as a compatibility toggle for the summary panels).
- `repositories_private` defaults to `hide` (counts private repos in totals without naming them). Use `exclude` to omit private repos from totals as well, or `show` to include names.

## Out-of-Scope Features

Do not configure or promise these unported `lowlighter/metrics` features:

- **Web instance** (HTTP server, OAuth, Insights HTML).
- **Templates other than `classic` and `repository`** (no `terminal` or `markdown` template).
- **External-service built-in plugins:** `wakatime`, `pagespeed`, `posts`, `rss`, `stackoverflow`, `leetcode`, `anilist`, `music`/`spotify`, `steam`, `tweets`, `crypto`, `nightscout`, `stock`, `chess`, `splatoon`, `fortune`, `poopmap`, `screenshot`, `16personalities`.
- **Other unported built-in plugins:** `lines`, `gists`, `followup`, `discussions`, `skyline`, `support`, `code`, `projects`.
- **Removed inputs/formats:** `config_presets` (`--preset`), bulk `--plugins` flag, `plugin_stargazers_worldmap_token`, `plugin_stargazers_worldmap_sample` (worldmap geocodes offline with no token), EJS markdown templates, `markdown-pdf`, and `output_action: gist`.

When migrating a `lowlighter/metrics` workflow, swap `uses:` to `mjun0812/github-metrics@v6`, replace legacy `base:`/`plugin_base_*` with `chrome_*` or `plugin_header`, drop removed inputs, and remove any unported plugin gates.

## References

- [references/catalog.md](references/catalog.md) — Complete list of adopted built-in plugins, supported targets, scopes, and native Markdown support.
- [references/core-inputs.md](references/core-inputs.md) — Implemented global `core` inputs and `chrome_*` frame toggles.
- [references/workflows.md](references/workflows.md) — Ready-to-use examples for GitHub Actions (`with:` and `config:` YAML), CLI, Docker, Profile README (per-plugin and combined), Linked Markdown, and `repository` template.
- Per-plugin input tables (open only the plugins selected for the task): [achievements](references/plugins/achievements.md), [activity](references/plugins/activity.md), [base](references/plugins/base.md), [calendar](references/plugins/calendar.md), [contributors](references/plugins/contributors.md), [effort](references/plugins/effort.md), [habits](references/plugins/habits.md), [header](references/plugins/header.md), [isocalendar](references/plugins/isocalendar.md), [languages](references/plugins/languages.md), [notable](references/plugins/notable.md), [people](references/plugins/people.md), [reactions](references/plugins/reactions.md), [repositories](references/plugins/repositories.md), [sponsors](references/plugins/sponsors.md), [sponsorships](references/plugins/sponsorships.md), [stargazers](references/plugins/stargazers.md), [starlists](references/plugins/starlists.md), [stars](references/plugins/stars.md), [topics](references/plugins/topics.md), [traffic](references/plugins/traffic.md).

## Completion and Side Effects

- **Done when:** Requested configuration files, workflows, or README snippets are written with valid implemented inputs, verified with `metrics-cli` or Docker when available (using mocked data if no token is present), and any required GitHub token scopes, `permissions: contents: write`, or repository secrets (`METRICS_TOKEN`) are clearly reported to the user.
- **Side-effect boundary:** Do not run `git commit`, `git push`, `gh workflow run`, or modify GitHub secrets/branches unless the user explicitly asks for those actions.
