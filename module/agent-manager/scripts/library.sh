#!/usr/bin/env bash
# Builds or tests the module's Rust library against the Core checkout Lithe is built from.
#
# Usage: scripts/library.sh <build|test|clippy|fmt> [--debug|--release]
#
# `build` prints a target/profile-specific stage under .artifacts/stage, with
# both C headers and the combined archive named liblithe_core.a for cgo.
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

# Before Core #425 the dependency always includes AI and does not recognize
# the feature. Keep standalone builds on the old pin usable, never split builds.
features=builtin-ai
if ! grep -Eq '^[[:space:]]*builtin-ai[[:space:]]*=' "$core/rust/crates/core/Cargo.toml"; then
    if [[ ${LITHE_DESKTOP_NO_BUILTIN_AI:-0} != 0 ]]; then
        echo 'Split builds require Core #425 with the builtin-ai feature.' >&2
        exit 2
    fi
    features=legacy
    echo 'Using pre-#425 Core with unconditional AI support.' >&2
fi

native() { if command -v cygpath >/dev/null; then cygpath -m "$1"; else printf '%s\n' "$1"; fi; }
workspace="$module/.artifacts/library/$features"
mkdir -p "$workspace"
manifest=$(sed -e "s|@CORE@|$(native "$core")|g" -e "s|@LIBRARY@|$(native "$module/library")|g" "$module/library/Cargo.toml.in")
if [[ $features == legacy ]]; then
    manifest=$(sed 's/, default-features = false, features = \["builtin-ai"\]//' <<< "$manifest")
fi
# Cargo builds again what depends on a newer manifest, so an unchanged one stays as it is.
if [[ $manifest != "$(cat "$workspace/Cargo.toml" 2>/dev/null)" ]]; then
    printf '%s\n' "$manifest" > "$workspace/Cargo.toml"
fi
cp "$core/rust/Cargo.lock" "$workspace/Cargo.lock"
cp "$core/rust-toolchain.toml" "$workspace/rust-toolchain.toml"

# Share Cargo's dependency cache, not the desktop's final archive or link metadata.
target_dir="$root/.artifacts/desktop/lithe-core-rust/target"
CARGO_TARGET_DIR=$(native "$target_dir")
export CARGO_TARGET_DIR
export CARGO_PROFILE_DEV_DEBUG=${CARGO_PROFILE_DEV_DEBUG:-line-tables-only}
export CARGO_PROFILE_RELEASE_BUILD_OVERRIDE_STRIP=${CARGO_PROFILE_RELEASE_BUILD_OVERRIDE_STRIP:-false}
cd "$workspace"
host=$(rustc -vV | sed -n 's/^host: //p' | tr -d '\r')
target=${LITHE_CORE_TARGET:-$host}
if [[ $target == x86_64-pc-windows-msvc ]]; then target=x86_64-pc-windows-gnu; fi
if [[ $target == *-windows-gnu ]]; then export WINAPI_NO_BUNDLED_LIBRARIES=1; fi
if [[ $target == *-apple-darwin ]]; then export MACOSX_DEPLOYMENT_TARGET=${MACOSX_DEPLOYMENT_TARGET:-13.0}; fi
flags=()
if [[ $target != "$host" ]]; then
    flags+=(--target "$target")
    target_dir="$target_dir/$target"
fi
case $profile in
    --debug) directory=debug ;;
    --release) flags+=(--release); directory=release ;;
    *) echo "Unknown profile: $profile" >&2; exit 2 ;;
esac
case $mode in
    test) exec cargo test ${flags[@]+"${flags[@]}"} ;;
    clippy) exec cargo clippy ${flags[@]+"${flags[@]}"} --all-targets -- -D warnings ;;
    build) ;;
    *) echo "Unknown mode: $mode" >&2; exit 2 ;;
esac

stage="$module/.artifacts/stage/$features/$target/$directory"
mkdir -p "$stage/include" "$stage/lib"
libraries="$stage/native-static-libs.txt"
# rustc names the native libraries only when it writes the archive.
if [[ ! -s $libraries ]]; then
    cargo clean -p lithe-agent-manager ${flags[@]+"${flags[@]}"} >&2
fi
cargo rustc --lib --crate-type staticlib ${flags[@]+"${flags[@]}"} \
    -- --print "native-static-libs=$(native "$libraries")" >&2
built="$target_dir/$directory/liblithe_agent_manager.a"
if [[ ! -s $libraries || ! -s $built ]]; then
    echo "Missing module archive or native link flags for $target ($directory)." >&2
    exit 1
fi
cmp -s "$built" "$stage/lib/liblithe_core.a" || install -m 0644 "$built" "$stage/lib/liblithe_core.a"
install -m 0644 "$core/rust/crates/core/include/lithe_core.h" "$module/library/include/lithe_agent_manager.h" "$stage/include/"
printf '%s\n' "$stage"
