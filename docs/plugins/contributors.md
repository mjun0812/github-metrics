<!-- AUTOGEN_START: title-and-description -->
# Plugin: contributors

This plugin display repositories contributors from a commit range along with additional stats.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![contributors sample](../examples/plugin-contributors-repo-contributions.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_contributors"></a>`plugin_contributors` | Enable contributors plugin | `no` | no | boolean |
| <a id="plugin_contributors_base"></a>`plugin_contributors_base` | Base reference<br><br>Can be a commit, tag, branch, etc. | — | no | string |
| <a id="plugin_contributors_head"></a>`plugin_contributors_head` | Head reference<br><br>Can be a commit, tag, branch, etc. | `master` | no | string |
| <a id="plugin_contributors_ignored"></a>`plugin_contributors_ignored` | Ignored users (inherits [`users_ignored`](core.md#users_ignored))<br><br>Can be used to ignore bots activity | — | no | array |
| <a id="plugin_contributors_contributions"></a>`plugin_contributors_contributions` | Contributions count | `no` | no | boolean |
| <a id="plugin_contributors_sections"></a>`plugin_contributors_sections` | Displayed sections<br><br>- `contributors`: all contributors<br>- `categories`: contributors sorted by contributions categories (must be configured with [`plugin_contributors_categories`](contributors.md#plugin_contributors_categories)) | `contributors` | no | array (values: `contributors`, `categories`) |
| <a id="plugin_contributors_categories"></a>`plugin_contributors_categories` | Contribution categories<br><br>This option requires [`plugin_contributors_sections`](contributors.md#plugin_contributors_sections) to have `categories` in it to be effective. Pass a JSON object mapping category with file globs | `{ "📚 Documentation": ["README.md", "docs/**"], "💻 Code": ["source/**", "src/**"], "#️⃣ Others": ["*"] }` | no | json |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_contributors: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_contributors=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/contributors/metadata.yml`](../../assets/plugins/contributors/metadata.yml) — upstream metadata
- Supported account types: repository
- Required scopes: public_access
