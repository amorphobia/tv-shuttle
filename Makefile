# GNU Make with a POSIX shell. Run make list for canonical platform names.
.DEFAULT_GOAL := all
VERSION ?= $(strip $(file <config/version))
export VERSION
export TV_SHUTTLE_UPDATE_PUBKEY
PLATFORMS := $(strip $(file <updater/platforms.txt))
ANDROID := $(filter android-%,$(PLATFORMS))

.PHONY: all android list clean ui-install web-ui wasm $(PLATFORMS)
all: $(filter-out $(ANDROID),$(PLATFORMS))
android: $(ANDROID)
list:
	@printf '%s\n' $(PLATFORMS)

ui-install:
	npm --prefix ui ci --ignore-scripts

WASM := ui/src/media-engine/wasm/avcodec_audio.wasm
wasm:
	bash scripts/rebuild-wasm.sh

$(WASM): ui/src/media-engine/wasm/Makefile ui/src/media-engine/wasm/avcodec_audio.c \
         ui/src/media-engine/wasm/wsola.c ui/src/media-engine/wasm/build-ffmpeg.sh \
         scripts/rebuild-wasm.sh sources/SHA256SUMS
	bash scripts/rebuild-wasm.sh

web-ui: ui-install $(WASM)
	npm --prefix ui run build
	@test -s web/dist/index.html && test -s web/dist/player.html
	@test -n "$$(find web/dist/assets -name '*.wasm' -size +0c -print -quit)"

$(PLATFORMS): web-ui
	bash scripts/build.sh $@

clean:
	rm -rf $(addprefix build/,$(PLATFORMS))
