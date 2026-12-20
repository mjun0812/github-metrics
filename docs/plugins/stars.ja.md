<!-- AUTOGEN_START: title-and-description -->
# プラグイン: stars

最近スターを付けたリポジトリを表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![stars sample](../examples/plugin-stars.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_stars"></a>`plugin_stars` | 最近スターを付けたリポジトリを表示します。 | `no` | no | boolean |
| <a id="plugin_stars_limit"></a>`plugin_stars_limit` | 表示するリポジトリ数の上限です。 | `4` | no | number (1–100) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_stars: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_stars=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 前提条件

**スターを付けたリポジトリが1件以上必要です。** GraphQLの`user.starredRepositories`から取得します。スターを付けたことのないアカウントではカードが空になります。

## 備考

最近付けたスターは`3 days ago`や`2 hours ago`のように経過時間で表示し、古いものは日付で表示します。

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/stars/metadata.yml`](../../assets/plugins/stars/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user
- 必要なスコープ: public_access
