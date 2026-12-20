<!-- AUTOGEN_START: title-and-description -->
# プラグイン: reactions

最近のIssue、プルリクエスト、コメントなどに寄せられたリアクションを集計します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![reactions sample](../examples/plugin-reactions.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_reactions"></a>`plugin_reactions` | リアクションを表示します。 | `no` | no | boolean |
| <a id="plugin_reactions_limit"></a>`plugin_reactions_limit` | Issueとプルリクエストで集計するコメント数の上限です。(**GitHub GraphQLで一度に取得できる上限は100件です。100を超える値を指定しても100件まで取得します**) | `200` | no | number (0–1000; 0: なし) |
| <a id="plugin_reactions_limit_issues"></a>`plugin_reactions_limit_issues` | 本文を集計するIssueとプルリクエストの件数の上限です。(**GitHub GraphQLで一度に取得できる上限は100件です。100を超える値を指定しても100件まで取得します**) | `100` | no | number (0–1000; 0: なし) |
| <a id="plugin_reactions_limit_discussions"></a>`plugin_reactions_limit_discussions` | 本文を集計するディスカッション数の上限です。(**未実装**) | `100` | no | number (0–1000; 0: なし) |
| <a id="plugin_reactions_limit_discussions_comments"></a>`plugin_reactions_limit_discussions_comments` | ディスカッションで集計するコメント数の上限です。(**未実装**) | `100` | no | number (0–1000; 0: なし) |
| <a id="plugin_reactions_days"></a>`plugin_reactions_days` | 何日前のコメントまで集計するかを指定します。(**未実装**) | `0` | no | number (≥ 0; 0: 制限なし) |
| <a id="plugin_reactions_display"></a>`plugin_reactions_display` | リアクションの割合の基準を指定します。 | `absolute` | no | string (値: `absolute`, `relative`) |
| <a id="plugin_reactions_details"></a>`plugin_reactions_details` | 追加で表示する詳細情報を選びます。 | — | no | array (値: `count`, `percentage`) |
| <a id="plugin_reactions_ignored"></a>`plugin_reactions_ignored` | 集計から除外するユーザーを指定します。([`users_ignored`](core.ja.md#users_ignored) を継承) | — | no | array |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_reactions: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_reactions=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/reactions/metadata.yml`](../../assets/plugins/reactions/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user
- 必要なスコープ: public_access
