# SPDX-License-Identifier: GPL-3.0-or-later
# FFMPEG points at a configured tree. Both archives must target wasm32.
ifndef FFMPEG
$(error Invoke scripts/rebuild-wasm.sh or set FFMPEG to the compiled tree)
endif
WASM_OPT ?= wasm-opt
CC_WASM ?= emcc
LDLIBS := $(FFMPEG)/libavcodec/libavcodec.a $(FFMPEG)/libavutil/libavutil.a
CFLAGS := -std=c11 -Oz -mcpu=mvp -I$(FFMPEG) -Wall -Wextra -Werror=implicit-function-declaration
LINK := --no-entry -sSTANDALONE_WASM=1 -sALLOW_MEMORY_GROWTH=1 -sMALLOC=emmalloc \
        -sSTACK_SIZE=2097152 -sINITIAL_MEMORY=33554432 -sEXPORTED_FUNCTIONS=_malloc,_free
OUT := avcodec_audio.wasm

.PHONY: all
all: $(OUT)

$(OUT): avcodec_audio.c wsola.c $(LDLIBS) Makefile
	$(CC_WASM) $(CFLAGS) $(LINK) $(filter %.c,$^) $(LDLIBS) -o $@.link.wasm
	$(WASM_OPT) $@.link.wasm --enable-sign-ext --signext-lowering --strip-debug --strip-target-features -Oz -o $@.lowered.wasm
	$(WASM_OPT) $@.lowered.wasm --mvp-features -o $@.verified
	mv $@.verified $@
	rm -f $@.link.wasm $@.lowered.wasm
