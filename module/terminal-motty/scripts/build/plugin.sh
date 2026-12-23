#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
mode=${1:-package}
case "$mode" in
    package|frontend|test|test-package|check) ;;
    *) echo 'usage: plugin.sh [package|frontend|test|test-package|check]' >&2; exit 2 ;;
esac
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=1
os=$(go env GOHOSTOS | tr -d '\r')
arch=$(go env GOHOSTARCH | tr -d '\r')
target=$os-$arch
if [[ $(go env GOOS | tr -d '\r')-$(go env GOARCH | tr -d '\r') != "$target" || ${TARGET:-$target} != "$target" ]]; then
    echo "Expected native Go target $target. Unset cross-build GOOS/GOARCH and check TARGET." >&2
    exit 2
fi
case "$arch" in
    amd64) cpu=x86_64 ;;
    arm64) cpu=aarch64 ;;
    *) echo "Unsupported architecture: $arch" >&2; exit 2 ;;
esac
python=${PYTHON:-python3}
probe=probe
libs=()
case "$os" in
    darwin) filename=terminal.dylib; export CC=${CC:-clang} ;;
    linux) filename=terminal.so; export CC=${CC:-cc}; libs=(-ldl) ;;
    windows)
        python=${PYTHON:-python}
        filename=terminal.dll
        probe=probe.exe
        # Use the runner's existing Zig installation as a native MinGW driver,
        # including on Windows arm64 where gcc on PATH may target x86_64.
        export CC=${CC:-"zig cc -target $cpu-windows-gnu"}
        ;;
    *) echo "Unsupported system: $os" >&2; exit 2 ;;
esac
if [[ $mode == test-package || $mode == check || $mode == test ]]; then
    "$python" -B tests/test_package.py -v
    if [[ $mode == test-package ]]; then exit 0; fi
fi
if [[ $mode == check ]]; then
    files=$(gofmt -l ./*.go internal/term tests/exports_test.go.in)
    if [[ -n $files ]]; then printf 'Run gofmt on:\n%s\n' "$files" >&2; exit 1; fi
fi
mkdir -p .artifacts
work=$(mktemp -d .artifacts/build.XXXXXXXX)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT TERM HUP
"$python" -B scripts/build/inputs.py "$work" "$mode"
# Absolute paths for cgo's separate C working directories. Each staging
# directory is unique, so Go cannot reuse objects across ABI inputs.
include=$PWD/$work
if [[ $os == windows ]]; then include=$(cygpath -m "$include"); fi
export CGO_CPPFLAGS="\"-I$include\""
tags=mottyplugin,vivatext
if [[ $mode == check || $mode == test ]]; then
    go test -mod=readonly -tags "$tags" -count=1 -timeout=180s ./...
fi
mkdir -p "$work/package/lib"
lib="$work/package/lib/$filename"
go build -mod=readonly -tags "$tags" -trimpath -buildvcs=false -buildmode=c-shared \
    -ldflags='-s -w' -o "$work/$filename" .
mv "$work/$filename" "$lib"
chmod 755 "$lib"
if [[ $os == darwin ]]; then
    codesign --force --sign - --timestamp=none "$lib"
    codesign --verify --strict "$lib"
fi
# Compile a C host, not a second Go test process linked to the plugin.
read -r -a compiler <<< "$CC"
"${compiler[@]}" -std=c11 -I"$work" tests/probe.c -o "$work/$probe" ${libs[@]+"${libs[@]}"}
"$python" -c 'import subprocess,sys; subprocess.run(sys.argv[1:],check=True,timeout=45)' "$work/$probe" "$lib"
if [[ $mode == frontend ]]; then mv -f "$lib" ".artifacts/$filename"; exit 0; fi
archive=$("$python" -B scripts/build/package.py "$work" "$os" "$arch" | tr -d '\r')
if [[ $mode == check || $mode == test ]]; then
    (cd "$work/loader" && unset CGO_CPPFLAGS && go test -mod=readonly -tags vivahead,dev,capi_cgo -count=1 -timeout=45s -v .)
    if [[ $mode == test ]]; then exit 0; fi
fi
mkdir -p dist
if [[ -e dist/package ]]; then mv dist/package "$work/previous"; fi
mv "$work/package" dist/package
mv -f "$work/$archive" "dist/$archive"
printf 'Pre-sign package: dist/package, dist/%s\n' "$archive"
