<!-- AUTOGEN_START: title-and-description -->
# プラグイン: releases

アカウントのリポジトリのリリースに添付されたアセットが、何回ダウンロードされたかを表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![releases sample](../examples/plugin-releases.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_releases"></a>`plugin_releases` | リリースのダウンロード数を表示します。<br><br>すべてのリポジトリのリリースを、100 件につき 1 リクエストで読みます。ドラフトのリリースは数えません。GitHub が各リリースに自動で付けるソースコードのアーカイブも、GitHub が回数を数えていないため含みません。 | `no` | no | boolean |
| <a id="plugin_releases_sections"></a>`plugin_releases_sections` | 表示するセクションを指定します。<br><br>合計は常に表示します。<br>- `charts`: 直近 12 か月を、リリースが公開された月ごとに表示します。その月までに公開されたリリースのダウンロード数と、その月に公開されたリリースのダウンロード数です。GitHub はダウンロードの履歴を持たないため、いつダウンロードされたかはグラフに表せません<br>- `repositories`: ダウンロードのあるリポジトリを、多い順に 1 行ずつ表示します | `charts, repositories` | no | array (値: `charts`, `repositories`) |
| <a id="plugin_releases_display_limit"></a>`plugin_releases_display_limit` | リポジトリのセクションに表示する行数の上限を指定します。<br><br>ダウンロード数の多い順に表示します。 上限を超えたリポジトリは一覧に出ませんが、合計とグラフには含まれます。 | `6` | no | number (1–30) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_releases: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_releases=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/releases/metadata.yml`](../../assets/plugins/releases/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization, repository
- 必要なスコープ: public_access
