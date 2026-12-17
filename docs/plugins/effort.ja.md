<!-- AUTOGEN_START: title-and-description -->
# プラグイン: effort

アカウントのリポジトリを一から書くとどれだけの作業になるか（人月の工数、期間、必要な開発者数、費用）を見積もります。見積もりは、scc で数えた各リポジトリのコード行数と、ソフトウェアのコスト見積もりモデル COCOMO II、SEER-SEM、基本 COCOMO 81 から計算します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

サンプルはまだレンダリングされていません。regen-doc-samples ワークフローが追加します。

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_effort"></a>`plugin_effort` | 開発工数を表示します。(**プライベートリポジトリは認証なしでクローンするため、クローンに失敗し、見積もりから除外されてエラーとして報告されます**) | `no` | no | boolean |
| <a id="plugin_effort_models"></a>`plugin_effort_models` | 見積もりに使うモデルを指定します。 | `cocomo, seer, basic` | no | array |
| <a id="plugin_effort_skipped"></a>`plugin_effort_skipped` | 見積もりから除外するリポジトリを指定します。([`repositories_skipped`](core.ja.md#repositories_skipped) を継承) | `` | no | array |
| <a id="plugin_effort_contributed_repositories"></a>`plugin_effort_contributed_repositories` | コミットした他アカウントのリポジトリも含めます。 | `no` | no | boolean |
| <a id="plugin_effort_counted_code"></a>`plugin_effort_counted_code` | 見積もりの元になる行数に数えるコードの種類を指定します。 | `logic, markup, build` | no | array |
| <a id="plugin_effort_sections"></a>`plugin_effort_sections` | 表示するセクションを指定します。 | `totals, owners, repositories` | no | array |
| <a id="plugin_effort_display_limit"></a>`plugin_effort_display_limit` | 所有者とリポジトリのセクションに表示する最大の行数を指定します。 | `6` | no | number (1–30) |
| <a id="plugin_effort_annual_salary"></a>`plugin_effort_annual_salary` | 開発者 1 人の年収を指定します。 | `56286` | no | number (0–1e+07) |
| <a id="plugin_effort_salary_overhead"></a>`plugin_effort_salary_overhead` | 開発者を雇う費用を、年収の倍率で指定します。 | `2.4` | no | number (1–10) |
| <a id="plugin_effort_currency_symbol"></a>`plugin_effort_currency_symbol` | 費用の前に表示する通貨記号を指定します。 | `$` | no | string |
| <a id="plugin_effort_cocomo_scale_factors"></a>`plugin_effort_cocomo_scale_factors` | COCOMO II のスケールファクタを指定します。 | `` | no | string |
| <a id="plugin_effort_cocomo_effort_adjustment"></a>`plugin_effort_cocomo_effort_adjustment` | COCOMO II の工数に掛ける係数を指定します。 | `1` | no | number (0.01–100) |
| <a id="plugin_effort_seer_technology_constant"></a>`plugin_effort_seer_technology_constant` | SEER-SEM の技術定数を指定します。 | `10000` | no | number (100–50000) |
| <a id="plugin_effort_seer_staffing_complexity"></a>`plugin_effort_seer_staffing_complexity` | SEER-SEM の要員投入の複雑度を指定します。 | `15` | no | number (4–28) |
| <a id="plugin_effort_basic_project_type"></a>`plugin_effort_basic_project_type` | 基本 COCOMO 81 のプロジェクトの種類を指定します。 | `organic` | no | string |
| <a id="plugin_effort_analysis_timeout"></a>`plugin_effort_analysis_timeout` | すべてのリポジトリのクローンと行数の集計にかけられる時間（分）を指定します。 | `15` | no | number (1–60) |
| <a id="plugin_effort_analysis_timeout_repositories"></a>`plugin_effort_analysis_timeout_repositories` | リポジトリ 1 つのクローンと行数の集計にかけられる時間（分）を指定します。 | `5` | no | number (0–15; 0: 制限なし) |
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
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_effort=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/effort/metadata.yml`](../../assets/plugins/effort/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization, repository
- 必要なスコープ: public_access
