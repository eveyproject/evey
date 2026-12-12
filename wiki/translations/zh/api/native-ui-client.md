---
source_sha: 04cd7d2456c20c24af05a0fee7d01a8c706679b1c8ab975c90f2ec2b6844453e
reviewed: true
---
# 在客户端里渲染插件界面 { #rendering-plugin-interfaces-in-a-client }

本页写给为 Evey 服务器编写客户端的人（用其他技术写的手机或电视应用、桌面客户端），并且希望插件也能出现在自己的客户端里。插件可以把界面描述成数据，也就是一份由节点组成的**文档**，而不是带一个网页。客户端通过 HTTP 取得文档，再用自己的控件把它画出来：不需要内嵌浏览器，也不需要运行 JavaScript。

官方应用做的正是本页描述的事情。同一份约定在插件作者眼里的样子，见[原生界面](../plugins/native-ui.md)，那里还有每种节点的参考说明。

## 调用 { #the-calls }

所有调用都要带上已登录用户的会话令牌，`Authorization: Bearer <accessToken>`，获取方式见[编写播放客户端](playback-client.md#1-sign-in)。这些路由不接受 API 密钥。

### 1. 找到界面区 { #1-find-the-surfaces }

```http
GET /api/v1/plugins
```

```json
{
  "plugins": [
    {
      "id": "0196f1d3-8a44-7f0e-b6a1-3c5d7e9f1b20",
      "name": "sdui-library-stats",
      "version": "1.0.0",
      "kind": "plugin",
      "webRoot": "",
      "frontend": [],
      "externalFetch": [],
      "hostPermissions": [],
      "sdui": [ { "slot": "home.section" }, { "slot": "library.sidebar" } ]
    }
  ]
}
```

列表里是已启用的插件。`sdui` 列出插件用原生界面区填充的插槽；它始终是一个数组。`frontend` 列出的是给沙箱化框架用的网页模块：没有内嵌浏览器的客户端会忽略它。

插槽是应用里的一个位置：

| 插槽 | 画在哪里 | 要发送的上下文 |
|---|---|---|
| `home.section` | 主屏幕的一个分区 | 无 |
| `home.hero` | 主屏幕的顶部 | 无 |
| `library.sidebar` | 媒体库内容的旁边或下面 | `libraryId` |
| `media.detail.sidebar` | 电影、电视剧或剧集的页面上 | `mediaId` |
| `sidebar.bottom` | 主导航的底部 | 无 |

您的应用里有位置的插槽就画，没有的就跳过。应用回到前台时请重新获取列表：应用运行期间，插件可能被安装、更新或停用。

### 2. 获取界面区的文档 { #2-fetch-a-surfaces-document }

```http
GET /api/v1/plugins/{id}/sdui/{slot}?surface=tv&version=1&mediaId={mediaId}
```

| 查询参数 | 值 |
|---|---|
| `surface` | `web`、`mobile`、`tv` 或 `other`（默认值）。作为提示传给插件。 |
| `version` | 客户端能绘制的模式版本：`1`。请带上它。 |
| `mediaId` | 屏幕上的条目，用于 `media.detail.sidebar`。 |
| `libraryId` | 屏幕上的媒体库，用于 `library.sidebar`。 |

```json
{
  "version": 1,
  "layout": "grid",
  "refresh": 300,
  "nodes": [
    {
      "type": "panel",
      "title": "Library at a glance",
      "subtitle": "All libraries",
      "children": [
        { "type": "kv", "pairs": [ { "k": "Titles in all", "v": "100", "tone": "accent" } ] },
        { "type": "statBar", "items": [ { "label": "Films", "value": 30, "max": 100 } ] },
        { "type": "text", "value": "Counted when this panel was drawn.", "tone": "muted" }
      ]
    },
    {
      "type": "panel",
      "title": "Share of the titles",
      "subtitle": "",
      "children": [
        { "type": "table", "columns": ["Kind", "Titles", "%"], "rows": [ { "cells": ["Films", "30", "30 %"], "tone": "default", "to": "" } ] },
        { "type": "link", "label": "Search the library", "to": "/search", "tone": "accent" }
      ]
    }
  ]
}
```

服务器已经校验过文档：每个节点的每个字段都在，类型正确，默认值也已填好。没有节点的文档表示插件没有内容可显示：不要给这个插槽留位置。

### 3. 发送被按下的按钮 { #3-send-a-pressed-button }

只针对动作为 `invoke` 的按钮：

```http
POST /api/v1/plugins/{id}/sdui/{slot}/actions?surface=tv&version=1&mediaId={mediaId}
Content-Type: application/json

{ "name": "verdict", "params": { "value": "like" } }
```

把按钮动作里的 `name` 和 `params` 原样发送，查询参数与获取文档时相同。回答是界面区的新文档，格式相同：把它画在旧文档的位置上。请求体最大 16 KiB。

### 状态码 { #statuses }

| 状态码 | 含义 | 该怎么做 |
|---|---|---|
| `200` | 文档。 | 绘制它。 |
| `400` | 请求格式有误。如果带有 `{"message": "unsupported schema version", "supported": [1]}`：服务器不支持发来的 `version`。 | 不要重试。什么都不画。 |
| `401` | 会话令牌缺失或已过期。 | 刷新令牌，重试一次。 |
| `404` | 没有这个界面区：插件已不存在、被停用、已停止，或者不再填充这个插槽。 | 移除这个界面区；重新获取插件列表。 |
| `429` | 请求过多。 | 等一等再做下一次获取。 |
| `502` | 插件回答的文档服务器无法提供。 | 显示一行简短的“无法加载”；稍后重试。 |
| `504` | 插件五秒内没有回答。 | 同上。 |

回答永远不可缓存（`Cache-Control: no-store`）：文档因观看者而异。

## 文档 { #the-document }

```json
{ "version": 1, "layout": "stack", "refresh": 0, "nodes": [] }
```

| 字段 | 值 |
|---|---|
| `version` | `1`。 |
| `layout` | `stack`（节点上下排列）或 `grid`（屏幕够宽时并排；上下堆叠始终是正确的渲染方式）。 |
| `refresh` | 界面区可见时，两次自动重新加载之间的秒数，`0` 表示不加载，否则为 `10` 到 `3600`。 |
| `nodes` | 要绘制的节点，按顺序。 |

版本 1 有七种节点类型。它们的字段在[节点参考](../plugins/native-ui.md#nodes)里说明；服务器送出的形式如下：

| `type` | 字段 |
|---|---|
| `panel` | `title`、`subtitle`：文本。`children`：节点。 |
| `text` | `value`：文本。`tone`。 |
| `kv` | `pairs`：`{k, v, tone}` 的列表。 |
| `table` | `columns`：文本的列表。`rows`：`{cells, tone, to}` 的列表。 |
| `statBar` | `items`：`{label, value, max}` 的列表；都是数字，`max` 至少为 1。 |
| `link` | `label`：文本。`to`：目标。`tone`。 |
| `button` | `label`：文本。`tone`。`action`：一个动作或 `null`。 |

- **文本**是最多 500 个字符的纯文本。绝不要把它当作标记来解释。
- **`tone`** 是 `default`、`accent`、`ok`、`warn` 或 `muted`。请把每一种对应到您主题里的一种颜色。模式本身不带任何颜色。
- **目标**（`to`）要么为空，要么是应用里的一条路径：`/home`、`/search`、`/settings` 及其下的路径，`/library/{id}`、`/media/{id}`、`/player/{id}`。请把它对应到您自己显示该内容的界面。它永远不是 URL。
- **动作**是 `{"type": "navigate", "to": "..."}`、`{"type": "refresh"}` 或 `{"type": "invoke", "name": "...", "params": {...}}`，其中 `params` 是文本到文本的映射。

## 渲染规则 { #rendering-rules }

1. **按顺序绘制节点**，用您自己的控件和主题。面板是一个带标题的分组；`statBar` 的一项是一条填充到 `value / max` 的进度条，范围限制在空和满之间。
2. **控件。** 有目标的 `link`、有目标的表格行和有动作的 `button` 都是控件：可以获得焦点，通过轻触、点击或遥控器上的 OK 触发。`to` 为空的 `link` 或行是普通文本，`action` 为 `null` 的 `button` 画成禁用状态。在电视上，请让每个控件成为一个焦点停靠点，顺序与文档一致；没有控件的文档不要给任何焦点停靠点。
3. **导航。** 遇到 `link`、行或 `navigate` 动作时，打开您的应用里对应目标的界面。如果您的应用没有对应的界面，就什么都不做。
4. **`refresh` 动作。** 重新获取文档。
5. **`invoke` 动作。** 把它发送出去，在回答到达之前让界面区的按钮暂时不可用，然后绘制回答里的文档。出错时保留屏幕上现有的文档。
6. **自动重新加载。** 界面区可见并且 `refresh` 不为 `0` 时，每隔 `refresh` 秒重新获取一次。界面区离开屏幕后就停止。下一份文档加载期间，让当前文档留在屏幕上；焦点所在的控件如果还在，就让焦点留在原处。
7. **失败。** 加载失败的界面区只占简短的一行，或者什么都不显示；它绝不能挡住所在的界面。重试的间隔不要短于 30 秒。

## 不认识的类型、字段和版本 { #unknown-types-fields-and-versions }

只要客户端遵循下面这些规则，模式的增长就不会让它出问题。这些规则对所有客户端都一样，服务器也会执行它们，所以客户端通常不会收到它不认识的东西。但客户端仍然必须执行这些规则：客户端可能比它连接的服务器旧。

| 客户端遇到的情况 | 它的做法 |
|---|---|
| 不认识的字段 | 忽略。 |
| 不认识的 `tone` 或 `layout` | 使用 `default`、`stack`。 |
| 不认识的动作 `type` | 把按钮画成禁用状态。 |
| 不认识的节点 `type`，带有 `fallback` 字段 | 改为绘制 `fallback` 节点（它自己也可能不被认识，并带有后备节点）。 |
| 不认识的节点 `type`，没有 `fallback` | 跳过这个节点。它的兄弟节点照常绘制。 |
| 文档的 `version` 不是它能绘制的版本 | 这个界面区什么都不画。 |
| 列出 `supported` 版本的 `400` | 在这台服务器上，这个界面区什么都不画。 |

服务器只会提供 `version` 里要求的那个版本。支持多个版本的更新的服务器，对要求 `version=1` 的客户端仍然按版本 1 回答。

## 一致性向量 { #conformance-vectors }

[`conformance.json`](https://github.com/eveyproject/evey/blob/master/frontend/packages/client/src/sdui/conformance.json) 把本页的规则写成了数据：一个 `{name, input, output}` 的列表，其中 `output` 正是校验 `input` 必须得到的结果。服务器和官方应用都在测试里重放这个文件，它们因此保持一致。

自己校验文档的客户端（建议这样做：这能让较旧的客户端在面对较新的服务器时保持安全）可以重放同一个文件。信任服务器校验的客户端可以把每个 `output` 当作渲染用的测试数据：它们合起来包含了每种节点类型、每种动作和每个默认值。

两个参考插件会产生可用于开发的真实文档，合起来用到了每一种节点类型：[`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md)（只读）和 [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md)（按钮、一个后备节点）。

## 完整示例 { #a-complete-example }

```bash
SERVER=https://evey.example.com
AUTH="Authorization: Bearer $TOKEN"

# 主屏幕上的界面区。
curl -s "$SERVER/api/v1/plugins" -H "$AUTH" \
  | jq -r '.plugins[] | select(any(.sdui[]; .slot == "home.section")) | .id'

# 以电视的身份获取一个界面区的文档。
curl -s "$SERVER/api/v1/plugins/$PLUGIN/sdui/home.section?surface=tv&version=1" -H "$AUTH" | jq

# 在影片页面上按下一个按钮。
curl -s -X POST "$SERVER/api/v1/plugins/$PLUGIN/sdui/media.detail.sidebar/actions?surface=tv&version=1&mediaId=$MEDIA" \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"name": "verdict", "params": {"value": "like"}}' | jq
```

<!-- sources
routes, query, statuses: internal/adapters/driving/http/plugin_sdui_handler.go - registerPluginSduiRoutes, pluginSduiRequest, writePluginSdui ; internal/adapters/driving/http/plugin_sdui_handler_test.go
plugin list: internal/adapters/driving/http/plugin_public_handler.go - publicPlugin
service: internal/app/plugin/sdui_surface.go - Render, Invoke, ErrSduiNotFound, ErrSduiNoAnswer, ErrSduiBadAnswer
schema and rules: internal/domain/sdui/sdui.go - Sanitize, SupportedVersion ; frontend/packages/client/src/sdui/schema.ts ; frontend/packages/client/src/sdui/conformance.json
first-party client behaviour: frontend/packages/client/src/sdui/useSduiSurface.ts - useSduiSurface, SDUI_ERROR_RETRY_MS ; frontend/packages/client/src/native/SduiView.tsx
rate limit: cmd/evey/http.go - pluginSduiRL
-->
