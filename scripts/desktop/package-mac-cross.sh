#!/usr/bin/env bash
# The caller owns a private stage under the output directory and removes it on exit.
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd -P)"
stage="${1:?Expected a private build directory from package-desktop.sh}"
if [[ "$stage" != /*/.mac-build.* || ! -f "$stage/lithe" ]]; then
    echo 'Run package-desktop.sh --target darwin to stage the macOS program.' >&2
    exit 2
fi
out="$(dirname "$stage")"
stem="$2"
formats=",$3,"
app='Lithe Desktop.app'
bundle="$stage/image/$app"
signing="${4:-auto}"

sign_args=()
if [[ "$signing" == auto && -n "${APPLE_CERTIFICATE:-}${APPLE_CERTIFICATE_PASSWORD:-}${APPLE_SIGNING_IDENTITY:-}" ]]; then
    if [[ -z "${APPLE_CERTIFICATE:-}" || -z "${APPLE_CERTIFICATE_PASSWORD:-}" ]]; then
        echo 'Linux signing requires both APPLE_CERTIFICATE and APPLE_CERTIFICATE_PASSWORD.' >&2
        exit 2
    fi
    if [[ -n "${APPLE_SIGNING_IDENTITY:-}" ]]; then
        echo 'On Linux export a single Developer ID identity in the P12 and unset APPLE_SIGNING_IDENTITY.' >&2
        exit 2
    fi
    # Keep credentials outside the image, ZIP and command line. A bad P12 must
    # fail rather than produce an ad hoc package.
    (
        umask 077
        printf '%s' "$APPLE_CERTIFICATE" | base64 --decode > "$stage/signing.p12"
        printf '%s' "$APPLE_CERTIFICATE_PASSWORD" > "$stage/password"
    )
    sign_args=(--p12-file "$stage/signing.p12" --p12-password-file "$stage/password" --for-notarization)
elif [[ "$signing" != --no-sign ]]; then
    echo 'Sealing the macOS app and disk image with ad hoc signatures.'
    sign_args=(--timestamp-url none)
fi
notarize() {
    rcodesign -C /dev/null notary-submit --api-key-path "$stage/notary.json" --staple "$1"
}
if [[ -n "${APPLE_NOTARY_API_KEY:-}" ]]; then
    if [[ "$signing" != auto || -z "${APPLE_CERTIFICATE:-}" ]]; then
        echo 'Apple notarization requires a Developer ID certificate and password.' >&2
        exit 2
    fi
    (umask 077; printf '%s' "$APPLE_NOTARY_API_KEY" > "$stage/notary.json")
fi
unset APPLE_CERTIFICATE APPLE_CERTIFICATE_PASSWORD APPLE_NOTARY_API_KEY

viva_dir="$("$root/scripts/desktop/build-viva-tool.sh" --source-dir)"
unset GOARCH GOOS
go -C "$viva_dir" build -o "$stage/mac-bundle" "$root/scripts/desktop/mac-bundle.go"
mkdir "$stage/image"
entitlements="$("$stage/mac-bundle" assemble "$root/desktop" "$stage/lithe" "$bundle")"
if [[ "$signing" != --no-sign ]]; then
    rcodesign -C /dev/null sign "${sign_args[@]}" --code-signature-flags runtime \
        --entitlements-xml-file "$entitlements" "$bundle"
    if [[ -f "$stage/notary.json" ]]; then notarize "$bundle"; fi
fi

archives=()
if [[ "$formats" == *,zip,* ]]; then
    "$stage/mac-bundle" zip "$bundle" "$stage/$stem.zip"
    archives+=("$stage/$stem.zip")
fi
if [[ "$formats" == *,dmg,* ]]; then
    # Build a real HFS+ volume without mounting it or granting the runner privileges.
    volume="$stage/volume.hfs"
    image="$stage/$stem.dmg"
    size_mib="$(du -sm --apparent-size "$stage/image" | cut -f1)"
    truncate -s "$((size_mib + 32))M" "$volume"
    mkfs.hfsplus -v "${app%.app}" "$volume"
    hfsplus "$volume" addall "$stage/image"
    hfsplus "$volume" symlink /Applications /Applications
    dmg -c zlib build "$volume" "$image"
    if [[ "$signing" != --no-sign ]]; then
        rcodesign -C /dev/null sign "${sign_args[@]}" "$image"
        if [[ -f "$stage/notary.json" ]]; then notarize "$image"; fi
    fi
    archives+=("$image")
fi

# Publish only after all requested formats have completed successfully.
rm -rf -- "${out:?}/$app"
mv -- "$bundle" "${archives[@]}" "$out/"
for archive in "${archives[@]}"; do
    rm -f -- "$out/${archive##*/}.sha256"
done
