# TV Shuttle 对应源码与重建

## 获取对应版本

正式发行时，在 [TV Shuttle 发布页](https://github.com/amorphobia/tv-shuttle/releases)
选择与程序相同的版本，下载 `tv-shuttle-source.tar.gz` 和同名的 `.sha256` 校验文件。
正式镜像内的源码包位于 `/app/`。在 Linux 的空目录中核验文件并解包。

```sh
sha256sum -c tv-shuttle-source.tar.gz.sha256
tar -xzf tv-shuttle-source.tar.gz
cd tv-shuttle
sha256sum -c SOURCE-SHA256SUMS
```

源码包的 `sources/build.json` 记录提交号和依赖版本。`sources/go-proxy/`、
`sources/npm/`、`sources/upstream/` 提供所收集的依赖和上游源码。
`build/wasm-record/` 保存音频库的配置、工具版本和校验记录。
建议在独立的工作副本中重建，保留发行包内的原始记录以便对照。

### 从 Git 检出

程序 ZIP 和镜像内的本文件还会附上相应提交的完整编号和源码链接。
也可将 `COMMIT` 设为该 40 位提交号，直接检出项目源码。Git 检出按构建脚本获取外部依赖。

```sh
git clone --no-checkout https://github.com/amorphobia/tv-shuttle.git
cd tv-shuttle
git checkout --detach "$COMMIT"
git rev-parse HEAD
```

开发构建未必对应正式标签，同一版本号也可能用于不同提交。自行构建时请保存提交号、
本地修改和编译参数。本版无需访问 TVGate 的旧开发仓库。

TV Shuttle 组合程序采用 [GPL-3.0-or-later](LICENSE)。继承的 MPL 源码及其修改
继续按 [MPL-2.0](LICENSES/MPL-2.0.txt) 提供。另见[各文件许可](LICENSING.md)
和[第三方声明](THIRD-PARTY-NOTICES)。

## 先构建音频模块

Git 中不保存生成的 WASM。先按 `sources/README.md` 和
`ui/src/media-engine/wasm/README.md` 准备 **emsdk 3.1.64** 和相应构建工具。
从源码根目录执行以下命令。

```sh
bash scripts/rebuild-wasm.sh
```

脚本使用 `sources/ffmpeg-source.tar.xz`。正式发行源码包附带此文件，
全新 Git 检出则由脚本下载并按 `sources/SHA256SUMS` 校验。
[FFmpeg 7.1.1 原始归档](https://ffmpeg.org/releases/ffmpeg-7.1.1.tar.xz)
的 SHA-256 为 `733984395e0dbbe5c046abda2dc49a5544e7e0e1e2366bba849222ae9e3a03b1`。
上游签名及核验方法见 [FFmpeg 下载说明](https://ffmpeg.org/download.html#verify)。

可以修改库和封装、重新链接并调试修改后的模块。替换库时，将下列路径改为准备好的
干净 FFmpeg 源码目录。此命令会在该目录内配置和编译库，再用本项目的 C 源码重新链接。

```sh
bash scripts/rebuild-wasm.sh --source /path/to/modified-ffmpeg
```

重新链接所需的 C 文件、Makefile、配置及后处理步骤均在本版源码中。生成
`ui/src/media-engine/wasm/avcodec_audio.wasm` 后，继续重建前端和主程序。

## 构建前端和主程序

使用满足 `go.mod` 要求的 Go、Node.js 24 和 npm。`ui/src/` 包含可修改的
TypeScript、TSX、样式和播放器源文件。设置 `REVISION` 以便管理页和播放器指向本版源码。
发行源码包的 `sources/build.json` 记录提交号和实际版本。Git 检出默认使用开发版号，
如需重建标签版本，请在执行下列命令前设置并导出 `VERSION` 为相应标签名。

```sh
if test -f sources/build.json; then
    export REVISION=$(node -p "require('./sources/build.json').commit")
    export VERSION=$(node -p "require('./sources/build.json').version")
else
    export REVISION="$(git rev-parse HEAD)"
    export VERSION="$(sh scripts/version.sh)"
fi
npm --prefix ui ci --ignore-scripts
npm --prefix ui test
npm --prefix ui run build
go build -mod=readonly -trimpath \
    -ldflags "-X github.com/amorphobia/tv-shuttle/config.Version=$VERSION" -o tv-shuttle .
./tv-shuttle -version
```

若没有可用的提交号，前端链接指向 `master` 的通用源码说明。Windows 将输出文件名
改为 `tv-shuttle.exe` 并运行 `.\tv-shuttle.exe -version`。默认开发版号来自 `config/version`，
以 `-dev` 结尾且提交号可用时追加 `+` 和提交号的前七位。
正式构建的平台、版本参数和公开验证密钥注入方式见同一提交的
`.github/workflows/release.yml`、`Makefile` 和 `scripts/build-android.sh`。
修改、重建和运行程序无需发布私钥。

### 测试素材

播放器测试使用本地合成的音频和视频。现成样本随源码提供，运行测试无需安装系统版
FFmpeg。要核对或重新生成素材，请参阅 `ui/src/media-engine/decoder/testdata/README.md`
和 `ui/src/media-engine/demux/testdata/README.md`。素材生成所用的 FFmpeg 命令行工具
与编入 WASM 的裁剪库分开维护。

## 维护发行材料

- `go.mod` 和 `go.sum` 记录 Go 模块及校验信息。可用 `go mod download -json`
  获取模块源码路径，用 `go version -m` 检查某个可执行文件的实际模块。
- `ui/package-lock.json` 和 `scripts/ui-sources.json` 记录前端依赖、完整性信息及上游版本。
  依赖或前端插件变化后，在前端构建完成的检出中运行 `node scripts/third-party-notices.mjs`
  并复核 `LICENSES/Go.txt` 与 `LICENSES/UI.txt`。
- 在完成上述构建的干净 Git 检出中，用 `python3 -B scripts/source-package.py`
  生成并核验发行源码包。构建需要网络以获取依赖归档。
- 容器内的 `LICENSES/Alpine-apk.txt` 和 `LICENSES/Alpine-packages.txt` 记录最终层安装的包。公开镜像前还需保留基础镜像
  摘要，对照 [Alpine 软件包](https://pkgs.alpinelinux.org/) 和
  [aports](https://gitlab.alpinelinux.org/alpine/aports) 收集对应源码、补丁、许可及构建配方。
