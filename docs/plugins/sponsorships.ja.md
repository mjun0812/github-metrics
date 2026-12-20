<!-- AUTOGEN_START: title-and-description -->
# プラグイン: sponsorships

GitHub Sponsorsで自分が支援しているアカウントを表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![sponsorships sample](../examples/plugin-sponsorships.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_sponsorships"></a>`plugin_sponsorships` | 支援先を表示します。 | `no` | no | boolean |
| <a id="plugin_sponsorships_sections"></a>`plugin_sponsorships_sections` | 表示するセクションを選びます。 | `amount, sponsorships` | no | array (値: `amount`, `sponsorships`) |
| <a id="plugin_sponsorships_size"></a>`plugin_sponsorships_size` | 支援先のプロフィール画像の表示サイズです。(**未実装**) | `24` | no | number (8–64) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_sponsorships: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_sponsorships=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/sponsorships/metadata.yml`](../../assets/plugins/sponsorships/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization
- 必要なスコープ: read:user, read:org
