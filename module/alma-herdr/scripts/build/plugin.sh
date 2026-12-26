#!/usr/bin/env bash
# Tests the module, or builds its package in dist/package and
# dist/<id>-<version>-<platform>-<arch>.zip. A check does both.
set -euo pipefail

cd "$(dirname "$0")/../.."
mode=${1:-package}
case "$mode" in
    package|test|check) ;;
    *) echo "usage: plugin.sh [package|test|check]" >&2; exit 2 ;;
esac
python=${PYTHON:-python3}
case "$(uname -s)" in MINGW*|MSYS*) python=${PYTHON:-python} ;; esac

export GOWORK=off GOTOOLCHAIN=local
os=$(go env GOHOSTOS | tr -d '\r')
arch=$(go env GOHOSTARCH | tr -d '\r')
if [[ $(go env GOOS | tr -d '\r') != "$os" || $(go env GOARCH | tr -d '\r') != "$arch" ]]; then
    echo "Expected native Go target $os-$arch; unset cross-build GOOS/GOARCH." >&2
    exit 2
fi
# macOS draws through cgo. A program without it runs with any C library on Linux.
platform=$os
backend=bin/alma-herdr
race=()
export CGO_ENABLED=0
case "$os" in
    darwin)
        platform=macos; race=(-race)
        # Not MACOSX_DEPLOYMENT_TARGET: Go would reuse objects built without it.
        export CGO_ENABLED=1 CGO_CFLAGS="-O2 -g -mmacosx-version-min=13.0" CGO_LDFLAGS="-mmacosx-version-min=13.0" ;;
    linux)   ;;
    windows) backend+=.exe ;;
    *) echo "Unsupported OS: $os" >&2; exit 2 ;;
esac

if [[ $mode == check ]]; then
    go vet ./...
fi
if [[ $mode != package ]]; then
    go test ${race[@]+"${race[@]}"} -count=1 -timeout=5m ./...
fi
if [[ $mode == test ]]; then
    exit 0
fi

mkdir -p .artifacts dist
work=$(mktemp -d .artifacts/build.XXXXXXXX)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/package/bin"
go build -mod=readonly -trimpath -buildvcs=false -ldflags="-s -w" -o "$work/package/$backend" ./cmd/lithe-alma-herdr
archive=$("$python" scripts/build/package.py "$work/package" "$backend" "$work" "$platform-$arch" | tr -d '\r')
if [[ -e dist/package ]]; then mv dist/package "$work/previous"; fi
mv "$work/package" dist/package
mv -f "$work/$archive" "dist/$archive"
echo "Built dist/$archive (without the publisher's signature)"
