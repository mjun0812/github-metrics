<!-- AUTOGEN_START: title-and-description -->
# Plugin: base

Restores the activity / community / repositories summary panels that
were originally bundled into the upstream `base` chrome. The panels
read aggregated data from the shared `dataprovider.Provider`
(Profile + RepositorySummary) — no GraphQL or REST fetching duplication.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![base sample](../examples/plugin-base.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `make docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_base"></a>`plugin_base` | Enable base plugin (compat master switch; prefer the per-section `chrome_*` booleans). | `no` | no | boolean |
| <a id="repositories_forks"></a>`repositories_forks` | Include forks | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v5
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_base: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_base=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## Requirements

Base reads `Provider.Profile(ctx)`, the user's contribution totals via `Provider.UserContributions(ctx)`, and `Provider.RepositorySummary(ctx)` from the shared `internal/dataprovider`. All are populated lazily by the standard GraphQL user/organization, `contributionsCollection` and repositories paging queries — no extra API scopes beyond `public_access` are required. The plugin emits no standalone card on its own; its two panels (gated by `chrome_activity` / `chrome_community` and `chrome_repositories` from `assets/plugins/chrome/metadata.yml`, #640) compose with any other plugin selection to restore the legacy `base` chrome look.

## The owner's own watches and stars

On a user account the Watchers and Stargazers rows leave out the user's own watches and stars of the counted repositories. GitHub makes the owner watch each new repository by default, so otherwise the watcher total includes them once per repository. Upstream sums them in.

- When the token belongs to the rendered user (the Action's default), the repository pages say whether the user watches and starred each repository, at no extra cost.
- Otherwise, once every plugin has collected its data, deferred fixups list the repositories the user watches, then those they starred (one extra request per 100 each, up to 50 pages), and leave the counted ones out. Running last means a rate limit they hit cannot leave out data a plugin needs.

When a fixup fails or stops at its page cap, the total keeps what it could not remove, a warning is logged, and the row's SVG `<title>` says the total may include the user's own watches or stars. A browser shows it as a tooltip only when the SVG is opened directly, not when it is embedded as an image, as in a GitHub README.

The JSON `computed.repositories.watchers` / `stargazers` carry the same totals. Organizations cannot watch or star, so their totals are unchanged.

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/base/metadata.yml`](../../assets/plugins/base/metadata.yml) — upstream metadata
- Supported account types: user, organization
- Required scopes: public_access
