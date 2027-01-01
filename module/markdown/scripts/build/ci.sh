#!/usr/bin/env bash
# What native-modules.yml and official-plugins.yml run on every platform.
set -euo pipefail

cd "$(dirname "$0")/../.."
# Windows runners check the sources out with other line endings.
if [[ $(go env GOHOSTOS | tr -d '\r') != windows && -n $(gofmt -l .) ]]; then
    gofmt -d .
    exit 1
fi
bash scripts/build/plugin.sh test
bash scripts/build/plugin.sh package
