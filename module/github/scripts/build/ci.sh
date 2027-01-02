#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
export PYTHON=${PYTHON:-python3}
bash scripts/build/plugin.sh test-package
zig fmt --check backend/*.zig frontend/*.zig
zig test backend/sys.zig -lc
zig test backend/github.zig -lc
zig test backend/device.zig -lc
zig test backend/cache.zig -lc
zig test frontend/markdown.zig
zig test frontend/syntax.zig
bash scripts/build/plugin.sh package
"$PYTHON" -B tests/native_backend.py dist/package
