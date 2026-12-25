<!-- AUTOGEN_START: title-and-description -->
# プラグイン: base

活動、コミュニティ、リポジトリの概要をカードに表示します。各セクションの表示は個別に切り替えられます。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![base sample](../examples/plugin-base.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_base"></a>`plugin_base` | 概要パネルをまとめて有効にします。個別に選ぶ場合は`chrome_*`を使います。 | `no` | no | boolean |
| <a id="base_indepth"></a>`base_indepth` | コミット、作成したプルリクエスト、レビューしたプルリクエスト、作成したIssueを、過去1年ではなくアカウント作成時からの累計で数えます。<br><br>実績のContributorとReviewer、JSON・YAML出力にも適用されます。 組織にはこれらの合計がないため、組織アカウントでは効果がありません。 これらの合計を取得するGraphQLクエリ (5回、`repositories_private: exclude`では4回) を、アカウントの年数1年ごとに繰り返します。 | `no` | no | boolean |
| <a id="repositories_forks"></a>`repositories_forks` | 集計にフォークを含めます。 | `no` | no | boolean |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_base: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_base=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 前提条件

`base` は共有の `internal/dataprovider` から `Provider.Profile(ctx)`、ユーザーのコントリビューション集計 (`Provider.UserContributions(ctx)`)、`Provider.RepositorySummary(ctx)` を参照します。いずれも標準の GraphQL user/organization、`contributionsCollection`、repositories ページングクエリで遅延的に構築されるため、`public_access` を超える API スコープは不要です。単独のカードは描画せず、2 つのパネル (`assets/plugins/chrome/metadata.yml` の `chrome_activity` / `chrome_community` および `chrome_repositories` で切り替え、#640) が他のプラグインの選択結果に合成され、従来の `base` chrome の見た目を復元します。

## プライベートなコントリビューション

upstream と同じく、Commits の行には、トークンが読めないプライベートリポジトリでのコントリビューション数を加えます。GitHub が返すのは件数だけなので、コミットのほかにプルリクエスト、レビュー、Issue も含まれます。ユーザーがプロフィールで[プライベートなコントリビューションを表示](https://docs.github.com/ja/account-and-profile/how-tos/contribution-settings/manage-visibility-settings-for-private-contributions-and-achievements)している場合だけ返されます。`base_indepth` では、他の合計と同じくアカウント作成時からの累計になります。`repositories_private: exclude` では加えません。

JSON の `user.contributionsCollection` では、GitHub と同じく `totalCommitContributions` と `restrictedContributionsCount` に分かれます。後者は `repositories_private: exclude` では 0 です。Commits の行は両者の合計です。GitHub がプライベートなコントリビューション数を返さないときは、警告をログに出し、加えません。

## コントリビューションの取得に失敗した場合

コミット、プルリクエスト、レビュー、Issue の合計を取得できないとき、カードは 0 と表示せずにこの4行を省き、JSON は `user.contributionsCollection` を省きます。他の行とパネルは表示されます。エラーは実行結果に記録され、`plugins_errors_fatal` を有効にすると実行が失敗します。

## オーナー自身のウォッチとスター

ユーザーアカウントでは、Watchers と Stargazers の行から、集計対象のリポジトリに対するユーザー自身のウォッチとスターを除きます。GitHub は新しいリポジトリでオーナーを既定でウォッチ状態にするため、除かなければウォッチャー数にオーナーがリポジトリの数だけ含まれます。upstream はこれらも合計に含めます。

- トークンが表示するユーザーのものであれば (Action の既定)、リポジトリのページに各リポジトリをウォッチ・スターしているかが含まれるため、追加の負担はありません。
- そうでなければ、すべてのプラグインがデータを集め終えた後の遅延修正で、ユーザーがウォッチしているリポジトリ、次にスターを付けたリポジトリを一覧し (それぞれ100件ごとに1回の追加リクエスト、最大50ページ)、集計対象のものを除きます。最後に実行するため、これがレート制限に達しても、プラグインが必要とするデータは欠けません。

修正が失敗するかページ上限で止まると、合計は除けなかった分を含んだままになり、警告をログに出し、行の SVG `<title>` に合計がユーザー自身のウォッチやスターを含む可能性があると書きます。ブラウザがこれをツールチップとして表示するのは SVG を直接開いたときだけで、GitHub の README のように画像として埋め込んだ場合は表示されません。

JSON の `computed.repositories.watchers` / `stargazers` も同じ合計になります。組織はウォッチもスターもできないため、合計は変わりません。

## ユニークなウォッチャーとスターゲイザー

upstream と同じく、Stargazers と Watchers の行は各リポジトリの数を合計するため、複数のリポジトリをウォッチ・スターした人はリポジトリごとに数えられます。遅延修正で各リポジトリのウォッチャーとスターゲイザーのログインを一覧します (対象のいるリポジトリごとに1回、さらに100人ごとに1回の追加リクエスト、1リポジトリにつき最大50ページ)。カードが Repositories の行を表示するときと JSON 出力のときだけ実行し、ユーザーのカードでは JSON 出力でのみ実行します。ユーザー自身のリポジトリでは重複がわずかなためです。すべてのプラグインがデータを集め終え、上記のオーナー向けの修正の後に実行するため、レート制限に達しても他のデータは欠けません。単一リポジトリ (リポジトリテンプレート) では実行しません。ユーザーアカウントでは、ユーザー自身のログインを一覧から除きます。すべての一覧が揃っていれば、行には重複を除いた人数を表示し、そうでなければ合計のままにします。どちらを表示しているかは行の SVG `<title>` に書かれます。ブラウザがこれをツールチップとして表示するのは SVG を直接開いたときだけで、GitHub の README のように画像として埋め込んだ場合は表示されません。

JSON 出力では `computed.repositories.stargazers` / `watchers` を合計のまま残し、修正が実行された場合は `computed.uniqueStargazers` / `computed.uniqueWatchers` を追加します:

```json
{
  "complete": { "owner/alpha": ["ann", "bob"], "owner/beta": [] },
  "incomplete": { "owner/gamma": { "totalCount": 6200, "logins": ["carl", "..."] } }
}
```

`complete` は各リポジトリを GitHub が返したすべてのログインに対応付けます。`incomplete` は一覧が途中で止まったリポジトリ (ページの取得失敗またはページ上限) を、報告された総数と取得済みのログインに対応付けます。GitHub が返したログインがリポジトリの数より少ないまま終わった一覧も incomplete です。トークンによっては GitHub がスターゲイザーを一切返さず、数だけは数えるためです。重複を除いたログイン数 `count` は、`incomplete` が空のときだけ含まれます。`repositories_private: hide` では、プライベートリポジトリはまとめて `private repository` というキーの1項目になります。

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/base/metadata.yml`](../../assets/plugins/base/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization
- 必要なスコープ: public_access
