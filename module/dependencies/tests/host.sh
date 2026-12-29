#!/usr/bin/env bash
# Exercise the actual desktop plugin service with a private installation root.
set -euo pipefail
module=$(cd "$(dirname "$0")/.." && pwd -P)
repo=$(cd "${1:?Pass a Lithe-IDEA source checkout}" && pwd -P)
: "${LITHE_CORE_RUST_DIR:?Set the path to the pinned Lithe-core-rust checkout}"
export LITHE_CORE_RUST_DIR LITHE_HOST_DIR="$repo"
cd "$repo"
if [[ $(go env GOOS)-$(go env GOARCH) != darwin-arm64 ]]; then
  echo 'This development catalog targets darwin-arm64.' >&2
  exit 2
fi
stage=$(mktemp -d "$module/dist/e2e.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
make -C "$module" check FIXTURE_BIN="$stage/fixture-backend"
export LITHE_TEST_DEPENDENCY_PROVIDER="$stage/fixture-backend"
mkdir -p "$stage/inputs/dependencies/dist"
cp -R "$module/dist/package" "$stage/inputs/dependencies/dist/package"
keys=$(cd desktop && go run ./cmd/dev-sign-plugin "$stage/inputs/dependencies/dist/package")
LITHE_OFFICIAL_PLUGIN_ROOT="$stage/inputs" LITHE_PLUGIN_PUBLISHER_KEYS="$keys" \
  ./scripts/desktop/desktop-go.sh run ./cmd/bundle-plugins "$module/tests/catalog.json" darwin-arm64 "$stage/bundles"
unset keys
# Go test overlays a single plugin-owned assertion file; do not patch the host checkout.
python3 -c 'import json,sys; print(json.dumps({"Replace":{sys.argv[1]:sys.argv[2]}}))' \
  "$repo/desktop/internal/pluginservice/dependency_module_e2e_test.go" \
  "$module/tests/host_test.go.in" > "$stage/overlay.json"
LITHE_TEST_MODULE_BUNDLE="$stage/bundles" ./scripts/desktop/desktop-go.sh test \
  -tags=vivahead,capi_cgo,dev -overlay="$stage/overlay.json" -timeout=150s -count="${LITHE_DEPENDENCIES_REPEAT:-1}" -v ./internal/pluginservice -run '^TestDependencyModuleLifecycle$' \
  | tee "$stage/test.log"
grep -q '^--- PASS: TestDependencyModuleLifecycle ' "$stage/test.log"
