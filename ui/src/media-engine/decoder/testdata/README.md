# 解码器测试音频

本目录的七个音频文件与[生成脚本](../../generate-fixtures.mjs)采用 `GPL-3.0-or-later`。脚本用 FFmpeg 的 `aevalsrc` 逐声道合成 48 kHz 正弦测试信号，输入只包含数学表达式。第 `i` 个声道（从 1 起）使用振幅 0.4、初相位 `i / 7` 弧度。样本仅供离线测试。

| 文件 | 输入时长 | 频率（Hz） | 编码速率 | 帧数 |
| --- | --- | --- | --- | --- |
| `tone-48k-stereo.aac` | 1 s | 440、880 | 192 kb/s | 48 |
| `tone-48k-stereo.mp2` | 1 s | 440、880 | 256 kb/s | 42 |
| `tone-48k-stereo.mp3` | 1 s | 440、880 | 256 kb/s | 43 |
| `tone-48k-stereo.ac3` | 1 s | 440、880 | 192 kb/s | 32 |
| `tone-48k-stereo.eac3` | 1 s | 440、880 | 192 kb/s | 32 |
| `tone-48k-mono.mp2` | 1 s | 997 | 128 kb/s | 42 |
| `tone-48k-5.1ch.ac3` | 2 s | 331、557、773、53、1151、1601 | 448 kb/s | 63 |

编码器按完整帧输出，因此实际时长可能稍长。立体声 AC-3 的每帧恰好 768 字节，供分块与流末冲刷测试使用。单声道 MP2 共 42 帧，每帧 1,152 个样本。

## 复现

脚本一次生成七个音频文件和[三个解封装样本](../../demux/testdata/README.md)。参考环境为 Windows x64、Node.js 24.21.0、FFmpeg `9.1-full_build-www.gyan.dev`，启用了 lavfi、libmp3lame、libx264 和 libx265。生成时的 `ffmpeg.exe` SHA-256 为 `3ab4a9c404504ebff6662d6a48661db952f88ee7fb7d5949a711cad7a763b2cf`。这套工具只用于生成测试文件，独立于浏览器的音频 WASM 构建。

从仓库根目录运行。可用 `FFMPEG` 环境变量指定可执行文件的路径，默认从 PATH 查找。默认模式重新编码到内存并逐字节核对现有文件，输出每个生成结果的 SHA-256。其他编码器版本或构建可能产生不同字节。

```sh
node ui/src/media-engine/generate-fixtures.mjs --check
```

需要重新生成时使用 `--write`，它会覆盖这十个指定样本。安装好 UI 测试依赖并备好音频 WASM 后运行回归测试。

```sh
node ui/src/media-engine/generate-fixtures.mjs --write
node ui/src/media-engine/generate-fixtures.mjs --check
npm --prefix ui test -- src/media-engine/decoder/ffmpeg-bridge.wasm.test.ts
```
