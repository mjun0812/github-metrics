<!-- AUTOGEN_START: title-and-description -->
# Plugin: activity

This plugin displays recent activity on GitHub.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![activity sample](../examples/plugin-activity.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `make docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_activity"></a>`plugin_activity` | Enable activity plugin | `no` | no | boolean |
| <a id="plugin_activity_limit"></a>`plugin_activity_limit` | Display limit | `5` | no | number (1–300) |
| <a id="plugin_activity_load"></a>`plugin_activity_load` | Events to load | `300` | no | number (100–300) |
| <a id="plugin_activity_days"></a>`plugin_activity_days` | Events maximum age | `14` | no | number (0–365; 0: no limit) |
| <a id="plugin_activity_visibility"></a>`plugin_activity_visibility` | Events visibility | `all` | no | string |
| <a id="plugin_activity_timestamps"></a>`plugin_activity_timestamps` | Events timestamps (**not implemented**) | `no` | no | boolean |
| <a id="plugin_activity_skipped"></a>`plugin_activity_skipped` | Skipped repositories (inherits [`repositories_skipped`](core.md#repositories_skipped)) | `` | no | array |
| <a id="plugin_activity_ignored"></a>`plugin_activity_ignored` | Ignored users (inherits [`users_ignored`](core.md#users_ignored)) | `` | no | array |
| <a id="plugin_activity_filter"></a>`plugin_activity_filter` | Events types | `all` | no | array |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_activity: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_activity=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/activity/metadata.yml`](../../assets/plugins/activity/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
- Required scopes: public_access
