# Monitoring and logs

Where to see what the server is doing, for the administrator who wants to
check on it rather than fix something: from what plays right now to the
statistics of the month, with the logs in between. For a symptom to
investigate, start with [Troubleshooting](troubleshooting.md).

## What is playing now

**Admin → Now Playing** lists every stream in progress: who, what, on which
device, and how, track by track (copied, transcoded, and the backend encoding
it). An administrator can **Stop** a session or **Send message** to the
viewer.

The dashboard's **Who's Online** card lists who is connected right now, by
profile, with how long ago each app was last heard from. A Chromecast whose
television keeps Evey's receiver loaded stays listed after its playback has
ended and left **Now Playing**; **Stop this Chromecast** sends it a stop
command, which the television applies in about 30 seconds.

**Admin → System Health** shows the processor, memory, bandwidth and storage,
and how much of the transcoding capacity is in use. It also lists the
machine's disks, each with the mean time a request waited over the last
minute, its busy share and its read and write rates. The wait is the figure
to watch: a disk can be 100 % busy and keep up, while one that makes every
request wait several times longer than it does at rest is what turns playback
into buffering, even when the processor looks idle. A disk is marked
**Saturated** when its wait is at least 20 ms and at least 2.5 times its wait
at rest, with either the disk busy or the processor waiting on it. The CPU card
says how much of the processor's time was spent waiting on disks.

**Trends** under the live cards draws the last 24 hours, 7 days or 30 days
from the samples the server records once a minute: processor and disk wait,
memory, the disk wait with its rest and saturation lines, the disks' busy
share and throughput, network in and out beside the streaming actually served,
streams and transcodes, and how full the library disks are. Processor, disk
and network figures are the whole machine's; a copy or a neighbouring service
reading the same disks shows there too. The dashboard carries a **Disks** tile
with the disk that waits the most.

<figure class="evey-shot" markdown="span">
  ![Admin → System Health on the demo server](../images/admin-system-health.webp){ loading=lazy }
  <figcaption><strong>Admin → System Health</strong>, with the background work running under it.</figcaption>
</figure>

## Logs

**Admin → Logs & Debug** searches the server's log and follows it live
(**Live**), narrowed with **Where** to one area (player and transcode, seek
index, subtitles, intro detection, Chromecast, auth, infrastructure...). It is
the first place to look when a user reports a problem.

The same log is on disk, one JSON file per day in `./evey-data/logs/`
(`/data/logs/evey-YYYY-MM-DD.log` in the container), plus an hour-suffixed
file (`evey-YYYY-MM-DD-HH.log`) when a file passes 50 MB
(`EVEY_LOG_MAX_SIZE_MB`), kept 90 days by default.
`docker compose logs evey` shows only what the container prints while it
starts, which is what to read when the server does not come up. See
[Troubleshooting](troubleshooting.md#the-logs).

## How playback actually went

**Admin → Streaming Quality** is built from what the players report while they
play (buffer level, rebuffering, throughput, in the CMCD format): how often
viewers waited, the titles that stall most, and the kinds of device that
struggle, over the last day or week.

The server also acts on it. When one kind of source keeps making viewers wait,
it lowers the maximum quality for that kind of source for a while, on top of
the calibrated ceiling, then lifts the limit again on its own. The active
limits are listed under **Automatic quality limits**, with the reason and the
expiry; **Reset** drops one immediately.

### One playback at a time, from another tool

To answer "why did this playback buffer?" from a dashboard of your own, the
server lists its recent play sessions with their quality, and gives each one
in detail, to an administrator or to an API key with the `qoe:read` scope:

```bash
curl -H "Authorization: Bearer evey_..." \
  "https://media.example.com/api/v1/admin/qoe/sessions?limit=20"
curl -H "Authorization: Bearer evey_..." \
  "https://media.example.com/api/v1/admin/qoe/sessions/<session id>"
```

Each session says who played (account and profile), on which device, which
title, what the server decided (copy or transcode for each track, with the
reason codes) and served, the temporary quality limit it applied if any, and
how it went: the time to the first frame, the number and length of the
stalls, the buffer the player reported, the rungs it moved between and the
bitrate of what it fetched, and whether the player gave up. The detail adds
the timeline: each stall with its position, the failure with its position and
error code, each change of rung, and the player's records request by request.

Where the figures come from:

| Figure | Source |
| --- | --- |
| Buffer, bitrate, throughput, rung changes | The CMCD keys every web player and native app attaches to its requests (`bl`, `br`, `mtp`, `tb`, `bs`), filed under the play session (`sid`). |
| Note on the buffer | A player reports `bl` when it asks for the next segment, right after appending the previous one: the minimum is never an empty buffer. The stalls say when it ran dry. |
| Time to first frame, stalls | The player's own report, the same on the web, the phone and the television apps: from the moment it starts loading the stream to the first frame, and each wait for data after playback started, outside a seek and a pause, of 100 ms or more. The apps' player has no seek event: a wait where the playhead jumped is taken for a seek. |
| Failure | The player's own report when it gives up (the error screen): the position, a short error code (`hls:fragLoadError`, `hls:http_404`, `ERROR_CODE_...`, never a message) and how long it had been waiting for data. A stall open at that moment is closed with it. The list counts these per session (`fatals`, with the last `fatalCode`): a non-zero count is a failed playback. |
| Decision, reasons, quality limit | Recorded by the server when it serves the master playlist. A direct play has none (no master). |

The route gives the account name and the device name the player chose, never
an IP address or a user agent. A `qoe:read` key therefore gives the named
viewing history: who watched what, when and on which device, for as long as
play sessions are kept; give it only to a tool you trust. Nothing is sent
anywhere: a tool has to ask the server. The CMCD records are kept for the QoE retention
(`EVEY_QOE_RETENTION_DAYS`, 30 days by default), the startup, stall and
failure marks for as long as their play session (500 marks per session at
most).

## History and statistics

- **Admin → Analytics**: plays today and this week, active users, the most
  watched titles of the last 30 days.
- **Admin → Activity**: the history of plays and of administrative actions,
  and the background work in progress.

How long each kind of history is kept is set in **Admin → Server Config →
Data & retention** (play sessions, audit log, server metrics, streaming
quality). A change applies at the next daily cleanup.

## Prometheus metrics

`GET /metrics` serves the server's counters in the Prometheus text format, all
named `evey_...`. It answers a fixed token set in `EVEY_METRICS_SCRAPE_TOKEN` and sent as
`Authorization: Bearer <token>`, so that Prometheus or Grafana can scrape from
anywhere without signing in; an administrator session is accepted only from
the container's own loopback
([Backups, logs and monitoring](../environment/logs-monitoring.md)). The
families worth a first chart:

| Metric | What it tells |
| --- | --- |
| `evey_transcodes_active`, `evey_transcode_queue_depth` | Background transcode jobs (outside live playback) running, and waiting for a slot. |
| `evey_hlsvod_sessions_active`, `evey_hlsvod_sessions_rejected_total` | FFmpeg processes producing playback segments, and starts refused because the server was at its limit. |
| `evey_hlsvod_cache_size_bytes`, `evey_hlsvod_cache_evicted_bytes_total` | Size of the segment cache on disk, and what the sweeper freed. |
| `evey_hls_first_segment_seconds` | How long a playback waited from its playlist to its first segment, by serving path (`transcode`, `ffmpeg-copy`). The wait viewers feel at start-up. |
| `evey_mkvgo_walks_in_flight`, `evey_mkvgo_plan_stats` | The in-process packager: windows being read, queued reads (`stat="slot_waits"`), see [MKVGo in Evey](../playback/mkvgo.md#load-replaced-files-and-updates). |
| `evey_http_requests_total`, `evey_http_request_duration_seconds` | Requests and latency by method and path. |
| `evey_watcher_alive`, `evey_scan_queue_depth` | Whether each library's folder watcher answered its last check (1 or 0), and files waiting to be scanned. |

[`alerts.example.yml`](alerts.example.yml) holds example alerting rules built
on these metrics, to copy into your own Prometheus rule files.

## Command line

`evey admin doctor` checks the whole server in one report; the other
diagnostic commands are listed in [Command line](../runbooks/cli.md).

<!-- sources
who's online: frontend/apps/web/src/features/admin/DashboardOnline.tsx (presence heartbeat, profile names, idle, SendCastReceiverCommand) ; i18n admin.online.*
logs: internal/pkg/logger/logger.go - New (file only outside DevMode), rotatingWriter ; config EVEY_LOG_RETENTION_DAYS ; docker-compose.yml ./evey-data:/data
disks and trends: internal/pkg/sysinfo/diskio.go (DiskIO, DiskSaturated, SaturationAwaitMs) ; internal/app/activity/metrics_sampler.go (recordDisks, WithStorage) ; postgres server_metric_repo.go GetBucketed/IdleDiskAwaitMs ; proto ActivityService.ListServerMetrics, DashboardInfo.disks ; web features/admin/SystemTrends.tsx, DiskIO.tsx ; tests sysinfo diskio_test.go, SystemTrends.test.tsx
labels: i18n admin.sessions.*, admin.systemHealth.*, admin.logs.where.*, admin.logs.live, admin.qoe.*, admin.analytics.*, admin.activity.*, admin.serverSettings.*RetentionDays, retentionSweepHint
automatic limits: i18n admin.qoe.overrides.*
per-session quality: proto/evey/v1/qoe_session.proto ; internal/adapters/driven/postgres/play_session_qoe_repo.go ; internal/adapters/driving/http/transcode_vod_qoe_decision.go ; frontend/packages/client/src/lib/qoeMarks.ts (MIN_STALL_MS, shared tracker) ; frontend/packages/client/src/native/useQoEMarks.ts (apps) ; scope internal/pkg/auth/rbac.go ScopeQoERead
metrics: internal/pkg/metrics/metrics.go (names), HLSFirstSegmentSeconds fed by internal/adapters/driving/http/transcode_first_segment.go ; internal/adapters/driving/http/auth_middleware.go - httpScrapeOrAdminMiddleware (Bearer scrape token or admin JWT) ; docs/adr/0018-cmcd-qoe-pipeline.md
-->
