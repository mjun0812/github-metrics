# syntax=docker/dockerfile:1.7
#
# github-metrics production container (M10 T-126). The Go binaries
# embed the `resvg` rasterizer, compiled to WebAssembly, so the PNG /
# JPEG output path runs without additional setup or a resvg binary.
# #409 Phase D (#694) replaced the chromedp/headless-chromium renderer
# with resvg, removing ~500 MB of chromium from the image and the whole
# class of "distro bumped chromium and headless crashes in a container"
# incidents (the 2026-07-06 bookworm chromium 149→150 SIGTRAP outage).
#
# Multi-arch: built for linux/amd64 + linux/arm64 via `docker buildx`
# in .github/workflows/release.yml. No arch-specific RUN steps: the
# resvg WebAssembly module runs on any architecture, so its stage runs
# once at the build platform, and the Go builder stage runs at the
# target platform.
#
# Runtime user: `metrics` (uid 10001, gid 10001) — non-root for
# defence-in-depth. resvg runs inside the Go process with no sandbox or
# seccomp requirements, so no special flags are needed.
#
# Image size budget: ≤ 500 MB per platform (asserted in CI by the
# docker_smoke gate). The pre-Phase-D budget was ≤ 900 MB, dominated by
# chromium (~500 MB); with chromium gone the runtime is bookworm-slim +
# the Go binaries (each carrying the ~3 MB resvg module) + fonts (Noto
# CJK ~80 MB, Noto emoji, Liberation — all kept because resvg loads the
# system font directories for glyphs the embedded fonts lack), ~200 MB
# observed.
#
# Build (local):  docker build -t github-metrics:dev .
# Run   (local):  docker run --rm github-metrics:dev metrics-cli --help

# --- resvg WebAssembly stage ----------------------------------------
# Builds resvg to wasm32-wasip1 with scripts/build-resvg-wasm.sh, which
# downloads the pinned crate from crates.io and checks its checksum. The
# module is the same for every target architecture, so this stage runs
# once at the build platform ($BUILDPLATFORM) instead of under QEMU.
# It also writes the license notices of the crates in the module, with
# cargo-about, installed here from its checksum-verified prebuilt
# release. Keep the Rust and cargo-about versions in step with mise.toml.
# The full rust image provides curl; wasm-opt is not installed, so the
# module is embedded unoptimized (~2.9 MB rather than ~2.4 MB).
FROM --platform=$BUILDPLATFORM rust:1.100.1-bookworm AS resvg-wasm
ARG BUILDARCH
ARG CARGO_ABOUT_VERSION=0.9.3
RUN set -eu; \
    case "$BUILDARCH" in \
      amd64) arch=x86_64; sha=3ad1e94ea1e63d69d1961f4fb15ccbbe9575d906111f96d2cb4dce6df48f71b4 ;; \
      arm64) arch=aarch64; sha=eb4d9ff6ebd2518152a8308729431a04b3836e71d2bd5ead7aea69f91a71162e ;; \
      *) echo "no cargo-about release for $BUILDARCH" >&2; exit 1 ;; \
    esac; \
    name="cargo-about-${CARGO_ABOUT_VERSION}-${arch}-unknown-linux-musl"; \
    curl -fsSL -o /tmp/cargo-about.tar.gz \
      "https://github.com/EmbarkStudios/cargo-about/releases/download/${CARGO_ABOUT_VERSION}/${name}.tar.gz"; \
    echo "${sha}  /tmp/cargo-about.tar.gz" | sha256sum -c -; \
    tar -xzf /tmp/cargo-about.tar.gz -C /tmp; \
    install -m 0755 "/tmp/${name}/cargo-about" /usr/local/cargo/bin/cargo-about; \
    rm -rf /tmp/cargo-about.tar.gz "/tmp/${name}"; \
    rustup target add wasm32-wasip1
COPY scripts/build-resvg-wasm.sh /src/scripts/build-resvg-wasm.sh
COPY scripts/resvg-wasm/ /src/scripts/resvg-wasm/
RUN RESVG_WASM_OUT_DIR=/out RESVG_WASM_WORKDIR=/work \
    /src/scripts/build-resvg-wasm.sh

# --- Build stage ----------------------------------------------------
FROM golang:1.27-bookworm AS build

WORKDIR /src

# Cache module downloads independently of source edits.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# The resvg module the binaries embed (internal/wasm).
COPY --from=resvg-wasm /out/ internal/wasm/resvg/

# -trimpath strips local paths; ldflags pin the version into
# main.version (matches the build task's flags in mise-tasks/tasks.toml +
# constitution Technical Constraints). CGO_ENABLED=0 keeps the binary
# statically linked so the runtime stage does not need glibc-compat
# headaches when arm64 emulation is in play.
ARG VERSION=dev
ENV CGO_ENABLED=0
RUN go build -trimpath \
    -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/metrics-cli ./cmd/metrics-cli

# svg2png rasterizes a standalone metrics SVG to PNG through the same
# internal/render.Resvg path that --output png uses, with zero API calls
# (#527). The regen-doc-samples render job ships it alongside metrics-cli
# so it can fetch each sample's SVG once and derive the PNG locally
# instead of running a second full API fetch. It is a static
# CGO_ENABLED=0 binary (~few MB) so the image-size impact is trivial.
RUN go build -trimpath \
    -ldflags="-s -w" \
    -o /out/svg2png ./internal/tools/svg2png

# --- Runtime stage --------------------------------------------------
FROM debian:bookworm-slim

# Install the system fonts resvg loads for the glyphs the embedded
# Liberation Sans / Serif / Mono lack (CJK, emoji), plus CA certs,
# and clean apt metadata in the same layer so the cleanup shrinks the
# image. The Noto CJK set costs ~80 MB but is required for CJK glyph
# rendering in repo / display names. fonts-liberation duplicates the
# embedded Liberation faces (identical files) and adds their italic
# styles.
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        fonts-noto-color-emoji \
        fonts-noto-cjk \
        fonts-liberation \
    && apt-get clean \
    && rm -rf /var/lib/apt/lists/* /var/cache/apt/archives/*.deb

# Binaries land at /usr/local/bin/, owned by root and mode 0755.
COPY --from=build /out/metrics-cli /usr/local/bin/metrics-cli

# Attribution (CC BY 4.0) for the GeoNames city table metrics-cli embeds.
COPY internal/geo/NOTICE.txt /usr/share/doc/github-metrics/THIRD_PARTY_NOTICES_geonames.txt
# License notices of the Rust crates compiled into the embedded resvg
# module, and the OFL license of the Liberation fonts the binaries embed
# (both also embedded in the binaries).
COPY --from=resvg-wasm /out/NOTICES.txt /usr/share/doc/github-metrics/THIRD_PARTY_NOTICES_resvg.txt
COPY internal/render/fontmetrics/fonts/LICENSE.txt /usr/share/doc/github-metrics/THIRD_PARTY_NOTICES_liberation-fonts.txt

# svg2png is a developer/CI aid (regen-doc-samples render job, #527), not
# part of the action / CLI contract. It rasterizes with the same embedded
# resvg module as metrics-cli.
COPY --from=build /out/svg2png /usr/local/bin/svg2png

# Run as root so `output_action: commit` / `filename:` writes into
# GitHub Actions' `/github/workspace` mount succeed. That directory is
# owned by the runner user (uid 1001) and refuses writes from any other
# uid, so a non-root container UID cannot land the output file (#779).
# `lowlighter/metrics` runs as root for the same reason.
ENTRYPOINT ["/usr/local/bin/metrics-cli"]
