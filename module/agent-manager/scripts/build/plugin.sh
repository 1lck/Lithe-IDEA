#!/usr/bin/env bash
# Tests the module, or builds its package in dist/package and dist/<id>-<version>-<target>.zip.
set -euo pipefail

cd "$(dirname "$0")/../.."
mode=${1:-package}
# Only the dev tag turns on Viva's attribute checks, which the window tests rely on.
case "$mode" in
    test)
        scripts/library.sh test
        exec scripts/go.sh test -tags dev -count=1 ./...
        ;;
    check)
        scripts/library.sh fmt
        scripts/library.sh clippy
        scripts/go.sh vet -tags dev ./...
        scripts/library.sh test
        scripts/go.sh test -tags dev -count=1 ./...
        ;;
    package) ;;
    *) echo "usage: plugin.sh [package|test|check]" >&2; exit 2 ;;
esac

os=$(go env GOHOSTOS | tr -d '\r')
arch=$(go env GOHOSTARCH | tr -d '\r')
target=$os-$arch
if [[ $(go env GOOS | tr -d '\r')-$(go env GOARCH | tr -d '\r') != "$target" || ${TARGET:-$target} != "$target" ]]; then
    echo "Expected native Go target $target. Unset cross-build GOOS/GOARCH and check TARGET." >&2
    exit 2
fi
python=${PYTHON:-python3}
platform=$os
backend=bin/agent-manager
case "$target" in
    darwin-arm64|darwin-amd64) platform=macos ;;
    linux-arm64|linux-amd64) ;;
    windows-amd64) backend+=.exe; python=${PYTHON:-python} ;;
    *) echo "Unsupported module target: $target" >&2; exit 2 ;;
esac
mkdir -p .artifacts dist
work=$(mktemp -d .artifacts/build.XXXXXXXX)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/package/bin"
build=(bash scripts/go.sh build -trimpath -buildvcs=false -ldflags="-s -w" -o "$work/package/$backend" .)
# The backend links Rust and cgo code, so it needs at least the glibc it was built with. What CI
# ships is built like the Linux client; a local build only has to run on this computer.
if [[ $os == linux && -n ${CI:-} ]]; then
    build=(../../scripts/ci/common/linux-glibc228-env.sh exec "${build[@]}")
fi
LITHE_AGENT_MANAGER_PROFILE=release "${build[@]}"
if [[ ! -s "$work/package/$backend" ]]; then
    echo "Missing module backend for $target" >&2
    exit 1
fi
if [[ $os == darwin ]]; then
    codesign --force --sign - --timestamp=none "$work/package/$backend"
    codesign --verify --strict "$work/package/$backend"
fi
"$python" scripts/build/package.py manifest "$work/package" "$backend"
version=$("$python" -c 'import json,sys; m = json.load(open(sys.argv[1])); print(m["id"] + "-" + m["version"])' "$work/package/plugin.json" | tr -d '\r')
archive="$version-$platform-$arch.zip"
"$python" scripts/build/package.py zip "$work/package" "$backend" "$work/$archive"
if [[ -e dist/package ]]; then mv dist/package "$work/previous"; fi
mv "$work/package" dist/package
mv -f "$work/$archive" "dist/$archive"
if command -v sha256sum >/dev/null; then sha256sum "dist/$archive"; else shasum -a 256 "dist/$archive"; fi
