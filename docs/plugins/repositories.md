<!-- AUTOGEN_START: title-and-description -->
# Plugin: repositories

This plugin displays a list of chosen featured repositories.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![repositories sample](../examples/plugin-repositories.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

With `plugin_repositories_pinned: 6`:

![repositories-pinned sample](../examples/plugin-repositories-pinned.svg)

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_repositories"></a>`plugin_repositories` | Enable repositories plugin | `no` | no | boolean |
| <a id="plugin_repositories_featured"></a>`plugin_repositories_featured` | Featured repositories<br><br>Current [`user`](core.md#user) will be used when no owner is specified | — | no | array |
| <a id="plugin_repositories_pinned"></a>`plugin_repositories_pinned` | Pinned repositories | `0` | no | number (0–6; 0: none) |
| <a id="plugin_repositories_starred"></a>`plugin_repositories_starred` | Featured most starred repositories | `0` | no | number (0–100; 0: none) |
| <a id="plugin_repositories_random"></a>`plugin_repositories_random` | Featured random repositories | `0` | no | number (0–100; 0: none) |
| <a id="plugin_repositories_order"></a>`plugin_repositories_order` | Featured repositories display order | `featured, pinned, starred, random` | no | array (values: `featured`, `pinned`, `starred`, `random`) |
| <a id="plugin_repositories_forks"></a>`plugin_repositories_forks` | Include repositories forks | `no` | no | boolean |
| <a id="plugin_repositories_batch"></a>`plugin_repositories_batch` | Maximum number of featured repositories, not counting those listed in [`plugin_repositories_featured`](repositories.md#plugin_repositories_featured), which are not limited by this input | `6` | no | number (≥ 0; 0: no limit) |
| <a id="plugin_repositories_skipped"></a>`plugin_repositories_skipped` | Skipped repositories (inherits [`repositories_skipped`](core.md#repositories_skipped))<br><br>Applies to the featured and random repositories, not to the live pinned and starred fetches. | — | no | array |
| <a id="plugin_repositories_affiliations"></a>`plugin_repositories_affiliations` | Repositories affiliations (**not implemented**) | `owner` | no | array (values: `owner`, `collaborator`, `organization_member`) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_repositories: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_repositories=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/repositories/metadata.yml`](../../assets/plugins/repositories/metadata.yml) — upstream metadata
- Supported account types: user, organization
- Required scopes: public_access
