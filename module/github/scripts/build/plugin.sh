#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
source inputs.lock
mode=${1:-package}
case "$mode" in package|frontend|test|check|smoke) ;; *) exit 2;; esac
[[ $(uname -sm) == 'Darwin arm64' ]] || { echo 'Requires macOS arm64' >&2; exit 1; }
host=$(cd "${LITHE_HOST_DIR:-../..}" && pwd -P)
core_checkout() {
    local dir
    for dir in "${LITHE_CORE_RUST_DIR:-}" "$host/../Lithe-core-rust" "$host/.artifacts/desktop/lithe-core-rust/source"; do
        if [[ -n $dir && -d $dir ]] && git -C "$dir" cat-file -e "$core_rev^{commit}" 2>/dev/null; then
            printf '%s\n' "$dir"
            return
        fi
        [[ -z ${LITHE_CORE_RUST_DIR:-} ]] || break
    done
    echo "Set LITHE_CORE_RUST_DIR to a Core checkout containing $core_rev" >&2
    return 1
}
zig=${ZIG:-$(command -v zig || true)}
[[ -n $zig && -x $zig ]] || { echo "Install Zig $zig_min or later, or set ZIG to its executable." >&2; exit 1; }
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=1
export ZIG_LOCAL_CACHE_DIR="$PWD/.zig-cache/local" ZIG_GLOBAL_CACHE_DIR="$PWD/.zig-cache/global"
mkdir -p .artifacts
work=$(mktemp -d "$PWD/.artifacts/build.XXXXXXXX")
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT TERM HUP
sha() { shasum -a 256 "$1" | cut -d' ' -f1; }
verify() { [[ $(sha "$1") == "$2" ]] || { echo "Input mismatch: $1" >&2; exit 1; }; }
zig_version=$("$zig" version)
# Compare MAJOR.MINOR.PATCH only; a pre-release suffix such as -dev.N counts as its base version.
newer_or_equal() { [[ $(printf '%s\n%s\n' "$2" "${1%%[-+]*}" | sort -t. -k1,1n -k2,2n -k3,3n | head -1) == "$2" ]]; }
newer_or_equal "$zig_version" "$zig_min" || { echo "Zig $zig_version is older than $zig_min." >&2; exit 1; }
git -C "$host" archive "$host_rev:desktop/internal/nativeplugin" lithe_native.h nativeplugin.go bridge.go loader.go loader_unix.go | tar xf - -C "$work"
verify "$work/lithe_native.h" "$native_sha"
viva=$(cd tests && go list -mod=readonly -f '{{.Dir}}' github.com/vivaui/viva/capi)
verify "$viva/viva.h" "$viva_sha"
cache=${LITHE_CORE_BUILD:-$host/.artifacts/desktop/lithe-core/aarch64-apple-darwin/debug}
archive=dev.lithe.github-0.1.0-macos-arm64.zip
if [[ $mode == test || $mode == check || $mode == smoke ]]; then
    if ! grep -Fxq "core-revision=$core_rev" "$cache/identity.txt" || ! grep -Fxq 'core-worktree=clean' "$cache/identity.txt"; then
        echo "Expected a clean Core build at $core_rev. Run desktop-go.sh build with LITHE_CORE_PIN=1 or set LITHE_CORE_BUILD." >&2
        exit 1
    fi
fi
if [[ $mode == test || $mode == check ]]; then
    core=$(core_checkout)
fi
if [[ $mode == smoke ]]; then
    python3 tests/archive.py dist/package "dist/$archive"
    unzip -q "dist/$archive" -d "$work/package"
    mkdir "$work/window" "$work/fixture"
    cp tests/{go.mod,go.sum} "$work/"
    cp tests/window/main.go "$work/window/"
    install -m 755 tests/window/gh.sh "$work/fixture/gh"
    export CGO_CFLAGS="\"-I$cache/include\""
    export CGO_LDFLAGS="\"-L$cache/lib\" -llithe_core $(cat "$cache/native-static-libs.txt")"
    (cd "$work" && go build -mod=readonly -p 3 -tags capi_cgo,dev -o smoke ./window)
    python3 -c 'import subprocess,sys; subprocess.run(sys.argv[1:],timeout=30,check=True)' \
        "$work/smoke" "$work/package" "$work/fixture"
    python3 tests/archive.py "$work/package" "dist/$archive"
    exit 0
fi
target=(-target aarch64-macos.13.0 -mcpu=baseline -lc -fcompiler-rt -O ReleaseSafe)
flags=(-I "$viva" -I "$work")
pkg="$work/package"
mkdir -p "$pkg/lib"
lib="$pkg/lib/github.dylib"
# Zig translates the C headers ahead of time; the frontend imports them as module "c".
printf '#include "viva.h"\n#include "lithe_native.h"\n' > "$work/bindings.h"
"$zig" translate-c "$work/bindings.h" "${flags[@]}" -target aarch64-macos.13.0 -lc > "$work/c.zig"
"$zig" build-obj -fPIC "${target[@]}" -femit-bin="$work/panel.o" --dep c -Mroot=frontend/panel.zig -Mc="$work/c.zig"
xcrun clang -dynamiclib -mmacosx-version-min=13.0 -Wl,-install_name,@rpath/github.dylib "$work/panel.o" -o "$lib"
# Hash the final linked bytes, including the linker-generated arm64 ad hoc seal.
python3 -c 'import sys; print(open("plugin.json.in").read().replace("@SHA256@",sys.argv[1]),end="")' "$(sha "$lib")" > "$pkg/plugin.json"
if [[ $mode == frontend ]]; then
    mv -f "$lib" .artifacts/github.dylib
    exit 0
fi
if [[ $mode != test ]]; then
    mkdir "$pkg/bin"
    "$zig" build-obj backend/main.zig "${target[@]}" -femit-bin="$work/backend.o"
    xcrun clang -mmacosx-version-min=13.0 "$work/backend.o" -o "$pkg/bin/github-backend"
    codesign --verify --strict "$pkg/bin/github-backend"
    [[ $(lipo -archs "$pkg/bin/github-backend") == arm64 ]]
fi
if [[ $mode != package ]]; then
    "$zig" fmt --check frontend/*.zig
    codesign --verify --strict "$lib"
    [[ $(lipo -archs "$lib") == arm64 ]]
    git -C "$core" show "$core_rev:shared/plugins/contract/v1/plugin-manifest.schema.json" > "$work/schema.json"
    python3 -c 'import json,jsonschema,sys; jsonschema.validate(*[json.load(open(p)) for p in sys.argv[1:]])' "$pkg/plugin.json" "$work/schema.json"
    xcrun clang -I"$cache/include" tests/validate.c "$cache/lib/liblithe_core.a" $(cat "$cache/native-static-libs.txt") -o "$work/validate"
    python3 tests/validate.py "$work/validate" "$pkg/plugin.json"
    cp tests/{go.mod,go.sum,*_test.go} "$work/"
    export GITHUB_PANEL_PACKAGE="$pkg" GITHUB_PANEL_SHOTS="$PWD/.artifacts/screenshots"
    before=$(find "$pkg" -type f -exec shasum -a 256 {} + | sort)
    (cd "$work" && go mod verify && go test -mod=readonly -race -p 3 -tags vivahead,dev,capi_cgo -count=1 -timeout=60s -v .)
    if [[ $mode == check ]]; then
        "$zig" fmt --check backend/*.zig
        python3 backend/test_async.py "$pkg/bin/github-backend" -v
    fi
    [[ $before == "$(find "$pkg" -type f -exec shasum -a 256 {} + | sort)" ]]
fi
if [[ $mode != test ]]; then
    (cd "$pkg" && zip -qX "$work/$archive" plugin.json lib/github.dylib bin/github-backend)
    python3 tests/archive.py "$pkg" "$work/$archive"
    mkdir -p dist
    if [[ -e dist/package ]]; then mv dist/package "$work/previous"; fi
    mv "$pkg" dist/package
    mv -f "$work/$archive" "dist/$archive"
    echo 'Pre-sign assembly (publisher signature not included):'
    shasum -a 256 "dist/$archive"
fi
