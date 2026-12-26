#!/usr/bin/env bash
# What native-modules.yml runs on every platform.
set -euo pipefail

cd "$(dirname "$0")/../.."
if [[ -n $(gofmt -l .) ]]; then
    gofmt -d .
    exit 1
fi
bash scripts/build/plugin.sh check
