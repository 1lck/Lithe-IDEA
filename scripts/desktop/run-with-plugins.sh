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

GOOS="$(go env GOOS)"
GOARCH="$(go env GOARCH)"
TARGET="$GOOS-$GOARCH"
GOEXE="$(go env GOEXE)"
BIN_DIR="$ROOT_DIR/.artifacts/desktop/bin"
BIN="$BIN_DIR/lithe$GOEXE"
SIDECAR_DIR="$BIN_DIR/lithe-plugins"
PLUGIN_INPUTS="$DESKTOP_DIR/internal/pluginservice/bundled"

if [[ -e "$PLUGIN_INPUTS" || -L "$PLUGIN_INPUTS" ]]; then
    echo "Refusing to overwrite existing $PLUGIN_INPUTS" >&2
    exit 1
fi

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
ARCHIVES="$(python3 - "$CATALOG" "$ROOT_DIR/module" "$TARGET" "$FILTER_PLUGIN" "$SELECTED_CATALOG" <<'PY'
import json, os, sys
catalog_path, module_root, target, filt, out_path = sys.argv[1:]
if not os.path.exists(catalog_path):
    sys.exit(0)
data = json.load(open(catalog_path))
selected = []
for p in data.get("plugins", []):
    if p.get("target") and p["target"] != target:
        continue
    if not p.get("defaultBundled", False):
        continue
    rel = p.get("localArchive", "")
    mod_name = rel.split("/")[0] if rel else ""
    if filt and filt not in (p.get("id", ""), mod_name):
        continue
    mod_dir = os.path.join(module_root, mod_name)
    has_build = os.path.isfile(os.path.join(mod_dir, "Makefile")) or os.path.isfile(os.path.join(mod_dir, "scripts", "build", "plugin.sh"))
    if not has_build:
        continue
    selected.append(p)
if filt and not selected:
    sys.stderr.write(f"No matching registered module with build script for target {target} (filter={filt!r})\n")
    sys.exit(1)
if not selected:
    sys.exit(0)
json.dump({"schemaVersion": data.get("schemaVersion", 1), "plugins": selected}, open(out_path, "w"), indent=2)
for p in selected:
    print(p["localArchive"])
PY
)"

if [[ -z "$ARCHIVES" ]]; then
    echo "==> No registered modules for $TARGET; building plain Dev client"
    "$ROOT_DIR/scripts/desktop/desktop-go.sh" build -tags dev -o "$BIN" ./cmd/lithe
    if [[ "$BUILD_ONLY" -eq 1 ]]; then
        exit 0
    fi
    exec "$BIN"
fi

IS_CI=0
if [[ -n "${CI:-}" ]]; then
    IS_CI=1
fi

SIGN_DIRS=()
while IFS= read -r rel_archive; do
    [[ -n "$rel_archive" ]] || continue
    mod_name="${rel_archive%%/*}"
    mod_dir="$ROOT_DIR/module/$mod_name"
    if [[ "$IS_CI" -eq 1 ]]; then
        echo "==> [CI] Verifying & packaging module/$mod_name"
        if [[ -f "$mod_dir/Makefile" ]]; then
            make -C "$mod_dir" check
        else
            bash "$mod_dir/scripts/build/plugin.sh" check
        fi
    else
        echo "==> [dev] Packaging module/$mod_name (skipping CI checks)"
        if [[ -f "$mod_dir/Makefile" ]]; then
            make -C "$mod_dir" package
        else
            bash "$mod_dir/scripts/build/plugin.sh" package
        fi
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
done <<< "$ARCHIVES"

if [[ "$IS_CI" -eq 1 ]]; then
    if [[ -z "${LITHE_PLUGIN_PUBLISHER_KEYS:-}" ]]; then
        echo "CI requires LITHE_PLUGIN_PUBLISHER_KEYS and signed plugin packages (ephemeral dev signing is disabled in CI)." >&2
        exit 1
    fi
    PUBLISHER_KEYS="$LITHE_PLUGIN_PUBLISHER_KEYS"
else
    echo "==> [dev] Signing local plugin packages with ephemeral Ed25519 key"
    PUBLISHER_KEYS="$(cd "$DESKTOP_DIR" && go run ./cmd/dev-sign-plugin "${SIGN_DIRS[@]}")"
fi

echo "==> Staging bundled plugin index & sidecars"
SIDECARS="$STAGE/lithe-plugins"
LITHE_OFFICIAL_PLUGIN_ROOT="$INPUT_ROOT" \
LITHE_PLUGIN_PUBLISHER_KEYS="$PUBLISHER_KEYS" \
    "$ROOT_DIR/scripts/desktop/desktop-go.sh" run ./cmd/bundle-plugins "$SELECTED_CATALOG" "$TARGET" "$SIDECARS"

mkdir -p "$PLUGIN_INPUTS" "$BIN_DIR"
cp "$SIDECARS/index.json" "$PLUGIN_INPUTS/index.json"

echo "==> Building Dev client with injected plugins"
"$ROOT_DIR/scripts/desktop/desktop-go.sh" build -tags dev,lithe_bundled_plugins -o "$BIN" ./cmd/lithe

rm -rf -- "$SIDECAR_DIR"
mkdir -p "$SIDECAR_DIR"
cp "$SIDECARS"/*.zip "$SIDECAR_DIR/"

# Clean up generated embed files immediately before launching the app.
rm -rf -- "$PLUGIN_INPUTS"

echo "==> Injected plugins into $SIDECAR_DIR"
if [[ "$BUILD_ONLY" -eq 1 ]]; then
    exit 0
fi

exec "$BIN"
