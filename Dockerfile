FROM --platform=$BUILDPLATFORM emscripten/emsdk:3.1.64 AS wasm
ARG REVISION=
ENV HOME=/home/emscripten
WORKDIR /work
RUN if ! command -v xz >/dev/null; then \
      apt-get update && apt-get install -y --no-install-recommends xz-utils && rm -rf /var/lib/apt/lists/*; \
    fi
RUN mkdir -p sources ui/src/media-engine/wasm && chown -R 1000:1000 /work
COPY --chown=1000:1000 scripts/rebuild-wasm.sh scripts/
COPY --chown=1000:1000 sources/SHA256SUMS sources/
COPY --chown=1000:1000 ui/src/media-engine/wasm/ ui/src/media-engine/wasm/
USER 1000:1000
RUN bash scripts/rebuild-wasm.sh && test -s ui/src/media-engine/wasm/avcodec_audio.wasm

FROM scratch AS wasm-artifacts
COPY --from=wasm /work/sources/ffmpeg-source.tar.xz /sources/
COPY --from=wasm /work/ui/src/media-engine/wasm/avcodec_audio.wasm /ui/src/media-engine/wasm/
COPY --from=wasm /work/build/wasm-record/ /build/wasm-record/

FROM --platform=$BUILDPLATFORM node:24-alpine AS ui
WORKDIR /ui
ARG REVISION=
COPY ui/package.json ui/package-lock.json ./
RUN npm ci --ignore-scripts
COPY ui/ ./
COPY --from=wasm /work/ui/src/media-engine/wasm/avcodec_audio.wasm src/media-engine/wasm/
RUN npm run build && test -s /web/dist/index.html && test -s /web/dist/player.html \
    && test -n "$(find /web/dist/assets -name '*.wasm' -size +0c -print -quit)"

FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /app
ARG TARGETOS
ARG TARGETARCH
ARG TARGETVARIANT
ARG VERSION=
ARG REVISION=
ARG TV_SHUTTLE_UPDATE_PUBKEY=
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=ui /web/dist /app/web/dist
RUN set -eu; \
    if [ "$TARGETARCH" = arm ]; then export GOARM="${TARGETVARIANT#v}"; fi; \
    version="$(sh scripts/version.sh)"; \
    GOOS="$TARGETOS" GOARCH="$TARGETARCH" go build -trimpath -mod=readonly \
      -ldflags="-s -w -X github.com/amorphobia/tv-shuttle/config.Version=$version -X github.com/amorphobia/tv-shuttle/updater.updatePublicKeyHex=$TV_SHUTTLE_UPDATE_PUBKEY" \
      -o /app/tv-shuttle .

FROM alpine:latest AS runtime
WORKDIR /app
ENV TZ=Asia/Shanghai
RUN apk add --no-cache ca-certificates tzdata bash fail2ban \
  && rm -f /etc/fail2ban/jail.d/alpine-ssh.conf \
  && cp /etc/fail2ban/jail.conf /etc/fail2ban/jail.local \
  && sed -i 's/^\[ssh\]$/&\nenabled = false/;s/^\[sshd\]$/&\nenabled = false/' /etc/fail2ban/jail.local \
  && sed -i 's/#allowipv6 = auto/allowipv6 = auto/g' /etc/fail2ban/fail2ban.conf
COPY --from=build /app/tv-shuttle /app/tv-shuttle
COPY README.md LICENSE LICENSING.md THIRD-PARTY-NOTICES SOURCE.md ./
COPY LICENSES/WASM.txt LICENSES/MPL-2.0.txt LICENSES/Go.txt LICENSES/UI.txt LICENSES/GPL-2.0.txt LICENSES/LGPL-2.1-or-later.txt ./LICENSES/
ARG REVISION=
ARG VERSION=
RUN set -eu; \
    for file in README.md LICENSE LICENSING.md THIRD-PARTY-NOTICES SOURCE.md LICENSES/*.txt; do test -s "$file"; done; \
    cp /lib/apk/db/installed LICENSES/Alpine-apk.txt; \
    awk -F: '/^P:/{pkg=$2} /^V:/{v=$2} /^L:/{lic=$2} /^o:/{origin=$2} /^c:/{commit=$2} \
      /^$/{if(pkg) print pkg,v,lic,origin,commit;pkg=v=lic=origin=commit=""} \
      END{if(pkg) print pkg,v,lic,origin,commit}' /lib/apk/db/installed > LICENSES/Alpine-packages.txt; \
    test -s LICENSES/Alpine-packages.txt; \
    printf '\nAlpine packages: LICENSES/Alpine-packages.txt lists package, version, license, origin and aports commit.\nCheckout that commit in https://gitlab.alpinelinux.org/alpine/aports and find the origin directory in main/ or community/. Its APKBUILD lists upstream sources and checksums. Run abuild fetch verify there to retrieve and verify them.\n' >> SOURCE.md; \
    if [ -n "$REVISION" ]; then \
      printf '%s' "$REVISION" | grep -Eq '^[a-f0-9]{40}$'; \
      printf '\nhttps://github.com/amorphobia/tv-shuttle/tree/%s\n' "$REVISION" >> SOURCE.md; \
    fi; \
    if [ -n "$VERSION" ]; then test "$(/app/tv-shuttle -version)" = "TV Shuttle 版本: $VERSION"; fi
EXPOSE 8888
ENTRYPOINT ["/app/tv-shuttle"]
CMD ["-config=/etc/tv-shuttle/config.yaml"]

# Only the explicitly authorized CI target carries a verified, corresponding source archive.
FROM runtime AS distribution
COPY build/tv-shuttle-source.tar.gz build/tv-shuttle-source.tar.gz.sha256 ./
RUN --mount=type=bind,from=wasm,source=/work,target=/decoder \
    sha256sum -c tv-shuttle-source.tar.gz.sha256 && \
    digest="$(sha256sum /decoder/ui/src/media-engine/wasm/avcodec_audio.wasm | cut -d' ' -f1)" && \
    tar -xzOf tv-shuttle-source.tar.gz tv-shuttle/sources/build.json | grep -F "\"wasm_sha256\": \"$digest\"" && \
    tar -xzOf tv-shuttle-source.tar.gz tv-shuttle/sources/build.json | grep -F "\"commit\": \"$REVISION\"" && \
    printf '\nCorresponding source: /app/tv-shuttle-source.tar.gz\n' >> SOURCE.md

# Keep local builds independent of generated release archives.
FROM runtime AS local
