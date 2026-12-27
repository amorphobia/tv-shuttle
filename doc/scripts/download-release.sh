#!/usr/bin/env bash
# Download one or more complete signed packages without flattening the binaries.
# Usage: bash doc/scripts/download-release.sh vX.Y.Z [linux-amd64 windows-amd64 ...]
set -euo pipefail
root="$(cd "$(dirname "$0")/../.." && pwd)"
version=${1:?Provide a release tag}
shift
[[ $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]] || { echo "Invalid release tag" >&2; exit 1; }
repo=amorphobia/tv-shuttle
dest="$root/download/$version"
mkdir -p "$dest"
if ! (( $# )); then set -- $(cat "$root/updater/platforms.txt"); fi
for platform in "$@"; do
    grep -Fxq -- "$platform" "$root/updater/platforms.txt" || { echo "Unknown platform" >&2; exit 1; }
    file="tv-shuttle-$platform.zip"
    for suffix in '' .dgst .sig; do
        curl -fsSL --proto '=https' --proto-redir '=https' -o "$dest/$file$suffix" \
          "https://github.com/$repo/releases/download/$version/$file$suffix"
    done
    expected=$(awk '/^SHA2-256= /{print $2}' "$dest/$file.dgst")
    test -s "$dest/$file.sig"
    [[ $expected =~ ^[[:xdigit:]]{64}$ && $(sha256sum "$dest/$file" | cut -d' ' -f1) == "$expected" ]]
done
echo "SHA-256 checked. Verify signatures with the trusted release key before installation."
if command -v 7z >/dev/null; then
    archive="$root/download/tv-shuttle-$version.7z"
    [[ ! -e $archive ]] || { echo "Archive already exists" >&2; exit 1; }
    files=()
    for platform in "$@"; do
        files+=("tv-shuttle-$platform.zip" "tv-shuttle-$platform.zip.dgst" "tv-shuttle-$platform.zip.sig")
    done
    (cd "$dest" && 7z a -t7z "$archive" "${files[@]}")
fi
