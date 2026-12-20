# github-metrics Makefile
#
# Targets are referenced by the CI workflow
# (.github/workflows/go-ci.yml).

SHELL := /bin/bash

GO        ?= go
GOFLAGS   ?=
BIN_DIR   := bin
LDFLAGS   := -s -w -X main.version=$(shell git describe --tags --dirty --always 2>/dev/null || echo dev)

BINARIES := metrics-cli

# resvg built to WebAssembly and embedded into the Go binaries (see
# scripts/build-resvg-wasm.sh, which pins the resvg version), with its
# version and the license notices of its crates. The files are
# gitignored; targets that build or test the binaries depend on them, so
# they are built when any is missing or the build inputs change.
RESVG_WASM := $(addprefix internal/wasm/resvg/,resvg.wasm VERSION NOTICES.txt)

.PHONY: all build build-cli resvg-wasm test test-resvg test-heavy test-race update-golden golden-png lint vet gen \
        gen-octicons verify-octicons gen-geonames verify-geonames gen-action-yml docker docker-build docker-run-cli \
        docker-smoke release-dry-run \
        hooks-install hooks-run hooks-uninstall \
        check-compat sync-assets clean help \
        docs docs-samples docs-examples docs-lint wasm

all: build

help:
	@echo "Targets:"
	@echo "  build               Build cmd/metrics-cli into bin/"
	@echo "  build-cli           Build only cmd/metrics-cli"
	@echo "  wasm                Build the WASM plugins in wasm/plugins/ into bin/wasm/"
	@echo "  resvg-wasm          Build resvg to WebAssembly for embedding (needs the mise.toml Rust toolchain)"
	@echo "  gen-action-yml      Generate action.yml from assets/plugins/*/metadata.yml + core inputs (M6)"
	@echo "  docker-build        Build the metrics-cli Docker image from Dockerfile (tagged :dev)"
	@echo "  docker-run-cli      Run the metrics-cli Docker image in CLI mode against mocked octocat"
	@echo "  docker-smoke        Run the M10 docker-smoke integration test (requires docker)"
	@echo "  release-dry-run     Trigger .github/workflows/release.yml in dry_run=true mode and watch (requires gh CLI)"
	@echo "  test                Run unit tests (go test ./...)"
	@echo "  test-resvg          Run rasterizer tests, comparing embedded resvg with a resvg binary when one is found"
	@echo "  test-heavy          Run heavy-tagged tests (M4 languages.recent / languages.indepth)"
	@echo "  test-race           Run tests with the race detector"
	@echo "  update-golden       Regenerate every golden file from the current output"
	@echo "  golden-png          Rasterize the golden SVGs to bin/golden-png/"
	@echo "  vet                 Run go vet ./..."
	@echo "  lint                Run golangci-lint, govulncheck, typos, arbitre, shellcheck, rumdl, agnix"
	@echo "  gen                 Run code generation (go generate ./...)"
	@echo "  gen-octicons        Regenerate assets/octicons/data.json from @primer/octicons"
	@echo "  verify-octicons     Ensure committed assets/octicons/data.json matches gen-octicons output"
	@echo "  gen-geonames        Download the current GeoNames cities15000 dump and rebuild internal/geo's city table"
	@echo "  verify-geonames     Rebuild internal/geo's city table from the cached dump NOTICE.txt names and compare"
	@echo "  docker              Build the production Docker image (placeholder; T-126 owns the impl)"
	@echo "  e2e                 Run end-to-end integration tests (placeholder; T122 owns the impl)"
	@echo "  hooks-install       Wire the lefthook git hooks (run once per checkout after \`mise install\`)"
	@echo "  hooks-run           Run every pre-commit hook over the whole tree"
	@echo "  hooks-uninstall     Remove the lefthook git hooks"
	@echo "  check-compat        Check metadata and README links; diff inputs against ./org_repo upstream"
	@echo "  sync-assets         Sync assets/ from ./org_repo"
	@echo "  clean               Remove bin/ and other build artifacts"

build: $(addprefix $(BIN_DIR)/, $(BINARIES))

build-cli: $(BIN_DIR)/metrics-cli

$(BIN_DIR)/%: cmd/%/main.go $(RESVG_WASM)
	@mkdir -p $(BIN_DIR)
	$(GO) build -trimpath -ldflags="$(LDFLAGS)" $(GOFLAGS) -o $@ ./cmd/$*

resvg-wasm: $(RESVG_WASM)

# One run of the script writes all three files. A pattern rule with
# several targets runs its recipe once for all of them in every GNU make
# version (the `&:` grouped-target syntax needs make 4.3, newer than
# macOS ships), so the targets share the stem `resvg`. mise.toml pins
# the Rust, wasm-opt and cargo-about versions the build uses.
internal/wasm/%/resvg.wasm internal/wasm/%/VERSION internal/wasm/%/NOTICES.txt: \
		scripts/build-resvg-wasm.sh scripts/resvg-wasm/about.toml scripts/resvg-wasm/about.hbs mise.toml
	./scripts/build-resvg-wasm.sh

# Generate action.yml from assets/plugins/<slug>/metadata.yml + core
# inputs. Driven by internal/tools/gen-action-yml/. Must be re-run
# whenever a plugin metadata.yml changes;
# TestGenerate_MatchesCommittedActionYML (run by `go test ./...` in CI)
# fails when the committed action.yml differs from this target's output.
gen-action-yml:
	$(GO) run ./internal/tools/gen-action-yml --output ./action.yml

# Build the WASM plugins under wasm/plugins/ into bin/wasm/
# (docs/wasm-plugins.md).
wasm:
	@mkdir -p $(BIN_DIR)/wasm
	@for dir in wasm/plugins/*/; do \
	  slug=$$(basename $$dir); \
	  echo "GOOS=wasip1 GOARCH=wasm $(GO) build -buildmode=c-shared -o $(BIN_DIR)/wasm/$$slug.wasm ./$$dir"; \
	  GOOS=wasip1 GOARCH=wasm $(GO) build -trimpath -buildmode=c-shared -o $(BIN_DIR)/wasm/$$slug.wasm ./$$dir || exit 1; \
	done

# Build the metrics-cli Docker image. The image is multi-stage: a rust
# stage builds resvg to WebAssembly, the Go builder embeds it into the
# binaries, and the runtime layer bundles them plus fonts. Multi-arch build + size budget assertion live in
# .github/workflows/release.yml (M10).
docker-build:
	docker build -t ghcr.io/mjun0812/github-metrics:dev .

# Run the metrics-cli Docker image in CLI mode against the
# `octocat` mock fixture. Prints the rendered SVG to stdout. Use to
# smoke-test the image without needing a real GitHub token.
docker-run-cli:
	docker run --rm \
	  -e GITHUB_ACTIONS=false \
	  ghcr.io/mjun0812/github-metrics:dev \
	  --user octocat --plugin use_mocked_data=true --template classic \
	  --output svg --dryrun --filename -

test: $(RESVG_WASM)
	$(GO) test ./...

# Runs the rasterizer tests: PNG/JPEG rasterization round-trips and
# applyPadding (internal/render), the engine E2E raster path
# (tests/integration), and the golden-SVG visual regression suite
# (tests/visual). With a resvg binary on PATH or in METRICS_RESVG_PATH,
# TestResvgWasm_MatchesBinary also checks that the embedded module and
# the binary produce identical PNGs.
test-resvg: $(RESVG_WASM)
	$(GO) test ./internal/render -run 'Resvg|ApplyPadding'
	$(GO) test ./tests/integration -run 'Resvg'
	$(GO) test ./tests/visual

# Runs the heavy-tagged tests (M4 languages.recent / languages.indepth).
# These tests depend on go-enry's embedded language DB and go-git's
# pure-Go shallow clone, both of which add wall time / I/O overhead.
# Default `make test` skips them; CI runs them as a separate parallel
# job.
test-heavy: $(RESVG_WASM)
	$(GO) test -tags=heavy ./...

test-race: $(RESVG_WASM)
	$(GO) test -race ./...

# Regenerates every golden: the integration SVG / JSON goldens, the
# per-plugin partial goldens (every package that declares -update), and
# the SVG hash golden. An SVG golden is rewritten only when it differs
# beyond the footer timestamp, so `git status` afterwards lists exactly
# the goldens whose content changed.
update-golden:
	$(GO) test ./tests/integration/... -update
	$(GO) test $$(git grep -l 'flag.Bool("update"' -- 'internal/*_test.go' | xargs -n1 dirname | sort -u | sed 's|^|./|') -update
	UPDATE_GOLDEN=1 $(GO) test ./internal/render -run TestHash_GoldenOctocat

# Rasterizes the classic / repository golden SVGs to bin/golden-png/ for
# visual inspection, through the same resvg renderer production uses.
golden-png: $(RESVG_WASM)
	$(GO) run ./internal/tools/svg2png --out $(BIN_DIR)/golden-png tests/golden/classic/*.svg tests/golden/repository/*.svg

vet:
	$(GO) vet ./...

lint:
	golangci-lint run --timeout=10m
	govulncheck ./...
	typos
	arbitre
	git ls-files -z '*.sh' | xargs -0 shellcheck
	rumdl check .
	agnix .

gen:
	$(GO) generate ./...
	$(GO) run ./internal/tools/gen-graphql

# Regenerate assets/octicons/data.json from the npm-installed
# @primer/octicons build/data.json. Requires `npm install --no-save
# @primer/octicons` to have populated node_modules/ beforehand.
gen-octicons:
	$(GO) run ./internal/tools/gen-octicons \
	  -in node_modules/@primer/octicons/build/data.json \
	  -out assets/octicons/data.json

# Verify the committed octicons asset is byte-identical to what
# gen-octicons produces from the current upstream. Used in CI to catch
# stale artifacts when @primer/octicons gets bumped.
verify-octicons: gen-octicons
	git diff --exit-code assets/octicons/data.json

# Rebuild internal/geo/cities15000.tsv and NOTICE.txt from today's
# GeoNames cities15000 dump (scripts/build-geonames.sh). GeoNames keeps
# no old dumps, so verify-geonames needs the zip a previous gen-geonames
# left in .cache/geonames/ (or GEONAMES_ZIP) and cannot run on a fresh
# checkout.
gen-geonames:
	./scripts/build-geonames.sh

verify-geonames:
	./scripts/build-geonames.sh --verify

# M10 production build alias.
docker: docker-build

# Run the M10 docker-smoke integration test. The test is gated by the
# `docker_smoke` build tag so default `make test` skips it. Skips
# automatically if the docker binary is not available on PATH.
docker-smoke:
	$(GO) test -tags=docker_smoke -v ./tests/integration/...

# Trigger the release workflow in dry-run mode and follow its output.
# Pushes all artifacts as workflow-artifacts with 7-day retention;
# no GHCR push, no GitHub Release entry, no cosign signing happens.
# Useful as a pre-tag verification gate.
release-dry-run:
	gh workflow run release.yml -f dry_run=true
	@sleep 3
	gh run watch

hooks-install:
	@if ! command -v lefthook >/dev/null 2>&1; then \
		echo "lefthook not found on PATH. Run 'mise install' first."; \
		exit 1; \
	fi
	lefthook install

hooks-run:
	lefthook run pre-commit --all-files

hooks-uninstall:
	@if command -v lefthook >/dev/null 2>&1; then \
		lefthook uninstall; \
	else \
		echo "lefthook not on PATH; nothing to uninstall."; \
	fi

# Documentation generation targets.
#
# `docs`           — regenerates docs/plugins/*.md and the README
#                    plugins-gallery AUTOGEN block from
#                    assets/plugins/*/metadata.yml. No token needed.
# `docs-samples`   — renders the plugin sample SVGs
#                    listed in scripts/samples.json via scripts/gen-doc-samples.sh. Requires
#                    GITHUB_TOKEN and the docker image
#                    github-metrics:local (which bundles resvg).
# `docs-examples`  — convenience target: run docs-samples then docs in
#                    the correct order.
# `docs-lint`      — checks generated docs, locale parity and site links.
docs:
	GO=$(GO) $(GO) run ./internal/tools/gen-plugin-docs

docs-samples:
	bash scripts/gen-doc-samples.sh

docs-examples: docs-samples docs

docs-lint:
	GO=$(GO) $(GO) run ./internal/tools/gen-plugin-docs -check
	bash site/build.sh --minify --cleanDestinationDir
	python3 site/check.py

check-compat:
	$(GO) run ./internal/tools/check-compat

sync-assets:
	./scripts/sync-assets.sh

clean:
	rm -rf $(BIN_DIR) $(RESVG_WASM)
