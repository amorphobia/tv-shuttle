# 版本查询、更新与发布验证

## 运行时

版本列表来自 `https://api.github.com/repos/amorphobia/tv-shuttle/releases`。没有发布时显示空列表，网络或响应错误单独报告。列表及 ZIP 按[加速配置](GITHUB.md)尝试主地址、备用地址和直连。校验文件优先直连。任何失败都不会改用原项目。用户配置的通用仓库同步不受此限制。

Windows、Android、无法识别的目标和未嵌入有效 Ed25519 公钥的构建只允许查询。启用更新时，程序先检查 ZIP 的 SHA-256、签名和内容。任何一项缺失或不符都会中止操作。验证通过后只提取根目录下的目标程序，再进行备份和重启。请保留单独的配置和程序备份。

例如 `tv-shuttle-linux-amd64.zip` 的两个附属文件为 `tv-shuttle-linux-amd64.zip.dgst` 和 `tv-shuttle-linux-amd64.zip.sig`。前者含 `SHA2-256= <hex>`，后者为对最终 ZIP 的 32 字节 SHA-256 摘要所作的 Ed25519 签名，采用 Base64 编码。包内 `RELEASE` 记录以空格分隔的平台和版本，末尾为 LF。摘要不能替代签名。

## 手工安装

仅从[本仓发布页](https://github.com/amorphobia/tv-shuttle/releases)获取指定版本。确认有独立可信来源提供的发布公钥后再安装。可以用 `bash doc/scripts/download-release.sh "$VERSION" linux-amd64` 获取完整 ZIP、摘要及签名。脚本比较摘要，仍需另验签。以下命令适用于提供 Ed25519 支持的 OpenSSL 3，公钥文件为可信的 PEM 格式。

```sh
set -eu
file=tv-shuttle-linux-amd64.zip
test "$(cat "$file.dgst")" = "SHA2-256= $(sha256sum "$file" | cut -d' ' -f1)"
openssl dgst -sha256 -binary "$file" > digest.bin
openssl base64 -d -A -in "$file.sig" -out signature.bin
openssl pkeyutl -verify -pubin -inkey release-public.pem -rawin -in digest.bin -sigfile signature.bin
test "$(unzip -p "$file" RELEASE)" = "linux-amd64 $VERSION"
```

## 维护者构建和核验

普通 CI 在 `master`、PR 和手动检查中只读运行。请在干净的 Git 检出中按以下顺序演练。
Docker Buildx 的编译阶段以普通用户运行，按 [FFmpeg 固定摘要](../sources/SHA256SUMS)
校验输入，导出音频模块、原始源码和 `build/wasm-record/` 构建记录。也可以在具备
[本地工具链](../sources/README.md) 的环境下用 `bash scripts/rebuild-wasm.sh` 完成第一步。

```sh
set -eu
bash scripts/ci-wasm.sh
export REVISION="$(git rev-parse HEAD)"
make web-ui
npm --prefix ui run type-check
npm --prefix ui test
python3 -B scripts/source-package.py
python3 -B scripts/source-package.py --verify
```

源码包 `build/tv-shuttle-source.tar.gz` 取自当前提交。脚本另行加入经校验的 FFmpeg 原始归档、
编译记录、各目标实际使用的 Go 模块、前端运行时及浏览器辅助代码对应的 npm 包和上游源码。
请按 [SOURCE.md](../SOURCE.md) 在另一目录解包、核验和重建。发布 ZIP 内的 `SOURCE.md`
记录该源码包的下载地址和 SHA-256，核对前请先验证 ZIP 签名。

若要离线组装源码包，在联网环境执行 `python3 -B scripts/source-package.py --prefetch`，
预热本机 Go 模块缓存并写入 `build/source-inputs/`。之后在同一版本的干净检出准备好
FFmpeg 归档、WASM 和构建记录，再执行 `python3 -B scripts/source-package.py --offline`。
跨目录可将 `TV_SHUTTLE_SOURCE_CACHE` 设为该 `source-inputs` 的绝对路径，并复用
同一 `GOMODCACHE`。离线选项仅控制源码组装，首次准备工具链和前端构建依赖仍需提前取源。

修改依赖后，复查 [前端源码清单](../scripts/ui-sources.json)。核对 npm 发布包的完整性和实际
上游提交，登记新快照的 SHA-256。若固定提交的归档字节变化，须复核来源和内容后再更新校验值。
重新生成并审核第三方声明。不要把本机缓存、编译后的 WASM 或下载的 FFmpeg 归档纳入 Git。

## 发布授权

1. 只对本仓受保护的正式标签 `vX.Y.Z` 启用发布。目标提交须属于 `master` 历史，标签与
   `config/version` 一致。为 `release` 和 `image-release` 环境设置审批与标签限制。普通分支、
   PR 和手动事件无法直接发布。
2. 配置 `TV_SHUTTLE_UPDATE_PUBKEY` 为 32 字节公钥的十六进制。编译阶段只读取公钥。
   构建使用 `-X github.com/amorphobia/tv-shuttle/config.Version=…` 和
   `-X github.com/amorphobia/tv-shuttle/updater.updatePublicKeyHex=…`。
   仅在受保护的 `release` 环境 Secret 设置 `TV_SHUTTLE_SIGNING_KEY`，使用 Ed25519 种子或
   私钥的十六进制。签名工具检查密钥配对，缺少签名会使发布失败。
3. 发布 ZIP 前逐项核准各平台程序、页面、音频测试、许可、完整对应源码、摘要和安装回退方案。
   按次设置仓库变量 `TV_SHUTTLE_RELEASE_TAG`，值与本次标签完全相同。发布页同时提供源码包、
   相应摘要、FFmpeg 归档和校验清单，不覆盖现有附件。
4. 镜像独立授权。先复核各平台基础镜像和 Alpine 软件包对应源码、许可与构建配方，完成必要的取源
   和交付安排。确认后才可把 `TV_SHUTTLE_IMAGE_TAG` 和 `TV_SHUTTLE_APK_SOURCES_TAG` 都设为
   本次标签。只有 `distribution` 阶段携带核验过的完整应用源码包。本地默认构建用于开发。
   发布仅推送 `ghcr.io/amorphobia/tv-shuttle:<标签>`。完成后清除本次所有授权变量。
