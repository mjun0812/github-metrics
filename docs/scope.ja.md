# 採用スコープと決定事項

本プロジェクトは [`lowlighter/metrics`](https://github.com/lowlighter/metrics) (Node.js / EJS) の **subset** のみを Go に移植したものである。本書は「何を採用し、何を採用しなかったか」の確定した決定事項を記録する。CLAUDE.md はこの文書を採用判断の source of truth として参照する。

新機能に着手する前に、対象が採用スコープに含まれるかを必ず本書で確認すること。採用外機能の混入は `tests/compliance/compliance_test.go` が CI で検出する ([§4](#4-compliance-ゲート) 参照)。

---

## 1. 起動形態

- **GitHub Action** と **CLI** の 2 形態のみ採用。
- **Web インスタンスは不採用** ([§3.1](#31-web-インスタンス-旧-m5))。

単一バイナリ (`cmd/metrics-cli`) が Action と CLI の両方を兼ねる。

## 2. 採用プラグイン

共有データ取得は `internal/dataprovider` の lazy / memoized Provider に集約されており、各プラグインはそこからユーザー / リポジトリのデータを読む。

### 2.1 基盤プラグイン (常設 / ギャラリー対象外)

| slug   | 役割                                                                                                     |
| ------ | -------------------------------------------------------------------------------------------------------- |
| `core` | 設定 (`config_*`) の注入と、各プラグインの並列実行ランナー                                               |
| `base` | activity+community / repositories のサマリーパネル。`dataprovider` からのみ読む opt-in プラグイン (#625) |

> 旧 `base` プラグイン (共有データ取得を兼ねていたもの) は #605 で解体され、データ取得は `dataprovider` に、識別カードは `header` プラグイン (#602) に、サマリーパネルは #625 で再導入された現行 `base` に分離された。

### 2.2 ユーザー可視プラグイン (21)

README ギャラリーと `docs/plugins/*.md` に対応する 21 プラグイン。うち 19 は upstream のプラグインの移植:

`header`, `languages` (`recent` / `indepth` サブモード付き), `activity`, `achievements`, `repositories`, `isocalendar`, `calendar`, `habits`, `stars`, `people`, `notable`, `contributors`, `reactions`, `sponsors`, `sponsorships`, `stargazers`, `traffic`, `topics`, `starlists`

残る 2 つは upstream に対応のない、このプロジェクト独自のプラグイン: `effort` (アカウントのリポジトリの開発工数の見積もり) と `releases` (リポジトリのリリースに添付されたアセットのダウンロード数)。

`achievements` には upstream にないアチーブメントが 1 つある: ユーザーがクレジットされたセキュリティアドバイザリを数える Defender。

`header` は識別情報カード (アバター / 名前 / 統計) を描画する opt-in プラグイン。SVG 埋め込み時に個別に含める / 除外できる (#602)。

各プラグインの入出力 / 必要スコープは [`docs/plugins/`](plugins/) の自動生成ページを参照。データ取得方法 (REST / GraphQL / HTML スクレイピング / ローカル計算) の一覧は [`github-api-data-sources.md`](github-api-data-sources.ja.md) を参照。

> `projects` プラグインは一度採用されたが、未使用のため #670 で廃止した。

### 2.3 Markdown 出力

`config_output: markdown` を `classic` テンプレートの出力形式として採用する。目的はリンクである。GitHub は SVG を `<img>` で表示するためカード内のリンクはクリックできないが、README の markdown 中のリンクはクリックできる。

- 出力は GitHub-flavored markdown で、インライン HTML は GitHub のサニタイザが残すもの (`<a>`, `<img>`, `<table>`, `<sub>` など) に限る。`<map>`、`data:` URI、スタイルは使わない。
- markdown partial (`internal/markdown`) を登録したプラグインはリンク付きの markdown で描画される。`notable` は各リポジトリから描画対象ユーザーのそのリポジトリでのコミット・プルリクエスト・Issue へリンクし、`repositories` はカードに表示するリポジトリを一覧して、各リポジトリのスター・フォーク・Issue・プルリクエストへリンクする。`activity` はイベントを一覧し、リポジトリ、Issue・プルリクエスト、作成した ref、フォーク先へリンクする。非公開リポジトリのイベントは動詞とリポジトリ名だけをリンクなしで出す。
- それ以外の有効なプラグインは SVG を `<img>` で埋め込む (`markdown` テンプレートを使うときはマーカーのあるセクションだけ)。per-plugin モードでは `output_dir` の per-plugin SVG を使う。combined モードでは upstream と同じく `markdown_cache` (既定値 `.cache`、markdown ファイルからの相対パス) に SVG を書き出し、committer は markdown ファイルとそれらの SVG を1つのコミットでコミットする。
- `markdown` 入力はローカルのテンプレートファイルを任意で指定する。その中の `<!-- github-metrics:<slug> -->` マーカー、または `:start` / `:end` の組がそのセクションに置き換わる。生成したセクションは組のマーカーを残すため、出力を次回のテンプレートとして使える。
- upstream の EJS markdown テンプレート、`embed()`、リモートのテンプレート URL、`markdown-pdf` は引き続き不採用 ([§3.3](#33-その他の不採用))。

### 2.4 WASM プラグイン

採用プラグイン以外のセクションは WASM プラグインで追加する: ワークフローが `plugins_wasm` に並べた WebAssembly モジュールで、ファイルアクセスのないサンドボックスで動く ([wasm-plugins.md](wasm-plugins.ja.md))。この機能は実験的で、インターフェースは予告なくどのリリースでも変更・破壊・削除されることがある。§3.3 の community プラグインの安全性の懸念に応えるもので、モジュールは JSON 出力が持つデータと自身に限定された入力だけを読み、ホストが検査するマークアップを返す。取得されることのないローカルファイルである。

- モジュールは JSON 出力のエンベロープに bio・リポジトリ一覧・取得済みイベントを加えたものと、自身の入力の `inputs` オブジェクトを受け取る。GitHub のデータは取得せず、組み込みプラグインが取得する。
- モジュールがネットワークにアクセスできるのは、マニフェストでホストを宣言した場合だけで、そのホストに限られる: トークンなしの HTTPS GET を、build の間だけ。ワークフローが `plugins_wasm_network` (既定は無効) でそのアクセスを許可し、ホストはドキュメント・`metrics-cli --wasm-info`・実行ログに示される。そのようなモジュールのエンベロープにはプライベートリポジトリの名前・非公開イベント・組み込みプラグインの結果・エラーが含まれず、入力は自身のものだけになる。
- モジュールがプライベートリポジトリのデータを受け取るのは、ワークフローが `plugins_wasm_private` (既定は無効) を設定し、ホストを宣言していない場合だけ。それ以外は公開データだけのエンベロープと自身の入力だけを受け取る。モジュールが受け取る入力は、自身の入力 (`plugin_<slug>` と `plugin_<slug>_*`) と、プライベートなデータを受け取る場合は `metadata.yml` が宣言する入力からすべてのトークンと `plugins_wasm` を除いたものだけ。GitHub のトークンや、他の WASM プラグインの入力 (その API トークンなど) は見えない。
- `plugins_wasm`・`plugins_wasm_network`・`plugins_wasm_private` はワークフロー専用: `config` 入力が指すファイルからは設定できず、チェックアウト内のファイルが実行するモジュールを選んだり、ネットワークへのアクセスやプライベートなデータを許可したりすることはできない。
- 外部サービスを必要とするプラグイン (§3.2) は組み込みプラグインとしては引き続き不採用。そのサービスのホストを宣言した WASM プラグインなら呼び出せる。
- `wasm/plugins` の WASM プラグインはインターフェースのデモであり、サポート対象のプラグインではない: リリースにモジュールは含まれない。必要なユーザーはソースを自分のリポジトリにコピーしてビルドする。このリポジトリへの帰属表示があるとありがたい。

§3.2 と §3.3 の upstream プラグインを組み込みにしない理由の一部は WASM プラグインにある: 必要なユーザーは WASM プラグインとして作れるため、その保守をこのプロジェクトの外に置ける。リポジトリには 2 つのデモがある: upstream の同名プラグインを移植し、エンベロープだけを使う `introduction` (`wasm/plugins/introduction`) と、deps.dev API を呼んでアカウントのリポジトリから公開されたパッケージを表示する `depsdev` (`wasm/plugins/depsdev`)。

### 2.5 日付・時刻ロケール

`config_locale_datetime` は upstream にない入力だが採用する。upstream はすべての日付と時刻を固定の英語 (`Intl.DateTimeFormat("en-GB")`, `toDateString()`) で書く。BCP 47 タグを受け取り、`internal/locale` の最も近いロケールに一致させる。パターンと月・曜日名は `github.com/go-playground/locales` の CLDR データ。既定値 `en-001` (国際英語, `6 Oct 2024`, `2:00 pm`) が upstream のカードごとの英語書式を置き換える。

- 変わるのは日付と時刻の書き方であり、カードの言語ではない。ラベルや相対表記 ("3 days ago") は英語のまま。
- 数値 (小数点, パーセント, 通貨) は対象外。数値用のロケールは別の入力とする。
- SVG の `<text>` には bidi レイアウトがないため、左から右へ書くロケールのみ提供する。PNG / JPEG 出力が描けるのはラスタライザのフォントが対応する文字のみ。Docker イメージには Liberation (ラテン, ギリシャ, キリル) と Noto CJK が入っているが、タイ語のフォントはない。

## 3. 採用しなかった機能 (実装禁止)

### 3.1 Web インスタンス (旧 M5)

HTTP サーバ / OAuth / Insights HTML / rate limiter / control endpoint など、HTTP でメトリクスを公開する機能一式。

**不採用の理由**: 運用コストが高く、README バッジ運用には不要と判断した (Action と CLI で目的を満たせる)。

`internal/templates/` に `terminal` / `markdown` などのテンプレートを追加することも、この決定に抵触するため禁止 (`TestCompliance_M7_TemplateInvariant` が gating)。classic テンプレートの `markdown` 出力形式 ([§2.3](#23-markdown-出力)) はテンプレートではなく、テンプレートを追加しない。

### 3.2 ソーシャル / 外部 API プラグイン (旧 M8)

ユーザーが外部サービスのトークン / 鍵を用意する必要があるプラグイン群。全数不採用:

`wakatime`, `pagespeed`, `posts`, `rss`, `stackoverflow`, `leetcode`, `anilist`, `music`, `steam`, `tweets`,
`crypto`, `nightscout`, `stock`, `chess`, `splatoon`, `fortune`, `poopmap`, `screenshot`, `16personalities`

**不採用の理由**: 外部サービス依存が増えメンテナンスコストに見合わない。GitHub データを扱う本来の目的から外れる。必要なユーザーは WASM プラグインとして作れる ([§2.4](#24-wasm-プラグイン))。

### 3.3 その他の不採用

以下の upstream プラグインが必要なユーザーは、リポジトリの `introduction` デモと同じく WASM プラグインとして作れる ([§2.4](#24-wasm-プラグイン))。ただし必要なデータがエンベロープにあるか、GitHub の認証情報なしに宣言したホストから得られる範囲に限る。プライベートなソースに対する `code` のように、エンベロープにないプライベートな GitHub データを読むプラグインは、この方法では作れない。

| 機能                                                                                         | 不採用の理由                                                                    |
| -------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------- |
| `lines` / `gists` / `followup` / `discussions` / `skyline` / `support` プラグイン            | 必要性が低い、API レート消費が大きい、または `lowlighter/metrics` で deprecated |
| `code` プラグイン                                                                            | プライベートコード漏洩リスク                                                    |
| EJS markdown テンプレート / Markdown-PDF 出力                                                | テンプレート内でのコード実行、PDF 化はブラウザ依存を再導入する                  |
| community プラグイン / テンプレートの動的取得 (WASM プラグイン: [§2.4](#24-wasm-プラグイン)) | 安全性 / メンテナンスコスト                                                     |
| SVGO 相当の SVG 最適化                                                                       | CSS purge + XML 整形で十分                                                      |

採用する出力形式は **SVG / PNG / JPEG / JSON / YAML / Markdown** のみ (YAML は JSON データダンプを YAML で書き直したもの。Markdown: [§2.3](#23-markdown-出力))。詳細は [`rendering.md`](rendering.ja.md) を参照。

## 4. compliance ゲート

以下の自動テストが採用スコープを CI で強制する。落ちた場合は採用外機能が混入した合図であり、即対処する:

- `TestCompliance_M4_AdoptedPlugins`: `internal/plugins/` のディレクトリ集合が採用プラグイン一覧と厳密一致すること。
- `TestNoUnadoptedPluginReference`: 不採用プラグイン slug が production code (コメントを除く) に混入していないこと。
- `TestCompliance_M7_TemplateInvariant`: `internal/templates/` が `classic` / `repository` のみであること (Markdown 出力は `classic` の形式であり、テンプレートではない)。
- `TestCompliance_DocsPluginPagesMatchAdoptedSet`: `docs/plugins/*.md` がユーザー可視 21 プラグインと一致すること。
- `TestNoRemovedSentinelComments`: `// removed:` 系の削除履歴コメントを書かないこと。

## 5. 完了履歴

| マイルストン | 内容                                                                                                                                                      | リリース            |
| ------------ | --------------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------- |
| M1–M10       | `lowlighter/metrics` からの Go 移植 MVP (基盤 → classic / JSON → レンダリング → 19 プラグイン → Action/CLI → repository テンプレート → テスト基盤 → 配布) | v1.0.0 (2026-05-18) |
| #409         | chromedp / Chromium を排除し、native SVG + resvg のブラウザレスなレンダリングへ全面移行                                                                   | v4.0.0 (2026-07-09) |

移植フェーズの当初順序は `M1 → M2 → M3 → M4 → M6 → M7 → M9 → M10` (M5 / M8 は不採用のため欠番)。#409 の意思決定ログは issue #409 と sub issue #682–#695 に記録されている。
