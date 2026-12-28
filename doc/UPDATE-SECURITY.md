# 版本查询、更新与发布验证

## 运行时

版本列表来自 `https://api.github.com/repos/amorphobia/tv-shuttle/releases`。列表跳过 `latest`、预发布版和草稿，没有正式版时显示空列表，网络或响应错误单独报告。列表及 ZIP 按[加速配置](GITHUB.md)尝试主地址、备用地址和直连。校验文件优先直连。任何失败都不会改用原项目。用户配置的通用仓库同步不受此限制。

Windows、Android、无法识别的目标和未嵌入有效 Ed25519 公钥的构建只允许查询。启用更新时，程序先检查 ZIP 的 SHA-256、签名和内容。任何一项缺失或不符都会中止操作。验证通过后只提取根目录下的目标程序，再进行备份和重启。请保留单独的配置和程序备份。

已签名版本中，`tv-shuttle-linux-amd64.zip` 的两个附属文件为 `tv-shuttle-linux-amd64.zip.dgst` 和 `tv-shuttle-linux-amd64.zip.sig`。前者含 `SHA2-256= <hex>`，后者为对最终 ZIP 的 32 字节 SHA-256 摘要所作的 Ed25519 签名，采用 Base64 编码。包内 `RELEASE` 记录以空格分隔的平台和版本，末尾为 LF。摘要不能替代签名。

## 手工安装

仅从[本仓发布页](https://github.com/amorphobia/tv-shuttle/releases)获取指定版本。未签名的包只提供 SHA-256 摘要，无法据此验证发布者身份。对于已签名版本，先从独立可信来源确认公钥，再用 `bash doc/scripts/download-release.sh "$VERSION" linux-amd64` 获取完整 ZIP、摘要及签名。脚本比较摘要，仍需另验签。以下命令适用于提供 Ed25519 支持的 OpenSSL 3，公钥文件为可信的 PEM 格式。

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

PR 和手动触发的 CI 只运行检查。请在干净的 Git 检出中按以下顺序演练。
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

## 发布流程

- 向本仓 `master` 推送后，CI 通过才会更新固定的 [latest 预发布](https://github.com/amorphobia/tv-shuttle/releases/tag/latest)。
  版本号由 `config/version` 的开发版号和七位提交号组成，例如 `v0.1.0-dev+c645734`。
  开发版不使用发布密钥，仅供手动安装。标签和附件分步更新，请同时保存源码包并核对 ZIP 内的源码摘要。
- 推送 `v` 开头的版本标签时，CI 使用标签名作为程序版本号，创建同名 Release，保留已有版本。
  标签须指向 `master` 历史中的提交，格式与更新器一致，例如 `v0.1.0` 或 `v0.1.0-rc.1`。
  带预发布后缀的版本会标为预发布。无需为每个版本修改 `config/version` 或仓库变量。
- 两项密钥配置都为空时，版本包附有摘要，发布页标明未签名，仅支持手动安装。
  配置签名后，构建阶段只嵌入公钥，发布阶段对每个最终 ZIP 签名并验签。
  只配置一项、密钥不配对或已配置公钥但标签未受保护时，发布失败。

## 配置 GitHub 签名

签名让持有可信公钥的客户端验证更新包的来源和完整性。这里使用 Ed25519 给 ZIP 签名，
Windows 的 EXE 发布者认证需要另行配置。Windows 和 Android 客户端始终只提供版本查询。

1. 在 [Settings → Rules → Rulesets](https://github.com/amorphobia/tv-shuttle/settings/rules) 创建并启用标签规则集，
   匹配 `v*`，限制创建者，禁止修改和删除发布标签。保持 `latest` 允许 CI 更新。
2. 在 [Settings → Environments](https://github.com/amorphobia/tv-shuttle/settings/environments) 创建 `release` 环境。
   在 **Deployment branches and tags** 选择 **Selected branches and tags**，添加类型为 **Tag**、模式为 `v*` 的规则。
   可按需开启人工审批。环境限制和上一步的标签保护都要配置。
3. 将私钥种子保存为 `release` 环境下的 **Environment secret**，名称为 `TV_SHUTTLE_SIGNING_KEY`。
   公钥保存为 [Actions 仓库变量](https://github.com/amorphobia/tv-shuttle/settings/variables/actions) `TV_SHUTTLE_UPDATE_PUBKEY`。
   两者均使用 64 位十六进制文本。请勿把私钥放进仓库级 Secret、普通变量、代码或日志。

### 用 PowerShell 生成和上传

完成前两步并登录 GitHub CLI 后，可以用下面的命令完成第三步。在仓库根目录运行。
第一次生成时选择仓库外、只有自己能访问的目录。工具拒绝覆盖现有文件，标准输出只有公钥。
已有密钥时跳过生成，直接将 `$key` 指向原种子文件，`$pub` 设为配套公钥。

```powershell
$key = Join-Path $HOME 'tv-shuttle-signing.seed'
$pub = go run ./scripts/sign-release -generate-key $key
if ($LASTEXITCODE -ne 0 -or $pub -notmatch '^[0-9a-f]{64}$') { throw '密钥生成失败' }
```

下列命令会写入 GitHub 设置。私钥通过标准输入传递。请在本地另外安全备份种子和公钥，
保持后续版本使用同一密钥对，换钥前需安排旧客户端迁移。

```powershell
$repo = 'amorphobia/tv-shuttle'
if ($pub -notmatch '^[0-9a-fA-F]{64}$') { throw '公钥格式错误' }
(Get-Content -LiteralPath $key -Raw -ErrorAction Stop).Trim() |
    gh secret set TV_SHUTTLE_SIGNING_KEY --env release --repo $repo
if ($LASTEXITCODE -ne 0) { throw '写入环境密钥失败' }
gh variable set TV_SHUTTLE_UPDATE_PUBKEY --body $pub --repo $repo
if ($LASTEXITCODE -ne 0) { throw '写入仓库变量失败' }

gh secret list --env release --repo $repo
gh variable get TV_SHUTTLE_UPDATE_PUBKEY --repo $repo
```

核对密钥名称和返回的公钥。参阅 GitHub 的[环境配置](https://docs.github.com/en/actions/how-tos/deploy/configure-and-manage-deployments/manage-environments)、
[密钥命令](https://cli.github.com/manual/gh_secret_set)和[变量命令](https://cli.github.com/manual/gh_variable_set)。

## 容器镜像授权

镜像使用独立的 `image-release` 环境。先复核各平台基础镜像和 Alpine 软件包对应源码、许可与构建配方，完成取源
和交付安排。确认后才可把 `TV_SHUTTLE_IMAGE_TAG` 和 `TV_SHUTTLE_APK_SOURCES_TAG` 都设为
本次受保护的正式标签。只有 `distribution` 阶段携带核验过的完整应用源码包。本地默认构建用于开发。
发布仅推送 `ghcr.io/amorphobia/tv-shuttle:<标签>`。完成后清除这两个镜像授权变量。
