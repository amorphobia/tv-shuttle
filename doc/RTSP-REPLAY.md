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

原生入口对每次 HTTP 写入和刷新设置 10 秒期限。刷新成功后清除该期限。已开始写出的会话会在输出结束摘要、注销连接后，给 HTTP/1.1 分块结束标志重新设置 10 秒写入期限。同步日志仍可能延迟请求结束。

### 已知限制

- 拖到 FSWTVOD 节目最后几秒时，上游可能停止发送有效媒体而不立即断开。当前保留 10 秒媒体空闲超时，期间播放器可能停顿或再次请求相同时段。即使 HTTP 响应完整结束，也不能证明节目已完整播出。暂不按 NPT 时长推断结束或提前截断。
- 历史节目有时被分配到无法覆盖完整起止时间的 LIVE 窗口。原生入口在 SETUP 前返回 502，不会自动重新请求上游。播放器可重新发起 GET，每次请求独立建立会话。

## 回看诊断

当前调查构建会同时记录基础结果和详细统计。节点、跳数、阶段耗时、时间窗缺口、字节数及短期分组用于定位偶发故障。正式版默认保留哪些统计字段将在实测后确定。

启用[现有日志](LOG.md)（`log.enabled: true`）后，每个通过鉴权、频道与参数检查的 GET 在结束时输出一行 `event=rtsp_replay_end`。正在播放的请求要等结束后才可见。HEAD 和未进入播放的无效请求没有会话摘要。无需新增回看配置。若 `log.file` 为空，请从标准输出或管理页实时日志查看。

先看 `first_ts_ms` 和 `first_flush`，再结合 `stage` 与 `reason` 定位。**HTTP 200 只表示开始尝试写出。** 首次刷新成功也只能说明服务器完成了这次刷新，无法证明播放器已解码或节目播完。以下是本机合成会话的字段摘录。

| 现象 | 摘要中的关键字段 |
|---|---|
| 成功开始输出，随后上游发出 TEARDOWN | `http=200 first_flush=ok stage=media reason=upstream_teardown first_ts_ms=43 media_bytes=2632` |
| LIVE 缺片头 3 秒、片尾 7 秒，未发 SETUP | `http=502 stage=sdp reason=live_window_miss node=LIVE setup_status=na missing_head_s=3 missing_tail_s=7` |
| 跟随一次重定向后等不到 OPTIONS 响应 | `http=504 stage=options reason=timeout redirects=1 options_ms=10001 options_status=none describe_ms=na` |
| PLAY 后收到无效载荷，等不到首个有效 TS | `http=504 first_flush=na stage=first_media reason=first_media_timeout play_status=200 invalid_before_first_ts=true first_ts_ms=na media_bytes=0` |
| 首次刷新后上游停止提供有效媒体 | `http=200 first_flush=ok stage=media reason=media_idle_timeout first_ts_ms=2 media_bytes=1316` |
| 建连成功，随后保活被拒绝 | `stage=keepalive reason=rtsp_status options_status=200 play_status=200 keepalive_status=454` |

### 如何读一条摘要

- `id` 复用本次 GET 的随机连接 ID。`group` 将同一处理器中频道和请求时段相同的 GET 短期关联，`group_seq` 从 1 起按登记顺序计数。`group_elapsed_ms` 是登记时距该组首个请求的毫秒数，首条为 0。并发登记时按序号保证非递减。日志按会话结束顺序出现，分析短时间内的重复请求时请按组内序号排序。
- 分组 ID 随机生成，从首次登记起固定 30 秒，不续期。每个处理器最多保留 512 组，满时淘汰最早一组，下次登记时清理过期项。重启或重建处理器会换组。不同用户也可能同组，不能据此认定来自同一设备、同一次点击或同一播放器。分组不共享连接、媒体或播放进度。
- `http` 是尝试写出的响应状态，未写出即取消时为 `na`。`duration_ms` 从进入回看处理器到收尾，涵盖所有跳转。`first_ts_ms` 从同一起点算到首个通过校验的 TS 载荷，包含调度和协商。`media_bytes` 统计收到的有效 TS 字节，排除 RTP 头、RTCP 及无效帧，含随后写出失败的载荷。`first_flush` 为 `ok`、`failed` 或 `na`（未尝试刷新）。
- `invalid_before_first_ts` 只观察首个有效 TS 之前、SETUP 指定媒体通道上的载荷。`true` 表示见过未通过现有校验的帧，随后仍可能成功播放。`false` 表示未见此类帧，完全静默和只有其他通道数据时都会出现。未进入媒体等待阶段为 `na`。
- `redirects` 只统计实际跟随的重定向次数，0 表示尚未离开入口。`node` 按最后尝试拨号的目标路径标为 `LIVE`、`FSWTVOD` 或 `other`。它不代表 Content-Base 或 PLAY 目标一定相同。尚未拨号时为 `na`。
- `dial_ms`、`options_ms`、`describe_ms`、`setup_ms`、`play_ms` 仅记录最后一跳的各阶段耗时。对应的四个 `*_status` 记录收到的 RTSP 状态码。`na` 表示未执行或无可用测量，`none` 表示已尝试但未收到响应，`invalid` 表示状态码超出三位数范围。耗时 0 表示执行过且不足 1 毫秒。
- `keepalive_status` 单独记录最近一次保活的响应码，即使用 OPTIONS 保活也不会覆盖建连状态。未尝试为 `na`，已尝试但尚未收到响应为 `none`，越界为 `invalid`。结合 `stage` 和 `reason` 判断是否因保活失败而结束。
- `transport` 描述 SETUP 成功响应中返回的类型，可为 `mp2t_tcp`、`mp2t_rtp_tcp`、`rtp_avp_tcp`、`udp`、`other` 或 `none`（没有唯一的非空头）。未到此步为 `na`。即使上游返回 UDP，客户端仍只接受符合现有规则的 TCP 通道。请同时检查 `reason` 和 `play_status`。
- `missing_head_s` 和 `missing_tail_s` 取已校验绝对时间窗在两端各自最大的缺口，不足一秒向上取整，每端最多计入所选节目时长。完整覆盖为 0，没有有效绝对时间窗为 `na`。摘要不含原始时段、地址、频道、令牌、RTSP Session、报文或底层错误文本。

### 区分结束原因

| 阶段 | 判断方法 |
|---|---|
| `dial`、`redirect` | `dial_failed` 或 `timeout` 表示连接失败或超时。跳转失败分为 `invalid_redirect`、`redirect_denied`、`redirect_loop`、`redirect_limit`。 |
| `options`、`describe`、`setup`、`play` | `timeout` 表示该控制阶段超时。`rtsp_status` 配合相应状态码读取，例如 `setup_status=461`。另可区分 `invalid_session`、`unsupported_transport`、`cseq_mismatch`、`session_mismatch` 和控制写入失败 `control_write`。 |
| `sdp`、`play` | `live_window_miss` 专指 SETUP 前的 LIVE 覆盖不足。`clock_window_miss` 包括其他绝对时间窗不覆盖。分别用 `invalid_sdp`、`invalid_clock`、`missing_ts_track`、`invalid_control`、`untrusted_control` 标识描述、时间、轨道和控制地址问题。 |
| `first_media`、`media` | 分别表示还没有和已经有有效媒体。`first_media_timeout` 和 `media_idle_timeout` 区分首包与后续空闲超时。`upstream_eof` 只表示读到 EOF，不能据此推断播完。上游主动拆会话为 `upstream_teardown`，其他读取错误为 `upstream_read`。 |
| `keepalive`、`downstream` | 保活未应答为 `keepalive_unanswered`，还可能遇到状态、校验或写入错误。`downstream_write` 包括 HTTP 写入、短写及刷新失败，结合 `first_flush` 判断首次刷新结果。 |
| 任意阶段 | `client_cancel` 或 `client_deadline` 表示请求上下文被取消或到期。仅凭取消无法确定用户是否主动停止。收尾期间的取消不会覆盖已经记录的终止原因。 |

### Windows Server 2022 日志统计

以下各行均可在 Windows PowerShell 5.1 中单独粘贴。先设置实际日志文件路径，查看最近 20 条，再将该文件中的回看摘要读入 `$rows`。统计针对本次读取的快照，文件更新后重新执行第三行。只分享筛选过并人工复核的摘要。其他日志（例如 PHP 访问记录）可能包含真实地址和查询参数。

```powershell
$log = '.\tv-shuttle.log'
Select-String -LiteralPath $log -Encoding UTF8 -SimpleMatch ' event=rtsp_replay_end ' | Select-Object -Last 20 -ExpandProperty Line
$rows = @(Get-Content -LiteralPath $log -Encoding UTF8 | Where-Object { $_ -match '^\d{4}/\d{2}/\d{2} \d{2}:\d{2}:\d{2} event=rtsp_replay_end ' } | ForEach-Object { [pscustomobject](ConvertFrom-StringData -StringData (($_ -split ' ',3)[2].Replace(' ', "`n"))) })
```

依次按阶段、原因、HTTP 状态及节点分类，统计 OPTIONS 超时所在跳数，查看 LIVE 缺口，对照 SETUP 与首刷结果，查看重复请求的相对时间，再统计首次刷新、首包超时前的无效载荷和保活失败。各行互相独立，均使用上面的 `$rows`。

```powershell
$rows | Group-Object stage,reason,http,node | Sort-Object Count -Descending | Format-Table Count,Name -AutoSize
$rows | Where-Object { $_.stage -eq 'options' -and $_.reason -eq 'timeout' } | Group-Object redirects,node | Sort-Object Count -Descending | Format-Table Count,Name -AutoSize
$rows | Where-Object { $_.reason -eq 'live_window_miss' } | Select-Object id,group,group_seq,missing_head_s,missing_tail_s | Format-Table -AutoSize
$rows | Where-Object { $_.setup_status -ne 'na' } | Group-Object setup_status,transport,play_status,first_flush | Sort-Object Count -Descending | Format-Table Count,Name -AutoSize
$rows | Group-Object group | Where-Object { $_.Count -gt 1 } | ForEach-Object { $_.Group | Sort-Object { [uint64]$_.group_seq } } | Format-Table group,group_seq,group_elapsed_ms,node,stage,reason -AutoSize
$rows | Group-Object first_flush | Sort-Object Count -Descending | Format-Table Count,Name -AutoSize
$rows | Where-Object { $_.reason -eq 'first_media_timeout' } | Group-Object invalid_before_first_ts,transport | Sort-Object Count -Descending | Format-Table Count,Name -AutoSize
$rows | Where-Object { $_.stage -eq 'keepalive' } | Group-Object reason,keepalive_status | Sort-Object Count -Descending | Format-Table Count,Name -AutoSize
```

## 离线验收

从仓库根目录运行。测试使用临时目录、回环监听和内存连接，不需要用户频道表或 IPTV 网络。第二条命令还需要当前平台支持 Go 竞态检测。

```powershell
go test -count=1 -run '^TestReplayTCP' ./internal/rtspreplay ./handler ./server ./config/load
go test -race -count=3 -run '^TestReplayTCP' ./internal/rtspreplay ./handler ./server ./config/load
```

- `internal/rtspreplay` 验证签名参数保留、逐跳许可、SDP 时间窗与控制地址、裸 TS 和 RTP 解封装、分阶段超时、保活与会话释放。
- `handler` 验证短期分组的并发隔离、容量及过期清理。
- `config/load` 验证私表和重定向规则的加载、错误脱敏和重载失败时保留原配置。
- `server` 通过实际 HTTP 路由和本机模拟的 RTSP 服务验证鉴权、HEAD 不拨号、跨端口跳转、PLAY 时间定位、并发会话隔离、HTTP 分块响应收尾、摘要唯一性与脱敏。
