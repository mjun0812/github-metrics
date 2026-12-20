# Third-party licenses

This project bundles and redistributes several third-party works. Their licenses are reproduced (or referenced) below in fulfillment of each license's attribution / redistribution requirements. The MIT terms for this project itself live in [`LICENSE`](LICENSE).

---

## lowlighter/metrics — MIT

<https://github.com/lowlighter/metrics>

This project is a Go port of a subset of `lowlighter/metrics`. Adopted plugins and templates are DOM-compatible with the corresponding parts of that upstream project, and the JSON output follows its shape.

```text
MIT License

Copyright (c) lowlighter and contributors

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

---

## GitHub Primer Octicons — MIT

Version: `19.25.0` — <https://github.com/primer/octicons>

The SVG icons referenced across templates come from Primer/Octicons. The pruned dataset is committed to this repository as [`assets/octicons/data.json`](assets/octicons/data.json) and embedded into the binary at build time.

```text
MIT License

Copyright (c) GitHub, Inc.

Permission is hereby granted, free of charge, to any person obtaining a copy
of this software and associated documentation files (the "Software"), to deal
in the Software without restriction, including without limitation the rights
to use, copy, modify, merge, publish, distribute, sublicense, and/or sell
copies of the Software, and to permit persons to whom the Software is
furnished to do so, subject to the following conditions:

The above copyright notice and this permission notice shall be included in all
copies or substantial portions of the Software.

THE SOFTWARE IS PROVIDED "AS IS", WITHOUT WARRANTY OF ANY KIND, EXPRESS OR
IMPLIED, INCLUDING BUT NOT LIMITED TO THE WARRANTIES OF MERCHANTABILITY,
FITNESS FOR A PARTICULAR PURPOSE AND NONINFRINGEMENT. IN NO EVENT SHALL THE
AUTHORS OR COPYRIGHT HOLDERS BE LIABLE FOR ANY CLAIM, DAMAGES OR OTHER
LIABILITY, WHETHER IN AN ACTION OF CONTRACT, TORT OR OTHERWISE, ARISING FROM,
OUT OF OR IN CONNECTION WITH THE SOFTWARE OR THE USE OR OTHER DEALINGS IN THE
SOFTWARE.
```

---

## Liberation Sans, Serif and Mono — SIL Open Font License 1.1

Upstream: <https://github.com/liberationfonts/liberation-fonts>

The Liberation Sans, Liberation Serif and Liberation Mono TrueType fonts (Regular and Bold) are embedded via `//go:embed` in [`internal/render/fontmetrics/fonts/`](internal/render/fontmetrics/fonts/). Liberation Sans is used for Go-side text-width measurement, and all three families are loaded by the embedded resvg rasterizer. The license is embedded in the binaries with the fonts and ships as `THIRD_PARTY_NOTICES_liberation-fonts.txt`, attached to each GitHub Release and at `/usr/share/doc/github-metrics/` in the Docker image. The full OFL-1.1 license text with the Google + Red Hat copyright notices is at [`internal/render/fontmetrics/fonts/LICENSE.txt`](internal/render/fontmetrics/fonts/LICENSE.txt) and is preserved verbatim.

Redistribution requirements per OFL-1.1:

- The font is bundled with its copyright notice and full license text (satisfied by `LICENSE.txt` above, which is also embedded in and shipped with the binaries).
- The font is not sold on its own.
- Modified copies of the font are not carried under the same name.

---

## Noto Sans CJK JP + Noto Color Emoji — SIL Open Font License 1.1

Upstream: <https://github.com/googlefonts/noto-cjk> · <https://github.com/googlefonts/noto-emoji>

The Docker runtime image installs Noto Sans CJK JP and Noto Color Emoji via `apt-get install fonts-noto-cjk fonts-noto-color-emoji` (see [`Dockerfile`](Dockerfile)) so resvg can rasterize CJK and emoji glyphs. These fonts are supplied by Debian's packaging and remain governed by OFL-1.1. The OFL text is not duplicated here — Debian ships it under `/usr/share/doc/fonts-noto-cjk/copyright` and `/usr/share/doc/fonts-noto-color-emoji/copyright` inside the resulting image.

---

## resvg — MIT OR Apache-2.0

Version: `0.47.0` — <https://github.com/linebender/resvg>

The `resvg` command-line program is compiled to WebAssembly by [`scripts/build-resvg-wasm.sh`](scripts/build-resvg-wasm.sh) from the crate published on crates.io, embedded into the Go binary via `//go:embed` in [`internal/wasm/`](internal/wasm/), and run in-process by [`internal/render/resvg.go`](internal/render/resvg.go) for PNG / JPEG output. The module also contains resvg's Rust dependencies (usvg, tiny-skia, fontdb, rustybuzz and others), each under its own permissive license: MIT, Apache-2.0, BSD-3-Clause, BSD-2-Clause or Zlib.

The build generates the license text of every crate in the module with [cargo-about](https://github.com/EmbarkStudios/cargo-about) (configuration in [`scripts/resvg-wasm/`](scripts/resvg-wasm/)) and ships it as `THIRD_PARTY_NOTICES_resvg.txt`: attached to each GitHub Release, at `/usr/share/doc/github-metrics/THIRD_PARTY_NOTICES_resvg.txt` in the Docker image, and embedded in the binaries next to the module. The build fails if a crate's license is not on the accepted list, so the notices cannot fall behind a resvg upgrade. See the upstream repository's [`LICENSE-MIT`](https://github.com/linebender/resvg/blob/master/LICENSE-MIT) and [`LICENSE-APACHE`](https://github.com/linebender/resvg/blob/master/LICENSE-APACHE) for the full texts.

---

## GeoNames cities15000 — CC BY 4.0

Upstream: <https://download.geonames.org/export/dump/> · License: <https://creativecommons.org/licenses/by/4.0/>

The stargazers-worldmap variant embeds a trimmed derivative of the GeoNames `cities15000.txt` dataset (populated cities of 15 000+ inhabitants). The file lives at [`internal/geo/cities15000.tsv`](internal/geo/cities15000.tsv) and is loaded via `//go:embed`. [`scripts/build-geonames.sh`](scripts/build-geonames.sh) builds it from the GeoNames dump (`mise run gen-geonames`; see [CONTRIBUTING.md](CONTRIBUTING.md#geonames-city-table)).

Changes made to the data: only the primary UTF-8 name, ASCII name, latitude, longitude, ISO 3166-1 alpha-2 country code and population columns are kept, dropping the multi-language alternate names to reduce the binary footprint, and latitude and longitude are rounded to 4 decimal places (about 11 m).

Attribution (required by CC BY 4.0):

> This work is based on data from GeoNames — <https://www.geonames.org/> — licensed under CC BY 4.0.

The same script writes [`internal/geo/NOTICE.txt`](internal/geo/NOTICE.txt), which carries this attribution, the changes, the GeoNames export date and the SHA-256 of the dump the table was built from. It is embedded in the binaries with the table and ships as `THIRD_PARTY_NOTICES_geonames.txt`, attached to each GitHub Release and at `/usr/share/doc/github-metrics/` in the Docker image.

---

## Natural Earth 1:110m Admin 0 Countries — Public domain (PDDL)

Upstream: <https://github.com/nvkelso/natural-earth-vector> · <https://www.naturalearthdata.com/about/terms-of-use/>

The stargazers-worldmap variant embeds an equirectangular SVG rendering of Natural Earth's 1:110m Admin 0 Countries polygons at [`internal/geo/worldmap/worldmap.svg`](internal/geo/worldmap/worldmap.svg). The SVG is generated from `ne_110m_admin_0_countries.geojson` with a coordinate-precision trim (one decimal place) and small-island filter to keep the file compact.

Natural Earth is released into the public domain via the [Public Domain Dedication and License](https://opendatacommons.org/licenses/pddl/1-0/); no attribution is required, but we credit the maintainers as a courtesy.

---

## Go module dependencies

Every direct and transitive Go dependency listed in [`go.mod`](go.mod) is licensed under a permissive OSI license (MIT, BSD-2/3, Apache-2.0). No GPL / AGPL / LGPL / MPL licensed code is linked into the binary. The upstream repository of each dependency ships its own `LICENSE` file; consult [`pkg.go.dev`](https://pkg.go.dev) for individual notices.
