#!/usr/bin/env bash
set -euo pipefail

mode=${1:?Usage: native.sh <build|probe|check> [package-dir]}
pkg_arg=${2:-}
host=$(cd "${LITHE_HOST_DIR:-../..}" && pwd -P)

export GOWORK=off GOTOOLCHAIN=local
os=$(go env GOHOSTOS | tr -d '\r')
arch=$(go env GOHOSTARCH | tr -d '\r')
if [[ $(go env GOOS | tr -d '\r') != "$os" || $(go env GOARCH | tr -d '\r') != "$arch" ]]; then
    echo "Expected native Go target $os-$arch; unset cross-build GOOS/GOARCH." >&2
    exit 2
fi

case "$arch" in
    arm64) cpu=aarch64; apple_arch=arm64 ;;
    amd64) cpu=x86_64; apple_arch=x86_64 ;;
    *) echo "Unsupported architecture: $arch" >&2; exit 2 ;;
esac

tags=vivahead,dev
export CGO_ENABLED=0
case "$os" in
    darwin)
        triple=$cpu-macos.13.0
        lib_name=dependencies.dylib
        export CGO_ENABLED=1
        ;;
    linux)
        triple=$cpu-linux-gnu
        lib_name=dependencies.so
        ;;
    windows)
        triple=$cpu-windows-gnu
        lib_name=dependencies.dll
        ;;
    *) echo "Unsupported OS: $os" >&2; exit 2 ;;
esac

zig=${ZIG:-$(command -v zig || true)}
[[ -n $zig && -x $zig ]] || { echo "Install Zig or set ZIG to its executable." >&2; exit 1; }

root=$PWD
if [[ $os == windows ]]; then root=$(cygpath -m "$PWD"); fi
export ZIG_LOCAL_CACHE_DIR="$root/.zig-cache/local" ZIG_GLOBAL_CACHE_DIR="$root/.zig-cache/global"

mkdir -p .artifacts dist
work=$(mktemp -d .artifacts/native.XXXXXXXX)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT TERM HUP

# Read the ABI and module graph directly from blobs so core.autocrlf=true on
# Windows never rewrites headers or Go sources.
for file in go.mod go.sum; do
    git -C "$host" cat-file blob "HEAD:desktop/$file" > "$work/$file"
done
# The whole loader, so a file added to it is never missing here. The terminal has its
# own module, and the desktop's tests need the desktop. surfaces.c is the one file that
# may know both the terminal and process.*, so this also proves that process.* does not.
loader=$(git -C "$host" ls-tree --name-only HEAD:desktop/internal/nativeplugin)
for file in $loader; do
    case "$file" in
        terminal*|surfaces.c|*_test.go) ;;
        *.go|*.c|*.h) git -C "$host" cat-file blob "HEAD:desktop/internal/nativeplugin/$file" > "$work/$file" ;;
    esac
done

native_pkg_path() {
    local p
    p=$(cd "$1" && pwd -P)
    if [[ $os == windows ]]; then
        cygpath -m "$p"
    else
        printf '%s\n' "$p"
    fi
}

if [[ $mode == probe ]]; then
    export PANEL_PACKAGE
    PANEL_PACKAGE=$(native_pkg_path "${pkg_arg:?Pass package directory}")
    cp tests/native/exports_test.go "$work/"
    if [[ $os == darwin ]]; then tags+=,capi_cgo; fi
    (cd "$work" && go test -mod=readonly -tags="$tags" -count=1 -timeout=30s -v .)
    exit 0
fi

if [[ $mode == check ]]; then
    "$zig" fmt --check frontend/*.zig
    export PANEL_PACKAGE
    PANEL_PACKAGE=$(native_pkg_path "${pkg_arg:?Pass package directory}")
    if [[ $os == darwin ]]; then
        cp tests/native/*_test.go "$work/"
        (cd "$work" && go test -mod=readonly -tags="$tags" -count=1 -timeout=45s -v .)
    else
        cp tests/native/exports_test.go "$work/"
        (cd "$work" && go test -mod=readonly -tags="$tags" -count=1 -timeout=30s -v .)
    fi
    exit 0
fi

if [[ $mode != build ]]; then
    echo "Unknown mode: $mode" >&2
    exit 2
fi

viva=$(cd "$work" && go list -mod=readonly -find -f '{{.Dir}}' github.com/vivaui/viva/capi | tr -d '\r')
# The desktop module graph comes from HEAD, not an uncommitted checkout.
python=${PYTHON:-python3}
if [[ $os == windows ]]; then python=${PYTHON:-python}; fi
"$python" -c 'import hashlib,sys; sys.exit(0 if hashlib.sha256(open(sys.argv[1],"rb").read()).hexdigest() == sys.argv[2] else "Unexpected Viva header: require ABI build 2")' \
    "$viva/viva.h" 2d2aecb2bae0d71a8657feda4a51298832290fc41cacc7e893e793ed0fddfd13
printf '#include "viva.h"\n#include "lithe_native.h"\n' > "$work/bindings.h"
"$zig" translate-c "$work/bindings.h" -I "$viva" -I "$work" -target "$triple" -lc > "$work/c.zig"

lib="$work/$lib_name"
if [[ $os == darwin ]]; then
    "$zig" build-obj -fPIC -target "$triple" -mcpu=baseline -lc -O ReleaseSafe -fcompiler-rt \
        -femit-bin="$work/panel.o" --dep c -Mroot=frontend/panel.zig -Mc="$work/c.zig"
    xcrun clang -dynamiclib -arch "$apple_arch" -mmacosx-version-min=13.0 -Wl,-adhoc_codesign \
        -Wl,-install_name,@rpath/dependencies.dylib "$work/panel.o" -o "$lib"
    codesign --verify --strict "$lib"
    [[ $(lipo -archs "$lib") == "$apple_arch" ]]
else
    # Keep Zig's Windows PDB and import library out of dist/.
    "$zig" build-lib -dynamic -target "$triple" -mcpu=baseline -lc -O ReleaseSafe \
        -femit-bin="$lib" --dep c -Mroot=frontend/panel.zig -Mc="$work/c.zig"
fi
mv -f "$lib" "dist/$lib_name"
