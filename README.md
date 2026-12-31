# TV Shuttle

[![CI](https://github.com/amorphobia/tv-shuttle/actions/workflows/ci.yml/badge.svg?branch=master)](https://github.com/amorphobia/tv-shuttle/actions/workflows/ci.yml)
[![GPL-3.0-or-later](https://img.shields.io/badge/license-GPL--3.0--or--later-blue)](LICENSING.md)

TV Shuttle 是独立维护的家庭 IPTV 网关。它把 RTP 组播、RTSP 和 HTTP 直播转发为 HTTP 流，提供 H5 播放器、节目单、Web 管理和原生 RTSP/TCP 节目回看。网关还支持域名映射、代理组、推流、定时任务和内置的 Go 版 PHP 运行时。

`master` 通过 CI 后会更新 [latest 开发版](https://github.com/amorphobia/tv-shuttle/releases/tag/latest)，版本号包含提交短哈希，例如 `v0.1.0-dev+c645734`。推送 `v0.1.0` 这样的版本标签会在[发布页](https://github.com/amorphobia/tv-shuttle/releases)创建独立版本。开发版和未签名的版本仅供手动安装。见[版本说明](doc/RELEASE-NOTES.md)、[签名与更新](doc/UPDATE-SECURITY.md)和[许可与源码说明](LICENSING.md)。

## 本地构建与启动

准备 [go.mod](go.mod) 要求的 Go、Node.js 24 和 npm。全新检出需要从源码生成音频 WASM。
先在 Linux 或兼容的 Bash 环境中启用 **emsdk 3.1.64**，准备 GNU Make 等[构建工具](ui/src/media-engine/wasm/README.md)。
运行下列命令生成 WASM，再构建前端并让 Go 嵌入页面、播放器和音频模块。

```sh
git clone --branch master https://github.com/amorphobia/tv-shuttle.git
cd tv-shuttle
bash scripts/rebuild-wasm.sh
npm --prefix ui ci --ignore-scripts
npm --prefix ui run type-check
npm --prefix ui test
REVISION="$(git rev-parse HEAD)" npm --prefix ui run build
go build -trimpath -mod=readonly -o tv-shuttle .
./tv-shuttle -version
./tv-shuttle -loopback -config "$PWD/runtime/config.yaml"
```

首次构建脚本会下载并校验 FFmpeg 7.1.1 源码。也可使用随正式发行源码包提供的归档，
详见[源码与重建说明](SOURCE.md)。只有 `web/dist/.gitkeep` 时，即使 Go 编译成功，浏览器也无法加载应用。

Windows 用户可在 WSL 中完成上述 WASM 和前端构建，再回到同一源码目录用 PowerShell 构建并启动 Windows 程序。

```powershell
go build -trimpath -mod=readonly -o tv-shuttle.exe .
.\tv-shuttle.exe -version
.\tv-shuttle.exe -loopback -config "$PWD\runtime\config.yaml"
```

- `-loopback` 将 HTTP、HTTPS 与 HTTP/3 监听限制在 `127.0.0.1`。省略时沿用原监听范围。默认端口为 `8888`。需要远程访问时请先配置鉴权和访问控制。
- 省略 `-config` 会读取当前目录的 `config.yaml`。指定文件缺失时从[内嵌模板](web/config.yaml)生成。启动前确认工作目录和挂载路径，避免误生成一套配置。
- 首次启动后，在配置目录查阅 `web-initial-password.txt`，按其中的路径打开管理页，登录并改密。日志只提示凭据文件的位置。Android 初始化规则不同，详见 [Web 管理](doc/WEB.md)。
- 在管理页配置订阅和 EPG 后可用 `/pp` 进入播放器。[原生回看](doc/RTSP-REPLAY.md)默认关闭，启用后使用 `/replay/demo?playseek=20261219070100-20261219080000`。启用全局鉴权时还需按配置提供令牌。仅访问和转发已获授权的内容。

## 从 TVGate 迁移

1. 保留原程序、启动参数、配置、PHP、订阅和频道私表。为新实例单独准备运行目录，使用绝对 `-config` 路径，保持相对路径文件的目录关系。两个实例不能同时写同一套配置或占用同一端口。
2. YAML、端口、直播与回看路由、管理路径和全局鉴权规则沿用原配置。已有自定义口令保持不变。默认或空口令初始化时先读取 `TV_SHUTTLE_ADMIN_PASSWORD`，为空才尝试 `TVGATE_ADMIN_PASSWORD`，其余按原有策略处理。
3. 管理员需要重新登录并重新完成二次授权。新界面单独保存主题、音量和播放偏好，旧 Cookie 和浏览器偏好保持原样。
4. 新版另起版本序列。仅从 `amorphobia/tv-shuttle` 查询和获取更新。无签名公钥、Windows 和 Android 构建仅提供版本查询，详见[更新与验签](doc/UPDATE-SECURITY.md)。

## 构建目标与安装

GNU Make 与 Bash 环境下用 `make list` 查看[全部目标](updater/platforms.txt)。`make linux-amd64` 生成 `build/linux-amd64/tv-shuttle`，`make all` 构建非 Android 目标。Android 需 NDK，用 `make android`。开发版默认值见 [config/version](config/version)，可用 `make windows-amd64 VERSION=v0.0.0-local` 覆盖。

| 目标 | 发布包命名 | 包内程序 |
|---|---|---|
| Windows x64 | `tv-shuttle-windows-amd64.zip` | `tv-shuttle.exe` |
| Linux x64 | `tv-shuttle-linux-amd64.zip` | `tv-shuttle` |
| Linux ARM | `tv-shuttle-linux-armv7.zip` 等 | `tv-shuttle` |
| macOS Apple Silicon | `tv-shuttle-darwin-arm64.zip` | `tv-shuttle` |
| Android ARM64 | `tv-shuttle-android-arm64.zip` | `tv-shuttle` |

- **Linux** 可把程序与配置放在 `/usr/local/tv-shuttle/`，核对 [tv-shuttle.service](doc/tv-shuttle.service) 的工作目录及命令后安装到 `/etc/systemd/system/`。仓库中的 [start.sh](start.sh) 默认使用 Linux amd64 构建和 `build/config.yaml`，可通过 `APP_DIR`、`APP_BIN`、`CONFIG` 覆盖。
- **OpenWrt** 的 [procd 启动脚本](doc/tv-shuttle) 使用 `/apps/tv-shuttle/`。梅林固件请参考[部署说明](doc/MERLIN.md)。
- **Windows** 将运行数据单独保存在固定目录，启动器显式指定工作目录和配置路径。未来 Scoop 安装可使用 `$env:USERPROFILE\scoop\persist\tv-shuttle\config.yaml`，不要把私表放进按版本替换的应用目录。

## 容器配置

从干净检出构建本地镜像。计划中的远端为 `ghcr.io/amorphobia/tv-shuttle`。下列示例二选一，旧目录应使用隔离副本，容器入口为 `/app/tv-shuttle`。

```sh
docker build --build-arg REVISION="$(git rev-parse HEAD)" -t tv-shuttle:local .

# 保留旧挂载路径，并显式指定配置
docker run --rm -p 127.0.0.1:8888:8888 -v "$PWD/legacy-copy:/etc/tvgate" \
  tv-shuttle:local -config=/etc/tvgate/config.yaml

# 新实例默认挂载路径
docker run --rm -p 127.0.0.1:8888:8888 -v "$PWD/runtime:/etc/tv-shuttle" tv-shuttle:local
```

## 详细文档

所有模块的详细配置说明、字段表与完整示例都在 `doc/` 目录：

| 模块 | 文档 | 说明 |
|------|------|------|
| 服务器与传输 | [doc/SERVER.md](doc/SERVER.md) | `server` 监听端口 / TLS / `http` 连接池 / `reload` 热重载 |
| TCP 节目回看 | [doc/RTSP-REPLAY.md](doc/RTSP-REPLAY.md) | 私表、重定向、时段保护和离线回归 |
| Web 管理后台 | [doc/WEB.md](doc/WEB.md) | 登录 / 二次授权 / 代码文件管理 / 三处备份机制 |
| H5 播放器 | [doc/PLAYER.md](doc/PLAYER.md) | IPTV 订阅 / EPG / 回看 / 不透明 key / `/pp` 播放入口 |
| 推流发布 | [doc/PUBLISHER.md](doc/PUBLISHER.md) | RTMP 转推 / 本地 FLV·HLS / 录像回放 / MP4 归档 / 配置模板 |
| 代理组 | [doc/PROXYGROUPS.md](doc/PROXYGROUPS.md) | 按域名/IP 分组上游代理、测速切换、规则格式 |
| 组播配置 | [doc/MULTICAST.md](doc/MULTICAST.md) | RTP 组播转 HTTP、FCC 快速换台 |
| 域名映射 | [doc/DOMAINMAP.md](doc/DOMAINMAP.md) | 请求域名改写 + 自定义请求头 |
| 全局认证 | [doc/GLOBALAUTH.md](doc/GLOBALAUTH.md) | 动态/静态 token 校验，保护转发与播放入口 |
| 视频解析 | [doc/JX.md](doc/JX.md) | `jx` 影视解析接口，对接 TVBox |
| TS 缓存 | [doc/TS.md](doc/TS.md) | TS 分片内存缓存，多观众少回源 |
| PHP 模块 | [doc/PHP.md](doc/PHP.md) | 纯 Go phpgo runtime，`/php/` 执行脚本 |
| 定时任务 | [doc/TASKS.md](doc/TASKS.md) | cron 调度，支持系统命令与 `php://` 内部执行 |
| 仓库同步 | [doc/SYNC.md](doc/SYNC.md) | GitHub/GitLab/Gitee 单向同步到 docroot（TVBox 订阅托管） |
| GitHub 加速 | [doc/GITHUB.md](doc/GITHUB.md) | 仓库同步与版本升级共用的加速地址配置 |
| DNS | [doc/DNS.md](doc/DNS.md) | 自定义 DNS 与三级解析兜底链 |
| 日志 | [doc/LOG.md](doc/LOG.md) | 日志输出与轮转 |
| 梅林部署 | [doc/MERLIN.md](doc/MERLIN.md) | Asuswrt-Merlin 路由器 Entware 一键安装 |
| 性能调优 | [doc/TUNING.md](doc/TUNING.md) | 内核参数 / conntrack / CPU 性能模式 |
| 配置总示例 | [doc/config.yaml](doc/config.yaml) | 全模块配置样例（字段注释） |
| 更新日志 | [doc/CHANGELOG.md](doc/CHANGELOG.md) | 版本变更记录 |


## Nginx 反向代理配置参考

当你在前端放置 Nginx 做 TLS 终端或域名路由时，建议如下配置把请求反代到本地 TV Shuttle：

```nginx
server {
    listen 443 ssl http2;
    server_name gateway.example.invalid;

    ssl_certificate     /etc/nginx/ssl/gateway.example.invalid.crt;
    ssl_certificate_key /etc/nginx/ssl/gateway.example.invalid.key;

    proxy_http_version 1.1;
    proxy_set_header   Host $host;
    proxy_set_header   X-Real-IP $remote_addr;
    proxy_set_header   X-Forwarded-For $proxy_add_x_forwarded_for;
    proxy_set_header   X-Forwarded-Proto $scheme;

    # 特殊情况: 路径以 /http:// 或 /https:// 开头，直接交给后端处理
    location ~ ^/http(s)?:// {
        proxy_pass http://127.0.0.1:8888;
        proxy_set_header Host $host;
    }

    location / {
        proxy_pass http://127.0.0.1:8888;
        proxy_set_header Host $host;
        proxy_buffering off;
        proxy_cache off;
    }
}
```

---

## 注意事项 / 常见问题

- **安全性**：如果将 TV Shuttle 暴露到公网，请务必在前端使用 TLS（NGINX/证书）并限制访问（IP 白名单、HTTP 认证、VPN 等）。
- **带宽与性能**：流媒体转发占用大量上行带宽，请确认宿主机带宽足够；高并发内核调优见 [doc/TUNING.md](doc/TUNING.md)。
- **版权合规**：请确保你有权限分发和访问被转发的内容。
- **端口冲突**：如果 `8888` 被占用，请在配置中修改监听端口。
- **自动重载配置**：修改 `config.yaml` 后观察日志，确认程序已加载新配置。

---

## 项目来源与许可

TV Shuttle 从 TVGate 的 MPL-2.0 版本（`27ed6b2`）和原生回看分支（`ab5e514`）发展而来。感谢 TVGate 原作者及所有贡献者。本项目由独立维护者开发和发布。

后续从 TVGate [v3.5.0](https://github.com/qist/tvgate/tree/b7952c9d609620f51da781a09ac2cef706d15c1e) 选择性移植了 cron 修复、节目单和台标功能。具体来源和本地改动见[快照来源](LICENSING.md#快照来源)。

TV Shuttle 组合程序采用 [GNU GPL 第 3 版或后续版本](LICENSE)（`GPL-3.0-or-later`）。继承的 MPL 源文件和其中的修改继续按 [MPL-2.0](LICENSES/MPL-2.0.txt) 提供。符合 MPL 第 3.3 节条件的组合部分同时按上述 GPL 提供，接收者可选择任一许可再分发该部分。

参阅[文件许可与来源](LICENSING.md)、[第三方声明](THIRD-PARTY-NOTICES)和[对应源码与重建说明](SOURCE.md)。

TVFusion、[tvgate-android](https://github.com/qist/tvgate-android) 和 [luci-app-tvgate](https://github.com/qist/luci-app-tvgate) 由外部项目维护。它们的发布、签名和兼容性由各自项目说明。

[反馈问题](https://github.com/amorphobia/tv-shuttle/issues)时请附版本、操作系统、复现步骤和脱敏日志。不要上传账号口令、签名链接、令牌、真实频道表或抓包。
