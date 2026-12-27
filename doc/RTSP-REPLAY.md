# TCP 节目回看

TV Shuttle 可以为一个已登记频道建立独立 RTSP/TCP 会话，把交错帧中的 MPEG-TS 通过 HTTP 连续输出。入口默认关闭，与 `/rtsp/`、组播直播和播放器的 TS 分片缓存分开。现有订阅、PHP 脚本与播放器不会自动切换到这个入口。

## 配置

在主配置文件顶层添加 `rtsp_replay`。以下地址均为示例。

```yaml
rtsp_replay:
  enabled: true
  catalog: private/replay-sources.yaml
  first_media_timeout: 3s
  redirect_hosts:
    - "edge.example.invalid:55554"
  redirect_networks:
    - "192.0.2.0/24:554,55554"
    - "198.51.100.16/28:8554"
```

`catalog` 可以是绝对路径或相对主配置文件目录的路径。私有文件使用一层「频道别名 → RTSP 地址」映射，频道名允许 1 到 64 个英文字母、数字、下划线和连字符。

```yaml
demo: 'rtsp://entry.example.invalid:554/vod?demo=a%2Bb%3D'
```

- 私表可能含签名。将它置于 PHP、台标和其他静态服务目录之外，仅允许服务账号及维护人员读取，避免提交到仓库。地址不支持 URL 用户名、密码或片段。
- 先更新私表，再触发主配置重载。文件监听只关注主配置。私表或重定向规则校验失败时保留上次成功加载的配置。已经建立的会话继续使用原快照。
- `first_media_timeout` 控制 PLAY 成功后等待首个有效 TS 载荷的时间。省略或设为零时默认等 3 秒，不能为负数。
- 请配置合适的全局鉴权和网络访问限制。入口沿用全局令牌设置，仅允许通过别名选源。TCP 建连使用系统路由，不绑定专网接口，也不协商 UDP。

### DESCRIBE 重定向许可

默认只允许跳转到与频道入口相同的主机和端口。RTSP 地址省略端口时按 554 检查。若调度会跨节点或端口，可选配下列两种规则，也可以同时配置。请只填写已确认的上游范围。

- `redirect_hosts` 逐项指定主机名或 IP 和端口，例如 `edge.example.invalid:55554`。
- `redirect_networks` 每项为 `IPv4网络地址/前缀长度:端口[,端口]`。前缀长度为 1 至 32，主机位必须为零。端口为 1 至 65535 的十进制整数，不能带前导零、空格、通配符或范围。网段只匹配直接给出的 IPv4 地址，不解析域名，也不匹配 IPv4 映射的 IPv6 地址。

每次跳转都在拨号前重新检查，网段和端口须同时命中同一条规则。上例允许 `192.0.2.7:55554` 和 `198.51.100.18:8554`，拒绝 `192.0.2.7:8554`。最多跟随五次，检测到循环即停止。未获许可的跳转返回 HTTP 502。许可仅适用于原生回看的 DESCRIBE 跳转，Content-Base 和 SDP 控制地址仍须与最终节点同源。

## HTTP 接口

```text
GET /replay/demo?playseek=20261219070100-20261219080000
```

起止时间使用北京时间的 14 位年月日时分秒，结束须晚于开始。只传一个 `playseek`。启用全局鉴权时另按现有规则提供令牌。TV Shuttle 将时段写入私表中的入口地址，保留其他参数的顺序和编码。跳转后使用服务端给出的新地址。HTTP 字节范围不用于拖动，改变起点需另开请求。

播放器选择节目时段，TV Shuttle 作为上游 RTSP 客户端负责定位并转发连续 TS。SDP 的 `a=range` 描述可用时间范围。若最终 DESCRIBE 和 Content-Base 均指向 LIVE，聚合播放地址没有点播标记，且 SDP 绝对时间窗覆盖所选节目，原生回看入口会将起止时刻换算为 UTC，在 PLAY 中发送 `Range: clock=起点-终点`。缺少 Content-Base 时沿用最终 DESCRIBE 地址。FSWTVOD 或只有相对 NPT 的会话仍按原地址播放，不额外发送 Range。参见 [RTSP 1.0 的 SDP 范围](https://www.rfc-editor.org/rfc/rfc2326.html#appendix-C.1.5) 和 [PLAY 语义](https://www.rfc-editor.org/rfc/rfc2326.html#section-10.5)。

| 情形 | 结果 |
|---|---|
| 通过鉴权和参数校验的 HEAD | 200，仅返回元数据，不拨号 |
| GET 收到首个通过校验的 TS 载荷 | 200，`video/mp2t`，立即刷新 |
| 无效时间、重复参数或额外查询参数 | 400 |
| 全局鉴权失败 | 403 |
| 未登记频道或入口关闭 | 404 |
| 方法非 GET、HEAD | 405 |
| 协商失败、绝对时间窗不覆盖请求或首包前断流 | 502 |
| 等待 RTSP 控制响应或首个有效媒体帧超时 | 504 |

只提出 `MP2T/RTP/TCP`、`MP2T/TCP`、`RTP/AVP/TCP`。按协商通道接收裸 TS 或 RTP v2 PT 33，忽略 RTCP、其他通道和无效帧。每个媒体帧内须是完整的 188 字节 TS 包序列。开始输出后遇到断流会结束该次响应，不自动从头重播。相对 NPT 时长本身无法证明节目内容正确。

原生入口对每次 HTTP 写入和刷新设置 10 秒期限。刷新成功后清除该期限，返回时给 HTTP 收尾单独设置期限。等待上游媒体的时间不会消耗下一次写入或发送 HTTP/1.1 分块结束标志的时间。

### 已知限制

- 拖到 FSWTVOD 节目最后几秒时，上游可能停止发送有效媒体而不立即断开。当前保留 10 秒媒体空闲超时，期间播放器可能停顿或再次请求相同时段。即使 HTTP 响应完整结束，也不能证明节目已完整播出。暂不按 NPT 时长推断结束或提前截断。
- 历史节目有时被分配到无法覆盖完整起止时间的 LIVE 窗口。原生入口在 SETUP 前返回 502，不会自动重新请求上游。播放器可重新发起 GET，每次请求独立建立会话。

## 离线验收

从仓库根目录运行。测试使用临时目录、回环监听和内存连接，不需要用户频道表或 IPTV 网络。第二条命令还需要当前平台支持 Go 竞态检测。

```powershell
go test -count=1 -run '^TestReplayTCP' ./internal/rtspreplay ./server ./config/load
go test -race -count=3 -run '^TestReplayTCP' ./internal/rtspreplay ./server ./config/load
```

- `internal/rtspreplay` 验证签名参数保留、逐跳许可、SDP 时间窗与控制地址、裸 TS 和 RTP 解封装、保活与会话释放。
- `config/load` 验证私表和重定向规则的加载、错误脱敏和重载失败时保留原配置。
- `server` 通过实际 HTTP 路由和本机模拟的 RTSP 服务验证鉴权、HEAD 不拨号、跨端口跳转、PLAY 时间定位、并发会话隔离及 HTTP 分块响应收尾。
