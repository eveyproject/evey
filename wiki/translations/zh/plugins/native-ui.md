---
source_sha: 32a250afc2e596d1919a29567deccd731f0a54987d87c34a4d4e7e91a0db1c2b
reviewed: true
---
# 原生界面（服务器驱动的界面） { #native-interface-server-driven-ui }

插件不带网页也能显示界面。它在某个插槽里声明一个*界面区*，当客户端绘制这个插槽时，服务器就向插件要一份**文档**：一棵用 JSON 写成的小节点树（面板、表格、按钮……）。每个客户端都用自己的组件把文档画出来：网页应用、手机、电视，以及第三方客户端。

这样一份回答就能到达每一块屏幕：

| | 框架（`frontend`） | 原生界面区（`sdui`） |
|---|---|---|
| 插件要带什么 | 一个 JavaScript 模块，加载到沙箱化的框架里 | 什么都不用带：它用 JSON 回答一个事件 |
| 外观 | 插件自己的 | 应用自己的：主题、字体、焦点环 |
| 电视 | 每个小组件一个隐藏的页面引擎，小盒子上很吃力 | 原生视图，和应用其余部分一样用遥控器操作 |
| 第三方客户端 | 需要内嵌浏览器 | 用自己的控件来画 |
| 自由度 | 网页能做的一切 | 只有下面这些节点 |

内容丰富、带动画的小组件用框架；展示信息和少量控件用原生界面区。一个插件可以两种都声明，放在不同的插槽里。

仓库里有两个完整的插件，它们合起来用到了模式里的每一种节点：

- [`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md)：只读面板（`panel`、`statBar`、`kv`、`table`、`text`、`link`）；
- [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md)：可交互的面板（`button` 及其三种动作、观看者的身份、一个后备节点）。

## 声明界面区 { #declare-a-surface }

```yaml title="plugin.yaml"
min_evey_version: "0.1.22"   # 第一个认识 `sdui` 的服务器版本
permissions:
  - api.user                 # 可选：这样请求里会带上观看者是谁
sdui:
  - slot: home.section
  - slot: media.detail.sidebar
```

- 原生界面区需要后端（带 `entrypoint` 的 `kind: plugin`）：文档来自插件的进程。主题不能声明界面区。
- 原生界面区可以填充的插槽是 `home.section`、`home.hero`、`library.sidebar`、`media.detail.sidebar` 和 `sidebar.bottom`。
- 一个插槽只列一次，并且不能同时出现在 `sdui` 和 `frontend` 下。
- 界面不需要 `web_root`，不需要构建步骤，也不需要 `external_fetch`。

界面区和框架一样，需要管理员同意：安装界面会把它列出来，更新新增的界面区要等管理员确认之后，更新才会应用。

## 回答请求 { #answer-the-request }

服务器向插件发送一次 `OnEvent` 调用并等待回答，和元数据请求的做法一样：

| `event_type` | 什么时候 | 回答 |
|---|---|---|
| `sdui.render` | 客户端绘制这个插槽，或者重新加载它 | 文档 |
| `sdui.action` | 观看者按下了动作为 `invoke` 的按钮 | 新文档，画在旧文档的位置上 |

`payload_json` 就是请求：

```json
{
  "slot": "media.detail.sidebar",
  "schema_version": 1,
  "surface": "tv",
  "locale": "fr",
  "context": { "media_id": "0196f0c2-7d3e-7c55-9a41-2f7f6f1f8a10", "library_id": "" },
  "user": { "id": "0196e9aa-10b2-7e0f-8e0b-51c1c1a6f3d2", "profile_id": "0196e9aa-2c44-7b1a-b0d3-9c2f0e1d4a77" },
  "action": { "name": "verdict", "params": { "value": "like" } }
}
```

| 字段 | 含义 |
|---|---|
| `slot` | 正在绘制的插槽。一个插件可以填充好几个。 |
| `schema_version` | 服务器期望收到的模式版本：`1`。 |
| `surface` | 谁在绘制：`web`、`mobile`、`tv` 或 `other`（没有说明的第三方客户端）。它只提示该显示多少内容，绝不是改变格式的理由。 |
| `locale` | 观看者的语言。 |
| `context.media_id` | 屏幕上的影片，在 `media.detail.sidebar` 里有值；其他插槽为空。 |
| `context.library_id` | 屏幕上的媒体库，在 `library.sidebar` 里有值；其他插槽为空。 |
| `user` | 观看者的用户 id 和个人资料 id。只有插件拥有 `api.user` 权限时才会出现。 |
| `action` | 只在 `sdui.action` 里出现：被按下按钮的 `name` 和 `params`。 |

回答是一个事件响应，带 `handled: true`，文档放在 `result_json` 里：

```js
OnEvent(call, callback) {
  if (call.request.event_type !== "sdui.render") return callback(null, { handled: false });
  const request = JSON.parse(call.request.payload_json || "{}");
  const doc = {
    version: 1,
    nodes: [{ type: "panel", title: "Hello", children: [{ type: "text", value: `Drawn on ${request.surface}` }] }],
  };
  callback(null, { handled: true, result_json: JSON.stringify(doc) });
}
```

交换的规则：

- **五秒。** 插槽是在屏幕打开的过程中绘制的。超过五秒，客户端会得知插件没有回答。请用插件手头已有的数据回答，剩下的让一次 `refresh` 带来。
- **没有内容可显示**就回答 `handled: false`，或者一份没有节点的文档：插槽不占任何位置。
- **动作是输入。** 客户端会把文档给按钮的 `name` 和 `params` 发回来，但客户端什么都可能发。请检查名称，检查每个参数，然后回答文档现在的样子。
- **文档只对应一次请求。** 服务器不保存任何文档：每次绘制都会重新请求，不同观看者之间也不做缓存。
- 回答最大 1 MiB。

## 文档 { #the-document }

```json
{
  "version": 1,
  "layout": "stack",
  "refresh": 60,
  "nodes": [ { "type": "text", "value": "Hello" } ]
}
```

| 字段 | 值 | 默认值 |
|---|---|---|
| `version` | `1`。其他版本的文档不会被绘制。 | `1` |
| `layout` | `stack`：节点上下排列。`grid`：有空间时并排（网页）；手机和电视会把它们叠起来。 | `stack` |
| `refresh` | 界面区在屏幕上时，两次自动重新加载之间的秒数，10 到 3600。`0`：不自动加载。 | `0` |
| `nodes` | 节点，从上到下。 | 无 |

服务器会在客户端看到文档之前先校验它，而且是纠正而不是拒绝：错误的值取默认值，过大的值被截断。校验的内容：

- 每个可见的值都是**纯文本**。标记会原样显示；模式里没有 HTML，没有 Markdown，没有图片，也没有颜色；
- 该是文本的地方给了数字，会写成十进制数字；其他任何值都变成空；
- **色调**是 `default`、`accent`、`ok`、`warn`、`muted` 之一。颜色由应用决定；
- **目标**（`to`）是应用里的一个界面：位于 `/home`、`/library`、`/media`、`/player`、`/settings` 或 `/search` 之下的路径，由字母、数字和 `/ . _ ~ -` 组成。URL、查询字符串或 `..` 都不是目标：这时控件会被画成文本，或者被禁用。

## 节点 { #nodes }

### panel { #panel }

带标题的盒子，里面放其他节点。

```json
{ "type": "panel", "title": "Library", "subtitle": "All libraries", "children": [ ] }
```

| 字段 | 值 |
|---|---|
| `title`、`subtitle` | 文本，可选。 |
| `children` | 节点。面板最多嵌套六层；更深的子节点会被丢弃。 |

### text { #text }

一个段落。

```json
{ "type": "text", "value": "Nothing here yet.", "tone": "muted" }
```

### kv { #kv }

带标签的值，每行一个。

```json
{ "type": "kv", "pairs": [ { "k": "Films", "v": "120", "tone": "accent" } ] }
```

### table { #table }

列标题下面的若干行单元格。带 `to` 的行是一个控件：点击、轻触或在遥控器上按 OK 会打开目标。

```json
{
  "type": "table",
  "columns": ["Kind", "Titles"],
  "rows": [ { "cells": ["Films", "120"], "tone": "default", "to": "/library/0196e9ab-55d0-7a3c-93f1-0b6d2a4c8e19" } ]
}
```

| 字段 | 值 |
|---|---|
| `columns` | 最多 12 个标题。 |
| `rows[].cells` | 最多 12 个单元格。 |
| `rows[].tone` | 可选。 |
| `rows[].to` | 可选的目标。 |

### statBar { #statbar }

带标签的进度条，每一条按它自己的最大值的比例填充。

```json
{ "type": "statBar", "items": [ { "label": "Films", "value": 120, "max": 200 } ] }
```

`value` 和 `max` 是数字；`max` 至少为 1，进度条不会画得超过满格。

### link { #link }

一行文字，打开应用里的一个界面。

```json
{ "type": "link", "label": "Open the library", "to": "/library/0196e9ab-55d0-7a3c-93f1-0b6d2a4c8e19", "tone": "accent" }
```

### button { #button }

带动作的控件。

```json
{ "type": "button", "label": "I liked it", "tone": "accent", "action": { "type": "invoke", "name": "verdict", "params": { "value": "like" } } }
```

| 动作 | 效果 |
|---|---|
| `{ "type": "invoke", "name": "...", "params": { } }` | 插件收到 `sdui.action` 并回答新文档。`name` 以字母开头，后面是字母、数字、`.`、`_` 或 `-`，最多 64 个字符。`params` 是一层的文本映射，最多 16 项，名称的格式相同。 |
| `{ "type": "refresh" }` | 客户端重新请求文档（`sdui.render`）。 |
| `{ "type": "navigate", "to": "/search" }` | 客户端打开它自己的一个界面。插件不会收到任何通知。 |

没有动作或者动作无法理解的按钮会被画成禁用状态。一次 `invoke` 还在路上的时候，界面区里的按钮都暂时不可用。

## 限制 { #limits }

| 项目 | 限制 |
|---|---|
| 一份文档里的节点 | 250 |
| 面板嵌套 | 6 层 |
| 文本 | 每个值 500 个字符 |
| 子节点、键值对、行、条目 | 每个节点 100 个 |
| 列数、每行单元格数 | 12 |
| 一次 `invoke` 的参数 | 16 |
| `refresh` | 10 到 3600 秒 |

超过限制时，文档会被截断，而不是被拒绝。

## 版本和较旧的客户端 { #versions-and-older-clients }

模式只增不减。在版本 1 之内，更新的服务器和更新的应用认识的节点类型和字段可能比本页列出的更多，而每个客户端对它不认识的东西都遵循同样的规则：

- **不认识的字段**会被忽略；
- `tone` 或 `layout` 的**不认识的值**取默认值；
- **不认识的动作**让它的按钮保持禁用；
- **不认识的节点类型**如果带有 `fallback`，就用它来代替，否则被丢弃。

插件靠 `fallback` 使用较新的节点，同时不会在较旧的客户端上留下空洞：

```json
{ "type": "gauge", "value": 2, "max": 2, "fallback": { "type": "text", "value": "Score: 2 / 2" } }
```

认识 `gauge` 的客户端会把它画出来；其他客户端画那段文本。后备节点自己也可以带后备节点。

较旧的客户端无法承受的改动才会成为版本 2。请求里的 `schema_version` 说明服务器期望哪个版本；请按那个版本回答。声明了其他版本的文档会被服务器拒绝，也不会被任何客户端绘制。

## 在各种屏幕上 { #on-each-screen }

- **网页**：`grid` 布局把面板并排放置。链接和行是真正的链接（需要时可以在新标签页里打开）。
- **手机**：节点上下堆叠，控件是触摸目标，屏幕阅读器会读出每个控件的标签。
- **电视**：节点上下堆叠。每个链接、每个可导航的行和每个按钮都是遥控器的一个停靠点，顺序与文档一致；没有控件的文档完全不占焦点。控件要少，标签要短。`/media`、`/library` 和 `/player` 之下的目标，以及 `/home`、`/search`、`/settings`，会打开对应的界面；更深的设置路径在电视上哪里也去不了。
- 面向电视浏览器的网页应用只绘制框架：只声明了原生界面区的插件在那里什么都不显示。

## 测试 { #test-it }

两个示例里的 `surface.js` 都用普通数据构建文档，没有任何依赖，所以不需要服务器就能在任意测试运行器里运行。想看服务器怎么处理一份文档，就安装插件，然后看客户端收到了什么：

```bash
curl -s "$SERVER/api/v1/plugins/$PLUGIN_ID/sdui/home.section" -H "Authorization: Bearer $TOKEN" | jq
```

[一致性向量](../api/native-ui-client.md#conformance-vectors)逐条列出了校验对一份文档做的处理。

<!-- sources
manifest: internal/domain/plugin/model.go - PluginManifest.Sdui, validateSdui, SlotNames ; internal/domain/plugin/slots.go - SduiSlots ; internal/domain/plugin/sdui_manifest_test.go
consent: internal/app/plugin/permissions.go - DiffSlots ; internal/app/plugin/sdui_escalation_internal_test.go
events, payload, timeout: internal/app/plugin/sdui_surface.go - SduiRenderEvent, SduiActionEvent, sduiPayload, sduiAskTimeout ; internal/app/plugin/sdui_surface_test.go
schema, limits, validation: internal/domain/sdui/sdui.go - Sanitize, SafePath, NodeTypes ; frontend/packages/client/src/sdui/schema.ts - sanitizeSduiDocument ; frontend/packages/client/src/sdui/conformance.json
renderers: frontend/apps/web/src/features/sdui/SduiRenderer.tsx ; frontend/packages/client/src/native/SduiView.tsx ; frontend/apps/tv/src/features/sdui/SduiSurface.tsx - tvSduiNavTarget ; frontend/apps/mobile/src/features/sdui/SduiSurface.tsx
examples: frontend/packages/client/src/sdui/examplePlugins.test.ts
decision: docs/adr/0021-plugins-on-tv.md
-->
