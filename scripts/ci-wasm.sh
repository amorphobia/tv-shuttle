#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
# Export only the generated inputs. The unprivileged build never mounts the checkout.
set -euo pipefail
cd "$(dirname "$0")/.."
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
docker buildx build --build-arg REVISION="${GITHUB_SHA:-}" --target wasm-artifacts --output "type=local,dest=$out" .
for path in sources/ffmpeg-source.tar.xz ui/src/media-engine/wasm/avcodec_audio.wasm \
            build/wasm-record/{config.h,config_components.h,toolchain.txt,SHA256SUMS}; do
  test -s "$out/$path"
  install -D -m 0644 "$out/$path" "$path"
done
(cd sources && sha256sum --check --strict SHA256SUMS)
sha256sum --check --strict build/wasm-record/SHA256SUMS
grep -Fx 'input=ffmpeg-7.1.1' build/wasm-record/toolchain.txt
