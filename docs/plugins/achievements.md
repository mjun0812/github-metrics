<!-- AUTOGEN_START: title-and-description -->
# Plugin: achievements

This plugin displays several highlights about what an account has achieved on GitHub.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![achievements sample](../examples/plugin-achievements.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

With `plugin_achievements_display: compact`:

![achievements-compact sample](../examples/plugin-achievements-compact.svg)

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_achievements"></a>`plugin_achievements` | Enable achievements plugin | `no` | no | boolean |
| <a id="plugin_achievements_threshold"></a>`plugin_achievements_threshold` | Rank threshold filter<br><br>Use `X` to display achievements not yet unlocked | `C` | no | string (values: `S`, `A`, `B`, `C`, `X`) |
| <a id="plugin_achievements_secrets"></a>`plugin_achievements_secrets` | Secrets achievements (**not implemented**) | `yes` | no | boolean |
| <a id="plugin_achievements_display"></a>`plugin_achievements_display` | Display style<br><br>- `detailed`: display icon, name, description and ranking<br>- `compact`: display icon, name and value | `detailed` | no | string (values: `detailed`, `compact`) |
| <a id="plugin_achievements_limit"></a>`plugin_achievements_limit` | Display limit | `0` | no | number (≥ 0; 0: no limit) |
| <a id="plugin_achievements_ignored"></a>`plugin_achievements_ignored` | Ignored achievements<br><br>Use achievements names without their rank adjective (i.e. without "great", "super" or "master") | — | no | array |
| <a id="plugin_achievements_only"></a>`plugin_achievements_only` | Showcased achievements<br><br>Use achievements names without their rank adjective (i.e. without "great", "super" or "master")<br><br>This option is equivalent to [`plugin_achievements_ignored`](achievements.md#plugin_achievements_ignored) with all existing achievements except the ones listed in this option | — | no | array |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_achievements: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_achievements=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## Notes

### Defender

Defender counts the [security advisories](https://github.com/advisories) that credit the user, as the "security advisory credits" highlight of the GitHub profile does. The JSON and YAML outputs list them under `plugins.achievements.securityAdvisories`, with the CVE ID of each that has one. Ranks: C from 1, B from 5, A from 10, S from 20. It is read from github.com, as the API has no such search; ignore `defender` to skip the request.

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/achievements/metadata.yml`](../../assets/plugins/achievements/metadata.yml) — upstream metadata
- Supported account types: user, organization
- Required scopes: public_access
