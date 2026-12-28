<!-- AUTOGEN_START: title-and-description -->
# プラグイン: stargazers

対象リポジトリの累計スター数と日ごとの新規スター数を表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![stargazers sample](../examples/plugin-stargazers.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

`plugin_stargazers_charts_type: graph` を指定した場合:

![stargazers-graph sample](../examples/plugin-stargazers-graph.svg)

`plugin_stargazers_worldmap: yes` を指定した場合:

![stargazers-worldmap sample](../examples/plugin-stargazers-worldmap.svg)

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_stargazers"></a>`plugin_stargazers` | スター数の推移を表示します。 | `no` | no | boolean |
| <a id="plugin_stargazers_days"></a>`plugin_stargazers_days` | グラフに表示する日数です。 | `14` | no | number (0–3650; 0: アカウント作成日から（最大値まで）) |
| <a id="plugin_stargazers_charts"></a>`plugin_stargazers_charts` | 累計数と新規スター数のグラフを表示します。(**未実装**) | `yes` | no | boolean |
| <a id="plugin_stargazers_charts_type"></a>`plugin_stargazers_charts_type` | グラフの形式を指定します。 | `classic` | no | string (値: `classic`, `graph`, `chartist`) |
| <a id="plugin_stargazers_worldmap"></a>`plugin_stargazers_worldmap` | スターを付けた人の所在地を世界地図に表示します。 | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_stargazers: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_stargazers=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/stargazers/metadata.yml`](../../assets/plugins/stargazers/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization, repository
- 必要なスコープ: public_access
