#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
export PYTHON=${PYTHON:-python3}
zig fmt --check frontend/*.zig
bash scripts/build/plugin.sh test
bash scripts/build/plugin.sh package
