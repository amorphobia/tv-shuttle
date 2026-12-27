# 构建和替换浏览器音频模块

TV Shuttle 从 C 源码构建 `avcodec_audio.wasm`，Git 中不存放编译结果。
[解码封装](avcodec_audio.c)、[变速内核](wsola.c) 和
[TypeScript 桥接](../decoder/ffmpeg-bridge.ts) 按 GPL-3.0-or-later 提供。
FFmpeg 的 libavcodec 和 libavutil 按 LGPL-2.1-or-later 使用，静态链接到同一个模块。
[运行库声明](../../../../LICENSES/WASM.txt) 保留工具链附带的许可。

## 从干净检出构建

使用 Linux 上的 Bash、GNU Make、tar、xz、curl、sha256sum 和
[Emscripten SDK](https://github.com/emscripten-core/emsdk) 3.1.64，连同该 SDK 的
Binaryen。先激活 SDK 并运行 `source /path/to/emsdk/emsdk_env.sh`。
Windows 可使用 WSL 或安装 Docker 后使用 `bash scripts/ci-wasm.sh`。
下面所有命令在仓库根目录执行。

```sh
bash scripts/rebuild-wasm.sh
sha256sum --check --strict build/wasm-record/SHA256SUMS
npm --prefix ui ci --ignore-scripts
npm --prefix ui test -- src/media-engine/decoder src/media-engine/audio
npm --prefix ui run build
go build -mod=readonly -trimpath -o tv-shuttle .
```

[入口脚本](../../../../scripts/rebuild-wasm.sh) 自动取得并核对
[确切的上游源码](../../../../sources/README.md)。[配置脚本](build-ffmpeg.sh)
关闭自动检测、网络、线程、汇编、GPL、nonfree 和 version3 组件，按白名单启用
AAC、AC-3、E-AC-3、MP2 和 MP3 及相应解析器。FFmpeg 7.1.1 未单列 wasm32，
禁用汇编后使用通用 C 实现。实际配置保存在 `build/wasm-record/`。
独立模式的 Emscripten 3.1.64 不链接 musl 的时区数据库，封装为 `__secs_to_zone`
提供可被替换的 UTC 实现，接口依据 musl 的 `time_impl.h`。
[链接规则](Makefile) 仅在 Binaryen 完成符号扩展指令降级并通过 MVP 校验后替换目标。
每次使用干净源码目录，默认保留在 `build/ffmpeg.*`，方便调试。

## 用修改后的库重新链接

可在自己的完整 FFmpeg 源码树中修改代码、替换静态库、重新链接，并调试这些修改。
以下步骤无需发布者私钥。保留匹配版本的公开接口和解析器，定制构建选项时同步调整
`build-ffmpeg.sh` 里的组件检查。

```sh
mkdir -p build/my-ffmpeg
tar -xJf sources/ffmpeg-source.tar.xz -C build/my-ffmpeg --strip-components=1
# 修改 build/my-ffmpeg 内的库源码，然后编译。
bash scripts/rebuild-wasm.sh --source "$PWD/build/my-ffmpeg"
# 也可单独重链已经编好的库。
make -B -C ui/src/media-engine/wasm FFMPEG="$PWD/build/my-ffmpeg"
npm --prefix ui test
npm --prefix ui run build
go build -mod=readonly -trimpath -o tv-shuttle .
```

替换后亦可直接启动前端开发服务器。发布者应给出与所用版本完全对应的源码、
修改及配置，定制源码不再适用原始归档的校验记录。

## 接口与回归

- 每个流有独立的解码器。`shuttle_open` 返回句柄，`shuttle_input` 暴露 64 KiB
  写入区。`shuttle_feed` 接收长度，返回五个 32 位字，依次为 PCM 地址、每声道帧数、
  采样率、声道数和早于本次输入的样本数。空输入冲刷尾帧。`shuttle_close` 释放资源。
  桥在下次调用前复制交错浮点数据，支持最多六声道和 AC-3 系列立体声降混。
- `wsola_*` 在正常速度直通，在变速时通过两阶段搜索挑选相似波形，所有声道共用
  同一偏移。变速时钟独立于匹配偏移，重置丢弃历史并保留速度。
- 外部配置仍可传入支持旧版解码接口的模块。它们由配置方提供。
  [测试素材生成脚本](../generate-fixtures.mjs) 和解码、时间拉伸测试覆盖实际输出。
