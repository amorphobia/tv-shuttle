#!/usr/bin/env bash
# SPDX-License-Identifier: GPL-3.0-or-later
set -euo pipefail
cd "${1:?provide a clean FFmpeg 7.1.1 source tree}"
test -f libavcodec/avcodec.h
# No network, host autodetection, assembly or threading. Parser ac3 handles E-AC-3 too.
opts=(
    --target-os=none --arch=wasm32 --enable-cross-compile
    --cc=emcc --cxx=em++ --ar=emar --ranlib=emranlib --nm=llvm-nm
    --disable-asm --disable-inline-asm --disable-x86asm
    --disable-pthreads --disable-w32threads --disable-os2threads --disable-network
    --disable-autodetect --disable-programs --disable-doc --disable-debug
    --disable-gpl --disable-version3 --disable-nonfree --disable-everything
    --disable-avformat --disable-avfilter --disable-avdevice --disable-swscale --disable-swresample
    --enable-avcodec --enable-avutil --enable-decoder=aac,ac3,eac3,mp2,mp3
    --enable-parser=aac,ac3,mpegaudio --enable-small
    --extra-cflags="-Oz -DNDEBUG -mcpu=mvp" --extra-ldflags="-Oz -mcpu=mvp"
)
bash ./configure "${opts[@]}"
grep -Fx '#define FFMPEG_LICENSE "LGPL version 2.1 or later"' config.h
for component in AC3_DECODER EAC3_DECODER MP2_DECODER MP3_DECODER AAC_DECODER \
                 MPEGAUDIO_PARSER AAC_PARSER AC3_PARSER; do
    grep -Fx "#define CONFIG_$component 1" config_components.h
done
make -j"${JOBS:-4}" libavutil/libavutil.a libavcodec/libavcodec.a
