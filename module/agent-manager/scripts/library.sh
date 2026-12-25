#!/usr/bin/env bash
# Builds or tests the module's Rust library against the Core checkout Lithe is built from.
#
# Usage: scripts/library.sh <build|test|clippy|fmt> [--debug|--release]
#
# `build` writes, for the staged Core of the same profile (see scripts/desktop/build-desktop-core.sh),
#
#   .artifacts/stage/include/              lithe_core.h and lithe_agent_manager.h
#   .artifacts/stage/lib/liblithe_core.a   Core and the module's library in one archive
#   .artifacts/stage/native-static-libs.txt
#
# and prints that directory. The archive has the name of Core's own, so cgo code written for Core
# links the module's library without a change.
set -euo pipefail

module=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)
root=$(cd "$module/../.." && pwd -P)
mode=${1:?Usage: library.sh <build|test|clippy|fmt> [--debug|--release]}
profile=${2:---debug}

if [[ $mode == fmt ]]; then
    exec rustfmt --edition 2021 --check "$module/library/src/lib.rs"
fi

core=${LITHE_CORE_RUST_DIR:-}
if [[ -z $core ]]; then core=$("$root/scripts/desktop/build-desktop-core.sh" --checkout-only); fi
core=$(cd "$core" && pwd -P)

workspace="$module/.artifacts/library"
stage="$module/.artifacts/stage"
mkdir -p "$workspace" "$stage/include" "$stage/lib"
native() { if command -v cygpath >/dev/null; then cygpath -m "$1"; else printf '%s\n' "$1"; fi; }
manifest=$(sed -e "s|@CORE@|$(native "$core")|g" -e "s|@LIBRARY@|$(native "$module/library")|g" "$module/library/Cargo.toml.in")
# Cargo builds again what depends on a newer manifest, so an unchanged one stays as it is.
if [[ $manifest != "$(cat "$workspace/Cargo.toml" 2>/dev/null)" ]]; then
    printf '%s\n' "$manifest" > "$workspace/Cargo.toml"
fi
cp "$core/rust/Cargo.lock" "$workspace/Cargo.lock"
cp "$core/rust-toolchain.toml" "$workspace/rust-toolchain.toml"

# The settings Core's own archive is built with; the script above explains them.
export CARGO_TARGET_DIR="$root/.artifacts/desktop/lithe-core-rust/target"
export CARGO_PROFILE_DEV_DEBUG=${CARGO_PROFILE_DEV_DEBUG:-line-tables-only}
export CARGO_PROFILE_RELEASE_BUILD_OVERRIDE_STRIP=${CARGO_PROFILE_RELEASE_BUILD_OVERRIDE_STRIP:-false}
if [[ $(uname) == Darwin ]]; then export MACOSX_DEPLOYMENT_TARGET=${MACOSX_DEPLOYMENT_TARGET:-13.0}; fi
cd "$workspace"

case $mode in
    test) exec cargo test ;;
    clippy) exec cargo clippy --all-targets -- -D warnings ;;
    build) ;;
    *) echo "Unknown mode: $mode" >&2; exit 2 ;;
esac

flags=() directory=debug
if [[ $profile == --release ]]; then flags=(--release) directory=release; fi
libraries="$stage/native-static-libs.txt"
# rustc names the native libraries only when it writes the archive.
if [[ ! -s $libraries || $(cat "$stage/profile.txt" 2>/dev/null) != "$directory" ]]; then
    cargo clean -p lithe-agent-manager ${flags[@]+"${flags[@]}"} >&2
fi
cargo rustc --lib --crate-type staticlib ${flags[@]+"${flags[@]}"} \
    -- --print "native-static-libs=$(native "$libraries")" >&2
built="$CARGO_TARGET_DIR/$directory/liblithe_agent_manager.a"
cmp -s "$built" "$stage/lib/liblithe_core.a" || install -m 0644 "$built" "$stage/lib/liblithe_core.a"
install -m 0644 "$core/rust/crates/core/include/lithe_core.h" "$module/library/include/lithe_agent_manager.h" "$stage/include/"
printf '%s\n' "$directory" > "$stage/profile.txt"
printf '%s\n' "$stage"
