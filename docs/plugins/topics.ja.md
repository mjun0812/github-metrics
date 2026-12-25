<!-- AUTOGEN_START: title-and-description -->
# プラグイン: topics

スターを付けたトピックを表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![topics sample](../examples/plugin-topics.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_topics"></a>`plugin_topics` | トピックを表示します。 | `no` | no | boolean |
| <a id="plugin_topics_mode"></a>`plugin_topics_mode` | トピックの表示形式を指定します。 | `starred` | no | string (値: `labels`, `icons`, `starred`, `mastered`) |
| <a id="plugin_topics_sort"></a>`plugin_topics_sort` | トピックの並び順を指定します。(**randomを指定するとスター数順に並びます。このプロジェクトはトピックをランダムに並べ替えません**) | `stars` | no | string (値: `stars`, `activity`, `starred`, `random`) |
| <a id="plugin_topics_limit"></a>`plugin_topics_limit` | 表示するトピック数の上限です。 | `15` | no | number (0–20; 0: 制限なし) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_topics: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_topics=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 備考

スター付き topic がないユーザーでは、空のセクションではなくプラグインエラーになる。

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/topics/metadata.yml`](../../assets/plugins/topics/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user
