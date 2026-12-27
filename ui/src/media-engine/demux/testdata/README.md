# 解封装测试素材

本目录的三个视频文件与[生成脚本](../../generate-fixtures.mjs)采用 `GPL-3.0-or-later`。画面来自 FFmpeg 的 `testsrc2` 动态测试图，音轨来自 `sine` 生成的 997 Hz 单频测试信号。所有输入均在本机合成，无外部录制、节目片段或网络流。

| 文件 | 图像 | 音频 | 验证内容 |
| --- | --- | --- | --- |
| `test-h264.flv` | H.264 Main，320×180，15 fps，23 帧 | AAC-LC，48 kHz 单声道，72 帧 | 关键帧、B 帧、时间戳、分块和转封装 |
| `test-h265.flv` | H.265 Main，320×180，15 fps，23 帧 | AAC-LC，48 kHz 单声道，72 帧 | Enhanced-RTMP、hvc1、VPS/SPS/PPS 和 hvcC |
| `test-h264-interlaced.mpegts` | H.264 Main，320×240，25 fps，10 帧 | 无 | 隔行扫描，上场优先（`tt`） |

FLV 使用 1.5 秒测试图和 64 kb/s 音轨。MPEG-TS 使用 50 fps 测试图，经 `tinterlace=interleave_top` 配对后编码。测试直接读取这些文件，常规测试无需安装 FFmpeg。

## 复现

见[参考工具版本与写入说明](../../decoder/testdata/README.md)。在仓库根目录运行以下命令即可重新编码并核对文件。只有显式传入 `--write` 才会覆盖样本。

```sh
node ui/src/media-engine/generate-fixtures.mjs --check
npm --prefix ui test -- src/media-engine/demux/flv-demuxer.test.ts src/media-engine/demux/h265-parser.test.ts src/media-engine/demux/ts-demuxer.test.ts src/media-engine/pipeline/transmux-pipeline.flv.test.ts
```
