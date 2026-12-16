# 設定と入力

入力は `lowlighter/metrics` `action.yml` と互換のフラットなキー空間で表現される。パースは `internal/action.ParseInputs` (env) と `internal/action.CLIFlags` (フラグ) が担う。

## 目次

- [1. 入力の解決順](#1-入力の解決順)
- [2. 入力の命名体系](#2-入力の命名体系)
- [3. CLI フラグ](#3-cli-フラグ)
- [4. `--config` YAML](#4---config-yaml)
- [5. metadata.yml と action.yml](#5-metadatayml-と-actionyml)

---

## 1. 入力の解決順

単一バイナリが Action と CLI を兼ねる (#646) ため、両者は同じ入力パイプラインを通る。優先順位は高い順に:

1. **CLI フラグ** (`--user` / `--plugin key=value` など)
2. **`--config <path>.yaml`** で読み込んだ値 (`--config` がなければ `config` 入力が指すファイルの値)
3. **`INPUT_<UPPER>` 環境変数 / `INPUTS` JSON** (Action ランナーが `action.yml` から生成)
4. **`metadata.yml` のデフォルト値** (`action.yml` の `default` と同じ値。未指定の入力は `assembleInputs` が埋める。Action経由ではrunnerが `INPUT_<UPPER>` として渡してくる)

`INPUT_<KEY>` は入力名を大文字化し `.` を `_` に置換したもの (例: `config_timezone` → `INPUT_CONFIG_TIMEZONE`)。`--no-env` を渡すと env レイヤをスキップし、CLI フラグのみで解決する。

> `lowlighter/metrics` にあった `config_presets` (`--preset`) と一括 `--plugins` フラグは現在の実装には存在しない。プラグインは `plugin_<slug>` で個別に有効化する。`plugin_stargazers_worldmap_token` と `plugin_stargazers_worldmap_sample` もない。世界地図はオフラインでジオコーディングするため Google Maps のトークンは不要で、取得したスターゲイザーのうち所在地を特定できた人を抽出せずに地図に載せる。これらの削除済み入力に上流のデフォルト (空、sample は `0`) 以外の値を設定すると警告をログに出して無視する。

## 2. 入力の命名体系

| 接頭辞                   | 意味                                 | 例                                                                                                                                                                       |
| ------------------------ | ------------------------------------ | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `plugin_<slug>`          | プラグインの有効化                   | `plugin_languages`, `plugin_achievements`                                                                                                                                |
| `plugin_<slug>_<option>` | プラグインのオプション               | `plugin_achievements_threshold`, `plugin_activity_limit`, `plugin_calendar_limit`                                                                                        |
| `chrome_<section>`       | カード枠のセクションゲート (boolean) | `chrome_header`, `chrome_activity`, `chrome_community`, `chrome_repositories`, `chrome_metadata`, `chrome_introduction`                                                  |
| `config_<name>`          | 全体設定                             | `config_display`, `config_animations`, `config_timezone`, `config_locale_datetime`, `config_base64`, `config_order`, `config_octicon`, `config_output`, `config_padding` |

> `chrome_*` の「chrome」は **カードの枠 (UI 用語)** で、ブラウザとは無関係。`lowlighter/metrics` の `base=<csv>` / `plugin_base_<section>` 形式は v3.0 (#649 / #652) で廃止され、受理されない。

その他の主要な core 入力 (`assets/plugins/core/metadata.yml`): `token` (GitHub PAT), `user`, `repo`, `template`, `filename`, `output_dir`, `combined`, `output_action` (commit / pull-request), `output_condition` (`data-changed` 等), `committer_*`, `repositories_private` (`show` / `hide` / `exclude`), `optimize`, `debug_flags`, `github_api_rest` / `github_api_graphql` (GitHub Enterprise 用エンドポイント)。

## 3. CLI フラグ

`internal/action/cli.go` (`ParseFlags`) が受け付けるフラグ:

| フラグ                                          | 対応する入力             | 備考                                                                                 |
| ----------------------------------------------- | ------------------------ | ------------------------------------------------------------------------------------ |
| `--user <login>`                                | `user`                   |                                                                                      |
| `--template <name>`                             | `template`               | 既定 `classic`                                                                       |
| `--repo <name>`                                 | `repo`                   | `--template=repository` で必須                                                       |
| `--plugin key=value`                            | 任意の入力               | 繰り返し可。最も強い上書き                                                           |
| `--output svg\|png\|jpeg\|json\|yaml\|markdown` | `config_output`          | 既定 `svg`                                                                           |
| `--filename <path>`                             | `filename`               | `-` で stdout。指定すると `--combined` を含意 (`markdown` では `-` 以外のパスを除く) |
| `--output-dir <dir>`                            | `output_dir`             | プラグイン別 SVG 出力 (既定モード)                                                   |
| `--combined`                                    | `combined`               | 単一 SVG モード                                                                      |
| `--config <path>.yaml`                          | ([§4](#4---config-yaml)) |                                                                                      |
| `--dryrun`                                      | `dryrun`                 | 出力ファイル・commit / PR なし (`-` は出力)                                          |
| `--no-env`                                      | —                        | env レイヤを無視                                                                     |

ユーザーが明示的に渡したフラグ (`fs.Visit`) のみが env 値を上書きする。例えば `INPUT_TOKEN=secret metrics-cli --dryrun` では `INPUT_TOKEN` はそのまま残る。

## 4. `--config` YAML

`--config` は `action.yml` 相当の入力を YAML ファイルで渡す手段 (`LoadYAMLConfig`)。階層化された `plugins:` / `config:` / `committer:` マップはフラットなキー空間へ展開される:

```yaml
output: svg # → config_output
config:
  timezone: Asia/Tokyo # → config_timezone
plugins:
  languages: yes # → plugin_languages
  languages_indepth: yes # → plugin_languages_indepth
committer:
  message: "..." # → committer_message
```

トップレベルのキーはそのまま渡される。

各値は、プラグインのドキュメントで入力ごとに宣言された型と一致している必要がある。一致しないと、その入力名を示すエラーで実行が失敗する。`INPUTS` JSON も同様である。

- `string` と `token` の入力はテキストを受け付ける。YAML が数値や真偽値として読む値は `user: "12345"` のように引用符で囲む。
- `boolean` は `yes`/`no` または `true`/`false`、`number` は数値を受け付ける。
- `array` は `css, xml` のようにカンマで項目を区切ったテキスト、または 1 要素に 1 項目のリストを受け付ける。`["css, xml"]` ではなく `[css, xml]` と書く。1 行に 1 項目を書いた YAML の `|` ブロックのように改行を含むテキストでは実行が失敗する。ただし、プラグインのドキュメントでスペース区切り (space-separated) と宣言された入力は、改行を含む空白で項目を区切る。
- `json` の入力はマッピングかリスト、または有効な JSON を含むテキストを受け付ける。
- 値のないキーはエラーになる。既定値を使うときはキーごと省く。

プラグインのドキュメントで値が列挙されている `string` の入力は、そのいずれか（大文字と小文字は区別しない）だけを受け付け、それ以外の値では実行が失敗する。値が列挙されている `array` の入力は、それ以外の項目を警告とともに除外する。

ワークフローでは `config` 入力で同じ形式のファイルを指定できる。ファイルはワークスペースから読むため、先にリポジトリをチェックアウトすること。パスとそれがたどるシンボリックリンクはワークスペース内に収まっていなければならない:

```yaml
- uses: actions/checkout@v7
- uses: mjun0812/github-metrics@v6
  with:
    token: ${{ secrets.METRICS_TOKEN }}
    config: .github/metrics.yaml
```

ランナーは宣言済みのデフォルト値もワークフローで設定した値と同じように渡すため、このファイルの値は `--config` と同じ順位で、他のすべての `with:` 入力より優先される。同じ入力をファイルと `with:` の両方で設定しないこと。`with:` でデフォルト以外の値を設定した入力をファイルが別の値で設定すると、その入力名を示す警告がログに出る。`with:` の値がデフォルトと同じ場合はランナーが渡した値と区別できないため警告は出ない。`--config` を渡すと `config` 入力は使われない。

`config` 入力が指すファイルではトークン入力 (`token`、`committer_token`)、`github_api_rest`、`github_api_graphql`、`dryrun`、`filename`、`output_dir`、`markdown_cache` を設定できない。ワークフローが `output_action: none` を設定している場合はファイルからその値を変更することもできない (ワークフローが `output_action` を設定していないか `none` 以外を設定していれば、ファイルで任意の出力アクションを選べる)。これらはワークフロー側に残るため、チェックアウトしたファイルがトークンを別のホストへ送らせたり、ワークフローが選んだ場所以外に出力を書かせたり、ワークフローが止めた push や書き込みを有効にしたりすることはできない。ファイルがこれらを設定すると入力ごとに警告をログに出して無視する。`--config` にはこれらの制限はない。

## 5. metadata.yml と action.yml

- 各プラグイン / テンプレートの入力定義は `assets/plugins/<slug>/metadata.yml` にある。プラグインの入力定義はバイナリに埋め込まれ、実行時に `metadata.Inputs` (`internal/metadata`)が入力ごとの既定値・`min` / `max` / `zero`・`warning` を一か所から返す。テンプレートは自身の `metadata.yml` から `formats` / `supports` のみをロード時に読む(`templates.TemplateMetadata`)。
- `assembleInputs` (`internal/action/action.go`)は、解決した入力に次の順でmetadataを適用する。ActionとCLIは同じ入力を見る。
  1. `warning` を持つ入力が既定値以外で指定されていれば、警告を出す(`metadata.WarnInputs`)。
  2. 未指定の入力を既定値で埋める。`plugin_base` / `chrome_*` (`base` / `chrome` プラグインの入力)は、指定の有無そのものが意味を持つので埋めない。既定値が文脈で決まる `plugin_people_types` (action.yml上は `<default-value>`)も埋めない。
  3. 数値入力を `min` / `max` の範囲へclampし、値を変えたら警告を出す(`ClampNumberInputs`, `internal/action/bounds.go`)。
- そのため、プラグインは独自の上下限を持たず、既定値は `pluginutil.Default*` / `Read*Default` でmetadataから読む。
- `action.yml` はこれらの `metadata.yml` から自動生成される (`internal/tools/gen-action-yml`)。lefthook の `action-yml-drift` フックが `metadata.yml` またはジェネレータの変更時に再生成して再ステージする。再生成手順は [`CONTRIBUTING.md`](../CONTRIBUTING.md) を参照。
