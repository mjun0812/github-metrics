# WASM plugins

A WASM plugin is a WebAssembly module that adds a section to the card without being built into github-metrics. It receives the data the JSON output writes, by default without private repository data ([§4](#4-the-envelope)), picks what it needs, and renders its section as SVG and, optionally, as markdown. Modules run under [wazero](https://wazero.io/) with WASI preview 1 in a sandbox with no filesystem, environment or arguments. A module reaches the network only if its manifest declares hosts and the workflow sets `plugins_wasm_network`, and then only those hosts, over HTTPS, while it builds its result ([§6](#6-network-access)).

> [!WARNING]
> WASM plugins are experimental. The interface, the envelope, the host functions and the limits may change, break or be removed in any release, without notice or a deprecation period.

## Table of Contents

- [1. Using a WASM plugin](#1-using-a-wasm-plugin)
- [2. How a run uses it](#2-how-a-run-uses-it)
- [3. Module interface](#3-module-interface)
- [4. The envelope](#4-the-envelope)
- [5. Writing a plugin in Go](#5-writing-a-plugin-in-go)
- [6. Network access](#6-network-access)
- [7. Limits](#7-limits)

## 1. Using a WASM plugin

```yaml
- uses: actions/checkout@v4
- uses: mjun0812/github-metrics@v4
  with:
    plugins_wasm: .github/metrics/introduction.wasm
    plugin_introduction: yes
    plugin_introduction_title: yes
```

- [`plugins_wasm`](plugins/core.md#plugins_wasm) lists module paths, comma-separated, relative to the working directory (the workspace in an Action run, so check the repository out first). Only the workflow, or a `metrics-cli --plugin plugins_wasm=...` flag, can set it: the file the [`config`](plugins/core.md#config) input names cannot, so a file in the checkout cannot choose which modules run.
- An entry may pin the module's SHA-256 digest, as `path/to/plugin.wasm#sha256=<64 lowercase hex digits>`. A file with any other digest is refused, and the plugin fails as a plugin error. Pinning keeps a changed `.wasm` file, such as one replaced in a pull request, from running until the workflow is updated too.
- A module's file name without `.wasm` is its **slug**. A slug is lowercase letters `a-z` only, and cannot be the slug of a built-in plugin or of another listed module.
- [`plugins_wasm_network: yes`](plugins/core.md#plugins_wasm_network) lets the modules reach the hosts their manifests declare. It is off by default: a module that declares hosts then runs with every request refused, and the run's log warns. As with `plugins_wasm`, only the workflow can set it.
- [`plugins_wasm_private: yes`](plugins/core.md#plugins_wasm_private) gives the modules that declare no hosts private repository data: the full envelope and the declared inputs ([§4](#4-the-envelope)). It is off by default, so every module gets the public-only envelope and only its own inputs. A module that declares hosts never gets private data. Only the workflow can set it.
- `plugin_<slug>: yes` enables the plugin. Its other inputs are `plugin_<slug>_*`, which the module reads itself. They are not declared in `action.yml`, so the Actions runner warns about them; the warning is harmless.

`metrics-cli --wasm-info <path>` prints what a module declares, its hosts among them, and its SHA-256 digest for a pin, without running its build:

```sh
metrics-cli --wasm-info bin/wasm/depsdev.wasm
```

The repository has these WASM plugins as demonstrators of the interface. They are not supported plugins, and no release ships their modules. To use one, copy its source into your own repository and build it there (a link back to this repository is appreciated). Here, `mise run wasm` builds them into `bin/wasm/<slug>.wasm`. The table is generated from their manifests.

<!-- AUTOGEN_START: wasm-plugins -->

| Plugin                                                 | Description                                                                                      | Network access | Markdown |
| ------------------------------------------------------ | ------------------------------------------------------------------------------------------------ | -------------- | -------- |
| [`depsdev`](../wasm/plugins/depsdev/main.go)           | Packages published from your repositories, their dependents and OpenSSF Scorecard, from deps.dev | `api.deps.dev` | Yes      |
| [`introduction`](../wasm/plugins/introduction/main.go) | Shows the account's bio, or the repository's description                                         | None           | Yes      |

<!-- AUTOGEN_END: wasm-plugins -->

- [`introduction`](../wasm/plugins/introduction/main.go) is a port of upstream's introduction plugin. `plugin_introduction_title` (default `yes`) shows the section title.
- [`depsdev`](../wasm/plugins/depsdev/main.go) looks up the account's most starred public repositories, or the repository of a repository card, on [deps.dev](https://deps.dev). It shows each repository's OpenSSF Scorecard and the packages published from it, with their latest version and how many packages depend on them. `plugin_depsdev_repositories` (default `10`, at most `30`) is how many repositories it looks up, `plugin_depsdev_packages` (default `3`, at most `10`) how many packages it shows per repository, and `plugin_depsdev_forks` (default `no`) includes forks. It needs `plugins_wasm_network: yes`, and the repository list, so enable a built-in plugin that fetches it, such as `repositories` or `languages`. When deps.dev answers 429, it shows what it found so far with a note.

## 2. How a run uses it

1. The built-in plugins run.
2. The envelope is built from their results ([§4](#4-the-envelope)), once in full and once public-only, without private data, for the modules that get no private data ([§4](#4-the-envelope)).
3. Each enabled module's `build` runs, in `plugins_wasm` order, and its result is stored under its slug. A WASM plugin does not see another WASM plugin's result.
4. Output:
   - **JSON**: `plugins.<slug>` is the value `build` returned.
   - **SVG / PNG / JPEG**: `render_svg` renders a section after the built-in plugins' sections. A section that fails to render is left out with a warning, so one plugin cannot break the card. In the repository template, a WASM plugin replaces the built-in partial of the same slug.
   - **Markdown**: `render_markdown` renders the section. A module without it, or that asks for the fallback, is handled like a built-in plugin without a markdown form: embedded through `<img>` as its SVG: in per-plugin mode the SVG written to [`output_dir`](plugins/core.md#output_dir), in combined mode one written to [`markdown_cache`](plugins/core.md#markdown_cache). A module whose SVG fails to render is left out with a warning.

A failure in `build` is recorded like a built-in plugin's error and fails the run under `plugins_errors_fatal`.

## 3. Module interface

A module is a WASI reactor: its `_initialize` export, when present, runs when it is instantiated. Every call instantiates the module afresh, so no state carries from one call to the next.

| Export            | Signature                   | Required |
| ----------------- | --------------------------- | -------- |
| `manifest`        | `() -> i64`                 | yes      |
| `alloc`           | `(size i32) -> i32`         | yes      |
| `build`           | `(ptr i32, len i32) -> i64` | yes      |
| `render_svg`      | `(ptr i32, len i32) -> i64` | yes      |
| `render_markdown` | `(ptr i32, len i32) -> i64` | no       |

The host writes a call's JSON input into the `size` bytes `alloc` returns and passes their address and length. The call returns its JSON output's address in the high 32 bits of the `i64` and its length in the low 32 bits; the output must stay in memory until the call returns.

| Call              | Input                                  | Output                                                               |
| ----------------- | -------------------------------------- | -------------------------------------------------------------------- |
| `manifest`        | none                                   | `{"description": "...", "hosts": ["api.example.com"]}`               |
| `build`           | `{"envelope": {...}, "inputs": {...}}` | `{"result": ...}`; a `null` or absent result skips the plugin        |
| `render_svg`      | `{"result": ..., "inputs": {...}}`     | `{"svg": "...", "height": 42}`                                       |
| `render_markdown` | `{"result": ..., "inputs": {...}}`     | `{"markdown": "..."}`, or `{"fallback": true}` to be embedded as SVG |

The host calls `manifest` when it loads the module, before anything else and without network access. `hosts` lists the hostnames the module's `build` may reach ([§6](#6-network-access)); each is a lowercase DNS name of two labels or more, not an IP address, at most 16 of them. `description` is a one-line summary for the docs.

Any output of the other calls may be `{"error": "..."}` instead. `inputs` holds, as given (a number may arrive as a string, and a boolean as `"yes"`):

- the plugin's own inputs: `plugin_<slug>` and every `plugin_<slug>_*` input, including one that holds a token for the plugin's own service. Name a token input `plugin_<slug>_token` (or any name ending in `_token`): the `config` input's file cannot set such an input, so it cannot replace the workflow's secret;
- for a module that gets private data ([§4](#4-the-envelope)), every input a built-in `metadata.yml` declares, such as `user` or `config_timezone`, except tokens and `plugins_wasm`. Any other module gets only its own inputs, as declared inputs such as `repo` or `repositories_skipped` can name private repositories.

A module never sees the GitHub tokens, the module list, or another WASM plugin's inputs: two plugins that each take an API token see only their own. As slugs are letters only, `plugin_<slug>_*` cannot match another plugin's inputs.

`render_svg`'s markup is the section body, laid out in a 480px wide box with its top at `y=0`. The host checks that it is well-formed XML, wraps it in the section element, and clips it to 480px by `height`. As in the built-in partials ([rendering](rendering.md)), colors must be literal `fill` / `stroke` values, as the rasterizer does not resolve `var()`.

`render_markdown`'s output is limited to what GitHub's sanitizer keeps, as the built-in markdown sections are ([scope §2.3](scope.md#23-markdown-output)). It may not contain a `<!-- github-metrics:` comment: the host adds the section's own markers.

Besides WASI, the host gives these imports:

| Module    | Function     | Signature                                       |
| --------- | ------------ | ----------------------------------------------- |
| `metrics` | `text_width` | `(ptr i32, len i32, size f64, bold i32) -> f64` |
| `metrics` | `http_get`   | `(ptr i32, len i32) -> i64`                     |
| `metrics` | `http_read`  | `(handle i32, ptr i32, len i32) -> i32`         |

A module needs to import only the functions it uses. One that imports a `metrics` function this version of github-metrics does not have is refused when it is loaded, with an error naming the function.

`text_width` measures the UTF-8 text at `ptr` set at `size` px in the card's font, bold when `bold` is non-zero, as the built-in partials measure text. Viewers' fallback fonts run up to ~14% wider, so fit text into the available width divided by 1.14, or center it with `text-anchor="middle"`.

## 4. The envelope

The envelope is the [JSON output](rendering.md#6-json-output) for the run's inputs, with three additions:

| Field          | Contents                                                                                                                     |
| -------------- | ---------------------------------------------------------------------------------------------------------------------------- |
| `user.bio`     | The user's bio (users only; an organization has `user.description`)                                                          |
| `repositories` | The account's repositories, as the built-in plugins see them; private repositories are hidden as `repositories_private` says |
| `events`       | The public events the built-in plugins fetched, in feed order                                                                |

`repositories` is present unless fetching the repository list failed; the envelope's repository totals already page the list, so it costs no extra request. `events` is present only when an events-driven plugin such as `activity` ran: the envelope does not fetch data for a WASM plugin, so enable the built-in plugins whose data it needs. `plugins` holds the results of the enabled built-in plugins, in the full envelope.

A module gets private data, the full envelope, only when the workflow sets `plugins_wasm_private: yes` and the module declares no hosts. Any other module, including every module that declares hosts ([§6](#6-network-access)), gets the public-only envelope: `repositories` without private repositories, `events` with public events only, no `repo` when the repository card's repository is private, and an empty `plugins` and `errors`, as built-in results and errors can name private repositories. The totals in `user` and `computed` are not narrowed: like the card's own totals, they count every repository the token can read, private ones included.

## 5. Writing a plugin in Go

The [`wasm/guest`](../wasm/guest/guest.go) package provides the exports, the JSON handling and helpers (`Inputs`, `Text`, `Wrap`, `TextWidth`, `EscapeXML`, `EscapeMarkdown`). A plugin implements `guest.Plugin`, and `guest.MarkdownRenderer` for a markdown form, and registers itself from `init`, as a c-shared module never runs `main`:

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

`guest.Register` takes options that make up the manifest: `guest.Description(text)` and `guest.Hosts(host, ...)`. A plugin that declares hosts calls `guest.HTTPGet(url, accept)` from `Build`; it returns the status and body, or an error when the request was refused or failed, including a body that could not be read or was over the size limit.

Plugin code outside the module (tests run with `go test`) gets an approximate `TextWidth`, as there is no host to measure with, and answers `HTTPGet` through `guest.StubHTTP`. Other languages work too, as long as the module has the exports in [§3](#3-module-interface).

## 6. Network access

A module whose manifest declares hosts may send HTTPS GET requests to them from `build`. Enabling the plugin with `plugin_<slug>: yes` while the workflow sets `plugins_wasm_network: yes` grants that access. The run's log names the hosts at info level, or warns when the run refuses their requests, and `--wasm-info` and the table in [§1](#1-using-a-wasm-plugin) show them beforehand.

- A request goes only to `https://` on port 443 of a declared host, with no credentials in the URL. A redirect is followed only to a declared host.
- Requests carry no token or cookie and the `User-Agent` `github-metrics`, which names neither the account nor the workflow.
- `render_svg`, `render_markdown` and `manifest` have no network access, so rendering never depends on a request.
- A module that declares hosts gets an envelope that names no private repository and holds no non-public event or built-in plugin result ([§4](#4-the-envelope)), and only its own inputs ([§3](#3-module-interface)). Its account totals still count private repositories, as the card's totals do. Its own inputs, such as its API token, are still its to send, to its declared hosts.
- The run's log shows a request's scheme, host and path, never its query, which may hold the plugin's API key.
- Each response is cached for the rest of the run by URL and `Accept` header, so modules asking for the same URL cost one request.
- The host does not retry. A 429 or 5xx reaches the module as a status, and handling it is the module's job.
- Without `plugins_wasm_network: yes`, or under `use_mocked_data`, every request is refused with an `error` that says why.

`build` calls `http_get` with a JSON request `{"url": "https://...", "accept": "application/json"}` (`accept` defaults to `application/json`). It returns a handle in the high 32 bits and a response length in the low 32 bits. `http_read` copies that response, `{"status": 200, "body": "<base64>", "error": "..."}`, into the `len` bytes at `ptr` and returns the bytes copied, or `-1`. `body` is base64 encoded, so a body that is not UTF-8 arrives unchanged. A request refused, or failed before a response arrived, has `error` set and no status; one whose body could not be read or was over the size limit has both `error` and the response's status. A handle can be read once, and only during the call that made it. Once a build has made 200 calls, refused ones included, `http_get` returns 0. Past 16 MiB of unread responses, it answers with an error until some are read.

## 7. Limits

| Limit                                       | Value                                     |
| ------------------------------------------- | ----------------------------------------- |
| Module file size                            | 64 MiB                                    |
| Module memory                               | 256 MiB                                   |
| One call, instantiation included            | 30 s                                      |
| `build` of a module that declares hosts     | 120 s                                     |
| One call's output                           | 8 MiB                                     |
| Section height                              | 4096 px (larger is capped with a warning) |
| Hosts in a manifest                         | 16                                        |
| `http_get` calls in one `build`             | 200                                       |
| One request, redirects included (5 at most) | 15 s                                      |
| One response body                           | 4 MiB                                     |

A module's stdout and stderr are logged at debug level, up to 64 KiB per call.
