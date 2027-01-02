#!/bin/zsh
# Regenerates the icon package of the Viva desktop client (desktop/internal/icons/):
#
#   icons.go       every icon below compiled into a gfx.Icon value by the Viva icon compiler
#   NOTICE         the Lucide copyright and ISC license text that icons.go carries in its header
#   viva_mark.go   the Viva logo (VivaMark), compiled from the Viva source pinned below; it keeps
#                  its own red, and its header names the source file and the Apache 2.0 license
#   agent_icons.go the Agent conversation's own icons, compiled from the SVG sources kept in
#                  desktop/internal/icons/agent/ (one file per icon, named agent-*.svg)
#
# The icons are the Lucide icons named in ICONS, downloaded at the pinned LUCIDE_VERSION tag.
# To add or drop an icon, edit ICONS and run this script again; do not edit icons.go or
# viva_mark.go by hand.
# The Agent icons are drawn for Lithe's Agent UI and copied from its prototype, so they keep its
# stroke widths and its square line ends and sharp corners (SVG's defaults, which their sources
# state, since the compiler defaults to Lucide's round ones). To add one, put its SVG in agent/
# and run this script again; do not edit agent_icons.go by hand.
# The downloads go into a fresh temporary directory that is removed on exit. They are only read
# as data by the compiler, never executed, and nothing is written outside desktop/internal/icons/.
# The compiler is built from the Viva source that desktop/go.mod resolves to (through its replace
# directive, the Lithe-IDEA/viva fork) with Viva's own go.mod and go.sum, so it does not depend on
# the go.sum of the desktop module. "go run <module>@<version>" would ignore the replace.
set -euo pipefail

ROOT_DIR="${0:A:h:h:h}"
LUCIDE_VERSION="0.469.0"
# desktop/go.mod (its require and replace) is the only place the Viva source is pinned; the tools
# come from the same module. The download honours the replace and fills the module cache, and the
# Dir lookup then names the replacement's directory (or upstream's when there is no replace).
go -C "$ROOT_DIR/desktop" mod download github.com/vivaui/viva
VIVA_DIR="$(go -C "$ROOT_DIR/desktop" list -m -f '{{.Dir}}' github.com/vivaui/viva)"
ICONS=(
    folder folder-open file file-text file-code chevron-down chevron-right
    git-commit-horizontal git-branch list-tree search square-terminal circle-alert play bug
    shield-check bell sparkles refresh-cw image settings ellipsis pin x plus download
    server lock lock-open check circle-check cpu minus history layout-grid
    chevron-left chevron-up chevrons-up-down chevrons-down-up arrow-down-left arrow-left-right
    trash-2 cloud-download locate tag ellipsis-vertical panel-right eye eye-off clock
    arrow-up-down arrow-down-to-line circle-x loader-circle wrap-text info copy square wrench
    eraser undo-2 pencil arrow-up arrow-down git-compare fold-vertical unfold-vertical archive
    columns-2 pause redo-dot arrow-down-to-dot arrow-up-from-dot circle-dot circle-slash braces
    variable rotate-ccw github monitor external-link message-circle messages-square
    zoom-in zoom-out image-off folder-plus arrow-down-a-z link-2 link-2-off
    list-filter bot panels-top-left arrow-up-right shield terminal
    arrow-right panel-left zap list-checks gauge chart-no-axes-column book-open message-square
    webhook folder-input user layers bot-message-square square-slash scroll-text
    grip-vertical corner-down-right filter shield-off star
)

RAW_URL="https://raw.githubusercontent.com/lucide-icons/lucide/$LUCIDE_VERSION"
OUT_DIR="$ROOT_DIR/desktop/internal/icons"
OUT_FILE="$OUT_DIR/icons.go"
NOTICE_FILE="$OUT_DIR/NOTICE"
MARK_FILE="$OUT_DIR/viva_mark.go"
AGENT_FILE="$OUT_DIR/agent_icons.go"
VIVA_MARK_SOURCE="website/src/assets/viva-mark-only.svg"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

for name in "${ICONS[@]}"; do
    curl -fsSL --retry 2 --max-time 30 -o "$TMP_DIR/$name.svg" "$RAW_URL/icons/$name.svg"
done
curl -fsSL --retry 2 --max-time 30 -o "$TMP_DIR/LICENSE" "$RAW_URL/LICENSE"

mkdir -p "$OUT_DIR"
{
    print -r -- "Icons from Lucide $LUCIDE_VERSION (https://lucide.dev), used under the ISC License:"
    print -r -- ""
    cat "$TMP_DIR/LICENSE"
} > "$NOTICE_FILE"

# The compiler binary goes into the temporary directory (removed on exit); it is named viva, so it
# does not match the *.svg glob below.
go -C "$VIVA_DIR" build -o "$TMP_DIR/viva" ./cmd/viva
"$TMP_DIR/viva" icons \
    -o "$OUT_FILE" -pkg icons -license "$NOTICE_FILE" "$TMP_DIR"/*.svg

# The Viva mark is read from the module cache and copied under the name that gives the value its
# name (viva-mark.svg becomes VivaMark). It has its own directory, so the *.svg glob above never
# sees it and its header carries the Viva notice instead of the Lucide one.
mkdir -p "$TMP_DIR/mark"
cp "$VIVA_DIR/$VIVA_MARK_SOURCE" "$TMP_DIR/mark/viva-mark.svg"
{
    print -r -- "The Viva mark, compiled from $VIVA_MARK_SOURCE in the Viva"
    print -r -- "source that desktop/go.mod pins. Copyright 2026 The Viva Authors, used under the"
    print -r -- "Apache License 2.0; the license text is in ../fileicons/LICENSE-APACHE-2.0.txt."
} > "$TMP_DIR/mark/NOTICE"
"$TMP_DIR/viva" icons \
    -o "$MARK_FILE" -pkg icons -license "$TMP_DIR/mark/NOTICE" "$TMP_DIR/mark/viva-mark.svg"

# The Agent icons are read from their checked-in sources (agent-chevron-down.svg becomes
# AgentChevronDown) and carry Lithe's own notice, since they are part of Lithe.
mkdir -p "$TMP_DIR/agent"
{
    print -r -- "The Agent conversation's icons, drawn for Lithe's Agent UI and compiled from the"
    print -r -- "SVG sources in desktop/internal/icons/agent/. Part of Lithe, under the Apache"
    print -r -- "License 2.0 in the repository's LICENSE file."
} > "$TMP_DIR/agent/NOTICE"
"$TMP_DIR/viva" icons \
    -o "$AGENT_FILE" -pkg icons -license "$TMP_DIR/agent/NOTICE" "$OUT_DIR/agent"

UNFORMATTED="$(gofmt -l "$OUT_FILE" "$MARK_FILE" "$AGENT_FILE")"
if [[ -n "$UNFORMATTED" ]]; then
    print -u2 -- "gofmt reports that the generated file is not formatted: $UNFORMATTED"
    exit 1
fi
print -r -- "$OUT_FILE"
print -r -- "$MARK_FILE"
print -r -- "$AGENT_FILE"
