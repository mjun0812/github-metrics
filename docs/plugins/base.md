<!-- AUTOGEN_START: title-and-description -->
# Plugin: base

Restores the activity / community / repositories summary panels that
were originally bundled into the upstream `base` chrome. The panels
read aggregated data from the shared `dataprovider.Provider`
(Profile + RepositorySummary) — no GraphQL or REST fetching duplication.
<!-- AUTOGEN_END: title-and-description -->

## Sample

![base sample](../examples/plugin-base.svg)

> Rendered with `--user mjun0812` data, with only this plugin enabled. Regenerate with `mise run docs-examples`.

<!-- AUTOGEN_START: config-table -->
## Configuration (inputs)

| Input | Description | Default | Required | Type |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_base"></a>`plugin_base` | Enable base plugin (compat master switch; prefer the per-section `chrome_*` booleans). | `no` | no | boolean |
| <a id="base_indepth"></a>`base_indepth` | Indepth mode<br><br>Count commits, pull requests opened, pull requests reviewed and issues opened over the account's lifetime instead of the past year. This also applies to the Contributor and Reviewer achievements and to the JSON and YAML output. It has no effect for organizations, which have no such totals. It repeats the queries for these totals (five, or four with `repositories_private: exclude`) for every year of account age. | `no` | no | boolean |
| <a id="repositories_forks"></a>`repositories_forks` | Include forks | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## Usage

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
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

## Private contributions

As upstream, the Commits row adds the contributions GitHub counts in private repositories the token cannot read. GitHub gives only their number, so it includes pull requests, reviews and issues as well as commits, and reports them only when the user [shows private contributions](https://docs.github.com/en/account-and-profile/how-tos/contribution-settings/manage-visibility-settings-for-private-contributions-and-achievements) on their profile. With `base_indepth` they cover the account's lifetime like the other totals. `repositories_private: exclude` leaves them out.

The JSON `user.contributionsCollection` keeps the two apart, as GitHub does: `totalCommitContributions` and `restrictedContributionsCount`, which is 0 under `repositories_private: exclude`. The Commits row is their sum. When GitHub does not return the private contributions, a warning is logged and they are left out.

## When a contribution query fails

When the commit, pull request, review or issue totals cannot be fetched, the card leaves their four rows out rather than showing 0, and the JSON leaves out `user.contributionsCollection`. The other rows and panels still render. The run lists the error, and `plugins_errors_fatal` makes it fail.

## The owner's own watches and stars

On a user account the Watchers and Stargazers rows leave out the user's own watches and stars of the counted repositories. GitHub makes the owner watch each new repository by default, so otherwise the watcher total includes them once per repository. Upstream sums them in.

- When the token belongs to the rendered user (the Action's default), the repository pages say whether the user watches and starred each repository, at no extra cost.
- Otherwise, once every plugin has collected its data, deferred fixups list the repositories the user watches, then those they starred (one extra request per 100 each, up to 50 pages), and leave the counted ones out. Running last means a rate limit they hit cannot leave out data a plugin needs.

When a fixup fails or stops at its page cap, the total keeps what it could not remove, a warning is logged, and the row's SVG `<title>` says the total may include the user's own watches or stars. A browser shows it as a tooltip only when the SVG is opened directly, not when it is embedded as an image, as in a GitHub README.

The JSON `computed.repositories.watchers` / `stargazers` carry the same totals. Organizations cannot watch or star, so their totals are unchanged.

## Unique watchers and stargazers

As upstream, the Stargazers and Watchers rows sum each repository's count, so a person who watches or stars several repositories counts once per repository. Deferred fixups list the logins of every repository's watchers and stargazers (one extra request per repository with any, and one per further 100 people, up to 50 pages a repository). They run only when the card shows the Repositories rows or for the JSON output, and for a user's card only in the JSON output, as on a user's own repositories the double counting is slight. They run once every plugin has collected its data and after the owner fixups above, so a rate limit they hit cannot leave out other data. They do not run for a single repository (repository template). On a user account the user's own login is left out of the lists. When every list is complete the row shows the number of distinct people; otherwise it keeps the sum. The row's SVG `<title>` says which the row shows. A browser shows it as a tooltip only when the SVG is opened directly, not when it is embedded as an image, as in a GitHub README.

The JSON output keeps `computed.repositories.stargazers` / `watchers` as the sums and adds `computed.uniqueStargazers` / `computed.uniqueWatchers` when the fixups ran:

```json
{
  "complete": { "owner/alpha": ["ann", "bob"], "owner/beta": [] },
  "incomplete": { "owner/gamma": { "totalCount": 6200, "logins": ["carl", "..."] } }
}
```

`complete` maps each repository to every login GitHub listed. `incomplete` maps each repository whose list stopped early (a failed page or the page cap) to the reported total and the logins fetched. A list that GitHub ends with fewer logins than the repository's count is also incomplete: some tokens get no stargazers at all from GitHub, which still counts them. `count`, the number of distinct logins, is present only when `incomplete` is empty. Under `repositories_private: hide`, the private repositories share one entry keyed `private repository`.

## References

- [`action.yml`](../../action.yml) — canonical input schema
- [`assets/plugins/base/metadata.yml`](../../assets/plugins/base/metadata.yml) — upstream metadata
- Supported account types: user, organization
- Required scopes: public_access
