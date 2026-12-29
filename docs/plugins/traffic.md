<!-- AUTOGEN_START: title-and-description -->
# Plugin: traffic

This plugin displays the number of page views across affiliated repositories.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![traffic sample](../examples/plugin-traffic.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_traffic"></a>`plugin_traffic` | Enable traffic plugin | `no` | no | boolean |
| <a id="plugin_traffic_skipped"></a>`plugin_traffic_skipped` | Skipped repositories (inherits [`repositories_skipped`](core.md#repositories_skipped)) | — | no | array |
| <a id="plugin_traffic_hide_empty"></a>`plugin_traffic_hide_empty` | Hide repositories with zero views from the per-repo breakdown | `yes` | no | boolean |
| <a id="plugin_traffic_display_limit"></a>`plugin_traffic_display_limit` | Display limit<br><br>The most repositories the per-repo breakdown lists, most viewed first. `0` removes the limit. Repositories past the limit are not listed, but still count toward the total. | `6` | no | number (≥ 0; 0: no limit) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_traffic: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_traffic=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## Notes

- **Display location**: With `plugin_traffic=yes`, the classic template renders a standalone `Traffic` section (`plugin.traffic` partial) containing the aggregate pill (`N view[s] (M unique)`) followed by one row per repository (`owner/name: N views (M unique)`, sorted by view count descending, then name ascending). In addition, the total view count (`TotalViews`) is shown at the bottom of the right column of `plugin_base.RepositoriesPartial` as `<N> view[s] in last two weeks` when `chrome_repositories=yes` and the total is greater than zero (v2.0.2 / #638). A Skipped result (plugin disabled, missing `repo` scope, etc.) renders neither.
- **Per-repo breakdown**: The `Result.Views` map holds every repository whose request succeeded, and it is also available in the JSON output. The SVG per-repo rows come from the standalone `Traffic` section.
- **Hiding zero-view repositories**: `plugin_traffic_hide_empty` defaults to `yes` (true). It is applied at render time: repositories where `v.Count == 0` are dropped from the SVG per-repo rows, while `Result.Views` (JSON output) and the aggregate total are unaffected. With `no`, zero-view rows are kept.
- **Limiting the rows**: `plugin_traffic_display_limit` defaults to `6`. It is applied at render time, after `plugin_traffic_hide_empty` and the sort, so the SVG keeps the most viewed repositories. `Result.Views` (JSON output) and the aggregate total are unaffected. With `0`, every repository left after `plugin_traffic_hide_empty` is listed.
- **Requires repository admin permission**: GitHub's traffic endpoint (`/repos/{owner}/{repo}/traffic/views`) is only accessible to repository administrators. A non-admin token will receive a 403. Running with `--template=repository --repo owner/name` is recommended.
- **Token scope requirement**: The `repo` scope is required. Without it, the plugin is Skipped (`Result.Skipped = true`, `SkippedReason = "missing repo scope"`) and the views line is not rendered either.
- **Handling of 403s**: If an individual repository returns a 403 (e.g., insufficient collaborator permission), only that repository is dropped and aggregation continues.

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/traffic/metadata.yml`](../../assets/plugins/traffic/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
- Required scopes: repo
