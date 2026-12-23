<!-- AUTOGEN_START: title-and-description -->
# Plugin: releases

This plugin displays how many times the assets attached to the releases of the account's repositories have been downloaded.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![releases sample](../examples/plugin-releases.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_releases"></a>`plugin_releases` | Enable releases plugin<br><br>Every repository's releases are read, one request per 100 releases. Draft releases are left out, and so are the source code archives GitHub adds to each release, which it does not count. | `no` | no | boolean |
| <a id="plugin_releases_sections"></a>`plugin_releases_sections` | Displayed sections<br><br>The totals are always shown.<br>- `charts`: the last 12 months, by the month each release was published in: the downloads of the releases published up to that month, and of those published in it. GitHub keeps no history of downloads, so the charts cannot show when a download happened.<br>- `repositories`: one row per repository with downloads, most downloaded first | `charts, repositories` | no | array (values: `charts`, `repositories`) |
| <a id="plugin_releases_display_limit"></a>`plugin_releases_display_limit` | Display limit<br><br>The most rows the repositories section shows, most downloaded first. Repositories past the limit are not listed, but still count toward the totals and the charts. | `6` | no | number (1–30) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_releases: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_releases=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/releases/metadata.yml`](../../assets/plugins/releases/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
- Required scopes: public_access
