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
| `token` | GitHub Personal Access Token (Action mode input). | `` | yes | token |
| `user` | GitHub username | `` | no | string |
| `repo` | GitHub repository | `` | no | string |
| `committer_token` | GitHub Token used to commit metrics | `${{ github.token }}` | no | token |
| `committer_branch` | Target branch | `` | no | string |
| `committer_message` | Commit message | `Update ${filename} - [Skip GitHub Action]` | no | string |
| `committer_gist` | Gist id | `` | no | string |
| `filename` | Output path | `github-metrics.*` | no | string |
| `output_dir` | Per-plugin SVG output directory (default mode) | `./metrics-renders/` | no | string |
| `combined` | Render a single combined SVG instead of per-plugin files | `no` | no | boolean |
| `markdown` | Markdown template path | `TEMPLATE.md` | no | string |
| `markdown_cache` | Markdown file cache | `.cache` | no | string |
| `output_action` | Output action - `none`: just create file in `/metrics_renders` directory of action runner - `commit`: push output to `committer_branch` - `pull-request`: push output to a new branch and open a pull request to `committer_branch` - `pull-request-merge`: same as `pull-request` and additionally merge pull request - `pull-request-squash`: same as `pull-request` and additionally squash and merge pull request - `pull-request-rebase`: same as `pull-request` and additionally rebase and merge pull request - `gist`: push output to `committer_gist` | `commit` | no | string |
| `output_condition` | Output condition - `always`: always try to push changes - `data-changed`: skip changes if no data changed (e.g. like when only metadata changed) | `always` | no | string |
| `optimize` | Optimization features - `css`: purge and minify CSS styles - `xml`: pretty-print XML (useful to reduce diff) - `svg`: optimization with SVGO (experimental, requires [`experimental_features: --optimize-svg`](/source/plugins/core/README.md#experimental_features)) | `css, xml` | no | array |
| `setup_community_templates` | Community templates to setup | `` | no | array |
| `template` | Template | `classic` | no | string |
| `query` | Query parameters | `{}` | no | json |
| `extras_css` | Extra CSS | `` | no | string |
| `extras_js` | Extra JavaScript | `` | no | string |
| `github_api_rest` | GitHub REST API endpoint | `` | no | string |
| `github_api_graphql` | GitHub GraphQL API endpoint | `` | no | string |
| `config_timezone` | Timezone for dates | `` | no | string |
| `config_order` | Plugin order | `` | no | array |
| `config_twemoji` | Use twemojis | `no` | no | boolean |
| `config_gemoji` | Use GitHub custom emojis | `yes` | no | boolean |
| `config_octicon` | Use GitHub octicons | `no` | no | boolean |
| `config_display` | Display width (for image output formats) | `regular` | no | string |
| `config_animations` | Use CSS animations | `yes` | no | boolean |
| `config_base64` | Base64-encoded images | `yes` | no | boolean |
| `config_padding` | Output padding | `0, 8 + 11%` | no | string |
| `config_rate_limit_guard` | Startup rate-limit gate | `off` | no | string |
| `config_private_repository_id` | Private repository ID | `github_id` | no | string |
| `config_output` | Output format - `auto`: Template default (usually `svg` or `markdown`) - `svg`: SVG image - `png`: PNG image (animations not supported) - `jpeg`: JPEG image (animations and transparency not supported) - `json`: JSON data dump - `markdown`: Markdown rendered file - `markdown-pdf`: PDF from markdown rendered file - `insights`: Metrics Insights self-contained HTML file (not configurable) | `auto` | no | string |
| `retries` | Retries in case of failures (for rendering) | `3` | no | number |
| `retries_delay` | Delay between each retry (in seconds, for rendering) | `300` | no | number |
| `retries_output_action` | Retries in case of failures (for output action) | `5` | no | number |
| `retries_delay_output_action` | Delay between each retry (in seconds, for output action) | `120` | no | number |
| `clean_workflows` | Clean previous workflows jobs | `` | no | array |
| `delay` | Job delay | `0` | no | number |
| `quota_required_rest` | Minimum GitHub REST API requests quota required to run | `200` | no | number |
| `quota_required_graphql` | Minimum GitHub GraphQL API requests quota required to run | `200` | no | number |
| `quota_required_search` | Minimum GitHub Search API requests quota required to run | `0` | no | number |
| `notice_releases` | Notice about new releases of metrics | `yes` | no | boolean |
| `repositories_skip_private` | Exclude private repositories from every plugin's view (cross-plugin filter). | `no` | no | boolean |
| `repositories_skipped` | Default skipped repositories | `` | no | array |
| `users_ignored` | Default ignored users | `github-actions[bot], dependabot[bot], dependabot-preview[bot], actions-user, action@github.com` | no | array |
| `use_prebuilt_image` | Use pre-built docker image from [GitHub container registry](https://github.com/lowlighter/metrics/pkgs/container/metrics) | `yes` | no | boolean |
| `plugins_errors_fatal` | Fatal plugin errors | `no` | no | boolean |
| `debug` | Debug mode | `no` | no | boolean |
| `verify` | SVG validity check | `no` | no | boolean |
| `debug_flags` | Debug flags - `--cakeday`: simulate registration anniversary - `--halloween`: enable halloween colors *(only first color scheme will be applied if multiple are specified)* - `--winter`: enable winter colors *(only first color scheme will be applied if multiple are specified)* - `--error`: force render error - `--puppeteer-debug`: enable puppeteer debug mode\* - `--puppeteer-disable-headless`: disable puppeteer headless mode *(requires a graphical environment)*\* - `--puppeteer-wait-load`: override puppeteer wait events\* - `--puppeteer-wait-domcontentloaded`: override puppeteer wait events\* - `--puppeteer-wait-networkidle0`: override puppeteer wait events\* - `--puppeteer-wait-networkidle2`: override puppeteer wait events\* | `` | no | array |
| `debug_print` | Print output in console | `no` | no | boolean |
| `dryrun` | Dry-run | `no` | no | boolean |
| `experimental_features` | Experimental features | `` | no | array |
| `use_mocked_data` | Use mocked data instead of live APIs | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v5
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
2. **`--config <path>.yaml`**: nested `plugins:` / `config:` / `committer:` sub-maps flatten into the same `plugin_*` / `config_*` / `committer_*` namespace.
3. **CLI flags**: `--user`, `--template`, `--plugin key=value`, ... (highest priority).

The token is resolved from `inputs["token"]` (= `INPUT_TOKEN`) first, then falls back to the `GITHUB_TOKEN` env var. The pre-v3.0 `GITHUB_ACTIONS=true` dispatch marker is no longer consulted — the GitHub Actions runner still sets it, but the binary ignores it because the runner-supplied `INPUT_<UPPER>` env vars already feed the unified pipeline. Pass `--no-env` to skip the env layer entirely for local debug runs.

## Private repositories

`config_private_repository_id` sets how every output identifies a private repository: the JSON, SVG, PNG and the other formats, and the logs. It hides who a private repository is, not what it holds: its statistics (stars, languages, commits, traffic, ...) are shown in every mode.

- `github_id` (default): each private repository is shown as `(private <id>)`, its GitHub ID, without its owner's login and avatar, its name, description or fields that leak the org name or repository name; notable shows the repository as an entry of its own instead of under its owner. Its name is replaced where repository data is fetched, so no plugin sees it, and API calls about it use its ID. When GitHub gives no ID for a repository, a warning is logged and it is shown as `(private #<random>)`, as `random` shows it; API calls that need its ID are skipped. Inputs that name repositories, such as skip and featured lists, still match a private repository by its name. If the repository template cannot look up its repository, it is not yet known whether that repository is private, so the error does not name it; set this input to `slug` to see the full error.
- `random`: as `github_id`, but each private repository is shown as `(private #<random>)`, a random nine-digit tracking number, at least 100000000, so it is far above the sizes, coordinates and counts in an output, that is the same throughout one run and changes between runs; the `#` marks an ID that means nothing outside the run. Its GitHub ID is kept out of every output: API paths such as `/repositories/<id>/commits` in error messages and logs show the random ID instead. The ID found anywhere else in an output, other than inside an inlined image, is replaced too, by the tracking number alone where it is a JSON number, and an info message is logged: that is a bug worth reporting. As every number equal to a private repository's GitHub ID is replaced, redaction can also put the tracking number in unexpected places: a number that only happens to equal the ID, such as a size, coordinate or count in the image or the JSON, is replaced too. This is most likely for a repository with a very low GitHub ID, presumably one created early in GitHub's existence.
- `slug`: private repositories are shown by their slug (`owner/name`), as they are.

[`plugin_repositories_indepth_json_private`](repositories.md), an input of the repositories plugin that applies whether or not that plugin is enabled, sets whether the JSON output keeps the detailed entries of private repositories (`languages` indepth and recent, `traffic`, `notable`, `repositories`, `activity`, `stars`, `starlists`). When `no` (default), they are left out in every mode, `slug` included, and a top-level JSON error about a private repository is reported as `<plugin>: failed for a private repository`, without its name, alias or the commits it names. This makes such failures harder to debug: turn it on while debugging. The images are not affected.

Totals always count private repositories.

These inputs only have an effect when private repositories reach the plugins:

- the token must be a classic token with the `repo` scope. The default `GITHUB_TOKEN` of a workflow cannot read other private repositories;
- `repositories_skip_private` must be `no` (default). With `yes`, private repositories are dropped before any plugin sees them. The repository template does not apply `repositories_skip_private`: it always shows the repository it is given, so a private one is shown under `config_private_repository_id`.

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/core/metadata.yml`](../../assets/plugins/core/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
