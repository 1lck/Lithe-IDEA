#!/usr/bin/env bash
# Check the application and both install paths on Ubuntu without mounting the image.
set -euo pipefail
cd "$1"
arch=$2
version=$3
signed=$4
stem="lithe-$version-darwin-$arch"
app='Lithe Desktop.app'
program="$app/Contents/MacOS/lithe"
python3 - "$app/Contents/Info.plist" "$version" <<'PY'
import plistlib, sys
with open(sys.argv[1], 'rb') as f:
    info = plistlib.load(f)
version = sys.argv[2]
if info['CFBundleExecutable'] != 'lithe' or info['CFBundleShortVersionString'] != version.split('-')[0]:
    sys.exit('Unexpected macOS bundle version or executable')
if info.get('VivaUpdateVersion', info['CFBundleShortVersionString']) != version:
    sys.exit('Unexpected macOS update version')
PY
cpu=arm64
if [[ $arch == amd64 ]]; then cpu=x86_64; fi
file "$program" | grep -E "Mach-O 64-bit.*$cpu"
test -s "$app/Contents/_CodeSignature/CodeResources"
if [[ $signed == 1 ]]; then
    rcodesign print-signature-info "$program" | grep -F 'CodeSignatureFlags(RUNTIME)'
    rcodesign print-signature-info "$program" | grep -F 'slot: CMS Signature'
    rcodesign print-signature-info "$stem.dmg" | grep -F 'slot: CMS Signature'
else
    rcodesign print-signature-info "$program" | grep -F 'CodeSignatureFlags(ADHOC | RUNTIME)'
    rcodesign print-signature-info "$stem.dmg" | grep -F 'CodeSignatureFlags(ADHOC)'
fi
work=$(mktemp -d)
trap 'rm -rf -- "$work"' EXIT
unzip -q "$stem.zip" -d "$work/zip"
dmg extract "$stem.dmg" "$work/volume.hfs" >/dev/null
mkdir "$work/image"
hfsplus "$work/volume.hfs" extractall / "$work/image"
test "$(readlink "$work/image/Applications")" = /Applications
for copy in zip image; do
    test -x "$work/$copy/$program"
    diff -r "$app" "$work/$copy/$app"
done
