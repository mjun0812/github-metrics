<!-- AUTOGEN_START: title-and-description -->
# プラグイン: core

カードの生成と公開に共通する設定を管理し、各プラグインを並列に実行します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

このプラグインは単独の SVG を出力しません。以下の入力設定を参照してください。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="token"></a>`token` | GitHub ActionsでAPI認証に使う個人アクセストークンです。 | — | yes | token |
| <a id="user"></a>`user` | 表示対象のユーザー名または組織名です。省略するとトークンの所有者を使い、取得できない場合はリポジトリの所有者を使います。 | — | no | string |
| <a id="repo"></a>`repo` | 表示対象のリポジトリ名です。 | — | no | string |
| <a id="config"></a>`config` | チェックアウトしたワークスペース内のYAML設定ファイルを指定します。CLIの`--config`と同じ形式です。 | — | no | string |
| <a id="committer_token"></a>`committer_token` | 生成結果のコミットに使うGitHubトークンです。(**未実装**) | `${{ github.token }}` | no | token |
| <a id="committer_branch"></a>`committer_branch` | 生成結果を反映するブランチです。 | — | no | string |
| <a id="committer_message"></a>`committer_message` | 生成結果を保存するときのコミットメッセージです。 | `Update ${filename} - [Skip GitHub Action]` | no | string |
| <a id="committer_author"></a>`committer_author` | コミットの著者名です。 | `metrics[bot]` | no | string |
| <a id="committer_email"></a>`committer_email` | コミットの著者のメールアドレスです。 | `metrics@noreply.localhost` | no | string |
| <a id="committer_gist"></a>`committer_gist` | 出力先のGistのIDです。(**未実装**) | — | no | string |
| <a id="filename"></a>`filename` | 出力ファイルのパスです。拡張子の`*`は出力形式に応じて置き換わります。 | `github-metrics.*` | no | string |
| <a id="output_dir"></a>`output_dir` | プラグイン別に生成するSVGの保存先ディレクトリです。 | `./metrics-renders/` | no | string |
| <a id="combined"></a>`combined` | 複数のプラグインの出力を1ファイルにまとめます。 | `no` | no | boolean |
| <a id="markdown"></a>`markdown` | Markdown出力に使うローカルのテンプレートファイルです。 | `TEMPLATE.md` | no | string |
| <a id="markdown_cache"></a>`markdown_cache` | Markdownのキャッシュを保存するパスです。<br><br>combined モードの [`config_output: markdown`](core.md#config_output) で使います。markdown 形式を持たないプラグインは SVG を `<markdown_cache>/<plugin>.svg` に書き出し、`<img>` で埋め込みます。パスは [`filename`](core.md#filename) のディレクトリ (`filename` が `-` のときは出力ディレクトリ) からの相対パスで、その外や `.git` ディレクトリの中は指定できません。[`markdown`](core.md#markdown) テンプレートを使うと、マーカーのあるセクションだけを埋め込みます。<br><br>[`output_action`](core.md#output_action) がコミットするとき、SVG は markdown ファイルと同じ1つのコミットでコミットされます。`output_action: none` ではワークスペースに書き出すだけです。per-plugin モードでは SVG は [`output_dir`](core.md#output_dir) に書き出します。 | `.cache` | no | string |
| <a id="output_action"></a>`output_action` | 生成後の処理を指定します。`none`はファイルへの書き出しだけを行います。 | `commit` | no | string (値: `none`, `commit`, `pull-request`, `pull-request-merge`, `pull-request-squash`, `pull-request-rebase`) |
| <a id="output_condition"></a>`output_condition` | 生成結果を反映する条件を指定します。 | `always` | no | string (値: `always`, `data-changed`) |
| <a id="optimize"></a>`optimize` | 出力に適用する最適化処理を選びます。 | `css, xml` | no | array (値: `css`, `xml`) |
| <a id="setup_community_templates"></a>`setup_community_templates` | セットアップするコミュニティテンプレートを指定します。(**未実装**) | — | no | array |
| <a id="template"></a>`template` | カードのテンプレートを選択します。 | `classic` | no | string |
| <a id="query"></a>`query` | クエリパラメーターを指定します。 | `{}` | no | json |
| <a id="extras_css"></a>`extras_css` | テンプレートに追加するCSSです。(**未実装**) | — | no | string |
| <a id="extras_js"></a>`extras_js` | レンダリング時に実行する追加のJavaScriptです。(**未実装**) | — | no | string |
| <a id="github_api_rest"></a>`github_api_rest` | GitHub REST APIの接続先です。 | `https://api.github.com` | no | string |
| <a id="github_api_graphql"></a>`github_api_graphql` | GitHub GraphQL APIの接続先です。 | `https://api.github.com` | no | string |
| <a id="config_timezone"></a>`config_timezone` | 日付の表示に使うタイムゾーンです。<br><br>未設定の場合、ユーザーのメトリクスは GitHub プロフィールのローカル時刻の横に表示される UTC オフセットを使います (夏時間の切り替えはありません)。プロフィールページは全プラグインのデータ取得後に読み取ります。Organization、リポジトリ、タイムゾーンを表示していないプロフィール、[`github_api_rest`](core.ja.md#github_api_rest) か [`github_api_graphql`](core.ja.md#github_api_graphql) が GitHub Enterprise Server を指す実行では UTC を使います。ページの取得に失敗した場合も UTC になり、日付や habits のチャートが変わるため、プロフィールのオフセットを使った実行では `config_timezone` の設定を勧める警告をログに出します。この検出と警告を無効にするには `UTC` を設定します。<br><br>[タイムゾーン名の一覧](https://en.wikipedia.org/wiki/List_of_tz_database_time_zones)の名前か、`UTC+05:30` のような固定オフセット (`UTC-12:00` から `UTC+14:00` まで) を指定します。1 時間単位でないプロフィールのオフセットには、警告がこの形式を提案します。 | — | no | string |
| <a id="config_locale_datetime"></a>`config_locale_datetime` | 日付と時刻の表示に使うロケールです。 | `en-001` | no | string |
| <a id="config_order"></a>`config_order` | プラグインの表示順を指定します。(**未実装**) | — | no | array |
| <a id="config_twemoji"></a>`config_twemoji` | 絵文字にTwemojiを使います。(**未実装**) | `no` | no | boolean |
| <a id="config_gemoji"></a>`config_gemoji` | GitHub独自の絵文字を使います。(**未実装**) | `yes` | no | boolean |
| <a id="config_octicon"></a>`config_octicon` | GitHubのOcticonsを使います。(**未実装**) | `no` | no | boolean |
| <a id="config_display"></a>`config_display` | 画像の表示幅を指定します。 | `regular` | no | string (値: `regular`) |
| <a id="config_animations"></a>`config_animations` | CSSアニメーションを有効にします。 | `yes` | no | boolean |
| <a id="config_base64"></a>`config_base64` | 画像をBase64に変換して埋め込みます。 | `yes` | no | boolean |
| <a id="config_padding"></a>`config_padding` | 出力の周囲に余白を追加します。 | `0` | no | string |
| <a id="config_rate_limit_guard"></a>`config_rate_limit_guard` | 起動時にGitHub APIの利用枠の残量を確認します。 | `off` | no | string (値: `off`, `fail`, `wait`) |
| <a id="config_output"></a>`config_output` | 出力形式を選びます。`classic`ではSVG、PNG、JPEG、JSON、YAML、Markdownを使えます。 | `auto` | no | string (値: `auto`, `svg`, `png`, `jpeg`, `json`, `yaml`, `markdown`) |
| <a id="retries"></a>`retries` | レンダリング失敗時の再試行回数です。 | `3` | no | number (1–10) |
| <a id="retries_delay"></a>`retries_delay` | レンダリングを再試行するまでの待ち時間（秒）です。 | `300` | no | number (0–3600; 0: なし) |
| <a id="retries_output_action"></a>`retries_output_action` | 生成結果の公開に失敗したときの再試行回数です。 | `5` | no | number (1–10) |
| <a id="retries_delay_output_action"></a>`retries_delay_output_action` | 公開を再試行するまでの待ち時間（秒）です。 | `120` | no | number (0–3600; 0: なし) |
| <a id="clean_workflows"></a>`clean_workflows` | 過去のワークフローのジョブを削除します。(**未実装**) | — | no | array (値: `cancelled`, `failure`, `success`, `skipped`, `startup_failure`, `timed_out`, `all`) |
| <a id="delay"></a>`delay` | ジョブの開始を遅らせます。(**未実装**) | `0` | no | number (0–3600; 0: なし) |
| <a id="quota_required_rest"></a>`quota_required_rest` | 実行に必要なREST APIの残りリクエスト数です。(**未実装**) | `200` | no | number (0–5000; 0: なし) |
| <a id="quota_required_graphql"></a>`quota_required_graphql` | 実行に必要なGraphQL APIの残りポイント数です。(**未実装**) | `200` | no | number (0–5000; 0: なし) |
| <a id="quota_required_search"></a>`quota_required_search` | 実行に必要な検索APIの残りリクエスト数です。(**未実装**) | `0` | no | number (0–30; 0: なし) |
| <a id="notice_releases"></a>`notice_releases` | 新しいリリースを通知します。 | `yes` | no | boolean |
| <a id="repositories_private"></a>`repositories_private` | 非公開リポジトリを表示する（`show`）、名前を伏せて集計する（`hide`）、集計から除外する（`exclude`）のいずれかを選びます。 | `hide` | no | string (値: `show`, `hide`, `exclude`) |
| <a id="repositories_skipped"></a>`repositories_skipped` | 各プラグインで共通して除外するリポジトリを指定します。 | — | no | array |
| <a id="users_ignored"></a>`users_ignored` | 各プラグインで共通して除外するユーザーを指定します。 | `github-actions[bot], dependabot[bot], dependabot-preview[bot], actions-user, action@github.com` | no | array |
| <a id="commits_authoring"></a>`commits_authoring` | コミットの作成に使った識別子です。過去に使った名前、姓、ユーザー名、メールアドレスを指定すると、一部のプラグインでコミットの所有者を判定できます。 | `.user.login` | no | array |
| <a id="use_prebuilt_image"></a>`use_prebuilt_image` | ビルド済みのDockerイメージを使います。(**未実装**) | `yes` | no | boolean |
| <a id="plugins_wasm"></a>`plugins_wasm` | WASMプラグインのモジュールのパスを、作業ディレクトリからの相対パスでカンマ区切りで指定します。 | — | no | array |
| <a id="plugins_wasm_network"></a>`plugins_wasm_network` | 有効にすると、各モジュールはマニフェストで宣言したホストにだけ HTTPS GET リクエストを送れます。モックデータの実行では、有効でもすべてのリクエストが拒否されます。無効のとき、ホストを宣言したモジュールは実行されますが、リクエストはすべて拒否され、警告が記録されます。ワークフローでのみ設定でき、`config` 入力のファイルでは設定できません。 | `no` | no | boolean |
| <a id="plugins_wasm_private"></a>`plugins_wasm_private` | 有効にすると、ホストを宣言していないモジュールに完全なエンベロープ (プライベートリポジトリ・非公開イベント・組み込みプラグインの結果・エラー) と、組み込みプラグインが宣言する入力 (トークンと `plugins_wasm` を除く) を渡します。無効のとき、すべてのモジュールはプライベートリポジトリの名前・非公開イベント・組み込みプラグインの結果・エラーを含まないエンベロープと、自身の `plugin_<slug>*` 入力だけを受け取ります。ホストを宣言したモジュールは、送信できてしまうため、常にプライベートなデータを受け取りません。ワークフローでのみ設定でき、`config` 入力のファイルでは設定できません。 | `no` | no | boolean |
| <a id="plugins_errors_fatal"></a>`plugins_errors_fatal` | プラグインでエラーが発生した場合に、実行全体を失敗として扱います。 | `no` | no | boolean |
| <a id="debug"></a>`debug` | デバッグモードを有効にします。(**未実装**) | `no` | no | boolean |
| <a id="verify"></a>`verify` | SVGの妥当性を検証します。(**未実装**) | `no` | no | boolean |
| <a id="debug_flags"></a>`debug_flags` | デバッグ用のフラグを指定します。(**未実装**) | — | no | array |
| <a id="debug_print"></a>`debug_print` | 出力をコンソールに表示します。(**未実装**) | `no` | no | boolean |
| <a id="dryrun"></a>`dryrun` | ファイルへの書き込みと公開を省き、生成処理を試します。 | `no` | no | boolean |
| <a id="experimental_features"></a>`experimental_features` | 有効にする実験的機能を指定します。(**未実装**) | — | no | array (値: `--optimize-svg`) |
| <a id="use_mocked_data"></a>`use_mocked_data` | 実際のAPIを呼び出さずにテスト用データを使います。 | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    template: classic
    config_timezone: Asia/Tokyo
    config_output: svg
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --template classic \
  --output svg --filename github-metrics.svg \
  --plugin config_timezone=Asia/Tokyo
```
<!-- AUTOGEN_END: usage-snippet -->

## 前提条件

`core`は単独の視覚出力を持たず、このページはその入力設定を記載するためのものです。テンプレート選択・タイムゾーン・アニメーション・出力形式などのグローバル設定の解析と、他のすべてのプラグインを駆動する並列プラグインランナーを実装しています。APIスコープや描画上の前提はありません。ただし、他のすべてのプラグインは`core`が`data.Config`を構築済みであることを前提に動作します。

## 関連する入力

次の設定も単独ではSVGを生成しません。各項目の詳細は、それぞれの定義ファイルを参照してください。

- **`chrome_*`**([`assets/plugins/chrome/metadata.yml`](../../assets/plugins/chrome/metadata.yml))ではカードの各セクションの表示を切り替えます。対象は`chrome_header`、`chrome_activity`、`chrome_community`、`chrome_repositories`、`chrome_metadata`、`chrome_introduction`の6項目です。
- **`plugin_<slug>`と`plugin_<slug>_<opt>`** は各プラグインの`assets/plugins/<slug>/metadata.yml`で定義しています。使い方は`docs/plugins/<slug>.ja.md`を参照してください。

## 入力の優先順位(v3.0)

[v3.0での実行モード統合](https://github.com/mjun0812/github-metrics/issues/646)以降、CLIとGitHub Actionsは次の順に設定を読み込みます。同じ項目を複数回指定すると、後の値が優先されます。

1. **環境変数**。GitHub Actionsのランナーが`with:`の各キーに対して渡す`INPUT_<UPPER>`と、JSONオブジェクトを格納する`INPUTS`を読み込みます。
2. **設定ファイル**。`--config <path>.yaml`で指定したファイルを使います。省略した場合は[`config`](#config)で指定したファイルを使います。`plugins:`、`config:`、`committer:`の下にある項目は、それぞれ`plugin_*`、`config_*`、`committer_*`に展開します。
3. **CLIフラグ**。`--user`、`--template`、`--plugin key=value`などの指定を最優先します。

未指定の項目には`metadata.yml`の既定値を使います。これは`action.yml`がランナーに渡す値と同じです。数値が設定表の範囲を外れる場合は上限または下限に調整し、ログに警告を出します。`retries_delay`と`retries_delay_output_action`(秒)、languagesの解析タイムアウト(分)には、`90s`、`5m`、`1h`などの単位付きの値も指定できます。適用する範囲は同じです。

ランナーはワークフローで省略した項目にも既定値を`INPUT_<UPPER>`として渡します。`plugin_base`と`chrome_*`では、既定値と同じ環境変数を無視します。これにより、`chrome_*`を指定せずに`plugin_base: yes`で各セクションを表示できます。`with:`で`chrome_*`に`no`を指定しても省略した場合と同じ扱いになるため、明示的に無効にするには`INPUTS`または`--plugin`を使ってください。

トークンにはまず`inputs["token"]`(`INPUT_TOKEN`)を使い、未指定なら環境変数`GITHUB_TOKEN`を使います。ランナーの入力は共通の処理で読み込むため、v3.0以降は`GITHUB_ACTIONS=true`で実行モードを切り替えません。ローカルで環境変数の読み込みを省くには`--no-env`を指定してください。

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/core/metadata.yml`](../../assets/plugins/core/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization, repository
