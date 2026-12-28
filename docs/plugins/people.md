<!-- AUTOGEN_START: title-and-description -->
# Plugin: people

This plugin can display relationships with users, such as followers, sponsors, contributors, stargazers, watchers, members, etc.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![people sample](../examples/plugin-people.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

With `template: repository`, `repo: flash-attention-prebuild-wheels`, `plugin_people_types: stargazers, watchers, contributors`:

![people-repo-types sample](../examples/plugin-people-repo-types.svg)

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_people"></a>`plugin_people` | Enable people plugin | `no` | no | boolean |
| <a id="plugin_people_limit"></a>`plugin_people_limit` | Display limit for each type<br><br>The header still shows the real total. | `24` | no | number (0–1000; 0: up to the maximum) |
| <a id="plugin_people_identicons"></a>`plugin_people_identicons` | Force identicons pictures (**not implemented**) | `no` | no | boolean |
| <a id="plugin_people_identicons_hide"></a>`plugin_people_identicons_hide` | Hide identicons pictures (**not implemented**) | `no` | no | boolean |
| <a id="plugin_people_size"></a>`plugin_people_size` | Profile picture display size | `28` | no | number (8–64) |
| <a id="plugin_people_types"></a>`plugin_people_types` | Displayed sections<br><br>User accounts support the following values:<br>- `followers`<br>- `following`/`followed`<br><br>Organization accounts support the following values:<br>- `members`<br><br>Repositories support the following values:<br>- `contributors`<br>- `stargazers`<br>- `watchers`<br><br>Specified order is honored. | `followers, following` | no | array (values: `followers`, `following`, `followed`, `members`, `contributors`, `stargazers`, `watchers`) |
| <a id="plugin_people_thanks"></a>`plugin_people_thanks` | Special thanks (**not implemented**) | — | no | array |
| <a id="plugin_people_sponsors_custom"></a>`plugin_people_sponsors_custom` | Custom sponsors (**not implemented**) | — | no | array |
| <a id="plugin_people_shuffle"></a>`plugin_people_shuffle` | Shuffle data<br><br>Can be used to create varied outputs. Only the order changes: each list holds the same people, up to [`plugin_people_limit`](people.md#plugin_people_limit). | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_people: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_people=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/people/metadata.yml`](../../assets/plugins/people/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
- Required scopes: public_access
