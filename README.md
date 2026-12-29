# github-metrics

[![CI](https://shieldcn.dev/github/mjun0812/github-metrics/ci.svg)](https://github.com/mjun0812/github-metrics/actions/workflows/go-ci.yml)
[![Release](https://shieldcn.dev/github/mjun0812/github-metrics/release.svg)](https://github.com/mjun0812/github-metrics/releases)
[![Go version](https://shieldcn.dev/badge/go-1.26-blue.svg)](https://github.com/mjun0812/github-metrics/blob/main/go.mod)
[![License](https://shieldcn.dev/github/mjun0812/github-metrics/license.svg)](LICENSE)

This project is a Go reimplementation of [lowlighter/metrics](https://github.com/lowlighter/metrics).
It is a single Go binary that generates GitHub profile or repository metrics as SVG / PNG / JPEG / JSON,
without the Node runtime or headless Chrome that `lowlighter/metrics` requires.
It runs as a **GitHub Action**, a **standalone CLI**, or a **Docker** container.

[Quick start](docs/quickstart.md) — Add a profile card to your README with GitHub Actions, or try the CLI or Docker locally.

The [documentation site](https://mjunya.com/github-metrics/) has searchable guides and the options of every plugin.

Existing `lowlighter/metrics` workflows continue to work by swapping only the `uses:` line.
See [`docs/migration-to-go.md`](docs/migration-to-go.md) for the migration guide and the list of unported features.

## Plugins

<!-- AUTOGEN_START: plugins-gallery -->
Combine the cards you like into one profile:

<table>
<tr height="118">
<td width="50%" valign="top" rowspan="2">

[![base](docs/examples/metrics-classic.svg)](docs/plugins/base.md)

</td>
<td width="50%" valign="top">

[![languages](docs/examples/plugin-languages-indepth.svg)](docs/plugins/languages.md)

</td>
</tr>
<tr height="4">
<td width="50%" valign="top" rowspan="2">

[![habits](docs/examples/plugin-habits-charts.svg)](docs/plugins/habits.md)

</td>
</tr>
<tr height="189">
<td width="50%" valign="top">

[![isocalendar](docs/examples/plugin-isocalendar-fullyear.svg)](docs/plugins/isocalendar.md)

</td>
</tr>
</table>

Click a card to see its options.

### Profile & activity

<table>
<tr height="100">
<td width="50%" valign="top">

[**🖼️ Header**](docs/plugins/header.md)<br><sub>Avatar, join date, followers and a two-week calendar</sub>

[![Header](docs/examples/plugin-header.svg)](docs/plugins/header.md)

</td>
<td width="50%" valign="top" rowspan="3">

[**💡 Coding habits**](docs/plugins/habits.md)<br><sub>Active hours and recently used languages</sub>

[![Coding habits](docs/examples/plugin-habits.svg)](docs/plugins/habits.md)

</td>
</tr>
<tr height="118">
<td width="50%" valign="top">

[**📆 Commit calendar**](docs/plugins/calendar.md)<br><sub>Commit calendar across several years</sub>

[![Commit calendar](docs/examples/plugin-calendar.svg)](docs/plugins/calendar.md)

</td>
</tr>
<tr height="54">
<td width="50%" valign="top" rowspan="2">

[**📅 Isometric calendar**](docs/plugins/isocalendar.md)<br><sub>3D commit calendar with streaks and averages</sub>

[![Isometric calendar](docs/examples/plugin-isocalendar.svg)](docs/plugins/isocalendar.md)

</td>
</tr>
<tr height="116">
<td width="50%" valign="top" rowspan="2">

[**🏆 Achievements**](docs/plugins/achievements.md)<br><sub>Highlights of what you have achieved</sub>

[![Achievements](docs/examples/plugin-achievements-compact.svg)](docs/plugins/achievements.md)

</td>
</tr>
<tr height="108">
<td width="50%" valign="top" rowspan="2">

[**📰 Recent activity**](docs/plugins/activity.md)<br><sub>Your latest events on GitHub</sub>

[![Recent activity](docs/examples/plugin-activity.svg)](docs/plugins/activity.md)

</td>
</tr>
<tr height="139">
<td width="50%" valign="top">

[**🎭 Comment reactions**](docs/plugins/reactions.md)<br><sub>Reactions received on issues and comments</sub>

[![Comment reactions](docs/examples/plugin-reactions.svg)](docs/plugins/reactions.md)

</td>
</tr>
</table>

### Code & repositories

<table>
<tr height="122">
<td width="50%" valign="top" rowspan="2">

[**🈷️ Languages**](docs/plugins/languages.md)<br><sub>Languages used across your repositories</sub>

[![Languages](docs/examples/plugin-languages.svg)](docs/plugins/languages.md)

</td>
<td width="50%" valign="top">

[**📓 Featured repositories**](docs/plugins/repositories.md)<br><sub>Repositories you choose to feature</sub>

[![Featured repositories](docs/examples/plugin-repositories.svg)](docs/plugins/repositories.md)

</td>
</tr>
<tr height="24">
<td width="50%" valign="top" rowspan="2">

[**🎩 Notable contributions**](docs/plugins/notable.md)<br><sub>Badges for the projects you contributed to</sub>

[![Notable contributions](docs/examples/plugin-notable.svg)](docs/plugins/notable.md)

</td>
</tr>
<tr height="63">
<td width="50%" valign="top" rowspan="2">

[**🏅 Contributors**](docs/plugins/contributors.md)<br><sub>Who contributed to a repository</sub>

[![Contributors](docs/examples/plugin-contributors-repo-contributions.svg)](docs/plugins/contributors.md)

</td>
</tr>
<tr height="56">
<td width="50%" valign="top" rowspan="2">

[**🧾 Development effort**](docs/plugins/effort.md)<br><sub>Estimated cost of rebuilding your repositories</sub>

[![Development effort](docs/examples/plugin-effort.svg)](docs/plugins/effort.md)

</td>
</tr>
<tr height="161">
<td width="50%" valign="top" rowspan="2">

[**🧮 Repository traffic**](docs/plugins/traffic.md)<br><sub>Page views across your repositories</sub>

[![Repository traffic](docs/examples/plugin-traffic.svg)](docs/plugins/traffic.md)

</td>
</tr>
<tr height="235">
<td width="50%" valign="top">

[**📦 Release downloads**](docs/plugins/releases.md)<br><sub>Download counts of release assets</sub>

[![Release downloads](docs/examples/plugin-releases.svg)](docs/plugins/releases.md)

</td>
</tr>
</table>

### Community & stars

<table>
<tr height="148">
<td width="50%" valign="top">

[**✨ Stargazers**](docs/plugins/stargazers.md)<br><sub>How your stars grew over time</sub>

[![Stargazers](docs/examples/plugin-stargazers.svg)](docs/plugins/stargazers.md)

</td>
<td width="50%" valign="top" rowspan="2">

[**💕 GitHub Sponsors**](docs/plugins/sponsors.md)<br><sub>Your sponsors and introduction</sub>

[![GitHub Sponsors](docs/examples/plugin-sponsors.svg)](docs/plugins/sponsors.md)

</td>
</tr>
<tr height="172">
<td width="50%" valign="top" rowspan="3">

[**📈 Stargazers graph**](docs/plugins/stargazers.md)<br><sub>The same history as line graphs</sub>

[![Stargazers graph](docs/examples/plugin-stargazers-graph.svg)](docs/plugins/stargazers.md)

</td>
</tr>
<tr height="126">
<td width="50%" valign="top">

[**💝 Sponsorships**](docs/plugins/sponsorships.md)<br><sub>The people and projects you sponsor</sub>

[![Sponsorships](docs/examples/plugin-sponsorships.svg)](docs/plugins/sponsorships.md)

</td>
</tr>
<tr height="21">
<td width="50%" valign="top" rowspan="2">

[**🌟 Recently starred**](docs/plugins/stars.md)<br><sub>Repositories you starred recently</sub>

[![Recently starred](docs/examples/plugin-stars.svg)](docs/plugins/stars.md)

</td>
</tr>
<tr height="207">
<td width="50%" valign="top" rowspan="2">

[**🗺️ Stargazers worldmap**](docs/plugins/stargazers.md)<br><sub>Where your stargazers are</sub>

[![Stargazers worldmap](docs/examples/plugin-stargazers-worldmap.svg)](docs/plugins/stargazers.md)

</td>
</tr>
<tr height="103">
<td width="50%" valign="top" rowspan="2">

[**🧑‍🤝‍🧑 People**](docs/plugins/people.md)<br><sub>Followers, sponsors, stargazers and more</sub>

[![People](docs/examples/plugin-people.svg)](docs/plugins/people.md)

</td>
</tr>
<tr height="59">
<td width="50%" valign="top" rowspan="2">

[**💫 Star lists**](docs/plugins/starlists.md)<br><sub>Repositories in your star lists</sub>

[![Star lists](docs/examples/plugin-starlists.svg)](docs/plugins/starlists.md)

</td>
</tr>
<tr height="125">
<td width="50%" valign="top">

[**📌 Starred topics**](docs/plugins/topics.md)<br><sub>Topics you have starred</sub>

[![Starred topics](docs/examples/plugin-topics.svg)](docs/plugins/topics.md)

</td>
</tr>
</table>
<!-- AUTOGEN_END: plugins-gallery -->

Refer to [`action.yml`](action.yml) for the full list of inputs. They are identical to the corresponding `lowlighter/metrics` inputs.
There are currently two templates, `classic` and `repository`: `classic` renders a user profile, and `repository` renders repository information.

## Usage

### Authentication

Every invocation requires a GitHub token.

- **GitHub Action**: pass it via `with.token`. Use `${{ secrets.METRICS_TOKEN }}` (a Personal Access Token) for full metrics, or `${{ github.token }}` when public data is enough. The runner exposes `with:` keys as `INPUT_<UPPER>` environment variables, which the unified pipeline reads automatically.
- **CLI / Docker**: export `GITHUB_TOKEN` in the environment (e.g. `GITHUB_TOKEN=$(gh auth token)`). The binary reads it automatically.

The token needs at minimum `public_repo` (classic PAT). For fine-grained tokens it needs the read scopes for the data each enabled plugin accesses (issues, pulls, projects, and so on).

### GitHub Action

```yaml
# .github/workflows/metrics.yml
name: Metrics
on:
  schedule: [{ cron: "0 0 * * *" }]
  workflow_dispatch:

jobs:
  github-metrics:
    runs-on: ubuntu-latest
    steps:
      - uses: mjun0812/github-metrics@v6
        with:
          user: octocat
          token: ${{ secrets.METRICS_TOKEN }}
          template: classic
          combined: "yes"
          plugin_languages: "yes"
          plugin_languages_limit: "5"
          committer_branch: main
          output_action: commit
          output_condition: data-changed

      # Repository
      - uses: mjun0812/github-metrics@v6
        with:
          user: ${{ github.repository_owner }}
          repo: ${{ github.event.repository.name }}
          template: repository
          token: ${{ secrets.METRICS_TOKEN }}
          combined: "yes" # the repository template renders a single combined SVG
```

Pass `combined: 'yes'` in the workflow to get a single combined SVG.
See [docs/examples/profile-readme.md](docs/examples/profile-readme.md) for a complete workflow example.

To estimate how much time and money it would take to rebuild your public repositories, add these inputs to the profile step's `with` block.
The [effort plugin](docs/plugins/effort.md) clones each repository to count lines of code, so large collections can take a while.

```yaml
plugin_effort: "yes"
repositories_private: exclude
```

### CLI

```sh
# Install from a GitHub Release (linux/darwin × amd64/arm64).
# Fetch the latest version from the GitHub API and assign it to the VERSION environment variable.
VERSION=$(curl -s https://api.github.com/repos/mjun0812/github-metrics/releases/latest | grep -oE '"tag_name": "[^"]+"' | cut -d'"' -f4)

# Linux (amd64)
curl -L -o metrics-cli \
  "https://github.com/mjun0812/github-metrics/releases/download/${VERSION}/metrics-cli_${VERSION}_linux_amd64"
chmod +x metrics-cli

# macOS (Apple Silicon / arm64)
curl -L -o metrics-cli \
  "https://github.com/mjun0812/github-metrics/releases/download/${VERSION}/metrics-cli_${VERSION}_darwin_arm64"
chmod +x metrics-cli

GITHUB_TOKEN="$(gh auth token)" ./metrics-cli --user octocat \
  --combined --plugin plugin_header=yes --dryrun --filename -
```

### Docker

```sh
docker run --rm \
  -v "$PWD/out:/renders" \
  -w /renders \
  -e GITHUB_TOKEN \
  ghcr.io/mjun0812/github-metrics:latest \
  --user octocat --template classic \
  --output svg --filename github-metrics.svg
```

### Output formats

| Format         | MIME               | Rendering pipeline                                     |
| -------------- | ------------------ | ------------------------------------------------------ |
| `svg`          | `image/svg+xml`    | Go templates (height computed in Go)                   |
| `png` / `jpeg` | `image/png/jpeg`   | SVG → resvg rasterizer (jpeg re-encoded in Go)         |
| `json`         | `application/json` | Same shape as `lowlighter/metrics`                     |
| `markdown`     | `text/markdown`    | Markdown with links, embedding per-plugin SVGs (below) |

The JSON output has the **same shape** as `lowlighter/metrics` for the adopted plugins, but is not byte-compatible:
some upstream fields are missing, a few extra fields are kept, and counts GitHub could not return are `0`, not `NaN`.
The SVG output is **DOM-structurally equivalent**: element / attribute / class structure matches `lowlighter/metrics`,
though dynamic strings (version footer, generated timestamp) differ.

### Profile README

The default output mode writes one SVG per enabled plugin into `output_dir` (default `./metrics-renders/`).
Compose your profile README by embedding the per-plugin SVGs.

```markdown
<img src="metrics-renders/header.svg" width="100%">

<img src="metrics-renders/languages.svg" align="left" width="48%">
<img src="metrics-renders/stars.svg" align="right" width="48%">

<br clear="both">

<img src="metrics-renders/activity.svg" width="100%">
```

### Linked README (`config_output: markdown`)

GitHub shows an SVG through `<img>`, so nothing inside a card can be clicked.
`config_output: markdown` writes a README section whose links work: `notable` renders as a table in which each repository links to your commits, pull requests and issues in it, and `repositories` lists the featured repositories with links to each one's stargazers, forks, issues and pull requests, and `activity` lists your recent events with links to the pull requests, issues, branches and repositories they concern; events in private repositories stay unlinked.
Plugins without a markdown form are embedded as their per-plugin SVGs, written to `output_dir` as usual.

Put markers in your README where sections go, and point both `markdown` (the template) and `filename` (the output) at it.
Each run replaces what is between the markers and keeps the rest of the file.

```markdown
# Hi, I'm octocat

<!-- github-metrics:header -->

<!-- github-metrics:notable -->
```

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    token: ${{ secrets.METRICS_TOKEN }}
    config_output: markdown
    markdown: README.md
    filename: README.md
    output_action: none
    plugin_header: yes
    plugin_notable: yes
# then commit README.md and metrics-renders/ with your usual commit step
```

Per-plugin mode writes several files, so `output_action` must be `none` and a later step commits them.
With `combined: yes` the markdown file is committed by the action, but plugins without a markdown form are left out, as there are no SVGs to embed.
See [`docs/rendering.md`](docs/rendering.md#7-markdown-output).

### Agent Skill

This repository ships an [Agent Skill](https://agentskills.io/) at [`skills/github-metrics`](skills/github-metrics/SKILL.md) that helps coding agents answer questions about `github-metrics` capabilities and usage, choose built-in plugins and output formats (SVG, PNG, JPEG, Markdown, JSON, and YAML), write GitHub Actions workflows or `--config` YAML files, and render cards or export structured metrics locally via `metrics-cli` or Docker.

Install it into your coding agent's skills directory using `skills` CLI or by copying [`skills/github-metrics`](skills/github-metrics/SKILL.md):

```sh
npx skills add mjun0812/github-metrics --skill github-metrics
```

Once installed, ask your agent to configure or generate cards (for example: *"Set up a GitHub profile README metrics workflow with header, languages, and recent activity using github-metrics"*).

## Migrating from `lowlighter/metrics`

1. Swap the `uses:` line.

   ```diff
   - uses: lowlighter/metrics@v3.34
   + uses: mjun0812/github-metrics@v6
   ```

2. Re-run the workflow. Unported plugin gates can remain in the `with:` block; remove them whenever convenient.

3. Compare the output. JSON keys should match, apart from the differences above. SVG should match structurally (run `xmllint --format` before diffing).

[`docs/migration-to-go.md`](docs/migration-to-go.md) contains the full matrix: adopted vs. unported plugins, templates, output formats, and the one-line rollback procedure.

## Release verification

Every release is signed with cosign keyless OIDC against the GitHub Actions issuer. To verify an image manifest, run:

```sh
cosign verify ghcr.io/mjun0812/github-metrics:v6.0.0 \
  --certificate-identity-regexp \
    'https://github.com/mjun0812/github-metrics/.github/workflows/release.yml@refs/tags/v.*' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

Binaries attached to each GitHub Release ship with a `SHA256SUMS` file plus per-artifact `.sig`, `.cert`, and `.cosign.bundle` files.
Use `cosign verify-blob` to verify a binary.

```sh
cosign verify-blob metrics-cli_v6.0.0_linux_amd64 \
  --bundle metrics-cli_v6.0.0_linux_amd64.cosign.bundle \
  --certificate-identity-regexp \
    'https://github.com/mjun0812/github-metrics/.github/workflows/release.yml@refs/tags/v.*' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Contribute

Bug reports and pull requests are welcome. Before opening a PR, please read [`CONTRIBUTING.md`](CONTRIBUTING.md) for the development workflow (toolchain, hooks, test categories) and the project's scope discipline. The list of unported features lives in [`docs/migration-to-go.md`](docs/migration-to-go.md).

## License

[MIT](LICENSE). This project is a Go reimplementation derived from [lowlighter/metrics](https://github.com/lowlighter/metrics) (MIT-licensed). See [`THIRD_PARTY_LICENSES.md`](THIRD_PARTY_LICENSES.md) for the upstream and bundled third-party attributions.

The GitHub Octicons assets (under `assets/octicons/`) are MIT-licensed by GitHub, Inc. and embedded via `//go:embed`.
