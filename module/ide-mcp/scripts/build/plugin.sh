#!/usr/bin/env bash
# The settings view and stdio client share a pure Go executable.
set -euo pipefail
cd "$(dirname "$0")/../.."
export GOWORK=off
mode=${1:-package}
source ../../scripts/ci/common/module-target.sh
case "$mode" in
    check) go vet ./...; exec go test -count=1 -timeout=60s ./... ;;
    test) exec go test -count=1 -timeout=60s ./... ;;
    package) ;;
    *) echo "usage: plugin.sh [check|test|package]" >&2; exit 2 ;;
esac
platform=$os
program=ide-mcp
case "$target" in
    darwin-arm64|darwin-amd64) platform=macos ;;
    linux-amd64|linux-arm64) ;;
    windows-amd64) program+=.exe ;;
    *) echo "unsupported target $target" >&2; exit 2 ;;
esac
mkdir -p .artifacts dist
work="$(mktemp -d .artifacts/build.XXXXXXXX)"
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/package/bin"
# Keep tests and manifest generation on the host. This executable has no cgo dependencies.
GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 go build -mod=readonly -buildvcs=false -trimpath -ldflags="-s -w" -o "$work/package/bin/$program" .
if [[ $os == darwin ]]; then
    module_sign_macos "$work/package/bin/$program"
fi
archive=$("$python" scripts/build/package.py "$program" "$platform-$arch" "$work/package" | tr -d '\r')
if [[ -e dist/package ]]; then mv dist/package "$work/previous"; fi
mv "$work/package" dist/package
mv -f "$work/$archive" "dist/$archive"
if command -v sha256sum >/dev/null; then sha256sum "dist/$archive"; else shasum -a 256 "dist/$archive"; fi
