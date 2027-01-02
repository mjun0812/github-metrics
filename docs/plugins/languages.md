<!-- AUTOGEN_START: title-and-description -->
# Plugin: languages

This plugin can display which languages you use across all repositories you contributed to.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![languages sample](../examples/plugin-languages.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

With `plugin_languages_sections: recently-used`:

![languages-recent sample](../examples/plugin-languages-recent.svg)

With `plugin_languages_indepth: yes`:

![languages-indepth sample](../examples/plugin-languages-indepth.svg)

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_languages"></a>`plugin_languages` | Enable languages plugin | `no` | no | boolean |
| <a id="plugin_languages_ignored"></a>`plugin_languages_ignored` | Ignored languages | — | no | array |
| <a id="plugin_languages_skipped"></a>`plugin_languages_skipped` | Skipped repositories (inherits [`repositories_skipped`](core.md#repositories_skipped)) | — | no | array |
| <a id="plugin_languages_limit"></a>`plugin_languages_limit` | Display limit | `8` | no | number (0–8; 0: no limit) |
| <a id="plugin_languages_threshold"></a>`plugin_languages_threshold` | Display threshold (percentage) | `0%` | no | string |
| <a id="plugin_languages_other"></a>`plugin_languages_other` | Group unknown, ignored and over-limit languages into "Other" category<br><br>If this option is enabled, "Other" category will not be subject to [`plugin_languages_threshold`](languages.md#plugin_languages_threshold). It will be automatically hidden if empty. | `no` | no | boolean |
| <a id="plugin_languages_colors"></a>`plugin_languages_colors` | Custom languages colors | `github` | no | array |
| <a id="plugin_languages_aliases"></a>`plugin_languages_aliases` | Custom languages names | — | no | array |
| <a id="plugin_languages_sections"></a>`plugin_languages_sections` | Displayed sections | `most-used` | no | array (values: `most-used`, `recently-used`) |
| <a id="plugin_languages_details"></a>`plugin_languages_details` | Additional details<br><br>Note that `lines` in the most used languages is only available when [`plugin_languages_indepth`](languages.md#plugin_languages_indepth) is enabled | — | no | array (values: `bytes-size`, `percentage`, `lines`) |
| <a id="plugin_languages_indepth"></a>`plugin_languages_indepth` | Indepth mode (**private repositories are cloned anonymously, unlike upstream, so their clone fails and they are reported as errors instead of counted**)<br><br>⚠️ read documentation first | `no` | no | boolean |
| <a id="plugin_languages_indepth_custom"></a>`plugin_languages_indepth_custom` | Indepth mode - Custom repositories<br><br>Specify a list of additional repositories to analyze.<br><br>Below are the supported syntax formats:<br>- `owner/repo` (e.g. `lowlighter/metrics`)<br>- `owner/repo@branch` (e.g. `lowlighter/metrics@master`)<br>- `owner/repo@branch:commits` (e.g. `lowlighter/metrics@master:v3.33..v3.34`)<br>&emsp;- See [`git rev-list`](https://git-scm.com/docs/git-rev-list#_description) documentation for more information about `commits` syntax: revisions, `^revision`, `from..to` and `from...to`, separated by spaces<br>&emsp;- Commits on the boundary of the range are analyzed too, as `git rev-list --boundary` lists them<br>&emsp;- Revisions can name a commit, a tag or any branch of the repository, such as `release..HEAD`<br>&emsp;- A parent number above 2, such as `HEAD^3`, is not supported: give that parent's commit hash instead<br><br>The default branch is always analyzed: as upstream, `branch` is not checked out, so `commits` only selects commits from the default branch's history.<br><br>It is possible to specify repositories that are not hosted on [github.com](https://github.com) by passing a full url instead. In this case the repository must be accessible directly.<br><br>A repository the analysis already covers, as the account's own or one it contributed to, is analyzed once, without the entry's `commits`: add it to [`plugin_languages_skipped`](languages.md#plugin_languages_skipped) too for its entry to apply.<br><br>ℹ️ This option bypass [`plugin_languages_skipped`](languages.md#plugin_languages_skipped) | — | no | array |
| <a id="plugin_languages_analysis_timeout"></a>`plugin_languages_analysis_timeout` | Indepth mode - Analysis timeout<br><br>Minutes the analysis of all the repositories may take. When it is reached, the repositories in progress stop as they do at [`plugin_languages_analysis_timeout_repositories`](languages.md#plugin_languages_analysis_timeout_repositories). Those not started by then are left out and reported as an error. | `15` | no | number (1–60) |
| <a id="plugin_languages_analysis_timeout_repositories"></a>`plugin_languages_analysis_timeout_repositories` | Indepth mode - Analysis timeout (repositories)<br><br>Minutes each repository may take, from the start of its clone. Reached while its commits are analyzed, the commits not yet analyzed are left out and the repository is listed as partial; reached before, during the clone or the selection of the commits, the repository is left out and reported as an error. Upstream starts it with the analysis, after the clone. | `7.5` | no | number (0–15; 0: no limit) |
| <a id="plugin_languages_categories"></a>`plugin_languages_categories` | Indepth mode - Displayed categories (most-used section) | `markup, programming` | no | array (values: `data`, `markup`, `programming`, `prose`) |
| <a id="plugin_languages_recent_categories"></a>`plugin_languages_recent_categories` | Indepth mode - Displayed categories (recently-used section) | `markup, programming` | no | array (values: `data`, `markup`, `programming`, `prose`) |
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

For an organization or a repository it owns, set `commits_authoring` to a contributor's name or email address to use `plugin_languages_indepth`. With the default `.user.login`, the card shows repository language statistics and omits line counts from the most-used section.

`plugin_languages_analysis_timeout` and `plugin_languages_analysis_timeout_repositories` are in minutes, or a duration with a unit such as `90s` or `1h`. A value outside the range shown in the table is clamped to it, with a warning in the log.

`plugin_languages_analysis_timeout_repositories` is one budget for each repository, from the start of its clone; upstream starts it with the analysis, after the clone.

A `:commits` range in `plugin_languages_indepth_custom` can name a commit, a tag or any branch of the repository, such as `release..HEAD`. A parent number above 2, such as `HEAD^3`, is not supported: give that parent's commit hash instead.

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/languages/metadata.yml`](../../assets/plugins/languages/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
- Required scopes: public_access
