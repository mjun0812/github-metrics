<!-- AUTOGEN_START: title-and-description -->
# プラグイン: sponsors

GitHub Sponsorsで自分を支援する人と、スポンサー募集ページの紹介文を表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![sponsors sample](../examples/plugin-sponsors.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_sponsors"></a>`plugin_sponsors` | スポンサーの情報を表示します。 | `no` | no | boolean |
| <a id="plugin_sponsors_sections"></a>`plugin_sponsors_sections` | 表示するセクションを選びます。 | `goal, list, about` | no | array (値: `goal`, `about`, `list`) |
| <a id="plugin_sponsors_past"></a>`plugin_sponsors_past` | 過去のスポンサーを含めます。 | `no` | no | boolean |
| <a id="plugin_sponsors_size"></a>`plugin_sponsors_size` | スポンサーのプロフィール画像の表示サイズです。 | `24` | no | number (8–64) |
| <a id="plugin_sponsors_title"></a>`plugin_sponsors_title` | 見出しに表示するテキストです。 | `Sponsor Me!` | no | string |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_sponsors: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_sponsors=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 前提条件

GitHub Sponsorsでアカウントが受けている支援を取得します。現在スポンサーがいなくても、見出し、目標、自己紹介の各セクションを描画します。実行時にOAuthスコープは確認しません。リポジトリモードではこのプラグインを実行しません。

## 備考

`about`セクションでは、GitHub Sponsorsの`fullDescription`があれば「About Me」の見出しの下に表示します。

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/sponsors/metadata.yml`](../../assets/plugins/sponsors/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user
- 必要なスコープ: public_access
