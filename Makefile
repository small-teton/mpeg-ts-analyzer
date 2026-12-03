.PHONY: build test coverage demo check-demo check-docs-policy clean setup install uninstall release gui-run gui-run-sample gui-test gui-lint gui-screenshots check-gui-screenshots gui-package

DOCS_POLICY_BASE ?= origin/master

build:
	go build -v ./...

test:
	go test -v ./...

coverage:
	@mkdir -p out
	go test -coverprofile=out/bitbuffer.out -covermode=set ./bitbuffer/...
	go test -coverprofile=out/tsparser.out -covermode=set ./tsparser/...
	go test -coverprofile=out/analysis.out -covermode=set ./internal/analysis/...
	go test -coverprofile=out/aribtext.out -covermode=set ./internal/aribtext/...
	@echo "\n=== bitbuffer ==="
	@go tool cover -func=out/bitbuffer.out | tail -1
	@echo "=== tsparser ==="
	@go tool cover -func=out/tsparser.out | tail -1
	@echo "=== analysis ==="
	@go tool cover -func=out/analysis.out | tail -1
	@echo "=== aribtext ==="
	@go tool cover -func=out/aribtext.out | tail -1

demo:
	./docs/demo/render-container.sh

check-demo:
	./docs/demo/render.sh --check

check-docs-policy:
	go run ./tools/docs_policy --base "$(DOCS_POLICY_BASE)" --head HEAD

# Desktop GUI (gui/, Rust). Runs on the host; see docs/development/index.md.
GUI_CLI := $(CURDIR)/out/gui/mpeg-ts-analyzer
GUI_ARGS ?=

gui-run:
	go build -o "$(GUI_CLI)" .
	MPEG_TS_ANALYZER_CLI="$(GUI_CLI)" cargo run --manifest-path gui/Cargo.toml -- $(GUI_ARGS)

# Open the GUI on a sample and analyze the whole file (--limit 0 = to EOF).
# Override SAMPLE to open another file: make gui-run-sample SAMPLE=path/to.ts
SAMPLE ?= sample_data/sample_188byte_video_mpeg2_320x240_25fps_audio_mp2_48000Hz.ts

gui-run-sample:
	$(MAKE) gui-run GUI_ARGS='"$(SAMPLE)" --limit 0'

# The CLI integration tests in gui/ run against the CLI built from this tree.
gui-test:
	go build -o "$(GUI_CLI)" .
	MPEG_TS_ANALYZER_CLI="$(GUI_CLI)" cargo test --manifest-path gui/Cargo.toml --locked

gui-lint:
	cargo fmt --manifest-path gui/Cargo.toml --check
	cargo clippy --manifest-path gui/Cargo.toml --all-targets --locked -- -D warnings
	cargo clippy --manifest-path gui/Cargo.toml --all-targets --locked --features screenshots -- -D warnings

# README screenshots (docs/images/gui-*.png), rendered from fixtures on macOS,
# the canonical renderer. gui-screenshots writes them; check-gui-screenshots
# compares fresh renderings with them.
gui-screenshots:
	UPDATE_SNAPSHOTS=1 cargo test --manifest-path gui/Cargo.toml --locked --features screenshots readme_screenshots

check-gui-screenshots:
	cargo test --manifest-path gui/Cargo.toml --locked --features screenshots readme_screenshots

# Packages the GUI for this OS with a CLI built from this tree. (Releases bundle
# the published CLI release named in gui/BUNDLED_CLI_VERSION instead.)
# Needs cargo-packager and cargo-about (see docs/development/index.md).
gui-package:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "gui/target/bundled-cli/mpeg-ts-analyzer$$(go env GOEXE)" .
	mkdir -p gui/target/notices
	gui/scripts/third-party-notices.sh gui/target/notices/THIRD-PARTY-NOTICES.txt
	cd gui && cargo packager --release

clean:
	rm -rf out/ dist/

install:
	go install ./...

uninstall:
	rm -f $(shell go env GOPATH)/bin/mpeg-ts-analyzer

release:
	@VERSION=$$(cat VERSION | tr -d '[:space:]') && \
	echo "Releasing v$$VERSION..." && \
	git tag "v$$VERSION" && \
	git push origin "v$$VERSION"

setup:
	git config core.hooksPath .githooks
