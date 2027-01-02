<!-- AUTOGEN_START: title-and-description -->
# プラグイン: languages

このプラグインは、あなたがコントリビュートした全リポジトリで使用されている言語を表示します。
<!-- AUTOGEN_END: title-and-description -->

## サンプル

![languages sample](../examples/plugin-languages.svg)

> `--user mjun0812` のデータでこのプラグインのみを有効にしてレンダリングしたものです。`mise run docs-examples` で再生成できます。

`plugin_languages_sections: recently-used` を指定した場合:

![languages-recent sample](../examples/plugin-languages-recent.svg)

`plugin_languages_indepth: yes` を指定した場合:

![languages-indepth sample](../examples/plugin-languages-indepth.svg)

<!-- AUTOGEN_START: config-table -->
## 設定 (inputs)

| 入力 | 説明 | 既定値 | 必須 | 型 |
| ----- | ----------- | ------- | -------- | ---- |
| <a id="plugin_languages"></a>`plugin_languages` | `languages` プラグインを有効化します。 | `no` | no | boolean |
| <a id="plugin_languages_ignored"></a>`plugin_languages_ignored` | 集計から除外する言語。 | — | no | array |
| <a id="plugin_languages_skipped"></a>`plugin_languages_skipped` | 集計から除外するリポジトリ。([`repositories_skipped`](core.ja.md#repositories_skipped) を継承) | — | no | array |
| <a id="plugin_languages_limit"></a>`plugin_languages_limit` | 表示する言語数の上限。 | `8` | no | number (0–8; 0: 制限なし) |
| <a id="plugin_languages_threshold"></a>`plugin_languages_threshold` | 表示する割合の下限 (パーセント指定)。 | `0%` | no | string |
| <a id="plugin_languages_other"></a>`plugin_languages_other` | 不明・除外対象・上限超過の言語を "Other" カテゴリにまとめます。<br><br>有効化した場合、"Other" カテゴリは [`plugin_languages_threshold`](languages.ja.md#plugin_languages_threshold) の対象外となります。 集計対象が空の場合は自動的に非表示になります。 | `no` | no | boolean |
| <a id="plugin_languages_colors"></a>`plugin_languages_colors` | 言語ごとに使用する色のカスタマイズ。 | `github` | no | array |
| <a id="plugin_languages_aliases"></a>`plugin_languages_aliases` | 言語表示名のカスタマイズ。 | — | no | array |
| <a id="plugin_languages_sections"></a>`plugin_languages_sections` | 表示するセクション。 | `most-used` | no | array (値: `most-used`, `recently-used`) |
| <a id="plugin_languages_details"></a>`plugin_languages_details` | 表示する追加情報。<br><br>`most-used` セクションの `lines` は [`plugin_languages_indepth`](languages.ja.md#plugin_languages_indepth) が有効な場合のみ利用できます。 | — | no | array (値: `bytes-size`, `percentage`, `lines`) |
| <a id="plugin_languages_indepth"></a>`plugin_languages_indepth` | Indepth モードを有効化します。(**アップストリームと異なり、プライベートリポジトリは認証なしでクローンするため、クローンに失敗し、集計されずにエラーとして報告されます**)<br><br>⚠️ 先にドキュメントを確認してください。 | `no` | no | boolean |
| <a id="plugin_languages_indepth_custom"></a>`plugin_languages_indepth_custom` | Indepth モード — 追加で解析するリポジトリ。<br><br>追加したいリポジトリを指定します。以下の書式が使用できます。<br>- `owner/repo` (例: `lowlighter/metrics`)<br>- `owner/repo@branch` (例: `lowlighter/metrics@main`)<br>- `owner/repo@branch:commits` (例: `lowlighter/metrics@main:v1.0..v1.1`)<br>&emsp;- `commits` の書式は [`git rev-list`](https://git-scm.com/docs/git-rev-list#_description) を参照してください。<br><br>常にデフォルトブランチが解析されます。アップストリームと同じく `branch` はチェックアウトされないため、`commits` はデフォルトブランチの履歴からコミットを選ぶだけです。<br><br>アカウント自身のリポジトリやコントリビュートしたリポジトリとしてすでに解析対象のリポジトリは、エントリの `commits` を使わずに 1 回だけ解析されます。エントリを適用するには、そのリポジトリを [`plugin_languages_skipped`](languages.ja.md#plugin_languages_skipped) にも追加してください。<br><br>`github.com` 以外でホストされているリポジトリを指定する場合は、完全な URL を渡してください。 その場合、そのリポジトリに直接アクセスできる必要があります。<br><br>ℹ️ このオプションで指定したリポジトリは [`plugin_languages_skipped`](languages.ja.md#plugin_languages_skipped) の対象外です。 | — | no | array |
| <a id="plugin_languages_analysis_timeout"></a>`plugin_languages_analysis_timeout` | Indepth モード — 解析のタイムアウト。<br><br>すべてのリポジトリの解析に許す時間 (分) です。達すると、処理中のリポジトリは [`plugin_languages_analysis_timeout_repositories`](languages.ja.md#plugin_languages_analysis_timeout_repositories) と同じ扱いで打ち切られ、まだ始まっていないリポジトリは除かれて、エラーとして報告されます。 | `15` | no | number (1–60) |
| <a id="plugin_languages_analysis_timeout_repositories"></a>`plugin_languages_analysis_timeout_repositories` | Indepth モード — 解析のタイムアウト (リポジトリ単位)。<br><br>各リポジトリに許す時間 (分) で、クローンの開始から数えます。コミットの解析中に達すると、まだ解析していないコミットは除かれ、そのリポジトリは partial として記録されます。それより前、クローンやコミットの選択の途中で達すると、そのリポジトリは除かれ、エラーとして報告されます。 アップストリームではクローンの後、解析の開始から数えます。 | `7.5` | no | number (0–15; 0: 制限なし) |
| <a id="plugin_languages_categories"></a>`plugin_languages_categories` | Indepth モード — `most-used` セクションで表示するカテゴリ。 | `markup, programming` | no | array (値: `data`, `markup`, `programming`, `prose`) |
| <a id="plugin_languages_recent_categories"></a>`plugin_languages_recent_categories` | Indepth モード — `recently-used` セクションで表示するカテゴリ。 | `markup, programming` | no | array (値: `data`, `markup`, `programming`, `prose`) |
| <a id="plugin_languages_recent_load"></a>`plugin_languages_recent_load` | Indepth モード — `recently-used` セクションで読み込むイベント数。 | `300` | no | number (100–300) |
| <a id="plugin_languages_recent_days"></a>`plugin_languages_recent_days` | Indepth モード — `recently-used` セクションでイベントを遡る最大日数。 | `14` | no | number (0–365; 0: 制限なし) |
<!-- AUTOGEN_END: config-table -->

<!-- AUTOGEN_START: usage-snippet -->
## 使い方

### GitHub Action

```yaml
- uses: mjun0812/github-metrics@v6
  with:
    user: <your-login>
    token: ${{ secrets.METRICS_TOKEN }}
    plugin_languages: yes
```

### CLI

```sh
# export GITHUB_TOKEN=$(gh auth token)
metrics-cli --user <your-login> \
  --output svg --filename - \
  --plugin plugin_languages=yes
```
<!-- AUTOGEN_END: usage-snippet -->

## 備考

組織や組織が所有するリポジトリで `plugin_languages_indepth` を使うには、`commits_authoring` に貢献者の名前やメールアドレスを指定します。既定の `.user.login` ではリポジトリの言語統計を表示し、`most-used` の行数は省略します。

`plugin_languages_analysis_timeout` と `plugin_languages_analysis_timeout_repositories` の単位は分です (`90s` や `1h` のように単位付きの時間も指定できます)。表の範囲外の値は範囲内に丸められ、ログに警告が出力されます。

`plugin_languages_analysis_timeout_repositories` はリポジトリごとの一つの持ち時間で、クローンの開始から数えます。アップストリームではクローンの後、解析の開始から数えます。

`plugin_languages_indepth_custom` の `:commits` の範囲では、コミット、タグ、リポジトリの任意のブランチを指定できます (例: `release..HEAD`)。`HEAD^3` のような 2 を超える親番号には対応していないため、その親のコミットハッシュを指定してください。

## 参考

- [`action.yml`](../../action.yml) — 入力スキーマのリファレンス
- [`assets/plugins/languages/metadata.yml`](../../assets/plugins/languages/metadata.yml) — upstream 由来の metadata
- 対応アカウント種別: user, organization, repository
- 必要なスコープ: public_access
