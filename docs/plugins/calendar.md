<!-- AUTOGEN_START: title-and-description -->
# Plugin: calendar

This plugin can display commit calendar across several years.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![calendar sample](../examples/plugin-calendar.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

With `plugin_calendar_limit: 0`:

![calendar-full sample](../examples/plugin-calendar-full.svg)

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_calendar"></a>`plugin_calendar` | Enable calendar plugin | `no` | no | boolean |
| <a id="plugin_calendar_limit"></a>`plugin_calendar_limit` | Years to display<br><br>This option has different behaviours depending on its value:<br>- `n > 0` will display the last `n` years, relative to current year<br>- `n == 0` will display all years starting from GitHub account registration date<br>- `n < 0` will display all years, starting `\|n\|` years before the GitHub account registration year<br>&emsp;- Use this when there are commits pushed before GitHub registration | `1` | no | number (0: no limit) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_calendar: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_calendar=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/calendar/metadata.yml`](../../assets/plugins/calendar/metadata.yml) — upstream metadata
- Supported account types: user
- Required scopes: public_access
