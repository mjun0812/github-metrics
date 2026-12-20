# Workflows and Configuration Examples

Verified configuration patterns for `mjun0812/github-metrics` across GitHub Actions, CLI, Docker, Profile README, Linked Markdown, and the `repository` template.

## Contents

- [1. GitHub Actions (`with:` inline, combined SVG)](#1-github-actions-with-inline-combined-svg)
- [2. GitHub Actions (`config:` YAML)](#2-github-actions-config-yaml)
- [3. Local CLI](#3-local-cli)
- [4. Local Docker](#4-local-docker)
- [5. Profile README (Per-Plugin and Combined)](#5-profile-readme-per-plugin-and-combined)
- [6. Linked Markdown (`config_output: markdown`)](#6-linked-markdown-config_output-markdown)
- [7. Repository Template (`template: repository`)](#7-repository-template-template-repository)

## 1. GitHub Actions (`with:` inline, combined SVG)

Writes a single combined SVG and commits it only when data changes. Uses `github.token` for public data (switch to `${{ secrets.METRICS_TOKEN }}` when plugins need private data or extra scopes).

```yaml
# .github/workflows/metrics.yml
name: Profile metrics

on:
  workflow_dispatch:
  schedule:
    - cron: "17 0 * * *"

jobs:
  metrics:
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - uses: mjun0812/github-metrics@v6
        with:
          user: ${{ github.repository_owner }}
          token: ${{ github.token }}
          template: classic
          combined: "yes"
          filename: github-metrics.svg
          output_action: commit
          output_condition: data-changed
          plugin_header: "yes"
          plugin_languages: "yes"
          plugin_languages_limit: "6"
          plugin_activity: "yes"
          plugin_activity_limit: "5"
```

## 2. GitHub Actions (`config:` YAML)

Keep plugin options in a checked-in YAML file and keep secrets and workflow-only keys (`token`, `filename`, `output_dir`, `output_action: none`, `markdown_cache`, `dryrun`) in `with:`. Checking out the repository first is required so the Action can read the config file from the workspace.

```yaml
# .github/workflows/metrics.yml
name: Profile metrics

on:
  workflow_dispatch:
  schedule:
    - cron: "17 0 * * *"

jobs:
  metrics:
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - uses: actions/checkout@v7
      - uses: mjun0812/github-metrics@v6
        with:
          token: ${{ secrets.METRICS_TOKEN }}
          config: .github/metrics.yaml
          filename: github-metrics.svg
```

Corresponding `.github/metrics.yaml` (works with both workflow `config:` and CLI `--config`):

```yaml
# .github/metrics.yaml
user: octocat
template: classic
output: svg
combined: yes
output_action: commit
output_condition: data-changed
repositories_private: hide

config:
  timezone: Asia/Tokyo
  animations: yes

plugins:
  header: yes
  languages: yes
  languages_limit: 6
  activity: yes
  activity_limit: 5

committer:
  message: "chore: update ${filename}"
```

## 3. Local CLI

Download a release binary from `mjun0812/github-metrics` releases (`metrics-cli_<version>_<os>_<arch>`) or build from source. Pass the token via `GITHUB_TOKEN` (there is no `--token` flag).

```sh
# Validate a --config YAML without a GitHub token (mocked data -> stdout SVG)
metrics-cli --no-env --config .github/metrics.yaml \
  --plugin use_mocked_data=true --dryrun --filename - > preview.svg

# Render live data to a single SVG file
GITHUB_TOKEN="$(gh auth token)" metrics-cli \
  --user octocat --template classic --combined \
  --plugin plugin_header=yes \
  --plugin plugin_languages=yes \
  --plugin plugin_languages_limit=6 \
  --output svg --dryrun --filename - > github-metrics.svg

# Render per-plugin SVGs into ./metrics-renders/
GITHUB_TOKEN="$(gh auth token)" metrics-cli \
  --user octocat --output-dir ./metrics-renders/ \
  --plugin output_action=none \
  --plugin plugin_header=yes \
  --plugin plugin_languages=yes \
  --plugin plugin_stars=yes

# Render PNG or JSON
GITHUB_TOKEN="$(gh auth token)" metrics-cli \
  --user octocat --combined --plugin plugin_header=yes \
  --output png --dryrun --filename - > github-metrics.png

GITHUB_TOKEN="$(gh auth token)" metrics-cli \
  --user octocat --plugin plugin_languages=yes \
  --output json --dryrun --filename - > github-metrics.json
```

## 4. Local Docker

```sh
# Render combined SVG to stdout and redirect locally
GITHUB_TOKEN="$(gh auth token)" docker run --rm -e GITHUB_TOKEN \
  ghcr.io/mjun0812/github-metrics:latest \
  --user octocat --template classic --combined \
  --plugin plugin_header=yes --plugin plugin_languages=yes \
  --output svg --dryrun --filename - > github-metrics.svg

# Render using a local --config YAML mounted into /work
GITHUB_TOKEN="$(gh auth token)" docker run --rm \
  -v "$PWD:/work" -w /work -e GITHUB_TOKEN \
  ghcr.io/mjun0812/github-metrics:latest \
  --config .github/metrics.yaml --dryrun --filename - > github-metrics.svg
```

## 5. Profile README (Per-Plugin and Combined)

### Per-plugin mode (default)

Each enabled plugin writes its own SVG to `output_dir` (default `./metrics-renders/`). Set `output_action: none` and commit the generated files in a separate step.

```yaml
# .github/workflows/metrics.yml
name: Profile metrics

on:
  workflow_dispatch:
  schedule:
    - cron: "0 */6 * * *"

jobs:
  metrics:
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - uses: actions/checkout@v7
      - uses: mjun0812/github-metrics@v6
        with:
          user: ${{ github.repository_owner }}
          token: ${{ secrets.METRICS_TOKEN }}
          output_dir: ./metrics-renders/
          output_action: none
          plugin_header: "yes"
          plugin_languages: "yes"
          plugin_stars: "yes"
          plugin_activity: "yes"
      - name: Commit generated SVGs
        run: |
          git config user.name "github-actions[bot]"
          git config user.email "41898282+github-actions[bot]@users.noreply.github.com"
          git add metrics-renders/
          if ! git diff --cached --quiet; then
            git commit -m "chore: update profile metrics"
            git push
          fi
```

Embed the per-plugin SVGs in `README.md`:

```markdown
<img src="metrics-renders/header.svg" alt="GitHub header" width="100%">

<img src="metrics-renders/languages.svg" alt="Top languages" align="left" width="48%">
<img src="metrics-renders/stars.svg" alt="Recent stars" align="right" width="48%">

<br clear="both">

<img src="metrics-renders/activity.svg" alt="Recent activity" width="100%">
```

### Combined mode

When using `combined: "yes"` and `filename: github-metrics.svg`, embed the single SVG in `README.md`:

```markdown
![GitHub profile metrics](./github-metrics.svg)
```

## 6. Linked Markdown (`config_output: markdown`)

`config_output: markdown` renders clickable GitHub-flavored Markdown for `activity`, `effort`, `notable`, and `repositories`, and embeds other enabled plugins as `<img>` SVGs.

Add markers to `README.md` (single markers are expanded to `:start`/`:end` pairs in place so subsequent runs preserve surrounding content):

```markdown
# Hi, I'm octocat

<!-- github-metrics:header -->

<!-- github-metrics:notable -->

<!-- github-metrics:repositories -->

<!-- github-metrics:activity -->
```

### Per-plugin Markdown workflow (recommended when mixing Markdown + SVG plugins)

Writes non-Markdown plugin SVGs to `output_dir` and updates `README.md` in place; commit both in a follow-up step:

```yaml
# .github/workflows/metrics-markdown.yml
name: Linked README metrics

on:
  workflow_dispatch:
  schedule:
    - cron: "17 0 * * *"

jobs:
  metrics:
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - uses: actions/checkout@v7
      - uses: mjun0812/github-metrics@v6
        with:
          user: ${{ github.repository_owner }}
          token: ${{ secrets.METRICS_TOKEN }}
          config_output: markdown
          markdown: README.md
          filename: README.md
          output_dir: ./metrics-renders/
          output_action: none
          plugin_header: "yes"
          plugin_notable: "yes"
          plugin_repositories: "yes"
          plugin_activity: "yes"
      - name: Commit README and SVGs
        run: |
          git config user.name "github-actions[bot]"
          git config user.email "41898282+github-actions[bot]@users.noreply.github.com"
          git add README.md metrics-renders/
          if ! git diff --cached --quiet; then
            git commit -m "chore: update README metrics"
            git push
          fi
```

### Combined Markdown workflow

With `combined: "yes"`, the built-in committer commits `README.md` together with any SVG embeds written under `markdown_cache` (default `.cache`, relative to `filename`):

```yaml
# .github/workflows/metrics-markdown-combined.yml
name: Linked README metrics (combined)

on:
  workflow_dispatch:
  schedule:
    - cron: "17 0 * * *"

jobs:
  metrics:
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - uses: actions/checkout@v7
      - uses: mjun0812/github-metrics@v6
        with:
          user: ${{ github.repository_owner }}
          token: ${{ secrets.METRICS_TOKEN }}
          config_output: markdown
          combined: "yes"
          markdown: README.md
          filename: README.md
          markdown_cache: .cache
          output_action: commit
          plugin_header: "yes"
          plugin_notable: "yes"
```

## 7. Repository Template (`template: repository`)

Pass owner and repository name separately (`user` and `repo`, without an `owner/` prefix in `repo`). Use `combined: "yes"` to render a single repository card.

```yaml
# .github/workflows/repo-metrics.yml
name: Repository metrics

on:
  workflow_dispatch:
  schedule:
    - cron: "0 0 * * *"

jobs:
  repo-metrics:
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - uses: mjun0812/github-metrics@v6
        with:
          user: ${{ github.repository_owner }}
          repo: ${{ github.event.repository.name }}
          template: repository
          token: ${{ secrets.METRICS_TOKEN }}
          combined: "yes"
          filename: repo-metrics.svg
          output_action: commit
          output_condition: data-changed
          plugin_contributors: "yes"
          plugin_contributors_contributions: "yes"
          plugin_languages: "yes"
          plugin_stargazers: "yes"
```

Local CLI equivalent:

```sh
GITHUB_TOKEN="$(gh auth token)" metrics-cli \
  --template repository --user octocat --repo Hello-World \
  --combined --plugin plugin_contributors=yes --plugin plugin_languages=yes \
  --dryrun --filename - > repo-metrics.svg
```
