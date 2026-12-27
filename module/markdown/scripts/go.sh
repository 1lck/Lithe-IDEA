#!/usr/bin/env bash
# Runs a Go command in module/markdown using go.work so the module shares desktop's pinned Viva
# and internal UI/editor packages without duplicating dependencies.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
GOWORK="$PWD/go.work"
if command -v cygpath >/dev/null; then GOWORK=$(cygpath -m "$GOWORK"); fi
export GOWORK
# The shared appearance package imports Core. Use the desktop wrapper to
# stage the pinned headers and library, then select this module from desktop/.
exec ../../scripts/desktop/desktop-go.sh -C ../module/markdown "$@"
