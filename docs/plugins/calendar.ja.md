<!-- AUTOGEN_START: title-and-description -->
# プラグイン: calendar

過去数年分のコントリビューションをカレンダーに表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![calendar sample](../examples/plugin-calendar.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

`plugin_calendar_limit: 0` を指定した場合:

![calendar-full sample](../examples/plugin-calendar-full.svg)

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_calendar"></a>`plugin_calendar` | カレンダーを表示します。 | `no` | no | boolean |
| <a id="plugin_calendar_limit"></a>`plugin_calendar_limit` | 表示する年数を指定します。 | `1` | no | number (0: 制限なし) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_calendar: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_calendar=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/calendar/metadata.yml`](../../assets/plugins/calendar/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user
- 必要なスコープ: public_access
