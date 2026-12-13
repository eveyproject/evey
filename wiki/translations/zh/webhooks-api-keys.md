---
source_sha: ae10be70d35a004c4138d919095cb5e1972cdd30f49df336fcb9ac0d65134658
reviewed: true
---
# Webhook 与 API 密钥 { #webhooks-and-api-keys }

无需编写插件，也有两种方式把 Evey 与其他工具连接起来：Webhook 把服务器的事件发送到您指定的网址，
API 密钥让脚本以您的身份调用服务器。两者都由管理员在管理面板里创建；
本页写给负责设置它们的人，也写给编写接收端或脚本的人。

## 把事件发送到一个网址 { #send-events-to-a-url }

**管理 → Webhooks → 创建 Webhook**：填写**名称**、**URL**、要发送的**事件**，以及一个可选的**密钥**，用于签名。
**测试**会发送一个 ping，并显示对方的回应。

<figure class="evey-shot" markdown="span">
  ![管理 → Webhooks 中的一个 Webhook](images/admin-webhooks.webp){ loading=lazy }
  <figcaption>一个在每次播放开始和结束时发送通知的 Webhook（界面为英文）。</figcaption>
</figure>

**事件。** Webhook 可以订阅**所有事件**，也可以只订阅您挑选的一部分。表单里列出了服务器发布的全部事件，其中包括：

| 领域 | 事件 |
| --- | --- |
| 媒体库 | `library.scan.started`、`library.scan.completed`、`library.prune.suspended`（某个根目录一次丢失了太多文件，删除操作被搁置，直到管理员确认）、`media.item.added`、`media.item.updated`、`media.item.removed`、`metadata.refreshed` |
| 播放 | `playback.started`、`playback.stopped`、`media.marked.watched`、`transcode.started`、`transcode.failed` |
| 账户 | `user.created`、`user.login.succeeded`、`user.login.failed`、`user.profile.created`、`user.apikey.created` |
| 请求 | `media.request.created`、`media.request.answered`、`media.request.available` |
| 服务器 | `backup.created`、`backup.failed`、`plugin.installed`、`plugin.error`、`server.config.changed`、`transcoding.derived_cache_full`（字幕存储的剩余空间低于预留余量） |

请求类事件带有请求的 `MediaType`（`movie`、`tv` 或 `music`），以及 `Provider` 和 `ProviderID`：选取该标题的来源（`tmdb`、`imdb` 或 `musicbrainz`）及其在该来源中的 id，音乐则为专辑的 MusicBrainz id。手动输入的请求两者都为空；之前保存的、引用与其类型不符的请求（例如专辑上带有电影 id）两者也为空。在 `media.request.available` 上，`MediaItemID` 是媒体库中的条目；专辑没有条目，因此为空。

调用 `EmitEvent` 的插件会发布 `plugin.event.<type>`，订阅了**所有事件**的 Webhook 也会收到它。

每个结束的会话都会触发 `playback.stopped`，并带有 `Reason`：播放器请求停止时为 `client`，服务器结束一个心跳已沉默的会话时为 `stale`（例如关闭的标签页、关掉的电视）。

**投递。** 每个事件都是一个 JSON 格式的 `POST` 请求，带有以下请求头：

- `X-Evey-Delivery`：一个标识符，同一次投递的多次重试都使用同一个值，这样您的接收端就能忽略重复的请求；
- `X-Evey-Signature`：`sha256=` 后面跟着请求体的 HMAC-SHA256，用 Webhook 的密钥计算。
  用同一个密钥验证它，就能确认请求来自您的服务器。没有设置密钥时，这个签名什么也证明不了。它只覆盖请求体，所以挡不住被截获的请求被重新发送：请优先使用下面两个请求头；
- `X-Evey-Timestamp`：本次尝试的时间，以 Unix 秒表示。每次重试都会带上新的值；
- `X-Evey-Signature-V2`：`sha256=` 后面跟着 HMAC-SHA256，用 Webhook 的密钥对文本 `<timestamp>.<delivery id>.<body>` 计算
  （即 `X-Evey-Timestamp` 的值、一个点、`X-Evey-Delivery` 的值、一个点，再加上原始请求体）。

验证一次投递时，用原始请求体重新计算 V2 签名并以恒定时间比较，然后在时间戳与您的时钟相差超过 5 分钟（无论偏早还是偏晚）时拒绝该请求。
如果接收端还记住了这段时间内见过的投递标识符，被截获的请求就无法被重放。

每次尝试最多等待 30 秒的回应。投递失败后，会在 1 秒、5 秒和 30 秒后重试。每次尝试都会被记录；
这份历史要通过 API 读取（[插件 API](api/plugins/README.md) 里的 `ListWebhookDeliveries`），在面板里看不到。

!!! warning "只允许公网地址"
    Webhook 的 URL 必须是 `http` 或 `https`，并且指向一个公网地址。
    `localhost`、私有地址和链路本地地址（`192.168.x.x`、`10.x.x.x`、`172.16.x.x`……），
    以及解析到这类地址的域名，都会被拒绝：保存 Webhook 时检查一次，服务器发起连接时再检查一次。
    这样可以防止服务器被用来访问您的内部网络；如果接收端在您的本地网络里，它需要一个公网地址或一个中继。

## 从脚本调用服务器 { #call-the-server-from-a-script }

API 密钥让脚本不用密码就能调用服务器 API。密钥由管理员在**管理 → API 密钥 → 新建 API 密钥**里创建，归这位管理员所有。

- **密钥只显示一次**，就在创建的时候。请在此时保存；之后无法再显示，只能用**撤销**作废。
- **它以所有者的身份行事**，在自己的权限范围内拥有管理员权限。
- **权限范围**限制密钥能做的事：

| 权限范围 | 允许 |
| --- | --- |
| `media:read` | 读取媒体元数据 |
| `media:write` | 修改媒体，启动扫描 |
| `playback:read` | 读取播放状态和历史 |
| `playback:write` | 控制播放和进度 |
| `users:read` | 读取用户 |
| `users:write` | 修改用户 |
| `admin:read` | 读取管理活动和统计数据 |
| `admin:write` | 修改管理设置 |
| `qoe:read` | 逐个会话读取播放质量（`/api/v1/admin/qoe/sessions`），供监控工具使用；不能访问管理的其他任何内容 |

`qoe:read` 密钥能看到带名字的观看历史：谁在什么时候、在哪台设备上看了什么，时间范围和播放会话的保留时间一样长。创建密钥的界面在勾选这个权限范围时会提示这一点；请只把它交给你信任的工具。

不带任何权限范围创建的密钥（**全部（旧版）**）可以完整访问所有非管理类方法，和它的所有者一样；
但管理类方法总是要求对应的权限范围，所以旧版密钥无法调用这些方法。请只勾选脚本需要的权限范围。

密钥放在 `Authorization` 请求头里，带不带 `Bearer` 都可以：

```bash
curl -H "Authorization: Bearer evey_..." https://media.example.com/api/v1/...
```

密钥一旦被撤销，或者它的所有者被停用，就会立即失效。端点本身列在[服务器 API](api/README.md) 里，那里也介绍了其他身份验证方式。

<!-- sources
form labels: i18n admin.webhooks.form.* (name, url, secret, events, allEvents), admin.webhooks.createWebhook, common.test, admin.webhooks.testPingSent
event list: frontend/packages/client/src/lib/webhookEvents.ts - WEBHOOK_EVENT_TYPES ; EventName() in internal/domain ; plugin events: internal/adapters/driving/pluginhost/host_server.go - pluginEmittedEvent.EventName
delivery, headers, timeout, retries, signature: internal/app/webhook/service.go - handleAny, attemptDeliver, sign, defaultRetryDelays, deliveryTimeout ; internal/domain/webhook/model.go - MatchesEvent ; history: proto/evey/v1/webhook.proto - ListWebhookDeliveries
public addresses only: internal/pkg/urlvalidator/validator.go - ValidateWebhookURL, isPrivateIP ; internal/pkg/ssrf/dialer.go
api keys: internal/adapters/driving/grpcapi/interceptors/auth.go - authenticateAPIKey (Bearer optional, evey_ prefix), authorize (admin methods always enforce the scope) ; internal/pkg/auth/rbac.go (scopes) ; rbac.go - CreateAPIKey RoleAdmin ; i18n auth.apiKeys.* (newKeyTitle, scopesAll, saveWarning, revoke)
-->
