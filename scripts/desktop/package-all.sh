#!/usr/bin/env bash
# Build the complete, verified Desktop Release inventory locally. No publication steps.
if [ -z "${BASH_VERSION:-}" ]; then exec bash "$0" "$@"; fi
set +o posix
set -euo pipefail

cd "$(dirname "$0")/../.."
if [[ $# -ne 0 || "$(uname -s)" != Darwin ]]; then
    echo 'Usage on macOS: sh scripts/desktop/package-all.sh' >&2
    exit 2
fi
for tool in go rustup node python3 gh zig x86_64-w64-mingw32-gcc makensis; do
    if ! command -v "$tool" >/dev/null; then
        echo "Missing $tool. See docs/ci-builds.md for local packaging prerequisites." >&2
        exit 2
    fi
done
if [[ -n "${WINDOWS_CERTIFICATE:-}" ]] && ! command -v osslsigncode >/dev/null; then
    echo 'Windows signing requires osslsigncode (brew install osslsigncode).' >&2
    exit 2
fi
installed="$(rustup target list --installed)"
for target in aarch64-apple-darwin x86_64-apple-darwin x86_64-pc-windows-gnu \
    aarch64-unknown-linux-gnu x86_64-unknown-linux-gnu aarch64-unknown-linux-musl x86_64-unknown-linux-musl; do
    if ! grep -Fxq "$target" <<< "$installed"; then
        echo "Missing Rust standard library. Run rustup target add $target (see docs/ci-builds.md)." >&2
        exit 2
    fi
done

version="$(sed -n 's/^version = "\([0-9.]*\)"$/\1/p' desktop/viva.toml)"
bash scripts/ci/desktop-release/resolve-release-version.sh "$version"
mkdir -p dist/desktop-local .artifacts/desktop
# The generated Go source and embedded files belong to one checkout. Serialize all five targets.
lock=.artifacts/desktop/package-all.lock
if ! mkdir "$lock"; then
    echo "Check for another packaging process in this checkout before removing $lock." >&2
    exit 1
fi
work=''
cleanup() {
    if [[ -n "$work" ]]; then rm -rf -- "$work"; fi
    rmdir "$lock"
}
trap cleanup EXIT
work="$(mktemp -d dist/desktop-local/.build.XXXXXXXX)"
export LITHE_RELEASE_PACKAGE_ROOT="$work/targets"
unset GOOS GOARCH LITHE_CORE_RUST_DIR LITHE_CORE_TARGET LITHE_CORE_REVISION LITHE_LINUX_BUILD_ENV \
    LITHE_CORE_LINUX_GLIBC LITHE_ZIG_TARGET LITHE_MACOS_SDK_ID MACOSX_DEPLOYMENT_TARGET \
    LITHE_OFFICIAL_PLUGINS LITHE_SKIP_FILE_ASSOCIATIONS_CHECK VIVA_UPDATE_KEY
export LITHE_CORE_PIN=1
# Resolve variables and published plugin digests from the same repository as official-plugins.mjs.
export GH_REPO=1lck/Lithe-IDEA
LITHE_BUILD_TIME="$(date -u '+%Y-%m-%dT%H:%M:%SZ')"
LITHE_BUILD_COMMIT="$(git rev-parse HEAD)"
LITHE_UPDATE_PUBLIC_KEYS="${LITHE_UPDATE_PUBLIC_KEYS:-$(gh variable get LITHE_UPDATE_PUBLIC_KEYS)}"
LITHE_PLUGIN_PUBLISHER_KEYS="${LITHE_PLUGIN_PUBLISHER_KEYS:-$(gh variable get LITHE_PLUGIN_PUBLISHER_KEYS)}"
: "${LITHE_UPDATE_PUBLIC_KEYS:?Missing update public keys}" "${LITHE_PLUGIN_PUBLISHER_KEYS:?Missing plugin publisher keys}"
export LITHE_BUILD_TIME LITHE_BUILD_COMMIT LITHE_UPDATE_PUBLIC_KEYS LITHE_PLUGIN_PUBLISHER_KEYS

VERSION="$version" python3 scripts/ci/common/official_plugins.py lock "$work/signed"
pins="$work/signed/official-plugins.lock.json"
digest="$(shasum -a 256 "$pins" | cut -d ' ' -f1)"
plugins=".artifacts/desktop/official-plugins/$digest"
packages=scripts/ci/common/desktop-packages.mjs
targets="$(node "$packages" targets)"
while IFS=- read -r os arch; do
    node scripts/ci/common/official-plugins.mjs "$os-$arch" "$pins" "$plugins/$os-$arch"
done <<< "$targets"

LITHE_REMOTE_SERVER_STAGE="$(scripts/desktop/build-remote-server.sh)"
export LITHE_REMOTE_SERVER_STAGE
# All five targets read the same manifest and pinned Core.
LITHE_DESKTOP_CORE_PROFILE=release scripts/desktop/generate-file-associations.sh --check
export LITHE_SKIP_FILE_ASSOCIATIONS_CHECK=1
mkdir "$work/packages"
while IFS=- read -r os arch; do
    echo "Packaging $os-$arch ($version)"
    export LITHE_OFFICIAL_PLUGIN_ROOT="$plugins/$os-$arch"
    args=("$arch" "$version")
    if [[ "$os" != darwin ]]; then args+=(--target "$os"); fi
    bash scripts/ci/desktop-release/package-release.sh "${args[@]}"
    names="$(node "$packages" names "$version" "$os" "$arch")"
    while IFS= read -r name; do
        file="$LITHE_RELEASE_PACKAGE_ROOT/$os-$arch/$name"
        mv "$file" "$file.sha256" "$work/packages/"
    done <<< "$names"
done <<< "$targets"

node "$packages" verify "$version" "$work/packages"
mv "$work/packages" "$work/signed/packages"
output="dist/desktop-local/lithe-$version-${work##*.}"
mv "$work/signed" "$output"
echo "$PWD/$output/packages"
