#!/bin/sh
# SPDX-License-Identifier: MPL-2.0
# Resolve the linker version for native, Android and container builds.
set -eu
if [ -n "${VERSION:-}" ]; then
  printf '%s\n' "$VERSION"
  exit 0
fi

cd "$(dirname "$0")/.."
version=$(cat config/version)
case "$version" in
  *+*) ;; # Existing build metadata.
  *-dev)
    revision=${REVISION:-}
    # A source archive may be unpacked inside an unrelated Git checkout.
    if [ -z "$revision" ] && [ -e .git ]; then
      revision=$(git rev-parse --verify HEAD 2>/dev/null || :)
    fi
    case "$revision" in
      *[!0-9a-fA-F]*) ;;
      ???????*) version="$version+$(printf '%.7s' "$revision" | tr 'A-F' 'a-f')" ;;
    esac
    ;;
esac
printf '%s\n' "$version"
