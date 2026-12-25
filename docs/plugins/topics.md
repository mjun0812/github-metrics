<!-- AUTOGEN_START: title-and-description -->
# Plugin: topics

This plugin displays [starred topics](https://github.com/stars?filter=topics).
<!-- AUTOGEN_END: title-and-description -->

## Sample

![topics sample](../examples/plugin-topics.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_topics"></a>`plugin_topics` | Enable topics plugin | `no` | no | boolean |
| <a id="plugin_topics_mode"></a>`plugin_topics_mode` | Display mode<br><br>- `labels`: display labels<br>- `icons`: display icons *(topics without icons will not be displayed)*<br>- `starred`: alias for `labels`<br>- `mastered`: alias for `icons` | `starred` | no | string (values: `labels`, `icons`, `starred`, `mastered`) |
| <a id="plugin_topics_sort"></a>`plugin_topics_sort` | Sorting method (**random sorts by stars, as this project does not shuffle topics**)<br><br>- `stars`: sort by most stars<br>- `activity`: sort by recent activity<br>- `starred`: sort by starred date<br>- `random`: sort by most stars, as `stars` does | `stars` | no | string (values: `stars`, `activity`, `starred`, `random`) |
| <a id="plugin_topics_limit"></a>`plugin_topics_limit` | Display limit | `15` | no | number (0–20; 0: no limit) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_topics: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_topics=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## Notes

A user without starred topics gets a plugin error, not an empty section.

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/topics/metadata.yml`](../../assets/plugins/topics/metadata.yml) — upstream metadata
- Supported account types: user
