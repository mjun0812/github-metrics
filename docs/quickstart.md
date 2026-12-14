# Quick start

Use GitHub Actions to generate a card for your profile README. The [header plugin](plugins/header.md) shows your avatar, username and follower count, as in this example.

![Example profile card for mjun0812](examples/plugin-header.svg)

## 1. Prepare your profile repository

[Create a public repository](https://github.com/new) named after your GitHub username and initialize it with a README. For example, `octocat` would create `octocat/octocat`. If you already have a [profile README](https://docs.github.com/en/account-and-profile/how-tos/profile-customization/managing-your-profile-readme), use its repository.

## 2. Add the workflow

Create `.github/workflows/metrics.yml` and commit the following workflow to the default branch. GitHub Actions supplies `github.token` for reading public data, so you can skip creating a personal access token or adding a secret. The job needs `contents: write` to save the SVG to your repository.

```yaml
name: Profile metrics

on:
  workflow_dispatch:
  schedule:
    - cron: "17 0 * * *"

jobs:
  render:
    runs-on: ubuntu-latest
    permissions:
      contents: write
    steps:
      - uses: mjun0812/github-metrics@v5
        with:
          user: ${{ github.repository_owner }}
          token: ${{ github.token }}
          combined: "yes"
          plugin_header: "yes"
          filename: github-metrics.svg
          output_action: commit
          output_condition: data-changed
```

The workflow uses the repository owner as the profile name. Setting `combined: "yes"` produces a single SVG. The workflow is scheduled to run daily at 00:17 UTC and only commits when the data changes.

## 3. Generate the card

Open the **Actions** tab, select **Profile metrics** and use [Run workflow](https://docs.github.com/en/actions/how-tos/manage-workflow-runs/manually-run-a-workflow) to run it on the default branch. When it finishes, open `github-metrics.svg` in the root of the repository to check your card.

If the file is missing, search the run log for `committer failed`. If the write was denied, check that the job has `contents: write` and that the default branch allows direct commits.

## 4. Display the card in your README

Add this line to the root `README.md` and commit it. Visit your GitHub profile to see the card.

```markdown
![GitHub profile card](./github-metrics.svg)
```

## Try it locally

Choose the CLI or Docker. For either example, sign in to the [GitHub CLI](https://cli.github.com/) with `gh auth login` and replace `octocat` with your username. Both commands save `github-metrics.svg` in the current directory without committing it to GitHub.

### CLI

This example uses a Mac with Apple silicon. For other platforms, replace the value of `-p` with the filename for your OS and CPU from the [release assets](https://github.com/mjun0812/github-metrics/releases/tag/v5.0.6).

```sh
gh release download v5.0.6 -R mjun0812/github-metrics \
  -p metrics-cli_v5.0.6_darwin_arm64 -O metrics-cli
chmod +x metrics-cli

GITHUB_TOKEN="$(gh auth token)" ./metrics-cli \
  --user octocat --combined --plugin plugin_header=yes \
  --dryrun --filename - > github-metrics.svg
```

### Docker

Start Docker and run this command. It redirects the container’s output to a local file, so you can skip mounting a directory.

```sh
GITHUB_TOKEN="$(gh auth token)" docker run --rm -e GITHUB_TOKEN \
  ghcr.io/mjun0812/github-metrics:v5.0.6 \
  --user octocat --combined --plugin plugin_header=yes \
  --dryrun --filename - > github-metrics.svg
```

## Customize your card

To show the languages you use, add `plugin_languages: "yes"` alongside `plugin_header` and run the workflow again. Browse the [plugin list](plugins/) for more options and see the [configuration guide](configuration.md) for how to set inputs.
