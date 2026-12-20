<!-- AUTOGEN_START: title-and-description -->
# プラグイン: contributors

指定したコミット範囲でリポジトリに貢献した人を表示します。変更内容に応じて分類できます。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![contributors sample](../examples/plugin-contributors-repo-contributions.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_contributors"></a>`plugin_contributors` | コントリビューターを表示します。 | `no` | no | boolean |
| <a id="plugin_contributors_base"></a>`plugin_contributors_base` | 比較の起点をコミット、タグ、ブランチなどで指定します。 | — | no | string |
| <a id="plugin_contributors_head"></a>`plugin_contributors_head` | 比較の終点をコミット、タグ、ブランチなどで指定します。 | `master` | no | string |
| <a id="plugin_contributors_ignored"></a>`plugin_contributors_ignored` | 集計から除外するユーザーを指定します。([`users_ignored`](core.ja.md#users_ignored) を継承) | — | no | array |
| <a id="plugin_contributors_contributions"></a>`plugin_contributors_contributions` | 貢献回数を表示します。 | `no` | no | boolean |
| <a id="plugin_contributors_sections"></a>`plugin_contributors_sections` | 全員の一覧（`contributors`）やカテゴリ別の一覧（`categories`）を選びます。 | `contributors` | no | array (値: `contributors`, `categories`) |
| <a id="plugin_contributors_categories"></a>`plugin_contributors_categories` | カテゴリ名と対象ファイルのパターンをJSONで指定します。`categories`セクションで使います。 | `{ "📚 Documentation": ["README.md", "docs/**"], "💻 Code": ["source/**", "src/**"], "#️⃣ Others": ["*"] }` | no | json |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_contributors: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_contributors=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/contributors/metadata.yml`](../../assets/plugins/contributors/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: repository
- 必要なスコープ: public_access
