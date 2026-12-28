<!-- AUTOGEN_START: title-and-description -->
# プラグイン: achievements

GitHubでの活動から獲得した実績をランクとともに表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![achievements sample](../examples/plugin-achievements.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

`plugin_achievements_display: compact` を指定した場合:

![achievements-compact sample](../examples/plugin-achievements-compact.svg)

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_achievements"></a>`plugin_achievements` | 実績を表示します。 | `no` | no | boolean |
| <a id="plugin_achievements_threshold"></a>`plugin_achievements_threshold` | 表示するランクの下限を指定します。`X`を指定すると未獲得の実績も表示します。 | `C` | no | string (値: `S`, `A`, `B`, `C`, `X`) |
| <a id="plugin_achievements_secrets"></a>`plugin_achievements_secrets` | 隠し実績を表示します。(**未実装**) | `yes` | no | boolean |
| <a id="plugin_achievements_display"></a>`plugin_achievements_display` | 詳細表示（`detailed`）と簡易表示（`compact`）を切り替えます。 | `detailed` | no | string (値: `detailed`, `compact`) |
| <a id="plugin_achievements_limit"></a>`plugin_achievements_limit` | 表示する実績の上限です。 | `0` | no | number (≥ 0; 0: 制限なし) |
| <a id="plugin_achievements_ignored"></a>`plugin_achievements_ignored` | 除外する実績の名前をランクの形容詞を付けずに指定します。 | — | no | array |
| <a id="plugin_achievements_only"></a>`plugin_achievements_only` | ここで指定した名前の実績だけを表示します。ランクの形容詞は省きます。 | — | no | array |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_achievements: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_achievements=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 備考

### Defender

Defender は、GitHub プロフィールのハイライト「security advisory credits」と同じく、ユーザーがクレジットされた[セキュリティアドバイザリ](https://github.com/advisories)を数える。JSON / YAML 出力では `plugins.achievements.securityAdvisories` に一覧が入り、CVE ID があるものにはそれも付く。ランクは C が 1 件、B が 5 件、A が 10 件、S が 20 件から。API に該当する検索がないため github.com から読む。`defender` を ignored に指定するとリクエストを省ける。

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/achievements/metadata.yml`](../../assets/plugins/achievements/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization
- 必要なスコープ: public_access
