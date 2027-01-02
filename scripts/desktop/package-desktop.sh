#!/usr/bin/env bash
# Packages the Viva desktop client natively or with an explicit cross target.
#
# Usage: scripts/desktop/package-desktop.sh [--target darwin|linux|windows] [--arch arm64|amd64] [--format LIST] [--out DIR] [--no-sign|--ad-hoc-sign] [--stable|--autobuild|--sandbox-version X.Y.Z]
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

# Until the module is released on every target, only the explicit Dev build may
# disable the built-in implementation. Never ship a client with neither one.
if [[ "${LITHE_DESKTOP_NO_BUILTIN_AI:-0}" != 0 ]]; then
    echo 'LITHE_DESKTOP_NO_BUILTIN_AI is development-only; use make build-removable-ai.' >&2
    exit 2
fi

GOOS="$(go env GOOS)"
GOHOSTOS="$(go env GOHOSTOS)"
if [[ "$GOOS" != "$GOHOSTOS" ]]; then
    printf '%s\n' "Packaging requires the host GOOS: GOOS=$GOOS but the Go host is $GOHOSTOS." >&2
    exit 2
fi
TARGET_OS="$GOHOSTOS"
TARGET_ARGS=()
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
        --target)
            case "${2:-}" in
                darwin|linux|windows) TARGET_OS="$2" ;;
                *) echo '--target requires darwin, linux or windows.' >&2; exit 2 ;;
            esac
            TARGET_ARGS=(--target "$TARGET_OS")
            shift 2
            ;;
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
            printf '%s\n' "Usage: $0 [--target darwin|linux|windows] [--arch arm64|amd64] [--format LIST] [--out DIR] [--no-sign|--ad-hoc-sign] [--stable|--autobuild|--sandbox-version X.Y.Z] [--skip-file-associations-check]" >&2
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

if [[ ${#TARGET_ARGS[@]} -gt 0 ]]; then
    if [[ "$GOHOSTOS" == windows || ( "$CHANNEL" == autobuild && "$GOHOSTOS" != linux ) || -n "$SANDBOX_VERSION" ]]; then
        echo 'Cross-packaging supports previews and stable packages on macOS or Linux, and AutoBuild on Linux.' >&2
        exit 2
    fi
fi
if [[ "$FORMATS" == binary ]]; then
    if [[ "$GOHOSTOS:$TARGET_OS" != linux:darwin || -n "$CHANNEL" || ${#SIGN_ARGS[@]} -gt 0 ]]; then
        echo '--format binary is a Linux to macOS preview executable. Use app,zip,dmg for signing or release builds.' >&2
        exit 2
    fi
fi

if [[ -n "$SANDBOX_VERSION" ]]; then
    if [[ -n "$CHANNEL" || -n "$OUT_DIR" || ${#SIGN_ARGS[@]} -ne 0 || -n "$FORMATS" ]]; then
        echo 'Sandbox packaging chooses its own output, format and signing and cannot use a release channel.' >&2
        exit 2
    fi
    OUT_DIR="$ROOT_DIR/.artifacts/desktop/sandbox/$SANDBOX_VERSION/$TARGET_OS-$ARCH"
    case "$TARGET_OS" in
        darwin) FORMATS=app; SIGN_ARGS=(--sign-identity -) ;;
        windows) FORMATS=zip ;;
        linux) FORMATS=tar.gz ;;
        *) echo "Unsupported sandbox host: $TARGET_OS" >&2; exit 2 ;;
    esac
    unset LITHE_UPDATE_PUBLIC_KEYS
    SKIP_FILE_ASSOCIATIONS_CHECK=0
fi

if [[ -n "$CHANNEL" && -z "${LITHE_OFFICIAL_PLUGIN_ROOT:-}${LITHE_OFFICIAL_PLUGINS:-}" ]]; then
    echo "Missing signed plugin inputs for $CHANNEL; refusing to ship a plain client." >&2
    exit 2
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
if [[ "$TARGET_OS" == "windows" && "$ARCH" != "amd64" ]]; then
    printf '%s\n' 'Windows packaging supports amd64 only.' >&2
    exit 2
fi

if [[ -z "$FORMATS" ]]; then
    FORMATS="$(node "$ROOT_DIR/scripts/ci/common/desktop-packages.mjs" formats "$TARGET_OS" "$ARCH")"
fi
if [[ ${#TARGET_ARGS[@]} -gt 0 && "$TARGET_OS:$ARCH" == linux:arm64 ]]; then
    echo 'Zig omits the Cortex-A53 erratum 843419 linker workaround. Use the native Linux ARM64 build for affected CPUs.' >&2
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
    OUT_DIR="$ROOT_DIR/dist/desktop/$TARGET_OS-$ARCH"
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

if [[ "$GOHOSTOS:$TARGET_OS" == linux:darwin ]]; then
    if [[ ! "$FORMATS" =~ ^(binary|(app|zip|dmg)(,(app|zip|dmg))*)$ ]]; then
        echo 'Expected app, zip, dmg or a standalone binary for macOS.' >&2
        exit 2
    fi
else
    VIVA_BIN="$("$ROOT_DIR/scripts/desktop/build-viva-tool.sh")"
    PACKAGE_NAMES="$(node "$ROOT_DIR/scripts/ci/common/desktop-packages.mjs" names "$VERSION" "$TARGET_OS" "$ARCH")"
    while IFS= read -r package; do
        rm -f -- "$OUT_DIR/$package" "$OUT_DIR/$package.sha256"
    done <<< "$PACKAGE_NAMES"
    VIVA_OUT="$OUT_DIR"
    if [[ "$TARGET_OS" == darwin ]]; then
        VIVA_OUT="$OUT_DIR/Lithe Desktop.app"
        rm -rf -- "$VIVA_OUT"
    fi
fi

# The IDE API helper is embedded into the packaged Go binary under the lithe_bundled_helper
# build tag; the generated file is build input of this run only and never tracked. The client
# installs that copy under its application-data directory at first use, so the app bundle gets
# no extra executable and the client never reads its own installation for it. desktop-go.sh maps
# TARGET_OS and ARCH to the core target, so the helper matches the package (the GNU target on Windows,
# x86_64 for an amd64 macOS package built on arm64) rather than the rustc host default.
HELPER_STAGE="$(GOARCH="$ARCH" LITHE_DESKTOP_CORE_PROFILE=release \
    "$ROOT_DIR/scripts/desktop/desktop-go.sh" "${TARGET_ARGS[@]+"${TARGET_ARGS[@]}"}" --print-core-stage)"
HELPER_NAME="lithe-mcp"
if [[ "$TARGET_OS" == "windows" ]]; then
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
    cp -R "$ROOT_DIR/desktop/"{go.mod,go.sum,*.go,entitlements.macos.plist,assets,cmd,internal} "$DESKTOP/"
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
MAC_STAGE=""
# Every generated file is removed when packaging ends, also after a failed copy; *.bin of the server
# directory is only ever generated here, so a build an interrupted run left is never embedded.
remove_generated() {
    if [[ -n "$MAC_STAGE" ]]; then
        rm -rf -- "$MAC_STAGE"
    fi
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
    # Listing icons come from the module sources even when the catalog and packages do not.
    GOARCH="$(go env GOHOSTARCH)" LITHE_CORE_TARGET="" LITHE_DESKTOP_CORE_PROFILE=release \
        LITHE_OFFICIAL_PLUGIN_ICON_ROOT="$ROOT_DIR/module" \
        "$ROOT_DIR/scripts/desktop/desktop-go.sh" run ./cmd/bundle-plugins "$CATALOG" "$TARGET_OS-$ARCH" "$PLUGIN_STAGE/bundled"
    # The program embeds the pins and the archives (internal/pluginservice/bundled_embed.go), so
    # every format and every update carries them. An update-only release has pins and no archive.
    PLUGIN_INDEX="$(cat "$PLUGIN_STAGE/bundled/index.json")"
    if [[ -n "$CHANNEL" && ( -z "$PLUGIN_INDEX" || "$PLUGIN_INDEX" == '[]' ) ]]; then
        echo "No reviewed plugin inputs for $TARGET_OS-$ARCH on $CHANNEL." >&2
        exit 1
    fi
    if [[ "$PLUGIN_INDEX" != '[]' ]]; then
        PLUGIN_TAG=,lithe_bundled_plugins
        mv "$PLUGIN_STAGE/bundled" "$PLUGIN_INPUTS"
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
# Viva's CLI requires a Darwin host. Reuse its portable bundle writer after the
# final Go link so the signature covers the final Mach-O UUID and resources.
if [[ "$GOHOSTOS:$TARGET_OS" == linux:darwin ]]; then
    MAC_STAGE="$(mktemp -d "$OUT_DIR/.mac-build.XXXXXXXX")"
    GOARCH="$ARCH" LITHE_DESKTOP_CORE_PROFILE=release \
        "$ROOT_DIR/scripts/desktop/desktop-go.sh" --target darwin build -trimpath -ldflags '-s -w -buildid=' \
        -tags "$BUILD_TAGS" -o "$MAC_STAGE/lithe" ./cmd/lithe
    if [[ "$FORMATS" == binary ]]; then
        mv -f -- "$MAC_STAGE/lithe" "$OUT_DIR/lithe"
        printf '%s\n' "$OUT_DIR/lithe"
        exit 0
    fi
    LITHE_MAC_BUNDLE_VERSION="$VERSION" "$ROOT_DIR/scripts/desktop/package-mac-cross.sh" "$MAC_STAGE" "lithe-$VERSION-darwin-$ARCH" \
        "$FORMATS" "${SIGN_ARGS[@]+"${SIGN_ARGS[@]}"}"
    printf '%s\n' "$OUT_DIR"
    exit 0
fi
# Every target links Rust Core; Viva's pure-Go Linux/Windows default would omit its C ABI bridge.
GOARCH="$ARCH" LITHE_DESKTOP_CORE_PROFILE=release \
    "$ROOT_DIR/scripts/desktop/desktop-go.sh" "${TARGET_ARGS[@]+"${TARGET_ARGS[@]}"}" --exec "$VIVA_BIN" package \
    --target "$TARGET_OS" --arch "$ARCH" --format "$FORMATS" -o "$VIVA_OUT" \
    -C "$DESKTOP" \
    "${VERSION_ARGS[@]+"${VERSION_ARGS[@]}"}" \
    --cgo \
    -tags "$BUILD_TAGS" \
    "${SIGN_ARGS[@]+"${SIGN_ARGS[@]}"}"
if [[ ${#TARGET_ARGS[@]} -gt 0 && "$TARGET_OS" == linux && ",$FORMATS," == *,tar.gz,* ]]; then
    # Check the actual cgo link and the embedded helper against the same baseline as Release.
    (
        stem="lithe-$VERSION-linux-$ARCH"
        verified_program="$(mktemp "$OUT_DIR/.lithe-verify.XXXXXX")"
        trap 'rm -f -- "$verified_program"' EXIT
        tar -xOzf "$OUT_DIR/$stem.tar.gz" "$stem/lithe" > "$verified_program"
        node "$ROOT_DIR/scripts/desktop/verify/verify-linux-glibc.mjs" --max 2.28 --arch "$ARCH" \
            "$verified_program" "$HELPER_SOURCE"
    )
fi
printf '%s\n' "$OUT_DIR"

if [[ -n "$SANDBOX_VERSION" ]]; then
    remove_generated
    rm -rf -- "$DESKTOP"
    trap - EXIT
    stem="lithe-$VERSION-$TARGET_OS-$ARCH"
    case "$TARGET_OS" in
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
    if [[ "$TARGET_OS" == windows ]]; then
        program="$(cygpath -m "$program")"
    fi
    node -e 'require("fs").writeFileSync(process.argv[1], JSON.stringify({ version: process.argv[2], program: process.argv[3] }, null, 2) + "\n")' \
        "$OUT_DIR/sandbox.json" "$VERSION" "$program"
fi
