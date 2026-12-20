# 出力の比較

各プラグインの出力を並べて比較できます。

- **左列**は[`lowlighter/metrics`](https://github.com/lowlighter/metrics)でlowlighterのプロフィールを描画したものです。画像は[`docs/original_examples/`](original_examples/)にあります。
- **中央列**は`lowlighter/metrics@v3.34`でmjun0812のデータを描画したものです。画像は[`docs/reference_examples/`](reference_examples/)にあります。
- **右列**はこのプロジェクトのGo実装でmjun0812のデータを描画したものです。画像は[`docs/examples/`](examples/)にあります。

左列は対象ユーザーが異なるため、数値は一致しません。中央列と右列は同じデータを使っているので、DOM構造とレイアウトが一致するかを比較できます。

## テンプレート

| 種類       | `lowlighter/metrics` (lowlighterのデータ)                        | `lowlighter/metrics` (mjun0812のデータ)                           | Go (mjun0812)                                           |
| ---------- | ---------------------------------------------------------------- | ----------------------------------------------------------------- | ------------------------------------------------------- |
| classic    | <img src="original_examples/metrics.classic.svg" width="420">    | <img src="reference_examples/metrics.classic.svg" width="420">    | <img src="examples/metrics-classic.svg" width="420">    |
| repository | <img src="original_examples/metrics.repository.svg" width="420"> | <img src="reference_examples/metrics.repository.svg" width="420"> | <img src="examples/metrics-repository.svg" width="420"> |

## プラグイン

### languages

| `lowlighter/metrics` (lowlighterのデータ)                              | `lowlighter/metrics` (mjun0812のデータ)                                 | Go (`plugin-languages.svg`)                           |
| ---------------------------------------------------------------------- | ----------------------------------------------------------------------- | ----------------------------------------------------- |
| <img src="original_examples/metrics.plugin.languages.svg" width="420"> | <img src="reference_examples/metrics.plugin.languages.svg" width="420"> | <img src="examples/plugin-languages.svg" width="420"> |

#### バリエーション: details

| `lowlighter/metrics` (lowlighterのデータ)                                      | `lowlighter/metrics` (mjun0812のデータ)                                         | Go                                                            |
| ------------------------------------------------------------------------------ | ------------------------------------------------------------------------------- | ------------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.languages.details.svg" width="420"> | <img src="reference_examples/metrics.plugin.languages.details.svg" width="420"> | <img src="examples/plugin-languages-details.svg" width="420"> |

#### バリエーション: recent

| `lowlighter/metrics` (lowlighterのデータ)                                     | `lowlighter/metrics` (mjun0812のデータ)                               | Go                                                           |
| ----------------------------------------------------------------------------- | --------------------------------------------------------------------- | ------------------------------------------------------------ |
| <img src="original_examples/metrics.plugin.languages.recent.svg" width="420"> | — _`lowlighter/metrics` v3.34の不具合(`recent.mjs`でTypeErrorが発生)_ | <img src="examples/plugin-languages-recent.svg" width="420"> |

#### バリエーション: indepth

| `lowlighter/metrics` (lowlighterのデータ)                                      | `lowlighter/metrics` (mjun0812のデータ)                                         | Go                                                            |
| ------------------------------------------------------------------------------ | ------------------------------------------------------------------------------- | ------------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.languages.indepth.svg" width="420"> | <img src="reference_examples/metrics.plugin.languages.indepth.svg" width="420"> | <img src="examples/plugin-languages-indepth.svg" width="420"> |

### activity

| `lowlighter/metrics` (lowlighterのデータ)                             | `lowlighter/metrics` (mjun0812のデータ)                                                  | Go (`plugin-activity.svg`)                           |
| --------------------------------------------------------------------- | ---------------------------------------------------------------------------------------- | ---------------------------------------------------- |
| <img src="original_examples/metrics.plugin.activity.svg" width="420"> | — _`lowlighter/metrics` v3.34の不具合(`TypeError: Cannot read properties of undefined`)_ | <img src="examples/plugin-activity.svg" width="420"> |

### achievements

| `lowlighter/metrics` (lowlighterのデータ)                                 | `lowlighter/metrics` (mjun0812のデータ)                                                       | Go (`plugin-achievements.svg`)                           |
| ------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- | -------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.achievements.svg" width="420"> | — _GitHubがProjects (classic) APIを廃止したため、`lowlighter/metrics`は`NOT_FOUND`を返します_ | <img src="examples/plugin-achievements.svg" width="420"> |

#### バリエーション: compact

| `lowlighter/metrics` (lowlighterのデータ)                                         | `lowlighter/metrics` (mjun0812のデータ)                                                       | Go                                                               |
| --------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.achievements.compact.svg" width="420"> | — _GitHubがProjects (classic) APIを廃止したため、`lowlighter/metrics`は`NOT_FOUND`を返します_ | <img src="examples/plugin-achievements-compact.svg" width="420"> |

### repositories

| `lowlighter/metrics` (lowlighterのデータ)                                 | `lowlighter/metrics` (mjun0812のデータ)                                    | Go (`plugin-repositories.svg`)                           |
| ------------------------------------------------------------------------- | -------------------------------------------------------------------------- | -------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.repositories.svg" width="420"> | <img src="reference_examples/metrics.plugin.repositories.svg" width="420"> | <img src="examples/plugin-repositories.svg" width="420"> |

#### バリエーション: pinned

| `lowlighter/metrics` (lowlighterのデータ)                                        | `lowlighter/metrics` (mjun0812のデータ)                                           | Go                                                              |
| -------------------------------------------------------------------------------- | --------------------------------------------------------------------------------- | --------------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.repositories.pinned.svg" width="420"> | <img src="reference_examples/metrics.plugin.repositories.pinned.svg" width="420"> | <img src="examples/plugin-repositories-pinned.svg" width="420"> |

### isocalendar

| `lowlighter/metrics` (lowlighterのデータ)                                | `lowlighter/metrics` (mjun0812のデータ)                                   | Go (`plugin-isocalendar.svg`)                           |
| ------------------------------------------------------------------------ | ------------------------------------------------------------------------- | ------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.isocalendar.svg" width="420"> | <img src="reference_examples/metrics.plugin.isocalendar.svg" width="420"> | <img src="examples/plugin-isocalendar.svg" width="420"> |

#### バリエーション: fullyear

| `lowlighter/metrics` (lowlighterのデータ)                                         | `lowlighter/metrics` (mjun0812のデータ)                                            | Go                                                               |
| --------------------------------------------------------------------------------- | ---------------------------------------------------------------------------------- | ---------------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.isocalendar.fullyear.svg" width="420"> | <img src="reference_examples/metrics.plugin.isocalendar.fullyear.svg" width="420"> | <img src="examples/plugin-isocalendar-fullyear.svg" width="420"> |

### calendar

| `lowlighter/metrics` (lowlighterのデータ)                             | `lowlighter/metrics` (mjun0812のデータ)                                | Go (`plugin-calendar.svg`)                           |
| --------------------------------------------------------------------- | ---------------------------------------------------------------------- | ---------------------------------------------------- |
| <img src="original_examples/metrics.plugin.calendar.svg" width="420"> | <img src="reference_examples/metrics.plugin.calendar.svg" width="420"> | <img src="examples/plugin-calendar.svg" width="420"> |

#### バリエーション: full

| `lowlighter/metrics` (lowlighterのデータ)                                  | `lowlighter/metrics` (mjun0812のデータ)                                     | Go                                                        |
| -------------------------------------------------------------------------- | --------------------------------------------------------------------------- | --------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.calendar.full.svg" width="420"> | <img src="reference_examples/metrics.plugin.calendar.full.svg" width="420"> | <img src="examples/plugin-calendar-full.svg" width="420"> |

### habits

| `lowlighter/metrics` (lowlighterのデータ)                                  | `lowlighter/metrics` (mjun0812のデータ)                                                       | Go (`plugin-habits.svg`)                           |
| -------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- | -------------------------------------------------- |
| <img src="original_examples/metrics.plugin.habits.charts.svg" width="420"> | — _`lowlighter/metrics` v3.34の不具合(`TypeError: Cannot destructure 'author' of undefined`)_ | <img src="examples/plugin-habits.svg" width="420"> |

#### バリエーション: facts

| `lowlighter/metrics` (lowlighterのデータ)                                 | `lowlighter/metrics` (mjun0812のデータ)                                                       | Go                                                       |
| ------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- | -------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.habits.facts.svg" width="420"> | — _`lowlighter/metrics` v3.34の不具合(`TypeError: Cannot destructure 'author' of undefined`)_ | <img src="examples/plugin-habits-facts.svg" width="420"> |

#### バリエーション: charts

| `lowlighter/metrics` (lowlighterのデータ)                                  | `lowlighter/metrics` (mjun0812のデータ)                                                       | Go                                                        |
| -------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------- | --------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.habits.charts.svg" width="420"> | — _`lowlighter/metrics` v3.34の不具合(`TypeError: Cannot destructure 'author' of undefined`)_ | <img src="examples/plugin-habits-charts.svg" width="420"> |

### stars

| `lowlighter/metrics` (lowlighterのデータ)                          | `lowlighter/metrics` (mjun0812のデータ)                             | Go (`plugin-stars.svg`)                           |
| ------------------------------------------------------------------ | ------------------------------------------------------------------- | ------------------------------------------------- |
| <img src="original_examples/metrics.plugin.stars.svg" width="420"> | <img src="reference_examples/metrics.plugin.stars.svg" width="420"> | <img src="examples/plugin-stars.svg" width="420"> |

### topics

| `lowlighter/metrics` (lowlighterのデータ)                           | `lowlighter/metrics` (mjun0812のデータ)                              | Go (`plugin-topics.svg`)                           |
| ------------------------------------------------------------------- | -------------------------------------------------------------------- | -------------------------------------------------- |
| <img src="original_examples/metrics.plugin.topics.svg" width="420"> | <img src="reference_examples/metrics.plugin.topics.svg" width="420"> | <img src="examples/plugin-topics.svg" width="420"> |

#### バリエーション: icons

| `lowlighter/metrics` (lowlighterのデータ)                                 | `lowlighter/metrics` (mjun0812のデータ)                                    | Go                                                                     |
| ------------------------------------------------------------------------- | -------------------------------------------------------------------------- | ---------------------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.topics.icons.svg" width="420"> | <img src="reference_examples/metrics.plugin.topics.icons.svg" width="420"> | — _サンプルユーザーがスターを付けたリポジトリにはトピックがありません_ |

### starlists

| `lowlighter/metrics` (lowlighterのデータ)                              | `lowlighter/metrics` (mjun0812のデータ)                                 | Go (`plugin-starlists.svg`)                           |
| ---------------------------------------------------------------------- | ----------------------------------------------------------------------- | ----------------------------------------------------- |
| <img src="original_examples/metrics.plugin.starlists.svg" width="420"> | <img src="reference_examples/metrics.plugin.starlists.svg" width="420"> | <img src="examples/plugin-starlists.svg" width="420"> |

#### バリエーション: languages

| `lowlighter/metrics` (lowlighterのデータ)                                        | `lowlighter/metrics` (mjun0812のデータ)          | Go                                               |
| -------------------------------------------------------------------------------- | ------------------------------------------------ | ------------------------------------------------ |
| <img src="original_examples/metrics.plugin.starlists.languages.svg" width="420"> | — _サンプルユーザーにはスターリストがありません_ | — _サンプルユーザーにはスターリストがありません_ |

### people

| `lowlighter/metrics` (lowlighterのデータ)                                     | `lowlighter/metrics` (mjun0812のデータ)                              | Go (`plugin-people.svg`)                           |
| ----------------------------------------------------------------------------- | -------------------------------------------------------------------- | -------------------------------------------------- |
| <img src="original_examples/metrics.plugin.people.followers.svg" width="420"> | <img src="reference_examples/metrics.plugin.people.svg" width="420"> | <img src="examples/plugin-people.svg" width="420"> |

#### バリエーション: repository

| `lowlighter/metrics` (lowlighterのデータ)                                      | `lowlighter/metrics` (mjun0812のデータ)                                         | Go                                                            |
| ------------------------------------------------------------------------------ | ------------------------------------------------------------------------------- | ------------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.people.repository.svg" width="420"> | <img src="reference_examples/metrics.repository.plugin.people.svg" width="420"> | <img src="examples/plugin-people-repo-types.svg" width="420"> |

### notable

| `lowlighter/metrics` (lowlighterのデータ)                            | `lowlighter/metrics` (mjun0812のデータ)                               | Go (`plugin-notable.svg`)                           |
| -------------------------------------------------------------------- | --------------------------------------------------------------------- | --------------------------------------------------- |
| <img src="original_examples/metrics.plugin.notable.svg" width="420"> | <img src="reference_examples/metrics.plugin.notable.svg" width="420"> | <img src="examples/plugin-notable.svg" width="420"> |

#### バリエーション: indepth

| `lowlighter/metrics` (lowlighterのデータ)                                    | `lowlighter/metrics` (mjun0812のデータ)                                       | Go                                                          |
| ---------------------------------------------------------------------------- | ----------------------------------------------------------------------------- | ----------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.notable.indepth.svg" width="420"> | <img src="reference_examples/metrics.plugin.notable.indepth.svg" width="420"> | <img src="examples/plugin-notable-indepth.svg" width="420"> |

### contributors

| `lowlighter/metrics` (lowlighterのデータ)                                            | `lowlighter/metrics` (mjun0812のデータ)                                               | Go                                                                          |
| ------------------------------------------------------------------------------------ | ------------------------------------------------------------------------------------- | --------------------------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.contributors.categories.svg" width="420"> | <img src="reference_examples/metrics.repository.plugin.contributors.svg" width="420"> | <img src="examples/plugin-contributors-repo-contributions.svg" width="420"> |

#### バリエーション: contributions

| `lowlighter/metrics` (lowlighterのデータ)                                               | `lowlighter/metrics` (mjun0812のデータ)                                               | Go                                                                          |
| --------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------- | --------------------------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.contributors.contributions.svg" width="420"> | <img src="reference_examples/metrics.repository.plugin.contributors.svg" width="420"> | <img src="examples/plugin-contributors-repo-contributions.svg" width="420"> |

### reactions

| `lowlighter/metrics` (lowlighterのデータ)                              | `lowlighter/metrics` (mjun0812のデータ)                                 | Go (`plugin-reactions.svg`)                           |
| ---------------------------------------------------------------------- | ----------------------------------------------------------------------- | ----------------------------------------------------- |
| <img src="original_examples/metrics.plugin.reactions.svg" width="420"> | <img src="reference_examples/metrics.plugin.reactions.svg" width="420"> | <img src="examples/plugin-reactions.svg" width="420"> |

### sponsors

| `lowlighter/metrics` (lowlighterのデータ)                             | `lowlighter/metrics` (mjun0812のデータ)                                | Go (`plugin-sponsors.svg`)                           |
| --------------------------------------------------------------------- | ---------------------------------------------------------------------- | ---------------------------------------------------- |
| <img src="original_examples/metrics.plugin.sponsors.svg" width="420"> | <img src="reference_examples/metrics.plugin.sponsors.svg" width="420"> | <img src="examples/plugin-sponsors.svg" width="420"> |

#### バリエーション: full

| `lowlighter/metrics` (lowlighterのデータ)                                  | `lowlighter/metrics` (mjun0812のデータ)      | Go                                           |
| -------------------------------------------------------------------------- | -------------------------------------------- | -------------------------------------------- |
| <img src="original_examples/metrics.plugin.sponsors.full.svg" width="420"> | — _サンプルユーザーにはスポンサーがいません_ | — _サンプルユーザーにはスポンサーがいません_ |

### sponsorships

| `lowlighter/metrics` (lowlighterのデータ)                                 | `lowlighter/metrics` (mjun0812のデータ)                                    | Go (`plugin-sponsorships.svg`)                           |
| ------------------------------------------------------------------------- | -------------------------------------------------------------------------- | -------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.sponsorships.svg" width="420"> | <img src="reference_examples/metrics.plugin.sponsorships.svg" width="420"> | <img src="examples/plugin-sponsorships.svg" width="420"> |

### stargazers

| `lowlighter/metrics` (lowlighterのデータ)                               | `lowlighter/metrics` (mjun0812のデータ)                                  | Go (`plugin-stargazers.svg`)                           |
| ----------------------------------------------------------------------- | ------------------------------------------------------------------------ | ------------------------------------------------------ |
| <img src="original_examples/metrics.plugin.stargazers.svg" width="420"> | <img src="reference_examples/metrics.plugin.stargazers.svg" width="420"> | <img src="examples/plugin-stargazers.svg" width="420"> |

#### バリエーション: graph

| `lowlighter/metrics` (lowlighterのデータ)                                     | `lowlighter/metrics` (mjun0812のデータ)                                        | Go                                                           |
| ----------------------------------------------------------------------------- | ------------------------------------------------------------------------------ | ------------------------------------------------------------ |
| <img src="original_examples/metrics.plugin.stargazers.graph.svg" width="420"> | <img src="reference_examples/metrics.plugin.stargazers.graph.svg" width="420"> | <img src="examples/plugin-stargazers-graph.svg" width="420"> |

#### バリエーション: worldmap

Go版は地図の生成にGeoNamesとNatural Earthを組み込み、オフラインで処理します。上流版はGoogle Maps Geocoding APIを使って実行時に地図を生成するため、中央列の画像は参照用ワークフローで再生成します。

| `lowlighter/metrics` (lowlighterのデータ)                                        | `lowlighter/metrics` (mjun0812のデータ) | Go                                                              |
| -------------------------------------------------------------------------------- | --------------------------------------- | --------------------------------------------------------------- |
| <img src="original_examples/metrics.plugin.stargazers.worldmap.svg" width="420"> | _(pending reference regen)_             | <img src="examples/plugin-stargazers-worldmap.svg" width="420"> |

### traffic

| `lowlighter/metrics` (lowlighterのデータ)                            | `lowlighter/metrics` (mjun0812のデータ)                               | Go (`plugin-traffic.svg`)                           |
| -------------------------------------------------------------------- | --------------------------------------------------------------------- | --------------------------------------------------- |
| <img src="original_examples/metrics.plugin.traffic.svg" width="420"> | <img src="reference_examples/metrics.plugin.traffic.svg" width="420"> | <img src="examples/plugin-traffic.svg" width="420"> |

## リポジトリモード

`--template repository --user mjun0812 --repo flash-attention-prebuild-wheels`.

| 種類         | `lowlighter/metrics` (mjun0812のデータ)                                               | Go                                                                          |
| ------------ | ------------------------------------------------------------------------------------- | --------------------------------------------------------------------------- |
| repository   | <img src="reference_examples/metrics.repository.svg" width="420">                     | <img src="examples/metrics-repository.svg" width="420">                     |
| languages    | <img src="reference_examples/metrics.repository.plugin.languages.svg" width="420">    | <img src="examples/plugin-languages-repo.svg" width="420">                  |
| contributors | <img src="reference_examples/metrics.repository.plugin.contributors.svg" width="420"> | <img src="examples/plugin-contributors-repo-contributions.svg" width="420"> |
| people       | <img src="reference_examples/metrics.repository.plugin.people.svg" width="420">       | <img src="examples/plugin-people-repo-types.svg" width="420">               |
| stargazers   | <img src="reference_examples/metrics.repository.plugin.stargazers.svg" width="420">   | <img src="examples/plugin-base-repo.svg" width="420">                       |
