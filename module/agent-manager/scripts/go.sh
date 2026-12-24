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
profile=${LITHE_AGENT_MANAGER_PROFILE:-debug}
stage=$(scripts/library.sh build "--$profile")

export CGO_ENABLED=1 GOWORK="$PWD/go.work"
if [[ $(uname) == Darwin ]]; then export MACOSX_DEPLOYMENT_TARGET=${MACOSX_DEPLOYMENT_TARGET:-13.0}; fi
# Go does not look at the archive when it decides what to build again; the define makes it.
identity=$(cat "$stage/lib/liblithe_core.a" "$stage/include"/*.h "$stage/native-static-libs.txt" | shasum -a 256 | cut -d ' ' -f 1)
export CGO_CFLAGS="${CGO_CFLAGS:-} \"-I$stage/include\" -DLITHE_CORE_LINK_$identity=1"
export CGO_LDFLAGS="${CGO_LDFLAGS:-} \"-L$stage/lib\" -llithe_core $(<"$stage/native-static-libs.txt")"
# Without debug info, as scripts/desktop/desktop-go.sh explains.
export GOFLAGS="${GOFLAGS:+$GOFLAGS }-ldflags=-w -gcflags=all=-dwarf=false"
exec go "$@"
