LITHE_HOST_DIR ?= $(abspath ../..)
LITHE_CORE_RUST_DIR ?= $(abspath ../../../Lithe-core-rust)
SDK_DIR ?= $(LITHE_CORE_RUST_DIR)/shared/plugins/sdk/go
SDK_MODULE := github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go
CORE_REVISION := 30d3493d6ec8f66a87a1bace826b479421dcd8c8
export GOWORK := off
export GOPROXY := off
export GOTOOLCHAIN := local
export CGO_ENABLED := 0
export GOTELEMETRY := off

.PHONY: package test check frontend
export LITHE_HOST_DIR
package check: frontend
frontend:
	@bash scripts/native.sh build

package test check:
	@set -eu; \
	sdk=$$(cd "$(SDK_DIR)" && pwd -P); \
	test "$$(git -C "$$sdk" rev-parse --show-prefix)" = shared/plugins/sdk/go/ || \
	  { printf '%s\n' 'Expected a Core SDK checkout' >&2; exit 1; }; \
	mkdir -p dist; work=dist/.build; mkdir "$$work"; \
	trap 'rm -rf "$$work"' EXIT; \
	cp go.mod "$$work/build.mod"; cp go.sum "$$work/build.sum"; \
	git -C "$$sdk" archive --format=tar "$(CORE_REVISION)" go.mod lithe > "$$work/sdk.tar"; \
	mkdir "$$work/sdk"; tar -xf "$$work/sdk.tar" -C "$$work/sdk"; \
	go mod edit -modfile="$$work/build.mod" -replace="$(SDK_MODULE)=./$$work/sdk"; \
	if [ '$@' != package ]; then go test -mod=readonly -modfile="$$work/build.mod" -timeout=30s -count=1 . ./tests/provider/...; fi; \
	if [ -n "$(FIXTURE_BIN)" ] && [ '$@' = check ]; then \
	  go build -mod=readonly -modfile="$$work/build.mod" -buildvcs=false -trimpath -o "$(FIXTURE_BIN)" ./tests/provider; \
	fi; \
	if [ '$@' != test ]; then \
	  pkg="$$work/package"; mkdir -p "$$pkg/bin"; exe=$$(go env GOEXE); \
	  go build -mod=readonly -modfile="$$work/build.mod" -buildvcs=false -trimpath -o "$$pkg/bin/dependencies$$exe" .; \
	  mkdir "$$pkg/lib"; cp dist/dependencies.dylib "$$pkg/lib/"; \
	  sha=$$(shasum -a 256 "$$pkg/lib/dependencies.dylib" | cut -d ' ' -f1); \
	  sed "s/@EXE@/$$exe/g;s/@SHA256@/$$sha/g" plugin.json.in > "$$pkg/plugin.json"; \
	  if [ '$@' = check ]; then bash scripts/native.sh check "$$pkg"; fi; \
	  if [ -e dist/package ]; then mv dist/package "$$work/previous"; fi; \
	  mv "$$pkg" dist/package; \
	fi
