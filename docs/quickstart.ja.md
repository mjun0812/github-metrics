# クイックスタート

GitHub Actionsで自分のプロフィールカードを生成し、プロフィールのREADMEに表示します。[ヘッダープラグイン](plugins/header.ja.md)を使うと、次の例のようにアバターやユーザー名、フォロワー数が並びます。

![mjun0812のプロフィールカードの例](examples/plugin-header.svg)

## 1. プロフィール用のリポジトリを用意する

[新しい公開リポジトリ](https://github.com/new)を自分のユーザー名と同じ名前で作成し、READMEを追加します。たとえばユーザー名が`octocat`なら、リポジトリは`octocat/octocat`になります。すでに[プロフィールREADME](https://docs.github.com/ja/account-and-profile/how-tos/profile-customization/managing-your-profile-readme)があれば、そのリポジトリを使います。

## 2. ワークフローを追加する

リポジトリに`.github/workflows/metrics.yml`を作成し、次の内容をデフォルトブランチにコミットします。公開データの取得にはGitHub Actionsが発行する`github.token`を使うため、個人アクセストークンやシークレットの登録は不要です。`contents: write`は生成したSVGをリポジトリに保存するための権限です。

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

`user`にはリポジトリ所有者の名前が自動で入ります。`combined: "yes"`で出力を1枚のSVGにまとめます。毎日午前9時17分(日本時間)に実行する設定で、データに変更があったときだけコミットします。

## 3. カードを生成する

リポジトリの「Actions」タブで「Profile metrics」を選び、[Run workflow](https://docs.github.com/ja/actions/how-tos/manage-workflow-runs/manually-run-a-workflow)からデフォルトブランチで実行します。完了したら、リポジトリ直下の`github-metrics.svg`を開いて自分のカードを確認します。

ファイルが見つからない場合は、実行ログで`committer failed`を検索します。書き込みが拒否されていたら、ジョブに`contents: write`があり、デフォルトブランチへの直接コミットが許可されているか確認してください。

## 4. READMEに表示する

リポジトリ直下の`README.md`に次の1行を追加してコミットします。自分のGitHubプロフィールを開き、カードが表示されることを確認します。

```markdown
![GitHubプロフィールカード](./github-metrics.svg)
```

## ローカルで試す

ローカルではCLIかDockerを使います。どちらの例も[GitHub CLI](https://cli.github.com/)に`gh auth login`でログインしてから、`octocat`を自分のユーザー名に置き換えて実行します。現在のディレクトリに`github-metrics.svg`を保存し、GitHubにはコミットしません。

### CLI

次の例はAppleシリコン搭載のMac向けです。ほかの環境では[リリースの配布ファイル](https://github.com/mjun0812/github-metrics/releases/tag/v5.0.6)からOSとCPUに合う名前を選び、`-p`の値を置き換えます。

```sh
gh release download v5.0.6 -R mjun0812/github-metrics \
  -p metrics-cli_v5.0.6_darwin_arm64 -O metrics-cli
chmod +x metrics-cli

GITHUB_TOKEN="$(gh auth token)" ./metrics-cli \
  --user octocat --combined --plugin plugin_header=yes \
  --dryrun --filename - > github-metrics.svg
```

### Docker

Dockerを起動し、次のコマンドを実行します。コンテナの標準出力をファイルに保存するため、ディレクトリのマウントは不要です。

```sh
GITHUB_TOKEN="$(gh auth token)" docker run --rm -e GITHUB_TOKEN \
  ghcr.io/mjun0812/github-metrics:v5.0.6 \
  --user octocat --combined --plugin plugin_header=yes \
  --dryrun --filename - > github-metrics.svg
```

## カードをカスタマイズする

使用言語も表示するには、ワークフローの`plugin_header`と同じ階層に`plugin_languages: "yes"`を追加して再実行します。[プラグイン一覧](plugins/)から表示したい情報を選び、[設定ガイド](configuration.ja.md)で入力の指定方法を確認できます。
