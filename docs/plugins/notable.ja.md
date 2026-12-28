<!-- AUTOGEN_START: title-and-description -->
# プラグイン: notable

ほかのリポジトリへの主な貢献を、リポジトリや所有者ごとに表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![notable sample](../examples/plugin-notable.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

`plugin_notable_indepth: yes`、`plugin_notable_repositories: yes` を指定した場合:

![notable-indepth sample](../examples/plugin-notable-indepth.svg)

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_notable"></a>`plugin_notable` | 主な貢献を表示します。 | `no` | no | boolean |
| <a id="plugin_notable_filter"></a>`plugin_notable_filter` | GitHubの検索構文で対象を絞り込みます。 | — | no | string |
| <a id="plugin_notable_skipped"></a>`plugin_notable_skipped` | 集計から除外するリポジトリを指定します。([`repositories_skipped`](core.ja.md#repositories_skipped) を継承) | — | no | array |
| <a id="plugin_notable_from"></a>`plugin_notable_from` | リポジトリの所有者が組織か個人かで絞り込みます。 | `organization` | no | string (値: `all`, `organization`, `user`) |
| <a id="plugin_notable_repositories"></a>`plugin_notable_repositories` | 所有者に加えてリポジトリ名を表示します。個人所有の場合は常に両方を表示します。 | `no` | no | boolean |
| <a id="plugin_notable_indepth"></a>`plugin_notable_indepth` | 貢献内容を詳しく集計します。 | `no` | no | boolean |
| <a id="plugin_notable_limit"></a>`plugin_notable_limit` | 表示する貢献の上限です。(**アップストリームはすべての貢献を表示しますが、このプロジェクトは未指定時に5件を表示します。0を指定すると最大値まで表示します**) | `5` | no | number (0–1000; 0: 最大値まで) |
| <a id="plugin_notable_types"></a>`plugin_notable_types` | 対象とする貢献の種類を指定します。 | `commit` | no | array (値: `commit`, `pull_request`, `issue`) |
| <a id="plugin_notable_self"></a>`plugin_notable_self` | 自分が所有するリポジトリへの貢献も含めます。 | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_notable: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_notable=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/notable/metadata.yml`](../../assets/plugins/notable/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user
- 必要なスコープ: public_access
