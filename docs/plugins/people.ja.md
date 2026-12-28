<!-- AUTOGEN_START: title-and-description -->
# プラグイン: people

フォロワーやスポンサー、コントリビューターなど、アカウントやリポジトリに関係する人を表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![people sample](../examples/plugin-people.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

`template: repository`、`repo: flash-attention-prebuild-wheels`、`plugin_people_types: stargazers, watchers, contributors` を指定した場合:

![people-repo-types sample](../examples/plugin-people-repo-types.svg)

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_people"></a>`plugin_people` | 関係するユーザーの一覧を表示します。 | `no` | no | boolean |
| <a id="plugin_people_limit"></a>`plugin_people_limit` | 種類ごとの表示人数の上限です。見出しには実際の総人数を表示します。 | `24` | no | number (0–1000; 0: 最大値まで) |
| <a id="plugin_people_identicons"></a>`plugin_people_identicons` | 全員のプロフィール画像を自動生成のアイコンに置き換えます。(**未実装**) | `no` | no | boolean |
| <a id="plugin_people_identicons_hide"></a>`plugin_people_identicons_hide` | 自動生成のアイコンを使っている人を非表示にします。(**未実装**) | `no` | no | boolean |
| <a id="plugin_people_size"></a>`plugin_people_size` | プロフィール画像の表示サイズです。 | `28` | no | number (8–64) |
| <a id="plugin_people_types"></a>`plugin_people_types` | 表示するユーザーの種類を選択します。 | `followers, following` | no | array (値: `followers`, `following`, `followed`, `members`, `contributors`, `stargazers`, `watchers`) |
| <a id="plugin_people_thanks"></a>`plugin_people_thanks` | 特に感謝を伝えたいユーザーを指定します。(**未実装**) | — | no | array |
| <a id="plugin_people_sponsors_custom"></a>`plugin_people_sponsors_custom` | GitHub Sponsors以外で支援しているユーザーを追加します。(**未実装**) | — | no | array |
| <a id="plugin_people_shuffle"></a>`plugin_people_shuffle` | 表示順をランダムにします。 | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_people: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_people=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/people/metadata.yml`](../../assets/plugins/people/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization, repository
- 必要なスコープ: public_access
