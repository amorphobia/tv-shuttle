#!/usr/bin/env python3
# SPDX-License-Identifier: MPL-2.0
"""Create a single platform ZIP and SHA-256 sidecar from an explicit allowlist."""
from hashlib import sha256
from pathlib import Path
from subprocess import check_output
import os
import re
import sys
import zipfile

NOTICES = [
    "README.md", "LICENSE", "THIRD-PARTY-NOTICES", "SOURCE.md",
    "LICENSES/Go.txt", "LICENSES/UI.txt", "LICENSES/LGPL-2.1-or-later.txt",
    "LICENSES/GPL-2.0.txt", "LICENSES/MPL-2.0.txt", "LICENSES/WASM.txt", "LICENSING.md",
]


def require(ok, message):
    if not ok:
        raise SystemExit(message)


def read(path):
    path = Path(path)
    require(path.is_file() and not path.is_symlink() and path.stat().st_size, f"Missing or unsafe: {path}")
    return path.read_bytes()


def build_version():
    return os.getenv("VERSION") or check_output(["sh", "scripts/version.sh"], text=True).strip()


def valid_version(version):
    part = r"[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*"
    return len(version) <= 128 and re.fullmatch(
        rf"v[0-9]+\.[0-9]+\.[0-9]+(?:-{part})?(?:\+{part})?", version)


def release_tag(version):
    """Only push events in the upstream repository can produce public packages."""
    if os.getenv("GITHUB_EVENT_NAME") != "push" or os.getenv("GITHUB_REPOSITORY") != "amorphobia/tv-shuttle":
        return None
    require(valid_version(version), "Invalid version")
    ref = os.getenv("GITHUB_REF")
    if ref == "refs/heads/master":
        require(version == check_output(["sh", "scripts/version.sh"], text=True,
                env=dict(os.environ, VERSION="", REVISION=os.environ["GITHUB_SHA"])).strip(),
                "Development version mismatch")
        require(not os.getenv("TV_SHUTTLE_UPDATE_PUBKEY"), "Development builds must not enable self-update")
        return "latest"
    require(ref == "refs/tags/" + version, "Tag/version mismatch")
    return version


def check_build(exe, platform, version):
    binary = read(exe)
    require(8 << 20 <= len(binary) <= 256 << 20, "Executable outside updater size limits")
    metadata = check_output(["go", "version", "-m", str(exe)], text=True)
    require("\tpath\tgithub.com/amorphobia/tv-shuttle\n" in metadata, "Unexpected module")
    system, arch = platform.split("-")
    if arch.startswith("armv"):
        require(re.search(r"\bGOARM=" + arch[-1] + r"(?:,|\s)", metadata), "Wrong ARM version")
        arch = "arm"
    for key, value in [("GOOS", system), ("GOARCH", arch)]:
        require(f"\tbuild\t{key}={value}\n" in metadata, f"Wrong {key}")
    # Go -X string symbols are NUL terminated. The embedded config/version file
    # has a trailing newline and survives even when an override is applied.
    require(version.encode() + b"\0" in binary, "Missing linker version")
    pubkey = os.getenv("TV_SHUTTLE_UPDATE_PUBKEY")
    if pubkey:
        require(re.fullmatch("[0-9a-fA-F]{64}", pubkey) and pubkey.encode() + b"\0" in binary,
                "Missing update key")
    dist = Path("web/dist")
    for html in ["index.html", "player.html"]:
        require(read(dist / html) in binary, f"Missing or stale embedded {html}")
    decoder = read("ui/src/media-engine/wasm/avcodec_audio.wasm")
    require(decoder in binary and any(read(p) == decoder for p in (dist / "assets").glob("*.wasm")),
            "Embedded decoder differs from the rebuilt WASM")
    for ext in ["wasm", "js", "css", "gz"]:
        assets = sorted((dist / "assets").glob("*." + ext))
        require(assets and all(read(file) in binary for file in assets), f"Missing or stale {ext} assets")
    return binary


def package(platform, version):
    require(platform in read("updater/platforms.txt").decode().split(), "Unknown platform")
    require(valid_version(version), "Invalid version")
    commit = check_output(["git", "rev-parse", "HEAD"], text=True).strip()
    require(re.fullmatch("[0-9a-f]{40}", commit), "Invalid commit")
    tag = release_tag(version)
    if tag:
        require(not check_output(["git", "status", "--porcelain"]), "Dirty release tree")
    exe = "tv-shuttle.exe" if platform.startswith("windows-") else "tv-shuttle"
    binary = check_build(Path("build") / platform / exe, platform, version)
    materials = {name: read(name) for name in NOTICES}
    materials["RELEASE"] = f"{platform} {version}\n".encode()
    materials["SOURCE.md"] += f"\n\n[{version} · {commit}](https://github.com/amorphobia/tv-shuttle/tree/{commit})\n".encode()
    if tag:
        source = "tv-shuttle-source.tar.gz"
        digest = read(f"build/{source}.sha256").decode().strip()
        require(re.fullmatch(r"[a-f0-9]{64}  tv-shuttle-source\.tar\.gz", digest), "Missing source digest")
        url = f"https://github.com/amorphobia/tv-shuttle/releases/download/{tag}/{source}"
        materials["SOURCE.md"] += f"\n[完整对应源码]({url})\n\nSHA-256 `{digest.split()[0]}`\n".encode()
        if tag == "latest":
            materials["SOURCE.md"] += "开发版附件随 master 更新，请同时保存本次源码包并核对摘要。\n".encode()
    if platform.startswith("linux-"):
        materials["tv-shuttle.service"] = read("doc/tv-shuttle.service")
    dest = Path("build") / f"tv-shuttle-{platform}.zip"
    with zipfile.ZipFile(dest, "w", compression=zipfile.ZIP_DEFLATED) as archive:
        info = zipfile.ZipInfo(exe)
        info.create_system = 3
        info.external_attr = 0o100755 << 16
        archive.writestr(info, binary, compress_type=zipfile.ZIP_DEFLATED)
        for name, data in materials.items():
            archive.writestr(name, data)
    with zipfile.ZipFile(dest) as archive:
        require(archive.testzip() is None, "Corrupt ZIP")
    require(1 << 20 <= dest.stat().st_size <= 256 << 20, "Package outside updater size limits")
    digest = sha256(read(dest)).hexdigest()
    Path(str(dest) + ".dgst").write_bytes(f"SHA2-256= {digest}\n".encode())
    print(dest, digest)


if __name__ == "__main__":
    if len(sys.argv) != 3:
        raise SystemExit("Usage: python3 scripts/package.py PLATFORM VERSION")
    package(*sys.argv[1:])
