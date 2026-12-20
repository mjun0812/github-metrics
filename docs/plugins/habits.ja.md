<!-- AUTOGEN_START: title-and-description -->
# プラグイン: habits

最近の活動から、コミットが多い時間帯や曜日、よく使う言語などの傾向を表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![habits sample](../examples/plugin-habits.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_habits"></a>`plugin_habits` | コーディング習慣を表示します。 | `no` | no | boolean |
| <a id="plugin_habits_from"></a>`plugin_habits_from` | 分析に使うイベント数を指定します。 | `200` | no | number (1–300) |
| <a id="plugin_habits_skipped"></a>`plugin_habits_skipped` | 集計から除外するリポジトリを指定します。([`repositories_skipped`](core.ja.md#repositories_skipped) を継承) | — | no | array |
| <a id="plugin_habits_days"></a>`plugin_habits_days` | 何日前のイベントまで集計するかを指定します。 | `14` | no | number (1–30) |
| <a id="plugin_habits_facts"></a>`plugin_habits_facts` | インデントや1行あたりの平均文字数などを表示します。 | `yes` | no | boolean |
| <a id="plugin_habits_charts"></a>`plugin_habits_charts` | 時間帯や曜日ごとのコミット数をグラフで表示します。 | `no` | no | boolean |
| <a id="plugin_habits_charts_type"></a>`plugin_habits_charts_type` | グラフの形式を指定します。(**未実装**) | `classic` | no | string (値: `classic`, `graph`, `chartist`) |
| <a id="plugin_habits_trim"></a>`plugin_habits_trim` | グラフから活動のない時間帯を省きます。 | `no` | no | boolean |
| <a id="plugin_habits_languages_limit"></a>`plugin_habits_languages_limit` | 表示する言語数の上限です。 | `8` | no | number (0–8; 0: 制限なし) |
| <a id="plugin_habits_languages_threshold"></a>`plugin_habits_languages_threshold` | 表示対象とする言語の使用率の下限を百分率で指定します。 | `0%` | no | string |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_habits: yes
    plugin_habits_charts: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_habits=yes \
  --plugin plugin_habits_charts=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/habits/metadata.yml`](../../assets/plugins/habits/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization
- 必要なスコープ: public_access
