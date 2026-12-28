# TV Shuttle v0.1.0-dev 开发说明

`latest` 跟随 `master` 更新，开发版号包含提交短哈希。版本标签使用独立发布页，程序版本号与标签一致。TVGate 的旧标签、Android 应用商店版本和容器标签不属于本项目。

## 面向使用者

- 可执行文件统一为 `tv-shuttle`，Windows 使用 `tv-shuttle.exe`。新默认容器路径为 `/etc/tv-shuttle/config.yaml`，旧挂载的保留方法见[安装说明](../README.md)。
- 既有 YAML 和自定义口令继续使用。首次初始化支持新旧环境变量。凭据文件和浏览器登录状态见 [Web 管理](WEB.md)。
- [原生 TCP 回看](RTSP-REPLAY.md)默认关闭。普通 RTSP、组播、PHP、EPG 与 H5 播放器继续使用原接口。回看失败不会静默切到直播。
- 版本查询、包下载和签名只使用新仓。Windows、Android 及未配置更新公钥的构建保留只读查询。

## 许可和构建变化

组合程序采用 [GPL-3.0-or-later](../LICENSING.md)，保留继承文件适用的 MPL-2.0 和第三方许可。公开版本从本版源码快照开始。

- 新的音频解码和变速模块从 FFmpeg 7.1.1 及本项目 C 源码构建。首次从 Git 检出时，请先运行 `bash scripts/rebuild-wasm.sh`，再构建前端。详见[源码与重建](../SOURCE.md)。
- 测试音视频由[生成脚本](../ui/src/media-engine/generate-fixtures.mjs)合成。播放器更新了时间轴拖动、画中画、触摸手势和音频恢复处理。
- 正式发布将同时提供完整对应源码包、检验摘要、FFmpeg 源码及构建记录。

## 发行准备

每个[目标](../updater/platforms.txt)提供一个 ZIP 和对应的 `.zip.dgst`。已签名版本另附 `.zip.sig`。归档内含稳定程序名、平台与版本标记、项目说明、许可证、第三方声明及对应源码入口。Linux 包还附带 systemd 单元。

发布前须完成[第三方来源核查](../THIRD-PARTY-NOTICES)、[对应源码交付](../SOURCE.md)和各平台验证。启用自更新前需配置签名环境。版本发布与容器发布分别授权。见[更新与发布检查](UPDATE-SECURITY.md)。旧版记录见 [TVGate 历史变更](CHANGELOG.md)。
