# 在 Asuswrt-Merlin 上运行 TV Shuttle

需要可用的 Entware、可写的 `/opt` 和启用的 JFFS 自定义脚本。先备份路由器配置与自启脚本，确认设备 CPU 架构、剩余空间和端口。不要停止或覆盖并行的旧服务。

## 安装

正式发布前请从源码构建适合路由器的 Linux 程序。AArch64 使用 `linux-arm64`，32 位 ARM 按设备选择 `linux-armv7`、`linux-armv6` 或 `linux-armv5`，MIPS 需手动核对字节序与处理器能力。手动安装时，把程序放在 `/opt/tv-shuttle/tv-shuttle` 并设为可执行。

```sh
cd /opt/tv-shuttle
./tv-shuttle -config=/opt/tv-shuttle/config.yaml
```

有正式版后可审阅并使用[安装脚本](scripts/merlin-install.sh)。它依赖 curl、unzip、sha256sum、install 和 mktemp。脚本只对照官方摘要及包内平台和版本。需要离线验签时请按[更新说明](UPDATE-SECURITY.md)手动安装已验证的同一份程序。

```sh
# 使用官方最新正式版，或通过第二个参数指定已发布标签
sh merlin-install.sh
sh merlin-install.sh '' "$VERSION"
```

首个参数可以是可信 HTTPS 加速前缀，仅用于 ZIP。无对应 Release 或校验失败时安装终止。脚本会安装程序、写入 `/opt/etc/init.d/S99tv-shuttle`、检查 JFFS 的启动与卸载钩子并启动新服务。若旧服务仍占用默认端口，应先准备好使用其他端口的新配置。

## 运维

首次启动从 `/opt/tv-shuttle/web-initial-password.txt` 取得访问路径和账号口令，登录后立即改密。服务日志在 `/opt/tv-shuttle/log/stdout.log`。已自定义的管理口令保持不变。

```sh
/opt/etc/init.d/S99tv-shuttle status
/opt/etc/init.d/S99tv-shuttle restart
/opt/tv-shuttle/tv-shuttle -version
```

升级前先备份程序、配置和私表，停止这个实例，再安装新程序并核验。卸载时先执行 `/opt/etc/init.d/S99tv-shuttle stop`，移除该自启文件和 `/jffs/scripts/unmount` 中对应的一行。保留其他 Entware 应用共用的 `rc.unslung start`。确认备份可用后再自行处理 `/opt/tv-shuttle` 中的数据。
