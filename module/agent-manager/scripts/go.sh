#!/usr/bin/env bash
# Runs a Go command in this module, linked to the Core of the desktop client:
#
#   scripts/go.sh test ./...
#   LITHE_AGENT_MANAGER_PROFILE=release scripts/go.sh build -o dist/agent-manager .
#
# go.work adds the desktop module, so the module uses the desktop's packages and its pinned Viva
# as they are in this checkout. Core is built first when something changed.
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")/.."
module=$PWD
if command -v cygpath >/dev/null; then module=$(cygpath -m "$module"); fi
export GOWORK="$module/go.work"
export LITHE_DESKTOP_CORE_PROFILE=${LITHE_AGENT_MANAGER_PROFILE:-debug}
# Core still checks what the agent plugins declare, also for a client that is built without its AI.
export LITHE_DESKTOP_NO_BUILTIN_AI=0
exec ../../scripts/desktop/desktop-go.sh "${1:?Usage: go.sh COMMAND [ARGS...]}" -C "$module" "${@:2}"
