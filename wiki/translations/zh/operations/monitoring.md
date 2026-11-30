---
source_sha: d57fbec5deb6a085e883037a1ba2450f54fe55a5608fea644dd0288d682b3c54
reviewed: true
---
# 监控和日志 { #monitoring-and-logs }

本页面向想查看服务器状况、而不是修复问题的管理员：在哪里看服务器正在做什么，从此刻正在播放的内容，到本月的统计数据，中间还有日志。如果要排查某个具体症状，请从[故障排除](troubleshooting.md)开始。

## 正在播放什么 { #what-is-playing-now }

**管理 → 正在播放**列出所有正在进行的流：谁、在看什么、用哪台设备，以及每条音视频轨是怎么处理的（直接复制、转码，以及负责编码的后端）。管理员可以**停止**某个会话，或者给观众**发送消息**。

仪表盘上的**在线用户**卡片按个人资料列出此刻在线的人，以及每个应用上一次联系服务器是多久以前。如果某台 Chromecast 的电视一直加载着 Evey 的接收端，那么即使它的播放已经结束、已从**正在播放**中消失，它也会继续出现在列表里；**停止此 Chromecast**会给它发送停止命令，电视大约会在 30 秒内执行。

**管理 → 系统健康**显示处理器、内存、带宽和存储，以及转码容量用了多少。它还列出机器的各个磁盘，每个磁盘都带有最近一分钟内一次请求的平均等待时间、忙碌度以及读写速率。等待时间才是要盯住的数字：一块磁盘可以 100% 忙碌却仍然跟得上，而让每次请求比空闲时多等好几倍的磁盘，即便处理器看起来空闲，也会把播放变成缓冲。当磁盘的等待时间至少 20 ms 且至少是空闲等待的 2.5 倍，并且磁盘忙碌或处理器在等它时，该磁盘会被标为**饱和**。CPU 卡片会说明处理器有多少时间花在等待磁盘上。

实时卡片下方的**趋势**根据服务器每分钟记录的样本绘制最近 24 小时、7 天或 30 天：处理器与磁盘等待、内存、带空闲线和饱和线的磁盘等待、磁盘忙碌度与吞吐量、与实际提供的串流并列的网络进出流量、串流与转码，以及媒体库磁盘的占用情况。处理器、磁盘和网络是整台机器的数据：读取同一磁盘的复制任务或相邻服务也会计入。仪表板上有一个**磁盘**卡片，显示等待最久的磁盘。

<figure class="evey-shot" markdown="span">
  ![演示服务器上的“管理 → 系统健康”](../images/admin-system-health.webp){ loading=lazy }
  <figcaption><strong>管理 → 系统健康</strong>，下方是正在运行的后台工作（界面为英文）。</figcaption>
</figure>

## 日志 { #logs }

**管理 → 日志与调试**可以搜索服务器日志，也可以实时跟踪（**实时**），还能用**区域**缩小到某个方面（播放器和转码、播放跳转索引、字幕、片头检测、Chromecast、身份验证、基础设施……）。用户报告问题时，首先应该看这里。

同样的日志也保存在磁盘上，每天一个 JSON 文件，位于 `./evey-data/logs/`（容器里是 `/data/logs/evey-YYYY-MM-DD.log`），当某个文件超过 50 MB（`EVEY_LOG_MAX_SIZE_MB`）时，还会有一个带小时后缀的文件（`evey-YYYY-MM-DD-HH.log`），默认保留 90 天。`docker compose logs evey` 只显示容器在启动过程中输出的内容，服务器无法启动时应查看这些内容。见[故障排除](troubleshooting.md#the-logs)。

## 播放的实际情况如何 { #how-playback-actually-went }

**管理 → 流媒体质量**根据播放器在播放过程中上报的数据生成（缓冲水平、重新缓冲、吞吐量，采用 CMCD 格式）：观众多久等待一次、最常卡顿的影片，以及哪类设备播放困难，时间范围是最近一天或一周。

服务器也会据此采取行动。如果某一类片源总是让观众等待，服务器会在校准得出的上限之外，暂时降低这类片源的最高质量，之后再自动解除限制。正在生效的限制列在**自动质量限制**下，附有原因和到期时间；**重置**会立即取消其中一项。

### 逐个查看播放，从另一个工具 { #one-playback-at-a-time-from-another-tool }

为了在你自己的仪表盘里回答"这次播放为什么在缓冲？"，服务器会列出最近的播放会话及其质量，并给出每个会话的详情，提供给管理员或带有 `qoe:read` 权限范围的 API 密钥：

```bash
curl -H "Authorization: Bearer evey_..." \
  "https://media.example.com/api/v1/admin/qoe/sessions?limit=20"
curl -H "Authorization: Bearer evey_..." \
  "https://media.example.com/api/v1/admin/qoe/sessions/<session id>"
```

每个会话会说明谁在播放（账户和配置文件）、在哪台设备上、哪部影片、服务器做了什么决策（每条轨道是复制还是转码，附带原因代码）以及实际提供了什么、是否施加了临时质量限制，以及播放情况：到第一帧的时间、卡顿的次数和时长、播放器上报的缓冲、它在哪些档位之间切换以及所下载内容的码率，还有播放器是否放弃了。详情还会加上时间线：每次卡顿及其位置、失败及其位置和错误代码、每次档位切换，以及播放器逐个请求的记录。

这些数字的来源：

| 数字 | 来源 |
| --- | --- |
| 缓冲、码率、吞吐量、档位切换 | 每个网页播放器和原生应用附在请求上的 CMCD 键（`bl`、`br`、`mtp`、`tb`、`bs`），归入对应的播放会话（`sid`）。 |
| 关于缓冲的说明 | 播放器在请求下一个片段时上报 `bl`，也就是刚追加完上一个片段之后：所以最小值永远不会是空缓冲。缓冲什么时候耗尽，要看卡顿记录。 |
| 到第一帧的时间、卡顿 | 播放器自己的上报，网页、手机和电视应用上都一样：从开始加载流到第一帧的时间，以及播放开始后每一次等待数据的时间（跳转和暂停除外），达到 100 ms 或以上才算。应用的播放器没有跳转事件：等待期间播放位置发生跳变的，会被当作一次跳转。 |
| 失败 | 播放器放弃时（错误界面）自己的上报：位置、一个简短的错误代码（`hls:fragLoadError`、`hls:http_404`、`ERROR_CODE_...`，从不是一段消息），以及它已经等待数据多久。此时尚未结束的卡顿会随之结束。列表按会话统计这些失败（`fatals`，附最后一个 `fatalCode`）：计数不为零就是一次失败的播放。 |
| 决策、原因、质量限制 | 由服务器在提供主播放列表时记录。直接播放没有这些（没有主播放列表）。 |

这个路由给出账户名和播放器选择的设备名，从不给出 IP 地址或 user agent。因此 `qoe:read` 密钥能看到带名字的观看历史：谁在什么时候、在哪台设备上看了什么，时间范围和播放会话的保留时间一样长；请只把它交给你信任的工具。不会向任何地方发送数据：工具必须主动向服务器查询。CMCD 记录按 QoE 的保留时间保存（`EVEY_QOE_RETENTION_DAYS`，默认 30 天），起播、卡顿和失败标记则与其播放会话保存同样长的时间（每个会话最多 500 个标记）。

## 历史和统计 { #history-and-statistics }

- **管理 → 分析**：今天和本周的播放次数、活跃用户、最近 30 天观看最多的影片。
- **管理 → 活动**：播放记录和管理操作的历史，以及正在进行的后台工作。

每种历史记录保留多久，在**管理 → 服务器配置 → 数据与保留**里设置（播放会话、审计日志、服务器指标、流媒体质量）。修改会在下一次每日清理时生效。

## Prometheus 指标 { #prometheus-metrics }

`GET /metrics` 以 Prometheus 文本格式提供服务器的计数器，名称都是 `evey_...`。它接受在 `EVEY_METRICS_SCRAPE_TOKEN` 里设置的固定令牌（以 `Authorization: Bearer <token>` 发送），这样 Prometheus 或 Grafana 无需登录就能从任何地方抓取数据；管理员会话只接受来自容器自身回环地址的请求（[备份、日志和监控](../environment/logs-monitoring.md)）。值得先做成图表的几组指标：

| 指标 | 说明什么 |
| --- | --- |
| `evey_transcodes_active`、`evey_transcode_queue_depth` | 后台转码任务（实时播放以外的）：正在运行的，以及在等待空位的。 |
| `evey_hlsvod_sessions_active`、`evey_hlsvod_sessions_rejected_total` | 正在生成播放片段的 FFmpeg 进程，以及因为服务器已达上限而被拒绝的启动。 |
| `evey_hlsvod_cache_size_bytes`、`evey_hlsvod_cache_evicted_bytes_total` | 磁盘上片段缓存的大小，以及清理程序释放的空间。 |
| `evey_hls_first_segment_seconds` | 一次播放从播放列表到第一个片段等待了多久，按服务路径区分（`transcode`、`ffmpeg-copy`）。也就是观众在开始播放时感受到的等待。 |
| `evey_mkvgo_walks_in_flight`、`evey_mkvgo_plan_stats` | 进程内的封装器：正在读取的窗口、排队的读取（`stat="slot_waits"`），见 [Evey 中的 MKVGo](../playback/mkvgo.md#load-replaced-files-and-updates)。 |
| `evey_http_requests_total`、`evey_http_request_duration_seconds` | 按方法和路径统计的请求数和延迟。 |
| `evey_watcher_alive`、`evey_scan_queue_depth` | 每个媒体库的文件夹监视器是否响应了上一次检查（1 或 0），以及等待扫描的文件。 |

[`alerts.example.yml`](https://github.com/eveyproject/evey/blob/master/docs/operations/alerts.example.yml) 包含基于这些指标的告警规则示例，可复制到您自己的 Prometheus 规则文件中。

## 命令行 { #command-line }

`evey admin doctor` 用一份报告检查整个服务器；其他诊断命令列在[命令行](../runbooks/cli.md)里。

<!-- sources
who's online: frontend/apps/web/src/features/admin/DashboardOnline.tsx (presence heartbeat, profile names, idle, SendCastReceiverCommand) ; i18n admin.online.*
logs: internal/pkg/logger/logger.go - New (file only outside DevMode), rotatingWriter ; config EVEY_LOG_RETENTION_DAYS ; docker-compose.yml ./evey-data:/data
labels: i18n admin.sessions.*, admin.systemHealth.*, admin.logs.where.*, admin.logs.live, admin.qoe.*, admin.analytics.*, admin.activity.*, admin.serverSettings.*RetentionDays, retentionSweepHint
automatic limits: i18n admin.qoe.overrides.*
per-session quality: proto/evey/v1/qoe_session.proto ; internal/adapters/driven/postgres/play_session_qoe_repo.go ; internal/adapters/driving/http/transcode_vod_qoe_decision.go ; frontend/packages/client/src/lib/qoeMarks.ts (MIN_STALL_MS, shared tracker) ; frontend/packages/client/src/native/useQoEMarks.ts (apps) ; scope internal/pkg/auth/rbac.go ScopeQoERead
metrics: internal/pkg/metrics/metrics.go (names), HLSFirstSegmentSeconds fed by internal/adapters/driving/http/transcode_first_segment.go ; internal/adapters/driving/http/auth_middleware.go - httpScrapeOrAdminMiddleware (Bearer scrape token or admin JWT) ; docs/adr/0018-cmcd-qoe-pipeline.md
-->
