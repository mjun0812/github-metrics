<!-- AUTOGEN_START: title-and-description -->
# Plugin: sponsors

This plugin displays sponsors and introduction text from [GitHub sponsors](https://github.com/sponsors/).
<!-- AUTOGEN_END: title-and-description -->

## Sample

![sponsors sample](../examples/plugin-sponsors.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `make docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_sponsors"></a>`plugin_sponsors` | Enable sponsors plugin | `no` | no | boolean |
| <a id="plugin_sponsors_sections"></a>`plugin_sponsors_sections` | Displayed sections | `goal, list, about` | no | array |
| <a id="plugin_sponsors_past"></a>`plugin_sponsors_past` | Past sponsorships | `no` | no | boolean |
| <a id="plugin_sponsors_size"></a>`plugin_sponsors_size` | Profile picture display size | `24` | no | number (8–64) |
| <a id="plugin_sponsors_title"></a>`plugin_sponsors_title` | Title caption | `Sponsor Me!` | no | string |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_sponsors: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_sponsors=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## Requirements

Reads the GitHub Sponsors listing of the account (incoming sponsorships). The card (section heading, goal and `About Me` sections) is rendered even when the account has no active sponsors. The plugin does not check OAuth scopes at runtime, and it is Skipped in repository mode.

## Notes

- The `about` section uses GitHub Sponsors `fullDescription` when available and renders it under an `About Me` heading.

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/sponsors/metadata.yml`](../../assets/plugins/sponsors/metadata.yml) — upstream metadata
- Supported account types: user
- Required scopes: public_access
