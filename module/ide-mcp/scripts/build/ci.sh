#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
export GOWORK=off
if [[ $(go env GOHOSTOS | tr -d '\r') != windows && -n $(gofmt -l .) ]]; then
    gofmt -d .
    exit 1
fi
bash scripts/build/plugin.sh check
bash scripts/build/plugin.sh package
python=${PYTHON:-python3}
if [[ $(go env GOHOSTOS | tr -d '\r') == windows ]]; then python=${PYTHON:-python}; fi
"$python" -B scripts/build/test_package.py
