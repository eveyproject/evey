---
source_sha: 22e91622186c8b53d74dd246c9af8771e898caa1896aa44dfd29517748bae909
reviewed: true
---
# 插件 API 参考 { #plugin-api-reference }

编写插件时要遵守的约定：`plugin.yaml` 的各个字段、后端和服务器之间互相调用的两个 gRPC 服务，
以及界面模块在自己的框架里拿到的 `window.evey` 桥接接口。一步步使用它们的教程见[编写插件](dev-setup.md)；
每个权限允许做什么、安装程序会拒绝什么，见[权限与插槽](security-model.md)。

## 清单 { #manifest }

每个 ZIP 包的根目录里都有一个 `plugin.yaml`（或 `plugin.yml`），最大 1 MB。

```yaml title="plugin.yaml"
name: my-plugin              # 必填；唯一，kebab-case 格式
version: 1.2.3               # 必填；semver，X.Y.Z 或 X.Y.Z-label
kind: plugin                 # 必填；"plugin" 或 "theme"
language: nodejs             # 插件必填；决定复制哪些存根
entrypoint: node index.js    # 插件必填；服务器执行的命令行

display_name: My Plugin      # 可选；一个字符串，或一个映射 {en: ..., fr: ...}
description: "..."           # 可选
author: "..."                # 可选
min_evey_version: "1.0.0"    # 可选；最先读取：较旧的服务器会因版本拒绝该插件

permissions:                 # 后端和界面可以调用什么
  - network
  - media.read
external_fetch:              # 有 "network" 时必填；只写单纯的主机名
  - api.themoviedb.org
capabilities:                # 插件声称自己承担的角色
  - metadata.provider

web_root: public/            # 声明了 frontend 时必填；作为静态资源提供
frontend:
  - slot: home.section       # 允许的插槽之一
    src: public/front.js     # 必须位于 web_root 之下

config_schema:               # 插件卡片上“配置”面板里的字段
  api_key:
    type: password           # 永远不会发回给任何客户端
    label: API key           # 不会显示：面板用键名作为字段标签
    required: true
  city:
    type: string
    default: Paris
    description: Resolved through geocoding
```

| 字段 | 规则 |
|---|---|
| `name`、`version`、`kind` | 必填。`version` 必须符合 `X.Y.Z` 或 `X.Y.Z-label`；更新包的版本必须高于已安装的版本。 |
| `min_evey_version` | 可选。在清单其余部分之前读取：在较旧的服务器上，安装、更新、更新检查以及已安装插件的启动都会被拒绝，提示「needs Evey X or later」，不论清单其余部分写了什么。0.1.17 及更早的服务器会先检查权限，转而回答「unknown permission」。 |
| `display_name` | 给人看的名称；`name` 仍是更新时用来对应插件的标识。只写一个字符串时算作英文，适用于所有语言；映射以语言代码为键（`en`、`fr`、`pt-BR`）。每个值 1 到 40 个字符，前后不能有空格，也不能含控制字符。目前由主题选择器显示。 |
| `language` | `kind: plugin` 必填，可以是任意值。它决定把哪些存根复制到入口旁边（即 `sdk/<language>/` 里的）。对于通过 shebang 启动的脚本（`entrypoint: main.py`），`python`、`nodejs`、`php`、`ruby`、`lua`、`bash` 和 `sh` 还要求镜像里有对应的解释器。它本身不启动任何东西。 |
| `entrypoint` | `kind: plugin` 必填。第一个词是插件包里的文件（二进制文件，声明了 `native-binary` 时；或脚本），或者是镜像里能在其 `PATH` 中找到的命令（`node`、`python3`、`java`、`dotnet`），其余是它的参数；命令找不到会让安装被拒绝。进程在插件的目录里运行。 |
| `permissions` | 每个值都必须在[权限目录](security-model.md#permissions-catalog)里。`network` 要求 `external_fetch` 不为空。`network.lan` 不指定任何主机：目标由管理员在安装之后授予（[局域网目标规则](security-model.md#lan-destination-rules)）。`network.lan` 还要求非空的 `lan_routes`。 |
| `lan_routes` | 插件对其局域网目标发起的调用，每条写成 `"METHOD /path"`：`GET`、`HEAD` 或 `POST`，加上一个路径前缀，不带查询、不含 `.` 或 `..` 段、不含空段，也不含百分号编码的 `/`、`\` 或 `.`（最多 64 条）。`FetchLan` 拒绝其他任何调用。一条路由覆盖它的路径及其下的一切，逐段比较（`POST /api/v3/movie` 覆盖 `/api/v3/movie/import`，从不覆盖 `/api/v3/movies`）；`GET` 路由也覆盖 `HEAD`。有 `network.lan` 时必填，没有时会被拒绝。管理员在授予目标时会看到这份列表，更新新增的路由会像新权限一样等待管理员确认。路由从目标的基础路径之后开始，管理员可以把基础路径写在端口之后（`/radarr`）：无论前缀是什么，插件都声明 `/api/v3/movie`。 |
| `external_fetch` | 主机名。协议前缀和末尾的路径在解析时会被丢弃；主机必须完全匹配，`*.example.com` 这样的通配符在安装时会被拒绝；不带端口的条目只允许 80 和 443 端口，`host:port` 只允许该端口；IP 地址会导致安装被拒绝（[规则](security-model.md#external-fetch-rules)）。 |
| `capabilities` | `metadata.provider`、`request.fulfiller`、`media.read`、`media.write`、`webhook.receiver` 或 `notification.sender`；其他值都会被拒绝。主题不能声明任何能力。 |
| `web_root` | `frontend` 不为空时必填；必须是相对路径，不能含 `..`，不能含反斜杠。写 `.` 会把整个插件目录都提供出去，只会记录一条警告。 |
| `frontend[]` | `slot` 必须在[插槽列表](#slots)里；`src` 必须位于 `web_root` 之下。 |
| `sdui[]` | 只有 `slot`：插件用[原生界面](native-ui.md)而不是框架来填充的插槽。只能是 `home.section`, `home.hero`, `library.sidebar`, `media.detail.sidebar`, `sidebar.bottom` 之一；每个插槽只列一次。插槽也可以同时列在 `frontend` 下：[两者只画其中一个](native-ui.md#both-in-one-slot)。需要 `entrypoint`：主题不能声明。 |
| `preferred_ui` | `native` 或 `webview`：同时列在 `frontend` 和 `sdui` 下的插槽画哪一种。省略时为 `native`。管理员可以逐个插件另行决定。 |
| `config_schema` | 字段名到 `{type, label, description, required, default, min, max, options}` 的映射；`label` 不会显示，面板用键名作为字段标签。类型：`string`、`text`、`password`、`boolean`、`integer`、`number`、`select`（配合 `options: [{value, label}]`）。 |

主题（`kind: theme`）不能声明 `language`、`entrypoint`、`permissions` 或 `capabilities`；它的格式见[主题](../themes.md)。

**机密字段。** `type: password` 的字段，或者带有 `secret: true` 的字段，会照常保存并交给后端，
但从任何读取路由返回时都是遮盖过的，管理面板里的**配置**面板也一样。保存面板时，如果遮盖值没有改动，
就保留已保存的值，所以修改别的字段永远不会把机密清空。服务器会加密存储它，只在交给后端时解密。
插件新版本标记为机密的字段，由更新本身加密；服务器没有主密钥时，该更新会被拒绝。

## 后端：两个服务 { #backend-the-two-services }

后端进程和服务器通过两个 Unix 套接字用 gRPC 通信，套接字的路径通过环境变量传入：

```
EVEY_PLUGIN_ID=<plugin id>
EVEY_PLUGIN_SOCK=<path>   # 您的进程在这里监听，提供 PluginService
EVEY_HOST_SOCK=<path>     # 您的进程连接这里，调用 HostService
```

服务器根据内核报告的 PID（`SO_PEERCRED`）在套接字上验证进程的身份；不会交给进程任何令牌。
每个插件每分钟最多调用 600 次。约定以 `proto/plugin/v1/plugin_api.proto` 为准；插件启动时，
自带语言的存根会被复制到入口旁边（[准备工作](dev-setup.md#1-prerequisites)）。

### 类型与已弃用字段 { #types-and-deprecated-fields }

插件 API 的新字段只使用每种语言都以同样方式读取的类型：`string`、`int32`、`double`、`bool`、消息、`repeated` 和 `map<string, string>`。它们不使用 `google.protobuf.Struct`、`Value`、`Any` 或 `Timestamp`，也不使用 64 位整数。ID 是字符串，日期是 UTC 的 RFC 3339 字符串，自由载荷是一个 JSON 对象，放在名称以 `_json` 结尾的字符串字段中。

早于这条规则的六个字段已弃用（proto 中为 `[deprecated = true]`）。它们仍然有效，每个都有应优先使用的替代项：

| 已弃用字段 | 替代项 |
|---|---|
| `EventNotification.payload`（Struct） | `payload_json`，一个 JSON 对象（为空时为 `{}`） |
| `EventNotification.timestamp`（Timestamp） | `occurred_at`，RFC 3339 |
| `EventResponse.result`（Struct） | 该事件的类型化回答（`metadata`、`history_users`、`history_export`），否则为 `result_json` |
| `EmitEventRequest.payload`（Struct） | `payload_json` |
| `MediaItem.extra_fields`（Struct） | `extra_fields_json` |
| `MediaStream.bitrate`（int64） | `bitrate_bps`（int32，每秒比特数） |

`WatchRecord` 的三个字段就地改变了类型，不保留旧形式：`last_played_at` 是 RFC 3339 字符串（未知时为空），`position_ms` 和 `duration_ms` 是 `int32`。

**服务器读取什么。** 对于一个回答，先读与所询问事件对应的类型化字段，然后是 `result_json`，最后是已弃用的 `result`。
`result_json` 和 `payload_json` 必须是一个 JSON 对象（两侧有空白没关系；空字符串视为不存在）。其他任何内容都会被拒绝，绝不猜测：`result_json` 不是对象的回答会使该请求失败，错误中写明插件和字段；`payload_json` 不是对象的 `EmitEvent` 会返回 `INVALID_ARGUMENT`。两者的上限都是 1 MiB。

**服务器发送什么。** 始终发送两种形式，对每个插件都一样：事件的 Struct `payload` 和 `timestamp` 与 `payload_json` 和 `occurred_at` 并存，`MediaItem.extra_fields` 与 `extra_fields_json` 并存，`MediaStream.bitrate` 与 `bitrate_bps` 并存。插件可以逐个字段迁移，也没有插件需要声明或协商任何东西。

**弃用通知。** 当插件发送已弃用的字段（`EventResponse.result` 或 `EmitEventRequest.payload`）时，服务器会记录一条警告，写明插件、字段及其替代项，每个字段、每次插件启动一次；该插件运行期间，它在 **Admin > Plugins** 中的卡片会显示 **已弃用的 API** 徽章。徽章反映运行中的插件实际发送了什么，绝不依据声明的版本：收到两种形式但只发送当前字段的插件没有徽章。没有设置 kind 的 Struct 值（一个空的 `Value`，某些库用它表示 null）会作为警告记录，并带上插件和字段路径。

### PluginService：服务器调用什么 { #pluginservice-what-the-server-calls }

| 方法 | 何时调用 |
|---|---|
| `Initialize(plugin_id, config, host_version)` | 进程绑定好自己的套接字之后，调用一次。`config` 带着管理员设置的 `config_schema` 的值。回答 `success: false` 并附上 `error`，就表示拒绝启动。 |
| `HealthCheck()` | 定期调用，用来区分正常运行的进程和无响应的进程。只要还能提供服务，就回答 `healthy: true`。 |
| `Shutdown(reason)` | 插件被禁用、更新、卸载，或服务器停止时。回答之后请尽快退出。 |
| `OnEvent(event_type, payload_json, occurred_at, source)` | `metadata.request`，发给具有 `metadata.provider` 能力的插件（见下文[元数据请求](#metadata-requests)）；`history.users` 和 `history.export`，在管理员准备或运行导入时，发给具有 `history.import` 权限的插件（见下文[观看历史导入](#watch-history-import)）。`request.fulfill` 会发给管理员指定的、具有 `request.fulfiller` 能力的插件，每个已批准的媒体请求一次（见下文[媒体请求](#media-requests)）。对其他任何事件都回答 `handled: false`。 |
| `GetCapabilities()` | 在契约中定义；服务器目前不调用它。 |

### HostService：插件能调用什么 { #hostservice-what-the-plugin-can-call }

如果清单没有声明某个调用需要的权限，调用会被拒绝，返回 `PermissionDenied`。标为*未提供*的方法会返回 `Unimplemented`；
它们属于为以后版本准备的约定，列在这里是为了不让存根误导您。

| 方法 | 权限 | 说明 |
|---|---|---|
| `Log(level, message, fields)` | 无 | 写入插件的日志，显示在插件卡片的**日志**下。 |
| `GetConfig(key)` / `SetConfig(key, value)` | 无 | 插件的配置：**配置**面板里的值，加上插件自己写入的键。最多 256 个键，键最长 256 字节，值最大 16 KiB。 |
| `GetData`、`SetData`、`DeleteData`、`ListDataKeys` | 无 | 下面介绍的[数据存储](#data-store)。 |
| `EmitEvent(event_type, payload_json)` | 无 | 以 `plugin.event.<event_type>` 的名字发布到服务器的事件总线上，Webhook 可以订阅它。`payload_json` 是一个 JSON 对象；其他内容会返回 `INVALID_ARGUMENT`。 |
| `GetMediaItem(id)`、`ListMediaItems(library_id, type, parent_id, limit, offset)` | `api.library` 或 `media.read` | 完整的媒体记录，包括 `file_path`、`provider_ids` 和 `genres`。 |
| `Fetch(url, method, headers)` | `network` | 访问沙箱外部的唯一途径：`http` 或 `https`，`GET` 或 `HEAD`，目标是 `external_fetch` 里的主机；私有地址在解析后和重定向时都会被拒绝。响应体最大 8 MiB（`truncated` 会注明是否被截断），整个请求最长 20 秒。服务器不会附加自己的任何凭据。 |
| `FetchLan(path, method, headers, source_id)` | `network.lan` | 管理员授予此插件的、管理员网络中的一台服务器，即一个*来源*。一个插件可以有多个；`source_id` 指明其中一个，如 `history.users` 和 `history.export` 的载荷所给出的那样。空的 `source_id` 仅当插件恰好有一个来源时可用；没有来源或有多个来源时，调用返回 `FAILED_PRECONDITION`（"several sources: say which one"），未知的 `source_id` 同样如此。插件提供一个带查询串的路径（`/Users?limit=50`）；服务器根据该来源的授权构建 URL 并添加它的 API 密钥，插件永远看不到这个密钥。`GET`、`HEAD` 或 `POST`（带 `body`，最多 1 MiB，其 `Content-Type` 放在 `headers` 里），且只能用于清单在 `lan_routes` 中声明的路由：其他任何调用都会返回 `PERMISSION_DENIED`，并且永远不会离开服务器。3xx 原样返回，从不跟随。限制与 `Fetch` 相同（[局域网目标规则](security-model.md#lan-destination-rules)）。 |
| `UpdateRequestStatus(request_id, status, progress, message)` | 无，需要 `request.fulfiller` 能力 | 报告服务器交给此插件的请求在其工具中的进展（见下文[媒体请求](#media-requests)）。不属于此插件或已结束的请求，或已不再被指定的插件，都会被拒绝并写入审计日志。 |
| `ImportWatchHistory(records, playlists, source_id)` | `history.import` | 把从另一台媒体服务器读取的最多 500 条观看记录和 50 个播放列表交给服务器，仅限管理员为此插件、并为 `source_id` 所指的来源启动的导入正在进行时（见下文[观看历史导入](#watch-history-import)）。 |
| `GetMediaStreams(id)` | `api.library` 或 `media.read` | 媒体的视频、音频和字幕流，按探测结果返回（不含附件），`MediaStream` 的每个字段都已填写，`bitrate_bps` 和已弃用的 `bitrate` 都已设置。访问规则与 `GetMediaItem` 相同；未知 id 返回 `NOT_FOUND`。 |
| `SearchMedia`、`GetChapters`、`GetSubtitles` | `api.library` 或 `media.read` | *未提供。* |
| `UpdateMetadata(media_item_id, fields, provider_ids)` | `api.metadata` 或 `media.write`，以及 `metadata.provider` 能力 | 主动为一部电影或剧集提供您的文本，与[元数据回答](#metadata-requests)相同。`fields` 包含 `locale`（必填）以及 `title`、`overview`、`tagline` 中的任意几项；该文本替换您为这种语言提供过的内容，只含 `locale` 的 `fields` 会将其删除。`provider_ids` 会被拒绝：作品由 TMDB 识别。一个插件能存储的内容有上限：每个作品 16 种语言，总共 200 000 条文本和 128 MiB。超出后调用返回 `RESOURCE_EXHAUSTED`；替换或删除您已经提供的文本仍然可以。 |
| `GetUserPreferences` | `api.user` | *未提供。* |
| `SendNotification` | `notification.sender` | *未提供。* |

### 元数据请求 { #metadata-requests }

每当服务器从 TMDB 识别或刷新一部电影或剧集时，它会向每个已启用的 `metadata.provider` 插件逐个发送 `event_type` 为 `metadata.request` 的 `OnEvent`，每个插件最多等待 15 秒。`payload_json` 包含：

| 字段 | 内容 |
|---|---|
| `media_item_id` | 作品的 ID，供之后调用 `UpdateMetadata` 使用。 |
| `type` | `movie` 或 `series`。 |
| `title`、`original_title` | 服务器语言下的 TMDB 标题，以及原始标题。 |
| `year` | 未知时不出现。 |
| `provider_ids` | `tmdb`、`imdb` 以及该作品已知的其他 ID。 |
| `language` | TMDB 文本的语言，例如 `fr`。 |
| `locales` | 服务器显示的所有语言。 |

回答 `handled: true`，并附上 `metadata`：一个 `MetadataResult`，其 `texts` 中每种语言一个 `MetadataText`：

```js
{ handled: true, metadata: { texts: [
  { locale: "fr", title: "...", overview: "...", tagline: "..." },
  { locale: "de", overview: "..." },
] } }
```

没有 `locale` 的文本使用请求中的 `language`。您不覆盖的字段请留空。没有类型化字段的插件仍可以在 `result_json` 中以 JSON 对象给出同样的回答：`{"locale": "fr", "title": "...", "overview": "...", "tagline": "...", "translations": {"de": {"overview": "..."}}}`。语言标签会被截为语言部分（`fr-FR` 视为 `fr`），超过 8 KiB 的字段会被忽略。一个回答会替换您之前为该作品提供的全部内容；`handled: false` 或不含文本的回答表示您不认识该作品，并会清除您为该作品提供的内容。出错或超时则保留您之前提供的内容。

管理员选择您的文本替换 `title`、`overview` 和 `tagline` 中的哪些字段，并可以一次性就整个媒体库向您查询（[元数据插件](../plugins.md#metadata-plugins)）。季和单集不会发送。

### 媒体请求 { #media-requests }

管理员指定一个具有 `request.fulfiller` 能力的插件（**管理 → 媒体请求**，**插件**标签页）。
每当一条电影、电视剧或音乐请求被批准，服务器就向该插件发送一个 `event_type` 为 `request.fulfill` 的 `OnEvent`，最多等待 30 秒。
插件只会因已批准的请求被调用，并且只在它仍是被指定的插件时：这两点都会在调用前一刻再次检查。
它永远不会收到待处理、已拒绝或已推迟的请求，也不会收到其他用户的请求或管理员的备注。
`payload_json` 只包含以下字段：

| 字段 | 内容 |
|---|---|
| `request_id` | 这次移交的标识，`<request id>.<n>`，供 `UpdateRequestStatus` 使用。管理员重新发送请求时，新的移交取下一个 `n`，针对之前那次移交的报告会被拒绝。 |
| `media_type` | `movie`、`series` 或 `music`。 |
| `provider_ids` | `tmdb`、`tvdb` 和 `imdb` 中已知的 id；音乐则为 `musicbrainz`，即专辑的 MusicBrainz id（其 release group）。 |
| `title` | 请求者选择的标题。 |
| `year` | 未知时不出现。 |
| `seasons` | 电视剧已知的季号（`[1, 2, 3]`）；否则不出现。 |
| `requested_by` | 指向请求者的不透明引用，`usr-` 加 32 个十六进制字符：同一用户发给此插件的每个请求都相同，每个插件都不同，因此两个插件无法比对各自的引用。用户名和用户 id 都不会离开服务器。 |

以 `handled: true` 加上 `request_fulfill`（一个 `RequestFulfillResult`）作答：

```js
{ handled: true, request_fulfill: { accepted: true, external_ref: "603", message: "Added to Radarr" } }
```

`accepted: false` 是一次拒绝，管理员会连同它的 `message` 一起看到；`external_ref`（最多 200 个字符）是请求在您的工具中的 id，会显示给管理员。
两段文字都以纯文本保存在一行里，`message` 截断到 500 个字符。
没有类型化字段的插件可以在 `result_json` 中返回同样的对象。
`handled: false` 视为拒绝。

对于调用可能已到达插件的请求，服务器绝不会自行再次调用：超时、调用发出后的错误，或等待期间服务器停止，都会让请求处于*不确定*状态，由管理员决定（重新发送，或记下它已到达工具）。
只有从未离开服务器的调用（插件当时没有运行）才会重试，持续一天。
请尽快作答，把耗时的工作放到之后。

之后用 `UpdateRequestStatus` 报告进展：`status` 取 `queued`、`searching`、`downloading`、`imported` 或 `failed`，`progress` 是 0 到 100 的百分比（未知时为 0），`message` 是纯文本，截断到 500 个字符。
只有在以下条件全部成立时服务器才会接受，否则拒绝，并把拒绝及其原因写入审计日志：

| 情况 | 代码 | 审计日志中的原因 |
|---|---|---|
| 该 `request_id` 从未交给此插件、属于其他插件，或请求已被删除 | `PERMISSION_DENIED` | `not_entrusted` |
| 该插件已不再是被指定的插件 | `PERMISSION_DENIED` | `not_designated` |
| 该 `request_id` 指向管理员通过重新发送请求而取代的一次移交 | `FAILED_PRECONDITION` | `superseded` |
| 请求已结束：您已报告过 `imported` 或 `failed`，它已不再处于批准状态（被拒绝、被推迟、已到达），或其移交已被取消 | `FAILED_PRECONDITION` | `closed` |

`imported` 和 `failed` 是最终状态：之后不再接受任何报告。
管理员可以重新发送您报告为失败的请求：这时您会收到一个新的 `request.fulfill`，带有新的 `request_id`。
审计日志会立即写下某个插件的第一次拒绝，并把随后一分钟内的拒绝计入同一条记录：循环尝试 id 的插件会被发现，而不会刷爆日志。
请求始终由服务器掌控：用户看到的状态、他们收到的通知，以及*已可用*，后者只在资料库扫描发现该标题时才会设置。
`imported` 表示您的工具已把文件放好；请求会在下一次扫描时变为已可用。

对工具本身的调用通过 [`FetchLan`](#hostservice-what-the-plugin-can-call) 发往管理员授予的目标，并且仅限清单中的 `lan_routes`。
请从工具 API 的根路径开始声明路由，永远不要带前缀：当工具在其主机的某个路径下响应时（URL Base 为 `/radarr` 的 Radarr，或在 `/radarr` 下提供 Radarr API 的主机），管理员会把该路径写在端口之后（`http://192.168.1.20:8264/radarr`），服务器把它放在您给出的每个路径前面，并只用它之后的部分比较路由：`POST /api/v3/movie` 到达 `/radarr/api/v3/movie`，同一个插件有没有前缀都能工作。
您永远看不到这个前缀：重定向返回时不带它。
以 Radarr 和 Sonarr 为例：

```yaml
capabilities: [request.fulfiller]
permissions: [network.lan]
lan_routes:
  - POST /api/v3/movie
  - POST /api/v3/series
  - GET /api/v3/qualityprofile
  - GET /api/v3/rootfolder
```

大小限制，全部由服务器强制执行：

| 项目 | 限制 |
|---|---|
| 通过 `FetchLan` 发送的 `POST` 请求体 | 1 MiB；超过时调用返回 `INVALID_ARGUMENT`，什么都不会发出 |
| `FetchLan` 返回的响应体 | 8 MiB，其余被截断（`truncated`） |
| `UpdateRequestStatus` 和 `request_fulfill` 的 `message` | 500 个字符，截断，单行，去掉控制字符 |
| `request_fulfill` 的 `external_ref` | 200 个字符，同样截断 |
| `lan_routes` | 64 条，每条路径最多 256 个字符 |

在演示实例上，指定插件、调用和报告都被锁定。

### 观看历史导入 { #watch-history-import }

具有 `history.import` 权限的插件读取另一台媒体服务器上各个用户看过的内容，并交给 Evey，由 Evey 自己找到对应的媒体和档案。
实际上，插件通过 [`FetchLan`](security-model.md#lan-destination-rules) 读取那台服务器，所以它也要声明 `network.lan`。
插件可以有多个来源（获得授权的服务器，各有自己的地址、密钥、标签和服务器类型），导入的一切都按来源进行：对应关系、模拟、应用和报告。
管理员逐个来源主导导入：管理员把它的每个用户对应到一个 Evey 用户和档案，模拟导入，查看它会改变什么，然后应用
（[导入观看历史](../plugins.md#import-watch-history-from-jellyfin-or-plex)）。
插件只参与模拟；应用时写入的就是模拟所显示的内容，不会再询问插件。插件会收到两种 `OnEvent`。两者的载荷都带有 `source_id`，即要读取的来源，需传给每一次 `FetchLan` 和 `ImportWatchHistory` 调用；
还带有 `server_kind`，即管理员所说的服务器类型（`jellyfin`、`plex`），管理员交由插件自行判断时为空：

| 事件 | `payload_json` | 回答（`handled: true`） |
|---|---|---|
| `history.users` | `{"source_id": "...", "server_kind": "..."}` | `history_users`：`users`，一个 `HistoryUser`（见下文）列表，即源服务器的用户，须在 60 秒内回答。失败时填写 `error`，附上一句给管理员看的说明。 |
| `history.export` | `{"source_id": "...", "server_kind": "...", "source_user_id": "...", "source_user_name": "..."}` | 每个已对应的源用户发送一次，一个接一个；服务器为每个回答最多等待 30 分钟。从源服务器逐页读取该用户的历史，并为每一批调用 `ImportWatchHistory`；然后回答 `history_export`，其中 `sent` 为交出的记录数，导出提前中止时再填写 `error`。 |

`HistoryUser` 携带管理员对应该用户所需的信息：

| 字段 | 内容 |
|---|---|
| `id`、`name` | 该用户在源服务器上的 id 和名称。 |
| `avatar_base64` | 用户头像，base64 编码，尺寸要小（向服务器请求约 96 px）。只有解码后不超过 32 KiB 且字节内容为 PNG、JPEG、GIF 或 WebP 图片时，服务器才会保留；其他内容一律丢弃，该用户显示为无头像。用户没有头像时为空。 |
| `audio_language`、`subtitle_language` | 用户的语言设置，按源服务器存储的形式（`fre`、`en`、`pt-BR`）；未设置时为空。服务器将其转换为 Evey 存储的两字母 ISO 639-1 代码（`fre` 和 `fra` 转为 `fr`，`pt-BR` 转为 `pt`），并丢弃不代表任何语言的值（`und`、Plex 的 `C.`）。 |
| `subtitle_mode` | 源服务器对其字幕模式的叫法（`Always`、`OnlyForced` 或 Plex 的数字），原样显示给管理员，最多 32 个字符。 |
| `has_parental_limit`、`parental_max_age` | 用户在源服务器上的年龄限制：`parental_max_age` 是该用户可以观看的最高年龄分级（`0` 表示只能看全年龄内容），仅在设置了 `has_parental_limit` 时读取。服务器保留 0 到 99 之间的年龄。 |
| `blocked_tags` | 源服务器上为该用户屏蔽的标签，最多 100 个，每个去掉首尾空白并只保留一次。 |
| `all_libraries`、`libraries` | 用户能看到所有媒体库（`all_libraries`），或只能看到 `libraries`，其中每个都是一个 `SourceLibrary`，带有它的 `name` 以及源服务器所见的其文件夹根路径 `paths`。服务器把每个媒体库对应到同名的 Evey 媒体库（不区分大小写），否则对应到文件夹以相同文件夹名结尾的那个；无法对应的会如实标出。两者都不发送表示什么都没说：此时服务器不提供任何媒体库访问权限的更改，绝不会理解为"没有媒体库"。 |

服务器还会在每次模拟开始时读取一次 `history.users`，用于预览中显示的语言、头像、家长限制和媒体库；此时失败只会让这些内容不显示。

`ImportWatchHistory` 只在模拟开始到结束之间被接受，也就是服务器等待 `history.export` 回答的这段时间，并且只接受该次模拟的 `source_id`。
同一个插件同一时间只运行一次模拟，无论它的来源是哪一个；同一插件两个来源的预览可以并排等待管理员处理。
它不写入任何内容：这些记录构成模拟的预览。
在这段时间之外，或针对另一个来源，它返回 `FAILED_PRECONDITION`；超过 500 条记录、超过 50 个播放列表或某个播放列表超过 2000 项的批次返回 `INVALID_ARGUMENT`。它的响应会统计这一批的记录：

| 字段 | 记录 |
|---|---|
| `imported` | 已匹配到媒体：列入预览，管理员应用后才写入。 |
| `unmatched` | 其媒体不在媒体库中；会列在管理员的报告里。 |
| `skipped_user` | 属于管理员没有对应的源用户；不写入任何内容。 |
| `ignored` | 没有值得保留的内容：未播放、播放不足一分钟，且既不是收藏也没有评分。 |

源服务器的某一页失败，并不意味着媒体库已经读完：请停下来，用 `error` 回答，而不要当作全部都已发送那样回答。

#### WatchRecord { #watchrecord }

一条记录就是一个源用户对一部电影或一集所做的事。

| 字段 | 内容 |
|---|---|
| `source_user_id` | 该用户在源服务器上的 ID，与 `history.users` 列出的一致。 |
| `kind` | `movie` 或 `episode`。 |
| `ids` | 该条目**自己的** ID，键为 `tmdb`、`imdb`、`tvdb`：电影的，或单集的。单集绝不要在这里放剧集的 ID。 |
| `show_ids` | 仅限单集：**剧集的** ID，键相同。 |
| `title`、`original_title` | 电影的标题；单集则是**剧集的**标题，绝不是单集的标题。 |
| `year` | 电影的年份，或剧集的首播年份；未知时为 `0`。 |
| `season`、`episode` | 仅限单集。第 `0` 季是特别篇。 |
| `episode_end` | 仅限单集：一个文件包含多集时的最后一集（`episode` 1，`episode_end` 2）；否则为 `0`。范围最多截为 10 集。 |
| `played` | 源服务器认为它已看过。 |
| `position_ms`、`duration_ms` | 续播位置和时长，`int32` 毫秒（最多约 24 天）；没有或未知时为 `0`。 |
| `play_count` | 看过的次数。 |
| `last_played_at` | 最后一次观看的时间，RFC 3339（`2023-11-14T22:13:20Z`）。源服务器不知道时请留空：绝不要填入导出的时间。 |
| `source_item_id` | 该条目在源服务器上的 ID，用于报告。 |
| `files` | 源服务器看到的该条目的文件，每个版本一个 `SourceFile`：`path`（源服务器上的绝对路径）、`library_relative_path`（相对于其源媒体库根目录，以 `/` 分隔；未知时为空）和 `size_bytes`（一个 `double`，在 2^53 以内精确；未知时为 `0`）。 |
| `favorite` | 用户在源服务器上把该条目标为收藏。 |
| `rating` | 用户自己的意见，换算成 Evey 的意见：`1` 喜欢，`-1` 不喜欢，`0` 没有意见。只换算明确的意见：保存分数的来源要用一条有文档说明的规则来换算（官方插件：Jellyfin 只看喜欢或不喜欢；Plex 中 `8` 及以上为喜欢，大于 `0` 且不超过 `2` 为不喜欢，其余为没有意见）。服务器保留正负号。 |

一条记录可以只带 `favorite` 或 `rating`，不带播放：用这种方式发送用户的收藏和意见，即使是从未看过的条目也一样。

#### SourcePlaylist { #sourceplaylist }

`playlists` 携带用户的电影和单集播放列表，每次调用最多 50 个。一个 `SourcePlaylist` 包含 `source_user_id`、它在源服务器上的 `id`、它的 `name`，以及按顺序排列的 `items`，最多 2000 项：每一项都是一个 `WatchRecord`，像任何记录一样指明媒体（`kind`、ID、标题、编号、`files`），其观看字段不会被读取。
通过多次调用以相同 `id` 发送的播放列表算作一个，其条目依次追加。服务器像匹配记录一样匹配这些条目，保留顺序，并统计找不到的条目；每个源用户的播放列表上限为 200 个。

源服务器实际上没有的 ID（`0`、`none`、空字符串）请省略，IMDb ID 请写成 `tt...` 形式。

服务器如何处理一条记录：

- **查找媒体。** 先按文件：`library_relative_path` 等于某个 Evey 文件相对于其媒体库根目录的路径（先精确比较，只有一个文件匹配时再忽略大小写），否则按相同的文件名和相同的大小。
  这样找到的文件决定条目，即使记录的 ID 指向别处；预览会把这类不一致的 ID 计数以供参考，通过文件找到的单集不需要季和集号。
  没有匹配的文件时，电影先按 ID 查找，再按标题（或原标题）和年份查找；没有年份的电影只按 ID 查找。
  单集先通过它的剧集查找（按 `show_ids`，再按剧集的标题和年份），然后按季和集号查找，最后按它自己的 `ids` 查找。
  找到的该媒体的每一个副本都会被写入，在每一个媒体库中。导入永远不会改变 Evey 的元数据或识别结果。
- **保留有意义的内容。** 未播放且播放不足一分钟的记录会被忽略。在已知时长的 90% 或之后的位置算作已播放。
  已播放的记录会把条目标记为已看过，播放次数至少为一，并且只有在位置超过第一分钟时才保留它（正在重看）。
- **从不倒退。** 记录永远不会取消标记已看过的条目，永远不会降低播放次数，也永远不会替换更近的日期：
  同一次导入运行两次，第二次不会改变任何东西。没有 `last_played_at` 的记录永远不会覆盖 Evey 已有的日期。
- **对照 Evey 自己的状态。** 按档案和媒体：只要任一方标记为已看，就保持已看；只有当导入的日期严格晚于 Evey 的日期时，才采用导入的续播位置，否则保留 Evey 的；播放次数取两者中较大的一个，当正是导入把该项标为已看时，取 Evey 的次数加一；最后播放日期取较晚的一个。结果与 Evey 现有状态相同的媒体不会被写入。
- **按用户选择加入。** 除了历史之外，管理员为每个源用户选择应用时还写入什么，每一项默认都不勾选：收藏（只添加，从不移除）、喜欢（只在档案没有意见的地方设置；Evey 中已有的其他意见会被保留）、播放列表（按名称对应到档案上：以手动播放列表的形式按顺序用找到的条目创建，或补上它缺少的已找到条目；同名的智能播放列表保持不变；Evey 每个列表 500 项的上限依然有效）、头像（替换档案的头像）、家长限制（来源的年龄和被屏蔽的标签替换档案的设置，并开启家长控制；PIN 码和儿童档案标记从不触碰，因此在没有 PIN 码且不是儿童档案的档案上，限制只有在设置了 PIN 码之后才生效）以及媒体库访问权限（针对 Evey 用户的每一个档案：限制为已对应的媒体库，或对全部开放；当对应到同一个 Evey 用户的两个源用户意见不一致时不提供）。
- **严格写入所显示的内容。** 应用时写入预览中的值；当预览已超过一小时、预览包含的某个用户的对应关系已改变，预览涉及的某个观看状态在计算之后在 Evey 中发生了变化，或它要写入的某个档案、用户或播放列表发生了变化时，整个导入会被拒绝（`FAILED_PRECONDITION`）。在此期间在 Evey 中设置的收藏或喜欢会直接保留。为被排除的、未知的或无事可做的用户请求的类别会被拒绝（`INVALID_ARGUMENT`）。

### 数据存储 { #data-store }

每个插件都有一个持久的键值存储，不需要声明任何权限：游标、缓存、上次同步的时间，任何需要在重启之后记住的东西都可以放进去。
值是不透明的字符串；JSON 请自己编码。插件 id 取自经过验证的套接字，所以插件只能读写自己的命名空间；
插件被删除时，整个存储也随之删除。

| 方法 | 用途 |
|---|---|
| `SetData(key, value, viewer)` | 创建或替换一个值。 |
| `GetData(key, viewer)` | 返回 `value` 和 `found`。 |
| `DeleteData(key, viewer)` | 删除一个键。 |
| `ListDataKeys(viewer)` | 列出插件的所有键。 |

**切勿在这里存放机密。** 数据存储在数据库中以明文保存。API 密钥、密码或令牌应放进
`config_schema` 中标记为机密的字段（`type: password` 或 `secret: true`）：服务器会加密存储这些字段。

这个存储对整个插件是共用的。**每个用户各自**的数据（比如正在看小组件的那个人的偏好）放在界面这一侧，通过下面的 `prefs` 权限保存。后端在响应[原生界面区](native-ui.md#answer-the-request)期间也能访问它：把请求中的 `viewer` 授权作为 `viewer` 传给这四个调用，它们就只作用于这位观看者的 `prefs`，也就是 `evey.prefs` 读取的那些值。全局存储请把 `viewer` 留空；未知、已失效或属于其他插件的授权会被拒绝（`PERMISSION_DENIED`）。

## 前端 API { #frontend-api }

界面模块运行在一个来源不透明的框架里，策略是 `default-src 'none'`：无法访问宿主页面、宿主的 cookie 和存储，
不能用表单，不能弹出窗口，`connect-src` 也只限于 `external_fetch` 里的主机，且只能使用 `https`。
其他一切都通过 `window.evey` 进行，它在模块运行之前注入。同一个模块无需修改，就能在网页应用以及移动和电视应用里运行。

### `evey.onInit(callback)` { #eveyoninitcallback }

用宿主发来的上下文调用一次；如果回调是在上下文到达之后才注册的，会立即被调用。

```js
evey.onInit(function (data) {
  // data.config          - 插件的配置值（config_schema）
  // data.context         - 宿主上下文
  // data.locale          - 当前语言区域，例如 "en-US"
  // data.theme           - "dark" 或 "light"
  // data.surface         - "web"、"mobile" 或 "tv"
  // data.suggestedHeight - 仅 home.section：宿主建议的高度（px）
  // data.viewportHeight  - 仅 tv：面板的高度，单位 dp
});
```

### `evey.navigate(path)` { #eveynavigatepath }

让宿主应用跳转到 `path`。只有 `/home`、`/library`、`/media`、`/player`、`/settings` 和 `/search` 开头的路径会被执行；
其他路径（管理区域、登录页、绝对 URL）都会被直接丢弃，不给任何提示。

### `evey.openExternal(url)` { #eveyopenexternalurl }

在浏览器的新标签页中打开一个公开的影视目录页面：只能是 `themoviedb.org` 或 `imdb.com` 上的 `https` 地址（其他地址都会被直接丢弃，不给任何提示）。
只有在插件框架内点击之后才会打开标签页，所以插件不能自行打开页面。仅限网页端：手机和电视应用会忽略这个调用。
旧版本的 Evey 没有这个调用；显示链接之前请先检查 `typeof evey.openExternal === "function"`。

### `evey.toast(level, message)` { #eveytoastlevel-message }

在宿主界面里显示一条提示消息。`level` 取 `"success"`、`"error"` 或 `"info"`；`message` 是纯文本，超过 200 个字符的部分会被截掉；
每秒最多显示 3 条。

### `evey.resize(height)` { #eveyresizeheight }

请求把插槽的高度设为 `height` 像素，限制在 50 到 800 之间。`0` 会把插槽收起来：没有内容可显示的小组件不占任何空间。
`home.section` 小组件什么都不用做，打开时就是 `data.suggestedHeight` 的高度：宿主知道把您放在了哪个界面上，
会推荐首页小组件在那里应有的高度，这样每个小组件的大小都一致。只有在您确实需要不同的高度时，才需要调整。

`admin.nav` 页面会忽略 `evey.resize`：它的框架从自身顶部起填满窗口，并滚动自己的内容。

### `evey.prefs.*`（权限 `prefs`） { #eveyprefs-permission-prefs }

当前用户在插件自己命名空间里的偏好，通过宿主为框架持有的令牌，绑定到（这个插件，这个用户）。
每个调用都返回一个 promise；缺少权限时 promise 会被拒绝。偏好和数据存储一样以明文保存：
切勿在其中存放机密。

```js
await evey.prefs.set("units", "celsius");
const { value, found } = await evey.prefs.get("units");
const all = await evey.prefs.list();        // [{ key, value }]
await evey.prefs.delete("units");
```

### `evey.media.*`（权限 `public`） { #eveymedia-permission-public }

媒体条目的一个安全投影：id、标题、类型、年份、简介、海报 URL，以及电影或剧集的公开目录 id（`tmdbId`，未知时为 `0`；`imdbId`，未知时为空），方便插件链接到其 TMDB 或 IMDb 页面。永远不会有流；除非插件还持有 `media.files`（见下文），也不会有文件路径和文件大小。

```js
const item  = await evey.media.get(id);
const page  = await evey.media.list({ libraryId });  // { items, total }
const data  = await evey.media.poster(id);  // 海报，以 data: URL 的形式
```

`list` 返回一页，最多 500 个条目，所有类型混在一起（剧集、季、单集……），除非用 `type` 加以限定。
需要整个媒体库的插件，应指定类型并逐页读取，直到拿到 `total` 个条目：

```js
const page = await evey.media.list({ type: "MEDIA_ITEM_TYPE_MOVIE", page: 2, pageSize: 500 });
```

有 `media.files` 权限，并且只有当正在查看的人是管理员时，每个条目才会额外带上 `filePath`、`fileSize`
（一个字符串，和 API 里所有 64 位数字一样）和 `quality`：`width`、`height`、`videoCodec`、`hdrType`（SDR 时为空）、
`bitDepth`、`bitrate`（每秒比特数）、`durationMs`、`container`、`audioCodec` 和 `audioChannels`，取自第一条视频轨和默认音轨。对其他任何人，令牌在签发时就不带这个权限，这些字段都是空的：
展示给所有人的模块不能依赖它们，它们该出现在 `admin.nav` 插槽里。

在同样的规则下，剧集本身没有文件，它会带上 `series`：`folder`，包含其全部单集文件的最深一级文件夹；`seasons` 和 `episodes`，只统计有文件的季和集；
以及 `size`，这些文件的总字节数（一个字符串）。没有任何单集文件的剧集不带这个字段。同一部剧分放在两个文件夹里的两个条目，就靠它来区分。


`poster` 返回 `data:` URL，是因为框架的策略禁止直接从服务器加载图片；可以把它用作 `<img>` 的来源，或者当作纹理。

### `evey.media.gaps()`（权限 `media.gaps`） { #eveymediagaps-permission-mediagaps }

媒体库缺了什么，由 Evey 计算：已有剧集中已播出但没有的单集，以及已开始收藏的系列电影中已上映但没有的影片。
一部剧或一个系列包含什么，由 Evey 自己按节奏向 TMDB 查询（保存的结果一周后更新）；插件从不调用 TMDB，只读取结果。

```js
const { series, sagas } = await evey.media.gaps();
// series: [{ seriesId, title, year, tmdbId, imdbId, fromCatalog, seasons: [{ season,
//   whole, episodes: [{ episode, title, airDate }] }] }]
// sagas: [{ collectionId, name, tmdbId, owned,
//   missing: [{ title, releaseDate, posterUrl, tmdbId, requestStatus }] }]
```

只计算已经发布的内容：没有日期或日期晚于今天的单集或电影还不算缺失，特别篇（第 0 季）不计入。
TMDB 不认识的剧集按其自身编号中的空缺列出（`fromCatalog` 为 false）：低于已有最高集号的缺失单集、低于已有最高季号的缺失整季（`whole`，不带单集列表）。
仅限管理员会话，与 `media.files` 相同。

`tmdbId`（剧集、系列、每部缺失的电影）和 `imdbId`（剧集）是公开的目录 id，未知时为 `0` 或空，方便一条发现链接到其 TMDB 或 IMDb 页面。

每部缺失电影上的 `requestStatus` 说明是否有未结的媒体请求在要它：`none`、`pending`（等待管理员答复，或被推迟）或 `approved`。只给出状态，从不给出是谁请求的。

### `evey.media.catalogPoster(url)`（权限 `media.gaps`，仅限插槽 `admin.nav`） { #eveymediacatalogposterurl-permission-mediagaps-slot-adminnav-only }

不在媒体库中的电影的海报，以 `data:` URL 的形式返回。`evey.media.gaps()` 中缺失的电影带有一个位于目录图片主机上的
`posterUrl`，而框架的策略不允许它加载；由宿主页面代为获取。

```js
const src = await evey.media.catalogPoster(film.posterUrl);
```

只接受一种形式的 URL：`https://image.tmdb.org/t/p/<size>/<file>`，其中尺寸为 `original` 或 `w` 加数字，
文件是由字母、数字、`_` 和 `-` 组成的单个名称，以 `.jpg`、`.jpeg`、`.png` 或 `.webp` 结尾。不允许其他主机、端口、凭据、
查询、片段或更长的路径。Evey 不会获取收到的字符串：它根据文件名重新构建 URL，始终使用 342 px 的尺寸，
获取时不带 cookie 和 referrer，也不跟随重定向。响应必须是不超过 2 MB 的图片。

图片主机没有海报时，promise 以 `no poster` 被拒绝；其他任何 URL 都会以用法错误被拒绝；在浏览器中，
除了获得 `media.gaps` 的插件的 `admin.nav` 页面之外，其他任何地方都以 `method not permitted` 被拒绝。

### `evey.media.trash(ids)`（权限 `media.trash`，仅限插槽 `admin.nav`） { #eveymediatrashids }

请求 Evey 把媒体文件移到其媒体库的回收站。插件只是请求：Evey 会显示自己的确认窗口，内容来自 Evey 自己对每个条目的记录
（标题、年份、路径、大小、画质），绝不采用插件发来的内容；管理员在那里点确认之前，什么都不会移动。

```js
const res = await evey.media.trash([id1, id2]);
// { trashed: [{ id, trashedPath, pending }], failed: [{ id, message }] }
```

确认后，每个文件连同字幕和 `.nfo` 会移到其媒体库根目录下的 `.evey-trash`，保持相同的相对路径，该条目随之从 Evey 中移除。
磁盘上不会删除任何内容：由管理员清空该文件夹，移回原处的文件会在下次扫描时回来。只适用于电影或单集：剧集是一个文件夹。
管理员拒绝时 Promise 以 `cancelled` 拒绝；在浏览器中，除了拥有 `media.trash` 的插件的 `admin.nav` 页面之外，
任何地方都会以 `method not permitted` 拒绝（手机和电视应用暂不提供）。单个文件被拒（只读挂载、文件已不在）会出现在 `failed` 中。`pending` 为 true 表示文件正在后台复制到另一块盘上的回收站：
复制完整之前该条目仍在 `evey.media.list` 中，无论结果如何管理员都会收到通知。

第二个参数用来说明原因，供回收站列表使用：

```js
await evey.media.trash([id1, id2], {
  reason: "duplicate",       // "duplicate" | "duplicate_episode" | "manual"
  kept: { [id1]: keptId },   // id1 goes, keptId is the copy that stays
});
```

`reason` 和 `kept` 会随每个进入回收站的文件一起记录，并在 `evey.media.trashed()` 中以 `reason` 和 `keptPath` 返回。
它们不会改变确认窗口显示的内容，那始终是 Evey 自己的记录。`reason` 是三个值之一；`kept` 的每个键是本次调用中的一个 id，
值是另一个媒体的 id，即被保留的那一份。其他任何内容都会在确认之前被拒绝。单独的 `trash(ids)` 仍像以前一样工作。

`evey.media.restore(paths)` 按同样的规则撤销：根据 `trashedPath` 值，Evey 把每个文件连同字幕移回原处并扫描媒体库，
标题随之回来，作为按文件名重新识别的新条目（旧条目的播放进度不会恢复）。结果为
`{ restored: [{ trashedPath, restoredPath }], failed: [...] }`；Evey 拒绝媒体库回收站之外的任何路径，以及已被重新占用的位置。
无需确认：它不会销毁任何内容。

一次调用，`trash` 接受 1 到 200 个 id，`restore` 接受 1 到 200 个路径；更长的列表会被整体拒绝，插件需要分几次调用发送。
同一时间只会打开一个确认窗口：已有确认窗口打开时发起的调用会被拒绝。

无论列表多长，都只需两个请求：Evey 用一次调用读取所有项目（`POST /api/v1/admin/media/trash/preview`），确认后再用一次调用移动它们（`POST /api/v1/admin/media/trash`），在服务器上逐个文件进行。恢复也是一次调用（`POST /api/v1/admin/media/trash/restore-batch`），随后对每个取回文件的媒体库扫描一次。无法进入回收站的项目（已不在媒体库中、是文件夹、文件位于其媒体库的文件夹之外）会置灰显示并附上原因，并出现在 `failed` 中；如果一个都不能移动，promise 会直接被拒绝，不显示确认窗口。

每个确认窗口都会写明提出请求的插件，名称以 Evey 的记录为准。确认按钮在窗口打开约一秒后才可用；出现 `cancelled` 之后，同一插件在两秒内不能再打开确认窗口：此时发起的调用会以 `a confirmation was just refused` 被拒绝。如果管理员在已确认的操作执行期间离开页面，操作会执行完毕，promise 仍会以真实结果完成。

### `evey.media.trashed()`（权限 `media.trash`，仅限插槽 `admin.nav`） { #eveymediatrashed-permission-mediatrash-slot-adminnav-only }

列出所有媒体库的回收站文件夹里现在有什么，最大的排在前面。这是一次读取，无需确认，规则与 `evey.media.trash` 相同。

```js
const { items, totalSize } = await evey.media.trashed();
// items: [{ trashedPath, originalPath, libraryId, libraryName,
//           size, companions, companionsSize, trashedAt,
//           title, year, itemType, seriesTitle, season, episode,
//           reason, keptPath, trashedBy, pluginId, hasPoster,
//           tmdbId, imdbId }]
```

`trashedPath` 是 `restore` 和 `purge` 接受的值，`originalPath` 是文件原来的位置。`size` 是文件本身的字节数；
`companions` 是随它一起的字幕和 `.nfo` 的数量，`companionsSize` 是它们的字节数；`totalSize` 是列出的全部内容之和。
`trashedAt` 是文件进入回收站的时间（RFC 3339），以磁盘能给出的信息为准。仍在复制到另一块盘上的回收站文件夹的文件，
要等复制完整后才会列出。

每个条目还带有文件进入回收站时 Evey 记录的内容：`title` 和 `year`；`itemType`，为 `movie` 或 `episode`；
剧集的 `seriesTitle`、`season` 和 `episode`；`reason`，即回收调用给出的原因；`keptPath`，被保留的那一份所在的位置；
`trashedBy`，是谁把它放入回收站，以及 `pluginId`，是哪个插件提出的；`tmdbId` 和 `imdbId`；还有 `hasPoster`，
表示 `evey.media.trashedPoster` 是否有它的图片。Evey 没有记录的字段为空或 `0`：手动放进该文件夹的文件没有这些字段。

### `evey.media.trashedPoster(trashedPath)`（权限 `media.trash`，仅限插槽 `admin.nav`） { #eveymediatrashedpostertrashedpath-permission-mediatrash-slot-adminnav-only }

回收站中某个文件的海报，以 `data:` URL 的形式返回，用于 `hasPoster` 为 true 的条目：该条目已离开媒体库，
所以 `evey.media.poster` 不再认识它。

```js
const src = await evey.media.trashedPoster(item.trashedPath);
```

这是一次读取，没有确认窗口，规则与 `evey.media.trash` 相同。Evey 没有保留海报时，promise 以 `no poster` 被拒绝。

### `evey.media.purge(paths)`（权限 `media.trash`，仅限插槽 `admin.nav`） { #eveymediapurgepaths-permission-mediatrash-slot-adminnav-only }

请求 Evey 把回收站里的文件从磁盘上永久删除：1 到 500 个 `trashedPath` 值，或者用 `{ all: true }` 表示回收站里的全部内容。

```js
const res = await evey.media.purge([trashedPath1, trashedPath2]);
const all = await evey.media.purge({ all: true });
// { purged: [trashedPath], freedBytes, failed: [{ trashedPath, message }] }
```

插件只能请求。Evey 会在这一刻重新读取回收站，并根据这份列表显示自己的确认窗口，绝不采用插件发来的内容：
文件数量、释放的空间、每个文件的原路径、大小和所属媒体库，以及删除无法撤销的说明。Evey 在回收站里已经找不到的路径，
会在询问之前被去掉；如果一个也不剩，或者回收站是空的，promise 会直接被拒绝，不显示确认窗口。确认后，Evey
只删除它计入的那些文件，每个文件连同字幕和 `.nfo`：确认窗口打开期间才进入回收站的文件会保留。管理员拒绝时，
promise 以 `cancelled` 被拒绝；按与 `evey.media.trash` 相同的规则，也可能以 `method not permitted` 被拒绝。
未能删除的文件会出现在 `failed` 中。

确认窗口会列出文件，超过 500 个时只列出前 500 个，但始终统计全部：标题、总量和按钮给出的都是完整数量，确认后会删除每一个被计入的文件，无论是否列出。

### `evey.media.mergeSeries(pair)`（权限 `media.merge`，仅限插槽 `admin.nav`） { #eveymediamergeseriespair-permission-mediamerge-slot-adminnav-only }

请求 Evey 合并同一部剧集在同一个媒体库中的两个条目。`pair` 是 `{ from, into }`：`from` 的单集文件会移动到 `into` 的文件夹，
`from` 清空后离开媒体库。两者都是剧集 id，即 `evey.media.list()` 给出的 id。

```js
const res = await evey.media.mergeSeries({ from: duplicateId, into: keptId });
// { moved:   [{ episodeId, season, episode, fromPath, toPath }],
//   skipped: [{ episodeId, season, episode, fromPath, state }],
//   failed:  [{ episodeId, fromPath, message }],
//   sourceRemoved, rescan? }
```

插件只能请求，而且只指定这两个 id，别无其他。Evey 自己计算合并，并据此显示自己的确认窗口，绝不采用插件发来的内容：
被清空的条目和接收的条目，各自带有标题、年份和文件夹；每个将要移动的文件，连同目标位置、大小以及随它移动的字幕和 `.nfo` 数量；
将留在原处的单集，各自附带原因；以及文件会在磁盘上移动、被清空的条目会离开媒体库的说明。确认后，Evey 移动文件，
每个被移动的单集连同观看记录归入 `into`。不会删除任何文件。

`moved` 列出文件已移动的单集。`skipped` 列出留在 `from` 文件夹中的单集，以及使其留下的 `state`：
`conflict_episode`（`into` 已有这一季这一集）、`conflict_path`（目标位置有文件挡路）、`no_file`（该集没有文件）或
`outside_library`（它的文件位于媒体库的文件夹之外）。`failed` 列出 Evey 未能移动的文件。当 `from` 不再包含任何内容并离开媒体库时，
`sourceRemoved` 为 true；有单集被略过或失败时，该条目会保留。

还有两种状态会让单集留在原处：`unreadable_name`（Evey 无法把文件名改写成与 `into` 相符）和 `missing_file`（Evey
的目录中列出的文件已不在磁盘上）。当某一集为 `missing_file` 时，确认窗口会说明目录对这些文件已经过时，并在其他按钮旁向管理员提供扫描媒体库的按钮。
如果管理员启动扫描，则不会合并任何内容，promise 以 `rescan: true` 解决，`moved` 为空，本会留下的单集在 `skipped` 中：等扫描跟上之后再次请求。
其他任何答复中都没有 `rescan`。当每一集都因为 `into` 已有而留下时，确认窗口会告诉管理员在发起请求的页面把不想保留的那一份移到回收站。

有些条目对根本无法合并。这时确认窗口只说明原因，不提供任何可确认的操作，管理员关闭它之后，promise 以
`media.mergeSeries refused: <state>` 被拒绝，其中状态为 `not_found`（某个条目已不在媒体库中）、`not_series`、`same_entry`、
`different_library`、`different_series` 或 `no_folder`（Evey 在磁盘上找不到剧集文件夹）。如果这对条目可以合并，
但每一集都会留在原处，确认窗口会列出原因，关闭它时 promise 会解决，全部内容在 `skipped` 中，没有任何移动。

管理员拒绝时，promise 以 `cancelled` 被拒绝；在浏览器中，除了获得 `media.merge` 的插件的 `admin.nav` 页面之外，
其他任何地方都以 `method not permitted` 被拒绝。`from` 和 `into` 必须是两个不同的非空 id，否则调用会在询问任何内容之前被拒绝。
Evey 无法计算合并时，promise 以服务器的消息被拒绝；合并本身整体失败时，确认窗口会告知管理员，随后 promise 以同样的消息被拒绝。
它与 `evey.media.trash` 共用唯一的确认窗口：已有确认窗口打开时发起的调用会被拒绝。

### `evey.media.request(items)`（权限 `media.request`，仅限插槽 `admin.nav`） { #eveymediarequestitems-permission-mediarequest-slot-adminnav-only }

请 Evey 请求媒体库缺失的电影，让管理员的[自动化](../administration/automations.md)把它们发送给获取电影的工具。仅限电影，每部按 `evey.media.gaps()` 给出的 TMDB id 指定：

```js
const res = await evey.media.request([
  { type: "movie", tmdbId: 603 },
  { type: "movie", tmdbId: 604 },
]);
// { requested: [{ type, tmdbId, requestId }],
//   skipped:   [{ type, tmdbId, reason }],
//   failed:    [{ type, tmdbId, message }],
//   automations }
```

插件只是提出请求。Evey 自己解析每个 id（标题、年份、海报，来自它保存的系列数据，否则来自 TMDB），并据此显示它自己的确认窗口，绝不使用插件发送的内容：将要请求的电影，以及置灰显示、连同原因一起被略过的电影。管理员同意后，Evey 为每部电影创建一个媒体请求，以管理员的名义直接批准，每个匹配电影的 `media.request.approved` 自动化都会收到它。Evey 自己不下载任何内容。

`skipped` 列出被略过的电影及原因：`already_requested`（已有未结请求，无论是谁提出的）、`in_library`（媒体库已有该电影）或 `unknown`（Evey 无法解析该 id）。`failed` 列出请求未能保存的电影。`automations` 是会收到已批准电影请求的已启用自动化数量：为 `0` 时，确认窗口会警告这些请求将被批准但不会被转发，管理员仍可以同意。

一次调用接受 1 到 50 项；更长的列表会被整体拒绝，重复指定的电影只算一次。剧集（`type: "tv"`）会以 `series are not supported yet` 被拒绝：请求不指定季。管理员拒绝时 promise 以 `cancelled` 被拒绝；在浏览器中，除了拥有 `media.request` 的插件的 `admin.nav` 页面之外，任何地方都会以 `method not permitted` 被拒绝。当调用中没有任何电影可以请求时，确认窗口只列出原因，关闭它会让 promise 以全部放在 `skipped` 中的结果完成。它与 `evey.media.trash` 共用唯一的确认窗口：已有确认窗口打开时发起的调用会被拒绝。

当某部电影不在 Evey 保存的目录中、而 TMDB 又没有应答时，它在确认窗口和 `skipped` 中显示为 `lookup_failed`：与 `unknown` 不同，稍后再请求可能会成功。在 `requested` 中，`requestId` 可能是管理员早先某个请求的 id，Evey 重新打开了它，对应一部曾经到达、后来又离开媒体库的电影。

### `evey.assets.read(path)` { #eveyassetsreadpath }

按相对路径读取插件自己 `web_root` 里的一个文件，返回 `data:` URL：后端在运行时写出的文件，
就能在框架里直接使用，不用操心跨域问题。只能读到插件自己的资源。

### `evey.config.save(values)`（仅限插槽 `admin.plugin.config`） { #eveyconfigsavevalues }

写入插件的服务器配置，也就是管理员按 `config_schema` 设置的值。给出的键会合并进已保存的配置，
其余的键保持原样，服务器会按模式校验合并后的结果，和校验生成的表单完全一样。值都是字符串，和表单里一样。
Promise 会以 `{ values }` 兑现，即实际保存的配置（密钥字段会被遮蔽）；某个值被拒绝时，
它会带着服务器的消息被拒绝。在 `admin.plugin.config` 之外的任何地方，这个调用都会被拒绝。

```js
await evey.config.save({ city: "Brest", lat: "48.39", lon: "-4.49" });
```

当前的值会在 `onInit` 里以 `config` 的形式传入，和每个插槽一样。

### 在电视上 { #on-a-television }

电视应用在 WebView 里运行模块，一些在浏览器里成立的事情，在那里就不成立了：

- **不要按自己的视口来定尺寸。** 在 WebView 里，`window.innerHeight` 就是宿主刚刚分给您的插槽高度。
  请按 `data.viewportHeight` 或 `data.suggestedHeight` 来定尺寸。
- **没有焦点，也没有指针。** 小组件永远不会获得方向键的焦点，也没有悬停效果；任何需要交互的东西都应放在网页和移动端。
- **文字不要贴着边缘。** 电视会过扫描：每一边都留出大约 5% 的宽度和高度。
- **在真实的电视盒上测试 WebGL。** 着色器运行在电视盒自己的 GPU 和驱动上，而不是您电脑上的；噪声坐标要保持在有限范围内。
  [eveyproject/evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) 是以上所有要点的参考小组件。

## 插槽 { #slots }

| 插槽 | 出现在哪里 |
|---|---|
| `home.section` | 首页上的一个内容区块 |
| `home.hero` | 首页顶部的大横幅区 |
| `library.sidebar` | 媒体库视图里的一个侧边栏面板 |
| `media.detail.sidebar` | 媒体详情页上的一个侧边栏面板 |
| `player.overlay` | 视频播放器上的一层浮层 |
| `settings.user.appearance` | 用户设置里的外观部分 |
| `sidebar.bottom` | 主导航侧边栏的底部 |
| `admin.nav` | 管理菜单里的一个入口，打开插件自己的页面 |
| `admin.plugin.config` | 插件自己的配置面板，位于管理员插件界面中它自己的卡片里 |

`admin.nav` 和 `admin.plugin.config` 是管理区域里仅有的两个插槽。两者都不会往已有的管理界面里注入任何东西：
`admin.nav` 添加一个菜单入口，在同样的沙箱框架里、在一条仅限管理员的路由上打开插件的页面；
`admin.plugin.config` 取代由 `config_schema` 生成的表单，显示在插件自己的卡片里，用于普通字段不太好选的值（比如在重名城市中选一个）。
申请其中任何一个都会显示在需要管理员同意的差异里。
其他所有 `admin.*`、`login.*`、`setup.*` 和 `profile.security.*` 插槽，安装时都会被拒绝。

## 能力 { #capabilities }

能力声明的是插件自称承担的角色：`metadata.provider`、`request.fulfiller`、`media.read`、`media.write`、`webhook.receiver` 或 `notification.sender`。
安装程序会检查名称，管理员会在预览里看到这份列表，以及更新时新增的项，**安全仪表板**也会记录它。
服务器会根据其中两种能力转发：`metadata.provider` 会收到[元数据请求](#metadata-requests)，并可以调用 `UpdateMetadata`；管理员指定的 `request.fulfiller` 会收到已批准的[媒体请求](#media-requests)，并可以调用 `UpdateRequestStatus`。其他能力目前不转发任何东西；`webhook.receiver` 收不到任何传入的请求。
插件实际能做什么，由它的**权限**决定。

## 界面的权限 { #permissions-of-the-interface }

`public` 和 `prefs` 和其他权限一样写在 `permissions` 下。它们不授予后端进程任何东西；它们解锁的是框架里的 `evey.media.*` 和 `evey.prefs.*`。
框架本身从不持有令牌：宿主签发一个限定于（插件，用户）、有效期五分钟的令牌，并代为转发调用；
服务器默认拒绝这个令牌的权限范围没有列出的所有方法
（[ADR-0012](https://github.com/eveyproject/evey/blob/master/docs/adr/0012-plugin-token-deny-by-default.md)）。

!!! note "插件永远不能申请的权限"
    `admin.*`、`auth.*`、`system.*`、`user.write` 和 `library.write` 被完全禁止：
    写了它们的清单会被拒绝，令牌永远不可能带有它们，而且无论令牌带有什么权限范围，管理方法都会拒绝插件令牌。

## 示例 { #examples }

`examples/plugins/` 里有按当前清单格式编写、可以直接运行的插件：Node.js 和 Python 的入门示例（`nodejs-example`、`python-example`）、
一个元数据提供方（`metadata-example`）、一个 Webhook 接收端（`webhook-receiver`）、
一个演示数据存储、`public` 和 `prefs` 权限以及 `admin.nav` 插槽的示例（`data-demo`），以及一个展示所有 `config_schema` 字段类型的示例，带有一个 `admin.nav` 页面（`config-demo`）。
`make plugin-zips` 会把它们全部打包。项目自己的插件和主题（天气小组件、CShell、Dark Blue 等）各自位于 [eveyproject](https://github.com/eveyproject) 下的独立仓库中。

<!-- sources
manifest fields, validation: internal/domain/plugin/model.go - PluginManifest, Validate, validateWebRoot, validateSrcUnderWebRoot, IsSecretConfigField ; display_name.go - DisplayName ; internal/adapters/driven/pluginrunner/manifest.go - Parse, validateManifest, validateExternalFetch ; capabilities.go - KnownCapabilities, KnownPermissions
runtimes: internal/adapters/driven/pluginrunner/runtime_availability.go - CheckEntrypoint ; launchers: runner_start.go - resolveCommand ; launcher_resolve.go - lookupLauncher
config field types: frontend/apps/web/src/features/admin/PluginCard.tsx ; examples/plugins/config-demo/plugin.yaml
secrets masked: internal/adapters/driving/grpcapi/admin_plugin.go (SecretMask)
env vars, Initialize call: internal/adapters/driven/pluginrunner/runner_start.go ; ipc_client.go - Initialize, Shutdown, HealthCheck, OnEvent, Ask ; runner_control.go - SendEvent (no caller), Ask
api version: internal/adapters/driving/pluginhost/compat/compat.go - Notification, Answer, EmitPayload, MediaItem, MediaStream ; json.go - DecodeObject, MaxBytes ; proto/plugin/v1/plugin_api.proto - EventNotification, EventResponse, MetadataResult, HistoryUsersResult, HistoryExportResult ; internal/domain/plugin/api_usage.go ; internal/adapters/driving/grpcapi/admin_plugin.go (deprecated_api) ; frontend/apps/web/src/features/admin/PluginCard.tsx (Deprecated API badge)
import matching: internal/app/historyimport
import extras, playlists, parental, libraries: internal/app/historyimport/extras.go - previewExtras, resolveSourceLibraries, gatherExtras, lockExtras, writeExtras, maxPlaylistItems ; ingest.go - IngestBatch, ingestPlaylists, foldRating, maxPlaylistsPerUser ; internal/adapters/driving/pluginhost/import.go - MaxPlaylistsPerCall, MaxPlaylistItems ; compat/compat.go - maxHistoryUserTags ; internal/adapters/driven/postgres/history_import_extras.go
metadata requests: internal/app/plugin/metadata_source.go - MetadataRequestEvent, metadataAskTimeout, metadataRequestPayload, parseMetadataAnswer, maxAnswerField, normalizeLocale ; internal/app/metadata/enricher.go - enrichPluginTexts, takesPluginTexts ; internal/app/plugin/metadata_source_test.go
peer auth, rate limit: internal/adapters/driving/pluginhost/host_server.go - makePluginAuthInterceptor, pluginRPCRatePerMin ; peer_creds.go
host RPCs and permissions: internal/adapters/driving/grpcapi/plugin_interceptor.go ; fetch_lan.go - FetchLan (maxLanBodyBytes, methodOverrideHeaders) ; domain/plugin/lan_routes.go - lan_routes (ParseLanRoute, LanRouteAllowed) ; request_status.go - UpdateRequestStatus ; app/mediarequest/fulfiller.go - request.fulfill (FulfillEvent, fulfillAskTimeout, fulfillGiveUp, PlainText) ; import.go - ImportWatchHistory ; pluginhost/host_server.go - Log, GetConfig, SetConfig (maxConfigKeys, maxConfigKeyLen, maxConfigValueLen), EmitEvent (pluginEmittedEvent.EventName), GetMediaItem, GetMediaStreams, ListMediaItems, mediaItemToProto, UpdateMetadata (maxPluginTextField, normalizePluginLocale, library.CheckPluginTextQuota: MaxPluginTextLocalesPerItem, MaxPluginTextRows, MaxPluginTextBytes), GetUserPreferences (Unimplemented), UnimplementedHostServiceServer ; fetch.go - Fetch, maxFetchBytes, fetchTimeout
proto: proto/plugin/v1/plugin_api.proto - PluginService, HostService, InitRequest, FetchRequest, FetchResponse, MediaItem
frame policy: internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy ; frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc, ALLOWED_NAV_PREFIXES, SLOT_MAX_HEIGHT, clampSlotHeight, TOAST_MAX, TOAST_WINDOW_MS, TOAST_MAX_LENGTH ; frontend/packages/client/src/web/PluginIframe.tsx - MIN_SLOT_HEIGHT, suggestedSlotHeight ; frontend/packages/client/src/native/PluginWebView.tsx (surface)
bridge: frontend/packages/client/src/plugins/bridgeScript.ts - EveyBridge ; pluginRpc.ts - pluginRequestFor
slots: internal/domain/plugin/slots.go - AllowedSlots
token, deny by default: internal/app/plugin/token_service.go - PluginTokenTTL ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes, forbiddenPrefix ; docs/adr/0003-plugin-scoped-tokens.md ; docs/adr/0012-plugin-token-deny-by-default.md
examples: examples/plugins/* ; Makefile - plugin-zips
-->
