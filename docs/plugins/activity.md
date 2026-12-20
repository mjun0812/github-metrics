<!-- AUTOGEN_START: title-and-description -->
# Plugin: activity

This plugin displays recent activity on GitHub.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![activity sample](../examples/plugin-activity.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_activity"></a>`plugin_activity` | Enable activity plugin | `no` | no | boolean |
| <a id="plugin_activity_limit"></a>`plugin_activity_limit` | Display limit | `5` | no | number (1–300) |
| <a id="plugin_activity_load"></a>`plugin_activity_load` | Events to load | `300` | no | number (100–300) |
| <a id="plugin_activity_days"></a>`plugin_activity_days` | Events maximum age | `14` | no | number (0–365; 0: no limit) |
| <a id="plugin_activity_visibility"></a>`plugin_activity_visibility` | Events visibility<br><br>Can be used to toggle private activity visibility when using a token with `repo` scope<br>- `all`: public and private events<br>- `public`: public events only<br>- `private`: private events only<br><br>Only applies with [`repositories_private: show`](core.md#repositories_private); otherwise private events are always dropped | `all` | no | string (values: `public`, `private`, `all`) |
| <a id="plugin_activity_timestamps"></a>`plugin_activity_timestamps` | Events timestamps (**not implemented**) | `no` | no | boolean |
| <a id="plugin_activity_skipped"></a>`plugin_activity_skipped` | Skipped repositories (inherits [`repositories_skipped`](core.md#repositories_skipped)) | — | no | array |
| <a id="plugin_activity_ignored"></a>`plugin_activity_ignored` | Ignored users (inherits [`users_ignored`](core.md#users_ignored))<br><br>Drops commit comments by an ignored user, issue and issue comment events on an issue an ignored user opened, pull request, review and review comment events on a pull request an ignored user opened, member events adding an ignored user, and pushes whose commits all have an ignored email. Other events are kept. | — | no | array |
| <a id="plugin_activity_filter"></a>`plugin_activity_filter` | Events types<br><br>These are fetched from [GitHub events API](https://docs.github.com/en/free-pro-team@latest/developers/webhooks-and-events/github-event-types) and the following types are currently supported:<br>- `push`: Push of commits<br>- `issue`: Opening/Reopening/Closing of issues<br>- `pr`: Opening/Closing of pull requests<br>- `ref/create`: Creation of git tags or git branches<br>- `ref/delete`: Deletion of git tags or git branches<br>- `release`: Publication of new releases<br>- `review`: Review of pull requests<br>- `comment`: Comments on commits, issues and pull requests<br>- `wiki`: Changes of wiki pages<br>- `fork`: Forking of repositories<br>- `star`: Starring of repositories<br>- `public`: Repositories made public<br>- `member`: Addition of new collaborator in repository<br>- `other`: Any other event type | `all` | no | array (values: `all`, `comment`, `ref/create`, `ref/delete`, `release`, `push`, `issue`, `pr`, `review`, `wiki`, `fork`, `star`, `member`, `public`, `other`) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_activity: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_activity=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/activity/metadata.yml`](../../assets/plugins/activity/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
- Required scopes: public_access
