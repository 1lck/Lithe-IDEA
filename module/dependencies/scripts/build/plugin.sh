#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."

mode=${1:-package}
case "$mode" in
    package|frontend|test|check) ;;
    *) echo "usage: plugin.sh [package|frontend|test|check]" >&2; exit 2 ;;
esac

python=${PYTHON:-python3}
case "$(uname -s)" in MINGW*|MSYS*) python=${PYTHON:-python} ;; esac

export GOWORK=off GOTOOLCHAIN=local CGO_ENABLED=0 GOTELEMETRY=off
os=$(go env GOHOSTOS | tr -d '\r')
arch=$(go env GOHOSTARCH | tr -d '\r')
if [[ $(go env GOOS | tr -d '\r') != "$os" || $(go env GOARCH | tr -d '\r') != "$arch" ]]; then
    echo "Expected native Go target $os-$arch; unset cross-build GOOS/GOARCH." >&2
    exit 2
fi
case "$arch" in
    arm64|amd64) ;;
    *) echo "Unsupported architecture: $arch" >&2; exit 2 ;;
esac

platform=$os
backend=bin/dependencies
case "$os" in
    darwin)  platform=macos; lib_name=dependencies.dylib ;;
    linux)   lib_name=dependencies.so ;;
    windows) lib_name=dependencies.dll; backend+=.exe ;;
    *) echo "Unsupported OS: $os" >&2; exit 2 ;;
esac
library="lib/$lib_name"
archive="dev.lithe.dependencies-0.1.1-$platform-$arch.zip"

host=$(cd "${LITHE_HOST_DIR:-../..}" && pwd -P)
export LITHE_HOST_DIR="$host"

SDK_MODULE="github.com/Lithe-IDEA/Lithe-core-rust/shared/plugins/sdk/go"
CORE_REVISION="0d85dd7facb1529089d9dc03774c60c5e4887971"
CORE_REPO="${LITHE_CORE_RUST_REPO:-https://github.com/Lithe-IDEA/Lithe-core-rust.git}"

if [[ $mode == frontend ]]; then
    bash scripts/native.sh build
    exit 0
fi

resolve_core_checkout() {
    local dir
    if [[ -n ${SDK_DIR:-} && -d $SDK_DIR ]]; then
        dir=$(cd "$SDK_DIR" && git rev-parse --show-toplevel 2>/dev/null || true)
        if [[ -n $dir ]] && git -C "$dir" cat-file -e "$CORE_REVISION^{commit}" 2>/dev/null; then
            printf '%s\n' "$dir"
            return 0
        fi
    fi
    for dir in "${LITHE_CORE_RUST_DIR:-}" "$host/../Lithe-core-rust" "$host/.artifacts/desktop/lithe-core-rust/source"; do
        if [[ -n $dir && -d $dir ]] && git -C "$dir" cat-file -e "$CORE_REVISION^{commit}" 2>/dev/null; then
            printf '%s\n' "$dir"
            return 0
        fi
        [[ -z ${LITHE_CORE_RUST_DIR:-} ]] || break
    done
    # Fetch only the pinned commit when no local checkout is available (e.g. CI).
    local cache="$host/.artifacts/desktop/lithe-core-rust/source"
    mkdir -p "$(dirname "$cache")"
    if [[ ! -d $cache/.git ]]; then
        git clone --filter=blob:none --no-checkout "$CORE_REPO" "$cache" >&2
    fi
    git -C "$cache" fetch --depth 1 origin "$CORE_REVISION" >&2
    printf '%s\n' "$cache"
}

sha256_file() {
    "$python" -c 'import hashlib,sys; print(hashlib.sha256(open(sys.argv[1],"rb").read()).hexdigest())' "$1" | tr -d '\r'
}

if [[ $mode == package || $mode == check ]]; then
    bash scripts/native.sh build
fi

core_dir=$(resolve_core_checkout)
mkdir -p .artifacts dist
work=$(mktemp -d .artifacts/build.XXXXXXXX)
trap 'rm -rf "$work"' EXIT
trap 'exit 130' INT TERM HUP

cp go.mod "$work/build.mod"
cp go.sum "$work/build.sum"
git -C "$core_dir" archive --format=tar "$CORE_REVISION" -- shared/plugins/sdk/go/go.mod shared/plugins/sdk/go/lithe \
    | tar -xf - -C "$work"
go mod edit -modfile="$work/build.mod" -replace="$SDK_MODULE=./$work/shared/plugins/sdk/go"

if [[ $mode != package ]]; then
    go test -mod=readonly -modfile="$work/build.mod" -timeout=30s -count=1 . ./tests/provider/...
fi

if [[ -n ${FIXTURE_BIN:-} && $mode == check ]]; then
    go build -mod=readonly -modfile="$work/build.mod" -buildvcs=false -trimpath -o "$FIXTURE_BIN" ./tests/provider
fi

if [[ $mode != test ]]; then
    pkg="$work/package"
    mkdir -p "$pkg/bin" "$pkg/lib" "$pkg/icons"
    cp icons/dependencies.svg "$pkg/icons/dependencies.svg"
    go build -mod=readonly -modfile="$work/build.mod" -buildvcs=false -trimpath -o "$pkg/$backend" .
    cp "dist/$lib_name" "$pkg/$library"
    "$python" scripts/build/package.py manifest "$pkg" "$library" "$backend"
    if [[ $mode == check ]]; then
        bash scripts/native.sh check "$pkg"
    else
        bash scripts/native.sh probe "$pkg"
    fi
    "$python" scripts/build/package.py zip "$pkg" "$library" "$backend" "$work/$archive"
    if [[ -e dist/package ]]; then mv dist/package "$work/previous"; fi
    mv "$pkg" dist/package
    mv -f "$work/$archive" "dist/$archive"
    echo 'Pre-sign assembly (publisher signature not included):'
    printf '%s  dist/%s\n' "$(sha256_file "dist/$archive")" "$archive"
fi
