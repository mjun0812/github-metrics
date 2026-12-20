<!-- AUTOGEN_START: title-and-description -->
# プラグイン: activity

このプラグインは GitHub 上での最近の活動を表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![activity sample](../examples/plugin-activity.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_activity"></a>`plugin_activity` | `activity` プラグインを有効化します。 | `no` | no | boolean |
| <a id="plugin_activity_limit"></a>`plugin_activity_limit` | 表示する件数の上限。 | `5` | no | number (1–300) |
| <a id="plugin_activity_load"></a>`plugin_activity_load` | 読み込むイベント数。 | `300` | no | number (100–300) |
| <a id="plugin_activity_days"></a>`plugin_activity_days` | 対象とするイベントの最大日数。 | `14` | no | number (0–365; 0: 制限なし) |
| <a id="plugin_activity_visibility"></a>`plugin_activity_visibility` | 表示するイベントの公開範囲。<br><br>`repo` スコープを含むトークンを使用している場合、非公開活動の表示を切り替えるために利用できます。<br><br>[`repositories_private: show`](core.ja.md#repositories_private) のときだけ効きます。それ以外では非公開のイベントを常に表示しません。 | `all` | no | string (値: `public`, `private`, `all`) |
| <a id="plugin_activity_timestamps"></a>`plugin_activity_timestamps` | イベントごとのタイムスタンプ表示。(**未実装**) | `no` | no | boolean |
| <a id="plugin_activity_skipped"></a>`plugin_activity_skipped` | 集計から除外するリポジトリ。([`repositories_skipped`](core.ja.md#repositories_skipped) を継承) | — | no | array |
| <a id="plugin_activity_ignored"></a>`plugin_activity_ignored` | 集計から除外するユーザー。([`users_ignored`](core.ja.md#users_ignored) を継承)<br><br>除外対象のユーザーによるコミットコメント、除外対象のユーザーが作成した Issue に対する Issue と Issue コメントのイベント、除外対象のユーザーが作成したプルリクエストに対するプルリクエスト・レビュー・レビューコメントのイベント、除外対象のユーザーを追加したメンバーイベント、すべてのコミットのメールアドレスが除外対象のプッシュを除外します。それ以外のイベントは残ります。 | — | no | array |
| <a id="plugin_activity_filter"></a>`plugin_activity_filter` | 対象とするイベント種別。<br><br>[GitHub events API](https://docs.github.com/en/free-pro-team@latest/developers/webhooks-and-events/github-event-types) から取得され、現在は以下の種別に対応しています。<br>- `push`: コミットの push<br>- `issue`: issue の作成 / 再開 / クローズ<br>- `pr`: pull request の作成 / クローズ<br>- `ref/create`: タグやブランチの作成<br>- `ref/delete`: タグやブランチの削除<br>- `release`: リリースの公開<br>- `review`: pull request のレビュー<br>- `comment`: コミット / issue / pull request へのコメント<br>- `wiki`: wiki ページの変更<br>- `fork`: リポジトリの fork<br>- `star`: リポジトリへの star<br>- `public`: リポジトリの公開化<br>- `member`: リポジトリへの collaborator 追加<br>- `other`: その他のイベント種別 | `all` | no | array (値: `all`, `comment`, `ref/create`, `ref/delete`, `release`, `push`, `issue`, `pr`, `review`, `wiki`, `fork`, `star`, `member`, `public`, `other`) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_activity: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_activity=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/activity/metadata.yml`](../../assets/plugins/activity/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization, repository
- 必要なスコープ: public_access
