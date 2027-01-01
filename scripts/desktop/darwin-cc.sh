#!/usr/bin/env bash
# Linux host, macOS target. Cargo, cc-rs and cgo share one SDK and deployment target.
set -euo pipefail
exec clang -target "${LITHE_CORE_TARGET%%-*}-apple-macos$MACOSX_DEPLOYMENT_TARGET" \
    -isysroot "$SDKROOT" -fuse-ld=lld -Wno-unused-command-line-argument "$@"
