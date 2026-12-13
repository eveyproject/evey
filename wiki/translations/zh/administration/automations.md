---
source_sha: 737c0a1bc6704919d98acec035c7912dc77345ada3f3e314876b2b0d17072b9a
reviewed: true
---
# 自动化 { #automations }

当 Evey 中发生某件事时，自动化会向您的某个工具发送一个请求：已批准的媒体请求会发往负责获取电影或剧集的工具，扫描完成的消息会送到您家里的仪表盘。工具可以在互联网上，也可以在您的本地网络中。

**管理 → 自动化 → 新建自动化**：

- **触发时机**：启动它的事件。提供所有 webhook 事件，外加
  `media.request.approved`（某个请求得到了"已批准"的答复）。菜单以翻译后的名称显示每个事件，其技术名称写在下方。
- **仅限于**（可选）：某种媒体类型、某个媒体库、某个用户。不带该字段的事件永远不会匹配针对该字段设置的筛选条件。
- **操作**：由您编写的 **HTTP 请求**（方法、URL、请求头、带变量的请求体），或 **Evey Webhook**（webhook 的内容，签名方式与 [Webhook 与 API 密钥](../webhooks-api-keys.md) 中的 webhook 完全相同）。
- 保存前先 **检查地址**：Evey 会解析该地址并建立连接。

表单中的 **模拟** 会显示针对同一个虚构事件发出的请求原貌：方法、URL、请求头，以及填入变量后的请求体。不会发送任何内容，不会解析地址，密钥以 `hidden-key` 代替。在请求体下方，**插入示例** 会写入一段起始 JSON，点击某个变量会将其插入光标处。

**测试** 会发送一次虚构事件（假值：`tmdb_id` 0，标题 `Evey test`），只显示 HTTP 状态码，从不显示响应体。**历史记录** 列出每次发送及其状态码或失败原因：送达时为绿色，失败时为红色，可能已到达工具时标记为 **不确定**（参见 [只发送一次](#sending-once)）。

## 变量 { #variables }

变量写作 `{{name}}`，可用于请求体、路径和查询参数中，但绝不允许出现在主机名中。在 JSON 请求体中（默认的 `Content-Type`），写在值的位置上的变量就是整个值：文本会自带引号（`"title": {{title}}` 发送 `"title": "Dune"`），数字仍是数字，JSON 值按原样插入。在字符串内部（`"note": "{{title}} 的请求"`），同一个变量只是其文本，并经过转义，因此带引号的标题无法跳出它所在的字符串。填入变量后不再是有效 JSON 的请求体不会被发送。

| 变量 | 由谁填入 | 值 |
| --- | --- | --- |
| `tmdb_id` | 请求类事件 | 所请求作品的 TMDB id |
| `tvdb_id` | 请求类事件 | TVDB id，来自 TMDB 的外部 id |
| `imdb_id` | 请求类事件 | IMDb id，来自 TMDB 的外部 id |
| `musicbrainz_id` | 音乐请求类事件 | 所请求专辑的 MusicBrainz id（其 release group） |
| `title`、`year`、`media_type` | 请求类事件 | 与请求时一致（`movie`、`tv`、`music`） |
| `seasons` | 请求类事件 | TMDB 已知季号的 JSON 列表，电影为 `[]` |
| `requested_by` | 请求类事件 | 发起请求者的用户名 |
| `request_id` | 请求类事件 | Evey 中该请求的 id |
| `event`、`occurred_at` | 所有事件 | 事件名称，RFC 3339 时间 |
| `payload` | 所有事件 | 事件的 JSON（按原样插入） |

作为值写入的数字（`tmdb_id`、`tvdb_id`、`year`，例如 `"tmdbId": {{tmdb_id}}`）在值缺失时会使请求体无效：此时发送会以该原因失败，而不是带着空 id 到达工具。

## 密钥 { #the-key }

**发送密钥** 会把密钥放进某个请求头或 URL 参数中，并使用一个值模板（`{key}` 代表密钥，例如 `Bearer {key}`）。密钥加密存储，不会再次显示，从不写入审计日志，并会从错误消息中隐去。编辑时留空即可保留它；只要协议、主机、端口和地址保持不变，它就会被保留。

## 本地网络 { #local-network }

您网络中的地址（私有地址、运营商级 NAT、唯一本地地址）属于 **本地网络** 目标：

- 会显示 Evey 解析出的地址，并且必须确认；只会联系该地址的该端口。之后若该名称解析到别处，在重新检查并确认地址之前不会发送任何内容；
- 在服务器自身某个 Docker 网络中解析的单段名称（容器名）则会在每次发送时重新解析，并且每个应答都必须留在这些网络之内；只有当 Docker 对其地址的反向解析应答为该名称加上网络名（即 Docker 也赋予 Evey 自身地址的那个网络名）时，Evey 才会把它当作容器。其他任何名称都会像地址一样被固定，因为 Docker 的 DNS 会把它不认识的名称和反向解析转交给下一个解析器。仍有一种情况未解决：位于 Docker 上游的解析器若针对这些网络中的某个空闲地址，以所输入的名称和同一个网络名作答，就会被当作容器；
- 无论您输入什么，回环地址、链路本地地址、组播地址、元数据服务以及服务器自身的地址都会被拒绝，服务器自身网络的网络地址和广播地址也一样；
- 服务器所在网络的 Docker 网关（`172.17.0.1`、`172.18.0.1`...）是允许的：它就是运行 Evey 的主机，发布在主机上或运行在主机网络中的工具（`network_mode: host`，Home Assistant 常用）可通过它访问。它与任何地址一样需要确认并被固定；
- 通过 HTTPS 时，会显示并固定证书的密钥（自签名证书可用）；允许使用普通 HTTP，但会给出警告；
- 从不跟随重定向；响应的状态码按原样记录。

公网地址的访问方式与 webhook 相同：每次连接时解析，若结果是私有地址则拒绝。在演示实例上，自动化功能处于锁定状态。

## 只发送一次 { #sending-once }

每次发送都会获得一个投递 id，两种操作都会在 `X-Evey-Delivery` 请求头中发送它。它在每次尝试和手动重新发送时都保持不变，因此记录已见 id 的工具可以丢弃已经处理过的发送。

只有在不可能被处理两次时，发送才会自动重试（分别在 5 s、30 s、2 min 和 10 min 之后）：

- 没有任何内容到达工具：名称未能解析、连接在建立前被拒绝或超时、TLS 握手失败。请求的任何字节都未写出，因此无论方法是什么都会再次发送；
- 或者请求是幂等的：您编写的 `GET`、`PUT` 或 `DELETE`，在写出后连接中断、或工具应答 `5xx` 或 `429` 时也会重试。

`POST` 或 `PATCH` 以及 Evey Webhook，只要可能已到达工具，就永远不会自动再次发送。当请求写出后连接中断，或未能及时收到应答时，该发送为 **不确定**：工具可能已经创建了电影，只是丢失了应答。对 `POST` 的 `5xx` 应答属于失败，同样不会重试：工具可能在失败前已经执行了操作。两者都会留在历史记录中，并带有 **重新发送**，它会以相同的投递 id 再发送一次同样的请求；请先检查工具。它们会保留 7 天。

### 队列在重启后依然保留 { #the-queue-survives-a-restart }

待发送的内容在保存于数据库中的队列里等待，而不是在内存中。在写出请求之前，Evey 会记录已打开到工具的连接。启动时：

- 正在等待、或连接从未建立的发送会被发送一次；
- 服务器停止时请求可能已写出的发送为 **不确定**（对于 `POST`、`PATCH` 或 webhook），等待 **重新发送**；或者会被再次发送（对于 `GET`、`PUT` 或 `DELETE`）。

正常停止时，最多等待 15 秒让进行中的发送完成。队列最多容纳 10,000 个发送；超出的事件会被丢弃，丢弃情况会写入历史记录。事件发生一天后仍在等待的发送（服务器处于关闭状态）也会以同样方式被丢弃。

发送从进入队列的那一刻起才被保存。在事件和队列之间，它只存在于内存中：正常停止时，服务器仍会把手中的事件放入队列；在那一刻被强制终止或断电的服务器会丢失它们，服务器过于繁忙而无法接收的事件也会丢失。这些情况不会在历史记录中留下任何内容。

## 媒体请求的后续跟踪 { #follow-up-of-a-media-request }

当 `media.request.approved` 自动化发送请求时，请求页面会显示它发往了哪个自动化以及状态码。每次扫描时，TMDB id 与媒体库中新电影或新剧集相匹配、或其专辑在音乐媒体库中已完整（[专辑如何识别](users.md#requests)）的未完成请求会变为 **已可用**（事件 `media.request.available`）。

## 从插件页面发起的请求 { #requests-made-from-a-plugin-page }

获得 `media.request` 权限的插件可以在其管理页面上提供为您的系列补齐缺失电影的请求。Evey 会显示自己的确认窗口，您同意后，它会以您的名义创建这些请求，并且**已直接批准**：它们不会在 **管理 → 媒体请求** 中等待，也不会为它们发送任何通知，每个已启用且接受电影的 `media.request.approved` 自动化会立即收到它们，与您手动批准完全相同。对这些请求只发布 `media.request.answered`，不发布 `media.request.created`。如果没有这样的自动化，确认窗口会说明：请求已获批准，但在您创建一个自动化之前，没有任何东西会转发它们。

## 示例 { #examples }

以下请求体已对照这些工具当前的 API（v3）进行检查。请将质量配置和根文件夹替换为您自己的（`GET /api/v3/qualityprofile`、`GET /api/v3/rootfolder`）。

### Radarr：已批准的电影请求 { #radarr-approved-movie-requests }

- 触发时机：`media.request.approved`，仅限于：电影
- `POST http://192.168.1.20:7878/api/v3/movie`
- 发送密钥：放在请求头中，`X-Api-Key`，值 `{key}`，密钥：Radarr 的 API 密钥

```json
{
  "title": {{title}},
  "tmdbId": {{tmdb_id}},
  "year": {{year}},
  "qualityProfileId": 1,
  "rootFolderPath": "/movies",
  "monitored": true,
  "minimumAvailability": "released",
  "addOptions": { "searchForMovie": true, "monitor": "movieOnly" }
}
```

### Sonarr：已批准的剧集请求 { #sonarr-approved-series-requests }

- 触发时机：`media.request.approved`，仅限于：剧集
- `POST http://192.168.1.20:8989/api/v3/series`
- 发送密钥：放在请求头中，`X-Api-Key`，值 `{key}`，密钥：Sonarr 的 API 密钥

```json
{
  "title": {{title}},
  "tvdbId": {{tvdb_id}},
  "qualityProfileId": 1,
  "rootFolderPath": "/tv",
  "monitored": true,
  "seasonFolder": true,
  "seriesType": "standard",
  "addOptions": { "monitor": "all", "searchForMissingEpisodes": true }
}
```

Sonarr 通过 TVDB id 查找剧集，Evey 从 TMDB 读取该 id。

### Home Assistant：一个 webhook 自动化 { #home-assistant-a-webhook-automation }

在 Home Assistant 中，带有 **Webhook** 触发器的自动化（`webhook_id` 为 `evey_events`，仅限本地）会接收 Evey 发送的内容。

- 触发时机：`media.request.available`（或任意事件）
- `POST http://192.168.1.30:8123/api/webhook/evey_events`
- 操作：HTTP 请求，不带密钥（webhook id 本身就是机密：请设得长一些）

```json
{ "event": {{event}}, "title": {{title}}, "requested_by": {{requested_by}}, "at": {{occurred_at}} }
```

若要改用签名来验证来源，请选择 **Evey Webhook** 操作，并在接收端验证 `X-Evey-Signature-V2`，具体方法见 [Webhook 与 API 密钥](../webhooks-api-keys.md)。
