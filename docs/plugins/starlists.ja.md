<!-- AUTOGEN_START: title-and-description -->
# プラグイン: starlists

スターを付けたリポジトリを、作成したリストごとに表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![starlists sample](../examples/plugin-starlists.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_starlists"></a>`plugin_starlists` | スターリストを表示します。 | `no` | no | boolean |
| <a id="plugin_starlists_limit"></a>`plugin_starlists_limit` | 表示するリスト数の上限です。 | `2` | no | number (1–100) |
| <a id="plugin_starlists_limit_repositories"></a>`plugin_starlists_limit_repositories` | 各リストで表示するリポジトリ数の上限です。 | `2` | no | number (0–100; 0: なし) |
| <a id="plugin_starlists_languages"></a>`plugin_starlists_languages` | リストごとに使用言語を集計します。 | `no` | no | boolean |
| <a id="plugin_starlists_limit_languages"></a>`plugin_starlists_limit_languages` | 各リストで表示する言語数の上限です。(**未実装**) | `8` | no | number (≥ 0; 0: 制限なし) |
| <a id="plugin_starlists_languages_ignored"></a>`plugin_starlists_languages_ignored` | 言語の集計から除外する言語を指定します。(**未実装**) | — | no | array |
| <a id="plugin_starlists_languages_aliases"></a>`plugin_starlists_languages_aliases` | 言語名の表示を変更します。(**未実装**) | — | no | array |
| <a id="plugin_starlists_shuffle_repositories"></a>`plugin_starlists_shuffle_repositories` | リスト内のリポジトリの表示順をランダムにします。 | `yes` | no | boolean |
| <a id="plugin_starlists_ignored"></a>`plugin_starlists_ignored` | 表示から除外するリストを指定します。(**未実装**) | — | no | array |
| <a id="plugin_starlists_only"></a>`plugin_starlists_only` | ここで指定したリストだけを表示します。(**未実装**) | — | no | array |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_starlists: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_starlists=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/starlists/metadata.yml`](../../assets/plugins/starlists/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user
