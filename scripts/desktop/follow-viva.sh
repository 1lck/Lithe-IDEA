#!/usr/bin/env bash
# Points this checkout's desktop/go.mod and go.sum at the Viva commit a release or AutoBuild ships,
# and prints that commit (or "pinned"). It rewrites tracked files, so CI runs it in a disposable
# checkout; local builds and pull requests keep the reviewed pin.
#
# Usage: [LITHE_VIVA_REVISION=<40-character commit>|pinned] scripts/desktop/follow-viva.sh
#
# With no LITHE_VIVA_REVISION it follows the latest commit of Lithe-IDEA/Lithe-viva main. If that
# branch cannot be read it warns and keeps the pin, like build-desktop-core.sh does for Core. One
# job of a run resolves the commit and hands it to the others, so all packages carry one Viva.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)"
REPOSITORY="${LITHE_VIVA_REPOSITORY:-https://github.com/Lithe-IDEA/Lithe-viva}"
DESKTOP="$ROOT_DIR/desktop"
MODULE=github.com/vivaui/viva
FORK=github.com/Lithe-IDEA/viva

keep_pin() {
    printf 'Viva stays at the commit desktop/go.mod pins.\n' >&2
    printf 'pinned\n'
    exit 0
}

revision="${LITHE_VIVA_REVISION:-}"
if [[ "$revision" == pinned ]]; then
    keep_pin
elif [[ -z "$revision" ]]; then
    revision="$(git ls-remote "$REPOSITORY" refs/heads/main 2>/dev/null | awk 'NR == 1 { print $1 }')" || revision=""
    if [[ -z "$revision" ]]; then
        printf '::warning::Could not read main of %s; using the pinned Viva.\n' "$REPOSITORY" >&2
        keep_pin
    fi
fi
if [[ ! "$revision" =~ ^[0-9a-f]{40}$ ]]; then
    printf 'LITHE_VIVA_REVISION must be "pinned" or a 40-character commit: %s\n' "$revision" >&2
    exit 1
fi

viva_header() {
    go -C "$DESKTOP" mod download "$MODULE" >&2
    printf '%s/capi/viva.h\n' "$(go -C "$DESKTOP" list -m -f '{{.Dir}}' "$MODULE" | tr -d '\r')"
}

pinned_header="$(viva_header)"
version="$(go -C "$DESKTOP" list -m -f '{{.Version}}' "$FORK@$revision" | tr -d '\r')"

backup="$(mktemp -d)"
cp "$DESKTOP/go.mod" "$DESKTOP/go.sum" "$backup/"
restore() {
    status=$?
    if [[ $status -ne 0 ]]; then
        cp "$backup/go.mod" "$backup/go.sum" "$DESKTOP/"
    fi
    rm -rf -- "$backup"
}
trap restore EXIT

go -C "$DESKTOP" mod edit "-replace=$MODULE=$FORK@$version"
followed_header="$(viva_header)"
# Native plugins are compiled against the header of the pinned Viva and refuse to load into a host
# with another one. Stop before any package is built instead of shipping plugins that cannot load.
if ! cmp -s "$pinned_header" "$followed_header"; then
    printf 'Viva %s changes capi/viva.h, so the native plugins built for the pinned Viva cannot load.\n' "$version" >&2
    printf 'Update the Viva pin of desktop/ and module/ first, or set LITHE_VIVA_REVISION=pinned.\n' >&2
    exit 1
fi
# The followed commit can bring other dependencies than the pinned one.
go -C "$DESKTOP" mod tidy >&2

printf 'Viva follows %s (%s).\n' "$revision" "$version" >&2
if [[ -n "${GITHUB_STEP_SUMMARY:-}" ]]; then
    printf 'Viva: Lithe-IDEA/Lithe-viva `%s` (`%s`)\n' "$revision" "$version" >> "$GITHUB_STEP_SUMMARY"
fi
printf '%s\n' "$revision"
