# WASM プラグイン

WASM プラグインは、github-metrics に組み込まずにカードへセクションを追加する WebAssembly モジュール。JSON 出力のデータ (既定ではプライベートリポジトリのデータを除く、[§4](#4-エンベロープ)) を受け取り、必要な部分を選んで、セクションを SVG と (任意で) markdown として描画する。モジュールは [wazero](https://wazero.io/) 上の WASI preview 1 で動き、ファイルシステム・環境変数・引数のないサンドボックスに閉じ込められる。ネットワークには、マニフェストでホストを宣言し、ワークフローが `plugins_wasm_network` を設定した場合のモジュールだけが、結果を組み立てる間に限り、宣言したホストへ HTTPS でアクセスできる ([§6](#6-ネットワークアクセス))。

> [!WARNING]
> WASM プラグインは実験的な機能。インターフェース・エンベロープ・ホスト関数・制限は、予告も非推奨期間もなく、どのリリースでも変更・破壊・削除されることがある。

## 目次

- [1. WASM プラグインを使う](#1-wasm-プラグインを使う)
- [2. 実行の流れ](#2-実行の流れ)
- [3. モジュールのインターフェース](#3-モジュールのインターフェース)
- [4. エンベロープ](#4-エンベロープ)
- [5. Go でプラグインを書く](#5-go-でプラグインを書く)
- [6. ネットワークアクセス](#6-ネットワークアクセス)
- [7. 制限](#7-制限)

## 1. WASM プラグインを使う

```yaml
- uses: actions/checkout@v4
- uses: mjun0812/github-metrics@v4
  with:
    plugins_wasm: .github/metrics/introduction.wasm
    plugin_introduction: yes
    plugin_introduction_title: yes
```

- [`plugins_wasm`](plugins/core.ja.md#plugins_wasm) はモジュールのパスをカンマ区切りで並べる。パスは作業ディレクトリ (Action ではワークスペース。先にリポジトリをチェックアウトする) からの相対パス。ワークフロー (または `metrics-cli --plugin plugins_wasm=...` フラグ) だけが設定でき、[`config`](plugins/core.ja.md#config) 入力が指すファイルからは設定できない。チェックアウト内のファイルが実行するモジュールを選ぶことはできない。
- エントリは `path/to/plugin.wasm#sha256=<小文字の 16 進数 64 桁>` の形でモジュールの SHA-256 ダイジェストを固定できる。ダイジェストが異なるファイルは拒否され、プラグインのエラーとして失敗する。固定しておけば、プルリクエストで差し替えられた `.wasm` ファイルなど変更されたモジュールは、ワークフローも更新されるまで実行されない。
- モジュールのファイル名から `.wasm` を除いたものが **slug**。slug は小文字 `a-z` のみで、組み込みプラグインや他に並べたモジュールの slug と重複できない。
- [`plugins_wasm_network: yes`](plugins/core.ja.md#plugins_wasm_network) で、モジュールはマニフェストが宣言するホストにアクセスできる。既定は無効で、そのときホストを宣言したモジュールは実行されるが、リクエストはすべて拒否され、実行ログに警告が出る。`plugins_wasm` と同じく、ワークフローだけが設定できる。
- [`plugins_wasm_private: yes`](plugins/core.ja.md#plugins_wasm_private) で、ホストを宣言していないモジュールはプライベートなデータ (完全なエンベロープと宣言された入力) を受け取る ([§4](#4-エンベロープ))。既定は無効で、そのときすべてのモジュールは公開データだけのエンベロープと自身の入力だけを受け取る。ホストを宣言したモジュールはプライベートなデータを受け取らない。ワークフローだけが設定できる。
- `plugin_<slug>: yes` で有効になる。その他の入力は `plugin_<slug>_*` で、モジュール自身が読む。`action.yml` に宣言されていないため Actions ランナーが警告するが、無害。

`metrics-cli --wasm-info <path>` は、モジュールの build を実行せずに、宣言しているホストを含む内容と、固定に使う SHA-256 ダイジェストを表示する:

```sh
metrics-cli --wasm-info bin/wasm/depsdev.wasm
```

リポジトリには次の WASM プラグインがインターフェースのデモとして含まれる。サポート対象のプラグインではなく、リリースにモジュールは含まれない。使う場合は、ソースを自分のリポジトリにコピーしてビルドする (このリポジトリへのリンクがあるとありがたい)。ここでは `mise run wasm` で `bin/wasm/<slug>.wasm` にビルドされる。表は各マニフェストから生成している。

<!-- AUTOGEN_START: wasm-plugins -->

| プラグイン                                             | 説明                                                                                             | ネットワークアクセス | Markdown |
| ------------------------------------------------------ | ------------------------------------------------------------------------------------------------ | -------------------- | -------- |
| [`depsdev`](../wasm/plugins/depsdev/main.go)           | Packages published from your repositories, their dependents and OpenSSF Scorecard, from deps.dev | `api.deps.dev`       | あり     |
| [`introduction`](../wasm/plugins/introduction/main.go) | Shows the account's bio, or the repository's description                                         | なし                 | あり     |

<!-- AUTOGEN_END: wasm-plugins -->

- [`introduction`](../wasm/plugins/introduction/main.go) は upstream の introduction プラグインの移植。`plugin_introduction_title` (既定 `yes`) でセクションタイトルを表示する。
- [`depsdev`](../wasm/plugins/depsdev/main.go) は、アカウントのスター数の多い公開リポジトリ (repository カードではそのリポジトリ) を [deps.dev](https://deps.dev) で調べ、各リポジトリの OpenSSF Scorecard と、そこから公開されたパッケージの最新バージョン・依存パッケージ数を表示する。`plugin_depsdev_repositories` (既定 `10`、最大 `30`) は調べるリポジトリ数、`plugin_depsdev_packages` (既定 `3`、最大 `10`) はリポジトリごとに表示するパッケージ数、`plugin_depsdev_forks` (既定 `no`) はフォークを含めるかどうか。`plugins_wasm_network: yes` が必要。また、リポジトリ一覧が必要なため、`repositories` や `languages` などそれを取得する組み込みプラグインを有効にする。deps.dev が 429 を返した場合は、それまでに得た結果を注記付きで表示する。

## 2. 実行の流れ

1. 組み込みプラグインが実行される。
2. その結果からエンベロープを組み立てる ([§4](#4-エンベロープ))。完全なものと、プライベートなデータを受け取らないモジュール向けの公開データだけのもの ([§4](#4-エンベロープ)) を、それぞれ 1 回ずつ。
3. 有効な各モジュールの `build` を `plugins_wasm` の順に呼び、結果をその slug に保存する。WASM プラグインは他の WASM プラグインの結果を見ない。
4. 出力:
   - **JSON**: `plugins.<slug>` は `build` が返した値。
   - **SVG / PNG / JPEG**: `render_svg` が組み込みプラグインのセクションの後にセクションを描画する。描画に失敗したセクションは警告とともに省かれ、1 つのプラグインがカード全体を壊すことはない。repository テンプレートでは、同じ slug の組み込み partial を WASM プラグインが置き換える。
   - **Markdown**: `render_markdown` がセクションを描画する。この export がない、またはフォールバックを求めたモジュールは、markdown 形式のない組み込みプラグインと同じく扱われる: `<img>` で SVG として埋め込まれる: プラグイン単位モードでは [`output_dir`](plugins/core.ja.md#output_dir) に書き出した SVG、結合モードでは [`markdown_cache`](plugins/core.ja.md#markdown_cache) に書き出した SVG。SVG の描画に失敗したモジュールは警告とともに省かれる。

`build` の失敗は組み込みプラグインのエラーと同じく記録され、`plugins_errors_fatal` のもとでは実行全体を失敗させる。

## 3. モジュールのインターフェース

モジュールは WASI reactor で、`_initialize` export があればインスタンス化時に実行される。呼び出しのたびにモジュールを新しくインスタンス化するため、呼び出し間で状態は持ち越されない。

| Export            | シグネチャ                  | 必須   |
| ----------------- | --------------------------- | ------ |
| `manifest`        | `() -> i64`                 | はい   |
| `alloc`           | `(size i32) -> i32`         | はい   |
| `build`           | `(ptr i32, len i32) -> i64` | はい   |
| `render_svg`      | `(ptr i32, len i32) -> i64` | はい   |
| `render_markdown` | `(ptr i32, len i32) -> i64` | いいえ |

ホストは呼び出しの JSON 入力を `alloc` が返した `size` バイトに書き込み、そのアドレスと長さを渡す。呼び出しは JSON 出力のアドレスを `i64` の上位 32 ビットに、長さを下位 32 ビットに入れて返す。出力は呼び出しが戻るまでメモリに残しておく。

| 呼び出し          | 入力                                   | 出力                                                                      |
| ----------------- | -------------------------------------- | ------------------------------------------------------------------------- |
| `manifest`        | なし                                   | `{"description": "...", "hosts": ["api.example.com"]}`                    |
| `build`           | `{"envelope": {...}, "inputs": {...}}` | `{"result": ...}`。`null` または結果なしでプラグインをスキップ            |
| `render_svg`      | `{"result": ..., "inputs": {...}}`     | `{"svg": "...", "height": 42}`                                            |
| `render_markdown` | `{"result": ..., "inputs": {...}}`     | `{"markdown": "..."}`、または SVG として埋め込むなら `{"fallback": true}` |

ホストはモジュールを読み込むときに、ほかの何よりも先に、ネットワークアクセスなしで `manifest` を呼ぶ。`hosts` はモジュールの `build` がアクセスできるホスト名を並べる ([§6](#6-ネットワークアクセス))。各ホストは 2 つ以上のラベルからなる小文字の DNS 名で、IP アドレスは不可、最大 16 個。`description` はドキュメント用の 1 行の説明。

ほかの呼び出しの出力は、代わりに `{"error": "..."}` にできる。`inputs` は次の入力を与えられたままの形で持つ (数値が文字列で、真偽値が `"yes"` で届くことがある):

- プラグイン自身の入力: `plugin_<slug>` とすべての `plugin_<slug>_*`。プラグイン自身のサービス用のトークンも含む。トークンの入力は `plugin_<slug>_token` (または `_token` で終わる名前) にする: `config` 入力が指すファイルはそのような入力を設定できないため、ワークフローのシークレットを置き換えられない。
- プライベートなデータを受け取るモジュール ([§4](#4-エンベロープ)) には、組み込みの `metadata.yml` が宣言する入力 (`user` や `config_timezone` など)。ただしトークンと `plugins_wasm` を除く。それ以外のモジュールは自身の入力だけを受け取る。`repo` や `repositories_skipped` など宣言された入力はプライベートリポジトリの名前を含みうるため。

モジュールには GitHub のトークン、モジュールの一覧、他の WASM プラグインの入力は見えない: それぞれ API トークンを取る 2 つのプラグインは、自分のトークンだけを見る。slug は英小文字のみのため、`plugin_<slug>_*` が他のプラグインの入力に一致することはない。

`render_svg` のマークアップはセクション本体で、幅 480px・上端 `y=0` のボックスにレイアウトする。ホストは整形式の XML であることを確認し、セクション要素で包み、480px × `height` でクリップする。組み込み partial ([レンダリング](rendering.ja.md)) と同じく、ラスタライザは `var()` を解決しないため色はリテラルの `fill` / `stroke` 値で書く。

`render_markdown` の出力は、組み込みの markdown セクション ([scope §2.3](scope.ja.md)) と同じく GitHub のサニタイザが残すものに限られる。`<!-- github-metrics:` コメントは含められない: セクション自身のマーカーはホストが付ける。

WASI のほかに、ホストは次の import を提供する:

| モジュール | 関数         | シグネチャ                                      |
| ---------- | ------------ | ----------------------------------------------- |
| `metrics`  | `text_width` | `(ptr i32, len i32, size f64, bold i32) -> f64` |
| `metrics`  | `http_get`   | `(ptr i32, len i32) -> i64`                     |
| `metrics`  | `http_read`  | `(handle i32, ptr i32, len i32) -> i32`         |

モジュールは使う関数だけを import すればよい。この github-metrics のバージョンにない `metrics` の関数を import するモジュールは、読み込み時にその関数名を示すエラーで拒否される。

`text_width` は `ptr` にある UTF-8 テキストを、カードのフォントで `size` px (`bold` が 0 以外なら太字) に組んだ幅を、組み込み partial と同じ方法で測る。閲覧者のフォールバックフォントは最大 ~14% 広くなるため、使える幅を 1.14 で割った幅に収めるか、`text-anchor="middle"` で中央揃えにする。

## 4. エンベロープ

エンベロープは、その実行の入力に対する [JSON 出力](rendering.ja.md) に 3 つを加えたもの:

| フィールド     | 内容                                                                                                               |
| -------------- | ------------------------------------------------------------------------------------------------------------------ |
| `user.bio`     | ユーザーの bio (ユーザーのみ。組織には `user.description` がある)                                                  |
| `repositories` | 組み込みプラグインが見るアカウントのリポジトリ。プライベートリポジトリは `repositories_private` のとおりに隠される |
| `events`       | 組み込みプラグインが取得した公開イベント (フィード順)                                                              |

`repositories` はリポジトリ一覧の取得に失敗しない限り含まれる。エンベロープのリポジトリ集計がすでに一覧を取得しているため、追加のリクエストはかからない。`events` は `activity` のようなイベント駆動のプラグインが実行された場合にのみ含まれる: エンベロープは WASM プラグインのためにデータを取得しないので、必要なデータを取得する組み込みプラグインを有効にする。`plugins` は、完全なエンベロープでは有効な組み込みプラグインの結果を持つ。

プライベートなデータ (完全なエンベロープ) を受け取るのは、ワークフローが `plugins_wasm_private: yes` を設定し、ホストを宣言していないモジュールだけ。それ以外のモジュール (ホストを宣言したすべてのモジュールを含む、[§6](#6-ネットワークアクセス)) には公開データだけのエンベロープを渡す: `repositories` はプライベートリポジトリを除き、`events` は公開イベントのみ、repository カードのリポジトリがプライベートなら `repo` はなく、`plugins` と `errors` は空。組み込みプラグインの結果やエラーはプライベートリポジトリの名前を含みうるため。`user` と `computed` の合計値は絞り込まれず、カード自身の合計値と同じく、トークンで読めるすべてのリポジトリ (プライベートを含む) を数える。

## 5. Go でプラグインを書く

[`wasm/guest`](../wasm/guest/guest.go) パッケージが export・JSON 処理・ヘルパー (`Inputs`、`Text`、`Wrap`、`TextWidth`、`EscapeXML`、`EscapeMarkdown`) を提供する。プラグインは `guest.Plugin` を (markdown 形式を持つなら `guest.MarkdownRenderer` も) 実装し、`init` から自身を登録する。c-shared モジュールは `main` を実行しないため。

```go
package main

import (
    "encoding/json"

    "github.com/mjun0812/github-metrics/wasm/guest"
)

func init() { guest.Register(hello{}, guest.Description("Says hello")) }

func main() {}

type hello struct{}

func (hello) Build(envelope json.RawMessage, inputs guest.Inputs) (any, error) {
    var env struct {
        User struct{ Login string } `json:"user"`
    }
    if err := json.Unmarshal(envelope, &env); err != nil {
        return nil, err
    }
    return map[string]string{"login": env.User.Login}, nil
}

func (hello) RenderSVG(result json.RawMessage, _ guest.Inputs) (string, int, error) {
    var res struct{ Login string }
    if err := json.Unmarshal(result, &res); err != nil {
        return "", 0, err
    }
    return guest.Text(240, 20, "Hello "+res.Login, guest.TextOptions{Size: 14, Fill: "#777777", Anchor: "middle"}), 28, nil
}
```

```sh
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o hello.wasm .
```

`guest.Register` はマニフェストを組み立てるオプションを取る: `guest.Description(text)` と `guest.Hosts(host, ...)`。ホストを宣言したプラグインは `Build` から `guest.HTTPGet(url, accept)` を呼ぶ。ステータスと本文を返し、リクエストが拒否または失敗した場合 (本文を読めなかった、またはサイズ制限を超えた場合を含む) はエラーを返す。

モジュールの外 (`go test` で実行するテスト) では、測定するホストがないため `TextWidth` は近似値を返し、`HTTPGet` には `guest.StubHTTP` で応答する。[§3](#3-モジュールのインターフェース) の export を持つモジュールであれば、他の言語でも書ける。

## 6. ネットワークアクセス

マニフェストでホストを宣言したモジュールは、`build` からそのホストへ HTTPS の GET リクエストを送れる。ワークフローが `plugins_wasm_network: yes` を設定したうえで `plugin_<slug>: yes` でプラグインを有効にすることが、そのアクセスの許可になる。実行ログには info レベルでホストが出力され (リクエストが拒否される実行では警告が出る)、事前には `--wasm-info` と [§1](#1-wasm-プラグインを使う) の表で確認できる。

- リクエストは、宣言したホストの 443 番ポートへの `https://` だけで、URL に認証情報は含められない。リダイレクトは宣言したホストへのものだけをたどる。
- リクエストはトークンも Cookie も持たず、`User-Agent` は `github-metrics` で、アカウントもワークフローも示さない。
- `render_svg`・`render_markdown`・`manifest` はネットワークにアクセスできないため、描画がリクエストに左右されることはない。
- ホストを宣言したモジュールには、プライベートリポジトリの名前・非公開イベント・組み込みプラグインの結果を含まないエンベロープと、自身の入力だけを渡す ([§4](#4-エンベロープ)、[§3](#3-モジュールのインターフェース))。ただしアカウントの合計値は、カードの合計値と同じくプライベートリポジトリも数える。API トークンなど自身の入力は、宣言したホストへ送ることができる。
- 実行ログに出るのはリクエストのスキーム・ホスト・パスだけで、プラグインの API キーを含みうるクエリは出ない。
- 各レスポンスは URL と `Accept` ヘッダーごとにその実行の間キャッシュされ、同じ URL を求める複数のモジュールでもリクエストは 1 回で済む。
- ホストは再試行しない。429 や 5xx はステータスとしてモジュールに届き、その扱いはモジュールに任される。
- `plugins_wasm_network: yes` がないとき、または `use_mocked_data` のもとでは、すべてのリクエストが理由を示す `error` 付きで拒否される。

`build` は JSON のリクエスト `{"url": "https://...", "accept": "application/json"}` (`accept` の既定は `application/json`) で `http_get` を呼ぶ。上位 32 ビットにハンドル、下位 32 ビットにレスポンスの長さが返る。`http_read` はそのレスポンス `{"status": 200, "body": "<base64>", "error": "..."}` を `ptr` の `len` バイトにコピーし、コピーしたバイト数か `-1` を返す。`body` は base64 でエンコードされるため、UTF-8 でない本文もそのまま届く。拒否されたリクエストや応答が届く前に失敗したリクエストは `error` を持ち、ステータスを持たない。本文を読めなかった、またはサイズ制限を超えたレスポンスは `error` とそのレスポンスのステータスの両方を持つ。ハンドルは 1 回だけ、それを作った呼び出しの間だけ読める。1 回の build で拒否されたものを含め 200 回呼ぶと、`http_get` は 0 を返す。未読のレスポンスが 16 MiB を超えると、いくつか読まれるまでエラーを返す。

## 7. 制限

| 制限                                           | 値                                       |
| ---------------------------------------------- | ---------------------------------------- |
| モジュールファイルのサイズ                     | 64 MiB                                   |
| モジュールのメモリ                             | 256 MiB                                  |
| 1 回の呼び出し (インスタンス化を含む)          | 30 秒                                    |
| ホストを宣言したモジュールの `build`           | 120 秒                                   |
| 1 回の呼び出しの出力                           | 8 MiB                                    |
| セクションの高さ                               | 4096 px (超えた分は警告とともに切り詰め) |
| マニフェストのホスト数                         | 16                                       |
| 1 回の `build` の `http_get` 呼び出し数        | 200                                      |
| 1 回のリクエスト (リダイレクト最大 5 回を含む) | 15 秒                                    |
| 1 回のレスポンス本文                           | 4 MiB                                    |

モジュールの stdout と stderr は、1 回の呼び出しにつき 64 KiB までデバッグレベルでログに出る。
