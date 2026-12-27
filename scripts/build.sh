#!/usr/bin/env bash
# SPDX-License-Identifier: MPL-2.0
set -euo pipefail
cd "$(dirname "$0")/.."
target=${1:?pass a target from make list}
grep -Fxq -- "$target" updater/platforms.txt || { echo "Unknown platform" >&2; exit 1; }
test -s web/dist/index.html && test -s web/dist/player.html || { echo "Run make web-ui first" >&2; exit 1; }
export VERSION=${VERSION:-$(cat config/version)}
if [[ $target == android-* ]]; then
  exec bash scripts/build-android.sh "${target#android-}" --web-built
fi
module=github.com/amorphobia/tv-shuttle
export CGO_ENABLED=0 GOOS=${target%%-*} GOARCH=${target#*-}
unset GOARM
if [[ $GOARCH == armv? ]]; then
  export GOARM=${GOARCH#armv}
  export GOARCH=arm
fi
bin=tv-shuttle
if [[ $GOOS == windows ]]; then bin+=.exe; fi
go build -trimpath -mod=readonly \
  -ldflags="-s -w -X $module/config.Version=$VERSION -X $module/updater.updatePublicKeyHex=${TV_SHUTTLE_UPDATE_PUBKEY:-}" \
  -o "build/$target/$bin" .
