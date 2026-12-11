<!-- AUTOGEN_START: title-and-description -->
# プラグイン: languages

このプラグインは、あなたがコントリビュートした全リポジトリで使用されている言語を表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![languages sample](../examples/plugin-languages.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`make docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_languages"></a>`plugin_languages` | `languages` プラグインを有効化します。 | `no` | no | boolean |
| <a id="plugin_languages_ignored"></a>`plugin_languages_ignored` | 集計から除外する言語。 | `` | no | array |
| <a id="plugin_languages_skipped"></a>`plugin_languages_skipped` | 集計から除外するリポジトリ。([`repositories_skipped`](core.ja.md#repositories_skipped) を継承) | `` | no | array |
| <a id="plugin_languages_limit"></a>`plugin_languages_limit` | 表示する言語数の上限。 | `8` | no | number (0–8; 0: 制限なし) |
| <a id="plugin_languages_threshold"></a>`plugin_languages_threshold` | 表示する割合の下限 (パーセント指定)。 | `0%` | no | string |
| <a id="plugin_languages_other"></a>`plugin_languages_other` | 不明・除外対象・上限超過の言語を "Other" カテゴリにまとめます。 | `no` | no | boolean |
| <a id="plugin_languages_colors"></a>`plugin_languages_colors` | 言語ごとに使用する色のカスタマイズ。 | `github` | no | array |
| <a id="plugin_languages_aliases"></a>`plugin_languages_aliases` | 言語表示名のカスタマイズ。 | `` | no | string |
| <a id="plugin_languages_sections"></a>`plugin_languages_sections` | 表示するセクション。 | `most-used` | no | array |
| <a id="plugin_languages_details"></a>`plugin_languages_details` | 表示する追加情報。 | `` | no | array |
| <a id="plugin_languages_indepth"></a>`plugin_languages_indepth` | Indepth モードを有効化します。(**アップストリームと異なり、プライベートリポジトリは認証なしでクローンするため、クローンに失敗し、集計されずにエラーとして報告されます**) | `no` | no | boolean |
| <a id="plugin_languages_indepth_custom"></a>`plugin_languages_indepth_custom` | Indepth モード — 追加で解析するリポジトリ。 | `` | no | array |
| <a id="plugin_languages_analysis_timeout"></a>`plugin_languages_analysis_timeout` | Indepth モード — 解析のタイムアウト。 | `15` | no | number (1–60) |
| <a id="plugin_languages_analysis_timeout_repositories"></a>`plugin_languages_analysis_timeout_repositories` | Indepth モード — 解析のタイムアウト (リポジトリ単位)。 | `7.5` | no | number (0–15; 0: 制限なし) |
| <a id="plugin_languages_categories"></a>`plugin_languages_categories` | Indepth モード — `most-used` セクションで表示するカテゴリ。 | `markup, programming` | no | array |
| <a id="plugin_languages_recent_categories"></a>`plugin_languages_recent_categories` | Indepth モード — `recently-used` セクションで表示するカテゴリ。 | `markup, programming` | no | array |
| <a id="plugin_languages_recent_load"></a>`plugin_languages_recent_load` | Indepth モード — `recently-used` セクションで読み込むイベント数。 | `300` | no | number (100–300) |
| <a id="plugin_languages_recent_days"></a>`plugin_languages_recent_days` | Indepth モード — `recently-used` セクションでイベントを遡る最大日数。 | `14` | no | number (0–365; 0: 制限なし) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_languages: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_languages=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 備考

`plugin_languages_analysis_timeout` と `plugin_languages_analysis_timeout_repositories` の単位は分です (`90s` や `1h` のように単位付きの時間も指定できます)。表の範囲外の値は範囲内に丸められ、ログに警告が出力されます。

`plugin_languages_analysis_timeout_repositories` はリポジトリごとの一つの持ち時間で、クローンの開始から数えます。アップストリームではクローンの後、解析の開始から数えます。

`plugin_languages_indepth_custom` の `:commits` の範囲では、コミット、タグ、リポジトリの任意のブランチを指定できます (例: `release..HEAD`)。`HEAD^3` のような 2 を超える親番号には対応していないため、その親のコミットハッシュを指定してください。

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/languages/metadata.yml`](../../assets/plugins/languages/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization, repository
- 必要なスコープ: public_access
