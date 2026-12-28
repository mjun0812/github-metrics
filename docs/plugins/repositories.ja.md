<!-- AUTOGEN_START: title-and-description -->
# プラグイン: repositories

紹介したいリポジトリを選び、説明やスター数とともに一覧で表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![repositories sample](../examples/plugin-repositories.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

`plugin_repositories_pinned: 6` を指定した場合:

![repositories-pinned sample](../examples/plugin-repositories-pinned.svg)

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_repositories"></a>`plugin_repositories` | リポジトリの一覧を表示します。 | `no` | no | boolean |
| <a id="plugin_repositories_featured"></a>`plugin_repositories_featured` | 紹介するリポジトリを指定します。所有者を省略すると`user`の値を使います。 | — | no | array |
| <a id="plugin_repositories_pinned"></a>`plugin_repositories_pinned` | ピン留めしたリポジトリから表示する件数です。 | `0` | no | number (0–6; 0: なし) |
| <a id="plugin_repositories_starred"></a>`plugin_repositories_starred` | スター数が多い順に表示する件数です。 | `0` | no | number (0–100; 0: なし) |
| <a id="plugin_repositories_random"></a>`plugin_repositories_random` | ランダムに選んで表示する件数です。 | `0` | no | number (0–100; 0: なし) |
| <a id="plugin_repositories_order"></a>`plugin_repositories_order` | リポジトリの選び方ごとに表示順を指定します。 | `featured, pinned, starred, random` | no | array (値: `featured`, `pinned`, `starred`, `random`) |
| <a id="plugin_repositories_forks"></a>`plugin_repositories_forks` | フォークしたリポジトリを含めます。 | `no` | no | boolean |
| <a id="plugin_repositories_batch"></a>`plugin_repositories_batch` | 自動選択するリポジトリ数の上限です。`plugin_repositories_featured`で指定したものは含みません。 | `6` | no | number (≥ 0; 0: 制限なし) |
| <a id="plugin_repositories_skipped"></a>`plugin_repositories_skipped` | 明示指定とランダム選択から除外するリポジトリです。ピン留めやスター数による選択には適用しません。([`repositories_skipped`](core.ja.md#repositories_skipped) を継承) | — | no | array |
| <a id="plugin_repositories_affiliations"></a>`plugin_repositories_affiliations` | 所有者や共同開発者など、対象ユーザーとリポジトリの関係を指定します。(**未実装**) | `owner` | no | array (値: `owner`, `collaborator`, `organization_member`) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_repositories: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_repositories=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/repositories/metadata.yml`](../../assets/plugins/repositories/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization
- 必要なスコープ: public_access
