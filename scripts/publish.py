#!/usr/bin/env python3
# SPDX-License-Identifier: MPL-2.0
"""Verify the release set and publish only the tag selected by the push event."""
import json
import os
from hashlib import sha256
from pathlib import Path
import re
from subprocess import check_output, run
import sys
import zipfile

from package import read, release_tag, require

REPO = "amorphobia/tv-shuttle"
SOURCE = "build/tv-shuttle-source.tar.gz"


def preflight(version):
    tag = release_tag(version)
    require(tag, "Publishing requires a push to the upstream repository")
    key = os.getenv("TV_SHUTTLE_UPDATE_PUBKEY")
    if key:
        require(re.fullmatch("[a-fA-F0-9]{64}", key), "Invalid update public key")
        require(os.getenv("GITHUB_REF_PROTECTED") == "true", "Signing requires a protected version tag")
    return tag


def verified_assets(version, signed):
    digest = sha256(read(SOURCE)).hexdigest()
    require(read(SOURCE + ".sha256").decode().strip() == digest + "  " + Path(SOURCE).name,
            "Wrong source digest")
    assets = [SOURCE, SOURCE + ".sha256", "sources/ffmpeg-source.tar.xz", "sources/SHA256SUMS"]
    for target in read("updater/platforms.txt").decode().split():
        path = f"build/tv-shuttle-{target}.zip"
        expected = "SHA2-256= " + sha256(read(path)).hexdigest()
        require(read(path + ".dgst").decode().strip() == expected, "Wrong digest: " + path)
        with zipfile.ZipFile(path) as archive:
            require(archive.read("RELEASE") == f"{target} {version}\n".encode(), "Wrong package: " + path)
            require(digest.encode() in archive.read("SOURCE.md"), "Wrong source reference: " + path)
        assets.extend([path, path + ".dgst"])
        if signed:
            read(path + ".sig")
            assets.append(path + ".sig")
    return assets


def api(path):
    return json.loads(check_output(["gh", "api", f"repos/{REPO}/{path}"]))


def gh(*args):
    run(["gh", *args], check=True)


def publish(tag, version, commit, signed, assets):
    notes = (f"Build `{version}` · [Source and licenses](https://github.com/{REPO}/blob/{commit}/SOURCE.md)\n\n"
             "Complete source archive: tv-shuttle-source.tar.gz.\n\n")
    if not signed:
        notes += "Unsigned packages for manual installation only. Self-update is disabled."
    title = f"TV Shuttle {version}"
    if tag != "latest":
        # Versioned releases are create-only. Never move or replace a version tag.
        target = api("git/ref/tags/" + tag)["object"]
        while target["type"] == "tag":  # Peel annotated tags.
            target = api("git/tags/" + target["sha"])["object"]
        require(target["type"] == "commit" and target["sha"] == commit,
                "Version tag no longer points to the tested commit")
        flags = ["--prerelease", "--latest=false"] if "-" in tag.split("+")[0] else []
        gh("release", "create", tag, "--verify-tag", "--title", title, "--notes", notes, *flags, *assets)
        return

    if api("git/ref/heads/master")["object"]["sha"] != commit:
        print("Skipping superseded master build", commit)
        return
    # Distinguish a genuinely missing release from authentication or API failures.
    pages = json.loads(check_output(["gh", "api", "--paginate", "--slurp",
                                     f"repos/{REPO}/releases?per_page=100"]))
    previous = next((r for page in pages for r in page if r["tag_name"] == "latest"), None)
    flags = ["--prerelease", "--latest=false", "--title", title, "--notes", notes]
    if previous:
        require(previous["prerelease"] and not previous["draft"] and not previous.get("immutable"),
                "Refusing to overwrite a non-rolling release")
        # Move the tag before replacing assets so tag protection cannot cause a partial upload.
        gh("api", "--method", "PATCH", f"repos/{REPO}/git/refs/tags/latest",
           "-f", "sha=" + commit, "-F", "force=true", "--silent")
        gh("release", "upload", "latest", "--clobber", *assets)
        gh("release", "edit", "latest", *flags)
    else:
        require(not any(ref["ref"] == "refs/tags/latest" for ref in api("git/matching-refs/tags/latest")),
                "Refusing to take over an existing latest tag without a rolling release")
        gh("release", "create", "latest", "--target", commit, *flags, *assets)


if __name__ == "__main__":
    version = os.environ["VERSION"]
    tag = preflight(version)
    if sys.argv[1:] == ["--preflight"]:
        sys.exit(0)
    require(sys.argv[1:] in ([], ["--check"]), "Usage: publish.py [--preflight|--check]")
    signed = bool(os.getenv("TV_SHUTTLE_UPDATE_PUBKEY"))
    assets = verified_assets(version, signed and len(sys.argv) == 1)
    if not sys.argv[1:]:
        commit = check_output(["git", "rev-parse", "HEAD"], text=True).strip()
        publish(tag, version, commit, signed, assets)
