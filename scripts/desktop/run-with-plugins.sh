#!/usr/bin/env bash
# Packages the registered modules (and tests them with --test), several at once when the computer
# has room for it, builds the Dev client with them injected and starts it. The first line lists the
# plugins; each build (and each module's tests, when enabled) then reports how long it took.
# PLUGIN_JOBS=N sets how many modules are worked on at the same time. Module output goes to
# .artifacts/plugin-logs/.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd -P)"
DESKTOP_DIR="$ROOT_DIR/desktop"
CATALOG="${LITHE_OFFICIAL_PLUGINS:-$ROOT_DIR/module/official-plugins.json}"
BUILD_ONLY=0
RUN_TESTS=0
FILTER_PLUGIN=""

while [[ $# -gt 0 ]]; do
    case "$1" in
        --build-only)
            BUILD_ONLY=1
            shift
            ;;
        --test)
            RUN_TESTS=1
            shift
            ;;
        --plugin)
            if [[ $# -lt 2 || -z "${2:-}" ]]; then
                echo "usage: run-with-plugins.sh [--build-only] [--test] [--plugin NAME[,NAME...]]" >&2
                exit 2
            fi
            FILTER_PLUGIN="${FILTER_PLUGIN:+$FILTER_PLUGIN,}$2"
            shift 2
            ;;
        *)
            echo "usage: run-with-plugins.sh [--build-only] [--test] [--plugin NAME[,NAME...]]" >&2
            exit 2
            ;;
    esac
done

SPLIT=${LITHE_DESKTOP_NO_BUILTIN_AI:-0}
if [[ $SPLIT != 0 ]]; then
    if [[ $SPLIT != 1 || $BUILD_ONLY != 1 || -z $FILTER_PLUGIN ]]; then
        echo 'Use make build-removable-ai for split Core acceptance.' >&2
        exit 2
    fi
    if [[ -z ${LITHE_CORE_RUST_DIR:-} ]]; then
        echo 'Set LITHE_CORE_RUST_DIR to a local Core #425 checkout.' >&2
        exit 2
    fi
    # make -C module/... and desktop-go.sh must see the same checkout.
    LITHE_CORE_RUST_DIR=$(cd "$LITHE_CORE_RUST_DIR" && pwd -P)
    export LITHE_CORE_RUST_DIR
fi
GOOS="$(go env GOOS | tr -d '\r')"
GOARCH="$(go env GOARCH | tr -d '\r')"
TARGET="$GOOS-$GOARCH"
GOEXE="$(go env GOEXE | tr -d '\r')"
python=${PYTHON:-python3}
if [[ $GOOS == windows ]]; then python=${PYTHON:-python}; fi
BIN_DIR="$ROOT_DIR/.artifacts/desktop/bin"
BIN="$BIN_DIR/lithe$GOEXE"
if [[ $SPLIT == 1 ]]; then BIN="$BIN_DIR/lithe-removable-ai$GOEXE"; fi
PLUGIN_INPUTS="$DESKTOP_DIR/internal/pluginservice/bundled"

if [[ -e "$PLUGIN_INPUTS" || -L "$PLUGIN_INPUTS" ]]; then
    echo "Refusing to overwrite existing $PLUGIN_INPUTS" >&2
    exit 1
fi

mkdir -p "$ROOT_DIR/.artifacts"
STAGE="$(mktemp -d "$ROOT_DIR/.artifacts/dev-plugins.XXXXXXXX")"
cleanup() {
    rm -rf -- "$PLUGIN_INPUTS" "$STAGE"
}
trap cleanup EXIT
# Without this, a module build that handles Ctrl-C itself would only count as a failed module.
trap 'exit 130' INT TERM HUP

SELECTED_CATALOG="$STAGE/official-plugins.json"
INPUT_ROOT="$STAGE/inputs"
mkdir -p "$INPUT_ROOT"

# Discover all registered modules in official-plugins.json matching this target
# that provide a build script (Makefile or scripts/build/plugin.sh). defaultBundled
# only decides what release packages ship; a Dev client gets every registered module.
ARCHIVES="$("$python" - "$CATALOG" "$ROOT_DIR/module" "$TARGET" "$FILTER_PLUGIN" "$SELECTED_CATALOG" "$SPLIT" <<'PY'
import json, os, sys
catalog_path, module_root, target, filt, out_path, split = sys.argv[1:]
if not os.path.exists(catalog_path):
    if filt:
        sys.exit('Missing plugin catalog: ' + catalog_path)
    sys.exit(0)
data = json.load(open(catalog_path))
filters = [part.strip() for part in filt.split(",") if part.strip()] if filt else []
if filt and not filters:
    sys.stderr.write(f"Empty plugin filter: {filt!r}\n")
    sys.exit(1)
matched_filters = set()
selected = []
for p in data.get("plugins", []):
    if p.get("target") and p["target"] != target:
        continue
    rel = p.get("localArchive", "")
    mod_name = rel.split("/")[0] if rel else ""
    if split == '1':
        if p.get('updateOnly') or p.get('target') != target:
            continue
    elif p.get("updateOnly"):
        continue
    mod_dir = os.path.join(module_root, mod_name)
    has_build = os.path.isfile(os.path.join(mod_dir, "Makefile")) or os.path.isfile(os.path.join(mod_dir, "scripts", "build", "plugin.sh"))
    if not has_build:
        continue
    if filters:
        keys = {p.get("id", ""), mod_name}
        hits = [f for f in filters if f in keys]
        if not hits:
            continue
        matched_filters.update(hits)
    # Optional archives stay installable on demand in development too.
    if not p.get("optional"):
        p["defaultBundled"] = True
    selected.append(p)
if filters:
    missing = [f for f in filters if f not in matched_filters]
    if missing:
        sys.stderr.write(f"No matching registered module with build script for target {target} (filter={','.join(missing)!r})\n")
        sys.exit(1)
if split == '1' and len(selected) != 1:
    sys.exit('Expected exactly one development module')
if not selected:
    sys.exit(0)
json.dump({"schemaVersion": data.get("schemaVersion", 1), "plugins": selected}, open(out_path, "w"), indent=2)
for p in selected:
    sys.stdout.buffer.write(("\t".join((p["id"], p.get("version", "?"), p["localArchive"])) + "\n").encode())
PY
)"

if [[ -z "$ARCHIVES" ]]; then
    echo "==> No registered modules for $TARGET; building plain Dev client"
    "$ROOT_DIR/scripts/desktop/desktop-go.sh" build -tags dev -o "$BIN" ./cmd/lithe
    cleanup
    [[ "$BUILD_ONLY" -eq 1 ]] && exit 0
    exec "$BIN"
fi

IS_CI=0
if [[ -n "${CI:-}" ]]; then
    IS_CI=1
fi

# Local runs package each module, and run its tests only when --test is given. A module that fails
# to build is left out and a failed test is only reported, so one broken toolchain or test does not
# block the client. CI runs the modules' full checks one by one instead and fails on any error. Both
# sign with a throwaway key and go through the same bundle-plugins review; release signing stays
# with package-desktop.sh.
LOG_DIR="$ROOT_DIR/.artifacts/plugin-logs"
mkdir -p "$LOG_DIR"

elapsed() {
    local seconds=$((SECONDS - $1))
    if ((seconds < 60)); then printf '%ds' "$seconds"; else printf '%dm%02ds' $((seconds / 60)) $((seconds % 60)); fi
}

# run_module MODULE MODE. A script is not run through make, which turns every exit status into 2.
run_module() {
    local dir="$ROOT_DIR/module/$1"
    if [[ -f "$dir/scripts/build/plugin.sh" ]]; then
        bash "$dir/scripts/build/plugin.sh" "$2"
    else
        make -C "$dir" "$2"
    fi
}

# Builds and then tests one module. Each result is one line, printed as soon as it is known, and is
# left in STAGE for the summary. Exit status 77 of the tests means this computer lacks something
# they need; the last line they printed says what.
module_job() {
    local mod_name=$1 plugin="$2 $3" start=$SECONDS status=0 result
    local build_log="$LOG_DIR/$mod_name-build.log" test_log="$LOG_DIR/$mod_name-tests.log"
    if ! run_module "$mod_name" package >"$build_log" 2>&1; then
        printf '    %-42s build FAILED after %s\n' "$plugin" "$(elapsed "$start")"
        return
    fi
    touch "$STAGE/$mod_name.built"
    printf '    %-42s built in %s\n' "$plugin" "$(elapsed "$start")"
    if [[ $RUN_TESTS != 1 ]]; then return; fi
    start=$SECONDS
    run_module "$mod_name" test >"$test_log" 2>&1 || status=$?
    case "$status" in
        0) result="tests passed in $(elapsed "$start")" ;;
        77) result="tests skipped: $(tail -n 1 "$test_log")" ;;
        *) result="tests FAILED after $(elapsed "$start")" ;;
    esac
    printf '%s\n' "$status" >"$STAGE/$mod_name.tests"
    printf '    %-42s %s\n' "$plugin" "$result"
}

show_log() {
    tail -n 40 "$1" | sed 's/^/      | /'
    printf '      full output: %s\n' "$1"
}

# How many modules to work on at the same time. The compilers use every core they find, so what
# limits this is memory and what the computer is already doing: 2 idle cores and 3 GB for each.
job_limit() {
    if [[ -n ${PLUGIN_JOBS:-} ]]; then
        if [[ ! $PLUGIN_JOBS =~ ^[1-9][0-9]?$ ]]; then
            echo "PLUGIN_JOBS must be a number from 1 to 99, not $PLUGIN_JOBS." >&2
            return 2
        fi
        printf '%s\n' "$PLUGIN_JOBS"
        return
    fi
    "$python" - "$COUNT" <<'PY' | tr -d '\r'
import os, subprocess, sys

def free_bytes():
    if sys.platform == "darwin":
        total, percent = subprocess.check_output(["sysctl", "-n", "hw.memsize", "kern.memorystatus_level"]).split()
        return int(total) * int(percent) // 100
    with open("/proc/meminfo") as f:
        fields = dict(line.split(":", 1) for line in f)
    return int(fields["MemAvailable"].split()[0]) * 1024

try:
    load = os.getloadavg()[0]
except (AttributeError, OSError):
    load = 0
limits = [int(sys.argv[1]), int(((os.cpu_count() or 1) - load) // 2)]
try:
    limits.append(free_bytes() // (3 << 30))
except (OSError, KeyError, ValueError, subprocess.SubprocessError):
    limits.append(2)
print(max(1, min(limits)))
PY
}

PLUGIN_IDS=()
PLUGIN_VERSIONS=()
PLUGIN_ARCHIVES=()
JOBS=()
while IFS=$'\t' read -r plugin_id version rel_archive; do
    PLUGIN_IDS+=("$plugin_id")
    PLUGIN_VERSIONS+=("$version")
    PLUGIN_ARCHIVES+=("$rel_archive")
    JOBS+=("${rel_archive%%/*}" "$plugin_id" "$version")
done <<< "$ARCHIVES"
COUNT=${#PLUGIN_IDS[@]}
printf '==> Bundling %d plugin(s): %s' "$COUNT" "${PLUGIN_IDS[0]}"
[[ $COUNT == 1 ]] || printf ', %s' "${PLUGIN_IDS[@]:1}"
printf '\n'

PLUGINS_START=$SECONDS
if [[ $IS_CI == 1 || $SPLIT == 1 ]]; then
    mode=package
    if [[ $IS_CI == 1 ]]; then mode=check; fi
    for ((i = 0; i < COUNT; i++)); do
        mod_name="${PLUGIN_ARCHIVES[i]%%/*}"
        echo "==> [$((i + 1))/$COUNT] ${PLUGIN_IDS[i]} ${PLUGIN_VERSIONS[i]}: $mode"
        start=$SECONDS
        if ! run_module "$mod_name" "$mode" </dev/null; then
            echo "module/$mod_name failed $mode after $(elapsed "$start")" >&2
            exit 1
        fi
        echo "    ${PLUGIN_IDS[i]}: $mode took $(elapsed "$start")"
        touch "$STAGE/$mod_name.built"
    done
else
    LIMIT="$(job_limit)"
    # Two modules may need the shared Core checkout. Only one of them may create it.
    if [[ $LIMIT != 1 && -z ${LITHE_CORE_RUST_DIR:-} && ! -d "$ROOT_DIR/.artifacts/desktop/lithe-core-rust/source/.git" ]]; then
        "$ROOT_DIR/scripts/desktop/build-desktop-core.sh" --checkout-only >/dev/null
    fi
    what="Building"
    if [[ $RUN_TESTS == 1 ]]; then what="Building and testing"; fi
    echo "==> $what the plugins, $LIMIT at a time"
    # The jobs stay in this script's process group, so Ctrl-C ends them too, and run at a lower
    # priority, so the computer stays usable.
    export ROOT_DIR LOG_DIR STAGE RUN_TESTS
    export -f elapsed run_module module_job
    # shellcheck disable=SC2016 # The job's own shell expands its arguments.
    printf '%s\n' "${JOBS[@]}" | nice -n 5 xargs -P "$LIMIT" -n 3 "$BASH" -c 'module_job "$@"' module_job
fi

SIGN_DIRS=()
INJECTED_IDS=()
LEFT_OUT=()
TESTS_FAILED=()
passed=0
skipped=0
for ((i = 0; i < COUNT; i++)); do
    plugin_id=${PLUGIN_IDS[i]}
    rel_archive=${PLUGIN_ARCHIVES[i]}
    mod_name="${rel_archive%%/*}"
    if [[ ! -e "$STAGE/$mod_name.built" ]]; then
        echo "    $plugin_id failed to build:"
        show_log "$LOG_DIR/$mod_name-build.log"
        LEFT_OUT+=("$plugin_id")
        continue
    fi
    if [[ -e "$STAGE/$mod_name.tests" ]]; then
        case "$(cat "$STAGE/$mod_name.tests")" in
            0) passed=$((passed + 1)) ;;
            77) skipped=$((skipped + 1)) ;;
            *)
                echo "    $plugin_id failed its tests:"
                show_log "$LOG_DIR/$mod_name-tests.log"
                TESTS_FAILED+=("$plugin_id")
                ;;
        esac
    fi
    src="$ROOT_DIR/module/$rel_archive"
    if [[ ! -d "$src" ]]; then
        echo "Expected packaged plugin directory at $src" >&2
        exit 1
    fi
    dest="$INPUT_ROOT/$rel_archive"
    mkdir -p "$(dirname "$dest")"
    cp -R "$src" "$dest"
    SIGN_DIRS+=("$dest")
    INJECTED_IDS+=("$plugin_id")
done
summary="${#INJECTED_IDS[@]} of $COUNT plugin(s) built"
if [[ $RUN_TESTS == 1 && $IS_CI == 0 && $SPLIT == 0 ]]; then
    summary+="; tests: $passed passed, ${#TESTS_FAILED[@]} failed, $skipped skipped"
fi
echo "==> $summary, in $(elapsed "$PLUGINS_START")"

# Repeated after the client's build, whose own output may have pushed the lines above off the screen.
report_problems() {
    if [[ ${#LEFT_OUT[@]} -gt 0 ]]; then
        echo "warning: Lithe was built without ${LEFT_OUT[*]}, which failed to build; see $LOG_DIR" >&2
    fi
    if [[ ${#TESTS_FAILED[@]} -gt 0 ]]; then
        echo "warning: tests failed for ${TESTS_FAILED[*]}; see $LOG_DIR" >&2
    fi
}

build_plain() {
    "$ROOT_DIR/scripts/desktop/desktop-go.sh" build -tags dev -o "$BIN" ./cmd/lithe
}

if [[ $SPLIT == 1 && ${#INJECTED_IDS[@]} -ne 1 ]]; then
    echo 'Expected one packaged development module.' >&2
    exit 1
fi

if [[ ${#INJECTED_IDS[@]} -eq 0 ]]; then
    echo "==> Building Lithe without plugins, as none could be packaged"
    LITHE_START=$SECONDS
    build_plain
    echo "==> Built Lithe in $(elapsed "$LITHE_START")"
    report_problems
    cleanup
    [[ "$BUILD_ONLY" -eq 1 ]] && exit 0
    exec "$BIN"
fi

"$python" - "$SELECTED_CATALOG" "${INJECTED_IDS[@]}" <<'PY'
import json, sys
path, keep = sys.argv[1], set(sys.argv[2:])
data = json.load(open(path))
data["plugins"] = [p for p in data["plugins"] if p["id"] in keep]
json.dump(data, open(path, "w"), indent=2)
PY

echo "==> Building Lithe with ${#INJECTED_IDS[@]} of $COUNT plugins"
LITHE_START=$SECONDS
echo "    signing the plugins with a throwaway Ed25519 key"
PUBLISHER_KEYS="$(cd "$DESKTOP_DIR" && go run ./cmd/dev-sign-plugin "${SIGN_DIRS[@]}")"
if [[ $SPLIT == 1 && -z ${PUBLISHER_KEYS//[[:space:]]/} ]]; then
    echo 'Development signing returned no publisher key.' >&2
    exit 1
fi

echo "    checking and staging the plugins"
LITHE_OFFICIAL_PLUGIN_ROOT="$INPUT_ROOT" \
LITHE_OFFICIAL_PLUGIN_ICON_ROOT="$ROOT_DIR/module" \
LITHE_PLUGIN_PUBLISHER_KEYS="$PUBLISHER_KEYS" \
    "$ROOT_DIR/scripts/desktop/desktop-go.sh" run ./cmd/bundle-plugins "$SELECTED_CATALOG" "$TARGET" "$STAGE/bundled"

if [[ $SPLIT == 1 ]]; then
    "$python" - "$STAGE/bundled" "${INJECTED_IDS[0]}" <<'PY'
import json, pathlib, sys
root = pathlib.Path(sys.argv[1])
index = json.loads((root / 'index.json').read_bytes())
if (len(index) != 1 or index[0].get('id') != sys.argv[2] or index[0].get('archive') != '0.zip'
        or not (root / '0.zip').is_file() or not (root / '0.zip').stat().st_size):
    sys.exit('Missing or mismatched reviewed development bundle.')
PY
fi
mkdir -p "$BIN_DIR"
mv "$STAGE/bundled" "$PLUGIN_INPUTS"

echo "    compiling the client"
"$ROOT_DIR/scripts/desktop/desktop-go.sh" build -tags dev,lithe_bundled_plugins -o "$BIN" ./cmd/lithe
echo "==> Built Lithe in $(elapsed "$LITHE_START")"
report_problems

cleanup
if [[ $SPLIT == 1 ]]; then
    echo "==> Built $BIN with ${INJECTED_IDS[*]} (no installation or launch)"
    exit 0
fi

# The host installs a bundled plugin only once per ID and keeps any copy that is
# already there. Each run signs with a new key, so drop the copy an earlier run
# bundled; the next launch then installs this build. The per-ID marker alone
# survives uninstall and can also coexist with a manually installed copy.
case "$GOOS" in
    darwin) PLUGIN_ROOT="$HOME/Library/Application Support/Lithe Desktop/plugins" ;;
    *) PLUGIN_ROOT="${XDG_CONFIG_HOME:-$HOME/.config}/Lithe Desktop/plugins" ;;
esac
for plugin_id in "${INJECTED_IDS[@]}"; do
    if [[ -d "$PLUGIN_ROOT/$plugin_id" && -d "$PLUGIN_ROOT/.bundled/$plugin_id/native" ]]; then
        echo "==> Replacing previously injected $plugin_id"
        rm -rf -- "${PLUGIN_ROOT:?}/$plugin_id" "${PLUGIN_ROOT:?}/.bundled/$plugin_id"
    elif [[ -e "$PLUGIN_ROOT/$plugin_id" ]]; then
        echo "warning: $plugin_id is installed by hand in $PLUGIN_ROOT; it wins over the injected build" >&2
    fi
done

echo "==> Injected ${INJECTED_IDS[*]} into $BIN"
[[ "$BUILD_ONLY" -eq 1 ]] && exit 0
exec "$BIN"
