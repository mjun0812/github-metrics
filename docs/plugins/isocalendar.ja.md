<!-- AUTOGEN_START: title-and-description -->
# プラグイン: isocalendar

コントリビューションカレンダーを立体的に描き、日ごとの活動量を表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![isocalendar sample](../examples/plugin-isocalendar.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

`plugin_isocalendar_duration: full-year` を指定した場合:

![isocalendar-fullyear sample](../examples/plugin-isocalendar-fullyear.svg)

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_isocalendar"></a>`plugin_isocalendar` | 立体カレンダーを表示します。 | `no` | no | boolean |
| <a id="plugin_isocalendar_duration"></a>`plugin_isocalendar_duration` | 表示期間を半年（`half-year`）または1年（`full-year`）から選びます。 | `half-year` | no | string (値: `half-year`, `full-year`) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_isocalendar: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_isocalendar=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 前提条件

`calendar`と同じく、ユーザーの公開コントリビューションカレンダーを使います。過去1年間に公開コントリビューションがない場合はヒートマップが空になります。`full-year`では1年前の日付を直前の日曜日の午前0時(UTC)に切り下げ、そこから現在までを表示するため、週数は日付によって変わります。直近53週に固定されるのは、下記の代替データを使う場合だけです。

## 備考

- 表示は「Commits per day」ですが、実際にはGitHub GraphQLの`contributionsCollection.contributionCalendar`が返す日別の`contributionCount`を使います。`lowlighter/metrics`と同様に、コミット以外にIssue、プルリクエスト、レビューなども含みます。
- GitHubで「Include private contributions on my profile」を有効にすると、GitHub側で非公開の活動も集計に含めます。プラグイン側では公開範囲による絞り込みを行いません。
- 集計開始日は`half-year`で180日前、`full-year`で1年前です。どちらも直前の日曜日の午前0時(UTC)に切り下げます。
- GitHubは問い合わせた期間内の最大値を基準に`ContributionDay.color`を決めます。1年分を一括で取得すると大半の日が最も薄い色になるため、`lowlighter/metrics`と同じく4週間ずつ取得します(#467)。
- GraphQLクライアントが使えない場合や取得に失敗した場合は、詳細分析用の共通カレンダー(過去1年分)から直近26週または53週を切り出します。

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/isocalendar/metadata.yml`](../../assets/plugins/isocalendar/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user
- 必要なスコープ: public_access
