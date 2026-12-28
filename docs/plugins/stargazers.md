<!-- AUTOGEN_START: title-and-description -->
# Plugin: stargazers

This plugin displays stargazers evolution across affiliated repositories.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![stargazers sample](../examples/plugin-stargazers.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

With `plugin_stargazers_charts_type: graph`:

![stargazers-graph sample](../examples/plugin-stargazers-graph.svg)

With `plugin_stargazers_worldmap: yes`:

![stargazers-worldmap sample](../examples/plugin-stargazers-worldmap.svg)

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_stargazers"></a>`plugin_stargazers` | Enable stargazers plugin | `no` | no | boolean |
| <a id="plugin_stargazers_days"></a>`plugin_stargazers_days` | Time range | `14` | no | number (0–3650; 0: since account creation, up to the maximum) |
| <a id="plugin_stargazers_charts"></a>`plugin_stargazers_charts` | Charts (**not implemented**) | `yes` | no | boolean |
| <a id="plugin_stargazers_charts_type"></a>`plugin_stargazers_charts_type` | Charts display type<br><br>- `classic`: `<div>` based charts, simple and lightweight<br>- `graph`: `<svg>` based charts, smooth<br><br>⚠️ `chartist` option has been deprecated and is now equivalent to `graph` | `classic` | no | string (values: `classic`, `graph`, `chartist`) |
| <a id="plugin_stargazers_worldmap"></a>`plugin_stargazers_worldmap` | Stargazers worldmap | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_stargazers: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_stargazers=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/stargazers/metadata.yml`](../../assets/plugins/stargazers/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
- Required scopes: public_access
