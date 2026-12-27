#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
# With no arguments use a pinned pristine tree. --source permits a local fork.
set -euo pipefail
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
wasm=ui/src/media-engine/wasm
record=build/wasm-record
archive=sources/ffmpeg-source.tar.xz
url=https://ffmpeg.org/releases/ffmpeg-7.1.1.tar.xz
mkdir -p build
if [[ -n ${EMSDK:-} ]]; then
    export PATH="$EMSDK/upstream/bin:$PATH"
fi
for tool in emcc emar emranlib wasm-opt make sha256sum; do command -v "$tool" >/dev/null || { echo "Missing $tool" >&2; exit 1; }; done
if [[ $# == 0 ]]; then
    if [[ ! -f $archive ]]; then
        download=$(mktemp sources/download.XXXXXX)
        trap 'rm -f "$download"' EXIT
        curl -fsSL --retry 3 --proto '=https' --proto-redir '=https' "$url" -o "$download"
        echo "$(cut -d' ' -f1 sources/SHA256SUMS)  $download" | sha256sum --check --strict
        mv "$download" "$archive"
        trap - EXIT
    fi
    (cd sources && sha256sum --check --strict SHA256SUMS)
    src=$(mktemp -d "$root/build/ffmpeg.XXXXXXXX")
    tar -xJf "$archive" --strip-components=1 -C "$src"
    input=ffmpeg-7.1.1
elif [[ $# == 2 && $1 == --source ]]; then
    src=$(cd "$2" && pwd)
    input=custom
else
    echo "usage: bash scripts/rebuild-wasm.sh [--source /path/to/clean/ffmpeg]" >&2
    exit 2
fi
bash "$wasm/build-ffmpeg.sh" "$src"
make -B -C "$wasm" FFMPEG="$src"
mkdir -p "$record"
cp "$src/config.h" "$src/config_components.h" "$record/"
{
    echo "input=$input"
    emcc --version | sed -n '1p'
    wasm-opt --version
} > "$record/toolchain.txt"
sha256sum "$wasm/avcodec_audio.wasm" "$record"/{config.h,config_components.h,toolchain.txt} > "$record/SHA256SUMS"
sha256sum --check --strict "$record/SHA256SUMS"
