#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
"""Assemble corresponding source from Git objects and verified dependency releases."""
import base64
import hashlib
from http.client import IncompleteRead
import io
import json
import os
from pathlib import Path, PurePosixPath
import re
from subprocess import check_output, run
import sys
import tarfile
import time
from urllib.request import urlopen

sys.dont_write_bytecode = True
from package import NOTICES, build_version, read, require

OUTPUT = Path("build/tv-shuttle-source.tar.gz")
FFMPEG = "sources/ffmpeg-source.tar.xz"
WASM = "ui/src/media-engine/wasm/avcodec_audio.wasm"
RECORDS = ["build/wasm-record/" + name for name in (
    "config.h", "config_components.h", "toolchain.txt", "SHA256SUMS",
)]


def sha(data):
    return hashlib.sha256(data).hexdigest()


def fetch(url):
    # No local npmrc, authorization tokens, caches or repository credentials.
    for attempt in range(3):
        try:
            with urlopen(url, timeout=120) as response:
                data = response.read((256 << 20) + 1)
                size = response.headers.get("Content-Length")
                if size and len(data) < int(size):
                    raise IncompleteRead(data)
            require(0 < len(data) <= 256 << 20, "Invalid dependency size")
            return data
        except (OSError, IncompleteRead):
            if attempt == 2:
                raise
            time.sleep(2 ** attempt)


def ui_sources(add, offline=False):
    cache = Path(os.environ.get("TV_SHUTTLE_SOURCE_CACHE", "build/source-inputs"))
    pins = json.loads(read("scripts/ui-sources.json"))
    lock = json.loads(read("ui/package-lock.json"))["packages"]
    paths = {p for p, pkg in lock.items() if p and not pkg.get("dev")}
    paths.update("node_modules/" + name for name in pins["helpers"])
    packages = {p.split("node_modules/")[-1] + "@" + lock[p]["version"]: lock[p] for p in paths}
    require(packages.keys() == pins["revisions"].keys(), "Review changed UI dependencies and pin source commits")
    snapshots = set()
    for package, pkg in sorted(packages.items()):
        url = pkg["resolved"]
        require(url.startswith("https://registry.npmjs.org/"), "Unexpected npm registry")
        name = "npm/" + package + ".tgz"
        data = read(cache / name) if offline else fetch(url)
        integrity = "sha512-" + base64.b64encode(hashlib.sha512(data).digest()).decode()
        require(integrity == pkg["integrity"], f"npm integrity failed: {package}")
        with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as tar:
            root = tar.next().name.split("/")[0]
            manifest = json.load(tar.extractfile(root + "/package.json"))
            require(package == manifest["name"] + "@" + manifest["version"], "Wrong npm package")
        add("sources/" + name, data)
        revision = pins["revisions"][package]
        # The published @types/react declaration files are the source.
        if package.startswith("@types/react@") and revision is None:
            continue
        require(re.fullmatch(r"[\w.-]+/[\w.-]+@[0-9a-f]{40}", revision), "Invalid source pin")
        snapshots.add(revision)
    for pin in sorted(snapshots):
        repo, commit = pin.split("@")
        name = "upstream/" + pin + ".tar.gz"
        data = read(cache / name) if offline else fetch(f"https://codeload.github.com/{repo}/tar.gz/{commit}")
        require(sha(data) == pins["sha256"][pin], "Upstream archive checksum mismatch: " + pin)
        with tarfile.open(fileobj=io.BytesIO(data), mode="r:gz") as tar:
            require(tar.next().name.rstrip("/").endswith("-" + commit), "Wrong upstream snapshot")
        add("sources/" + name, data)
    return sorted(packages)


def go_sources(add):
    # Include the union actually used on every published GOOS/GOARCH, including Android CGO.
    modules = set()
    for target in read("updater/platforms.txt").decode().split():
        system, arch = target.split("-")
        arm = arch[-1] if arch.startswith("armv") else ""
        env = dict(os.environ, GOOS=system, GOARCH="arm" if arm else arch, GOARM=arm,
                   CGO_ENABLED="1" if system == "android" else "0")
        deps = check_output(["go", "list", "-mod=readonly", "-buildvcs=false", "-deps", "-f",
                             "{{with .Module}}{{if not .Main}}{{.Path}}@{{.Version}}{{end}}{{end}}", "."],
                            env=env, text=True)
        modules.update(deps.split())
    require(modules, "Empty Go module graph")
    proxy = Path(check_output(["go", "env", "GOMODCACHE"], text=True).strip()) / "cache/download"
    sums = set(read("go.sum").decode().splitlines())
    raw = check_output(["go", "mod", "download", "-json", *sorted(modules)], text=True).strip()
    run(["go", "mod", "verify"], check=True)
    found = set()
    while raw:
        item, offset = json.JSONDecoder().raw_decode(raw)
        raw = raw[offset:].strip()
        name, version = item["Path"], item["Version"]
        found.add(name + "@" + version)
        for key, suffix in [("Sum", ""), ("GoModSum", "/go.mod")]:
            require(f"{name} {version}{suffix} {item[key]}" in sums, "Unpinned module: " + name)
        for key in ("Zip", "GoMod", "Info"):
            path = Path(item[key])
            data = read(path)
            if key == "Info":
                info = json.loads(data)
                data = json.dumps({k: info[k] for k in ("Version", "Time")}).encode()
            add("sources/go-proxy/" + path.relative_to(proxy).as_posix(), data)
    require(found == modules, "Missing Go module")
    return sorted(modules)


def project_files(commit):
    # Host checkout settings must not rewrite source bytes in release archives.
    raw = check_output(["git", "-c", "core.autocrlf=false", "archive", "--format=tar", commit])
    with tarfile.open(fileobj=io.BytesIO(raw)) as git:
        for entry in git:
            if entry.isdir():
                continue
            require(entry.isfile() and entry.name not in (FFMPEG, WASM)
                    and not {".git", ".rtsp-local", "node_modules"} & set(PurePosixPath(entry.name).parts),
                    "Unexpected tracked source entry: " + entry.name)
            yield entry.name, git.extractfile(entry).read(), entry.mode & 0o755


def verify(commit):
    expected = read(str(OUTPUT) + ".sha256").decode().strip()
    require(expected == f"{sha(read(OUTPUT))}  {OUTPUT.name}", "Source archive digest mismatch")
    checksums = {}
    with tarfile.open(OUTPUT, "r|gz") as archive:
        for member in archive:
            path = PurePosixPath(member.name)
            require(member.isfile() and path.parts[0] == "tv-shuttle" and ".." not in path.parts,
                    "Unsafe source archive entry")
            name = path.relative_to("tv-shuttle").as_posix()
            require(name not in checksums, "Duplicate source archive entry")
            data = archive.extractfile(member).read()
            checksums[name] = sha(data)
            if name == "sources/build.json":
                metadata = json.loads(data)
                require(metadata["commit"] == commit, "Wrong source commit")
                require(metadata["version"] == build_version(), "Wrong source version")
    for name, data, _ in project_files(commit):
        require(checksums.get(name) == sha(data), "Source differs from the tagged commit: " + name)
    for path in [*NOTICES, *RECORDS, FFMPEG, "sources/build.json", "scripts/rebuild-wasm.sh",
                 "scripts/build-android.sh", "scripts/build.sh", "ui/package-lock.json", "go.sum"]:
        require(path in checksums, f"Missing source: {path}")
    require(checksums[FFMPEG] == read("sources/SHA256SUMS").decode().split()[0], "Wrong FFmpeg source")
    for prefix in ("sources/npm/", "sources/upstream/", "sources/go-proxy/"):
        require(any(p.startswith(prefix) for p in checksums), "Missing " + prefix)
    manifest = checksums.pop("SOURCE-SHA256SUMS")
    require(manifest == sha(index(checksums)), "Source file integrity failure")


def index(checksums):
    return "".join(f"{checksums[p]}  {p}\n" for p in sorted(checksums)).encode()


def check_inputs(manifest, paths, base=Path(".")):
    # Accept only the exact allowlist. Do not follow paths supplied by a manifest.
    expected = {f"{sha(read(base / name))}  {name}" for name in paths}
    lines = [re.sub(r"^([0-9a-f]{64}) \*", r"\1  ", line) for line in read(manifest).decode().splitlines()]
    require(len(lines) == len(expected) and set(lines) == expected, f"Input checksum error: {manifest}")


def build(commit, offline):
    require(not check_output(["git", "status", "--porcelain"]), "Build sources from a clean checkout")
    check_inputs("sources/SHA256SUMS", ["ffmpeg-source.tar.xz"], Path("sources"))
    check_inputs(RECORDS[-1], [WASM, *RECORDS[:-1]])
    require(read("build/wasm-record/toolchain.txt").splitlines()[0] == b"input=ffmpeg-7.1.1",
            "Release requires the unmodified pinned FFmpeg source")
    OUTPUT.parent.mkdir(exist_ok=True)
    with tarfile.open(OUTPUT, "w:gz", compresslevel=1) as archive:
        checksums = {}

        def add(name, data, mode=0o644):
            path = PurePosixPath(name)
            require(name not in checksums and not path.is_absolute() and ".." not in path.parts,
                    "Duplicate or unsafe source path")
            info = tarfile.TarInfo("tv-shuttle/" + name)
            info.mode, info.size = mode, len(data)
            archive.addfile(info, io.BytesIO(data))
            checksums[name] = sha(data)

        # Never archive the working directory. Only tracked source and named build inputs.
        for name, data, mode in project_files(commit):
            add(name, data, mode)
        for path in [FFMPEG, *RECORDS]:
            add(path, read(path))
        metadata = dict(commit=commit, version=build_version(),
                        wasm_sha256=sha(read(WASM)), go=check_output(["go", "env", "GOVERSION"], text=True).strip(),
                        go_modules=go_sources(add), npm_packages=ui_sources(add, offline))
        add("sources/build.json", (json.dumps(metadata, indent=2) + "\n").encode())
        add("SOURCE-SHA256SUMS", index(checksums))
    Path(str(OUTPUT) + ".sha256").write_bytes(f"{sha(read(OUTPUT))}  {OUTPUT.name}\n".encode())


if __name__ == "__main__":
    os.environ["GOWORK"] = "off"
    revision = check_output(["git", "rev-parse", "HEAD"], text=True).strip()
    args = sys.argv[1:]
    require(args in ([], ["--verify"], ["--offline"], ["--prefetch"]),
            "Usage: python3 scripts/source-package.py [--verify | --offline | --prefetch]")
    if args == ["--prefetch"]:
        def save(name, data):
            target = Path("build/source-inputs") / PurePosixPath(name).relative_to("sources")
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_bytes(data)

        go_sources(lambda path, data: None)  # Warm and verify the normal GOMODCACHE.
        ui_sources(save)
        print("Verified Go cache and build/source-inputs")
        sys.exit(0)
    if args != ["--verify"]:
        offline = args == ["--offline"]
        if offline:
            os.environ.update(GOPROXY="off", GONOPROXY="none", GOTOOLCHAIN="local")
        build(revision, offline)
    verify(revision)
    print("Verified", OUTPUT, revision)
