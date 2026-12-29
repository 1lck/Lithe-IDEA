#!/usr/bin/env bash
# What native-modules.yml and official-plugins.yml run on every platform.
set -euo pipefail

cd "$(dirname "$0")/../.."
# A plugin package is published once under its version, so it uses the reviewed Core.
export LITHE_CORE_PIN=1
python=${PYTHON:-python3}
# Both read the sources as committed; Windows runners check them out with other line endings.
if [[ $(go env GOHOSTOS | tr -d '\r') != windows ]]; then
    if [[ -n $(gofmt -l .) ]]; then
        gofmt -d .
        exit 1
    fi
    "$python" -B scripts/build/test_assembly.py
fi
bash scripts/build/plugin.sh test
bash scripts/build/plugin.sh package
