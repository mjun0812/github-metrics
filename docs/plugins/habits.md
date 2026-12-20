<!-- AUTOGEN_START: title-and-description -->
# Plugin: habits

This plugin displays coding habits based on recent activity, such as active hours and languages recently used.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![habits sample](../examples/plugin-habits.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_habits"></a>`plugin_habits` | Enable habits plugin | `no` | no | boolean |
| <a id="plugin_habits_from"></a>`plugin_habits_from` | Events to use<br><br>A higher number will increase stats accuracy | `200` | no | number (1–300) |
| <a id="plugin_habits_skipped"></a>`plugin_habits_skipped` | Skipped repositories (inherits [`repositories_skipped`](core.md#repositories_skipped)) | — | no | array |
| <a id="plugin_habits_days"></a>`plugin_habits_days` | Event maximum age | `14` | no | number (1–30) |
| <a id="plugin_habits_facts"></a>`plugin_habits_facts` | Mildly interesting facts<br><br>It includes indentation type, average number of characters per line of code, and most active time and day | `yes` | no | boolean |
| <a id="plugin_habits_charts"></a>`plugin_habits_charts` | Charts<br><br>It includes commit activity per hour of day and commit activity per day of week, and recent language activity | `no` | no | boolean |
| <a id="plugin_habits_charts_type"></a>`plugin_habits_charts_type` | Charts display type (**not implemented**) | `classic` | no | string (values: `classic`, `graph`, `chartist`) |
| <a id="plugin_habits_trim"></a>`plugin_habits_trim` | Trim unused hours on charts | `no` | no | boolean |
| <a id="plugin_habits_languages_limit"></a>`plugin_habits_languages_limit` | Display limit (languages) | `8` | no | number (0–8; 0: no limit) |
| <a id="plugin_habits_languages_threshold"></a>`plugin_habits_languages_threshold` | Display threshold (percentage) | `0%` | no | string |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_habits: yes
    plugin_habits_charts: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_habits=yes \
  --plugin plugin_habits_charts=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/habits/metadata.yml`](../../assets/plugins/habits/metadata.yml) — upstream metadata
- Supported account types: user, organization
- Required scopes: public_access
