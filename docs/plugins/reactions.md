<!-- AUTOGEN_START: title-and-description -->
# Plugin: reactions

This plugin displays overall user reactions on recent issues, comments and discussions.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![reactions sample](../examples/plugin-reactions.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_reactions"></a>`plugin_reactions` | Enable reactions plugin | `no` | no | boolean |
| <a id="plugin_reactions_limit"></a>`plugin_reactions_limit` | Display limit (issues and pull requests comments) (**capped at 100, the most a GitHub GraphQL connection returns, so a larger value acts as 100**) | `200` | no | number (0–1000; 0: none) |
| <a id="plugin_reactions_limit_issues"></a>`plugin_reactions_limit_issues` | Display limit (issues and pull requests, first comment) (**capped at 100, the most a GitHub GraphQL connection returns, so a larger value acts as 100**) | `100` | no | number (0–1000; 0: none) |
| <a id="plugin_reactions_limit_discussions"></a>`plugin_reactions_limit_discussions` | Display limit (discussions, first comment) (**not implemented**) | `100` | no | number (0–1000; 0: none) |
| <a id="plugin_reactions_limit_discussions_comments"></a>`plugin_reactions_limit_discussions_comments` | Display limit (discussions comments) (**not implemented**) | `100` | no | number (0–1000; 0: none) |
| <a id="plugin_reactions_days"></a>`plugin_reactions_days` | Comments maximum age (**not implemented**) | `0` | no | number (≥ 0; 0: no limit) |
| <a id="plugin_reactions_display"></a>`plugin_reactions_display` | Display mode<br><br>- `absolute`: scale percentages using total reactions count<br>- `relative`: scale percentages using highest reaction count | `absolute` | no | string (values: `absolute`, `relative`) |
| <a id="plugin_reactions_details"></a>`plugin_reactions_details` | Additional details | — | no | array (values: `count`, `percentage`) |
| <a id="plugin_reactions_ignored"></a>`plugin_reactions_ignored` | Ignored users (inherits [`users_ignored`](core.md#users_ignored))<br><br>Can be used to ignore bots activity | — | no | array |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_reactions: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_reactions=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/reactions/metadata.yml`](../../assets/plugins/reactions/metadata.yml) — upstream metadata
- Supported account types: user
- Required scopes: public_access
