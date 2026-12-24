#!/usr/bin/env bash
# Tests the module, or builds its package in dist/package and dist/<id>-<version>-<target>.zip.
set -euo pipefail

cd "$(dirname "$0")/../.."
mode=${1:-package}
case "$mode" in
    test)
        scripts/library.sh test
        exec scripts/go.sh test -count=1 ./...
        ;;
    check)
        scripts/library.sh fmt
        scripts/library.sh clippy
        scripts/go.sh vet ./...
        exec "$0" test
        ;;
    package) ;;
    *) echo "usage: plugin.sh [package|test|check]" >&2; exit 2 ;;
esac

# The library links against what its Rust crates bring along on Windows and Linux, which
# scripts/library.sh does not collect yet.
if [[ $(uname) != Darwin ]]; then
    echo "Packages are built on macOS only for now." >&2
    exit 2
fi
architecture=$(go env GOHOSTARCH)
backend=bin/agent-manager
work=$(mktemp -d .artifacts/build.XXXXXXXX)
trap 'rm -rf "$work"' EXIT
mkdir -p "$work/package/bin" dist
LITHE_AGENT_MANAGER_PROFILE=release scripts/go.sh build -trimpath -buildvcs=false -ldflags="-s -w" -o "$work/package/$backend" .
codesign --verify --strict "$work/package/$backend"
python3 scripts/build/package.py manifest "$work/package" "$backend"
version=$(python3 -c 'import json,sys; m = json.load(open(sys.argv[1])); print(m["id"] + "-" + m["version"])' "$work/package/plugin.json")
archive="$version-macos-$architecture.zip"
python3 scripts/build/package.py zip "$work/package" "$backend" "$work/$archive"
if [[ -e dist/package ]]; then mv dist/package "$work/previous"; fi
mv "$work/package" dist/package
mv -f "$work/$archive" "dist/$archive"
shasum -a 256 "dist/$archive"
