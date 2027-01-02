# GitHub データ取得方法リファレンス

採用済み各プラグインが GitHub のどのデータを、どの取得方法 (REST / GraphQL / HTML スクレイピング / ローカル計算) で得ているかの一覧。採用プラグインの確定リストは [`scope.md`](scope.ja.md) を参照。

> 初版調査日: 2026-06-04

---

## 目次

- [1. 共通APIクライアント](#1-共通apiクライアント)
- [2. 取得方法別エンドポイント一覧](#2-取得方法別エンドポイント一覧)
  - [2.1 REST API のみ](#21-rest-api-のみ)
  - [2.2 GraphQL のみ](#22-graphql-のみ)
  - [2.3 HTML スクレイピング](#23-html-スクレイピング)
  - [2.4 ローカル計算 (API呼び出しなし)](#24-ローカル計算-api呼び出しなし)
- [3. REST / GraphQL 両方で取得可能なデータ](#3-rest--graphql-両方で取得可能なデータ)
- [4. 認証トークン](#4-認証トークン)
- [5. 既知の制限、注意点](#5-既知の制限注意点)

---

## 1. 共通APIクライアント

| ファイル                        | 役割                                                                             |
| ------------------------------- | -------------------------------------------------------------------------------- |
| `internal/githubapi/graphql.go` | GraphQL クライアント (genqlient ラッパー)                                        |
| `internal/githubapi/rest.go`    | REST クライアント (httpx ラッパー)                                               |
| `internal/githubapi/scopes.go`  | `HEAD /` の `X-OAuth-Scopes` ヘッダーでトークンスコープを確認 (Classic PAT 向け) |

---

## 2. 取得方法別エンドポイント一覧

### 2.1 REST API のみ

GraphQL に相当するエンドポイントが存在しないため REST を使用。

| エンドポイント                                                        | 取得情報                                                                                                         | 使用プラグイン                                   |
| --------------------------------------------------------------------- | ---------------------------------------------------------------------------------------------------------------- | ------------------------------------------------ |
| `GET /users/{login}/events?per_page=100&page={n}`                     | ユーザーの公開イベント一覧 (PushEvent / IssueEvent 等)                                                           | activity, habits, languages(recent)              |
| `GET /orgs/{org}/events?per_page=100&page={n}`                        | 組織の公開イベント一覧 (組織アカウントではユーザーのフィードの代わりに使用)                                      | activity, habits, languages(recent)              |
| `GET /users/{login}/orgs?per_page=100&page={n}`                       | ユーザーが公開メンバーとして所属する組織一覧                                                                     | JSON / YAML 出力, WASM プラグイン                |
| `GET /repos/{owner}/{repo}/commits/{sha}`                             | 単一コミットの変更ファイル一覧                                                                                   | habits, languages(recent)                        |
| `GET /repos/{owner}/{repo}/compare/{before}...{head}`                 | コミット範囲の差分ファイル一覧                                                                                   | habits, languages(recent)                        |
| `GET /repos/{owner}/{repo}/stats/contributors`                        | コントリビューター別コミット数、追加/削除行数 (202 ポーリング)                                                   | contributors                                     |
| `GET /repos/{owner}/{repo}/contributors?per_page={n}`                 | リポジトリコントリビューター一覧 (名前 / コミット数)                                                             | people(repo), contributors                       |
| `GET /repos/{owner}/{repo}/stargazers?per_page={n}`                   | リポジトリスターガザー一覧                                                                                       | people(repo)                                     |
| `GET /repos/{owner}/{repo}/subscribers?per_page={n}`                  | リポジトリウォッチャー一覧                                                                                       | people(repo)                                     |
| `GET /users/{login}/starred?per_page=100&sort=created&direction=desc` | ユーザーがスターしたリポジトリ一覧                                                                               | repositories(starred)                            |
| `GET /repos/{owner}/{repo}/traffic/views`                             | リポジトリの PV / ユニーク訪問者数 (`repo` スコープ必須)                                                         | traffic                                          |
| `GET /repos/{owner}/{repo}/releases?per_page=100&page={n}`            | リポジトリのリリース一覧 (各リリースの全アセットとダウンロード数を含む)                                          | releases                                         |
| `GET /repos/{owner}/{repo}/contributors?per_page=1&anon=true`         | リポジトリのコントリビューター数 (`Link` ヘッダーの `rel="last"` のページ番号から取得し、本文はページングしない) | repository モード (contributors, people)         |
| `GET /repos/{owner}/{repo}/commits?per_page=100&since={30日前}`       | 直近 30 日のコミット数 (ページ長、上限 100。409 / 404 は 0 扱い)                                                 | repository モード (contributors, people)         |
| `HEAD /` (`X-OAuth-Scopes` ヘッダー)                                  | トークンのスコープ確認                                                                                           | トークン検証 (action), traffic                   |
| `GET /rate_limit`                                                     | REST / GraphQL / Search 各バケットの残りクォータとリセット時刻                                                   | トークン検証 (action), レート制限ゲート (engine) |

### 2.2 GraphQL のみ

REST に相当するエンドポイントが存在しないため GraphQL を使用。

| フィールド / クエリ                                        | 取得情報                                                                                | 使用プラグイン                  |
| ---------------------------------------------------------- | --------------------------------------------------------------------------------------- | ------------------------------- |
| `User(login)`                                              | ユーザー基本情報 (名前 / bio / アバター / 所属 / ソーシャルアカウント / フォロワー数等) | base                            |
| `Organization(login)`                                      | 組織基本情報                                                                            | base                            |
| `Repository(owner, repo)`                                  | 単一リポジトリ詳細                                                                      | base                            |
| `UserRepositories(login, first, after)`                    | ユーザーのリポジトリ一覧 (ページネーション付き)                                         | base                            |
| `user.contributionsCollection.contributionCalendar`        | コントリビューションカレンダー (週別 / 日別カウント、REST では非公開)                   | calendar / isocalendar / header |
| `user.contributionsCollection.*`                           | コミット / Issue / PR / Review: 過去1年または累計 (`base_indepth`)                      | base                            |
| `user.repositoriesContributedTo(orderBy: STARGAZERS_DESC)` | コントリビュートした他者リポジトリ一覧                                                  | notable                         |
| `user.followers(first: limit)`                             | フォロワー一覧                                                                          | people                          |
| `user.following(first: limit)`                             | フォロー中一覧                                                                          | people                          |
| `user.issues.reactions.content`                            | Issue のリアクション集計                                                                | reactions                       |
| `user.issueComments.reactions.content`                     | Issue コメントのリアクション集計                                                        | reactions                       |
| `user.issues.reactions.user.login`                         | リアクションしたユーザー (`plugin_reactions_ignored` 用)                                | reactions                       |
| `user.issueComments.reactions.user.login`                  | リアクションしたユーザー (`plugin_reactions_ignored` 用)                                | reactions                       |
| `viewer.sponsorshipsAsMaintainer(first: limit)`            | スポンサー一覧 (tier / 開始日)                                                          | sponsors                        |
| `viewer.sponsorshipsAsSponsor(first: limit)`               | スポンサーしている維持者一覧 (tier / 総額)                                              | sponsorships                    |
| `nodes(ids).stargazers` / `repository.stargazers`          | リポジトリのスターガザー時系列                                                          | stargazers                      |
| `user.lists` / `list.items.repository`                     | Star Lists 一覧＋各リスト内リポジトリ (REST に対応エンドポイントなし)                   | starlists                       |
| `user.starredRepositories(orderBy: STARRED_AT_DESC)`       | スターしたリポジトリ一覧 (言語 / ライセンス / 統計付き)                                 | stars                           |
| `user.pinnedItems` / `organization.pinnedItems`            | プロフィールにピン留めされたリポジトリ一覧                                              | repositories(pinned)            |

stargazers プラグインは、最大 10 リポジトリ分の最初の 100 件のスターガザーを 1 回の `nodes(ids)` クエリで読む。グラフの期間や worldmap のためにさらに古いものが必要なリポジトリだけ、`repository.stargazers` で続きのページを読む。名前を隠す private リポジトリは、代わりに REST の `GET /repositories/{id}/stargazers` で読む。

### 2.3 HTML スクレイピング

GitHub API が対応していないため HTML を直接パース。

| URL                                                 | 取得情報                                                                                 | 使用プラグイン                                                       |
| --------------------------------------------------- | ---------------------------------------------------------------------------------------- | -------------------------------------------------------------------- |
| `https://github.com/stars/{user}/topics`            | スターした topics (topic 名 / 説明 / アイコン URL)                                       | topics                                                               |
| `https://github.com/{user}`                         | プロフィールのローカル時刻の横に表示される UTC オフセットと ORCID iD                     | core (`config_timezone` の既定値), JSON / YAML 出力, WASM プラグイン |
| `https://github.com/advisories?query=credit:{user}` | ユーザーがクレジットされたセキュリティアドバイザリ (GHSA / CVE ID、概要、深刻度、公開日) | achievements                                                         |

これらのページの取得とパースはすべて `internal/githubhtml` にあり、プラグインは `plugins.Provider` 経由で使う。`TestLive` テストが各パーサーを実際のページで検証する。

実装: `goquery` で `a[href^="/topics/"]` セレクターにマッチするアンカーを収集し、プロフィールの `itemprop="localTime"` 項目にある `profile-timezone` 要素から `data-hours-ahead-of-utc` を、`itemprop="social"` 項目から `https://orcid.org/` へのリンクを読み取る。

topic が 1 件もない topics ページは `topics` プラグインのエラーとする。GitHub が HTML を変えたか、プラグインに表示するものがないかのどちらかだからである。

プロフィールページは、全プラグインのデータ取得後に deferred fixup として、1 回の実行につき最大 1 回だけ取得する (`Provider.ProfilePage`)。対象はユーザーアカウントで、`config_timezone` が空、出力が JSON / YAML、または `plugins_wasm` に有効なプラグインがある場合に限る。`github_api_rest` か `github_api_graphql` が GitHub Enterprise Server を指す場合は、同じログイン名の github.com のプロフィールは別のアカウントのものなので取得しない。

アドバイザリ検索は、`achievements` が有効で Defender がフィルターで除外されていないユーザーアカウントに限り、25 件ずつ最大 20 ページ読む。プロフィールページと同じく deferred fixup で取得し、集計済みのアチーブメントに Defender を加える。GitHub Enterprise Server では取得しない。最初のページの取得に失敗した場合は警告をログに出し、このアチーブメントを省く。途中のページで失敗した場合やページ数の上限に達した場合も、Defender は GitHub が表示する総数でランク付けし、アドバイザリの一覧が不完全であると警告する。

#### `metrics.run.puppeteer.scrapping` extra

ブラウザは使わない。この extra は upstream の名前のまま残しており、github.com へのすべての取得を制御するものではない。無効にする (`extras.metrics.run.puppeteer.scrapping: false`) と、次のプラグインだけがスキップされる:

| プラグイン | extra が制御するもの                                        |
| ---------- | ----------------------------------------------------------- |
| topics     | `https://github.com/stars/{user}/topics` ページ             |
| starlists  | スターリスト (HTML ではなく GraphQL の `user.lists` で取得) |

`config_timezone` の既定値と ORCID iD のためのプロフィールページ取得、アドバイザリ検索、その他の取得は制御しない。モックデータでの実行 (`use_mocked_data`) では無効になる。

### 2.4 ローカル計算 (API呼び出しなし)

base プラグインが取得済みのデータを加工するだけで追加 API 呼び出しなし。

| データソース                       | 生成情報                                 | 使用プラグイン            |
| ---------------------------------- | ---------------------------------------- | ------------------------- |
| base の `RepositoryList.Languages` | 言語別バイト分布 (standard mode)         | languages                 |
| base の各種統計値                  | 段階別アチーブメントバッジ               | achievements              |
| PushEvent 変更ファイル + go-enry   | 言語判定 (ファイル拡張子 / 内容から推定) | habits, languages(recent) |

> API 呼び出しではない: `languages(indepth)` は各リポジトリのデフォルトブランチを、全履歴付きで bare クローンする (go-git の `PlainCloneContext`、`https://github.com/{owner}/{repo}.git` または `plugin_languages_indepth_custom` で指定した URL、認証情報なし。`:commits` の範囲を指定した場合は全ブランチとタグも取得する)。作者またはコミットメッセージに `commits_authoring` の識別子のいずれかを含む、マージ以外のコミットが追加した行を数え、変更された各ファイルの言語を go-enry で判定する。

---

## 3. REST / GraphQL 両方で取得可能なデータ

以下のデータは REST / GraphQL どちらでも取得できるが、現在の実装は一方を選択している。

| データ                                        | 現在の実装 | REST の代替                              | GraphQL の代替                               |
| --------------------------------------------- | ---------- | ---------------------------------------- | -------------------------------------------- |
| リポジトリ一覧                                | GraphQL    | `GET /users/{login}/repos`               | `user.repositories`                          |
| フォロワー / フォロー中                       | GraphQL    | `GET /users/{login}/followers` 等        | `user.followers` / `user.following`          |
| スターしたリポジトリ                          | GraphQL    | `GET /users/{login}/starred`             | `user.starredRepositories`                   |
| リポジトリのスターガザー一覧                  | GraphQL    | `GET /repos/{owner}/{repo}/stargazers`   | `repository.stargazers`                      |
| リポジトリのコントリビューター一覧 (名前のみ) | REST       | `GET /repos/{owner}/{repo}/contributors` | `repository.defaultBranchRef.target.history` |
| リポジトリのウォッチャー一覧                  | REST       | `GET /repos/{owner}/{repo}/subscribers`  | `repository.watchers`                        |
| リリースアセットのダウンロード数              | REST       | `GET /repos/{owner}/{repo}/releases`     | `repository.releases.releaseAssets`          |

---

## 4. 認証トークン

### Classic PAT (現在使用)

- スコープ検出: `HEAD /` の `X-OAuth-Scopes` レスポンスヘッダー (`scopes.go`)
- 全プラグインが正常動作する
- 最低限必要なスコープ:
  - 基本 (公開情報のみ): `public_repo`
  - traffic プラグイン: `repo`

### Fine-grained PAT (将来対応が必要)

- `X-OAuth-Scopes` ヘッダーを返さないため、現在のスコープ検出が機能しない
- `traffic` プラグインが常にスキップされる
- 必要な権限: traffic → `Metadata: read`
- Classic PAT の廃止アナウンスが出た時点で対応予定

### GitHub Actions の `GITHUB_TOKEN` (installation token)

- `GITHUB_TOKEN` では `Organization.membersWithRole` を読み取れない。ワークフローの `permissions:` でもこの権限は付与できない
- 組織プロフィールの取得時に、GitHub が返したエラーがすべて次の 2 条件を満たす場合に限り、`OrganizationBasic` で公開情報だけを再取得する
  - メッセージが `Resource not accessible by integration` と完全に一致する
  - 対象が `organization.membersWithRole`、`organization.packages`、`organization.sponsorshipsAsSponsor`、`organization.sponsorshipsAsMaintainer` のいずれかである
- レート制限など、ほかのエラーが 1 件でも含まれる場合は再取得しない。再取得に失敗した場合はその原因もログに残す
- 再取得に成功してもメンバー、パッケージ、スポンサーの各件数は 0 のまま。上記のエラーに `membersWithRole` が含まれていた場合、`plugins_errors_fatal: yes` でも `people` はメンバー一覧の取得をスキップする
- `traffic` プラグインはスキップされる: `X-OAuth-Scopes` ヘッダーから読む `repo` OAuth スコープを条件にしており (`scopes.go`)、installation token はスコープヘッダーを持たない

---

## 5. 既知の制限、注意点

### REST: コントリビューター統計が大規模リポジトリで 0 を返す

- `GET /repos/{owner}/{repo}/stats/contributors` は **10,000 コミット超**のリポジトリで `additions` / `deletions` が全件 0 を返す
- GitHub API の仕様上の制限 (回避不可)
- contributors プラグインで全件 0 の場合は警告ログを出力することを推奨

### REST: イベント API はリアルタイムではない

- `GET /users/{login}/events` は最大 **6 時間の遅延**が発生する場合がある
- 「This API is not built to serve real-time use cases」と GitHub ドキュメントに明記
- activity / habits / languages(recent) プラグインで影響を受ける可能性がある
- データプロバイダーはフィードを実行ごとに 1 回だけ取得し、これらのプラグインで共有する。GitHub が返すイベントは最大 300 件 (4 ページ目は HTTP 422)
- コミットやプッシュごとの変更ファイルも同様に 1 回だけ取得し、habits と languages(recent) で共有する

### GraphQL: リリースアセットのダウンロード数がリソース制限で欠ける

- `repository.releases.releaseAssets.downloadCount` は、1 リリースに数百のアセットがあるリポジトリで GitHub のリソース制限を超える。応答は HTTP 200 のまま `RESOURCE_LIMITS_EXCEEDED` エラーを含み、一部の値が欠けるため、合計が実際より小さくなる
- 複数のリポジトリをまとめて問い合わせるクエリは、返しうるノード数の上限を超えるため拒否される
- そのため releases プラグインは、各リリースの全アセットを返す `GET /repos/{owner}/{repo}/releases` を、100 リリースにつき 1 リクエストで読む。GraphQL のリポジトリ一覧で `releases.totalCount` が 0 のリポジトリには問い合わせない
- GitHub が持つのはアセットごとの累計ダウンロード数だけで履歴はないため、いつダウンロードされたかをグラフにはできない

### スター付き topic は HTML ページにしかない

- ユーザーがスターを付けた topic を一覧する REST エンドポイントも GraphQL の `User` フィールドもない。`starredRepositories` と `/users/{username}/starred` が返すのはリポジトリだけである
- GraphQL で分かるのは topic 側からのみで、トークン所有者についての `Topic.viewerHasStarred` と、`Topic.stargazers` がある (後者は 2026 年 12 月の確認時にサーバーエラーを返した)。どちらも対象の topic が事前に分かっている必要がある

### Fine-grained PAT: スコープ検出が機能しない

- `scopes.go` の `X-OAuth-Scopes` ヘッダー読み取りは Classic PAT 専用
- Fine-grained PAT では `X-Accepted-GitHub-Permissions` ヘッダーを使う必要がある
- 対策: スコープ事前チェックの代わりに楽観的呼び出し＋ 403 を graceful skip に変更する

```go
// 推奨修正 (traffic プラグイン例)
result, err := rest.TrafficViews(ctx, owner, repo)
if err != nil {
    var apiErr *githubapi.HTTPError
    if errors.As(err, &apiErr) && apiErr.StatusCode == 403 {
        return skip("insufficient permissions (repo write access required)")
    }
    return err
}
```
