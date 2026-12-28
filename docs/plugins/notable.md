<!-- AUTOGEN_START: title-and-description -->
# Plugin: notable

This plugin displays badges for notable contributions on repositories.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![notable sample](../examples/plugin-notable.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

With `plugin_notable_indepth: yes`, `plugin_notable_repositories: yes`:

![notable-indepth sample](../examples/plugin-notable-indepth.svg)

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_notable"></a>`plugin_notable` | Enable notable plugin | `no` | no | boolean |
| <a id="plugin_notable_filter"></a>`plugin_notable_filter` | Query filter<br><br>Based on [GitHub search syntax](https://docs.github.com/en/search-github/getting-started-with-searching-on-github/understanding-the-search-syntax). Supported fields are `name`, `user`, `stars`, `forks` and `watchers`. Any other field, including upstream's indepth fields `commits`, `commits.user`, `commits.user%` and `maintainer`, matches every repository. | — | no | string |
| <a id="plugin_notable_skipped"></a>`plugin_notable_skipped` | Skipped repositories (inherits [`repositories_skipped`](core.md#repositories_skipped)) | — | no | array |
| <a id="plugin_notable_from"></a>`plugin_notable_from` | Repository owner account type filter<br><br>- `all`: no filtering<br>- `organization`: only organization accounts repositories<br>- `user`: only user accounts repositories | `organization` | no | string (values: `all`, `organization`, `user`) |
| <a id="plugin_notable_repositories"></a>`plugin_notable_repositories` | Repository name<br><br>Repositories hosted by user account will always have their full handle displayed | `no` | no | boolean |
| <a id="plugin_notable_indepth"></a>`plugin_notable_indepth` | Indepth mode | `no` | no | boolean |
| <a id="plugin_notable_limit"></a>`plugin_notable_limit` | Maximum number of contributions (**upstream shows every contribution, while this project shows 5 unless set; 0 shows up to the maximum**) | `5` | no | number (0–1000; 0: up to the maximum) |
| <a id="plugin_notable_types"></a>`plugin_notable_types` | Contribution types filter<br><br>Use a combination of below values to include repositories where:<br>- `commit`: a commit on default branch was made<br>- `pull_request`: a pull request was opened<br>- `issue`: an issue was opened | `commit` | no | array (values: `commit`, `pull_request`, `issue`) |
| <a id="plugin_notable_self"></a>`plugin_notable_self` | Include own repositories | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_notable: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_notable=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/notable/metadata.yml`](../../assets/plugins/notable/metadata.yml) — upstream metadata
- Supported account types: user
- Required scopes: public_access
