# 音频库源码

TV Shuttle 使用 [FFmpeg 7.1.1 原始归档](https://ffmpeg.org/releases/ffmpeg-7.1.1.tar.xz)，
不附加补丁。归档在发布附件及完整对应源码包中命名为 `ffmpeg-source.tar.xz`。
Git 检出只含 [SHA256SUMS](SHA256SUMS)，首次构建由
[重建脚本](../scripts/rebuild-wasm.sh) 下载并校验。也可以事先将匹配的归档放在这里。

在仓库根目录运行下列命令。后两条命令会重新编译和测试真实的 WASM。

```sh
npm --prefix ui ci --ignore-scripts
bash scripts/rebuild-wasm.sh
npm --prefix ui test
```

从上游验证归档时，按 [FFmpeg 下载页](https://ffmpeg.org/download.html#verify)
核对发布密钥指纹。可用上游的 [分离签名](https://ffmpeg.org/releases/ffmpeg-7.1.1.tar.xz.asc)
对原始字节执行 `gpg --verify ffmpeg-7.1.1.tar.xz.asc sources/ffmpeg-source.tar.xz`。
下载流程只依赖固定 SHA-256。该摘要仅适用于分发的上游归档。

[构建与替换说明](../ui/src/media-engine/wasm/README.md) 介绍了工具链、配置、
如何修改库并重新链接。其他依赖及完整软件的获取方法见 [SOURCE.md](../SOURCE.md)。
