# TV Shuttle 的许可与来源

## 组合程序

TV Shuttle 组合程序采用 **GPL-3.0-or-later**。你可以按照自由软件基金会发布的
[GNU 通用公共许可证第 3 版](LICENSE)或自行选择的任何后续版本，使用、修改和再分发该程序。
在适用法律允许的范围内，程序不提供任何担保，包括对适销性和特定用途适用性的担保。
项目同时保留继承源码的 [MPL-2.0](LICENSES/MPL-2.0.txt) 权利和第三方组件的原有许可。

本版采用独立源码快照。上游和回看分支的提交号用于记录出处，获取本版源码请看
[对应源码与重建说明](SOURCE.md)。感谢 qist、Xuesong Peng 和所有参与 TVGate 的贡献者。
TV Shuttle 由独立维护者开发和发布，不代表上游项目。

## 文件适用范围

| 文件或组件 | 来源与许可 |
| --- | --- |
| 从 TVGate 继承的 MPL 源文件及其修改 | 保留 MPL-2.0。随组合程序分发时，符合下节条件的部分同时按 GPL-3.0-or-later 提供。 |
| 原生回看、配置加载、认证与 HTTP 接入 | 继承自下列回看分支，保留 MPL-2.0。包括 `internal/rtspreplay/`、`config/load/replay.go` 和 `handler/replay_handler.go`。 |
| 本项目独立实现的音频桥接和编解码封装 | `ui/src/media-engine/decoder/ffmpeg-bridge.ts`、`ui/src/media-engine/wasm/avcodec_audio.c` 和同目录的 `wsola.c` 采用 GPL-3.0-or-later。FFmpeg 库本身的许可见第三方声明。 |
| 构建和打包工具 | `ui/src/media-engine/wasm/` 下的 `Makefile` 和 `build-ffmpeg.sh`、`scripts/` 下的 `rebuild-wasm.sh`、`ci-wasm.sh` 和 `source-package.py` 采用 GPL-3.0-or-later。 |
| 新测试素材与启动脚本 | `ui/src/media-engine/generate-fixtures.mjs`、由该脚本生成的测试素材和 `doc/tv-shuttle` 采用 GPL-3.0-or-later。 |
| 其他项目文件 | 保留已有文件声明，包括带 `SPDX-License-Identifier: MPL-2.0` 的脚本和测试。另有说明的第三方或历史材料适用各自条款。 |
| 外部模块、前端依赖、工具链运行库与镜像软件包 | 见[第三方声明](THIRD-PARTY-NOTICES)及 `LICENSES/`。 |

## 保留 MPL 源码权利

播放器的 `ui/src/media-engine/worker/transmux-worker.ts` 导入独立的 GPL 音频桥接模块，
`ui/src/media-engine/decoder/builtin-wasm.ts` 引入编译后的音频解码器，`web/spa.go` 将构建后的前端嵌入
Go 程序。这些代码在不同源文件中共同构成 TV Shuttle。

依据 [MPL-2.0 第 3.3 节](LICENSES/MPL-2.0.txt)，
对实际参与这项组合且未落入第 1.5 节所列不兼容情形的 MPL 代码，本项目在保留 MPL-2.0 的同时，
另按 GPL-3.0-or-later 提供。接收者可以选择其中任一许可再分发这些代码。修改已有 MPL
文件或把其中的代码移入新文件时，本项目仍按 MPL 提供对应的可修改源文件和修改内容，
保留原有许可、署名、专利和免责声明。独立的 GPL 实现保留在单独文件中。

上述选项不扩展到单独分发的无关材料、不符合上述兼容条件的文件或适用其他条款的第三方材料。
根目录的 GPL 正文不变更旧版本的授权。原 MPL 正文末尾的 Exhibit B 是许可证范本的一部分。
有关适用条件及文件声明的说明，参见 [Mozilla 组合指南](https://www.mozilla.org/en-US/MPL/2.0/combining-mpl-and-gpl/)
及 [MPL FAQ 第 14、22、25 问](https://www.mozilla.org/en-US/MPL/2.0/FAQ/)。

## 快照来源

- **TVGate** 的基线为 `qist/tvgate` 提交 `27ed6b27570437454592d8ee8548226427507df9`。
  当时的根许可证原文保存在 `LICENSES/MPL-2.0.txt`，Git blob 为
  `d0a1fa1482eea82e19510e7920cbe3a03e41f691`。
- **TVGate [v3.5.0](https://github.com/qist/tvgate/tree/b7952c9d609620f51da781a09ac2cef706d15c1e)**（`b7952c9d609620f51da781a09ac2cef706d15c1e`）
  恢复采用 [MPL-2.0](https://github.com/qist/tvgate/blob/b7952c9d609620f51da781a09ac2cef706d15c1e/README.md#L345-L352)，
  许可证与上述副本相同。后续移植取自该快照，未合并中间的 MITNC 版本。以下改动及其测试保留 MPL-2.0。
  - `tasks/cron.go` 的 31 日边界修复，并补测跨日调度。
  - `player/epg.go`、`player/handler.go` 的多源 XMLTV 拉取、别名与节目简介解析。TV Shuttle 限制并发量，并为模板源增加解压上限。
  - `player/epg_export.go`、`player/channel_lookup.go`、频道管理、HTTP 路由及管理页的 XMLTV 导出。移植时统一频道匹配，增加缓存容量限制和重载失效处理。
  - `player/logo.go`、订阅解析、台标配置、HTTP 接口和管理页的多来源台标支持。TV Shuttle 增加探测限流与内存缓存，并在 H5 频道列表和播放浮层接入回退。
- **原生 TCP 回看** 来自 `amorphobia/tvgate` 的 `feature/rtsp-replay`，
  起点之后依次为 `69d8ff9`、`6aeea58`、`0ac7ef7`、`8c7a31d`、`945a96f`，
  至 `ab5e51424385dd697f0b6df4f50d88d97132a5a9`。
- **TV Shuttle** 于 2026 年 12 月 27 日启动独立维护。维护者更改了模块名、界面标识、会话与启动配置、
  构建、更新和发布流程，并替换了音频封装、测试素材和 OpenWrt 启动脚本。
  历史变更记录中的旧名称、版本和许可描述对应当时的项目。
