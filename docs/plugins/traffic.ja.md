<!-- AUTOGEN_START: title-and-description -->
# プラグイン: traffic

対象リポジトリの閲覧数を集計し、合計とリポジトリごとの内訳を表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![traffic sample](../examples/plugin-traffic.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_traffic"></a>`plugin_traffic` | 閲覧数を表示します。 | `no` | no | boolean |
| <a id="plugin_traffic_skipped"></a>`plugin_traffic_skipped` | 集計から除外するリポジトリを指定します。([`repositories_skipped`](core.ja.md#repositories_skipped) を継承) | — | no | array |
| <a id="plugin_traffic_hide_empty"></a>`plugin_traffic_hide_empty` | 閲覧数が0のリポジトリを内訳から省きます。 | `yes` | no | boolean |
| <a id="plugin_traffic_display_limit"></a>`plugin_traffic_display_limit` | 内訳に表示するリポジトリ数の上限を指定します。<br><br>閲覧数の多い順に表示します。`0`を指定すると、上限をなくします。 上限を超えたリポジトリは一覧に出ませんが、合計には含まれます。 | `6` | no | number (≥ 0; 0: 制限なし) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_traffic: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_traffic=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 備考

- **表示位置**。`plugin_traffic=yes`にすると、classicテンプレートの「Traffic」セクション(`plugin.traffic`)に合計値`N view[s] (M unique)`とリポジトリごとの内訳`owner/name: N views (M unique)`を表示します。閲覧数の多い順に並べ、同数なら名前の昇順に並べます。`chrome_repositories=yes`で合計閲覧数(`TotalViews`)が正の場合は、`plugin_base.RepositoriesPartial`の右列下部にも`<N> view[s] in last two weeks`と表示します(v2.0.2、#638)。プラグインが無効な場合や権限不足で処理を省いた場合は、どちらも表示しません。
- **リポジトリ別の内訳**。取得に成功した全リポジトリのデータを`Result.Views`に格納し、JSONにも出力します。SVGでは「Traffic」セクションに表示します。
- **閲覧数が0のリポジトリ**。`plugin_traffic_hide_empty`の既定値は`yes`です。`v.Count == 0`の行をSVGから除外します。JSONの`Result.Views`や合計には影響しません。`no`にすると0件の行も表示します。
- **表示する行数**。`plugin_traffic_display_limit`の既定値は`6`です。`plugin_traffic_hide_empty`で行を除外して並べ替えた後に適用するため、SVGには閲覧数の多いリポジトリが残ります。JSONの`Result.Views`や合計には影響しません。`0`にすると、`plugin_traffic_hide_empty`で除外した後のすべてのリポジトリを表示します。
- **管理者権限**。GitHubの`/repos/{owner}/{repo}/traffic/views`はリポジトリ管理者だけが利用できます。管理者以外のトークンでは403が返ります。`--template=repository --repo owner/name`での実行を推奨します。
- **トークンのスコープ**。`repo`スコープがない場合は処理を省き(`Result.Skipped = true`、`SkippedReason = "missing repo scope"`)、閲覧数も表示しません。
- **403エラー**。権限不足などで個別のリポジトリが403を返した場合は、そのリポジトリだけを除外して集計を続けます。

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/traffic/metadata.yml`](../../assets/plugins/traffic/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization, repository
- 必要なスコープ: repo
