#!/usr/bin/env bash
# Cargo's cc crate adds a Rust triple that Zig cannot parse. The same driver links the Go client.
set -euo pipefail

args=()
for arg in "$@"; do
    case "$arg" in
        "--target=$LITHE_CORE_TARGET") ;;
        -Wl,--fix-cortex-a53-843419)
            echo 'Zig does not support the Cortex-A53 erratum 843419 workaround. Use native Linux builds on affected CPUs.' >&2
            ;;
        *) args+=("$arg") ;;
    esac
done
exec zig cc -target "$LITHE_ZIG_TARGET" "${args[@]}"
