#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "$0")/../.."
make check
ALMA_HERDR_TEST=1 make -C ../.. build-plugin plugin=alma-herdr
