#!/usr/bin/env bash
# Packages the Viva desktop client for the host OS:
#
# Usage: scripts/desktop/package-desktop.sh [--arch arm64|amd64] [--format LIST] [--out DIR] [--no-sign|--ad-hoc-sign] [--stable|--autobuild|--sandbox-version X.Y.Z]
# --sandbox-version packages a local preview of that exact version, with a private manifest and build
# inputs, and records the program in sandbox.json; scripts/desktop/sandbox.mjs starts it.
#
# --stable packages the stable release, which shows the plain version and updates from the stable
# channel; without it the client shows the version as a preview. Only the Desktop Release passes it
# (scripts/ci/desktop-release). --autobuild packages the daily AutoBuild, which updates from the
# AutoBuild channel (scripts/ci/desktop-autobuild). A package with neither, a local one, has no
# channel and never replaces itself.
#
# The channel, the build time (LITHE_BUILD_TIME, RFC 3339 UTC, else now), the commit
# (LITHE_BUILD_COMMIT, else git HEAD) and the feed keys (LITHE_UPDATE_PUBLIC_KEYS, public keys
# from 'viva update-keygen' separated by commas) go into a generated Go file. A build without keys
# cannot check a feed, so it does not update either.
#
# The Linux builds of the remote workspace server are embedded too (desktop/internal/remoteserver).
# They come from LITHE_REMOTE_SERVER_STAGE, a stage of scripts/desktop/build-remote-server.sh that
# CI built once and every release package downloads, which must come from the pinned core; without
# it this script runs build-remote-server.sh, so a local package embeds the core it links.
#
# --ad-hoc-sign seals a macOS bundle without a Developer ID; it does not satisfy Gatekeeper.
# Viva builds the program from desktop/viva.toml, embeds that manifest and applies Windows
# resources and signing. It must receive desktop-go.sh's cgo environment so the packaged client
# links the staged core. The output defaults to dist/desktop/<os>-<arch>/; only the exact package
# names for this version, OS and architecture are replaced.
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd -P)"

GOOS="$(go env GOOS)"
GOHOSTOS="$(go env GOHOSTOS)"
if [[ "$GOOS" != "$GOHOSTOS" ]]; then
    printf '%s\n' "Packaging requires the host GOOS: GOOS=$GOOS but the Go host is $GOHOSTOS." >&2
    exit 2
fi
ARCH="${GOARCH:-$(go env GOARCH)}"
FORMATS=""
OUT_DIR=""
SIGN_ARGS=()
STABLE=0
CHANNEL=""
SANDBOX_VERSION=""
SKIP_FILE_ASSOCIATIONS_CHECK="${LITHE_SKIP_FILE_ASSOCIATIONS_CHECK:-0}"
while [[ $# -gt 0 ]]; do
    case "$1" in
        --arch)
            if [[ $# -lt 2 ]]; then
                printf '%s\n' '--arch requires arm64 or amd64.' >&2
                exit 2
            fi
            ARCH="$2"
            shift 2
            ;;
        --format)
            if [[ $# -lt 2 ]]; then
                printf '%s\n' '--format requires a comma-separated format list.' >&2
                exit 2
            fi
            FORMATS="$2"
            shift 2
            ;;
        --out)
            if [[ $# -lt 2 ]]; then
                printf '%s\n' '--out requires a directory.' >&2
                exit 2
            fi
            OUT_DIR="$2"
            shift 2
            ;;
        --no-sign) SIGN_ARGS=(--no-sign); shift ;;
        --ad-hoc-sign) SIGN_ARGS=(--sign-identity -); shift ;;
        --sandbox-version)
            if [[ ! "${2:-}" =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]]; then
                echo 'Sandbox version must be MAJOR.MINOR.PATCH, e.g. make sandbox version=0.8.33' >&2
                exit 2
            fi
            SANDBOX_VERSION="$2"
            shift 2
            ;;
        --stable) STABLE=1; shift ;;
        --autobuild) CHANNEL=autobuild; shift ;;
        --skip-file-associations-check) SKIP_FILE_ASSOCIATIONS_CHECK=1; shift ;;
        *)
            printf '%s\n' "Usage: $0 [--arch arm64|amd64] [--format LIST] [--out DIR] [--no-sign|--ad-hoc-sign] [--stable|--autobuild|--sandbox-version X.Y.Z] [--skip-file-associations-check]" >&2
            exit 2
            ;;
    esac
done

if [[ "$STABLE" == 1 ]]; then
    if [[ -n "$CHANNEL" ]]; then
        printf '%s\n' '--stable and --autobuild name different channels; pass one.' >&2
        exit 2
    fi
    CHANNEL=stable
fi

if [[ -n "$SANDBOX_VERSION" ]]; then
    if [[ -n "$CHANNEL" || -n "$OUT_DIR" || ${#SIGN_ARGS[@]} -ne 0 || -n "$FORMATS" ]]; then
        echo 'Sandbox packaging chooses its own output, format and signing and cannot use a release channel.' >&2
        exit 2
    fi
    OUT_DIR="$ROOT_DIR/.artifacts/desktop/sandbox/$SANDBOX_VERSION/$GOOS-$ARCH"
    case "$GOOS" in
        darwin) FORMATS=app; SIGN_ARGS=(--sign-identity -) ;;
        windows) FORMATS=zip ;;
        linux) FORMATS=tar.gz ;;
        *) echo "Unsupported sandbox host: $GOOS" >&2; exit 2 ;;
    esac
    unset LITHE_UPDATE_PUBLIC_KEYS
    SKIP_FILE_ASSOCIATIONS_CHECK=0
fi

BUILD_TIME="${LITHE_BUILD_TIME:-$(date -u '+%Y-%m-%dT%H:%M:%SZ')}"
if [[ ! "$BUILD_TIME" =~ ^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}Z$ ]]; then
    printf '%s\n' "LITHE_BUILD_TIME must be an RFC 3339 UTC time such as 2026-11-16T10:00:00Z, not $BUILD_TIME." >&2
    exit 2
fi
BUILD_COMMIT="${LITHE_BUILD_COMMIT:-$(git -C "$ROOT_DIR" rev-parse HEAD 2>/dev/null || true)}"
if [[ -n "$BUILD_COMMIT" && ! "$BUILD_COMMIT" =~ ^[0-9a-f]{7,64}$ ]]; then
    printf '%s\n' "LITHE_BUILD_COMMIT must be a hexadecimal Git commit, not $BUILD_COMMIT." >&2
    exit 2
fi
UPDATE_KEYS="$(printf '%s' "${LITHE_UPDATE_PUBLIC_KEYS:-}" | tr -d '[:space:]')"
if [[ ! "$UPDATE_KEYS" =~ ^[A-Za-z0-9+/=,]*$ ]]; then
    printf '%s\n' 'LITHE_UPDATE_PUBLIC_KEYS must be base64 or hexadecimal public keys separated by commas.' >&2
    exit 2
fi
if [[ -n "$CHANNEL" && -z "$UPDATE_KEYS" ]]; then
    printf '%s\n' "warning: LITHE_UPDATE_PUBLIC_KEYS is empty, so this $CHANNEL package cannot check its feed and will not update." >&2
fi

case "$ARCH" in
    arm64|amd64) ;;
    *) printf '%s\n' "--arch must be arm64 or amd64, not $ARCH." >&2; exit 2 ;;
esac
if [[ "$GOOS" == "windows" && "$ARCH" != "amd64" ]]; then
    printf '%s\n' 'Windows packaging supports amd64 only.' >&2
    exit 2
fi

if [[ -z "$FORMATS" ]]; then
    FORMATS="$(node "$ROOT_DIR/scripts/ci/common/desktop-packages.mjs" formats "$GOOS" "$ARCH")"
fi

MANIFEST="$ROOT_DIR/desktop/viva.toml"
# Refuse stale native declarations before signing. The same Core projection feeds
# Settings; runtime registration never rewrites the signed bundle or installer.
# Cross-architecture CI lanes may pass --skip-file-associations-check (or
# LITHE_SKIP_FILE_ASSOCIATIONS_CHECK=1) so they do not compile a second host-arch
# release Core when native-arch lanes of the same run already verify viva.toml.
if [[ "$SKIP_FILE_ASSOCIATIONS_CHECK" != 1 ]]; then
    LITHE_DESKTOP_CORE_PROFILE=release "$ROOT_DIR/scripts/desktop/generate-file-associations.sh" --check
fi
VERSION="$(awk '
    /^\[app\][[:space:]]*$/ { in_app = 1; next }
    /^\[/ { in_app = 0 }
    in_app && /^version[[:space:]]*=[[:space:]]*"[0-9]+\.[0-9]+\.[0-9]+"[[:space:]]*$/ {
        sub(/^version[[:space:]]*=[[:space:]]*"/, "")
        sub(/"[[:space:]]*$/, "")
        print
        exit
    }
' "$MANIFEST")"
if [[ -z "$VERSION" ]]; then
    printf '%s\n' "$MANIFEST has no [app] version line of the form version = \"MAJOR.MINOR.PATCH\"." >&2
    exit 1
fi

if [[ -z "$OUT_DIR" ]]; then
    OUT_DIR="$ROOT_DIR/dist/desktop/$GOOS-$ARCH"
fi
mkdir -p "$OUT_DIR"
OUT_DIR="$(cd "$OUT_DIR" && pwd -P)"

VERSION_ARGS=()
if [[ -n "$SANDBOX_VERSION" ]]; then
    VERSION="$SANDBOX_VERSION"
    VERSION_ARGS=(--app-version "$VERSION")
elif [[ "$CHANNEL" == autobuild ]]; then
    case "${LITHE_AUTOBUILD_VERSION:-}" in
        "$VERSION"-autobuild.*) VERSION="$LITHE_AUTOBUILD_VERSION" ;;
        *) echo 'AutoBuild needs a full prerelease version matching desktop/viva.toml.' >&2; exit 2 ;;
    esac
    VERSION_ARGS=(--app-version "$VERSION")
fi

# The viva tool comes from the fork desktop/go.mod pins (scripts/desktop/build-viva-tool.sh).
VIVA_BIN="$("$ROOT_DIR/scripts/desktop/build-viva-tool.sh")"

PACKAGE_NAMES="$(node "$ROOT_DIR/scripts/ci/common/desktop-packages.mjs" names "$VERSION" "$GOOS" "$ARCH")"
while IFS= read -r package; do
    rm -f -- "$OUT_DIR/$package" "$OUT_DIR/$package.sha256"
done <<< "$PACKAGE_NAMES"
VIVA_OUT="$OUT_DIR"
if [[ "$GOOS" == darwin ]]; then
    VIVA_OUT="$OUT_DIR/Lithe Desktop.app"
    rm -rf -- "$VIVA_OUT"
fi

# The IDE API helper is embedded into the packaged Go binary under the lithe_bundled_helper
# build tag; the generated file is build input of this run only and never tracked. The client
# installs that copy under its application-data directory at first use, so the app bundle gets
# no extra executable and the client never reads its own installation for it. desktop-go.sh maps
# GOOS and ARCH to the core target, so the helper matches the package (the GNU target on Windows,
# x86_64 for an amd64 macOS package built on arm64) rather than the rustc host default.
HELPER_STAGE="$(GOARCH="$ARCH" LITHE_DESKTOP_CORE_PROFILE=release \
    "$ROOT_DIR/scripts/desktop/desktop-go.sh" --print-core-stage)"
HELPER_NAME="lithe-mcp"
if [[ "$GOOS" == "windows" ]]; then
    HELPER_NAME="lithe-mcp.exe"
fi
HELPER_SOURCE="$HELPER_STAGE/bin/$HELPER_NAME"
if [[ ! -f "$HELPER_SOURCE" ]]; then
    printf '%s\n' "The staged lithe-mcp helper is missing at $HELPER_SOURCE." >&2
    exit 1
fi

# The remote workspace server is embedded under the lithe_bundled_remote_server build tag: the
# manifest of build-remote-server.sh, and each build it lists as <target>.bin. The client checks
# every build against that manifest before Core uploads it to a host (#2231, S17), so both must be
# part of the signed executable. A stage that CI passes must come from a clean checkout of the core
# this package links, so the server and the client it is embedded in carry one Core revision; a
# local one is built here from that same core, so nothing is required of it.
SERVER_REVISION_ARGS=()
if [[ -n "${LITHE_REMOTE_SERVER_STAGE:-}" ]]; then
    SERVER_STAGE="$(cd "$LITHE_REMOTE_SERVER_STAGE" && pwd -P)"
    # The stage the helper comes from records the revision this package links, which follows the
    # latest Core main unless the run pins one (build-desktop-core.sh). Requiring the pin here would
    # reject the server builds of a run that followed it.
    SERVER_CORE_REVISION="$(sed -n 's/^core-revision=\([0-9a-f]\{40\}\)$/\1/p' "$HELPER_STAGE/identity.txt" 2>/dev/null || true)"
    if [[ -n "$SERVER_CORE_REVISION" ]]; then
        SERVER_REVISION_ARGS=(--require-revision "$SERVER_CORE_REVISION")
    else
        # A stage with no identity to read, such as one an interrupted run left, must prove the pin.
        SERVER_REVISION_ARGS=(--require-pinned)
    fi
else
    SERVER_STAGE="$("$ROOT_DIR/scripts/desktop/build-remote-server.sh")"
fi
node "$ROOT_DIR/scripts/desktop/verify/verify-remote-server-artifacts.mjs" --stage "$SERVER_STAGE" \
    "${SERVER_REVISION_ARGS[@]+"${SERVER_REVISION_ARGS[@]}"}"

DESKTOP="$ROOT_DIR/desktop"
if [[ -n "$SANDBOX_VERSION" ]]; then
    # Viva reads the manifest from its Go module. Stage both together so the signed app has a
    # separate identity, claims no files or lithe:// links, and never shares generated inputs.
    DESKTOP="$(mktemp -d "$OUT_DIR/source.XXXXXXXX")"
    trap 'rm -rf -- "$DESKTOP"' EXIT
    cp -R "$ROOT_DIR/desktop/"{go.mod,go.sum,*.go,assets,cmd,internal} "$DESKTOP/"
    awk -v version="$VERSION" '
        /^\[app\]$/ { app = 1 }
        /^\[\[app.file_types\]\]$/ { types = 1; app = 0 }
        /^\[[a-z]+\]$/ { types = 0 }
        types || (app && /^url_schemes =/) { next }
        app && /^id =/ { print "id = \"app.lithe.viva.sandbox\""; id = 1; next }
        app && /^version =/ { print "version = \"" version "\""; next }
        { print }
        END { if (!id) exit 1 }
    ' "$MANIFEST" > "$DESKTOP/viva.toml"
fi
EMBED_FILE="$DESKTOP/internal/idehelp/lithe-mcp.bin"
PACKAGE_INFO_FILE="$DESKTOP/internal/buildinfo/package_info.go"
SERVER_EMBED_DIR="$DESKTOP/internal/remoteserver"
PLUGIN_INPUTS="$DESKTOP/internal/pluginservice/bundled"
PLUGIN_TAG=""
PLUGIN_STAGE=""
PLUGIN_ARGS=()
VIVA_FORMATS="$FORMATS"
# Every generated file is removed when packaging ends, also after a failed copy; *.bin of the server
# directory is only ever generated here, so a build an interrupted run left is never embedded.
remove_generated() {
    if [[ -n "$PLUGIN_STAGE" ]]; then
        rm -rf -- "$PLUGIN_STAGE"
    fi
    if [[ -n "$PLUGIN_TAG" ]]; then
        rm -rf -- "$PLUGIN_INPUTS"
    fi
    rm -f -- "$EMBED_FILE" "$PACKAGE_INFO_FILE" "$SERVER_EMBED_DIR/remote-server-manifest.json" \
        "$SERVER_EMBED_DIR"/*.bin
}
trap 'remove_generated; if [[ -n "$SANDBOX_VERSION" ]]; then rm -rf -- "$DESKTOP"; fi' EXIT
remove_generated
# Only the packager reads the module catalog and signed build inputs.
CATALOG="${LITHE_OFFICIAL_PLUGINS:-$ROOT_DIR/module/official-plugins.json}"
# A source checkout contains the catalog, not signed distribution artifacts.
if [[ -n "${LITHE_OFFICIAL_PLUGINS:-}${LITHE_OFFICIAL_PLUGIN_ROOT:-}" ]]; then
    # Resolve caller-relative inputs before desktop-go.sh switches to desktop/.
    if [[ -n "${LITHE_OFFICIAL_PLUGIN_ROOT:-}" ]]; then
        LITHE_OFFICIAL_PLUGIN_ROOT="$(cd "$LITHE_OFFICIAL_PLUGIN_ROOT" && pwd -P)"
        export LITHE_OFFICIAL_PLUGIN_ROOT
    fi
    if [[ -e "$PLUGIN_INPUTS" || -L "$PLUGIN_INPUTS" ]]; then
        echo "Refusing to replace existing distribution inputs: $PLUGIN_INPUTS" >&2
        exit 1
    fi
    CATALOG="$(cd "$(dirname "$CATALOG")" && pwd -P)/$(basename "$CATALOG")"
    PLUGIN_STAGE="$(mktemp -d "$OUT_DIR/.plugin-stage.XXXXXXXX")"
    SIDECARS="$PLUGIN_STAGE/lithe-plugins"
    # Listing icons come from the module sources even when the catalog and packages do not.
    GOARCH="$(go env GOHOSTARCH)" LITHE_CORE_TARGET="" LITHE_DESKTOP_CORE_PROFILE=release \
        LITHE_OFFICIAL_PLUGIN_ICON_ROOT="$ROOT_DIR/module" \
        "$ROOT_DIR/scripts/desktop/desktop-go.sh" run ./cmd/bundle-plugins "$CATALOG" "$GOOS-$ARCH" "$SIDECARS"
    # Keep archives outside the Go source tree even during compilation. An
    # update-only release still needs its pins even though it ships no ZIP.
    if [[ "$(cat "$SIDECARS/index.json")" != '[]' ]]; then
        mkdir "$PLUGIN_INPUTS"
        PLUGIN_TAG=,lithe_bundled_plugins
        mv "$SIDECARS/index.json" "$PLUGIN_INPUTS/"
    fi
    if compgen -G "$SIDECARS/*.zip" >/dev/null; then
        chmod 755 "$SIDECARS"
        chmod 644 "$SIDECARS"/*.zip
        case "$GOOS" in
            windows)
                for archive in "$SIDECARS"/*.zip; do
                    if command -v cygpath >/dev/null 2>&1; then archive="$(cygpath -m "$archive")"; fi
                    PLUGIN_ARGS+=(--file "$archive=lithe-plugins/${archive##*/}")
                done
                ;;
            darwin)
                # Viva's DMG contains only the .app. Assemble the outer volume
                # separately, never change an already signed or notarized image.
                if [[ ",$FORMATS," == *,dmg,* ]]; then
                    if [[ ${#SIGN_ARGS[@]} == 0 && -n "${APPLE_SIGNING_IDENTITY:-}${APPLE_CERTIFICATE:-}" ]]; then
                        echo 'Developer ID DMG sidecars require Viva support before signing; use --format app,zip.' >&2
                        exit 1
                    fi
                    VIVA_FORMATS=app
                    if [[ ",$FORMATS," == *,zip,* ]]; then VIVA_FORMATS=app,zip; fi
                fi
                ;;
            linux)
                if [[ "$FORMATS" != tar.gz ]]; then
                    echo 'Plugin sidecars require a portable --format tar.gz; Viva cannot add them to deb/rpm.' >&2
                    exit 1
                fi
                ;;
        esac
    fi
fi
mkdir -p "$(dirname "$EMBED_FILE")" "$SERVER_EMBED_DIR"
cp -- "$HELPER_SOURCE" "$EMBED_FILE"
# The builds are copied from bytes checked once more against the manifest, so a stage that changed
# after the check above is refused here rather than by the client. The check above accepted exactly
# the targets of the verify script, each at <target>/lithe-remote-server.
# shellcheck disable=SC2016 # JavaScript source: the shell must not expand its ${...} templates.
node -e '
const { createHash } = require("node:crypto");
const fs = require("node:fs");
const path = require("node:path");
const [stage, embed] = process.argv.slice(1);
const manifest = fs.readFileSync(path.join(stage, "remote-server-manifest.json"));
for (const artifact of JSON.parse(manifest).artifacts) {
  const build = fs.readFileSync(path.join(stage, artifact.target, "lithe-remote-server"));
  const sha256 = createHash("sha256").update(build).digest("hex");
  if (build.length !== artifact.size || sha256 !== artifact.sha256) {
    console.error(`The staged ${artifact.target} server changed after it was checked.`);
    process.exit(1);
  }
  fs.writeFileSync(path.join(embed, `${artifact.target}.bin`), build);
}
fs.writeFileSync(path.join(embed, "remote-server-manifest.json"), manifest);
' "$SERVER_STAGE" "$SERVER_EMBED_DIR"

# viva package links with fixed flags, so the build's channel, time, commit and feed keys reach
# internal/buildinfo as a generated file under the lithe_package_info build tag instead of -X. Like
# the helper it is build input of this run only, Git-ignored, and removed when packaging ends. Each
# value was checked above to hold no character a Go string would need escaped.
{
    printf '%s\n' '// Code generated by scripts/desktop/package-desktop.sh. DO NOT EDIT.' ''
    printf '%s\n' '//go:build lithe_package_info' '' 'package buildinfo' '' 'func init() {'
    printf '\tPackageVersion = "%s"\n' "$VERSION"
    printf '\tChannel = "%s"\n' "$CHANNEL"
    printf '\tBuildTime = "%s"\n' "$BUILD_TIME"
    printf '\tCommit = "%s"\n' "$BUILD_COMMIT"
    printf '\tUpdatePublicKeys = "%s"\n' "$UPDATE_KEYS"
    printf '%s\n' '}'
} > "$PACKAGE_INFO_FILE"

# The macOS client's fonts (desktop/internal/bundledfont/fonts, tracked in Git) are compiled into the
# executable under the lithe_bundled_fonts build tag, so the app bundle gets no font files and the
# client never reads its own installation for them. Other platforms ignore the tag.
BUILD_TAGS="lithe_bundled_helper,lithe_bundled_fonts,lithe_bundled_remote_server,lithe_package_info$PLUGIN_TAG"
# --stable, which only the Desktop Release passes for the commit of its desktop-v<version> tag, adds
# the lithe_stable build tag: the client then shows the plain version. Any other package, the daily
# AutoBuild or a local one, shows the version as a preview.
if [[ "$STABLE" == 1 ]]; then
    BUILD_TAGS="$BUILD_TAGS,lithe_stable"
    printf '%s\n' "Packaging the stable release $VERSION."
else
    printf '%s\n' "Packaging a preview of $VERSION${CHANNEL:+ for the $CHANNEL channel}."
fi
# Every target links Rust Core; Viva's pure-Go Linux/Windows default would omit its C ABI bridge.
GOARCH="$ARCH" LITHE_DESKTOP_CORE_PROFILE=release \
    "$ROOT_DIR/scripts/desktop/desktop-go.sh" --exec "$VIVA_BIN" package \
    --target "$GOOS" --arch "$ARCH" --format "$VIVA_FORMATS" -o "$VIVA_OUT" \
    -C "$DESKTOP" \
    "${VERSION_ARGS[@]+"${VERSION_ARGS[@]}"}" \
    --cgo \
    -tags "$BUILD_TAGS" \
    "${PLUGIN_ARGS[@]+"${PLUGIN_ARGS[@]}"}" \
    "${SIGN_ARGS[@]+"${SIGN_ARGS[@]}"}"
if [[ -n "$PLUGIN_TAG" ]] && compgen -G "$SIDECARS/*.zip" >/dev/null; then
    stem="lithe-$VERSION-$GOOS-$ARCH"
    case "$GOOS" in
        darwin)
            if [[ ",$FORMATS," == *,zip,* ]]; then
                (cd "$PLUGIN_STAGE" && zip -q -0 "$OUT_DIR/$stem.zip" lithe-plugins/*.zip)
            fi
            if [[ ",$FORMATS," == *,dmg,* ]]; then
                # Only the app and its external sidecars enter the image.
                cp -R "$VIVA_OUT" "$PLUGIN_STAGE/"
                ln -s /Applications "$PLUGIN_STAGE/Applications"
                hdiutil create -volname 'Lithe Desktop' -srcfolder "$PLUGIN_STAGE" -format UDZO "$OUT_DIR/$stem.dmg"
                if [[ "${SIGN_ARGS[0]:-}" == --sign-identity ]]; then
                    codesign --force --sign - "$OUT_DIR/$stem.dmg"
                fi
            fi
            # Local app-only builds, including the sandbox, use the same layout.
            if [[ -L "$OUT_DIR/lithe-plugins" ]]; then
                echo 'Refusing to write through a plugin sidecar directory symlink.' >&2
                exit 1
            fi
            mkdir -p "$OUT_DIR/lithe-plugins"
            mv "$SIDECARS"/*.zip "$OUT_DIR/lithe-plugins/"
            ;;
        linux)
            tar -xzf "$OUT_DIR/$stem.tar.gz" -C "$PLUGIN_STAGE"
            mv "$SIDECARS" "$PLUGIN_STAGE/$stem/"
            tar -czf "$PLUGIN_STAGE/$stem.tar.gz" -C "$PLUGIN_STAGE" "$stem"
            mv "$PLUGIN_STAGE/$stem.tar.gz" "$OUT_DIR/"
            ;;
    esac
fi
printf '%s\n' "$OUT_DIR"

if [[ -n "$SANDBOX_VERSION" ]]; then
    remove_generated
    rm -rf -- "$DESKTOP"
    trap - EXIT
    stem="lithe-$VERSION-$GOOS-$ARCH"
    case "$GOOS" in
        darwin)
            codesign --verify --deep --strict "$VIVA_OUT"
            program="$VIVA_OUT/Contents/MacOS/lithe"
            ;;
        windows)
            unzip -oq "$OUT_DIR/$stem.zip" -d "$OUT_DIR/app"
            program="$OUT_DIR/app/lithe.exe"
            ;;
        linux)
            tar -xzf "$OUT_DIR/$stem.tar.gz" -C "$OUT_DIR"
            program="$OUT_DIR/$stem/lithe"
            ;;
    esac

    # scripts/desktop/sandbox.mjs starts the program with its own user data and network.
    if [[ "$GOOS" == windows ]]; then
        program="$(cygpath -m "$program")"
    fi
    node -e 'require("fs").writeFileSync(process.argv[1], JSON.stringify({ version: process.argv[2], program: process.argv[3] }, null, 2) + "\n")' \
        "$OUT_DIR/sandbox.json" "$VERSION" "$program"
fi
