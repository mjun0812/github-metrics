<!-- AUTOGEN_START: title-and-description -->
# プラグイン: header

アバター、表示名、登録日、フォロワー数などをプロフィールのヘッダーに表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![header sample](../examples/plugin-header.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_header"></a>`plugin_header` | プロフィールのヘッダーを表示します。 | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_header: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_header=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 前提条件

有効なGitHubユーザー名または組織名と、`public_access`スコープを持つトークンが必要です。`header`は`Provider.Profile(ctx)`、`Provider.ContributedTo(ctx)`、`Provider.CommitCalendar(ctx)`を呼び出します。`internal/dataprovider`はこれらのメソッドが呼ばれた時点で、共通のGraphQLクエリ`user(login:)`、`repositoriesContributedTo`、`contributionsCollection`でデータを取得します。

## ヘッダーの描画方法(v2.1以降)

次のどちらの方法でも、同じ`Provider`のデータから同一のSVGが生成されます。

- **`base.header`** は`chrome_header=yes`で有効になります。classicテンプレートでは`_.json`の順序に従って最初に描画するため、ヘッダーは各プラグインの出力より上に表示されます。`plugin_header=no`でも必要なデータを取得します。`metrics-classic`のサンプルはこの方法を使っています。v3.0以降、旧形式の`base=header`は無視されます。
- **`plugin.header`** は`plugin_header=yes`で有効になります。固定セクションの後に`<g class="plugin-header" data-plugin="header">`で囲んで描画します。`plugin-header.svg`を単独で生成し、`<img>`でプロフィールのREADMEに埋め込めます。

classicテンプレートで両方を有効にすると、重複を避けるために`plugin.header`の描画を省きます(#635)。

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/header/metadata.yml`](../../assets/plugins/header/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization
- 必要なスコープ: public_access
