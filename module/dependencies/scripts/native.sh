#!/bin/bash
set -euo pipefail
host=${LITHE_HOST_DIR:?Set LITHE_HOST_DIR to the Lithe-IDEA checkout}
[[ $(uname -sm) == 'Darwin arm64' && $(go env GOOS)-$(go env GOARCH) == darwin-arm64 ]] || { echo 'Expected native darwin-arm64' >&2; exit 1; }
mkdir -p dist
work=$(mktemp -d "$PWD/dist/.native.XXXXXX")
trap 'rm -rf "$work"' EXIT
# Read the ABI and module graph from the same commit, never edit the checkout.
git -C "$host" archive HEAD desktop/go.mod desktop/go.sum desktop/internal/nativeplugin | tar -x -C "$work"
cd "$work/desktop"
cp go.mod go.sum ..
cp internal/nativeplugin/{bridge.go,nativeplugin.go,loader.go,loader_unix.go,loader_darwin.go,lithe_native.h} ..
cd - >/dev/null
export CGO_ENABLED=1
zig=${ZIG:-zig}
if [[ $1 == check ]]; then
    "$zig" fmt --check frontend/*.zig
    export PANEL_PACKAGE=$(cd "$2" && pwd -P)
    cp tests/native/*_test.go "$work/"
    (cd "$work" && go test -mod=readonly -tags=vivahead,dev -count=1 -timeout=45s -v .)
    exit
fi
viva=$(cd "$work" && go list -mod=readonly -find -f '{{.Dir}}' github.com/vivaui/viva/capi)
target=aarch64-macos.13.0
printf '#include "viva.h"\n#include "lithe_native.h"\n' > "$work/bindings.h"
"$zig" translate-c "$work/bindings.h" -I "$viva" -I "$work" -target "$target" -lc > "$work/c.zig"
"$zig" build-obj -fPIC -target "$target" -mcpu=baseline -lc -O ReleaseSafe -fcompiler-rt \
    -femit-bin="$work/panel.o" --dep c -Mroot=frontend/panel.zig -Mc="$work/c.zig"
lib=$work/dependencies.dylib
xcrun clang -dynamiclib -arch arm64 -mmacosx-version-min=13.0 -Wl,-adhoc_codesign \
    -Wl,-install_name,@rpath/dependencies.dylib "$work/panel.o" -o "$lib"
codesign --verify --strict "$lib"
[[ $(lipo -archs "$lib") == arm64 ]]
mv "$lib" dist/
