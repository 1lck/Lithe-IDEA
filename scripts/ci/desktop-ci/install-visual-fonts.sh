#!/usr/bin/env bash
# Keep only the Jammy package in Actions cache. Check its digest even on a cache hit.
set -euo pipefail

version='1:20220127+repack1-1'
sha256='e804b3474a79bd70d5f03f590e2d06dbc5ce17f48be7cfaf6c48086471edd5be'
cache="$HOME/.cache/lithe-visual"
mkdir -p "$cache"
cd "$cache"

if [[ ! -f fonts.deb ]] || ! echo "$sha256  fonts.deb" | sha256sum --check --status; then
    options=(-o Acquire::Retries=3 -o Acquire::http::Timeout=20 -o Acquire::https::Timeout=20)
    rm -f fonts-noto-cjk_*_all.deb
    sudo apt-get "${options[@]}" update
    apt-get "${options[@]}" download "fonts-noto-cjk=$version"
    shopt -s nullglob
    packages=(fonts-noto-cjk_*_all.deb)
    shopt -u nullglob
    if (( ${#packages[@]} != 1 )); then
        echo "Expected exactly one downloaded fonts-noto-cjk package, got ${#packages[@]}" >&2
        exit 1
    fi
    echo "$sha256  ${packages[0]}" | sha256sum --check
    mv "${packages[0]}" fonts.deb
fi

# Install the verified .deb so /etc/fonts/conf.d/70-fonts-noto-cjk.conf is preserved.
sudo dpkg -i fonts.deb
fc-cache -f
# fc-match succeeds even when it silently substitutes a font without Chinese glyphs.
match=$(fc-match -f '%{file}' 'sans-serif:lang=zh-cn')
family=$(fc-match -f '%{family}' 'sans-serif:lang=zh-cn')
if [[ "$family" != *"Noto Sans CJK SC"* ]] || ! fc-list -f '%{file}\n' ':lang=zh-cn' | grep -Fx "$match" >/dev/null; then
    echo "Expected sans-serif:lang=zh-cn to resolve to Noto Sans CJK SC, got $family ($match)" >&2
    exit 1
fi
echo "Chinese font: $family ($match)"
