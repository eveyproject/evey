---
source_sha: 4ba2c3fd1d7a2aac23fd6325052fe6333c50e02fb0ae20364169cd1d3ebcadf0
reviewed: true
---
# 编写播放客户端 { #writing-a-playback-client }

本页写给不读服务器代码、要编写从 Evey 服务器播放媒体的应用的人：手机或电视应用、同时连接多台服务器的客户端、脚本。它按调用发生的顺序走完一次播放，列出客户端必须处理的错误，然后是一个完整客户端还要调用的其余接口。

描述这些调用的 OpenAPI 文件有两组：

- [公开 API](public/README.md) 的文件，根据服务器的 gRPC 定义生成：登录、档案、媒体库，以及播放会话（`/api/v1/playback/...`）；
- [streaming.swagger.json](public/streaming.swagger.json)，手写，描述播放器直接加载的路由：播放决策、文件本身、HLS 和 DASH 清单及其分段、字幕、进度条缩略图、图片、片头片段，以及儿童档案要经过的检查。

两者遵循同一条稳定性规则：路由或参数永远不会被原地删除或改名；它会先被标记为已弃用，并至少保留两个服务器版本（[ADR-0004](https://github.com/eveyproject/evey/blob/master/docs/adr/0004-proto-deprecation-strategy.md)，[ADR-0032](https://github.com/eveyproject/evey/blob/master/docs/adr/0032-streaming-routes-are-public-api.md)）。一旦手写文件与服务器读取的路由和参数不再一致，仓库中的一个测试就会失败。

## 完整流程 { #the-walkthrough }

1. 登录，获得会话令牌和刷新令牌。
2. 选择档案：列出账户的档案，通过刷新来切换。
3. 在媒体库中找到要播放的媒体。
4. 带上设备的能力，询问 `playback-info` 这台设备会收到什么。
5. 为该媒体签发一个流令牌。
6. 打开决策指向的 URL：文件（`/stream`）或 HLS 主清单（`/hls/master.m3u8`）。
7. 打开播放会话，播放时上报位置。
8. 上报最后的位置，然后停止会话。

下面的每个请求都发往服务器的地址，例如 `https://media.example.com`。网关路由的请求和响应中，JSON 字段名用 camelCase（`accessToken`、`mediaItemId`）；`playback-info` 的响应用 snake_case（`play_method`），与规范一致。

## 1. 登录 { #1-sign-in }

```http
POST /api/v1/auth/login
Content-Type: application/json
X-Persistent-Session: true

{"username": "alice", "password": "..."}
```

响应包含 `accessToken`（会话令牌）、`refreshToken` 和 `user`（含 `user.id`）。每次调用都以 `Authorization: Bearer <accessToken>` 发送会话令牌。

会话令牌有效期很短（15 分钟，除非管理员修改了 `EVEY_JWT_ACCESS_TTL`）。在它过期之前，或收到 401 时，获取一对新令牌：

```http
POST /api/v1/auth/refresh
Content-Type: application/json
X-Persistent-Session: true

{"refreshToken": "..."}
```

刷新令牌会轮换：保留每次响应返回的那个，丢弃之前的。`X-Persistent-Session: true` 请求设备应用保存的长期刷新令牌（180 天，除非修改了 `EVEY_JWT_REFRESH_LONG_TTL`）；不带这个请求头时，它有效 7 天。没有键盘的电视可以改用快速连接登录（`user.swagger.json` 中的 `/api/v1/auth/quick-connect/...`）。

会话令牌是一个 JWT。其内容说明它代表哪个档案（`profile_id`）以及何时过期（`exp`）；客户端可以读取，但从来不必读取。

## 2. 选择档案 { #2-pick-the-profile }

登录会启用账户的默认档案。列出档案以供选择：

```http
GET /api/v1/users/{userId}/profiles
Authorization: Bearer <accessToken>
```

每个档案都说明它是否为儿童档案（`isKids`）以及是否设有 PIN（`hasPin`）。要切换，用该档案的 id 进行刷新：

```http
POST /api/v1/auth/refresh
Content-Type: application/json

{"refreshToken": "...", "profileId": "prf-..."}
```

新的会话令牌代表该档案：媒体库列出什么、能播放什么、进度保存在哪里，都随之而定。

**离开受限档案需要 PIN。** 从儿童档案（或设有家长控制和 PIN 的档案）切换到限制更少的档案时，只要请求没有带上凭证，就会被拒绝，返回 403 和消息 *Parental PIN required to switch to this profile*。向用户索取目标档案的 PIN，然后：

```http
POST /api/v1/profiles/{targetProfileId}/parental/verify-pin
Authorization: Bearer <accessToken>
Content-Type: application/json

{"pin": "1234"}
```

响应为 `{"valid": false}`，或 `{"valid": true, "pinToken": "..."}`。在 `profileId` 旁加上 `"pinToken": "..."` 重新刷新。凭证有效期很短：请立即使用。输错 PIN 会按档案限流；超过限制后响应为 429 `errors.auth.too_many_attempts`。切换到儿童档案不需要 PIN。

切换到受限档案还会吊销之前签发的流令牌：在上一个档案下交给播放器的 URL 会失效。请重新签发（第 5 步）。

**开放时段。** 儿童档案可以设有开放时段。随时都可以切换到它；但在时段之外，为它发起的调用随后会以 403 和下面的内容响应（在网关路由上，`message` 会翻译成档案的语言），播放路由还会加上请求头 `X-Evey-Error: profile_closed`。请以两者都包含的 `reason: PROFILE_CLOSED` 为准：

```json
{
  "code": 7,
  "message": "errors.profile.closed",
  "details": [{
    "@type": "type.googleapis.com/google.rpc.ErrorInfo",
    "reason": "PROFILE_CLOSED",
    "domain": "evey",
    "metadata": {"profile_id": "prf-...", "next_open": "2026-01-01T17:00:00Z"}
  }]
}
```

档案关闭期间仍有少数调用会响应：刷新（用于切换到其他档案）、退出登录、当前用户（`GET /api/v1/users/me`）和档案列表、头像、`verify-pin`、`GET /api/v1/profiles/{id}/schedule`（时段、`access.open`、`access.nextOpen`），以及带 `{"pin": "..."}` 的 `POST /api/v1/profiles/{id}/schedule/unlock`（账户中任一成人档案的 PIN 都能打开它，直到其时间表的下一个时段开始）。这样客户端可以显示档案何时重新开放、让家长打开它，或回到档案选择。时段结束时正在写出的响应（作为一个长字节范围读取的电影）会在那一刻被切断。

## 3. 找到媒体 { #3-find-the-media-item }

媒体库的调用在 `library.swagger.json` 中。播放器需要的有：

- `GET /api/v1/libraries`：媒体库（`libraries[].id`，视频的 `type` 为 `LIBRARY_TYPE_MOVIES` 或 `LIBRARY_TYPE_SHOWS`）；
- `GET /api/v1/media?libraryId=...&type=MEDIA_ITEM_TYPE_MOVIE`：一个媒体库中的电影（`items[]`）；剧集用 `type=MEDIA_ITEM_TYPE_SERIES`；
- `GET /api/v1/media?parentId=<剧集 id>`：它的各季（`MEDIA_ITEM_TYPE_SEASON`），`parentId=<季 id>`：该季的各集（`MEDIA_ITEM_TYPE_EPISODE`）。

不带 `type` 和 `parentId` 时，列表会混合所有种类的条目。可播放的条目是电影或单集；它的 `id` 就是后续步骤使用的媒体 id。

`GET /api/v1/media/{id}` 返回条目及其 `streams`。提供音轨或字幕轨选择的客户端，**在同一种类内部**按条目列出的顺序从 0 开始编号：第一个音频流就是音轨 0，不论它在文件中的 `index` 是多少。下文 `audioTrack`、`subtitleTrack` 和 `/subtitle/{track}` 都用这种编号。

## 4. 询问会提供什么 { #4-ask-what-will-be-served }

```http
GET /api/v1/media/{id}/playback-info?videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
Authorization: Bearer <accessToken>
```

这些参数描述设备。缺少某个参数时，按普通浏览器能播放的内容处理，这很少适合原生应用：请声明它们。

| 参数 | 含义 |
| --- | --- |
| `videoCodecs` | 解码器接受的视频编解码器：`h264`、`hevc`、`vp9`、`av1`。 |
| `audioCodecs` | 设备能解码的音频编解码器：`aac`、`mp3`、`opus`、`flac`、`ac3`、`eac3`、`dts`、`truehd`。 |
| `containers` | 播放器能作为文件打开的容器。Matroska 文件只会原样交给声明了 `mkv` 的客户端。 |
| `pixelFormats` | 解码器接受的像素格式（`yuv420p`、`yuv420p10`、`hevc:yuv420p10`）。 |
| `hdr` | 屏幕能显示 HDR10 或 HLG 时为 `1`；否则 HDR 源会被转换为 SDR。 |
| `dv` | 屏幕还能显示杜比视界、且设备能播放配置 8 的视频流时为 `1`。只与 `hdr` 一起读取：这时双层的配置 7 视频轨会转换为配置 8.1 送出，而不是只送出它的 HDR10 基础层。 |
| `maxAudioChannels` | 音频输出的声道数（立体声电视为 2）。 |
| `maxHeight`、`maxWidth` | 解码器的上限，或观众选择的画质。 |
| `maxH264Level`、`maxH264Height` | H.264 解码器的限制，当它们低于其余限制时。 |
| `maxBitrate` | 客户端自行设定的上限，单位 kbit/s。 |
| `networkType` | `cellular` 会应用档案的移动网络上限。 |
| `fmp4AudioPassthrough` | 播放器接受封装在分段 MP4 中的 MP3 时为 `mp3`。 |
| `audioTrack` | 要播放的音轨。缺省时：由档案语言选出的那条。 |
| `subtitleTrack` | 已开启的字幕轨。只有图形字幕会改变决策：它会被烧录进画面。 |

响应：

```json
{
  "play_method": "direct_stream",
  "video_decision": "copy",
  "audio_decision": "copy",
  "subtitle_decision": "external",
  "transcode_reasons": ["container_incompatible"]
}
```

`play_method` 决定第 6 步的 URL：`direct_play` 表示设备原样读取文件，打开 `/stream`；其他任何值（`direct_stream`、`transcode`）表示由服务器构建流，打开 HLS 主清单。

画面和声音如何处理，见 `video_decision` 和 `audio_decision`：`copy`（轨道按文件中的原样发送，重新封装成分段）或 `transcode`（重新编码；`video_codec`、`audio_codec`、`max_height`、`max_audio_channels` 说明编码成什么）。`play_method: transcode` 也可能伴随两个 `copy` 决策：此时原因涉及文件而不是轨道，例如 `sibling_audio_undecodable`（文件中另一条音轨是设备无法解码的，所以不把整个文件交给它）。`transcode_reasons` 解释这个选择，用于显示或日志；可能会出现新的原因。这个决策就是主清单所做的决策：发送相同的参数，主清单提供的就是这个响应所描述的内容。服务器如何得出决策，见[播放是如何决定的](../playback/how-playback-is-decided.md)。

## 5. 签发流令牌 { #5-mint-a-stream-token }

播放器自己加载媒体 URL，往往无法添加请求头。给它一个流令牌，而不是会话令牌：

```http
POST /api/v1/media/{id}/stream-token?purpose=native
Authorization: Bearer <accessToken>
```

```json
{"token": "1dd3966e-...", "mediaId": "..."}
```

该令牌只为这个档案打开这个媒体的播放路由，别的都不能访问。它的有效期是滑动的：每次用它发出的请求都会延长它。`purpose=native` 给它原生播放器撑过长时间暂停所需的更长有效期；不加时，两次请求之间令牌只维持几分钟，适合持续加载的播放器。URL 中的会话令牌（`?token=<JWT>`）在播放路由上会被拒绝：只有流令牌可以放在 URL 中。

流令牌有三种用法：URL 中的 `?token=`、`Authorization: Bearer <流令牌>`，或服务器在该媒体的 HLS 响应上设置的 `evey_hls` cookie。

## 6. 打开流 { #6-open-the-stream }

**直接播放：**

```
GET /api/v1/media/{id}/stream?token=<流令牌>
```

磁盘上原样的文件，支持字节范围（`Range: bytes=0-` 返回 206）。只在 `direct_play` 时打开它：其他任何方式下，设备都无法读取这个文件。

**HLS**（`direct_stream` 和 `transcode`），带上与第 4 步相同的能力参数：

```
GET /api/v1/media/{id}/hls/master.m3u8?token=<流令牌>&videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
```

把这个 URL 交给播放器（AVPlayer、ExoPlayer/Media3、hls.js）。主清单引用的一切（变体播放列表、音频版本、字幕版本、分段、密钥）都是相对 URI，已经带有服务器需要的内容，包括令牌：相对于主清单的 URL 解析它，并原样请求，绝不要自行重建。分段是分段 MP4（CMAF）。媒体的每条音轨都是主清单中的一个音频版本（`EXT-X-MEDIA TYPE=AUDIO`，带语言），每条文本字幕都是一个 WebVTT 版本（`TYPE=SUBTITLES`，`X-EVEY-TRACK` = 它的字幕轨编号）：播放器无需新的主清单即可切换。`audioTrack` 只决定默认的那条。

**DASH：** 同一路由用 `manifest.mpd` 代替 `master.m3u8`，返回基于相同分段的 MPD。MPD 中的字幕 URI 不带令牌：DASH 播放器必须保留清单响应设置的 `evey_hls` cookie，或以 `Authorization: Bearer` 发送流令牌。

主清单的可选参数：`startSec`（播放将从哪里开始，让服务器先准备这些分段；清单仍从 0 开始，由播放器跳转）、`screenHeight`（不提供比屏幕更高的版本）、`audioOffsetMs`（观众要求的声音延迟，正数 = 更晚）、单集上的 `gapless=1`（在服务器能做到时，用一个主清单串联后续各集）。规范列出了服务器写入它所提供 URI 的参数（`fp`、`vd`、`src` 等）：客户端从不设置它们。

**HLS 之外的字幕。** 直接播放时，以 WebVTT 获取文本轨：

```
GET /api/v1/media/{id}/subtitle/{track}?token=<流令牌>
```

`{track}` 是字幕轨编号。图形轨（PGS、VobSub、DVB）以 `application/vnd.evey.pgs` 响应，这是 Evey 自有容器中的已解码图像，其格式不属于本 API；客户端应改为向 `playback-info` 和主清单发送 `subtitleTrack`，播放服务器把字幕画进画面的 HLS 流。

**播放器周边**，都使用同一个令牌：

| 路由 | 用途 |
| --- | --- |
| `GET /api/v1/media/{id}/segments` | 片头、前情回顾、片尾和预告的时间段（`startMs`、`endMs`），用于跳过按钮；`introAutoSkip` 表示服务器是否要求客户端自动跳过。 |
| `GET /api/v1/media/{id}/chapters` | 章节标题和时间。 |
| `GET /api/v1/media/{id}/trickplay` | 进度条缩略图：一个 WebVTT 索引，其条目指向拼图图像中的图块（`...#xywh=x,y,w,h`），URL 可直接加载。没有缩略图时为空。 |
| `GET /api/v1/media/{id}/artwork/{artType}` | `poster`、`backdrop`、`logo`、`thumb`、`still`。公开，无需令牌。`?w=` 请求指定宽度（Accept 请求头列出 WebP 时返回 WebP）。 |

## 7. 打开会话，上报进度 { #7-open-the-session-report-progress }

播放会话就是服务器所认定的“正在观看”：它保存续播位置、观看记录、账户的流数限制，以及管理员的正在播放面板。

```http
POST /api/v1/playback/start
Authorization: Bearer <accessToken>
Content-Type: application/json

{"mediaItemId": "...", "deviceName": "Living room TV", "clientName": "My Player"}
```

响应就是会话；保存它的 `id`。`deviceName` 和 `clientName` 是管理员看到的内容；请求中的 `playMethod` 和 `deviceId` 字段目前不会保存。然后在播放期间，每隔几秒以及在暂停、继续和跳转时：

```http
POST /api/v1/playback/progress
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-...", "positionMs": 754000, "isPaused": false}
```

每次上报大于 0 的位置，都会在几秒内保存（服务器会合并写入）：`GET /api/v1/playback/{mediaItemId}/progress` 可读回（`positionMs`、`durationMs`、`percentComplete`、`played`）。下一次播放用 `startSec` 加一次跳转从该位置开始。短于 5 分钟的条目不保留续播位置，超过时长 90% 的位置会把条目标记为已看（`played: true`）。

`GET /api/v1/playback/resume` 是“继续观看”列表：`{"items": [...], "progress": [...]}`，即媒体及其位置。条目在其已保存的位置达到 3 分钟后出现在其中，看完后移出；不足 3 分钟时，位置仍为条目本身保留，但列表不会提供它。

当账户或档案达到上限时，`start` 会以 `RESOURCE_EXHAUSTED`（HTTP 429）`errors.playback.max_streams_reached` 或 `errors.playback.max_devices_reached` 拒绝。停止上报的会话会在一段时间后由服务器结束：崩溃的播放器不会一直占着流名额。

## 8. 停止 { #8-stop }

把最后的位置作为一次进度上报发送，然后停止会话：

```http
POST /api/v1/playback/stop
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-..."}
```

`stop` 结束会话；它不保存位置。其请求中的 `positionMs` 字段目前不会被读取：保留的位置是最后一次上报的位置。

## 错误 { #errors }

| 状态 | 何时 | 怎么做 |
| --- | --- | --- |
| 401 | 没有凭据、会话令牌过期、流令牌未知或过期、播放 URL 中带会话令牌。 | 刷新会话，或签发新的流令牌，然后重试。 |
| 403 `X-Evey-Error: profile_closed` | 儿童档案处于时段之外。 | 显示 `next_open`；提供档案选择或家长开启。 |
| 403 其他 | 流令牌用于其他媒体、其他账户的档案。 | 为这个媒体签发令牌。 |
| 404 | 条目不存在，或该档案无权查看（无媒体库访问权限、家长控制）。服务器有意对这三种情况给出相同的响应。 | 不要重试。 |
| 410 `X-Evey-Error: stale_rendition` | 转码版本（`stream_N.m3u8` 及其分段）在读取主清单之后被重新规划：服务器上的设置变了，或 URL 的参数已不再描述同一次播放。 | 重新请求 `playback-info` 和主清单，并在当前位置重新加载播放器。 |
| 410 不带 `X-Evey-Error` | 复制版本（`od_...`）的播放列表或分段，其文件在读取主清单之后在磁盘上被替换（其 `src` 参数不再指向磁盘上的文件）。 | 同上：HLS 或 DASH URL 上的任何 410 都意味着从 `playback-info` 重建。 |
| 503 带 `X-Evey-Error` | 服务器现在无法提供。`too_many_streams`、`calibrating`、`file_not_ready`、`cache_full`：在 `Retry-After` 秒后重试。`file_needs_remux`、`source_too_heavy`：重试无济于事（前者需要管理员重新封装文件，后者需要能原样读取源文件的设备）。 | 根据代码选择提示文字；响应体中的 `message` 是技术性英文。 |
| 503 不带 `X-Evey-Error` | 播放请求的速率限制。 | 在 `Retry-After` 之后重试。 |

在播放路由上，错误响应体是以 `Content-Type: text/plain` 发送的 JSON（`{"message": "..."}`）：不论声明的类型是什么都要解析响应体，并以状态码和 `X-Evey-Error` 为准。网关路由（登录、档案、媒体库、播放会话）以 gRPC 状态的形式返回错误，`{"code": ..., "message": ..., "details": [...]}`，其中 `message` 已翻译成档案的语言。

## 完整示例 { #a-complete-example }

一个使用 `curl` 和 `jq` 的 shell 会话，从登录到停止。它在一台能解码 H.264 和 AAC、能打开 MP4 文件的设备上，播放第一个媒体库中的第一部电影。

```sh
SERVER=https://media.example.com

# 1. 登录
LOGIN=$(curl -s -X POST "$SERVER/api/v1/auth/login" \
  -H 'Content-Type: application/json' -H 'X-Persistent-Session: true' \
  -d '{"username":"alice","password":"secret"}')
ACCESS=$(echo "$LOGIN" | jq -r .accessToken)
REFRESH=$(echo "$LOGIN" | jq -r .refreshToken)
USER_ID=$(echo "$LOGIN" | jq -r .user.id)
AUTH="Authorization: Bearer $ACCESS"

# 2. 档案（默认档案已经启用）
curl -s "$SERVER/api/v1/users/$USER_ID/profiles" -H "$AUTH" | jq '.profiles[] | {id, name, isKids, hasPin}'

# 3. 一部电影
LIB=$(curl -s "$SERVER/api/v1/libraries" -H "$AUTH" | jq -r '.libraries[0].id')
MEDIA=$(curl -s "$SERVER/api/v1/media?libraryId=$LIB&type=MEDIA_ITEM_TYPE_MOVIE" -H "$AUTH" | jq -r '.items[0].id')

# 4. 针对这台设备的决策
CAPS='videoCodecs=h264&audioCodecs=aac&containers=mp4&maxAudioChannels=2'
INFO=$(curl -s "$SERVER/api/v1/media/$MEDIA/playback-info?$CAPS" -H "$AUTH")
METHOD=$(echo "$INFO" | jq -r .play_method)

# 5. 一个流令牌
TOKEN=$(curl -s -X POST "$SERVER/api/v1/media/$MEDIA/stream-token?purpose=native" -H "$AUTH" | jq -r .token)

# 6. 交给播放器的 URL
if [ "$METHOD" = direct_play ]; then
  URL="$SERVER/api/v1/media/$MEDIA/stream?token=$TOKEN"
else
  URL="$SERVER/api/v1/media/$MEDIA/hls/master.m3u8?token=$TOKEN&$CAPS"
fi
echo "$URL"

# 7. 会话与进度
SESSION=$(curl -s -X POST "$SERVER/api/v1/playback/start" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"mediaItemId\":\"$MEDIA\",\"deviceName\":\"Shell\",\"clientName\":\"example\"}" | jq -r .id)
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":60000,\"isPaused\":false}"

# 8. 最后的位置，然后停止
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":90000,\"isPaused\":true}"
curl -s -X POST "$SERVER/api/v1/playback/stop" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\"}"

# 服务器保存了位置（几秒内写入）
sleep 6
curl -s "$SERVER/api/v1/playback/$MEDIA/progress" -H "$AUTH" | jq '{positionMs, durationMs}'
```

## 完整客户端的其余部分 { #the-rest-of-a-complete-client }

上面的流程播放一个条目。一个日常使用的应用还要在没有键盘时登录、填充主页、记录观看状态、离线下载、播放音乐和照片，并与账户的其他设备通信。由 gRPC 定义生成的路由在[公开 API](public/README.md) 的文件中描述；手写的路由在这里描述，因为没有 OpenAPI 文件涵盖它们。

### 无密码登录 { #signing-in-without-a-password }

**Quick Connect** 把电视与一台已登录的设备配对：

1. 电视调用 `POST /api/v1/auth/quick-connect/initiate?secretAware=true`（这是查询参数，不是请求体；需要长会话时加上 `X-Persistent-Session: true`）。响应包含 `code`、`secret` 和 `expiresAt`（两分钟后）。电视以大写显示 `code` 的最后六个字符。
2. 用户在已登录的设备上输入它们：`POST /api/v1/auth/quick-connect/authorize`，请求体 `{"code": "K7Q2MX"}`。儿童配置文件或受家长控制的配置文件会被拒绝（403 `errors.auth.profiles_need_non_kids`）；未知或已过期的代码返回 404 `errors.user.invalid_expired_code`。
3. 电视在 `X-Quick-Connect-Secret` 头（或 `?secret=`）中带上 secret 来取回令牌：要么轮询 `GET /api/v1/auth/quick-connect/{code}`，批准前返回 `{"authorized": false}`，之后返回一次 `{"authorized": true, "auth": {"accessToken": "...", "refreshToken": "..."}}`；要么打开事件流 `GET /api/v1/auth/quick-connect/{code}/events`，它发送一行 `data:`：`{"event": "authorized", "accessToken": ..., "refreshToken": ...}`、`{"event": "expired"}` 或 `{"event": "error"}`。

新会话以账户的默认配置文件行事。退出登录是 `POST /api/v1/auth/logout`，请求体 `{"refreshToken": "..."}`，结束该设备的会话；`GET /api/v1/users/me` 返回已登录的用户。

### 主页 { #the-home-screen }

`GET /api/v1/feeds/config` 列出配置文件显示的行，带 `feedType`、`enabled`、`displayOrder` 和 `maxItems`（管理员的默认值与配置文件的选择合并后的结果）。有几行在 `/api/v1/feeds/` 下有自己的路由（`recently-added`、`recommended`、`similar/{mediaItemId}`、`resume-playback`、`next-episode`），返回 `{"items": [...]}`；其余的（`most_popular`、`collections`、`library:<id>`、`plugin:<id>`）在那里没有路由。官方应用的"继续观看"行是 `GET /api/v1/playback/resume`（[第 7 步](#7-open-the-session-report-progress)），其中也包含正在追的剧集的下一集；`GET /api/v1/playback/next-up` 已停用，返回空列表。剧集的播放按钮请求 `GET /api/v1/playback/series/{seriesId}/play-target`：如果上次播放的一集未看完就是它，否则是下一集，否则是第一集。

### 浏览与观看状态 { #browsing-and-watch-state }

这些都在 OpenAPI 文件中：搜索（`GET /api/v1/media/search`）、筛选（`GET /api/v1/media/filter`，以及用于获取某个媒体库取值的 `/libraries/{id}/filter-facets` 和 `/libraries/{id}/genres`）、带季的剧集（`GET /api/v1/media/{id}/series-aggregate`）、人物、合集、收藏、点赞与点踩（`/media/{id}/rate`）、播放列表和媒体请求。观看状态：`POST /api/v1/playback/{mediaItemId}/watched` 和 `/unwatched`，历史在 `GET /api/v1/playback/history`，`DELETE /api/v1/playback/history` 会清除该配置文件的全部进度。`GET /api/v1/playback-settings` 给出管理员选定的跳转按钮时长（`skipForwardSeconds`、`skipBackwardSeconds`）。

### 来自提供方的字幕 { #subtitles-from-a-provider }

观众可以从服务器的字幕提供方获取字幕并添加到某个条目，供所有观看者使用：

- `GET /api/v1/media/{id}/subtitles/search?language=fr`：`{"results": [{"fileId", "fileName", "language", "format", "rating"}]}`；
- `POST /api/v1/media/{id}/subtitles/download`，请求体 `{"fileId": 123, "language": "fr", "format": "srt"}`：返回 201 和保存的字幕；
- `GET /api/v1/media/{id}/subtitles`：以这种方式添加的字幕。

删除字幕（`DELETE /api/v1/media/{id}/subtitles/{subtitleId}`）仅限管理员。

### 离线下载 { #offline-downloads }

下面每个路由都使用该条目的流令牌（第 5 步），并拒绝一起观看的访客令牌。

- **原样文件：** `GET /api/v1/media/{id}/download?token=...`，支持字节范围。
- **设备能播放其音频的副本**（视频和字幕复制，音频重新编码为立体声 AAC）：`POST /api/v1/media/{id}/compat-download?renderable=aac,mp3` 启动它并返回 `{"status", "error", "permille"}`。`status` 为 `unnecessary`（文件已有 `renderable` 中的音轨）、`preparing`（202）、`ready`、`failed` 或 `absent`。轮询 `GET /api/v1/media/{id}/compat-download/status`，然后下载 `GET /api/v1/media/{id}/compat-download`（未就绪时返回 409 和状态）。
- **更轻的 720p 副本，分段：** `GET /api/v1/media/{id}/reduced-download/plan` 在不启动任何任务的情况下说明副本是否值得做（`available`）、服务器是否推荐（`offer`）、其 `estimatedBytes`，以及每段 `sliceSec` 秒的段数 `slices`。`POST /api/v1/media/{id}/reduced-download` 启动它；状态中增加 `slicesReady`、`slices` 和 `durationMs`，`status` 也可能是 `interrupted`（再次 POST 以继续）。按顺序获取 `GET .../reduced-download/slice/{n}`：409 表示尚未生成，410 表示已释放，获取第 n 段会释放它之前的各段。这些段是 Matroska 文件，需在设备上按顺序拼接；拼接后文件的时长必须设为 `durationMs`。完成后用 `DELETE .../reduced-download` 释放服务器。

这两种副本只在能生成它们的服务器上存在；否则路由返回 404，表示"不要提供"。合集、播放列表、曲目和专辑用各自的令牌下载：`POST /api/v1/download-token/{id}` 返回 `{"token": "..."}`，只对该 id 有效，然后 `GET /api/v1/collections/{id}/download?token=...`（或 `/playlists/{id}/download`、`/music/tracks/{id}/download`、`/music/albums/download?libraryId=...&albumId=...`，使用为 `albumId` 签发的令牌）。

### 音乐与照片 { #music-and-photos }

列表在 `music.swagger.json` 和 `photo.swagger.json` 中。曲目作为文件播放，支持字节范围：`GET /api/v1/music/tracks/{id}/stream`。由于音频播放器和图片视图常常无法设置请求头，少数路由接受 `?token=` 形式的会话令牌，且仅限 GET：曲目流、曲目和专辑封面、`GET /api/v1/photos/{id}/serve`（`?w=` 指定宽度，`?fmt=webp`）、配置文件头像、条目图片和 `GET /api/v1/media/{id}/snapshot`。其他所有路由都拒绝 URL 中的会话令牌。

`POST /api/v1/music/tracks/{id}/played` 为配置文件记一次播放。曲目播放期间，大约每十秒调用一次 `POST /api/v1/music/nowplaying`，请求体 `{"sessionId", "trackId", "deviceName", "positionMs", "isPaused"}`（结束时加 `"stopped": true`），会在管理员的"正在播放"面板中显示它；响应中的 `remoteCommand`（`pause`、`stop` 等）是来自该面板的指令。`GET /api/v1/music/nowplaying/{sessionId}/command` 最多等待 25 秒获取一条指令。

### 配置文件 { #profiles }

配置文件通过 `user.swagger.json` 创建、编辑和删除。头像以 `multipart/form-data` 上传，字段 `avatar`，最大 5 MB 的图片：`POST /api/v1/profiles/{profileId}/avatar`。配置文件的家长控制设置在 `GET` 和 `PUT /api/v1/profiles/{id}/parental`，其时段在 `PUT /api/v1/profiles/{id}/schedule`。

### 通知 { #notifications }

应用内的通知列表、未读数和各配置文件的设置在 `notification.swagger.json` 中。服务器不会推流这些内容：请轮询 `GET /api/v1/notifications/unread-count`。要在应用关闭时收到通知，请让设备订阅 [Web 推送](web-push.md)。

### 一起观看 { #watch-together }

房间通过 `syncplay.swagger.json` 创建和加入（`POST /api/v1/syncplay/rooms`，以及带房间码的 `POST /api/v1/syncplay/join`）。没有账户的人用 `POST /api/v1/syncplay/join-code` 和 `{"code": "..."}` 加入，返回 `{"token", "roomId", "mediaId", "mediaType", "code"}`：`token` 是仅针对该条目的流令牌，仅用于视频房间（音乐房间返回 409），且不能下载。

播放通过 WebSocket `/api/v1/syncplay/rooms/{roomId}/ws` 保持同步。令牌放在 `Authorization: Bearer` 中；WebSocket 无法设置请求头时，作为子协议 `Bearer.<token>` 传递：已加入房间的成员的会话令牌，或访客的令牌。消息为 JSON，最大 8 KiB。

- 服务器先发送 `{"type": "state", "playing", "positionMs"}`（实时位置），然后是 `member_joined`、`member_left`、`host_changed` 以及其他人的命令。
- `play`、`pause` 和 `seek`（带 `positionMs`）只听从房主。任何成员都可以发送带自身位置的 `resync`，让整个房间跳到那里并播放，或发送 `catch_up`，只向请求者返回 `state`。`next`、`prev` 和 `setIndex`（`trackIndex`）由房主移动音乐房间的队列。
- 定期发送 `{"type": "ping"}`：发送 ping 的客户端在静默 90 秒后被断开，从不发送的在 5 分钟后被断开。

### 设备间遥控 { #remote-control-between-devices }

账户中的每个应用都可以在 `/api/v1/devices/ws` 保持一个 WebSocket（令牌规则相同），以接收账户其他设备的命令。它的第一帧须在 10 秒内发送：

```json
{"type": "register", "deviceId": "a stable id per install", "name": "Living room TV", "deviceType": "tv"}
```

`deviceType` 为 `tv`、`mobile` 或 `web`；`"listenOnly": true` 注册一个只接收设置变更、永远不会作为目标提供的设备。之后设备会收到 `{"type": "loadAndPlay", "mediaId", "positionMs"}`、`play`、`pause`、`seek`（`positionMs`），以及在服务器上保存的某项设置在别处被修改时收到 `{"type": "settingsChanged", "scope": "profile" | "homeLayout", "profileId"}`。服务器会关闭静默 120 秒的套接字；官方应用大约每 45 秒发送一次 `{"type": "ping"}`。每个账户最多 50 台设备。

要控制某台设备：`GET /api/v1/devices` 列出当前已连接的目标（`{"devices": [{"id", "name", "type", "connectedAt"}]}`），`POST /api/v1/devices/{id}/command` 发送上述命令之一（该设备已断开时返回 404）。

应用在前台时调用 `POST /api/v1/presence/heartbeat`，会在管理员面板中显示用户在线。

## 本 API 尚未涵盖的内容 { #what-this-api-does-not-cover-yet }

通过服务器的单点登录（OpenID Connect）登录时，会回到官方应用自己的地址（`evey://oidc-callback`）：第三方应用无法完成这一流程，应使用密码或 Quick Connect 登录。`/api/v1/client-updates/` 下的在线更新只服务于官方应用。

<!-- sources
login, refresh, profile switch, PIN proof: internal/app/user/auth.go - RefreshToken ; internal/adapters/driving/http/auth_handler.go - verifyPIN, writePINResult ; proto/evey/v1/user.proto - RefreshTokenRequest
persistent session: cmd/evey/gateway.go - gatewayHeaderMatcher ; internal/adapters/driving/grpcapi/user_handler.go - refreshTTLOverride ; internal/config/config.go - EVEY_JWT_ACCESS_TTL, EVEY_JWT_REFRESH_TTL, EVEY_JWT_REFRESH_LONG_TTL
opening hours: internal/adapters/driving/http/profile_closed.go - allowedWhileClosed, gateProfile, WriteProfileClosed ; internal/adapters/driving/http/schedule_handler.go ; internal/domain/user/schedule.go - OverrideUntil
track numbering: internal/adapters/driving/http/transcode_vod_fingerprint.go - explicitAudioTrack ; internal/app/transcoding/source_facts.go - SourceSubtitleCodec ; internal/adapters/driving/http/subtitle_handler.go
capabilities: internal/adapters/driving/http/client_capabilities.go - parseClientCapabilities ; internal/domain/transcoding/playback_decision.go - DefaultWebProfile ; internal/app/transcoding/decision.go - checkContainer
playback-info: internal/adapters/driving/http/transcode_handler.go - playbackInfoDTO ; docs/adr/0030-one-plan-one-decision.md
stream token: internal/adapters/driving/http/stream_token_handler.go ; internal/app/media/stream_token_store.go ; internal/adapters/driving/http/helpers.go - tokenRedactMiddlewareFn, jwtQueryRoutes
HLS dispatch, stale rendition: internal/adapters/driving/http/transcode_handler_vod.go - serveHTTP, refuseStaleFP
shed codes: internal/adapters/driving/http/transcode_vod_admission.go - writeShed ; internal/pkg/ratelimit/limiter.go - RefuseStreaming
session: internal/adapters/driving/grpcapi/playback_handler.go - StartStream, StopStream ; internal/app/playback/command_service.go - StopStream, EndStaleSessions, reportProgress, MinAutoResumeDurationMs ; internal/domain/playback/model.go - MinResumeRailPosition ; internal/adapters/driven/postgres/watch_progress_repo.go - GetResumeItems ; internal/app/playback/watch_progress_buffer.go
closed profile on the gateway: internal/adapters/driving/grpcapi/interceptors/profile_hours.go
quick connect: internal/adapters/driving/grpcapi/user_handler_quickconnect.go ; internal/adapters/driving/http/quickconnect_sse.go ; internal/adapters/driven/postgres/quick_connect_repo.go - GetByShortCode
home rails: internal/adapters/driving/grpcapi/feed_handler.go ; internal/adapters/driving/grpcapi/playback_handler.go - GetNextUp ; proto/evey/v1/playback.proto - GetSeriesPlayTarget
provider subtitles: internal/adapters/driving/http/subtitle_handler.go
offline: internal/adapters/driving/http/compat_download_handler.go ; internal/adapters/driving/http/reduced_download_handler.go ; internal/adapters/driving/http/download_token.go ; internal/pkg/reduceddl/reduceddl.go
session token in the URL: internal/adapters/driving/http/helpers.go - jwtQueryRoutes
music: internal/adapters/driving/http/music_handler.go ; avatar: internal/adapters/driving/http/avatar_handler.go
watch together: internal/adapters/driving/http/syncplay_handler.go - syncplayJoinByCodeHandler, extractWSToken ; internal/app/syncplay/hub.go - HandleCommand, ConnectMember
remote control: internal/adapters/driving/http/devices_handler.go ; internal/app/syncplay/device_registry.go ; internal/domain/syncplay/device.go ; frontend/packages/client/src/lib/deviceRegistrationCore.ts - PING_INTERVAL_MS
sso app flow: internal/adapters/driving/http/oidc_app_flow.go - oidcAppRedirect
play method vs track decisions: internal/app/transcoding/decision.go - applySiblingAudioUndecodable
410 on the packaged path: internal/adapters/driving/http/transcode_ondemand.go
spec conformance: internal/contractguard/streaming_spec_test.go
-->
