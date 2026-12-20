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
| <a id="token"></a>`token` | GitHub Personal Access Token (Action mode input).<br><br>Action mode: pass via `with: token: ${{ secrets.METRICS_TOKEN }}`; the runner forwards it as the `INPUT_TOKEN` env var. CLI mode: omit this input and export `GITHUB_TOKEN` in the shell instead.<br><br>Resolution order: `INPUT_TOKEN` > `GITHUB_TOKEN` env. No scopes are required by default, though some plugins and features may require additional scopes.<br><br>When using a configuration which does not require a GitHub PAT, it is possible to pass `NOT_NEEDED` instead. When doing so, any settings which defaults on user fetched values will not be templated (e.g. `.user.*`) and will usually need to be set manually. | — | yes | token |
| <a id="user"></a>`user` | GitHub username<br><br>Defaults to [`token`](core.md#token) owner username. | — | no | string |
| <a id="repo"></a>`repo` | GitHub repository<br><br>This option is only relevant for repositories templates | — | no | string |
| <a id="config"></a>`config` | Path of a YAML file of inputs<br><br>The same file the CLI reads with `--config`: nested `plugins:` / `config:` / `committer:` maps flatten into `plugin_*` / `config_*` / `committer_*` inputs, `output:` sets [`config_output`](core.md#config_output), and other top-level keys are inputs as written. The path is relative to the workspace, which needs a checkout first, and it must stay inside the workspace, symlinks included. The file cannot set a token, `github_api_rest`, `github_api_graphql`, `dryrun`, `filename`, `output_dir`, `plugins_wasm`, `plugins_wasm_network` or `plugins_wasm_private`, nor change `output_action` when the workflow sets it to `none`; each one it sets is ignored with a warning.<br><br>Values from the file take precedence over every other `with:` input, as the runner passes declared defaults the same way as values set in the workflow. An input that `with:` sets to something other than its default and the file sets to a different value logs a warning. `--config` takes precedence over this input. | — | no | string |
| <a id="committer_token"></a>`committer_token` | GitHub Token used to commit metrics (**not implemented**) | `${{ github.token }}` | no | token |
| <a id="committer_branch"></a>`committer_branch` | Target branch<br><br>Defaults to the branch the workflow runs on, or the repository default branch when it runs on a tag or pull request | — | no | string |
| <a id="committer_message"></a>`committer_message` | Commit message<br><br>Use `${filename}` to display filename | `Update ${filename} - [Skip GitHub Action]` | no | string |
| <a id="committer_author"></a>`committer_author` | Commit author name | `metrics[bot]` | no | string |
| <a id="committer_email"></a>`committer_email` | Commit author email | `metrics@noreply.localhost` | no | string |
| <a id="committer_gist"></a>`committer_gist` | Gist id (**not implemented**) | — | no | string |
| <a id="filename"></a>`filename` | Output path<br><br>When using an asterisk (`*`), correct extension will automatically be applied according to [`config_output`](core.md#config_output) value | `github-metrics.*` | no | string |
| <a id="output_dir"></a>`output_dir` | Per-plugin SVG output directory (default mode)<br><br>In per-plugin mode, each plugin renders into `<output_dir>/<plugin>.svg`. | `./metrics-renders/` | no | string |
| <a id="combined"></a>`combined` | Render a single combined output instead of per-plugin files<br><br>When `yes`, renders all enabled plugins into a single file at [`filename`](core.md#filename), in the format [`config_output`](core.md#config_output) selects, and the result is handed to the committer (`output_action`) for repo write-back.<br><br>Per-plugin mode supports no `output_action` other than `none`; pass `combined: yes` for the action to commit or open a pull request. Setting `filename` to a non-default value or `-`, or `config_output` to `json` or `yaml`, also forces combined mode. | `no` | no | boolean |
| <a id="markdown"></a>`markdown` | Markdown template path<br><br>Used with [`config_output: markdown`](core.md#config_output). Each `<!-- github-metrics:<plugin> -->` marker, or `<!-- github-metrics:<plugin>:start -->` / `<!-- github-metrics:<plugin>:end -->` pair, is replaced by that plugin's section, and `<!-- github-metrics:all -->` by every section. The output keeps the pairs, so a file can be both the template and the [`filename`](core.md#filename). When the default file is absent, the output is every section in plugin order.<br><br>Only a local path is supported. | `TEMPLATE.md` | no | string |
| <a id="markdown_cache"></a>`markdown_cache` | Markdown file cache<br><br>Used with [`config_output: markdown`](core.md#config_output) in combined mode. A plugin without a markdown form is embedded through `<img>` as its SVG, written to `<markdown_cache>/<plugin>.svg`. The path is relative to the directory of [`filename`](core.md#filename), or to the output directory when `filename` is `-`, and must stay inside it, outside any `.git` directory. With a [`markdown`](core.md#markdown) template, only the sections it has markers for are embedded.<br><br>When [`output_action`](core.md#output_action) commits, the SVGs are committed with the markdown file in one commit; with `output_action: none` they are only written to the workspace. In per-plugin mode the SVGs go to [`output_dir`](core.md#output_dir) instead. | `.cache` | no | string |
| <a id="output_action"></a>`output_action` | Output action<br>- `none`: just write the output file in the workspace, at [`filename`](core.md#filename), or under [`output_dir`](core.md#output_dir) when rendering one file per plugin<br>- `commit`: push output to `committer_branch`<br>- `pull-request`: push output to a new branch and open a pull request to `committer_branch`<br>- `pull-request-merge`: same as `pull-request` and additionally merge pull request<br>- `pull-request-squash`: same as `pull-request` and additionally squash and merge pull request<br>- `pull-request-rebase`: same as `pull-request` and additionally rebase and merge pull request<br><br>💡 When using `pull-request`, you will need to set the last job with a `pull-request-*` action instead, else it won't be merged | `commit` | no | string (values: `none`, `commit`, `pull-request`, `pull-request-merge`, `pull-request-squash`, `pull-request-rebase`) |
| <a id="output_condition"></a>`output_condition` | Output condition<br>- `always`: always try to push changes<br>- `data-changed`: skip changes if no data changed (e.g. like when only metadata changed)<br><br>ℹ️ This option is only relevant when [`config_output: svg`](core.md#config_output) is set | `always` | no | string (values: `always`, `data-changed`) |
| <a id="optimize"></a>`optimize` | Optimization features<br>- `css`: purge and minify CSS styles<br>- `xml`: pretty-print XML (useful to reduce diff)<br><br>Templates may not always honour all provided options | `css, xml` | no | array (values: `css`, `xml`) |
| <a id="setup_community_templates"></a>`setup_community_templates` | Community templates to setup (**not implemented**) | — | no | array |
| <a id="template"></a>`template` | Template | `classic` | no | string |
| <a id="query"></a>`query` | Query parameters<br><br>Pass additional parameters to templates. This is mostly useful for custom templates.<br><br>⚠️ **Do not** use this option to pass other existing parameters, they will be overwritten | `{}` | no | json |
| <a id="extras_css"></a>`extras_css` | Extra CSS (**not implemented**) | — | no | string |
| <a id="extras_js"></a>`extras_js` | Extra JavaScript (**not implemented**) | — | no | string |
| <a id="github_api_rest"></a>`github_api_rest` | GitHub REST API endpoint<br><br>Can be used to support [GitHub enterprises server](https://github.com/enterprise). Leave empty to use default endpoint. | `https://api.github.com` | no | string |
| <a id="github_api_graphql"></a>`github_api_graphql` | GitHub GraphQL API endpoint<br><br>Can be used to support [GitHub enterprises server](https://github.com/enterprise). Leave empty to use default endpoint.<br><br>ℹ️ GraphQL octokit will automatically append `/graphql` to provided endpoint | `https://api.github.com` | no | string |
| <a id="config_timezone"></a>`config_timezone` | Timezone for dates<br><br>Applies to the footer timestamp, habits hour/weekday charts, activity dates and the sponsorships start date. Unknown names, and `Local`, fall back to UTC.<br><br>When unset, a user's metrics use the UTC offset their GitHub profile shows beside their local time, all year with no daylight-saving changes. It is read from the profile page after every plugin has its data. Organizations, repositories, profiles that show no timezone, and runs whose [`github_api_rest`](core.md#github_api_rest) or [`github_api_graphql`](core.md#github_api_graphql) names a GitHub Enterprise Server use UTC. A failed fetch of the page also uses UTC, which changes the dates and the habits charts, so a run that uses the profile offset logs a warning advising to set `config_timezone`. Set it to `UTC` to turn off this detection and the warning.<br><br>Takes a name from the [list of supported timezones](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones), or a fixed offset such as `UTC+05:30`, from `UTC-12:00` to `UTC+14:00`, as the warning suggests for a profile offset that is not a whole hour. | — | no | string |
| <a id="config_locale_datetime"></a>`config_locale_datetime` | Locale for dates and times<br><br>A [BCP 47 language tag](https://en.wikipedia.org/wiki/IETF_language_tag) such as `fr`, `pt-BR` or `zh-TW`, matched to the closest supported locale. Applies to the footer timestamp, habits weekday names and the hour in "Mostly pushes code around", activity dates, stars and repositories dates, the sponsorships start date and stargazers chart labels. Numbers are not affected.<br><br>The default `en-001` is International English (`6 Oct 2024`); use `en-US` for `Oct 6, 2024`. Unsupported tags fall back to the default and are reported in the JSON output's `errors` array. | `en-001` | no | string |
| <a id="config_order"></a>`config_order` | Plugin order (**not implemented**) | — | no | array |
| <a id="config_twemoji"></a>`config_twemoji` | Use twemojis (**not implemented**) | `no` | no | boolean |
| <a id="config_gemoji"></a>`config_gemoji` | Use GitHub custom emojis (**not implemented**) | `yes` | no | boolean |
| <a id="config_octicon"></a>`config_octicon` | Use GitHub octicons (**not implemented**) | `no` | no | boolean |
| <a id="config_display"></a>`config_display` | Display width (for image output formats)<br><br>- `regular`: 480px width | `regular` | no | string (values: `regular`) |
| <a id="config_animations"></a>`config_animations` | Use CSS animations | `yes` | no | boolean |
| <a id="config_base64"></a>`config_base64` | Base64-encoded images<br><br>Enable this option to make self-contained output (i.e. with no external links) | `yes` | no | boolean |
| <a id="config_padding"></a>`config_padding` | Output padding<br><br>Adds space around the card, with the following format:<br>- 1 value for both width and height<br>- 2 values for width first and height second, separated by a comma (`,`)<br><br>Each value must use one of the following formats:<br>- `{number}`<br>- `{number} + {number}%`<br>- `{number}%`<br><br>A percentage is relative to the card's computed size | `0` | no | string |
| <a id="config_rate_limit_guard"></a>`config_rate_limit_guard` | Startup rate-limit gate<br><br>Refresh `GET /rate_limit` once before rendering (the endpoint itself does not consume quota) and act when a pool the run uses is below an internal threshold, instead of starting a render that would silently degrade mid-run when a pool is exhausted.<br>- `off`: no `/rate_limit` call; current behavior (default)<br>- `fail`: abort with a clear error naming the pool, remaining, and reset<br>- `wait`: block until the pool resets (bounded), then proceed<br><br>This option has no effect when [`token: NOT_NEEDED`](core.md#token) is set. | `off` | no | string (values: `off`, `fail`, `wait`) |
| <a id="config_output"></a>`config_output` | Output format<br>- `auto`: Template default (usually `svg` or `markdown`)<br>- `svg`: SVG image<br>- `png`: PNG image (animations not supported)<br>- `jpeg`: JPEG image (animations and transparency not supported)<br>- `json`: JSON data dump<br>- `yaml`: the JSON data dump as YAML<br>- `markdown`: Markdown with links, for a README (classic template). Plugins with a markdown form (`activity`, `notable`, `repositories`) render as markdown; the others are embedded as their SVGs, from [`output_dir`](core.md#output_dir) in per-plugin mode and from [`markdown_cache`](core.md#markdown_cache) in combined mode | `auto` | no | string (values: `auto`, `svg`, `png`, `jpeg`, `json`, `yaml`, `markdown`) |
| <a id="retries"></a>`retries` | Retries in case of failures (for rendering) | `3` | no | number (1–10) |
| <a id="retries_delay"></a>`retries_delay` | Delay between each retry (in seconds, for rendering) | `300` | no | number (0–3600; 0: none) |
| <a id="retries_output_action"></a>`retries_output_action` | Retries in case of failures (for output action) | `5` | no | number (1–10) |
| <a id="retries_delay_output_action"></a>`retries_delay_output_action` | Delay between each retry (in seconds, for output action) | `120` | no | number (0–3600; 0: none) |
| <a id="clean_workflows"></a>`clean_workflows` | Clean previous workflows jobs (**not implemented**) | — | no | array (values: `cancelled`, `failure`, `success`, `skipped`, `startup_failure`, `timed_out`, `all`) |
| <a id="delay"></a>`delay` | Job delay (**not implemented**) | `0` | no | number (0–3600; 0: none) |
| <a id="quota_required_rest"></a>`quota_required_rest` | Minimum GitHub REST API requests quota required to run (**not implemented**) | `200` | no | number (0–5000; 0: none) |
| <a id="quota_required_graphql"></a>`quota_required_graphql` | Minimum GitHub GraphQL API requests quota required to run (**not implemented**) | `200` | no | number (0–5000; 0: none) |
| <a id="quota_required_search"></a>`quota_required_search` | Minimum GitHub Search API requests quota required to run (**not implemented**) | `0` | no | number (0–30; 0: none) |
| <a id="notice_releases"></a>`notice_releases` | Notice about new releases of metrics | `yes` | no | boolean |
| <a id="repositories_private"></a>`repositories_private` | How plugins treat private repositories: `show`, `hide` (count but do not name) or `exclude` (neither count nor name)<br><br>Applies to every private repository the token can see<br>- `show`: count private repositories and list them by name<br>- `hide`: count private repositories in totals (repository count, stargazers, languages, traffic views, …) but leave out every row and JSON field that names one<br>- `exclude`: leave private repositories out of both the totals and the rows<br><br>`exclude` drops private repositories from the account-wide repository list, so plugins built on it (languages, traffic, repositories, …) see only public ones. Plugins that list repositories or events from their own queries (activity, notable, stars, starlists, pinned and starred repositories) drop private entries under both `hide` and `exclude`.<br><br>The repository template (`--template repository --repo owner/name`) always renders the repository it names, even when it is private. | `hide` | no | string (values: `show`, `hide`, `exclude`) |
| <a id="repositories_skipped"></a>`repositories_skipped` | Default skipped repositories<br><br>Added to every plugin input that inherits `repositories_skipped`. | — | no | array |
| <a id="users_ignored"></a>`users_ignored` | Default ignored users<br><br>Added to every plugin input that inherits `users_ignored`. Note that emails are only supported in commits-related elements. | `github-actions[bot], dependabot[bot], dependabot-preview[bot], actions-user, action@github.com` | no | array |
| <a id="commits_authoring"></a>`commits_authoring` | Identifiers that has been used for authoring commits<br><br>Specify names, surnames, username, email addresses that has been used in the past that can be used to detect commits ownerships in some plugins | `.user.login` | no | array |
| <a id="use_prebuilt_image"></a>`use_prebuilt_image` | Use pre-built docker image from [GitHub container registry](https://github.com/lowlighter/metrics/pkgs/container/metrics) (**not implemented**) | `yes` | no | boolean |
| <a id="plugins_wasm"></a>`plugins_wasm` | WASM plugins<br><br>Paths of WebAssembly plugin modules, relative to the working directory (the workspace in an Action run). An entry may end in `#sha256=<digest>` to refuse a module file with any other SHA-256 digest; `metrics-cli --wasm-info <path>` prints it. A module's file name without `.wasm` is its slug, which must be lowercase letters only; `plugin_<slug>: yes` enables it, and its other inputs are `plugin_<slug>_*`. Modules run after the built-in plugins in a sandbox with no file access and no network access unless [`plugins_wasm_network`](core.md#plugins_wasm_network) allows it, and get no private repository data unless [`plugins_wasm_private`](core.md#plugins_wasm_private) allows it. Only the workflow can set this input: the file the [`config`](core.md#config) input names cannot. Experimental: the interface may change, break or be removed in any release without notice. See [WASM plugins](../wasm-plugins.md) for the interface a module implements. | — | no | array |
| <a id="plugins_wasm_network"></a>`plugins_wasm_network` | WASM plugins network access<br><br>Lets each enabled module send HTTPS GET requests to the hosts its manifest declares, which the run's log lists; it reaches no other host. A run on mocked data refuses every request even when this is enabled. When disabled, a module that declares hosts still runs, with every request refused and a warning logged. A module that declares hosts receives only its own `plugin_<slug>*` inputs and an envelope without private repository names, whatever [`plugins_wasm_private`](core.md#plugins_wasm_private) says. Only the workflow can set this input: the file the [`config`](core.md#config) input names cannot. | `no` | no | boolean |
| <a id="plugins_wasm_private"></a>`plugins_wasm_private` | WASM plugins private repository access<br><br>Gives modules that declare no hosts the full envelope: private repositories, non-public events, built-in plugin results and errors, and the inputs the built-in plugins declare, except tokens and `plugins_wasm`. When disabled, every module gets the envelope without private repository names, non-public events, built-in plugin results or errors, and only its own `plugin_<slug>*` inputs. A module that declares hosts never gets private repository data, as it could send it to them. Only the workflow can set this input: the file the [`config`](core.md#config) input names cannot. | `no` | no | boolean |
| <a id="plugins_errors_fatal"></a>`plugins_errors_fatal` | Fatal plugin errors<br><br>When enabled, the job will fail in case of plugin errors, else it will be handled gracefully in output with an error message | `no` | no | boolean |
| <a id="debug"></a>`debug` | Debug mode (**not implemented**) | `no` | no | boolean |
| <a id="verify"></a>`verify` | SVG validity check (**not implemented**) | `no` | no | boolean |
| <a id="debug_flags"></a>`debug_flags` | Debug flags (**not implemented**) | — | no | array |
| <a id="debug_print"></a>`debug_print` | Print output in console (**not implemented**) | `no` | no | boolean |
| <a id="dryrun"></a>`dryrun` | Dry-run<br><br>⚠️ Unlike [`output_action: none`](core.md#output_action), no output file is written to the workspace | `no` | no | boolean |
| <a id="experimental_features"></a>`experimental_features` | Experimental features (**not implemented**) | — | no | array (values: `--optimize-svg`) |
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
