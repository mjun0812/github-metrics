# github-metrics

[![CI](https://shieldcn.dev/github/mjun0812/github-metrics/ci.svg)](https://github.com/mjun0812/github-metrics/actions/workflows/go-ci.yml)
[![Release](https://shieldcn.dev/github/mjun0812/github-metrics/release.svg)](https://github.com/mjun0812/github-metrics/releases)
[![Go version](https://shieldcn.dev/badge/go-1.26-blue.svg)](https://github.com/mjun0812/github-metrics/blob/main/go.mod)
[![License](https://shieldcn.dev/github/mjun0812/github-metrics/license.svg)](LICENSE)

本プロジェクトは [lowlighter/metrics](https://github.com/lowlighter/metrics) をもとに、Goで再実装したものです。
GitHub プロフィールまたはリポジトリのメトリクスを SVG / PNG / JPEG / JSON で生成する単一の Go バイナリで、
`lowlighter/metrics`で必要だった、NodeランタイムとChrome headlessは不要です。
**GitHub Action**、**Standalone CLI**、**Docker** のいずれの形態でも動作します。

[クイックスタート](docs/quickstart.ja.md)では、GitHub ActionsでプロフィールREADMEにカードを表示する手順と、CLIやDockerで試す方法を紹介します。

各種ガイドとプラグインごとの設定項目は、[ドキュメントサイト](https://mjunya.com/github-metrics/ja/)で検索しながら読めます。

既存の `lowlighter/metrics` ワークフローは `uses:` 行を差し替えるだけで動作します。
移植ガイドと未移植機能の一覧は [`docs/migration-to-go.ja.md`](docs/migration-to-go.ja.md) を参照してください。

## プラグイン

<!-- AUTOGEN_START: plugins-gallery -->
好きなカードを組み合わせて、1つのプロフィールを作れます。

<table>
<tr height="118">
<td width="50%" valign="top" rowspan="2">

[![base](docs/examples/metrics-classic.svg)](docs/plugins/base.ja.md)

</td>
<td width="50%" valign="top">

[![languages](docs/examples/plugin-languages-indepth.svg)](docs/plugins/languages.ja.md)

</td>
</tr>
<tr height="4">
<td width="50%" valign="top" rowspan="2">

[![habits](docs/examples/plugin-habits-charts.svg)](docs/plugins/habits.ja.md)

</td>
</tr>
<tr height="189">
<td width="50%" valign="top">

[![isocalendar](docs/examples/plugin-isocalendar-fullyear.svg)](docs/plugins/isocalendar.ja.md)

</td>
</tr>
</table>

カードをクリックすると、設定できる項目を確認できます。

### プロフィールと活動

<table>
<tr height="100">
<td width="50%" valign="top">

[**🖼️ ヘッダー**](docs/plugins/header.ja.md)<br><sub>アバター、登録時期、フォロワー数、直近2週間の活動</sub>

[![ヘッダー](docs/examples/plugin-header.svg)](docs/plugins/header.ja.md)

</td>
<td width="50%" valign="top" rowspan="3">

[**💡 コーディングの習慣**](docs/plugins/habits.ja.md)<br><sub>活動の多い時間帯と最近使った言語</sub>

[![コーディングの習慣](docs/examples/plugin-habits.svg)](docs/plugins/habits.ja.md)

</td>
</tr>
<tr height="118">
<td width="50%" valign="top">

[**📆 コミットカレンダー**](docs/plugins/calendar.ja.md)<br><sub>年ごとのコミットカレンダー</sub>

[![コミットカレンダー](docs/examples/plugin-calendar.svg)](docs/plugins/calendar.ja.md)

</td>
</tr>
<tr height="54">
<td width="50%" valign="top" rowspan="2">

[**📅 立体カレンダー**](docs/plugins/isocalendar.ja.md)<br><sub>連続日数と平均コミット数が付いた立体的なカレンダー</sub>

[![立体カレンダー](docs/examples/plugin-isocalendar.svg)](docs/plugins/isocalendar.ja.md)

</td>
</tr>
<tr height="116">
<td width="50%" valign="top" rowspan="2">

[**🏆 実績**](docs/plugins/achievements.ja.md)<br><sub>GitHubで達成したこと</sub>

[![実績](docs/examples/plugin-achievements-compact.svg)](docs/plugins/achievements.ja.md)

</td>
</tr>
<tr height="108">
<td width="50%" valign="top" rowspan="2">

[**📰 最近の活動**](docs/plugins/activity.ja.md)<br><sub>GitHubでの最近のイベント</sub>

[![最近の活動](docs/examples/plugin-activity.svg)](docs/plugins/activity.ja.md)

</td>
</tr>
<tr height="139">
<td width="50%" valign="top">

[**🎭 リアクション**](docs/plugins/reactions.ja.md)<br><sub>Issueやコメントに付いたリアクション</sub>

[![リアクション](docs/examples/plugin-reactions.svg)](docs/plugins/reactions.ja.md)

</td>
</tr>
</table>

### コードとリポジトリ

<table>
<tr height="122">
<td width="50%" valign="top" rowspan="2">

[**🈷️ 使用言語**](docs/plugins/languages.ja.md)<br><sub>リポジトリ全体で使っている言語</sub>

[![使用言語](docs/examples/plugin-languages.svg)](docs/plugins/languages.ja.md)

</td>
<td width="50%" valign="top">

[**📓 注目のリポジトリ**](docs/plugins/repositories.ja.md)<br><sub>紹介したいリポジトリ</sub>

[![注目のリポジトリ](docs/examples/plugin-repositories.svg)](docs/plugins/repositories.ja.md)

</td>
</tr>
<tr height="24">
<td width="50%" valign="top" rowspan="2">

[**🎩 主な貢献先**](docs/plugins/notable.ja.md)<br><sub>貢献したプロジェクトのバッジ</sub>

[![主な貢献先](docs/examples/plugin-notable.svg)](docs/plugins/notable.ja.md)

</td>
</tr>
<tr height="63">
<td width="50%" valign="top" rowspan="2">

[**🏅 コントリビューター**](docs/plugins/contributors.ja.md)<br><sub>リポジトリに貢献した人</sub>

[![コントリビューター](docs/examples/plugin-contributors-repo-contributions.svg)](docs/plugins/contributors.ja.md)

</td>
</tr>
<tr height="56">
<td width="50%" valign="top" rowspan="2">

[**🧾 開発規模**](docs/plugins/effort.ja.md)<br><sub>リポジトリを作り直す場合の期間と費用の見積もり</sub>

[![開発規模](docs/examples/plugin-effort.svg)](docs/plugins/effort.ja.md)

</td>
</tr>
<tr height="161">
<td width="50%" valign="top" rowspan="2">

[**🧮 トラフィック**](docs/plugins/traffic.ja.md)<br><sub>リポジトリのページビュー数</sub>

[![トラフィック](docs/examples/plugin-traffic.svg)](docs/plugins/traffic.ja.md)

</td>
</tr>
<tr height="235">
<td width="50%" valign="top">

[**📦 リリースのダウンロード数**](docs/plugins/releases.ja.md)<br><sub>リリースの添付ファイルがダウンロードされた回数</sub>

[![リリースのダウンロード数](docs/examples/plugin-releases.svg)](docs/plugins/releases.ja.md)

</td>
</tr>
</table>

### コミュニティとスター

<table>
<tr height="148">
<td width="50%" valign="top">

[**✨ スター数の推移**](docs/plugins/stargazers.ja.md)<br><sub>リポジトリのスターの増え方</sub>

[![スター数の推移](docs/examples/plugin-stargazers.svg)](docs/plugins/stargazers.ja.md)

</td>
<td width="50%" valign="top" rowspan="2">

[**💕 GitHub Sponsors**](docs/plugins/sponsors.ja.md)<br><sub>スポンサーと自己紹介</sub>

[![GitHub Sponsors](docs/examples/plugin-sponsors.svg)](docs/plugins/sponsors.ja.md)

</td>
</tr>
<tr height="172">
<td width="50%" valign="top" rowspan="3">

[**📈 スター数のグラフ**](docs/plugins/stargazers.ja.md)<br><sub>同じ推移の折れ線グラフ</sub>

[![スター数のグラフ](docs/examples/plugin-stargazers-graph.svg)](docs/plugins/stargazers.ja.md)

</td>
</tr>
<tr height="126">
<td width="50%" valign="top">

[**💝 支援先**](docs/plugins/sponsorships.ja.md)<br><sub>自分が支援している人やプロジェクト</sub>

[![支援先](docs/examples/plugin-sponsorships.svg)](docs/plugins/sponsorships.ja.md)

</td>
</tr>
<tr height="21">
<td width="50%" valign="top" rowspan="2">

[**🌟 最近のスター**](docs/plugins/stars.ja.md)<br><sub>最近スターを付けたリポジトリ</sub>

[![最近のスター](docs/examples/plugin-stars.svg)](docs/plugins/stars.ja.md)

</td>
</tr>
<tr height="207">
<td width="50%" valign="top" rowspan="2">

[**🗺️ スターの世界地図**](docs/plugins/stargazers.ja.md)<br><sub>スターを付けた人のいる場所</sub>

[![スターの世界地図](docs/examples/plugin-stargazers-worldmap.svg)](docs/plugins/stargazers.ja.md)

</td>
</tr>
<tr height="103">
<td width="50%" valign="top" rowspan="2">

[**🧑‍🤝‍🧑 つながり**](docs/plugins/people.ja.md)<br><sub>フォロワーやスポンサー、スターを付けた人など</sub>

[![つながり](docs/examples/plugin-people.svg)](docs/plugins/people.ja.md)

</td>
</tr>
<tr height="59">
<td width="50%" valign="top" rowspan="2">

[**💫 スターリスト**](docs/plugins/starlists.ja.md)<br><sub>スターリストに入れたリポジトリ</sub>

[![スターリスト](docs/examples/plugin-starlists.svg)](docs/plugins/starlists.ja.md)

</td>
</tr>
<tr height="125">
<td width="50%" valign="top">

[**📌 スターを付けたトピック**](docs/plugins/topics.ja.md)<br><sub>スターを付けたトピックの一覧</sub>

[![スターを付けたトピック](docs/examples/plugin-topics.svg)](docs/plugins/topics.ja.md)

</td>
</tr>
</table>
<!-- AUTOGEN_END: plugins-gallery -->

すべての入力は [`action.yml`](action.yml) を参考にしてください。対応する `lowlighter/metrics` の入力と同一です。
templateは現在`classic` と `repository` の 2 種類があり、`classic` はユーザープロフィールを`repository` はリポジトリの情報を生成します。

## Usage

### 認証

すべての実行に GitHub トークンが必要です。

- **GitHub Action**: `with.token` で渡します。完全なメトリクスを得るには通常 `${{ secrets.METRICS_TOKEN }}` (Personal Access Token) を、公開データのみで良い場合は `${{ github.token }}` を指定します。ランナーは `with:` キーを `INPUT_<UPPER>` 環境変数として公開し、統合パイプラインが自動で読み取ります。
- **CLI / Docker**: 環境変数 `GITHUB_TOKEN` を export します (例: `GITHUB_TOKEN=$(gh auth token)`)。バイナリはこれを自動で読み取ります。

トークンには最低でも `public_repo` (classic PAT) が必要です。fine-grained トークンの場合は、有効化した plugin が扱うデータ (issues、pulls、projects など) に対する read scope が必要です。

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
          combined: "yes" # repository テンプレートは結合済み SVG を 1 枚レンダリングします
```

結合済みの 1 枚のSVGが欲しい場合は、ワークフローで `combined: 'yes'` を渡します。
完全なワークフロー例は [docs/examples/profile-readme.md](docs/examples/profile-readme.md) を参照してください。

公開リポジトリを一から開発する場合の工数と費用を見積もるには、プロフィール用のステップの`with`に次の設定を追加します。
[effortプラグイン](docs/plugins/effort.ja.md)は各リポジトリをクローンしてコードの行数を数えるため、リポジトリが多いと時間がかかります。

```yaml
plugin_effort: "yes"
repositories_private: exclude
```

### CLI

```sh
# GitHub Release からインストールします (linux/darwin × amd64/arm64)。
# 最新バージョンを GitHub API から取得し、環境変数 VERSION に代入します。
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

### 出力形式

| Format         | MIME               | Rendering pipeline                                     |
| -------------- | ------------------ | ------------------------------------------------------ |
| `svg`          | `image/svg+xml`    | Go テンプレート (高さは Go 側で算出)                   |
| `png` / `jpeg` | `image/png/jpeg`   | SVG → resvg ラスタライザ (jpeg は Go 側で再エンコード) |
| `json`         | `application/json` | `lowlighter/metrics` と同じ構造                        |
| `markdown`     | `text/markdown`    | リンク付き markdown、per-plugin SVG を埋め込む (後述)  |

JSON 出力は採用済み plugin について `lowlighter/metrics` と **同じ構造** ですが、バイト互換ではありません。
一部の upstream フィールドがなく、いくつかの追加フィールドがあり、GitHub が返せなかった件数は `NaN` ではなく `0` になります。
SVG 出力は **DOM 構造が同等** です。要素 / 属性 / class の構造は `lowlighter/metrics` と一致しますが、
動的な文字列 (バージョンフッター、生成タイムスタンプ) は異なります。

### プロフィール README

デフォルトの出力モードでは、有効化した plugin ごとに 1 枚の SVG を `output_dir` (デフォルト `./metrics-renders/`) に書き出します。
プラグイン単位の SVG を埋め込むことでプロフィール README を作成できます。

```markdown
<img src="metrics-renders/header.svg" width="100%">

<img src="metrics-renders/languages.svg" align="left" width="48%">
<img src="metrics-renders/stars.svg" align="right" width="48%">

<br clear="both">

<img src="metrics-renders/activity.svg" width="100%">
```

### リンク付き README (`config_output: markdown`)

GitHub は SVG を `<img>` で表示するため、カード内はクリックできません。
`config_output: markdown` はリンクが機能する README のセクションを書き出します。`notable` は表として描画され、各リポジトリからそのリポジトリでのあなたのコミット・プルリクエスト・Issue へリンクします。`repositories` は注目リポジトリを一覧し、各リポジトリのスター・フォーク・Issue・プルリクエストへリンクします。`activity` は最近のイベントを一覧し、関係するプルリクエスト・Issue・ブランチ・リポジトリへリンクします。非公開リポジトリのイベントにはリンクを付けません。
markdown 形式を持たないプラグインは、通常どおり `output_dir` に書き出した per-plugin SVG として埋め込まれます。

README のセクションを置きたい位置にマーカーを書き、`markdown` (テンプレート) と `filename` (出力) の両方にそのファイルを指定します。
実行ごとにマーカーの間だけが置き換わり、ファイルの他の部分は残ります。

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
# その後、README.md と metrics-renders/ を通常のコミットステップでコミットする
```

per-plugin モードは複数のファイルを書き出すため、`output_action` は `none` にし、後続のステップでコミットします。
`combined: yes` では action が markdown ファイルをコミットしますが、埋め込む SVG がないため、markdown 形式を持たないプラグインは省略されます。
詳しくは[Markdownの出力方法](docs/rendering.ja.md#7-markdown-出力)を参照してください。

### Agent Skill

本リポジトリには、コーディングエージェントが`github-metrics`でできることや使い方の案内、プラグインと出力形式(SVG・PNG・JPEG・Markdown・JSON・YAML)の選定、GitHub Actionsワークフローや`--config` YAMLの作成、CLI / Dockerによるカード生成や数値データの出力までを一貫して支援するための[Agent Skill](https://agentskills.io/)を[`skills/github-metrics`](skills/github-metrics/SKILL.md)として同梱しています。

`skills` CLIで導入するか、[`skills/github-metrics`](skills/github-metrics/SKILL.md)ディレクトリをエージェントのskillsディレクトリへ配置して利用します。

```sh
npx skills add mjun0812/github-metrics --skill github-metrics
```

スキルを導入すると、エージェントに要望を伝えるだけで設定作成と生成確認を進められます(例: 「`github-metrics`でheader・languages・activityのプロフィールカードを生成するワークフローを作って」)。

## `lowlighter/metrics` からの移行

1. `uses:` 行を差し替えます。

   ```diff
   - uses: lowlighter/metrics@v3.34
   + uses: mjun0812/github-metrics@v6
   ```

2. ワークフローを再実行します。未移植 plugin のゲートは `with:` ブロックに残ったままでも問題ありません。都合の良いタイミングで削除します。

3. 出力を比較します。JSON のキーは上記の差分を除いて一致するはずです。SVG は構造的に一致するはずです (差分を取る前に `xmllint --format` で整形します)。

[`docs/migration-to-go.ja.md`](docs/migration-to-go.ja.md) には、採用済み plugin と未移植 plugin、テンプレート、出力形式、1 行ロールバック手順を含む完全なマトリクスを記載しています。

## リリースの検証

すべてのリリースは GitHub Actions issuer に対して cosign keyless OIDC で署名されます。イメージマニフェストを検証するには次を実行します。

```sh
cosign verify ghcr.io/mjun0812/github-metrics:v6.0.0 \
  --certificate-identity-regexp \
    'https://github.com/mjun0812/github-metrics/.github/workflows/release.yml@refs/tags/v.*' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

GitHub Release に添付されるバイナリには、`SHA256SUMS` ファイルと成果物ごとの `.sig`、`.cert`、`.cosign.bundle` が付属します。
バイナリの検証には `cosign verify-blob` を使います。

```sh
cosign verify-blob metrics-cli_v6.0.0_linux_amd64 \
  --bundle metrics-cli_v6.0.0_linux_amd64.cosign.bundle \
  --certificate-identity-regexp \
    'https://github.com/mjun0812/github-metrics/.github/workflows/release.yml@refs/tags/v.*' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

## Contribute

バグ報告と pull request を歓迎します。PR を開く前に [`CONTRIBUTING.md`](CONTRIBUTING.md) の開発ワークフロー (ツールチェーン、hooks、テストカテゴリ) とプロジェクトのスコープ規律を必ず読んでください。未移植機能の一覧は [`docs/migration-to-go.ja.md`](docs/migration-to-go.ja.md) にあります。

## License

[MIT](LICENSE)。本プロジェクトは [lowlighter/metrics](https://github.com/lowlighter/metrics) (MIT ライセンス) から派生した Go 再実装です。MIT ライセンス条項に従い、`lowlighter/metrics` の帰属表示を保持しています。

GitHub Octicons のアセット (`assets/octicons/` 以下) は GitHub, Inc. による MIT ライセンス下のもので、`//go:embed` 経由で埋め込んでいます。
