#!/usr/bin/env bash
# Stable release entry point. Both channels use the same signing and patch generator.
set -euo pipefail
exec bash "$(dirname "$0")/../common/publish-desktop-feed.sh" stable "$@"
