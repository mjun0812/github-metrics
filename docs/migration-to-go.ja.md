# lowlighter/metrics から github-metrics (Go 移植) への移行ガイド

**対象バージョン**: `mjun0812/github-metrics` latest
**最終更新**: 2026-05-24

## 1. 概要

本プロジェクトは [`lowlighter/metrics`](https://github.com/lowlighter/metrics)
を Go に移植したものである。`lowlighter/metrics` の全機能を網羅するのではなく、
よく使われる **21 plugin + 2 template + 4 出力形式** に絞った subset
を提供している。

**このガイドの対象読者**: 現在 `lowlighter/metrics` を
使用しており、Go 移植版への移行を検討している方。

**移行コストの大前提**:

- **入力互換性**: サポート対象の `with:` input 名 / 既定値 / 型は
  `lowlighter/metrics` と完全互換 (`uses:` 行だけを差し替えれば動作する)。
- **出力互換性**: JSON は `lowlighter/metrics` と同じ構造 (バイト単位ではない: 一部の
  upstream フィールドがなく、いくつかの追加フィールドがあり、GitHub が返せなかった
  件数は `NaN` ではなく `0`)、SVG は **DOM 構造単位** で
  `lowlighter/metrics` と同等である (バージョン文字列 / 生成時刻の差分は許容)。

## 2. サポート対象機能

### 2.1 Plugin (21)

すべての plugin は GitHub の API トークンと通常の HTTP 取得だけで
動作する。`topics` / `starlists` は `lowlighter/metrics` では Headless Chromium で
ページをスクレイプするが、本移植では `topics` は goquery による HTML パース、
`starlists` は GraphQL API (`user.lists`) に置き換えているためブラウザは不要である。

| 名前         | `lowlighter/metrics` slug | 注記                                            |
| ------------ | ------------------------- | ----------------------------------------------- |
| header       | -                         | プロファイル ID カード (アバター / 名前 / 統計) |
| base         | base                      | プロファイル基本情報 (内部使用)                 |
| core         | core                      | 設定注入 + 並列実行 (内部使用)                  |
| languages    | languages                 | `recent` / `indepth` サブモード対応             |
| activity     | activity                  |                                                 |
| achievements | achievements              |                                                 |
| repositories | repositories              | Featured / Pinned / Starred / Random            |
| isocalendar  | isocalendar               | 3D 等尺カレンダー                               |
| calendar     | calendar                  | 多年カレンダー                                  |
| habits       | habits                    | 曜日 / 時間帯傾向                               |
| stars        | stars                     | 最近スターしたリポジトリ                        |
| people       | people                    | フォロワー / フォロイング                       |
| notable      | notable                   |                                                 |
| contributors | contributors              | repository テンプレート向け                     |
| reactions    | reactions                 | リアクション集計                                |
| sponsors     | sponsors                  | (`read:user` / `read:org` 必要)                 |
| sponsorships | sponsorships              | (`read:user` / `read:org` 必要)                 |
| stargazers   | stargazers                | 累積 star チャート                              |
| traffic      | traffic                   | 閲覧数 (`repo` 必要)                            |
| topics       | topics                    | HTML スクレイプ (goquery)                       |
| starlists    | starlists                 | GraphQL (`user.lists`)                          |

### 2.2 Template (2)

| 名前       | 注記                                                      |
| ---------- | --------------------------------------------------------- |
| classic    | ユーザー / 組織向けのデフォルトテンプレート               |
| repository | リポジトリ単体メトリクス (`--user <owner> --repo <name>`) |

### 2.3 出力形式 (4)

| 形式 | CLI flag        | 備考                                  |
| ---- | --------------- | ------------------------------------- |
| SVG  | `--output svg`  | デフォルト                            |
| JSON | `--output json` | `lowlighter/metrics` と同じ構造       |
| PNG  | `--output png`  | resvg でネイティブ SVG をラスタライズ |
| JPEG | `--output jpeg` | resvg PNG を Go で JPEG 再エンコード  |

> **レンダリングにブラウザは不要である。**
> `lowlighter/metrics` は最終 SVG の高さ計測と PNG/JPEG 出力に Headless Chromium
> (puppeteer) を使うが、本移植では高さを Go 側のフォントメトリクスで
> 計算し、PNG/JPEG は [resvg](https://github.com/linebender/resvg) で
> ラスタライズする。この結果 chromium を Docker image から外し、
> distro のパッケージ更新でブラウザが起動しなくなる障害クラスを
> 構造的に排除した (経緯は
> [#409](https://github.com/mjun0812/github-metrics/issues/409))。

## 3. 未対応機能一覧

下記は本 Go 移植では **実装されていない**。`lowlighter/metrics` で動作している
機能がここに含まれる場合、移行は推奨しない。

### 3.1 Runtime / Mode

| 種別 | 名前                  | 不採用理由                                 |
| ---- | --------------------- | ------------------------------------------ |
| Mode | Web インスタンス      | 運用コスト過大 (Action / CLI のみサポート) |
| Mode | OAuth / Insights HTML | Web インスタンス前提 (上記とともに不採用)  |

### 3.2 Template (community 系)

| 名前      | 不採用理由                |
| --------- | ------------------------- |
| terminal  | 互換性価値 low、用途特殊  |
| markdown  | Markdown / PDF 出力と一体 |
| community | community 拡張機構未採用  |

### 3.3 GitHub data 系 plugin (6)

| slug        | 不採用理由                               |
| ----------- | ---------------------------------------- |
| lines       | REST stats を多用するため負荷大          |
| gists       | 優先度低                                 |
| followup    | 優先度低                                 |
| discussions | 優先度低                                 |
| skyline     | 3D city / skyline: 重く優先度低          |
| support     | `lowlighter/metrics` 終了済 (deprecated) |

### 3.4 community 拡張 plugin (3)

| slug         | 不採用理由                                              |
| ------------ | ------------------------------------------------------- |
| code         | community 拡張機構経由                                  |
| introduction | WASM プラグイン ([wasm-plugins.md](wasm-plugins.ja.md)) |
| licenses     | community 拡張機構経由                                  |

### 3.5 ソーシャル / 外部 API 系 plugin (19)

| slug            | サイズ感 | 不採用理由 |
| --------------- | -------- | ---------- |
| anilist         | S        | 外部 API   |
| chess           | -        | community  |
| crypto          | -        | community  |
| fortune         | -        | community  |
| leetcode        | S        | 外部 API   |
| music           | L        | OAuth 複雑 |
| nightscout      | -        | community  |
| pagespeed       | S        | 外部 API   |
| poopmap         | -        | community  |
| posts           | S        | 外部 API   |
| rss             | S        | 任意 URL   |
| screenshot      | -        | community  |
| splatoon        | -        | community  |
| stackoverflow   | S        | 外部 API   |
| steam           | M        | 外部 API   |
| stock           | -        | community  |
| tweets          | -        | deprecated |
| wakatime        | M        | 外部 API   |
| 16personalities | -        | community  |

### 3.6 出力形式

| 名前     | 不採用理由                                                                                 |
| -------- | ------------------------------------------------------------------------------------------ |
| pdf      | `lowlighter/metrics` は Puppeteer でブラウザ描画するため、ブラウザ非依存の本移植では対象外 |
| markdown | community template と一体のため                                                            |

## 4. 入力互換性

- **サポート対象 input** ([サポート対象機能](#2-サポート対象機能)の plugin / template / output 関連入力)
  は `lowlighter/metrics` と **完全互換** である。key 名 / 既定値 / 型は同一。
- **未対応 input** ([未対応機能一覧](#3-未対応機能一覧)のプラグインの `plugin_<slug>` ゲートおよび
  付帯入力) は **silently no-op** である。ワークフローファイルは変更不要
  のままで動作し、未対応 plugin の出力だけが生成されない。
- **未知の input 名** は `lowlighter/metrics` と同じくエラーにしない。
- サポート対象 input の **不正な値** は、`lowlighter/metrics` と異なりエラーになる場合がある。
  - 数値の input に `many` のような数値として読めない文字列を渡すなど、型に合わない値では実行が失敗する。カンマ区切りのリストを
    1 行に 1 項目で書いた場合も同様である。
  - プラグインのドキュメントで値が列挙されている `string` の input は、それ以外の値では実行が失敗する。
    `array` の input は、それ以外の項目を警告とともに除外する。
  - 範囲外の数値は、警告とともに範囲内へ丸める。

### 4.1 動作例

下記の workflow は **そのまま** Go 移植版で動作する:

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: octocat
    plugin_languages: yes # 採用 → 出力に反映
    plugin_languages_limit: "5" # 採用 → 反映
    plugin_anilist: yes # 未対応 → silently no-op
    plugin_anilist_medias: anime # 未対応 → silently no-op
```

実行結果: SVG に languages パネルが描画され、anilist パネルは
含まれない。警告もエラーも発生しない。

## 5. 移行手順

### (任意) `migrate-from-lowlighter.sh` による自動化

`migrate-from-lowlighter.sh`を使うと、ワークフローの`uses:`行を自動で書き換えられる。
`--strip-unported`を指定すると、次の未対応プラグインの有効化設定と関連する入力も削除できる。

- [GitHubデータ系プラグイン](#33-github-data-系-plugin-6)
- [コミュニティ拡張プラグイン](#34-community-拡張-plugin-3)
- [ソーシャル・外部API系プラグイン](#35-ソーシャル--外部-api-系-plugin-19)

```bash
# 変更内容を差分プレビューする (ファイルは書き換えない)。
bash scripts/migrate-from-lowlighter.sh --dry-run

# 実際に書き換える。変更されたファイルごとに <file>.bak が作られる。
bash scripts/migrate-from-lowlighter.sh

# 未対応プラグインの設定も削除する。
bash scripts/migrate-from-lowlighter.sh --strip-unported
```

デフォルトでは `.github/workflows` を走査する。明示的にファイル
またはディレクトリを渡して対象を上書きできる。全オプションは
`bash scripts/migrate-from-lowlighter.sh --help` を参照。
`with:`の扱いは[入力互換性](#4-入力互換性)を参照。

### Step 1: `uses:` 行を差し替え

```diff
- uses: lowlighter/metrics@v3.34
+ uses: mjun0812/github-metrics@v6
```

`@v6` は major floating tag で、最新の `v6.x.y` に追従する (新しい
minor / patch リリースが出ても workflow の変更不要)。バイト単位で
ピン留めしたい場合は `@v6.0.0` 等の exact `vX.Y.Z` 形式を使える。

### Step 2: (任意) 未対応 input を削除

[未対応の入力は無視される](#4-入力互換性)ため、削除は任意である。
不要な`plugin_*`設定を削除すると、ワークフローが読みやすくなる。

### Step 3: 再実行

`workflow_dispatch` でワークフローをトリガーするか、次回の
scheduled run を待つ。`output_action: commit` 等の出力ア
クションも `lowlighter/metrics` と同じ semantics で動作する。

### Step 4: 出力検証

- **JSON 出力**: `lowlighter/metrics` と同じ構造だがバイト互換ではないため、
  `diff old.json new.json` には[概要](#1-概要)に挙げた差分だけが出る。
- **SVG 出力**: DOM 構造単位での同等性。バージョン文字列
  (`github-metrics@vX.Y.Z`) や生成時刻 (`Last updated ...`)
  は差分が出る。構造を確認するには `xmllint --format` で
  整形してから diff する。

## 6. ロールバック

`uses:` 行を 1 行戻すだけで完全ロールバックできる (サポート対象 input
は drop-in 互換のため、設定ファイル側の調整は不要である):

```diff
- uses: mjun0812/github-metrics@v6
+ uses: lowlighter/metrics@v3.34
```

commit / push で完了。`lowlighter/metrics` の挙動が完全に復元される。
