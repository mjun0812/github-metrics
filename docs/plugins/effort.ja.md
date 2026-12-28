<!-- AUTOGEN_START: title-and-description -->
# プラグイン: effort

アカウントのリポジトリを一から書くとどれだけの作業になるか（人月の工数、期間、必要な開発者数、費用）を見積もります。見積もりは、scc で数えた各リポジトリのコード行数と、ソフトウェアのコスト見積もりモデル COCOMO II、SEER-SEM、基本 COCOMO 81 から計算します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![effort sample](../examples/plugin-effort.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_effort"></a>`plugin_effort` | 開発工数を表示します。(**プライベートリポジトリは認証なしでクローンするため、クローンに失敗し、見積もりから除外されてエラーとして報告されます**)<br><br>行数を数えるために各リポジトリをクローンするため（最新のコミットのみで履歴は取得しません）、リポジトリの多いアカウントでは時間がかかります。 | `no` | no | boolean |
| <a id="plugin_effort_models"></a>`plugin_effort_models` | 見積もりに使うモデルを指定します。<br><br>モデルごとに、合計の表に 1 行、所有者とリポジトリの表に 1 列が加わります。<br>- `cocomo`: COCOMO II。最も広く使われているモデル<br>- `seer`: SEER-SEM。公開されている中核の式による<br>- `basic`: 基本 COCOMO 81。Open Hub が使う、古く単純なモデル。COCOMO II より見積もりが小さくなります | `cocomo, seer, basic` | no | array (値: `cocomo`, `seer`, `basic`) |
| <a id="plugin_effort_skipped"></a>`plugin_effort_skipped` | 見積もりから除外するリポジトリを指定します。([`repositories_skipped`](core.ja.md#repositories_skipped) を継承) | — | no | array |
| <a id="plugin_effort_contributed_repositories"></a>`plugin_effort_contributed_repositories` | コミットした他アカウントのリポジトリも含めます。<br><br>ユーザーのみ。ユーザーがコミットした他のユーザーや Organization のリポジトリも数え、所有者の表ではそれぞれの所有者の下に表示します。 | `no` | no | boolean |
| <a id="plugin_effort_counted_code"></a>`plugin_effort_counted_code` | 見積もりの元になる行数に数えるコードの種類を指定します。<br><br>- `logic`: Go、Python、Shell などのプログラミング言語<br>- `markup`: HTML、CSS、SCSS、Vue などのマークアップ言語<br>- `build`: Makefile、CMake、Meson、Bazel、Gradle、Maven POM、Ant、Dockerfile、autoconf などのビルドスクリプト<br><br>データや文章のファイル（JSON、YAML、Markdown など）と、ベンダー・生成・ドキュメントのファイルは数えません。 | `logic, markup, build` | no | array (値: `logic`, `markup`, `build`) |
| <a id="plugin_effort_sections"></a>`plugin_effort_sections` | 表示するセクションを指定します。<br><br>- `totals`: すべてのリポジトリを合わせた、モデルごとの 1 行<br>- `owners`: 所有者（ユーザーまたは Organization）ごとに、そのリポジトリを合わせた 1 行。所有者が複数のときのみ表示します<br>- `repositories`: リポジトリごとの 1 行。大きい順 | `totals, owners, repositories` | no | array (値: `totals`, `owners`, `repositories`) |
| <a id="plugin_effort_display_limit"></a>`plugin_effort_display_limit` | 所有者とリポジトリのセクションに表示する最大の行数を指定します。<br><br>大きい順に表示します。上限を超えた所有者は 1 行にまとめます。上限を超えたリポジトリは表示しませんが、合計には含まれます。 | `6` | no | number (1–30) |
| <a id="plugin_effort_annual_salary"></a>`plugin_effort_annual_salary` | 開発者 1 人の年収を指定します。<br><br>工数を費用に換算するのに使います。既定値は scc のものです。`0` で費用を表示しません。 | `56286` | no | number (0–1e+07; 0: なし) |
| <a id="plugin_effort_salary_overhead"></a>`plugin_effort_salary_overhead` | 開発者を雇う費用を、年収の倍率で指定します。<br><br>福利厚生、機材、オフィス、管理などを含みます。既定値は scc のものです。 | `2.4` | no | number (1–10) |
| <a id="plugin_effort_currency_symbol"></a>`plugin_effort_currency_symbol` | 費用の前に表示する通貨記号を指定します。<br><br>費用は換算しないため、年収も同じ通貨で指定してください。 | `$` | no | string |
| <a id="plugin_effort_cocomo_scale_factors"></a>`plugin_effort_cocomo_scale_factors` | COCOMO II のスケールファクタを指定します。<br><br>コードが大きくなるにつれて工数が増える速さを左右するプロジェクトの評価を、`factor=rating` のカンマ区切りで指定します。指定しないファクタは `nominal` です。<br><br>ファクタ:<br>- `prec`: チームがこの種のプロジェクトにどれだけ慣れているか<br>- `flex`: 決まった要件やプロセスにどれだけ縛られないか<br>- `resl`: 設計とそのリスクをどれだけ早く詰めるか<br>- `team`: 関係者がどれだけうまく協力できるか<br>- `pmat`: 開発プロセスがどれだけ成熟しているか<br><br>評価（工数の多い順）: `very_low`、`low`、`nominal`、`high`、`very_high`、`extra_high` | — | no | string |
| <a id="plugin_effort_cocomo_effort_adjustment"></a>`plugin_effort_cocomo_effort_adjustment` | COCOMO II の工数に掛ける係数を指定します。<br><br>COCOMO II は製品の複雑さ、求められる信頼性、チームの能力、ツールなど、さらに 17 の観点でプロジェクトを評価し、この値はそれらを合わせた効果です。 易しいプロジェクトや強いチームなら `1` 未満、難しいプロジェクトや弱いチームなら `1` より大きくします。 | `1` | no | number (0.01–100) |
| <a id="plugin_effort_seer_technology_constant"></a>`plugin_effort_seer_technology_constant` | SEER-SEM の技術定数を指定します。<br><br>チームとツールの生産性を表し、大きいほど工数が少なく期間が短くなります。 SEER-SEM 自体は非公開のデータの評価からこの値を求めるため、実際の工数がわかっているプロジェクトに合わせて調整してください。既定値では、10,000 行で SEER-SEM と COCOMO II がほぼ同じ工数になります。 | `10000` | no | number (100–50000) |
| <a id="plugin_effort_seer_staffing_complexity"></a>`plugin_effort_seer_staffing_complexity` | SEER-SEM の要員投入の複雑度を指定します。<br><br>プロジェクトに開発者をどれだけ速く加えられるかを、`4`（ゆっくり）から `28`（すばやく）で表します。大きいほど期間は短く、工数は多くなります。 | `15` | no | number (4–28) |
| <a id="plugin_effort_basic_project_type"></a>`plugin_effort_basic_project_type` | 基本 COCOMO 81 のプロジェクトの種類を指定します。<br><br>プロジェクトの厳しさで、基本モデルの定数が決まります。<br>- `organic`: 慣れた仕事を柔軟な要件で進める小さなチーム。Open Hub はこれを前提にします<br>- `semi-detached`: 経験の混ざったチームで、要件の一部が固定<br>- `embedded`: ハードウェア・ソフトウェア・運用の厳しい制約がある | `organic` | no | string (値: `organic`, `semi-detached`, `embedded`) |
| <a id="plugin_effort_analysis_timeout"></a>`plugin_effort_analysis_timeout` | すべてのリポジトリのクローンと行数の集計にかけられる時間（分）を指定します。<br><br>時間切れになると、処理中のリポジトリは [`plugin_effort_analysis_timeout_repositories`](effort.ja.md#plugin_effort_analysis_timeout_repositories) の時間切れと同じ扱いで打ち切られ、それまでに始まらなかったリポジトリは除外されます。 | `15` | no | number (1–60) |
| <a id="plugin_effort_analysis_timeout_repositories"></a>`plugin_effort_analysis_timeout_repositories` | リポジトリ 1 つのクローンと行数の集計にかけられる時間（分）を指定します。<br><br>集計中に時間切れになると、それまでに数えた行数を使います。クローン中に時間切れになると、そのリポジトリは除外されます。 | `5` | no | number (0–15; 0: 制限なし) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_effort: yes
    repositories_private: exclude
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_effort=yes \
  --plugin repositories_private=exclude
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/effort/metadata.yml`](../../assets/plugins/effort/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization, repository
- 必要なスコープ: public_access
