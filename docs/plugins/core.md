<!-- AUTOGEN_START: title-and-description -->
# Plugin: core

Global configuration and options
<!-- AUTOGEN_END: title-and-description -->

## Sample

This plugin emits no standalone SVG; its inputs are documented below.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="token"></a>`token` | GitHub Personal Access Token (Action mode input). | `` | yes | token |
| <a id="user"></a>`user` | GitHub username | `` | no | string |
| <a id="repo"></a>`repo` | GitHub repository | `` | no | string |
| <a id="config"></a>`config` | Path of a YAML file of inputs | `` | no | string |
| <a id="committer_token"></a>`committer_token` | GitHub Token used to commit metrics (**not implemented**) | `${{ github.token }}` | no | token |
| <a id="committer_branch"></a>`committer_branch` | Target branch | `` | no | string |
| <a id="committer_message"></a>`committer_message` | Commit message | `Update ${filename} - [Skip GitHub Action]` | no | string |
| <a id="committer_author"></a>`committer_author` | Commit author name | `metrics[bot]` | no | string |
| <a id="committer_email"></a>`committer_email` | Commit author email | `metrics@noreply.localhost` | no | string |
| <a id="committer_gist"></a>`committer_gist` | Gist id (**not implemented**) | `` | no | string |
| <a id="filename"></a>`filename` | Output path | `github-metrics.*` | no | string |
| <a id="output_dir"></a>`output_dir` | Per-plugin SVG output directory (default mode) | `./metrics-renders/` | no | string |
| <a id="combined"></a>`combined` | Render a single combined SVG instead of per-plugin files | `no` | no | boolean |
| <a id="markdown"></a>`markdown` | Markdown template path | `TEMPLATE.md` | no | string |
| <a id="markdown_cache"></a>`markdown_cache` | Markdown file cache | `.cache` | no | string |
| <a id="output_action"></a>`output_action` | Output action - `none`: just write the output file in the workspace, at [`filename`](core.md#filename), or under [`output_dir`](core.md#output_dir) when rendering one file per plugin - `commit`: push output to `committer_branch` - `pull-request`: push output to a new branch and open a pull request to `committer_branch` - `pull-request-merge`: same as `pull-request` and additionally merge pull request - `pull-request-squash`: same as `pull-request` and additionally squash and merge pull request - `pull-request-rebase`: same as `pull-request` and additionally rebase and merge pull request - `gist`: push output to `committer_gist` | `commit` | no | string |
| <a id="output_condition"></a>`output_condition` | Output condition - `always`: always try to push changes - `data-changed`: skip changes if no data changed (e.g. like when only metadata changed) | `always` | no | string |
| <a id="optimize"></a>`optimize` | Optimization features - `css`: purge and minify CSS styles - `xml`: pretty-print XML (useful to reduce diff) - `svg`: optimization with SVGO (experimental, requires [`experimental_features: --optimize-svg`](core.md#experimental_features)) | `css, xml` | no | array |
| <a id="setup_community_templates"></a>`setup_community_templates` | Community templates to setup (**not implemented**) | `` | no | array |
| <a id="template"></a>`template` | Template | `classic` | no | string |
| <a id="query"></a>`query` | Query parameters | `{}` | no | json |
| <a id="extras_css"></a>`extras_css` | Extra CSS (**not implemented**) | `` | no | string |
| <a id="extras_js"></a>`extras_js` | Extra JavaScript (**not implemented**) | `` | no | string |
| <a id="github_api_rest"></a>`github_api_rest` | GitHub REST API endpoint | `https://api.github.com` | no | string |
| <a id="github_api_graphql"></a>`github_api_graphql` | GitHub GraphQL API endpoint | `https://api.github.com` | no | string |
| <a id="config_timezone"></a>`config_timezone` | Timezone for dates | `` | no | string |
| <a id="config_locale_datetime"></a>`config_locale_datetime` | Locale for dates and times | `en-001` | no | string |
| <a id="config_order"></a>`config_order` | Plugin order (**not implemented**) | `` | no | array |
| <a id="config_twemoji"></a>`config_twemoji` | Use twemojis (**not implemented**) | `no` | no | boolean |
| <a id="config_gemoji"></a>`config_gemoji` | Use GitHub custom emojis (**not implemented**) | `yes` | no | boolean |
| <a id="config_octicon"></a>`config_octicon` | Use GitHub octicons (**not implemented**) | `no` | no | boolean |
| <a id="config_display"></a>`config_display` | Display width (for image output formats) | `regular` | no | string |
| <a id="config_animations"></a>`config_animations` | Use CSS animations | `yes` | no | boolean |
| <a id="config_base64"></a>`config_base64` | Base64-encoded images | `yes` | no | boolean |
| <a id="config_padding"></a>`config_padding` | Output padding | `0` | no | string |
| <a id="config_rate_limit_guard"></a>`config_rate_limit_guard` | Startup rate-limit gate | `off` | no | string |
| <a id="config_output"></a>`config_output` | Output format - `auto`: Template default (usually `svg` or `markdown`) - `svg`: SVG image - `png`: PNG image (animations not supported) - `jpeg`: JPEG image (animations and transparency not supported) - `json`: JSON data dump - `yaml`: the JSON data dump as YAML - `markdown`: Markdown with links, for a README (classic template). Plugins with a markdown form (`activity`, `notable`, `repositories`) render as markdown; the others are embedded as their SVGs, from [`output_dir`](core.md#output_dir) in per-plugin mode and from [`markdown_cache`](core.md#markdown_cache) in combined mode - `markdown-pdf`: PDF from markdown rendered file - `insights`: Metrics Insights self-contained HTML file (not configurable) | `auto` | no | string |
| <a id="retries"></a>`retries` | Retries in case of failures (for rendering) | `3` | no | number (1–10) |
| <a id="retries_delay"></a>`retries_delay` | Delay between each retry (in seconds, for rendering) | `300` | no | number (0–3600) |
| <a id="retries_output_action"></a>`retries_output_action` | Retries in case of failures (for output action) | `5` | no | number (1–10) |
| <a id="retries_delay_output_action"></a>`retries_delay_output_action` | Delay between each retry (in seconds, for output action) | `120` | no | number (0–3600) |
| <a id="clean_workflows"></a>`clean_workflows` | Clean previous workflows jobs (**not implemented**) | `` | no | array |
| <a id="delay"></a>`delay` | Job delay (**not implemented**) | `0` | no | number (0–3600) |
| <a id="quota_required_rest"></a>`quota_required_rest` | Minimum GitHub REST API requests quota required to run (**not implemented**) | `200` | no | number (0–5000) |
| <a id="quota_required_graphql"></a>`quota_required_graphql` | Minimum GitHub GraphQL API requests quota required to run (**not implemented**) | `200` | no | number (0–5000) |
| <a id="quota_required_search"></a>`quota_required_search` | Minimum GitHub Search API requests quota required to run (**not implemented**) | `0` | no | number (0–30) |
| <a id="notice_releases"></a>`notice_releases` | Notice about new releases of metrics | `yes` | no | boolean |
| <a id="repositories_private"></a>`repositories_private` | How plugins treat private repositories: `show`, `hide` (count but do not name) or `exclude` (neither count nor name) | `hide` | no | string |
| <a id="repositories_skipped"></a>`repositories_skipped` | Default skipped repositories | `` | no | array |
| <a id="users_ignored"></a>`users_ignored` | Default ignored users | `github-actions[bot], dependabot[bot], dependabot-preview[bot], actions-user, action@github.com` | no | array |
| <a id="commits_authoring"></a>`commits_authoring` | Identifiers that has been used for authoring commits | `.user.login` | no | array |
| <a id="use_prebuilt_image"></a>`use_prebuilt_image` | Use pre-built docker image from [GitHub container registry](https://github.com/lowlighter/metrics/pkgs/container/metrics) (**not implemented**) | `yes` | no | boolean |
| <a id="plugins_wasm"></a>`plugins_wasm` | WASM plugins | `` | no | array |
| <a id="plugins_wasm_network"></a>`plugins_wasm_network` | WASM plugins network access | `no` | no | boolean |
| <a id="plugins_wasm_private"></a>`plugins_wasm_private` | WASM plugins private repository access | `no` | no | boolean |
| <a id="plugins_errors_fatal"></a>`plugins_errors_fatal` | Fatal plugin errors | `no` | no | boolean |
| <a id="debug"></a>`debug` | Debug mode | `no` | no | boolean |
| <a id="verify"></a>`verify` | SVG validity check (**not implemented**) | `no` | no | boolean |
| <a id="debug_flags"></a>`debug_flags` | Debug flags - `--cakeday`: simulate registration anniversary - `--halloween`: enable halloween colors *(only first color scheme will be applied if multiple are specified)* - `--winter`: enable winter colors *(only first color scheme will be applied if multiple are specified)* - `--error`: force render error - `--puppeteer-debug`: enable puppeteer debug mode\* - `--puppeteer-disable-headless`: disable puppeteer headless mode *(requires a graphical environment)*\* - `--puppeteer-wait-load`: override puppeteer wait events\* - `--puppeteer-wait-domcontentloaded`: override puppeteer wait events\* - `--puppeteer-wait-networkidle0`: override puppeteer wait events\* - `--puppeteer-wait-networkidle2`: override puppeteer wait events\* | `` | no | array |
| <a id="debug_print"></a>`debug_print` | Print output in console (**not implemented**) | `no` | no | boolean |
| <a id="dryrun"></a>`dryrun` | Dry-run | `no` | no | boolean |
| <a id="experimental_features"></a>`experimental_features` | Experimental features (**not implemented**) | `` | no | array |
| <a id="use_mocked_data"></a>`use_mocked_data` | Use mocked data instead of live APIs | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    template: classic
    config_timezone: Asia/Tokyo
    config_output: svg
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --template classic \
  --output svg --filename github-metrics.svg \
  --plugin config_timezone=Asia/Tokyo
```
<!-- AUTOGEN_END: usage-snippet -->

## Requirements

Core has no standalone visual output; this page documents its inputs only. The plugin implements global configuration parsing (template selection, timezone, animations, output format, etc.) and the parallel plugin runner that drives every other plugin. There are no API scopes or render prerequisites of its own — every other plugin in this repository depends on `core` having populated `data.Config` before it runs.

## Related input namespaces

Two additional input namespaces live outside this `core` page even though they share the "no standalone SVG" property:

- **`chrome_*`** ([`assets/plugins/chrome/metadata.yml`](../../assets/plugins/chrome/metadata.yml)) — six per-section boolean inputs that gate the legacy chrome sections (`chrome_header` / `chrome_activity` / `chrome_community` / `chrome_repositories` / `chrome_metadata` / `chrome_introduction`).
- **`plugin_<slug>` / `plugin_<slug>_<opt>`** — declared in each plugin's own `assets/plugins/<slug>/metadata.yml`; see the corresponding `docs/plugins/<slug>.md` page.

## Input resolution (v3.0)

After the v3.0 mode unification ([#646](https://github.com/mjun0812/github-metrics/issues/646)) the binary has a single dispatch path. Every invocation resolves inputs from these layers, applied in this order (later layers override earlier ones):

1. **Env layer**: `INPUT_<UPPER>` env vars (one per `with:` key set by the GitHub Actions runner) and the `INPUTS` env var (a single JSON object).
2. **`--config <path>.yaml`**, or else the file the [`config`](#config) input names: nested `plugins:` / `config:` / `committer:` sub-maps flatten into the same `plugin_*` / `config_*` / `committer_*` namespace.
3. **CLI flags**: `--user`, `--template`, `--plugin key=value`, ... (highest priority).

Once the layers are merged, every input still unset gets the default its `metadata.yml` declares, which is what `action.yml` gives the runner, so a CLI run sees the same inputs as an Actions run. Then a number input outside the range shown in its plugin's input table is clamped to that range, as upstream does, with a warning in the log. `retries_delay`, `retries_delay_output_action` (seconds) and the languages analysis timeouts (minutes) also accept a duration with a unit, such as `90s`, `5m` or `1h`, which is clamped to the same range.

The runner passes every input with a default as `INPUT_<UPPER>`, even when the workflow leaves it unset. For `plugin_base` and the `chrome_*` inputs, an `INPUT_<UPPER>` holding exactly the default is ignored, so `plugin_base: yes` still turns on the sections while no `chrome_*` input is set. Setting a `chrome_*` input to `no` in `with:` is therefore the same as leaving it unset; pass it through `INPUTS` or `--plugin` for it to count.

The token is resolved from `inputs["token"]` (= `INPUT_TOKEN`) first, then falls back to the `GITHUB_TOKEN` env var. The pre-v3.0 `GITHUB_ACTIONS=true` dispatch marker is no longer consulted — the GitHub Actions runner still sets it, but the binary ignores it because the runner-supplied `INPUT_<UPPER>` env vars already feed the unified pipeline. Pass `--no-env` to skip the env layer entirely for local debug runs.

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/core/metadata.yml`](../../assets/plugins/core/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
