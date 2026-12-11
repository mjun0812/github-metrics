<!-- AUTOGEN_START: title-and-description -->
# Plugin: languages

This plugin can display which languages you use across all repositories you contributed to.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![languages sample](../examples/plugin-languages.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `make docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_languages"></a>`plugin_languages` | Enable languages plugin | `no` | no | boolean |
| <a id="plugin_languages_ignored"></a>`plugin_languages_ignored` | Ignored languages | `` | no | array |
| <a id="plugin_languages_skipped"></a>`plugin_languages_skipped` | Skipped repositories (inherits [`repositories_skipped`](core.md#repositories_skipped)) | `` | no | array |
| <a id="plugin_languages_limit"></a>`plugin_languages_limit` | Display limit | `8` | no | number (0–8; 0: no limit) |
| <a id="plugin_languages_threshold"></a>`plugin_languages_threshold` | Display threshold (percentage) | `0%` | no | string |
| <a id="plugin_languages_other"></a>`plugin_languages_other` | Group unknown, ignored and over-limit languages into "Other" category | `no` | no | boolean |
| <a id="plugin_languages_colors"></a>`plugin_languages_colors` | Custom languages colors | `github` | no | array |
| <a id="plugin_languages_aliases"></a>`plugin_languages_aliases` | Custom languages names | `` | no | string |
| <a id="plugin_languages_sections"></a>`plugin_languages_sections` | Displayed sections | `most-used` | no | array |
| <a id="plugin_languages_details"></a>`plugin_languages_details` | Additional details | `` | no | array |
| <a id="plugin_languages_indepth"></a>`plugin_languages_indepth` | Indepth mode (**private repositories are cloned anonymously, unlike upstream, so their clone fails and they are reported as errors instead of counted**) | `no` | no | boolean |
| <a id="plugin_languages_indepth_custom"></a>`plugin_languages_indepth_custom` | Indepth mode - Custom repositories | `` | no | array |
| <a id="plugin_languages_analysis_timeout"></a>`plugin_languages_analysis_timeout` | Indepth mode - Analysis timeout | `15` | no | number (1–60) |
| <a id="plugin_languages_analysis_timeout_repositories"></a>`plugin_languages_analysis_timeout_repositories` | Indepth mode - Analysis timeout (repositories) | `7.5` | no | number (0–15; 0: no limit) |
| <a id="plugin_languages_categories"></a>`plugin_languages_categories` | Indepth mode - Displayed categories (most-used section) | `markup, programming` | no | array |
| <a id="plugin_languages_recent_categories"></a>`plugin_languages_recent_categories` | Indepth mode - Displayed categories (recently-used section) | `markup, programming` | no | array |
| <a id="plugin_languages_recent_load"></a>`plugin_languages_recent_load` | Indepth mode - Events to load (recently-used section) | `300` | no | number (100–300) |
| <a id="plugin_languages_recent_days"></a>`plugin_languages_recent_days` | Indepth mode - Events maximum age (day, recently-used section) | `14` | no | number (0–365; 0: no limit) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_languages: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_languages=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## Notes

`plugin_languages_analysis_timeout` and `plugin_languages_analysis_timeout_repositories` are in minutes, or a duration with a unit such as `90s` or `1h`. A value outside the range shown in the table is clamped to it, with a warning in the log.

`plugin_languages_analysis_timeout_repositories` is one budget for each repository, from the start of its clone; upstream starts it with the analysis, after the clone.

A `:commits` range in `plugin_languages_indepth_custom` can name a commit, a tag or any branch of the repository, such as `release..HEAD`. A parent number above 2, such as `HEAD^3`, is not supported: give that parent's commit hash instead.

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/languages/metadata.yml`](../../assets/plugins/languages/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
- Required scopes: public_access
