<!-- AUTOGEN_START: title-and-description -->
# Plugin: effort

This plugin estimates how much work it would take to write the account's repositories from scratch: the effort in person-months, how long it would take, how many developers it would need and what it would cost. The estimates come from each repository's lines of code, counted with scc, and the COCOMO II, SEER-SEM and basic COCOMO 81 software cost models.
<!-- AUTOGEN_END: title-and-description -->

## Sample

No sample has been rendered yet: the regen-doc-samples workflow adds it.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_effort"></a>`plugin_effort` | Enable effort plugin (**private repositories are cloned anonymously, so their clone fails and they are left out of the estimates and reported as errors**) | `no` | no | boolean |
| <a id="plugin_effort_models"></a>`plugin_effort_models` | Estimation models | `cocomo, seer, basic` | no | array |
| <a id="plugin_effort_skipped"></a>`plugin_effort_skipped` | Skipped repositories (inherits [`repositories_skipped`](core.md#repositories_skipped)) | `` | no | array |
| <a id="plugin_effort_contributed_repositories"></a>`plugin_effort_contributed_repositories` | Include contributed repositories | `no` | no | boolean |
| <a id="plugin_effort_counted_code"></a>`plugin_effort_counted_code` | Counted code | `logic, markup, build` | no | array |
| <a id="plugin_effort_sections"></a>`plugin_effort_sections` | Displayed sections | `totals, owners, repositories` | no | array |
| <a id="plugin_effort_display_limit"></a>`plugin_effort_display_limit` | Display limit | `6` | no | number (1–30) |
| <a id="plugin_effort_annual_salary"></a>`plugin_effort_annual_salary` | Annual salary | `56286` | no | number (0–1e+07) |
| <a id="plugin_effort_salary_overhead"></a>`plugin_effort_salary_overhead` | Salary overhead | `2.4` | no | number (1–10) |
| <a id="plugin_effort_currency_symbol"></a>`plugin_effort_currency_symbol` | Currency symbol | `$` | no | string |
| <a id="plugin_effort_cocomo_scale_factors"></a>`plugin_effort_cocomo_scale_factors` | COCOMO II scale factors | `` | no | string |
| <a id="plugin_effort_cocomo_effort_adjustment"></a>`plugin_effort_cocomo_effort_adjustment` | COCOMO II effort adjustment | `1` | no | number (0.01–100) |
| <a id="plugin_effort_seer_technology_constant"></a>`plugin_effort_seer_technology_constant` | SEER-SEM technology constant | `10000` | no | number (100–50000) |
| <a id="plugin_effort_seer_staffing_complexity"></a>`plugin_effort_seer_staffing_complexity` | SEER-SEM staffing complexity | `15` | no | number (4–28) |
| <a id="plugin_effort_basic_project_type"></a>`plugin_effort_basic_project_type` | Basic COCOMO 81 project type | `organic` | no | string |
| <a id="plugin_effort_analysis_timeout"></a>`plugin_effort_analysis_timeout` | Analysis timeout | `15` | no | number (1–60) |
| <a id="plugin_effort_analysis_timeout_repositories"></a>`plugin_effort_analysis_timeout_repositories` | Analysis timeout per repository | `5` | no | number (0–15; 0: no limit) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_effort: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_effort=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/effort/metadata.yml`](../../assets/plugins/effort/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
- Required scopes: public_access
