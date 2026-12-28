#!/usr/bin/env bash
# Runs the checks every platform lane runs, so macOS, Linux and Windows verify the same code the
# same way: formatting, vet and tests, with dev-tagged build info and UI tests on every platform.
# A lane that skips one of these silently verifies less than its neighbours.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)"
DESKTOP="$ROOT_DIR/desktop"
GO="$ROOT_DIR/scripts/desktop/desktop-go.sh"

# The UI packages (and cmd/lithe, which imports workbench) are vetted and tested once, with the dev
# tag. Across everything they build, the tag swaps only two files. One is Viva's attribute checks,
# which can only add failures. The other sets buildinfo.Development, which the UI reads for the
# Dock badge, set only in a running window, and for the installed update channel, which a test
# build lacks either way: only packaging records one. A run without the tag would compile the whole
# UI graph and repeat the same checks (workbench alone takes minutes on macOS and Windows) while
# checking nothing more. buildinfo has tests for both values of the flag, so it is vetted and
# tested both times, and Linux CI separately compiles untagged ./cmd/lithe for the glibc 2.28 check.
# Every package that imports viva/ui or workbench belongs here: only a dev build runs the attribute
# checks, and an attribute an element does not support panics in `make run`.
DEV_TOGETHER=(./cmd/lithe ./internal/logwindow ./internal/pluginview ./internal/pluginwindow ./internal/processguesttest ./internal/settingswindow ./internal/treelist ./internal/uistyle ./internal/workbench/terminalui)
DEV_TESTED=("${DEV_TOGETHER[@]}" ./internal/workbench)

# The Agent Manager module draws its windows with the desktop packages of this checkout, so a change
# to those is checked against it here. The module's own CI only runs when the module changes.
MODULE=../module/agent-manager
MODULE_WORK="$ROOT_DIR/module/agent-manager/go.work"
if command -v cygpath >/dev/null 2>&1; then MODULE_WORK="$(cygpath -m "$MODULE_WORK")"; fi

unformatted="$(cd "$DESKTOP" && gofmt -l .)"
if [[ -n "$unformatted" ]]; then
    printf 'gofmt would change:\n%s\n' "$unformatted" >&2
    exit 1
fi

all_packages="$("$GO" list ./...)"
dev_packages="$("$GO" list "${DEV_TESTED[@]}")"
untagged=()
while IFS= read -r package; do
    untagged+=("$package")
done < <(printf '%s\n' "$all_packages" | grep -vxF -f <(printf '%s\n' "$dev_packages"))
if (( ${#untagged[@]} != $(wc -l <<<"$all_packages") - ${#DEV_TESTED[@]} )); then
    printf 'Expected every package except %s in the untagged test run.\n' "${DEV_TESTED[*]}" >&2
    exit 1
fi

"$GO" vet "${untagged[@]}"
"$GO" vet -tags dev ./internal/buildinfo "${DEV_TESTED[@]}"
GOWORK="$MODULE_WORK" "$GO" vet -C "$MODULE" -tags dev ./internal/...

"$GO" test "${untagged[@]}"
"$GO" test -tags dev ./internal/buildinfo "${DEV_TOGETHER[@]}"
GOWORK="$MODULE_WORK" "$GO" test -C "$MODULE" -tags dev ./internal/...

# Compile and link the large workbench dev test binary once, then execute its disjoint
# top-level test groups under Go's default 10-minute package deadline each. Linking once avoids
# repeated cgo links on every platform (and keeps one code identity for hard-linked helper
# fixtures on macOS), while the complement still covers new tests outside these ranges. Pass
# -test.paniconexit0 just like `go test` so an accidental os.Exit(0) during a test cannot mask
# failures or skip remaining tests in the group.
tmp_base="${TMPDIR:-/tmp}"
tmp_base="${tmp_base%/}"
workbench_tmp="$(mktemp -d "$tmp_base/lithe-workbench-test.XXXXXX")"
workbench_tmp="$(cd "$workbench_tmp" && pwd -P)"
cleanup_workbench_test() {
    rm -rf "$workbench_tmp"
}
trap cleanup_workbench_test EXIT
trap 'cleanup_workbench_test; trap - INT; kill -INT $$' INT
trap 'cleanup_workbench_test; trap - TERM; kill -TERM $$' TERM

workbench_bin="$workbench_tmp/workbench.test"
case "$(uname -s 2>/dev/null || true):${GOOS:-}" in
    MINGW*:*|MSYS*:*|CYGWIN*:*|*:windows) workbench_bin+=".exe" ;;
esac
workbench_bin_go="$workbench_bin"
if command -v cygpath >/dev/null 2>&1; then
    workbench_bin_go="$(cygpath -m "$workbench_bin")"
fi

"$GO" test -c -tags dev -o "$workbench_bin_go" ./internal/workbench
"$GO" --exec "${BASH:-bash}" -euo pipefail -c '
    cd "$1"
    bin="$2"
    covered=""
    for group in A-C D-G H-N O-Q R-S T-U V; do
        echo "workbench: $group"
        "$bin" -test.paniconexit0 -test.timeout=10m -test.run "^Test[$group]"
        covered+="$group"
    done
    # Derive the complement from the same ranges so new names cannot fall through.
    echo "workbench: remaining tests"
    "$bin" -test.paniconexit0 -test.timeout=10m -test.skip "^Test[$covered]"
' _ "$DESKTOP/internal/workbench" "$workbench_bin"
