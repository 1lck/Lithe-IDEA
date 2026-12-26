#!/usr/bin/env bash
# Runs a Go command in module/markdown using go.work so the module shares desktop's pinned Viva
# and internal UI/editor packages without duplicating dependencies.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
GOWORK="$PWD/go.work"
if command -v cygpath >/dev/null; then GOWORK=$(cygpath -m "$GOWORK"); fi
export GOWORK
exec go "$@"
