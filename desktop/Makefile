# Builds, runs, tests and packages the Lithe desktop client. Run it from desktop/, or from the
# repository root, whose Makefile forwards every goal here. Every Go command goes through
# scripts/desktop/desktop-go.sh, which first builds the pinned Lithe-core-rust library and points
# cgo at it; a plain go build or go test does not link.
#
#   make build                  dev-tagged development build; the Dock icon shows Dev
#   make run | dev              dev-tagged build with every registered module packaged and
#     injected, then start (Dock badge: Dev); add test to also run module tests (make run test),
#     plugin=<name>[,<name>...] injects selected modules, NO_PLUGINS=1 none
#   make build-plugin           the same injected build without starting it (add test for module tests)
#   make sandbox version=0.8.33 run a local package with its own user data (default: viva.toml)
#     scenario=new-user|marketplace runs a scripted check instead; net=offline|slow|timeout|flaky
#     starts on that network; every start is a new user's unless keep=1; trust=1 starts new-user with the
#     project trusted instead of asking the person at the window; make sandbox-net mode=... switches it
#   make test                   all tests
#   make check                  gofmt, vet and tests, as Desktop CI runs them
#   make package                untagged release build and host formats in dist/desktop/<os>-<arch>/
#   make package ARCH=amd64 NO_SIGN=1
#   make release NO_SIGN=1      macOS arm64+amd64, Windows amd64, or the Linux host architecture
#
# LITHE_CORE_RUST_DIR=<checkout> builds against a local Lithe-core-rust checkout instead of the
# pinned revision; see scripts/desktop/build-desktop-core.sh.
#
# On Windows, running from Git Bash or directly with GNU make both work when Git's POSIX tools are available; MinGW-w64 provides GNU make as mingw32-make.

ifeq ($(OS),Windows_NT)
# Native Windows GNU make (MinGW/WinLibs) inherits Windows' PATH, where C:\Windows\System32
# (WSL bash.exe) precedes Git's usr/bin. Scripts with #!/usr/bin/env bash then launch WSL bash
# with a Windows backslash path and fail. Prepend the POSIX shell's /usr/bin when PATH uses ';'.
ifneq (,$(findstring ;,$(PATH)))
POSIX_BIN := $(shell cygpath -w /usr/bin 2>/dev/null)
ifneq (,$(POSIX_BIN))
export PATH := $(POSIX_BIN);$(PATH)
endif
endif
endif

SCRIPTS := ../scripts/desktop
# The directory a relative open= path names. make sandbox runs this file from desktop/, so a user
# who ran make from the repository root would otherwise have open=. mean the desktop module; the
# root Makefile exports its own directory when it forwards here, and ?= keeps that value.
LITHE_SANDBOX_OPEN_BASE ?= $(CURDIR)
sandbox: export LITHE_SANDBOX_OPEN_BASE := $(LITHE_SANDBOX_OPEN_BASE)
# go build -o writes the exact name it is given, so the Windows build needs the .exe suffix that
# go env GOEXE reports; it is empty on macOS and Linux.
BIN := ../.artifacts/desktop/bin/lithe$(shell go env GOEXE)
ARCH ?= $(shell go env GOARCH)
FORMAT ?=
# The version in viva.toml, which the client embeds and displays.
VERSION := $(shell sed -n 's/^version = "\([0-9.]*\)"$$/\1/p' viva.toml)
PACKAGE_FLAGS = --arch $(ARCH) $(if $(FORMAT),--format $(FORMAT)) $(if $(NO_SIGN),--no-sign)

.DEFAULT_GOAL := help
.PHONY: help core build build-plugin run run-plugin plugin dev sandbox sandbox-net test vet fmt fmt-check check version package release clean

help:
	@echo "make run | dev     dev-tagged build with auto-packaged registered plugins, then start (NO_PLUGINS=1 to skip plugins)"
	@echo "make run test      same as make run, also running each module's tests"
	@echo "make run plugin    same as make run; use plugin=<name>[,<name>...] to inject selected modules (e.g. make run plugin=github,markdown)"
	@echo "make build-plugin  package registered modules and build Dev binary with them injected (without launching; add test for module tests)"
	@echo "make sandbox       package and start an isolated preview (version=0.8.33 or VERSION=..., default: viva.toml)"
	@echo "                   scenario=new-user|marketplace, net=normal|offline|slow|timeout|flaky, keep=1, trust=1, open=PATH"
	@echo "make sandbox-net   show or switch the running sandbox's network (mode=offline ...)"
	@echo "make build         dev-tagged development build (Dock badge: Dev)"
	@echo "make core          build and stage the debug Lithe-core-rust library only"
	@echo "make test | vet    go test or go vet of every package"
	@echo "make version       print the version in viva.toml"
	@echo "make fmt           gofmt -w every file; make fmt-check only lists them"
	@echo "make check         fmt-check, vet and test"
	@echo "make package       untagged release build in dist/desktop/<os>-<arch>/ (no Dev badge; ARCH, FORMAT, NO_SIGN=1)"
	@echo "make release       macOS arm64+amd64, Windows amd64, or the Linux host architecture"
	@echo "make clean         remove the client builds and packages (the core cache stays)"

# desktop-go.sh selects the core target (x86_64-pc-windows-gnu on Windows), which a direct
# build-desktop-core.sh call would take from the rustc host instead.
core:
	$(SCRIPTS)/desktop-go.sh --print-core-stage

build:
	$(SCRIPTS)/desktop-go.sh build -tags dev -o $(BIN) ./cmd/lithe

# Export the value as data, not as part of the shell command. An explicit empty version is invalid.
sandbox: export LITHE_SANDBOX_VERSION := $(if $(filter undefined,$(origin version)),$(value VERSION),$(value version))
sandbox: export LITHE_SANDBOX_SCENARIO := $(value scenario)
sandbox: export LITHE_SANDBOX_NET := $(value net)
sandbox: export LITHE_SANDBOX_KEEP := $(value keep)
sandbox: export LITHE_SANDBOX_TRUST := $(value trust)
sandbox: export LITHE_SANDBOX_OPEN := $(value open)
sandbox:
	$(SCRIPTS)/package-desktop.sh --sandbox-version "$$LITHE_SANDBOX_VERSION"
	node $(SCRIPTS)/sandbox.mjs run

sandbox-net: export LITHE_SANDBOX_NET := $(value mode)
sandbox-net:
	node $(SCRIPTS)/sandbox.mjs net

PLUGIN_FILTER := $(or $(value plugin),$(value PLUGIN))
PLUGIN_RUN_GOALS := $(filter run dev run-plugin build-plugin,$(MAKECMDGOALS))
RUN_WITH_TESTS := $(if $(and $(PLUGIN_RUN_GOALS),$(filter test,$(MAKECMDGOALS))),1)
TEST_FLAG = $(if $(RUN_WITH_TESTS),--test)

run:
	@if [ -n "$(NO_PLUGINS)" ]; then \
		$(MAKE) build && $(BIN); \
	else \
		$(SCRIPTS)/run-with-plugins.sh $(TEST_FLAG) $(if $(filter-out plugin all 1 true yes,$(PLUGIN_FILTER)),--plugin "$(PLUGIN_FILTER)"); \
	fi

plugin:
	@:

run-plugin:
	$(SCRIPTS)/run-with-plugins.sh $(TEST_FLAG) $(if $(filter-out plugin all 1 true yes,$(PLUGIN_FILTER)),--plugin "$(PLUGIN_FILTER)")

build-plugin:
	$(SCRIPTS)/run-with-plugins.sh --build-only $(TEST_FLAG) $(if $(filter-out plugin all 1 true yes,$(PLUGIN_FILTER)),--plugin "$(PLUGIN_FILTER)")

# dev is another name for run. Depending on run instead of repeating its recipe starts the client
# once when make run dev names both; the no-op recipe keeps make from reporting nothing to be done.
dev: run
	@:

# When paired with run/dev/run-plugin/build-plugin (e.g. `make run test`), `test` enables module
# tests in run-with-plugins.sh instead of running the full desktop Go test suite afterwards.
ifeq ($(RUN_WITH_TESTS),1)
test:
	@:
else
test:
	$(SCRIPTS)/desktop-go.sh test ./...
	$(SCRIPTS)/desktop-go.sh test -tags dev ./internal/buildinfo ./internal/logwindow ./internal/pluginview ./internal/settingswindow ./internal/treelist ./internal/uistyle ./internal/workbench
endif

vet:
	$(SCRIPTS)/desktop-go.sh vet ./...
	$(SCRIPTS)/desktop-go.sh vet -tags dev ./...

fmt:
	gofmt -w .

fmt-check:
	@unformatted="$$(gofmt -l .)"; if [ -n "$$unformatted" ]; then echo "gofmt would change:"; echo "$$unformatted"; exit 1; fi

check:
	$(SCRIPTS)/check.sh

version:
	@printf '%s\n' "$(VERSION)"

package:
	$(SCRIPTS)/package-desktop.sh $(PACKAGE_FLAGS)

release:
	@case "$$(go env GOOS)" in \
		darwin) $(MAKE) package ARCH=arm64 && $(MAKE) package ARCH=amd64 ;; \
		windows) $(MAKE) package ARCH=amd64 ;; \
		linux) $(MAKE) package ARCH=$(ARCH) ;; \
		*) echo "unsupported host OS: $$(go env GOOS)" >&2; exit 2 ;; \
	esac

clean:
	rm -rf ../.artifacts/desktop/bin ../dist/desktop
