---
source_sha: be54388cf2e9c3521e5121bb0517534de8fd019074cb36d6fc5217798f3c25f3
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
      "sdui": [ { "slot": "home.section" }, { "slot": "library.sidebar" } ],
      "held": { "frontend": [], "sdui": [] }
    }
  ]
}
```

列表里是已启用的插件。`sdui` 列出插件用原生界面区填充的插槽；它始终是一个数组。`frontend` 列出的是给沙箱化框架用的网页模块：没有内嵌浏览器的客户端会忽略它。

一个插件可以把同一个插槽同时做成网页模块和原生界面区。这时列表只把这个插槽列一次，列在要绘制的那一类下面：选了原生界面区（由插件作者或管理员选择）就在 `sdui` 里，选了网页模块就在 `frontend` 里。没被选中的那一半在 `held` 下面，同样是这两个数组。只画原生界面区的客户端读取 `sdui` 和 `held.sdui`：这样即使选的是网页模块，它也能显示插件的界面区。两种都能画的客户端读取 `sdui` 和 `frontend`，忽略 `held`。

插槽是应用里的一个位置：

| 插槽 | 画在哪里 | 要发送的上下文 |
|---|---|---|
| `home.section` | 主屏幕的一个分区 | 无 |
| `home.hero` | 主屏幕的顶部 | 无 |
| `library.sidebar` | 媒体库内容的旁边或下面 | `libraryId` |
| `media.detail.sidebar` | 电影、电视剧或剧集的页面上 | `mediaId` |
| `sidebar.bottom` | 主导航的底部 | 无 |
| `settings.user.appearance` | 已登录个人资料的设置里，插件自己的页面 | 无 |
| `admin.plugin.config` | 管理后台里插件自己的面板，取代自动生成的设置表单。仅限管理员：其他任何人都会得到 `404`。 | 无 |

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

### 3. 发送动作 { #3-send-an-action }

针对动作为 `invoke` 的按钮、选项或输入框：

```http
POST /api/v1/plugins/{id}/sdui/{slot}/actions?surface=tv&version=1&mediaId={mediaId}
Content-Type: application/json

{ "name": "verdict", "params": { "value": "like" } }
```

把控件动作里的 `name` 和 `params` 原样发送，查询参数与获取文档时相同。`input` 会多加一个参数：观看者输入的文本，放在输入框的 `name` 之下。它绝不会替换动作已有的参数，整个映射也不会超过 16 项。

```json
{ "name": "search", "params": { "q": "Springfield" } }
```

回答是界面区的新文档，格式相同：把它画在旧文档的位置上。请求体最大 16 KiB。

### 4. 获取图片 { #4-fetch-a-picture }

`image` 和 `video` 用路径 `src` 指明插件的一个文件：

```http
GET /api/v1/plugins/{id}/assets/{src}?v={rev}
Authorization: Bearer <accessToken>
```

用插件的 id 和节点的 `src` 拼出地址，路径的每一段都要做百分号编码；节点的 `rev` 不为空时，加上 `?v={rev}`。`src` 永远不是地址：图片没有别的来源可取，客户端也绝不去访问文档里出现的地址。

- 获取文件需要会话令牌，放在请求头里。无法发送请求头的播放器或图片视图可以用 `?token=` 传递令牌；请优先使用请求头，因为地址会留在日志里。
- 回答带有 `ETag`，并支持 `Range`。**请保留下载过的内容**，以地址（包括 `rev`）作为键：文档在重新加载时或动作之后再次指明同一个文件，不得重新下载。新的 `rev` 就是新的文件。
- 图片是最大 2 MiB 的 PNG、JPEG 或 WebP；视频是最大 3 MiB 的 H.264 MP4。服务器在提供文档之前已经检查过两者。
- `404`：文件已不存在（插件已更新）。把节点画成空的，并重新获取文档。

### 状态码 { #statuses }

| 状态码 | 含义 | 该怎么做 |
|---|---|---|
| `200` | 文档。 | 绘制它。 |
| `400` | 请求格式有误。如果带有 `{"message": "unsupported schema version", "supported": [1]}`：服务器不支持发来的 `version`。 | 不要重试。什么都不画。 |
| `401` | 会话令牌缺失或已过期。 | 刷新令牌，重试一次。 |
| `404` | 没有这个界面区：插件已不存在、被停用、已停止，或者不再填充这个插槽。当已登录用户无权打开请求中的 `mediaId` 或 `libraryId` 时，以及非管理员用户请求名称以 `admin.` 开头的插槽时，也会得到同样的回答，因此这些情况无法区分。 | 移除这个界面区；重新获取插件列表。 |
| `429` | 请求过多。 | 等一等再做下一次获取。 |
| `502` | 插件回答的文档服务器无法提供。 | 显示一行简短的“无法加载”；稍后重试。 |
| `504` | 插件五秒内没有回答。 | 同上。 |

回答永远不可缓存（`Cache-Control: no-store`）：文档因观看者而异。请把文档以及您存下的任何图片，都保存在获取它时所用的账户和个人资料之下；如果发出请求的观看者此后已经离开，就丢弃这次请求的回答：给一个个人资料看过的内容，绝不能被下一个个人资料看到。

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

版本 1 有十二种节点类型。它们的字段在[节点参考](../plugins/native-ui.md#nodes)里说明；服务器送出的形式如下：

| `type` | 字段 |
|---|---|
| `panel` | `title`、`subtitle`：文本。`children`：节点。 |
| `text` | `value`：文本。`tone`。`size`：`sm`、`md`、`lg` 或 `xl`。`weight`：`regular` 或 `bold`。 |
| `kv` | `pairs`：`{k, v, tone}` 的列表。 |
| `table` | `columns`：文本的列表。`rows`：`{cells, tone, to}` 的列表。 |
| `statBar` | `items`：`{label, value, max}` 的列表；都是数字，`max` 至少为 1。 |
| `link` | `label`：文本。`to`：目标。`tone`。 |
| `button` | `label`：文本。`tone`。`action`：一个动作或 `null`。 |
| `image` | `src`：图片的路径。`alt`：文本。`fit`：`contain` 或 `cover`。`size`：`auto`、`sm`、`md`、`lg` 或 `fill`。`rev`。 |
| `video` | `src`：图片的路径，一个 MP4。`poster`：图片的路径或为空。`alt`：文本。`rev`。 |
| `overlay` | `src`：图片的路径，一个 MP4。`blend`：`screen`。`rev`。 |
| `layers` | `ratio`：`16:9`、`21:9`、`32:9`、`4:3`、`3:1` 或 `1:1`。`layers`：`{anchor, child}` 的列表，`child` 是一个节点。共用一个锚点的图层按顺序上下排列。 |
| `input` | `name`、`label`、`placeholder`、`value`、`submit`：文本。`action`：一个 `invoke` 动作或 `null`。 |
| `options` | `label`：文本。`items`：`{label, detail, selected, action}` 的列表。 |

- **文本**是最多 500 个字符的纯文本。绝不要把它当作标记来解释。
- **`tone`** 是 `default`、`accent`、`ok`、`warn` 或 `muted`。请把每一种对应到您主题里的一种颜色。模式本身不带任何颜色。
- **目标**（`to`）要么为空，要么是应用里的一条路径：`/home`、`/search`、`/settings` 及其下的路径，`/library/{id}`、`/media/{id}`、`/player/{id}`。请把它对应到您自己显示该内容的界面。它永远不是 URL。
- **图片的路径**（`src`、`poster`）是一条相对路径，由若干名称组成，名称由字母、数字和 `. _ -` 构成，以 `.png`、`.jpg`、`.jpeg`、`.webp` 结尾，视频则以 `.mp4` 结尾。它永远不是 URL。**`rev`** 要么为空，要么是由同样的字符组成的简短标记。
- **锚点**是 `fill`、`top-start`、`top`、`top-end`、`start`、`center`、`end`、`bottom-start`、`bottom` 或 `bottom-end`。
- **动作**是 `{"type": "navigate", "to": "..."}`、`{"type": "refresh"}` 或 `{"type": "invoke", "name": "...", "params": {...}}`，其中 `params` 是文本到文本的映射。

## 渲染规则 { #rendering-rules }

1. **按顺序绘制节点**，用您自己的控件和主题。面板是一个带标题的分组；`statBar` 的一项是一条填充到 `value / max` 的进度条，范围限制在空和满之间。
2. **控件。** 有目标的 `link`、有目标的表格行和有动作的 `button` 都是控件：可以获得焦点，通过轻触、点击或遥控器上的 OK 触发。`to` 为空的 `link` 或行是普通文本，`action` 为 `null` 的 `button` 画成禁用状态。在电视上，请让每个控件成为一个焦点停靠点，顺序与文档一致；没有控件的文档不要给任何焦点停靠点。电视上的页面通常只滚动到获得焦点的控件：当 `layers` 画框里的控件获得焦点时，如果整个画框放得下，就把它完整地带到屏幕上。
3. **导航。** 遇到 `link`、行或 `navigate` 动作时，打开您的应用里对应目标的界面。如果您的应用没有对应的界面，就什么都不做。
4. **`refresh` 动作。** 重新获取文档。
5. **`invoke` 动作。** 把它发送出去，在回答到达之前让界面区的控件暂时不可用，然后绘制回答里的文档。按一次只发送一个动作：第一次得到回答之前，忽略第二次按下。动作的回答就是最新的文档：它到达时仍在路上的刷新，不论是在动作之前发出的还是在动作执行期间发出的，带回的都是更旧的文档，所以请丢弃那次刷新的回答。动作大约十五秒后仍没有回答就放弃，并让控件恢复可用。出错时保留屏幕上现有的文档，并用简短的一行告诉观看者这次操作没有成功。
6. **自动重新加载。** 界面区可见并且 `refresh` 不为 `0` 时，每隔 `refresh` 秒重新获取一次。界面区离开屏幕后就停止。下一份文档加载期间，让当前文档留在屏幕上；焦点所在的控件如果还在，就让焦点留在原处。
7. **失败。** 加载失败的界面区只占简短的一行，或者什么都不显示；它绝不能挡住所在的界面。刷新失败时，让最后一份文档留在屏幕上，并用简短的一行说明它不是最新的。遇到 `429`、`502`、`504` 或者没有回答时，分别在 2 秒、5 秒和 15 秒后再问，之后的间隔不要短于 30 秒：被置于休眠的插件会被请求唤醒，几秒钟后就能回答。遇到 `400`、`403` 或 `404` 时，什么都不画，什么都不说，也不要定时再问：等界面区列表发生变化或者屏幕再次打开时再问。
8. **`text` 的字号。** `sm`、`md`、`lg`、`xl` 是您自己的字号阶梯上的四档，`md` 是您的正文字号。
9. **`image`。** `sm`、`md`、`lg` 按您自己选定的大小绘制文件；`fill` 占满容器的宽度；`auto` 是图片在容器内的原始大小。`alt` 是无障碍名称；`alt` 为空表示装饰，对屏幕阅读器隐藏。
10. **`layers`。** 一个与界面区同宽、按给定 `ratio` 成形的画框：在 `grid` 里它独占一行，它前后的节点分享其他各行。按顺序绘制各层，第一层在最下面。`fill` 盖满画框；其他每个锚点都把子节点放在对应的角、边或中心，留出您自己选定的边距，`start` 和 `end` 跟随阅读方向。层里的文字是在图片上阅读的：不论您的主题如何，都把它画成浅色，并加上阴影或遮罩；文档要求的色调请保留。画框的内容要按它的形状裁剪。
11. **`video`。** 它是背景，绝不是播放器：
    - **静音**、**循环**播放，**不带控制条**，缩放到盖满它的盒子；它不是焦点停靠点，也绝不进入全屏或画中画；
    - 一份文档最多带一个。**只有当它的界面区可见时才下载**（在屏幕上，并且所在的屏幕位于前台），文档没有指明的东西一概不下载：不要预先加载其他状态的视频；
    - **保留文件**（[获取图片](#4-fetch-a-picture)里的规则）：重新加载时如果指明的是同一个视频，必须复用它；
    - 第一帧出现之前显示 `poster`，视频不播放的时候也用它代替视频；
    - 界面区离开屏幕或者另一个屏幕来到前台时，停止播放并**释放它的解码器**；
    - 在只有一个硬件视频解码器的设备上（大多数电视），请在您的播放器打开影片**之前**释放它，影片播放期间也不要启动背景视频。官方电视应用从播放器界面打开的那一刻起，直到它关闭为止，会暂停所有背景视频；
    - 不播放视频的客户端把 `poster` 画成图片，或者什么都不画。
    - **`overlay`** 是第二段循环，以 `screen` 混合方式画在它之前的图层上面（黑色消失，亮光叠加），裁剪到画框之内，不与画框外的任何东西混合。像 `video` 一样播放和释放它，但没有海报图；在 `layers` 画框之外，或者在不会混合的客户端里，什么都不画。一个文档最多带一个。
12. **`input`。** 一个单行文本框，带有它的 `label`、`placeholder` 和初始 `value`，限制为 100 个字符；`submit` 不为空时，还有一个以它为标签的按钮。提交（按下按钮，或者键盘自己的按键）会发送 `action`，输入的文本加在它的 `params` 里，放在 `name` 之下。`action` 为 `null` 时，文本框画成禁用状态。新文档到达并带有另一个 `value` 时，显示新的那个。在电视上，文本框是一个焦点停靠点：按 OK 打开屏幕键盘，提交按钮是下一个停靠点。
13. **`options`。** 一个从中选定一行的列表：把 `label` 画成它的标题，每一项画成一行，`detail` 放在它的下面或旁边，并标出 `selected` 为 true 的项。每个带动作的项都是一个控件（在电视上是一个焦点停靠点）；选中它就执行动作。对屏幕阅读器，请把它呈现为一个单选组。

## 不认识的类型、字段和版本 { #unknown-types-fields-and-versions }

只要客户端遵循下面这些规则，模式的增长就不会让它出问题。这些规则对所有客户端都一样，服务器也会执行它们，所以客户端通常不会收到它不认识的东西。但客户端仍然必须执行这些规则：客户端可能比它连接的服务器旧。

| 客户端遇到的情况 | 它的做法 |
|---|---|
| 不认识的字段 | 忽略。 |
| 不认识的 `tone` 或 `layout` | 使用 `default`、`stack`。 |
| 不认识的 `size`、`fit`、`ratio` 或 `anchor` | 使用默认值：`md`（文本）或 `auto`（图片）、`contain`、`16:9`、`center`。 |
| 不认识的动作 `type` | 把控件画成禁用状态。 |
| 不认识的节点 `type`，带有 `fallback` 字段 | 改为绘制 `fallback` 节点（它自己也可能不被认识，并带有后备节点）。 |
| 不认识的节点 `type`，没有 `fallback` | 跳过这个节点。它的兄弟节点照常绘制。 |
| 文档的 `version` 不是它能绘制的版本 | 这个界面区什么都不画。 |
| 列出 `supported` 版本的 `400` | 在这台服务器上，这个界面区什么都不画。 |

服务器只会提供 `version` 里要求的那个版本。支持多个版本的更新的服务器，对要求 `version=1` 的客户端仍然按版本 1 回答。

版本 1 已经这样增长过一次：`image`、`video`、`overlay`、`layers`、`input`、`options` 以及文本的 `size`，都是在它首次发布之后加入的。按最初七种节点类型编写的客户端会绘制它们的 `fallback`，或者跳过它们，结果依然正确。

## 一致性向量 { #conformance-vectors }

[`conformance.json`](https://github.com/eveyproject/evey/blob/master/frontend/packages/client/src/sdui/conformance.json) 把本页的规则写成了数据：一个 `{name, input, output}` 的列表，其中 `output` 正是校验 `input` 必须得到的结果。服务器和官方应用都在测试里重放这个文件，它们因此保持一致。

自己校验文档的客户端（建议这样做：这能让较旧的客户端在面对较新的服务器时保持安全）可以重放同一个文件。信任服务器校验的客户端可以把每个 `output` 当作渲染用的测试数据：它们合起来包含了每种节点类型、每种动作和每个默认值。

三个参考插件会产生可用于开发的真实文档，合起来用到了每一种节点类型：[`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md)（只读）、[`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md)（按钮、一个后备节点）和 [`sdui-weather`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-weather/README.md)（图层后面的视频、图片、文本框和选项列表）。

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

# 在个人资料的设置里，名为 "q" 的输入框中输入的内容。
curl -s -X POST "$SERVER/api/v1/plugins/$PLUGIN/sdui/settings.user.appearance/actions?surface=tv&version=1" \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"name": "search", "params": {"q": "Springfield"}}' | jq

# 文档指明的视频，保存到磁盘。
curl -s "$SERVER/api/v1/plugins/$PLUGIN/assets/sky/clear-day.mp4" -H "$AUTH" -o clear-day.mp4
```

<!-- sources
routes, query, statuses: internal/adapters/driving/http/plugin_sdui_handler.go - registerPluginSduiRoutes, pluginSduiRequest, writePluginSdui ; internal/adapters/driving/http/plugin_sdui_handler_test.go
admin slots: internal/domain/plugin/slots.go - IsAdminSlot ; internal/adapters/driving/http/plugin_sdui_handler_test.go - TestPluginSdui_AdminSlot
pictures: internal/adapters/driving/http/plugin_asset_handler.go - handlePluginAsset ; internal/domain/sdui/sdui.go - SafeAsset ; internal/app/plugin/sdui_assets.go ; frontend/packages/client/src/sdui/schema.ts - sduiAssetPath
video on first-party clients: frontend/apps/web/src/features/sdui/sduiAssets.ts ; frontend/apps/tv/src/features/sdui/SduiVideo.tsx ; frontend/apps/mobile/src/features/sdui/SduiVideo.tsx ; frontend/packages/client/src/sdui/videoGate.ts ; frontend/apps/tv/app/(auth)/player/[id].tsx - holdSduiVideos
typed values: frontend/packages/client/src/sdui/useSduiSurface.ts - withTypedValues
plugin list: internal/adapters/driving/http/plugin_public_handler.go - publicPlugin
service: internal/app/plugin/sdui_surface.go - Render, Invoke, ErrSduiNotFound, ErrSduiNoAnswer, ErrSduiBadAnswer
schema and rules: internal/domain/sdui/sdui.go - Sanitize, SupportedVersion ; frontend/packages/client/src/sdui/schema.ts ; frontend/packages/client/src/sdui/conformance.json
first-party client behaviour: frontend/packages/client/src/sdui/useSduiSurface.ts - useSduiSurface, sduiViewer, sduiRetryDelay, SDUI_ERROR_BACKOFF_MS, SDUI_ERROR_RETRY_MS, SDUI_REQUEST_TIMEOUT_MS ; frontend/apps/web/src/features/sdui/sduiAssets.ts - useSduiAsset ; frontend/packages/client/src/native/SduiView.tsx
rate limit: cmd/evey/http.go - pluginSduiRL
-->
