# GitHub Data Retrieval Reference

A list of which GitHub data each adopted plugin fetches, and via which retrieval method (REST / GraphQL / HTML scraping / local computation). See [`scope.md`](scope.md) for the finalized list of adopted plugins.

> Initial survey date: 2026-06-04

---

## Table of Contents

- [1. Common API Client](#1-common-api-client)
- [2. Endpoints by Retrieval Method](#2-endpoints-by-retrieval-method)
  - [2.1 REST API Only](#21-rest-api-only)
  - [2.2 GraphQL Only](#22-graphql-only)
  - [2.3 HTML Scraping](#23-html-scraping)
  - [2.4 Local Computation (No API Calls)](#24-local-computation-no-api-calls)
- [3. Data Available via Both REST and GraphQL](#3-data-available-via-both-rest-and-graphql)
- [4. Authentication Tokens](#4-authentication-tokens)
- [5. Known Limitations and Caveats](#5-known-limitations-and-caveats)

---

## 1. Common API Client

| File                            | Role                                                                              |
| ------------------------------- | --------------------------------------------------------------------------------- |
| `internal/githubapi/graphql.go` | GraphQL client (genqlient wrapper)                                                |
| `internal/githubapi/rest.go`    | REST client (httpx wrapper)                                                       |
| `internal/githubapi/scopes.go`  | Checks token scopes via the `X-OAuth-Scopes` header of `HEAD /` (for Classic PAT) |

---

## 2. Endpoints by Retrieval Method

### 2.1 REST API Only

REST is used because no equivalent GraphQL endpoint exists.

| Endpoint                                                              | Data Retrieved                                                                                                        | Plugins Using It                                    |
| --------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------- |
| `GET /users/{login}/events?per_page=100&page={n}`                     | List of the user's public events (PushEvent, IssueEvent, etc.)                                                        | activity, habits, languages(recent)                 |
| `GET /orgs/{org}/events?per_page=100&page={n}`                        | List of the organization's public events, used instead of the user feed for organizations                             | activity, habits, languages(recent)                 |
| `GET /users/{login}/orgs?per_page=100&page={n}`                       | Organizations the user is publicly a member of                                                                        | JSON / YAML output, WASM plugins                    |
| `GET /repos/{owner}/{repo}/commits/{sha}`                             | List of changed files for a single commit                                                                             | habits, languages(recent)                           |
| `GET /repos/{owner}/{repo}/compare/{before}...{head}`                 | List of changed files for a commit range                                                                              | habits, languages(recent)                           |
| `GET /repos/{owner}/{repo}/stats/contributors`                        | Commit counts and addition/deletion line counts per contributor (202 polling)                                         | contributors                                        |
| `GET /repos/{owner}/{repo}/contributors?per_page={n}`                 | List of repository contributors (name, commit count)                                                                  | people(repo), contributors                          |
| `GET /repos/{owner}/{repo}/stargazers?per_page={n}`                   | List of repository stargazers                                                                                         | people(repo)                                        |
| `GET /repos/{owner}/{repo}/subscribers?per_page={n}`                  | List of repository watchers                                                                                           | people(repo)                                        |
| `GET /users/{login}/starred?per_page=100&sort=created&direction=desc` | List of repositories starred by the user                                                                              | repositories(starred)                               |
| `GET /repos/{owner}/{repo}/traffic/views`                             | Repository page view and unique visitor counts (requires `repo` scope)                                                | traffic                                             |
| `GET /repos/{owner}/{repo}/releases?per_page=100&page={n}`            | List of a repository's releases, each with all its assets and their download counts                                   | releases                                            |
| `GET /repos/{owner}/{repo}/contributors?per_page=1&anon=true`         | Contributor count of the repository (read from the `Link` header `rel="last"` page number; the body is not paginated) | repository mode (contributors, people)              |
| `GET /repos/{owner}/{repo}/commits?per_page=100&since={30 days ago}`  | Commit count of the last 30 days (page length, capped at 100; 409 / 404 treated as 0)                                 | repository mode (contributors, people)              |
| `HEAD /` (`X-OAuth-Scopes` header)                                    | Token scope check                                                                                                     | token validation (action), traffic                  |
| `GET /rate_limit`                                                     | Remaining quota and reset time of the REST / GraphQL / Search buckets                                                 | token validation (action), rate-limit gate (engine) |

### 2.2 GraphQL Only

GraphQL is used because no equivalent REST endpoint exists.

| Field / Query                                              | Data Retrieved                                                                             | Plugins Using It                |
| ---------------------------------------------------------- | ------------------------------------------------------------------------------------------ | ------------------------------- |
| `User(login)`                                              | Basic user information (name, bio, avatar, company, social accounts, follower count, etc.) | base                            |
| `Organization(login)`                                      | Basic organization information                                                             | base                            |
| `Repository(owner, repo)`                                  | Details of a single repository                                                             | base                            |
| `UserRepositories(login, first, after)`                    | List of the user's repositories (with pagination)                                          | base                            |
| `user.contributionsCollection.contributionCalendar`        | Contribution calendar (counts by week and day) — not exposed via REST                      | calendar / isocalendar / header |
| `user.contributionsCollection.*`                           | Commits / issues / PRs / reviews: past year, or lifetime (`base_indepth`)                  | base                            |
| `user.repositoriesContributedTo(orderBy: STARGAZERS_DESC)` | List of other people's repositories the user has contributed to                            | notable                         |
| `user.followers(first: limit)`                             | List of followers                                                                          | people                          |
| `user.following(first: limit)`                             | List of accounts the user is following                                                     | people                          |
| `user.issues.reactions.content`                            | Aggregated reactions on issues                                                             | reactions                       |
| `user.issueComments.reactions.content`                     | Aggregated reactions on issue comments                                                     | reactions                       |
| `user.issues.reactions.user.login`                         | Reaction authors, for `plugin_reactions_ignored`                                           | reactions                       |
| `user.issueComments.reactions.user.login`                  | Reaction authors, for `plugin_reactions_ignored`                                           | reactions                       |
| `viewer.sponsorshipsAsMaintainer(first: limit)`            | List of sponsors (tier, start date)                                                        | sponsors                        |
| `viewer.sponsorshipsAsSponsor(first: limit)`               | List of maintainers the user sponsors (tier, total amount)                                 | sponsorships                    |
| `nodes(ids).stargazers` / `repository.stargazers`          | Time series of a repository's stargazers                                                   | stargazers                      |
| `user.lists` / `list.items.repository`                     | List of Star Lists plus the repositories in each list — no REST equivalent                 | starlists                       |
| `user.starredRepositories(orderBy: STARRED_AT_DESC)`       | List of starred repositories (with language, license, stats)                               | stars                           |
| `user.pinnedItems` / `organization.pinnedItems`            | List of repositories pinned on the profile                                                 | repositories(pinned)            |

The stargazers plugin reads the first 100 stargazers of up to ten repositories in one `nodes(ids)` query, and pages with `repository.stargazers` only through the repositories whose chart window, or worldmap, needs older ones. A private repository whose name is hidden is read through REST instead, with `GET /repositories/{id}/stargazers`.

### 2.3 HTML Scraping

HTML is parsed directly because the GitHub API does not support this data.

| URL                                                 | Data Retrieved                                                                       | Plugin Using It                                                       |
| --------------------------------------------------- | ------------------------------------------------------------------------------------ | --------------------------------------------------------------------- |
| `https://github.com/stars/{user}/topics`            | Starred topics (topic name, description, icon URL)                                   | topics                                                                |
| `https://github.com/{user}`                         | UTC offset shown beside the profile's local time, and the ORCID iD                   | core (default of `config_timezone`), JSON / YAML output, WASM plugins |
| `https://github.com/advisories?query=credit:{user}` | Security advisories that credit the user (GHSA and CVE IDs, summary, severity, date) | achievements                                                          |

All of these pages are read and parsed in `internal/githubhtml`, which plugins reach through `plugins.Provider`. Its `TestLive` tests check every parser against the real pages.

Implementation: uses `goquery` to collect anchors matching the `a[href^="/topics/"]` selector, and to read `data-hours-ahead-of-utc` from the `profile-timezone` element of the profile's `itemprop="localTime"` entry, and the `https://orcid.org/` link among its `itemprop="social"` entries.

A topics page that lists no topics is an error of the `topics` plugin, since it means either that GitHub changed the HTML or that the plugin has nothing to show.

The profile page is fetched at most once per run (`Provider.ProfilePage`), by a deferred fixup after every plugin has collected its data. It is fetched only for a user account, and only when `config_timezone` is empty, the output is JSON or YAML, or `plugins_wasm` lists an enabled plugin. It is not fetched when `github_api_rest` or `github_api_graphql` names a GitHub Enterprise Server, where the github.com profile of the same login is another account's.

The advisory search is read, up to 20 pages of 25, only for a user account when `achievements` is enabled and its filters keep Defender. Like the profile page it is fetched by a deferred fixup, which then adds Defender to the collected achievements, and not for a GitHub Enterprise Server. When its first page fails, a warning is logged and the achievement is left out. When a later page fails or the page cap is reached, Defender still ranks from the total GitHub shows, and a warning says the advisory list is incomplete.

#### The `metrics.run.puppeteer.scrapping` extra

No browser runs: the extra keeps its upstream name, and it does not gate every github.com fetch. Turning it off (`extras.metrics.run.puppeteer.scrapping: false`) skips exactly these plugins:

| Plugin    | What the extra gates                                                      |
| --------- | ------------------------------------------------------------------------- |
| topics    | The `https://github.com/stars/{user}/topics` page                         |
| starlists | The star lists, which it reads with GraphQL (`user.lists`), not from HTML |

It does not gate the profile page fetched for the `config_timezone` default and the ORCID iD, the advisory search, or any other fetch. Mocked-data runs (`use_mocked_data`) turn it off.

### 2.4 Local Computation (No API Calls)

Simply processes data already fetched by the base plugin, with no additional API calls.

| Data Source                       | Generated Information                                     | Plugins Using It          |
| --------------------------------- | --------------------------------------------------------- | ------------------------- |
| base's `RepositoryList.Languages` | Byte distribution by language (standard mode)             | languages                 |
| base's various statistics values  | Tiered achievement badges                                 | achievements              |
| PushEvent changed files + go-enry | Language detection (inferred from file extension/content) | habits, languages(recent) |

> Not an API call: `languages(indepth)` makes a bare clone of each repository's default branch with its full history (go-git `PlainCloneContext`, `https://github.com/{owner}/{repo}.git` or the URL given in `plugin_languages_indepth_custom`, no credentials passed; every branch and tag too for a `:commits` range). It counts the lines added by the non-merge commits whose author or message contains one of the `commits_authoring` identifiers, and detects the language of each changed file with go-enry.

---

## 3. Data Available via Both REST and GraphQL

The following data can be retrieved via either REST or GraphQL, but the current implementation picks one.

| Data                                            | Current Implementation | REST Alternative                         | GraphQL Alternative                          |
| ----------------------------------------------- | ---------------------- | ---------------------------------------- | -------------------------------------------- |
| Repository list                                 | GraphQL                | `GET /users/{login}/repos`               | `user.repositories`                          |
| Followers / following                           | GraphQL                | `GET /users/{login}/followers` etc.      | `user.followers` / `user.following`          |
| Starred repositories                            | GraphQL                | `GET /users/{login}/starred`             | `user.starredRepositories`                   |
| List of a repository's stargazers               | GraphQL                | `GET /repos/{owner}/{repo}/stargazers`   | `repository.stargazers`                      |
| List of a repository's contributors (name only) | REST                   | `GET /repos/{owner}/{repo}/contributors` | `repository.defaultBranchRef.target.history` |
| List of a repository's watchers                 | REST                   | `GET /repos/{owner}/{repo}/subscribers`  | `repository.watchers`                        |
| Download counts of release assets               | REST                   | `GET /repos/{owner}/{repo}/releases`     | `repository.releases.releaseAssets`          |

---

## 4. Authentication Tokens

### Classic PAT (currently used)

- Scope detection: the `X-OAuth-Scopes` response header of `HEAD /` (`scopes.go`)
- All plugins function normally
- Minimum required scopes:
  - Basic (public information only): `public_repo`
  - traffic plugin: `repo`

### Fine-grained PAT (support needed in the future)

- Does not return the `X-OAuth-Scopes` header, so current scope detection does not work
- The `traffic` plugin is always skipped
- Required permission: traffic → `Metadata: read`
- Support is planned once the deprecation of Classic PAT is announced

### GitHub Actions `GITHUB_TOKEN` (installation token)

- `GITHUB_TOKEN` cannot read `Organization.membersWithRole`. The workflow's `permissions:` block cannot grant this access
- The organization profile lookup retries with the public fields in `OrganizationBasic` only when every GraphQL error meets both conditions
  - The message matches `Resource not accessible by integration` exactly
  - The path is `organization.membersWithRole`, `organization.packages`, `organization.sponsorshipsAsSponsor`, or `organization.sponsorshipsAsMaintainer`
- Any other error, including a rate limit, prevents the retry. If the public query fails, the log includes its error
- After a successful retry, member, package and sponsor counts stay at 0. If GitHub denied access to `membersWithRole`, `people` skips the member list even with `plugins_errors_fatal: yes`
- The `traffic` plugin is skipped: it gates on the `repo` OAuth scope read from the `X-OAuth-Scopes` header (`scopes.go`), and installation tokens carry no scope header

---

## 5. Known Limitations and Caveats

### REST: contributor statistics return 0 for large repositories

- `GET /repos/{owner}/{repo}/stats/contributors` returns `additions` / `deletions` as 0 for all entries on repositories with **more than 10,000 commits**
- This is a limitation of the GitHub API's specification (cannot be worked around)
- The contributors plugin should log a warning when all entries return 0

### REST: the events API is not real-time

- `GET /users/{login}/events` can have a delay of up to **6 hours**
- The GitHub documentation explicitly states "This API is not built to serve real-time use cases"
- The activity / habits / languages(recent) plugins may be affected
- The data provider fetches the feed once per run and shares it between these plugins; GitHub serves at most 300 events (page 4 returns HTTP 422)
- The changed files of each commit or push are likewise fetched once and shared between habits and languages(recent)

### GraphQL: release asset counts are cut off by resource limits

- `repository.releases.releaseAssets.downloadCount` exceeds GitHub's resource limits on a repository with hundreds of assets per release: the response is HTTP 200 with `RESOURCE_LIMITS_EXCEEDED` errors and part of the counts missing, so a sum of it comes out too low
- A query over several repositories at once is rejected outright for the number of nodes it could return
- The releases plugin therefore reads `GET /repos/{owner}/{repo}/releases`, which lists every asset of each release, one request per 100 releases; a repository whose `releases.totalCount` in the GraphQL repository list is 0 gets no request
- GitHub keeps only the downloads an asset has had so far, with no history, so the plugin cannot chart when downloads happened

### Starred topics are only on the HTML page

- No REST endpoint or GraphQL `User` field lists the topics a user starred: `starredRepositories` and `/users/{username}/starred` return repositories only
- GraphQL answers only from the topic's side: `Topic.viewerHasStarred`, for the owner of the token, and `Topic.stargazers`, which answered with a server error when tried (December 2026). Either needs the topics to be known already

### Fine-grained PAT: scope detection does not work

- The `X-OAuth-Scopes` header read in `scopes.go` is Classic PAT-only
- Fine-grained PAT requires using the `X-Accepted-GitHub-Permissions` header instead
- Workaround: replace the upfront scope check with an optimistic call plus graceful skip on 403

```go
// Suggested fix (traffic plugin example)
result, err := rest.TrafficViews(ctx, owner, repo)
if err != nil {
    var apiErr *githubapi.HTTPError
    if errors.As(err, &apiErr) && apiErr.StatusCode == 403 {
        return skip("insufficient permissions (repo write access required)")
    }
    return err
}
```
