#!/usr/bin/env bash
# Runs a Go command in this module, linked to the module's Rust library:
#
#   scripts/go.sh test ./...
#   LITHE_AGENT_MANAGER_PROFILE=release scripts/go.sh build -o dist/agent-manager .
#
# go.work adds the desktop module, so the module uses the desktop's packages and its pinned Viva
# as they are in this checkout. The library is built first when something changed.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
export LITHE_DESKTOP_CORE_PROFILE=${LITHE_AGENT_MANAGER_PROFILE:-debug}
GOWORK="$PWD/go.work"
if command -v cygpath >/dev/null; then GOWORK=$(cygpath -m "$GOWORK"); fi
export GOWORK
exec ../../scripts/desktop/desktop-go.sh --module-library "$@"
