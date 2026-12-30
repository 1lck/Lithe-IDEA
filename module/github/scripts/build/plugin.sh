#!/bin/bash
set -euo pipefail
cd "$(dirname "$0")/../.."
source inputs.lock
mode=${1:-package}
case "$mode" in package|frontend|test|check|smoke|test-package) ;; *) exit 2;; esac
python=${PYTHON:-python3}
case "$(uname -s)" in MINGW*|MSYS*) python=${PYTHON:-python} ;; esac
if [[ $mode == test-package ]]; then
    exec "$python" -B tests/test_package.py -v
fi

# Use the native Go toolchain (also runs the loader probe), not Git Bash's
# emulated uname or a cross-compiling GOOS/GOARCH inherited from the caller.
export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0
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
platform=$os
backend=bin/github-backend
tags=vivahead,dev
case "$os" in
    darwin)
        platform=macos; triple=$cpu-macos.13.0; library=lib/github.dylib
        export CGO_ENABLED=1
        tags+=,capi_cgo ;;
    linux) triple=$cpu-linux-gnu; library=lib/github.so ;;
    windows) triple=$cpu-windows-gnu; library=lib/github.dll; backend+=.exe ;;
    *) echo "Unsupported OS: $os" >&2; exit 2 ;;
esac
if [[ $mode == check ]]; then
    if [[ $os != darwin ]]; then
        export PYTHON="$python"
        exec bash scripts/build/ci.sh
    fi
    "$python" -B tests/test_package.py -v
fi
# "make run test" reports a module's tests as skipped, not failed, when they exit with 77: this computer
# lacks something they need. The last line printed is the reason it shows.
unavailable=1
if [[ $mode == test ]]; then unavailable=77; fi
if [[ $os != darwin && $mode != frontend && $mode != package ]]; then
    echo "needs the macOS Core and UI test harness; use make package for native builds" >&2
    exit "$unavailable"
fi
archive=dev.lithe.github-0.1.2-$platform-$arch.zip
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
    echo "needs a Core checkout containing $core_rev in LITHE_CORE_RUST_DIR" >&2
    return 1
}
zig=${ZIG:-$(command -v zig || true)}
[[ -n $zig && -x $zig ]] || { echo "Install Zig $zig_min or later, or set ZIG to its executable." >&2; exit 1; }
# MSYS does not reliably rewrite embedded -Mc= paths or exported variables.
root=$PWD
if [[ $os == windows ]]; then root=$(cygpath -m "$PWD"); fi
export ZIG_LOCAL_CACHE_DIR="$root/.zig-cache/local" ZIG_GLOBAL_CACHE_DIR="$root/.zig-cache/global"
mkdir -p .artifacts
work=$(mktemp -d .artifacts/build.XXXXXXXX)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT TERM HUP
sha() { "$python" -c 'import hashlib,sys; print(hashlib.sha256(open(sys.argv[1],"rb").read()).hexdigest())' "$1" | tr -d '\r'; }
verify() { [[ $(sha "$1") == "$2" ]] || { echo "Input mismatch: $1" >&2; exit 1; }; }
zig_version=$("$zig" version | tr -d '\r')
# Compare MAJOR.MINOR.PATCH only; a pre-release suffix such as -dev.N counts as its base version.
newer_or_equal() { [[ $(printf '%s\n%s\n' "$2" "${1%%[-+]*}" | sort -t. -k1,1n -k2,2n -k3,3n | head -1) == "$2" ]]; }
newer_or_equal "$zig_version" "$zig_min" || { echo "Zig $zig_version is older than $zig_min." >&2; exit 1; }
# Read blobs directly: git archive with core.autocrlf=true rewrites the ABI header.
# The isolated loader shares its C transport with terminal surfaces. The only
# part that needs Desktop's internal Core package is terminal resolution.
loader=$(git -C "$host" ls-tree --name-only "$host_rev:desktop/internal/nativeplugin")
for input in $loader; do
    case "$input" in
        terminal_resolution.go|*_test.go) ;;
        *.go|*.h|*.c) git -C "$host" cat-file blob "$host_rev:desktop/internal/nativeplugin/$input" > "$work/$input" ;;
    esac
done
verify "$work/lithe_native.h" "$native_sha"
viva=$(cd tests && go list -mod=readonly -find -f '{{.Dir}}' github.com/vivaui/viva/capi | tr -d '\r')
verify "$viva/viva.h" "$viva_sha"
cp tests/{go.mod,go.sum} "$work/"
cache=${LITHE_CORE_BUILD:-$host/.artifacts/desktop/lithe-core/$cpu-apple-darwin/debug}
if [[ $mode == test || $mode == check || $mode == smoke ]]; then
    if ! grep -Fxqs "core-revision=$core_rev" "$cache/identity.txt" || ! grep -Fxqs 'core-worktree=clean' "$cache/identity.txt"; then
        echo "Build it with LITHE_CORE_REVISION=$core_rev desktop-go.sh --print-core-stage, or set LITHE_CORE_BUILD to one." >&2
        echo "needs a clean Core build at ${core_rev:0:8}" >&2
        exit "$unavailable"
    fi
fi
if [[ $mode == test || $mode == check ]]; then
    core=$(core_checkout) || exit "$unavailable"
fi
if [[ $mode == smoke ]]; then
    "$python" tests/archive.py dist/package "dist/$archive" "$platform" "$arch"
    unzip -q "dist/$archive" -d "$work/package"
    mkdir "$work/window" "$work/fixture"
    # Keep origin detection inside a fresh repository, never the developer checkout.
    git init -q --template= "$work/fixture"
    cp tests/window/main.go "$work/window/"
    export CGO_CFLAGS="\"-I$cache/include\""
    native_libs=$(cat "$cache/native-static-libs.txt")
    export CGO_LDFLAGS="\"-L$cache/lib\" -llithe_core $native_libs"
    (cd "$work" && go build -mod=readonly -p 3 -tags capi_cgo,dev -o smoke ./window)
    for isolated in 0 1; do
        GITHUB_PANEL_ISOLATED=$isolated "$python" -c 'import subprocess,sys; subprocess.run(sys.argv[1:],timeout=30,check=True)' \
            "$work/smoke" "$root/$work/package" "$root/$work/fixture"
    done
    "$python" tests/archive.py "$work/package" "dist/$archive" "$platform" "$arch"
    exit 0
fi

target=(-target "$triple" -mcpu=baseline -lc -O ReleaseSafe)
pkg="$work/package"
mkdir -p "$pkg/lib" "$pkg/icons"
cp icons/github.svg "$pkg/icons/github.svg"
lib="$pkg/$library"
# Translate the pinned headers for the same target as the Zig C ABI exports.
printf '#include "viva.h"\n#include "lithe_native.h"\n' > "$work/bindings.h"
"$zig" translate-c "$work/bindings.h" -I "$viva" -I "$work" -target "$triple" -lc > "$work/c.zig"
"$python" scripts/build/status_colors.py "$work/colors.zig"
modules=(--dep c --dep colors -Mroot=frontend/panel.zig --dep c -Mcolors="$work/colors.zig" -Mc="$work/c.zig")
if [[ $os == darwin ]]; then
    target+=(-fcompiler-rt)
    linker=(-arch "$apple_arch" -mmacosx-version-min=13.0 '-Wl,-adhoc_codesign')
    "$zig" build-obj -fPIC "${target[@]}" -femit-bin="$work/panel.o" "${modules[@]}"
    xcrun clang -dynamiclib "${linker[@]}" -Wl,-install_name,@rpath/github.dylib "$work/panel.o" -o "$lib"
    codesign --verify --strict "$lib"
    [[ $(lipo -archs "$lib") == "$apple_arch" ]]
else
    # Keep Zig's Windows PDB and import library out of the installed tree.
    "$zig" build-lib -dynamic "${target[@]}" -femit-bin="$work/${library##*/}" "${modules[@]}"
    mv "$work/${library##*/}" "$lib"
fi
# The digest includes the final macOS ad hoc seal, not a publisher signature.
"$python" scripts/build/package.py manifest "$pkg" "$library" "$backend"
export GITHUB_PANEL_PACKAGE="$root/$pkg"
cp tests/exports_test.go "$work/"
if [[ $mode == frontend || $mode == package ]]; then
    (cd "$work" && go test -mod=readonly -p 3 -tags "$tags" -count=1 -timeout=25s -v .)
fi
if [[ $mode == frontend ]]; then
    mv -f "$lib" ".artifacts/${library##*/}"
    exit 0
fi
# UI tests exercise the packaged backend as well as the native library.
if [[ $mode == test || $mode == check || $mode == package ]]; then
    mkdir "$pkg/bin"
    if [[ $os == darwin ]]; then
        "$zig" build-obj backend/main.zig "${target[@]}" -femit-bin="$work/backend.o"
        xcrun clang "${linker[@]}" "$work/backend.o" -o "$pkg/$backend"
        codesign --verify --strict "$pkg/$backend"
        [[ $(lipo -archs "$pkg/$backend") == "$apple_arch" ]]
    else
        "$zig" build-exe backend/main.zig "${target[@]}" -femit-bin="$work/${backend##*/}"
        mv "$work/${backend##*/}" "$pkg/$backend"
    fi
fi
if [[ $mode != package ]]; then
    "$zig" fmt --check frontend/*.zig
    "$zig" test frontend/markdown.zig
    git -C "$core" show "$core_rev:shared/plugins/contract/v1/plugin-manifest.schema.json" > "$work/schema.json"
    "$python" -c 'import json,jsonschema,sys; jsonschema.validate(*[json.load(open(p)) for p in sys.argv[1:]])' "$pkg/plugin.json" "$work/schema.json"
    native_libs=$(cat "$cache/native-static-libs.txt")
    read -r -a libs <<< "$native_libs"
    xcrun clang -I"$cache/include" tests/validate.c "$cache/lib/liblithe_core.a" "${libs[@]}" -o "$work/validate"
    "$python" tests/validate.py "$work/validate" "$pkg/plugin.json"
    cp tests/*_test.go "$work/"
    export GITHUB_PANEL_SHOTS="$PWD/.artifacts/screenshots"
    before=$(find "$pkg" -type f -exec shasum -a 256 {} + | sort)
    # Keep the two screenshot-heavy groups and remaining race tests bounded.
    (
        cd "$work"
        go mod verify
        race=(go test -mod=readonly -race -p 3 -tags "$tags" -count=1 -timeout=60s -v)
        panels='TestAccountAndPalette|TestPanelCancelRetry|TestMixedReviewRows'
        reviews='TestReviewResize|TestReviewLayout'
        "${race[@]}" -run "^($panels)$" .
        "${race[@]}" -run "^($reviews)$" .
        "${race[@]}" -skip "^($panels|$reviews)$" .
        GITHUB_PANEL_ISOLATED=1 "${race[@]}" -run '^Test(AccountChangeDropsDraft|RevocationWakesOtherSurface|PreferenceSyncKeepsCreateTarget|HiddenSurfaceSkipsRefresh|HiddenViewRechecksIdentity)$' .
    )
    if [[ $mode == check ]]; then
        "$zig" fmt --check backend/*.zig
        "$zig" test backend/device.zig -lc
        "$python" backend/test_async.py "$pkg/$backend" -v
    fi
    [[ $before == "$(find "$pkg" -type f -exec shasum -a 256 {} + | sort)" ]]
fi
if [[ $mode != test ]]; then
    "$python" scripts/build/package.py zip "$pkg" "$library" "$backend" "$work/$archive"
    "$python" tests/archive.py "$pkg" "$work/$archive" "$platform" "$arch"
    mkdir -p dist
    if [[ -e dist/package ]]; then mv dist/package "$work/previous"; fi
    mv "$pkg" dist/package
    mv -f "$work/$archive" "dist/$archive"
    echo 'Pre-sign assembly (publisher signature not included):'
    archive_sha=$(sha "dist/$archive")
    printf '%s  dist/%s\n' "$archive_sha" "$archive"
fi
