#!/usr/bin/env bash
# SPDX-License-Identifier: MPL-2.0
# Only the tested master commit or a version tag in master history can ship.
set -euo pipefail
[[ $GITHUB_REPOSITORY == amorphobia/tv-shuttle ]]
[[ $GITHUB_EVENT_NAME == push ]]
[[ $(git rev-parse HEAD) == "$(git rev-parse "$GITHUB_SHA^{commit}")" ]]
python3 -B scripts/publish.py --preflight
if [[ $GITHUB_REF_TYPE == tag ]]; then
  [[ $GITHUB_REF == "refs/tags/$GITHUB_REF_NAME" && $VERSION == "$GITHUB_REF_NAME" ]]
  [[ $(git rev-parse HEAD) == "$(git rev-parse "refs/tags/$GITHUB_REF_NAME^{commit}")" ]]
else
  [[ $GITHUB_REF_TYPE == branch && $GITHUB_REF == refs/heads/master ]]
fi
if [[ ${1:-} == --image ]]; then
  shift
  [[ $GITHUB_REF_TYPE == tag && $GITHUB_REF_PROTECTED == true ]]
  [[ $GITHUB_REF_NAME =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ && $GITHUB_REF_NAME == "$APPROVED_TAG" ]]
  [[ $TV_SHUTTLE_UPDATE_PUBKEY =~ ^[A-Fa-f0-9]{64}$ ]]
fi
git merge-base --is-ancestor HEAD refs/remotes/origin/master
git diff --exit-code --quiet
test -z "$(git status --porcelain)"
# The reviewed inputs are tracked, generated binaries and downloads must not be.
for file in LICENSE LICENSING.md SOURCE.md THIRD-PARTY-NOTICES sources/{README.md,SHA256SUMS} \
            LICENSES/{Go,UI,GPL-2.0,LGPL-2.1-or-later,MPL-2.0,WASM}.txt; do
  test -s "$file"
  git ls-files --error-unmatch "$file" >/dev/null
done
test -z "$(git ls-files -- sources/ffmpeg-source.tar.xz ui/src/media-engine/wasm/avcodec_audio.wasm)"
grep -Eq '^[a-f0-9]{64} [ *]ffmpeg-source\.tar\.xz$' sources/SHA256SUMS
if [[ ${1:-} == --preflight ]]; then exit 0; fi
test -s sources/ffmpeg-source.tar.xz
(cd sources && sha256sum --check --strict SHA256SUMS)
python3 -B scripts/source-package.py --verify
