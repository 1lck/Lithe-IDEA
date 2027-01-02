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
target_args=()
if [[ -n ${LITHE_MODULE_TARGET:-} ]]; then
    # Native Linux CI tests share the release Core and glibc baseline with packaging.
    if [[ ${1:-} != build && $LITHE_MODULE_TARGET != "$(go env GOHOSTOS)-$(go env GOHOSTARCH)" ]]; then
        echo 'Run module tests on a matching host.' >&2
        exit 2
    fi
    if [[ $1 == test ]]; then
        # Go's internal linker cannot resolve Zig's UBSan runtime in cgo test binaries.
        export GOFLAGS="${GOFLAGS:-} -ldflags=-linkmode=external"
    fi
    export LITHE_DESKTOP_CORE_PROFILE=release GOARCH=${LITHE_MODULE_TARGET#*-}
    target_args=(--target "${LITHE_MODULE_TARGET%-*}")
fi
exec ../../scripts/desktop/desktop-go.sh ${target_args[@]+"${target_args[@]}"} \
    "${1:?Usage: go.sh COMMAND [ARGS...]}" -C "$module" "${@:2}"
