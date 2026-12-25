# レンダリング

出力は **SVG / PNG / JPEG / JSON / YAML / Markdown** の 6 形式。v4.0.0 (#409) 以降、レンダリングは完全に browser-free で、Chromium / chromedp への実行時依存を持たない。SVG は Go 側で高さまで確定し、ラスタライズ (PNG / JPEG) だけを `resvg` に委譲する。`mise run build` でビルドしたバイナリでは resvg は WebAssembly モジュールとして埋め込まれ、プロセス内で動く。モジュールなしでビルドしたバイナリ (素の `go build` / `go install`) は外部の `resvg` バイナリを必要とする ([§4.1](#41-埋め込みモジュール外部バイナリとフォント))。

## 目次

- [1. パイプライン概要](#1-パイプライン概要)
- [2. partial と高さの確定](#2-partial-と高さの確定)
- [3. 装飾パイプライン (`render.Apply`)](#3-装飾パイプライン-renderapply)
- [4. resvg ラスタライズ](#4-resvg-ラスタライズ)
- [5. padding](#5-padding)
- [6. JSON 出力](#6-json-出力)
- [7. Markdown 出力](#7-markdown-出力)
- [8. SVG ハッシュ (data-changed 判定)](#8-svg-ハッシュ-data-changed-判定)

---

## 1. パイプライン概要

`engine.Compute` はプラグイン実行後、`engine/dispatch.go` の `dispatchOutput` で `format` に応じて出力する。

- **json**: `MarshalWithProvider` で `data` をシリアライズ ([§6](#6-json-出力))。
- **markdown**: テンプレートの `RunMarkdown` ([§7](#7-markdown-出力))。
- **svg / png / jpeg**:
  1. `template.Run(ctx, pc)` が partial を縦に積んで 1 枚の SVG 文字列を生成する ([§2](#2-partial-と高さの確定))。
  2. `render.Apply` の装飾ステージ (octicon 置換 → 画像インライン → 任意の CSS purge / XML 整形) を順に通す ([§3](#3-装飾パイプライン-renderapply))。
  3. **svg**: 高さは生成時に確定済みなので、ラスタライザを呼ばず、`render.PadSVG` で `config_padding` を適用して返す([§5](#5-padding))。
  4. **png / jpeg**: 確定済み SVG を `render.Renderer.Resize` (既定は resvg) でラスタライズする ([§4](#4-resvg-ラスタライズ))。

テンプレートは EJS ではなく Go コードで実装されている。`lowlighter/metrics` の `.ejs` ファイル名がコメントに残る箇所があるが、これは移植元の追跡用であり、実行時に EJS エンジンは存在しない。

## 2. partial と高さの確定

`lowlighter/metrics` は headless Chromium で描画後の高さを実測し、`foreignObject` 内の HTML を測っていた。本移植ではブラウザを使わず、**各 partial が自分の消費高さを申告する**:

```go
// internal/templates/template.go
type PartialFunc func(ctx context.Context, pc *PartialContext) (markup string, height int, err error)
```

- `height > 0`: その partial が消費する正確な px 数 (native SVG)。
- `height == 0`: 高さ未申告。markup を出しつつ `height <= 0` の section はスタック時に警告付きで skip される。

`internal/templates/chrome` の `StackSections` が各 partial の申告高さを積算し、`<g transform="translate(0,y)">` で縦に並べ、テンプレートがルート `<svg height>` に確定値を直接書き込む (`height="99999"` プレースホルダも計測パスも存在しない)。

SVG プリミティブ (`WrapSection` / `SVGText` / `SVGField` 等) は `internal/templates/chrome/svg.go` にあり、新しい partial はこれを再利用する。テキスト幅は `internal/render/fontmetrics` (Liberation Sans 埋め込み) で計測する。閲覧ブラウザの fallback フォントは最大 ~13.5% 幅広なので、幅を固定する要素には ~14% のヘッドルームを取る。実装上の注意点は AGENTS.md の "Rendering" を参照。

## 3. 装飾パイプライン (`render.Apply`)

`render.Apply(stages, svg)` は `PipelineStage` を順に適用する。各ステージはエラー時も入力を次段へ渡す best-effort チェーンで、収集したエラーは呼び出し側が致命かどうかを判断する (`internal/render/pipeline.go`)。

| ステージ          | 内容                                                                                   | ファイル          |
| ----------------- | -------------------------------------------------------------------------------------- | ----------------- |
| octicon           | `:octicon-<name>-<size>:` を埋め込み SVG に置換 (データは `assets/octicons/data.json`) | `octicon.go`      |
| image inline      | リモート / ローカル画像を取得して `data:` URI にインライン化                           | `image_inline.go` |
| CSS 最適化 (任意) | HTML に出現しないセレクタを purge し、`tdewolff/minify` で minify                      | `css.go`          |
| XML 整形 (任意)   | `<svg>` を再インデント整形                                                             | `xml_format.go`   |

絵文字は octicon のみ対応する。SVGO 相当の SVG 最適化、twemoji / gemoji 置換は不採用 ([`scope.md`](scope.ja.md#33-その他の不採用))。

## 4. resvg ラスタライズ

PNG / JPEG は確定済み SVG を resvg でラスタライズする (`internal/render/resvg.go`, `render.NewResvg`)。resvg のコマンドラインプログラムを WebAssembly (`wasm32-wasip1`) にコンパイルしてバイナリに埋め込み、`internal/wasm` が pure Go のランタイム [wazero](https://github.com/tetratelabs/wazero) でプロセス内実行する。cgo も resvg バイナリも不要。

- **PNG**: 埋め込みモジュールでも外部バイナリでも、SVG を stdin で resvg に渡し、PNG を stdout で受け取る (`rasterizePNG`)。生成 SVG は画像を base64 でインライン済みなので resources-dir は不要。
- **解像度**: PNG/JPEG は `render.RasterScale` (= 2) 倍でラスタライズする (`--zoom 2`)。SVG 座標系 480px 幅 → 出力 960px 幅。高 DPI (Retina) ディスプレイでのぼやけを防ぐためで、カード原寸で埋め込む場合は `<img width="480">` のように表示幅を指定する。
- **JPEG**: resvg は JPEG を出力しないため、一旦 PNG にして Go 標準の `image/jpeg` で再エンコードする。
- **SVG**: ラスタライズしない。`Resize` は `Convert: svg` のときpadding適用のみを行うが、engineはSVG出力で同じ処理の `render.PadSVG` を直接呼ぶ。

### 4.1 埋め込みモジュール・外部バイナリとフォント

- 解決順: `ResvgOpts.ExecPath` → 環境変数 `METRICS_RESVG_PATH` → 埋め込みモジュール → `PATH` 上の `resvg`。外部バイナリは構築時に stat する。モジュールもバイナリもなければ構築時に即エラー (`*InputError`) にして無言劣化を防ぐ。
- **モジュールのビルド**: モジュールはリポジトリに含まれない。`mise run resvg-wasm` (`mise run build` / `mise run test` の依存) が `scripts/build-resvg-wasm.sh` を実行し、固定した resvg crate を crates.io から取得してチェックサムを検証し、gitignore 済みの `internal/wasm/resvg/` にビルドする。`//go:embed` はそこから取り込む。スクリプトは同じ場所に、モジュールに含まれる crate のライセンス文 `NOTICES.txt` (cargo-about で生成) も書き出す。これも埋め込まれ、リリースと Docker イメージにも同梱される。resvg プログラムは `memmap-fonts` feature を必須とするが、WASI ではファイルを memory-map できないため、スクリプトがこの必須指定を外して feature なしでビルドし、フォントはメモリに読み込む。モジュールなしでビルドしたバイナリ (素の `go build`、`go install`) は外部バイナリを使う。
- **フォントフラグは必須**。生成 SVG のフォントスタックは CSS 総称ファミリ (`sans-serif` / `monospace`) で終わるため、`--sans-serif-family "Liberation Sans"` 等で Liberation ファミリにマップする。マップしないと resvg は `<text>` を全て無言でスキップする。
- **埋め込みモジュールのフォント**: WebAssembly からはシステムのフォントデータベースに届かないため、モジュールは `--skip-system-fonts` で動き、読み取り専用のディレクトリマウントからフォントを読む (`internal/render/fontdirs.go`)。まず `internal/render/fontmetrics` に埋め込んだ Liberation Sans / Serif / Mono (計測と同じファイル)、次に SVG に ASCII 以外の文字 (または数値文字参照) が含まれる場合は、ネイティブの resvg が探す OS のフォントディレクトリ (Linux では `/usr/share/fonts`、`/usr/local/share/fonts`、`~/.fonts`、`~/.local/share/fonts`)。CJK と絵文字のグリフはシステム側から供給され、Docker イメージは Noto をインストールする。resvg は実行のたびにマウントされた全フォントを読むため、ASCII のみのカードはシステムのディレクトリを省き、埋め込みフォントだけで描画する。外部バイナリはシステムフォントを自分で読む。
- 同じフォントなら、モジュールと同じバージョンのネイティブバイナリはバイト単位で同一の PNG を出力する (`TestResvgWasm_MatchesBinary`)。モジュールは遅く、コンパイルにプロセスごと 1 回約 1 秒、その後カード 1 枚あたり約 20-400 ms かかる。
- resvg は `var()` / `:root` / `:not` 等を解釈しない。色は literal な `fill` / `stroke` 属性で出力する (`@keyframes` は無視され inline 最終値で描かれるので、アニメ CSS は残してよい)。

ローカルでのテストは `mise run test`、ラスタライズのテストだけなら `mise run test-resvg`。

## 5. padding

`config_padding` は `lowlighter/metrics` 互換の `"<絶対> + <相対>%"` 形式をサポートする(`internal/render/padding.go`)。元はブラウザ計測誤差の吸収用だったが、計測が無くなった現在の既定は `0` で実質no-op。非自明なpaddingが指定された場合のみ、ルート `<svg>` のwidth / height / viewBoxを算術で書き換える。

書き換えはSVG出力では `render.PadSVG` が、PNG / JPEG出力では `Resize` がラスタライズの前に行う。どちらもcombinedモード(`engine.Compute`)の出力に適用される。プラグイン別モード(`ComputePerPlugin`)のSVGは、装飾ステージを通した後そのまま書き出すので、paddingは適用されない。

## 6. JSON 出力

`data` をシリアライズして返す (MIME `application/json`)。プラグイン結果の JSON キーは `lowlighter/metrics` (`data.plugins.<name>`) と一致するよう各プラグインの struct タグで固定してある。

次のフィールドは upstream にない:

- `user.company` と `user.socialAccounts`: プロフィールの所属とリンクされたアカウント。
- `user.orcid`: プロフィールに表示された ORCID iD の URL。表示されていない場合や、プロフィールページを読めなかった場合は省く。
- `user.organizations.nodes`: ユーザーが公開メンバーとして所属する組織のログイン名 (アルファベット順)。`user.organizations.totalCount` はトークンから見える非公開の所属も数えるため、これより多いことがある。非公開の所属は一覧に出さない。取得に失敗した場合は一覧を省く。
- `plugins.achievements.securityAdvisories`: Defender アチーブメントの対象となるアドバイザリ。`ghsaId`、(あれば) `cveId`、`summary`、`severity`、`publishedAt`、`url` を持つ。

## 7. Markdown 出力

`classic`で`config_output: markdown`を指定すると、READMEでリンクをクリックできるGitHub Flavored Markdownを出力する。ラスタライザは使わない。対応範囲は[採用スコープの§2.3](scope.ja.md#23-markdown-出力)を参照。

- `classic` は `templates.MarkdownTemplate` を実装する。`RunMarkdown` は有効なプラグインを `partials.PluginPartialOrder` の順にたどる。chrome セクションには markdown 形式がない。
- プラグインは `init()` から `markdown.Register` (`internal/markdown`) で markdown partial を登録する。`notable` (`internal/plugins/notable/markdown.go`) がその例で、エントリごとに 1 行の表を出し、各公開リポジトリから描画対象ユーザーのそのリポジトリでのコミット (`/commits?author=`)、プルリクエスト、Issue へリンクする。`repositories` (`internal/plugins/repositories/markdown.go`) は SVG カードと同じリポジトリ (`cardRepositories`) を一覧し、各リポジトリのスター・フォーク・Issue・プルリクエストへリンクする。名前を除去した非公開リポジトリは省く。`activity` (`internal/plugins/activity/markdown.go`) はイベントを種別ごとに upstream に倣った文言で一覧し、リポジトリ、Issue・プルリクエスト、作成したブランチ・タグ、フォーク先へリンクする。非公開リポジトリのイベントはカードと同じく動詞とリポジトリ名だけを出し、リンクやタイトルは付けない。カードに出ないプルリクエストのタイトルは markdown 出力でも取得する。
- それ以外のプラグインは `<img src="<dir>/<slug>.svg" width="480">` で埋め込む。`engine.ComputeMarkdownBundle` が `ComputePerPlugin` と同様に SVG を描画し、同じデータから markdown を描画する。per-plugin モードでは `<dir>` は markdown ファイルから `output_dir` へのパス。combined モードでは markdown ファイルのディレクトリを基準にした `markdown_cache` (既定値 `.cache`) で、action が SVG をそのディレクトリに書き出し、committer が markdown と合わせて 1つのコミットにする (`internal/action/committer_tree.go`)。コミットは git data API で作り、ブランチは GraphQL の `updateRefs` で、コミットの元にした先頭をまだ指しているときだけそのコミットへ進める。コミット中にブランチが動き、新しい先頭がまだすべてのファイルを持っていない場合、リトライは新しい先頭が元の先頭の子孫で、かつ新しいコミットがそれらのファイルを変更していない (または同じ内容を書いた) ときだけそこにコミットする。それ以外では上書きや巻き戻されたブランチの復元をせず、実行を失敗させる。`engine.Compute` だけでは SVG を描画しないため、その markdown ではそれらのプラグインを警告を出して省略する。
- partial は GitHub のサニタイザが残す HTML (`<a>`, `<img>`, `<table>`, `<sub>`, `<b>`, `<br>`) だけを出力する。テキストは `markdown.Escape` を通し、URL は `markdown.GitHubURL` / `WithQuery` で組み立てる。アバターは GitHub がプロキシするリモート URL のままにする (`data:` URI は除去される)。
- 各セクションは `<!-- github-metrics:<slug>:start -->` / `:end` マーカーで囲む。`markdown` 入力のテンプレートファイルがあれば、`markdown.Assemble` がその単独マーカーまたは組を埋め、`all` は全セクションを表す。出力は次回のテンプレートになれるため、`markdown` と `filename` に同じファイルを指定できる。
- markdown 出力では明示的な `filename` があっても per-plugin モードのままで、`filename` は作業ディレクトリ基準の markdown ファイルを指し、SVG は引き続き `output_dir` に書き出す。

## 8. SVG ハッシュ (data-changed 判定)

`output_condition=data-changed` のコミット可否判定に使う (`internal/render/svg_hash.go`, `Hash`)。

- footer (`<g data-section="metadata">`) を除去した SVG の outer HTML を MD5 (hex 32 文字) でハッシュする。
- timezone / version / generated time といった footer のみの差分は同一ハッシュになる。
- 実装は pure Go (`goquery` + `crypto/md5`)。ラスタライザ依存はない。
