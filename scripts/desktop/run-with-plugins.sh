#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "$0")/../.." && pwd -P)"
DESKTOP_DIR="$ROOT_DIR/desktop"
CATALOG="${LITHE_OFFICIAL_PLUGINS:-$ROOT_DIR/module/official-plugins.json}"
BUILD_ONLY=0
FILTER_PLUGIN=""

while [[ $# -gt 0 ]]; do
    case "$1" in
        --build-only)
            BUILD_ONLY=1
            shift
            ;;
        --plugin)
            FILTER_PLUGIN="${2:-}"
            shift 2
            ;;
        *)
            echo "usage: run-with-plugins.sh [--build-only] [--plugin NAME]" >&2
            exit 2
            ;;
    esac
done

SPLIT=${LITHE_DESKTOP_NO_BUILTIN_AI:-0}
if [[ $SPLIT != 0 ]]; then
    if [[ $SPLIT != 1 || $BUILD_ONLY != 1 || -z $FILTER_PLUGIN || $FILTER_PLUGIN == alma-herdr ]]; then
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
# Alma Herdr is linked from source only on explicit request, never bundled.
if [[ "$FILTER_PLUGIN" == alma-herdr ]]; then
    mkdir -p "$BIN_DIR"
    (
        cd "$DESKTOP_DIR"
        export GOWORK=off
        stage="$(mktemp -d ../.artifacts/alma-herdr.XXXXXXXX)"
        trap 'rm -rf -- "$stage"' EXIT
        # Keep the host's dependency versions and Viva fork. Go resolves local
        # replacements relative to desktop/, not the alternate modfile.
        cp go.mod "$stage/dev.mod"
        cp go.sum "$stage/dev.sum"
        go mod edit -modfile="$stage/dev.mod" -require=alma-herdr@v0.0.0 \
            -replace=alma-herdr=../module/alma-herdr
        if [[ "${ALMA_HERDR_TEST:-0}" == 1 ]]; then
            "$ROOT_DIR/scripts/desktop/desktop-go.sh" test -tags dev,alma_herdr \
                -modfile="$stage/dev.mod" -mod=mod -run '^TestHerdrWorkbench$' -count=1 ./internal/workbench
        fi
        "$ROOT_DIR/scripts/desktop/desktop-go.sh" build -tags dev,alma_herdr \
            -modfile="$stage/dev.mod" -mod=mod -o "$BIN" ./cmd/lithe
    )
    [[ "$BUILD_ONLY" -eq 1 ]] && exit 0
    exec "$BIN"
fi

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

SELECTED_CATALOG="$STAGE/official-plugins.json"
INPUT_ROOT="$STAGE/inputs"
mkdir -p "$INPUT_ROOT"

# Discover all registered modules in official-plugins.json matching this target
# that provide a build script (Makefile or scripts/build/plugin.sh).
ARCHIVES="$("$python" - "$CATALOG" "$ROOT_DIR/module" "$TARGET" "$FILTER_PLUGIN" "$SELECTED_CATALOG" "$SPLIT" <<'PY'
import json, os, sys
catalog_path, module_root, target, filt, out_path, split = sys.argv[1:]
if not os.path.exists(catalog_path):
    if filt:
        sys.exit('Missing plugin catalog: ' + catalog_path)
    sys.exit(0)
data = json.load(open(catalog_path))
selected = []
for p in data.get("plugins", []):
    if p.get("target") and p["target"] != target:
        continue
    rel = p.get("localArchive", "")
    mod_name = rel.split("/")[0] if rel else ""
    if filt and filt not in (p.get("id", ""), mod_name):
        continue
    if split == '1':
        # Promote just the explicitly selected development entry, in the staging copy only.
        if p.get('defaultBundled') is not False or p.get('updateOnly') or p.get('target') != target:
            continue
        p['defaultBundled'] = True
    elif not p.get("defaultBundled", False):
        continue
    mod_dir = os.path.join(module_root, mod_name)
    has_build = os.path.isfile(os.path.join(mod_dir, "Makefile")) or os.path.isfile(os.path.join(mod_dir, "scripts", "build", "plugin.sh"))
    if not has_build:
        continue
    selected.append(p)
if filt and not selected:
    sys.stderr.write(f"No matching registered module with build script for target {target} (filter={filt!r})\n")
    sys.exit(1)
if split == '1' and len(selected) != 1:
    sys.exit('Expected exactly one development module')
if not selected:
    sys.exit(0)
json.dump({"schemaVersion": data.get("schemaVersion", 1), "plugins": selected}, open(out_path, "w"), indent=2)
for p in selected:
    sys.stdout.buffer.write((p["id"] + "\t" + p["localArchive"] + "\n").encode())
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

# Local runs package without the module's tests and skip a module that fails to
# build, so one broken toolchain does not block the client. CI runs the module's
# full check and fails on any error. Both sign with a throwaway key and go
# through the same bundle-plugins review; release signing stays with
# package-desktop.sh.
SIGN_DIRS=()
INJECTED_IDS=()
while IFS=$'\t' read -r plugin_id rel_archive; do
    if [[ -z "$rel_archive" ]]; then
        echo "Missing localArchive for $plugin_id" >&2
        exit 1
    fi
    mod_name="${rel_archive%%/*}"
    mod_dir="$ROOT_DIR/module/$mod_name"
    if [[ "$IS_CI" -eq 1 ]]; then
        mode=check
        echo "==> [CI] Checking and packaging module/$mod_name"
    else
        mode=package
        echo "==> [dev] Packaging module/$mod_name (module checks skipped)"
    fi
    if [[ $SPLIT == 1 && -f "$mod_dir/scripts/build/plugin.sh" ]]; then
        build=(bash "$mod_dir/scripts/build/plugin.sh" "$mode")
    elif [[ -f "$mod_dir/Makefile" ]]; then
        build=(make -C "$mod_dir" "$mode")
    else
        build=(bash "$mod_dir/scripts/build/plugin.sh" "$mode")
    fi
    if ! "${build[@]}"; then
        if [[ "$IS_CI" -eq 1 || $SPLIT == 1 ]]; then
            echo "module/$mod_name failed $mode" >&2
            exit 1
        fi
        echo "warning: module/$mod_name failed to package; launching without $plugin_id" >&2
        continue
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
done <<< "$ARCHIVES"

build_plain() {
    "$ROOT_DIR/scripts/desktop/desktop-go.sh" build -tags dev -o "$BIN" ./cmd/lithe
}

if [[ $SPLIT == 1 && ${#INJECTED_IDS[@]} -ne 1 ]]; then
    echo 'Expected one packaged development module.' >&2
    exit 1
fi

if [[ ${#INJECTED_IDS[@]} -eq 0 ]]; then
    echo "==> No module packaged; building plain Dev client"
    build_plain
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

echo "==> Signing packaged modules with a throwaway Ed25519 key"
PUBLISHER_KEYS="$(cd "$DESKTOP_DIR" && go run ./cmd/dev-sign-plugin "${SIGN_DIRS[@]}")"
if [[ $SPLIT == 1 && -z ${PUBLISHER_KEYS//[[:space:]]/} ]]; then
    echo 'Development signing returned no publisher key.' >&2
    exit 1
fi

echo "==> Staging bundled plugins"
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

echo "==> Building Dev client with injected plugins"
"$ROOT_DIR/scripts/desktop/desktop-go.sh" build -tags dev,lithe_bundled_plugins -o "$BIN" ./cmd/lithe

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
