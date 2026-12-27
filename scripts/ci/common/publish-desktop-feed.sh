#!/usr/bin/env bash
# Publish a signed desktop feed after its release already holds the verified packages.
# Usage: publish-desktop-feed.sh <stable|autobuild> <directory>
# RELEASE_TAG owns the archives and patches. desktop-update-feed owns the fixed JSON,
# signature and notes. Stable baselines live under desktop-vVERSION; AutoBuild baselines
# live under the rolling tag with their build version in each file name.
set -euo pipefail

FEED_NAME="${1:-}"
case "$FEED_NAME" in stable|autobuild) shift ;; *) echo 'Expected stable or autobuild' >&2; exit 2 ;; esac
if [[ $# -ne 1 || ! -d "$1" ]]; then
    printf '%s\n' "Usage: $0 <directory of packages>" >&2
    exit 2
fi
DIR="$1"
for name in GH_TOKEN GITHUB_REPOSITORY DESKTOP_VERSION RELEASE_TAG; do
    if [[ -z "${!name:-}" ]]; then
        printf '%s\n' "$name is not set." >&2
        exit 2
    fi
done
VERSION="$DESKTOP_VERSION"
if [[ "$FEED_NAME" == stable && ! "$VERSION" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
    printf '%s\n' "DESKTOP_VERSION must be MAJOR.MINOR.PATCH, not $VERSION." >&2
    exit 2
fi
SUMMARY="${GITHUB_STEP_SUMMARY:-/dev/null}"

# The key goes to viva feed and mirror-update-feed alone, not to gh, go or anything else this
# script starts.
SIGNING_KEY="${VIVA_UPDATE_KEY:-}"
unset VIVA_UPDATE_KEY
if [[ -z "$SIGNING_KEY" ]]; then
    printf '%s\n' "VIVA_UPDATE_KEY is not set; the $FEED_NAME update feed is not published." | tee -a "$SUMMARY"
    exit 0
fi

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/../../.." && pwd -P)"
FEED_TAG="desktop-update-feed"
NOTES_SOURCE="$ROOT_DIR/docs/releases/v$VERSION.md"
STATE="$ROOT_DIR/scripts/ci/desktop-autobuild/feed-state.mjs"
GH_NOTES="https://github.com/$GITHUB_REPOSITORY/releases/tag/$RELEASE_TAG"
CNB_NOTES="https://cnb.cool/${CNB_MIRROR_REPO:-lithe-idea/Lithe-IDEA}/-/releases/tag/$RELEASE_TAG"
if [[ "$FEED_NAME" == autobuild ]]; then
    NOTES_SOURCE="${AUTOBUILD_NOTES_OUT:?}"
    GH_NOTES="https://github.com/$GITHUB_REPOSITORY/commit/${SOURCE_SHA:?}"
    CNB_NOTES="$GH_NOTES"
fi
if [[ ! -s "$NOTES_SOURCE" ]]; then
    printf '%s\n' "$NOTES_SOURCE is missing; the update dialog shows it." >&2
    exit 1
fi
node "$ROOT_DIR/scripts/ci/common/desktop-packages.mjs" verify "$VERSION" "$DIR"

WORK="$(mktemp -d)"
trap 'rm -rf -- "$WORK"' EXIT
mkdir -p "$WORK/archives" "$WORK/previous" "$WORK/current" "$WORK/out"

digest() {
    if command -v sha256sum >/dev/null 2>&1; then
        sha256sum "$1" | cut -d ' ' -f 1
    else
        shasum -a 256 "$1" | cut -d ' ' -f 1
    fi
}

# This version's update archives; the updater does not install the dmg.
shopt -s nullglob
ARCHIVES=()
for path in "$DIR/lithe-$VERSION-darwin-"*.zip "$DIR/lithe-$VERSION-windows-"*-setup.exe \
    "$DIR/lithe-$VERSION-windows-"*.zip "$DIR/lithe-$VERSION-linux-"*.tar.gz; do
    cp -- "$path" "$WORK/archives/"
    ARCHIVES+=("$(basename "$path")")
done
shopt -u nullglob
if [[ ${#ARCHIVES[@]} -eq 0 ]]; then
    printf '%s\n' "$DIR holds no update archives of $VERSION." >&2
    exit 1
fi

# The feed published now, if any. An error other than a missing release fails the run rather
# than replacing a feed this run could not read.
FEED_RELEASE=false
CURRENT=""
if names="$(gh release view "$FEED_TAG" --repo "$GITHUB_REPOSITORY" --json assets --jq '.assets[].name' 2>"$WORK/view.err")"; then
    FEED_RELEASE=true
    if [[ "$FEED_NAME" == autobuild ]]; then
        CURRENT="$WORK/current/$FEED_NAME.json"
        node "$STATE" current "https://github.com/$GITHUB_REPOSITORY/releases/download" > "$CURRENT"
        if [[ ! -s "$CURRENT" ]]; then CURRENT=""; fi
    elif grep -qx "$FEED_NAME.json" <<< "$names"; then
        gh release download "$FEED_TAG" --repo "$GITHUB_REPOSITORY" --pattern "$FEED_NAME.json" --dir "$WORK/current"
        CURRENT="$WORK/current/$FEED_NAME.json"
    fi
elif ! grep -qi 'not found' "$WORK/view.err"; then
    cat "$WORK/view.err" >&2
    exit 1
fi

# Reads the published feed against VERSION: "newer <version>" when it offers a later one; else
# "base <version>" naming the version to patch from (empty for none), followed by one
# "digest <archive> <sha256>" line per archive the feed lists for that version.
read_feed() {
    node -e '
const fs = require("fs");
const [file, version, app, channel] = process.argv.slice(1);
const feed = JSON.parse(fs.readFileSync(file, "utf8"));
const parse = (v) => {
  const pattern = channel === "stable" ? /^(\d+)\.(\d+)\.(\d+)$/ : /^(\d+)\.(\d+)\.(\d+)-autobuild\.(\d{14})$/;
  const m = pattern.exec(v || "");
  if (!m) throw new Error(`invalid ${channel} feed version: ${v}`);
  return m.slice(1).map(Number);
};
if (feed.app !== app || feed.channel !== channel) {
  throw new Error(`the published feed is for ${feed.app} ${feed.channel}, not ${app} ${channel}`);
}
const latest = feed.latest || {};
const [a, b] = [parse(latest.version), parse(version)];
const order = a.findIndex((n, i) => n !== b[i]);
const assets = latest.assets || [];
if (order >= 0 && a[order] > b[order]) {
  console.log(`newer ${latest.version}`);
} else if (order >= 0) {
  console.log(`base ${latest.version}`);
  for (const asset of assets) console.log(`digest ${decodeURIComponent(asset.url.split("/").pop())} ${asset.sha256}`);
} else {
  const from = assets.flatMap((asset) => asset.patches || []).map((patch) => patch.from_version).find(Boolean);
  console.log(`base ${from || ""}`);
}
' "$CURRENT" "$VERSION" "$(sed -n 's/^id = "\([^"]*\)"$/\1/p' "$ROOT_DIR/desktop/viva.toml" | head -n 1)" "$FEED_NAME"
}

PREVIOUS=""
FEED_DIGESTS="$WORK/feed-digests"
: > "$FEED_DIGESTS"
if [[ -n "$CURRENT" ]]; then
    read_feed > "$WORK/feed-read"
    read -r kind found < <(head -n 1 "$WORK/feed-read") || true
    if [[ "$kind" == newer ]]; then
        printf '%s\n' "The $FEED_NAME update feed already offers $found, later than $VERSION; it is left as it is." | tee -a "$SUMMARY"
        exit 0
    fi
    PREVIOUS="${found:-}"
    sed -n 's/^digest //p' "$WORK/feed-read" > "$FEED_DIGESTS"
fi

# The first version whose Windows client installs a patch. Lithe 0.8.0 and 0.8.1 delete the
# application a patch rebuilt once they quit, before Viva's helper has read it, so a patch quits
# them without updating them (vivaui/viva#334); a client of those versions gets the full
# installer instead. 0.8.1 installs it; 0.8.0 cannot update itself on Windows at all, because its
# helper is started detached and exits before it runs (fixed by vivaui/viva 10c5b92 in 0.8.1),
# so its users install a later version by hand. The version is the one the client runs, the
# version the published feed offers, so the rule applies for as long as anyone still runs them.
WINDOWS_PATCH_FROM="0.8.2"

# Succeeds when MAJOR.MINOR.PATCH $1 is earlier than $2.
version_before() {
    local -a a b
    local i
    IFS=. read -ra a <<< "$1"
    IFS=. read -ra b <<< "$2"
    for i in 0 1 2; do
        if ((a[i] != b[i])); then
            ((a[i] < b[i]))
            return
        fi
    done
    return 1
}

PATCH_ARGS=()
PATCHED=()
if [[ -n "$PREVIOUS" ]]; then
    previous_tag="desktop-v$PREVIOUS"
    if [[ "$FEED_NAME" == autobuild ]]; then previous_tag="$RELEASE_TAG"; fi
    for archive in "${ARCHIVES[@]}"; do
        if [[ ! "$archive" =~ ^"lithe-$VERSION-"(darwin|windows|linux)-(amd64|arm64)\.(zip|tar\.gz)$ ]]; then
            continue
        fi
        os="${BASH_REMATCH[1]}" arch="${BASH_REMATCH[2]}" ext="${BASH_REMATCH[3]}"
        if [[ "$FEED_NAME" == stable && "$os" == windows ]] && version_before "$PREVIOUS" "$WINDOWS_PATCH_FROM"; then
            printf '%s\n' "::notice::No delta update for $os/$arch from $PREVIOUS: its client cannot install a Windows patch, so it downloads the full installer."
            continue
        fi
        old="lithe-$PREVIOUS-$os-$arch.$ext"
        mkdir -p "$WORK/previous/$os-$arch"
        if ! gh release download "$previous_tag" --repo "$GITHUB_REPOSITORY" --pattern "$old" \
            --pattern "$old.sha256" --dir "$WORK/previous/$os-$arch" >/dev/null 2>"$WORK/previous.err"; then
            printf '%s\n' "::warning::No delta update for $os/$arch: $old could not be downloaded from $previous_tag ($(head -n 1 "$WORK/previous.err"))."
            continue
        fi
        actual="$(digest "$WORK/previous/$os-$arch/$old")"
        listed="$(cut -d ' ' -f 1 "$WORK/previous/$os-$arch/$old.sha256" 2>/dev/null || true)"
        fed="$(awk -v name="$old" '$1 == name { print $2 }' "$FEED_DIGESTS")"
        if [[ "$actual" != "$listed" || ( -s "$FEED_DIGESTS" && "$actual" != "$fed" ) ]]; then
            printf '%s\n' "::warning::No delta update for $os/$arch: $old from $previous_tag does not match its published digest."
            continue
        fi
        PATCH_ARGS+=(-patch-from "$os/$arch=$PREVIOUS=$WORK/previous/$os-$arch/$old")
        PATCHED+=("$os/$arch")
    done
fi

CNB_OUT="${CNB_FEED_OUT_DIR:-}"
CNB_REPO="${CNB_MIRROR_REPO:-lithe-idea/Lithe-IDEA}"
if [[ -n "$CNB_OUT" ]]; then
    mkdir -p "$CNB_OUT/patches"
fi

GH_DOWNLOADS="https://github.com/$GITHUB_REPOSITORY/releases/download/$RELEASE_TAG"
VIVA_BIN="$("$ROOT_DIR/scripts/desktop/build-viva-tool.sh")"
VIVA_UPDATE_KEY="$SIGNING_KEY" "$VIVA_BIN" feed -C "$ROOT_DIR/desktop" -dir "$WORK/archives" \
    -out "$WORK/out/$FEED_NAME.json" -version "$VERSION" -channel "$FEED_NAME" \
    -base-url "$GH_DOWNLOADS" \
    -notes "$GH_NOTES" \
    "${PATCH_ARGS[@]+"${PATCH_ARGS[@]}"}"
if [[ ! -s "$WORK/out/$FEED_NAME.json" || ! -s "$WORK/out/$FEED_NAME.json.sig" ]]; then
    SIGNING_KEY=""
    printf '%s\n' "viva feed did not write $FEED_NAME.json and its signature." >&2
    exit 1
fi

# CNB serves the same archives and patches. Its feed is the one above at CNB's addresses, so the
# patches, minutes of work each, are cut once.
if [[ -n "$CNB_OUT" ]]; then
    go -C "$ROOT_DIR/desktop" build -o "$WORK/mirror-update-feed" ./cmd/mirror-update-feed
    VIVA_UPDATE_KEY="$SIGNING_KEY" "$WORK/mirror-update-feed" -in "$WORK/out/$FEED_NAME.json" \
        -out "$CNB_OUT/$FEED_NAME.json" -from "$GH_DOWNLOADS" \
        -to "https://cnb.cool/$CNB_REPO/-/releases/download/$RELEASE_TAG" -notes "$CNB_NOTES"
    if [[ ! -s "$CNB_OUT/$FEED_NAME.json" || ! -s "$CNB_OUT/$FEED_NAME.json.sig" ]]; then
        SIGNING_KEY=""
        printf '%s\n' "mirror-update-feed did not write CNB $FEED_NAME.json and its signature." >&2
        exit 1
    fi
fi
SIGNING_KEY=""

# Never clobber an archive or patch still served by a signed AutoBuild feed.
# An identical retry can skip files already present after a partial upload.
upload_autobuild_asset() {
    local path="$1" name existing
    name="$(basename "$path")"
    existing="$(node -e 'const fs=require("node:fs"); const [file,name]=process.argv.slice(1);
const a=JSON.parse(fs.readFileSync(file)).assets.find(a=>a.name===name);
if (a) console.log(a.digest || "unknown")' "$WORK/rolling-assets.json" "$name")"
    if [[ -n "$existing" ]]; then
        if [[ "$existing" != "sha256:$(digest "$path")" ]]; then
            printf 'Published AutoBuild asset has different bytes: %s\n' "$name" >&2
            return 1
        fi
        return 0
    fi
    gh release upload "$RELEASE_TAG" "$path" --repo "$GITHUB_REPOSITORY"
}

if [[ "$FEED_NAME" == autobuild ]]; then
    node "$STATE" verify "$WORK/out/$FEED_NAME.json" "$VERSION"
    gh release view "$RELEASE_TAG" --repo "$GITHUB_REPOSITORY" --json assets > "$WORK/rolling-assets.json"
    receipt="autobuild-$(digest "$WORK/out/$FEED_NAME.json").sig"
    cp "$WORK/out/$FEED_NAME.json.sig" "$WORK/archives/$receipt"
    backup_body="autobuild-$(digest "$WORK/out/$FEED_NAME.json.sig").json"
    cp "$WORK/out/$FEED_NAME.json" "$WORK/archives/$backup_body"
    upload_autobuild_asset "$WORK/archives/$receipt"
    upload_autobuild_asset "$WORK/archives/$backup_body"
    if [[ -n "$CNB_OUT" ]]; then
        node "$STATE" verify "$CNB_OUT/$FEED_NAME.json" "$VERSION"
        cp "$CNB_OUT/$FEED_NAME.json" "$CNB_OUT/patches/autobuild-$(digest "$CNB_OUT/$FEED_NAME.json.sig").json"
        cp "$CNB_OUT/$FEED_NAME.json.sig" "$CNB_OUT/patches/autobuild-$(digest "$CNB_OUT/$FEED_NAME.json").sig"
    fi
fi

# The patches go up before the feed that lists them.
shopt -s nullglob
PATCHES=("$WORK/archives/"*.patch)
shopt -u nullglob
if [[ "$FEED_NAME" == autobuild ]]; then
    printf '%s\n' "$receipt" "$backup_body" >> "$AUTOBUILD_PROTECTED"
    for patch in "${PATCHES[@]}"; do
        upload_autobuild_asset "$patch"
        basename "$patch" >> "$AUTOBUILD_PROTECTED"
    done
elif [[ ${#PATCHES[@]} -gt 0 ]]; then
    gh release upload "$RELEASE_TAG" "${PATCHES[@]}" --repo "$GITHUB_REPOSITORY" --clobber
fi

{
    printf '<!-- lithe-update-notes version=%s -->\n' "$VERSION"
    if [[ "$FEED_NAME" == autobuild ]]; then
        previous_sha=""
        if [[ -n "$CURRENT" ]]; then
            previous_sha="$(node -e 'const url = require(process.argv[1]).latest.notes_url; console.log(url?.match(/\/commit\/([0-9a-f]{40})$/)?.[1] || "")' "$CURRENT")"
        fi
        if [[ -n "$previous_sha" && "$previous_sha" != "$SOURCE_SHA" ]]; then
            git -C "$ROOT_DIR" log --first-parent --max-count=30 --format='- %s' "$previous_sha..$SOURCE_SHA"
            printf '\n[Compare changes](https://github.com/%s/compare/%s...%s)\n' "$GITHUB_REPOSITORY" "$previous_sha" "$SOURCE_SHA"
        else
            git -C "$ROOT_DIR" log -1 --format='- %s' "$SOURCE_SHA"
        fi
    else
        cat -- "$NOTES_SOURCE"
    fi
} > "$WORK/out/$FEED_NAME.notes.md"

if [[ -n "$CNB_OUT" ]]; then
    cp -- "$WORK/out/$FEED_NAME.notes.md" "$CNB_OUT/$FEED_NAME.notes.md"
    if [[ ${#PATCHES[@]} -gt 0 ]]; then
        cp -- "${PATCHES[@]}" "$CNB_OUT/patches/"
    fi
    printf '%s\n' "$PREVIOUS" > "$CNB_OUT/previous-version.txt"
fi

if [[ "$FEED_RELEASE" != true ]]; then
    gh release create "$FEED_TAG" --repo "$GITHUB_REPOSITORY" --title "Lithe Desktop update feeds" \
        --notes "Lithe 桌面端的更新源，由 Desktop Release 和 Desktop AutoBuild 工作流维护，应用内更新读取这里的文件。请从各版本的 release 下载安装包。

The update feeds of Lithe Desktop, kept by the Desktop Release and Desktop AutoBuild workflows for the in-app updater. Download the packages from each version's release." \
        --prerelease --latest=false ${GITHUB_SHA:+--target "$GITHUB_SHA"} >/dev/null || \
        gh release view "$FEED_TAG" --repo "$GITHUB_REPOSITORY" >/dev/null
fi
# The notes go first: until the feed arrives they name a version no client is offered, which
# the dialog does not show.
if [[ "$FEED_NAME" == autobuild ]]; then
    # Replacing one fixed file at a time leaves the other available for verified recovery.
    for name in "$FEED_NAME.notes.md" "$FEED_NAME.json" "$FEED_NAME.json.sig"; do
        gh release upload "$FEED_TAG" "$WORK/out/$name" --repo "$GITHUB_REPOSITORY" --clobber
    done
else
    gh release upload "$FEED_TAG" "$WORK/out/$FEED_NAME.notes.md" "$WORK/out/$FEED_NAME.json" \
    "$WORK/out/$FEED_NAME.json.sig" --repo "$GITHUB_REPOSITORY" --clobber
fi

{
    printf '%s\n' "Published the $FEED_NAME update feed for $VERSION."
    if [[ ${#PATCHED[@]} -gt 0 ]]; then
        printf '%s\n' "Delta updates from $PREVIOUS: ${PATCHED[*]}."
    elif [[ -n "$PREVIOUS" ]]; then
        printf '%s\n' "No delta updates from $PREVIOUS: users download the full packages."
    else
        printf '%s\n' "No earlier $FEED_NAME feed: users download the full packages."
    fi
} | tee -a "$SUMMARY"
