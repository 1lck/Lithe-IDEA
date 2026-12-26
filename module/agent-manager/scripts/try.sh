#!/usr/bin/env bash
# Runs the Lithe of this checkout with the packaged module installed, on user data of its own, so
# neither the installed Lithe nor the agents' real files are read or changed.
#
#   scripts/build/plugin.sh package
#   scripts/try.sh [PACKAGE_DIRECTORY...] [-- LITHE_ARGUMENTS...]
#
# Each further package directory is installed too, such as the build of an agent plugin. The data
# stays in .artifacts/try/home until that directory is removed.
set -euo pipefail

module=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd -P)
root=$(cd "$module/../.." && pwd -P)
lithe="$root/.artifacts/desktop/bin/lithe"
home="$module/.artifacts/try/home"
packages=("$module/dist/package")
while [[ $# -gt 0 && $1 != -- ]]; do packages+=("$(cd "$1" && pwd -P)"); shift; done
if [[ ${1:-} == -- ]]; then shift; fi

"$root/scripts/desktop/desktop-go.sh" build -o "$lithe" ./cmd/lithe
case $(uname) in
    Darwin) data="$home/Library/Application Support/Lithe Desktop" ;;
    *) data="$home/.config/Lithe Desktop" ;;
esac
mkdir -p "$data"
python3 - "$data" "${packages[@]}" <<'PY'
import json, shutil, sys
from pathlib import Path
data, packages = Path(sys.argv[1]), map(Path, sys.argv[2:])
state = data / 'plugin-state.json'
known = json.loads(state.read_text()) if state.exists() else {'schemaVersion': 1, 'plugins': {}}
for package in packages:
    manifest = json.loads((package / 'plugin.json').read_text())
    target = data / 'plugins' / manifest['id']
    shutil.rmtree(target, ignore_errors=True)
    shutil.copytree(package, target / manifest['version'])
    known['plugins'].setdefault(manifest['id'], {'pluginID': manifest['id'], 'enabled': True})
state.write_text(json.dumps(known))
PY
exec env -u CODEX_HOME -u CLAUDE_CONFIG_DIR HOME="$home" CFFIXED_USER_HOME="$home" XDG_CONFIG_HOME="$home/.config" \
    XDG_CACHE_HOME="$home/.cache" ZDOTDIR="$home" LITHE_SANDBOX_PROFILE="$home" "$lithe" "$@"
