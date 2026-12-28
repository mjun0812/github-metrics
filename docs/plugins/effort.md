<!-- AUTOGEN_START: title-and-description -->
# Plugin: effort

This plugin estimates how much work it would take to write the account's repositories from scratch: the effort in person-months, how long it would take, how many developers it would need and what it would cost. The estimates come from each repository's lines of code, counted with scc, and the COCOMO II, SEER-SEM and basic COCOMO 81 software cost models.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![effort sample](../examples/plugin-effort.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_effort"></a>`plugin_effort` | Enable effort plugin (**private repositories are cloned anonymously, so their clone fails and they are left out of the estimates and reported as errors**)<br><br>Every repository is cloned to count its lines (latest commit only, no history), so an account with many repositories takes a while. | `no` | no | boolean |
| <a id="plugin_effort_models"></a>`plugin_effort_models` | Estimation models<br><br>Each model gets a row in the totals and a column in the owner and repository tables.<br>- `cocomo`: COCOMO II, the most widely used model<br>- `seer`: SEER-SEM, from its published core formulas<br>- `basic`: basic COCOMO 81, the older and simpler model that Open Hub uses; its estimates come out lower than COCOMO II's | `cocomo, seer, basic` | no | array (values: `cocomo`, `seer`, `basic`) |
| <a id="plugin_effort_skipped"></a>`plugin_effort_skipped` | Skipped repositories (inherits [`repositories_skipped`](core.md#repositories_skipped))<br><br>Repositories left out of the estimates. | — | no | array |
| <a id="plugin_effort_contributed_repositories"></a>`plugin_effort_contributed_repositories` | Include contributed repositories<br><br>Users only. Also count the repositories of other users and organizations that the user has committed to. Each of them is shown under its owner in the owners table. | `no` | no | boolean |
| <a id="plugin_effort_counted_code"></a>`plugin_effort_counted_code` | Counted code<br><br>Which kinds of code count toward the lines the estimates are based on:<br>- `logic`: programming languages, such as Go, Python and Shell<br>- `markup`: markup languages, such as HTML, CSS, SCSS and Vue<br>- `build`: build scripts, such as Makefile, CMake, Meson, Bazel, Gradle, Maven POM, Ant, Dockerfile and autoconf<br><br>Data and prose files (JSON, YAML, Markdown, ...) are never counted, nor are vendored, generated and documentation files. | `logic, markup, build` | no | array (values: `logic`, `markup`, `build`) |
| <a id="plugin_effort_sections"></a>`plugin_effort_sections` | Displayed sections<br><br>- `totals`: one row per model, for all the repositories together<br>- `owners`: one row per owner (user or organization), for its repositories together; shown only when the repositories have more than one owner<br>- `repositories`: one row per repository, largest first | `totals, owners, repositories` | no | array (values: `totals`, `owners`, `repositories`) |
| <a id="plugin_effort_display_limit"></a>`plugin_effort_display_limit` | Display limit<br><br>The most rows the owners and repositories sections show, largest first. Owners past the limit are combined into one row. Repositories past it are not listed, but still count toward the totals. | `6` | no | number (1–30) |
| <a id="plugin_effort_annual_salary"></a>`plugin_effort_annual_salary` | Annual salary<br><br>What one developer is paid in a year, used to turn effort into cost. The default is scc's. `0` hides the costs. | `56286` | no | number (0–1e+07; 0: none) |
| <a id="plugin_effort_salary_overhead"></a>`plugin_effort_salary_overhead` | Salary overhead<br><br>What employing a developer costs, as a multiple of their salary: benefits, equipment, office space, management and so on. The default is scc's. | `2.4` | no | number (1–10) |
| <a id="plugin_effort_currency_symbol"></a>`plugin_effort_currency_symbol` | Currency symbol<br><br>Shown before each cost. Costs are not converted, so set the salary in the same currency. | `$` | no | string |
| <a id="plugin_effort_cocomo_scale_factors"></a>`plugin_effort_cocomo_scale_factors` | COCOMO II scale factors<br><br>Ratings of the project that make effort grow faster or slower as the code gets bigger, as comma-separated `factor=rating` pairs. A factor not listed is rated `nominal`.<br><br>Factors:<br>- `prec`: how familiar the team is with this kind of project<br>- `flex`: how free the team is from fixed requirements and processes<br>- `resl`: how much of the design and its risks are worked out early<br>- `team`: how well everyone involved works together<br>- `pmat`: how mature the development process is<br><br>Ratings, from most effort to least: `very_low`, `low`, `nominal`, `high`, `very_high` and `extra_high`. | — | no | string |
| <a id="plugin_effort_cocomo_effort_adjustment"></a>`plugin_effort_cocomo_effort_adjustment` | COCOMO II effort adjustment<br><br>Multiplies COCOMO II's effort. COCOMO II rates 17 more aspects of a project, such as product complexity, required reliability, team capability and tools, and this is their combined effect. Below `1` for an easier project or a stronger team, above `1` for a harder project or a weaker team. | `1` | no | number (0.01–100) |
| <a id="plugin_effort_seer_technology_constant"></a>`plugin_effort_seer_technology_constant` | SEER-SEM technology constant<br><br>How productive the team and its tools are: higher gives less effort and a shorter schedule. SEER-SEM itself works this out from ratings in its proprietary data, so tune it against projects whose real effort you know. At the default, SEER-SEM and COCOMO II give about the same effort for 10,000 lines. | `10000` | no | number (100–50000) |
| <a id="plugin_effort_seer_staffing_complexity"></a>`plugin_effort_seer_staffing_complexity` | SEER-SEM staffing complexity<br><br>How quickly developers can be added to the project, from `4` (slowly) to `28` (quickly). Higher gives a shorter schedule but more effort. | `15` | no | number (4–28) |
| <a id="plugin_effort_basic_project_type"></a>`plugin_effort_basic_project_type` | Basic COCOMO 81 project type<br><br>How demanding the project is, which sets the basic model's constants:<br>- `organic`: a small team on familiar work with flexible requirements, as Open Hub assumes<br>- `semi-detached`: a mixed team, some requirements fixed<br>- `embedded`: tight hardware, software or operational constraints | `organic` | no | string (values: `organic`, `semi-detached`, `embedded`) |
| <a id="plugin_effort_analysis_timeout"></a>`plugin_effort_analysis_timeout` | Analysis timeout<br><br>Minutes allowed for cloning and counting all the repositories. When time runs out, the repositories in progress stop as they do at [`plugin_effort_analysis_timeout_repositories`](effort.md#plugin_effort_analysis_timeout_repositories). Those not started by then are left out. | `15` | no | number (1–60) |
| <a id="plugin_effort_analysis_timeout_repositories"></a>`plugin_effort_analysis_timeout_repositories` | Analysis timeout per repository<br><br>Minutes allowed for cloning and counting one repository. If time runs out while counting, the lines counted so far are used. If it runs out while cloning, the repository is left out. | `5` | no | number (0–15; 0: no limit) |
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
    repositories_private: exclude
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_effort=yes \
  --plugin repositories_private=exclude
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/effort/metadata.yml`](../../assets/plugins/effort/metadata.yml) — upstream metadata
- Supported account types: user, organization, repository
- Required scopes: public_access
