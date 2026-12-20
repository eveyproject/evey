---
source_sha: 4e7639fac4ca74f58b243bc6d7182e1ca72933a3c19d06d250107b8908a91154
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

展示信息、图片和少量控件用原生界面区，电视上也一样；下面这些节点画不出来的东西用框架。一个插件可以两种都声明，放在不同的插槽里，或者[放在同一个插槽里](#both-in-one-slot)。

仓库里有三个完整的插件，它们合起来用到了模式里的每一种节点：

- [`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md)：只读面板（`panel`、`statBar`、`kv`、`table`、`text`、`link`）；
- [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md)：可交互的面板（`button` 及其三种动作、观看者的身份、一个后备节点）；
- [`sdui-weather`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-weather/README.md)：图片和输入（`layers`、`video`、`overlay`、`image`、`input`、`options`），出现在主屏幕、每个个人资料的设置和管理后台里。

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
- 原生界面区可以填充的插槽是 `home.section`、`home.hero`、`library.sidebar`、`media.detail.sidebar`、`sidebar.bottom`、`settings.user.appearance`（插件在每个个人资料的设置里的页面）和 `admin.plugin.config`（插件在管理后台里自己的面板，[只为管理员绘制](#administration-surfaces)）。
- 一个插槽在 `sdui` 下只列一次。它也可以同时列在 `frontend` 下：见[同一个插槽两种都声明](#both-in-one-slot)。
- 界面不需要构建步骤，也不需要 `external_fetch`。只有文档里要显示[图片](#pictures)的插件才需要 `web_root`：图片就是从这个文件夹提供的。

界面区和框架一样，需要管理员同意：安装界面会把它列出来，更新新增的界面区要等管理员确认之后，更新才会应用。

## 同一个插槽两种都声明 { #both-in-one-slot }

一个插件可以用两种方式填充同一个插槽：`frontend` 下的网页模块和 `sdui` 下的原生界面区。两者只画其中一个，不会同时画。

```yaml title="plugin.yaml"
min_evey_version: "0.1.24"   # 第一个接受两种方式声明同一插槽的服务器版本
web_root: dist
preferred_ui: native         # 或 webview，或 auto
frontend:
  - slot: home.section
    src: dist/home.js
sdui:
  - slot: home.section
```

- `preferred_ui` 是作者对这些插槽的选择：`native`（省略时也按它处理）、`webview` 或 `auto`。对只用一种方式声明的插槽没有影响。
- `auto` 把选择交给每台设备。电视绘制原生界面区。在其他设备上，设备能流畅运行时绘制网页模块；在内存较小的设备上、没有 WebGL 的浏览器里，或在跟不上该模块的设备上，绘制原生界面区：页面可见时，宿主会比较模块页面请求的帧数和实际得到的帧数，若页面连续十秒得到的帧数不到其帧预算允许的一半，或因计算时间过长而被冻结，这台设备就以原生方式绘制该插件：第一次持续一天，再次发生时持续两周。设备绘制什么以及原因，在发生变化时会写入插件的日志。早于 `auto` 的客户端绘制网页模块。
- 管理员可以逐个插件另行决定，在管理界面里该插件的卡片上选择：作者的选择、原生、网页模块或自动。插件更新后，管理员的选择仍然保留。
- 画不了所选类型的客户端会画另一种。面向电视浏览器的网页应用在原生模式下也显示网页模块；没有内嵌浏览器的第三方客户端在 webview 模式下也显示原生界面区。
- 这是同一个后端的两个独立界面。当两者都把观看者的值存放在其 `prefs` 里时，这些值就是共享的：网页模块通过 `evey.prefs`，后端通过请求中的 [`viewer`](#answer-the-request) 授权。后端存放在自有存储里的值只属于它自己。
- 更早的服务器会拒绝这样的清单：请在 `min_evey_version` 里写明版本。

## 回答请求 { #answer-the-request }

服务器向插件发送一次 `OnEvent` 调用并等待回答，和元数据请求的做法一样：

| `event_type` | 什么时候 | 回答 |
|---|---|---|
| `sdui.render` | 客户端绘制这个插槽，或者重新加载它 | 文档 |
| `sdui.action` | 观看者按下了按钮、选择了选项或提交了输入框，而它的动作为 `invoke` | 新文档，画在旧文档的位置上 |

`payload_json` 就是请求：

```json
{
  "slot": "media.detail.sidebar",
  "schema_version": 1,
  "surface": "tv",
  "locale": "fr",
  "context": { "media_id": "0196f0c2-7d3e-7c55-9a41-2f7f6f1f8a10", "library_id": "" },
  "user": { "id": "0196e9aa-10b2-7e0f-8e0b-51c1c1a6f3d2", "profile_id": "0196e9aa-2c44-7b1a-b0d3-9c2f0e1d4a77" },
  "viewer": "q3J0Yk1uV2s4dE5aR2hMc1pvQ2VjVzNyX2x0bUNkR0E",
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
| `viewer` | 对观看者 `prefs` 的一项授权，只有插件拥有 `prefs` 权限时才会出现。把它作为 `viewer` 传给 `GetData`、`SetData`、`DeleteData` 或 `ListDataKeys`，就能读写插件的网页模块为这位观看者保存的值。它不指明任何人，插件一旦作答即失效。 |
| `action` | 只在 `sdui.action` 里出现：控件的 `name` 和 `params`。[输入框](#input)会把观看者输入的内容加进 `params`，放在它自己的名称下。 |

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

- **五秒。** 插槽是在屏幕打开的过程中绘制的。超过五秒，客户端会得知插件没有回答。请用插件手头已有的数据回答，剩下的让一次 `refresh` 带来。没有得到回答的客户端会保留它原有的文档，用简短的一行说明情况，两秒后再问一次，之后间隔越来越长：被 Evey 置于休眠的插件会被这次请求唤醒，并回答下一次请求。
- **一次只对一位观看者。** 客户端只为提出请求的那个个人资料保留文档，不为其他任何人保留；每按一次只发送一个动作；动作的回答会画在任何仍在路上的刷新之上。
- **没有内容可显示**就回答 `handled: false`，或者一份没有节点的文档：插槽不占任何位置。
- **动作是输入。** 客户端会把文档给按钮的 `name` 和 `params` 发回来，但客户端什么都可能发。请检查名称，检查每个参数，然后回答文档现在的样子。
- **文档只对应一次请求。** 服务器不保存任何文档：每次绘制都会重新请求，不同观看者之间也不做缓存。
- 回答最大 1 MiB。

### 用的是谁的权限 { #whose-permissions }

在询问插件之前，会先检查上下文。只有观看者可以打开时，`media_id` 或 `library_id` 才会到达插件：该条目存在，它所在的媒体库是观看者可访问的，并且其个人资料的家长控制允许通过。指向其他内容的请求会得到 `404`，与界面区不存在时一样，插件对此一无所知。

这项检查只针对上下文，不包括其他任何东西。**插件对宿主发出的每一次调用，使用的都是插件自己的权限，而不是观看者的权限。** `GetMediaItem`、`ListMediaItems` 或 `SearchMedia` 返回的是 `api.library` 授予插件的内容：所有媒体库（不论观看者有哪些访问权），以及家长控制本会隐藏的标题。宿主并不知道某次调用是为哪位观看者发出的。

因此，一份文档如果展示了请求上下文以外的内容，责任在插件：

- 可以放心展示请求中的 `media_id` 和 `library_id`：观看者已针对它们通过检查。
- 从宿主读取的其他任何内容（列表、搜索、另一个媒体库、动作 `params` 中指明的条目），都不得把单个条目的标题、图片或数据放进文档，除非服务器上的每位观看者都可以看到。整个媒体库的统计数字透露得很少；一份标题列表却会说明某个个人资料被屏蔽了什么。
- 动作的 `params` 来自客户端。其中的 ID **没有**经过检查：不要拿它去宿主读取并展示结果。

插件**写入**的内容也是如此。`SetData` 和 `SetConfig` 以插件的身份运行：宿主不会询问观看者是否有权修改这个值。属于某位观看者的内容，请通过请求的 `viewer` 授权存放在其 `prefs` 里（或存放在用请求的 `user` 构成的键下）；只有来自管理界面区的动作，才写入整个服务器范围的值。

### 管理界面区 { #administration-surfaces }

插槽名称以 `admin.` 开头的界面区是给管理员用的：服务器只为管理员绘制它，也只接受管理员在其中的动作。其他任何人都会得到 `404`，与界面区不存在时一样，插件对此一无所知。因此在这样的插槽里，也只有在这里，请求中的 `slot` 就是管理员正在操作的证明。

所以，同时填充 `settings.user.appearance` 和 `admin.plugin.config` 的插件，会在应用动作之前先读取 `slot`：

```js
// 个人资料自己的选择，来自该个人资料的设置。
if (request.slot === "settings.user.appearance") await setData(`place:${request.user.profile_id}`, value);
// 服务器的默认值，只来自管理后台。
if (request.slot === "admin.plugin.config") await setConfig("city", value);
```

`SetConfig` 写入插件 `config_schema` 里的一个键，校验方式与管理后台自己的表单相同；这样，生成的表单和界面区显示的就是同一个值。填充了 `admin.plugin.config` 的插件，其界面区会画在那个表单的位置上。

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
| `layout` | `stack`：节点上下排列。`grid`：有空间时并排（网页、电视）；手机会把它们叠起来。`layers` 画框始终独占一行。 | `stack` |
| `refresh` | 界面区在屏幕上时，两次自动重新加载之间的秒数，10 到 3600。`0`：不自动加载。 | `0` |
| `nodes` | 节点，从上到下。 | 无 |

服务器会在客户端看到文档之前先校验它，而且是纠正而不是拒绝：错误的值取默认值，过大的值被截断。校验的内容：

- 每个可见的值都是**纯文本**。标记会原样显示；模式里没有 HTML，没有 Markdown，也没有颜色；
- **图片**是插件的一个文件，用路径来指明：绝不是地址。见[图片](#pictures)；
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
{ "type": "text", "value": "Nothing here yet.", "tone": "muted", "size": "md" }
```

`size` 是 `sm`、`md`（默认值）、`lg` 或 `xl`：它们是应用自己的字号阶梯上的几档，不是具体的尺寸。`weight` 是 `regular`（默认值）或 `bold`。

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

没有动作或者动作无法理解的按钮会被画成禁用状态。一次 `invoke` 还在路上的时候，界面区里的控件都暂时不可用。

### image { #image }

插件的一张图片。

```json
{ "type": "image", "src": "moon/8.png", "alt": "Full moon", "fit": "contain", "size": "md", "rev": "" }
```

| 字段 | 值 |
|---|---|
| `src` | 文件，写成插件 `web_root` 之下的路径。见[图片](#pictures)。 |
| `alt` | 图片显示的内容，供屏幕阅读器使用。装饰性图片留空。 |
| `fit` | `contain`（默认值）：显示整张图片。`cover`：填满它的盒子，多出的部分被裁掉。 |
| `size` | `auto`（默认值）、`sm`、`md`、`lg`：由应用决定的几档大小。`fill`：容器的宽度。 |
| `rev` | 可选的文件修订标记。见[图片](#pictures)。 |

### video { #video }

一段简短、无声、循环播放的视频：它是会动的背景，不是影片。

```json
{ "type": "video", "src": "sky/clear-day.mp4", "poster": "sky/clear-day.jpg", "alt": "Clear sky" }
```

| 字段 | 值 |
|---|---|
| `src` | 插件 `web_root` 之下的一个 MP4 文件，以 H.264 编码。 |
| `poster` | 可选的图片，在视频开始播放之前显示，在视频不播放的地方也用它代替。 |
| `alt`、`rev` | 与图片相同。 |

它始终静音、循环播放，没有控制条，也不占焦点。一份文档只带**一个**视频；第二个会被它的 `fallback` 代替。请指明文档当前状态对应的视频（此刻的天空），而不是每种状态各放一个：客户端只下载文档指明的内容，别的一概不下载。

### overlay { #overlay }

一段简短、无声、循环播放的视频，以 `screen` 方式画在它之前的图层上面：它的黑色消失，它的亮光叠加到画面上。单独在黑底上录制的雨或雪，叠在一片天空上。

```json
{ "type": "overlay", "src": "fx/rain.mp4", "blend": "screen" }
```

| 字段 | 值 |
|---|---|
| `src` | 插件 `web_root` 之下的一个 MP4 文件，H.264 编码，黑底上的亮光。 |
| `blend` | `screen`，唯一的混合方式；其他任何值都按 `screen` 处理。 |
| `rev` | 和图片一样。 |

它只作为 `layers` 画框的一个图层绘制，画在它之前的内容上面，播放方式和 `video` 一样：无声、循环、没有海报图。一个文档只带**一个** overlay；第二个会被它的 `fallback` 替换。不认识它的客户端会跳过它：下面的画面照原样显示。和天空分开以后，同样三段雨雪循环可以用于插件的每一片天空，不必每片天空各带一段。

### layers { #layers }

一个画框，它的子节点一层叠一层地绘制：一个背景，以及在背景上阅读的内容。

```json
{
  "type": "layers",
  "ratio": "3:1",
  "layers": [
    { "anchor": "fill", "child": { "type": "video", "src": "sky/clear-day.mp4", "poster": "sky/clear-day.jpg" } },
    { "anchor": "top-end", "child": { "type": "image", "src": "sun.png", "alt": "Sun", "size": "lg" } },
    { "anchor": "start", "child": { "type": "text", "value": "7 °C", "size": "xl" } }
  ]
}
```

| 字段 | 值 |
|---|---|
| `ratio` | 画框的形状：`16:9`（默认值）、`21:9`、`32:9`、`4:3`、`3:1` 或 `1:1`。它的宽度就是界面区的宽度。在 `home.section` 中，画框采用主页给那里每个插件（包括网页模块）的高度，比例不再适用。 |
| `layers` | 最多 12 层，第一层在最下面。 |
| `layers[].anchor` | 子节点的位置：`fill`（盖满画框）、`top-start`、`top`、`top-end`、`start`、`center`（默认值）、`end`、`bottom-start`、`bottom`、`bottom-end`。`start` 和 `end` 跟随阅读方向。 |
| `layers[].child` | 一个节点：`text`、`image`、`video`、`overlay`、`kv`、`statBar`、`link` 或 `button`。 |

共用一个锚点的图层按顺序上下排列：温度下面跟着城市，就是两个 `top-end` 图层。

这里没有坐标：锚点指明的是一个角、一条边或者中心，边距由应用保留。不论主题如何，图片上的文字都画成浅色并带阴影，所以请让文字下面的图片足够暗，保证文字看得清。

### input { #input }

一个文本框，它的值会发送给插件。

```json
{ "type": "input", "name": "q", "label": "Change city", "placeholder": "City name", "value": "", "submit": "Search", "action": { "type": "invoke", "name": "search" } }
```

| 字段 | 值 |
|---|---|
| `name` | 发送输入值时使用的名称。格式与动作的参数名称相同。 |
| `label`、`placeholder` | 文本。 |
| `value` | 文档绘制时文本框里的内容，最多 100 个字符。 |
| `submit` | 发送按钮的标签。没有的话，由键盘自己的按键来发送。 |
| `action` | 一个 `invoke` 动作。其他的都不接受：没有它的输入框会被画成禁用状态。 |

观看者提交时，插件收到 `sdui.action`，其中带有动作的 `params`，输入的文本加在 `name` 之下：这里是 `{ "name": "search", "params": { "q": "Springfield" } }`。文本是观看者写的：最多 100 个字符，里面什么都可能有。请回答新文档，把文本框的 `value` 设为刚才搜索的内容，结果放在它下面。

### options { #options }

一个列表，观看者从中选择一行。

```json
{
  "type": "options",
  "label": "Choose a city",
  "items": [
    { "label": "Springfield", "detail": "Illinois, United States", "selected": true, "action": { "type": "invoke", "name": "city", "params": { "lat": "39.80172", "lon": "-89.64371" } } }
  ]
}
```

| 字段 | 值 |
|---|---|
| `label` | 文本，可选：正在选择的是什么。 |
| `items[].label` | 这一行。 |
| `items[].detail` | 可选的第二行：用来区分标签相同的两行。 |
| `items[].selected` | 当前生效的那一行为 `true`。 |
| `items[].action` | 选中这一行时执行。没有动作的行会被画成禁用状态。 |

## 图片 { #pictures }

`image` 和 `video` 指明的是**插件的一个文件**，用它在插件 `web_root` 之下的路径：

```yaml title="plugin.yaml"
web_root: assets          # assets/sky/clear-day.mp4 就是 "sky/clear-day.mp4"
```

- 路径由若干名称组成，名称由字母、数字和 `. _ -` 构成，之间用 `/` 分隔。地址（`https://...`、`//host/...`、`data:`）、开头的 `/`、查询字符串或 `..` 都不是路径：这时节点会被它的 `fallback` 代替，或者被丢弃。文档无法让客户端从其他主机获取任何东西。
- 图片是最大 **2 MiB** 的 PNG、JPEG 或 WebP。视频是画面为 **H.264** 的 MP4，最大 **3 MiB**。服务器在文档发出之前会先打开文件：文件不存在、太大或者类型不对时，节点会被它的 `fallback` 代替，或者被丢弃。
- Evey 把文件提供给已登录的观看者。客户端会保留下载过的内容：文档再次指明同一个文件时，不产生任何开销。
- **文件对所有人都一样。** 任何已登录的观看者都可以获取它，电视或手机还会把它留给下一个使用这台设备的人。个人的内容放在文档里，绝不放在文件里。
- **`rev`** 告诉客户端什么时候该重新获取。如果一个文件名称不变而内容会变（插件会重写的图片），就给它带上随内容变化的 `rev`：字母、数字和 `. _ -`，最多 32 个字符。

**插件自己生成的图片。** 插件的文件夹归它自己所有：它可以在运行时往 `web_root` 之下写入文件（它画的一张图表，它通过宿主的 `Fetch` 读到的一张照片），然后像指明其他文件一样指明它，并带上 `rev`。服务器会像检查安装包里的文件一样检查它。

**视频要轻。** 循环播放的背景只需几秒钟柔和的形状，尺寸不必大（放在文字后面，640 x 360 就够了），并按网页的要求编码：H.264，没有音轨，索引放在文件开头（用 ffmpeg 时加 `-movflags +faststart`）。大多数只有几百 KB。制作时请让最后一帧自然地接上第一帧。

## 限制 { #limits }

| 项目 | 限制 |
|---|---|
| 一份文档里的节点 | 250 |
| 面板嵌套 | 6 层 |
| 文本 | 每个值 500 个字符 |
| 子节点、键值对、行、条目 | 每个节点 100 个 |
| 列数、每行单元格数 | 12 |
| 一次 `invoke` 的参数 | 16 |
| 一个 `layers` 节点里的层 | 12 |
| 一份文档里的视频 | 1 |
| 一个视频文件 | 3 MiB，MP4 里的 H.264 |
| 一个图片文件 | 2 MiB，PNG、JPEG 或 WebP |
| 图片的路径 | 200 个字符 |
| `input` 的值 | 100 个字符 |
| `refresh` | 10 到 3600 秒 |

超过限制时，文档会被截断，而不是被拒绝。

## 版本和较旧的客户端 { #versions-and-older-clients }

模式只增不减。在版本 1 之内，更新的服务器和更新的应用认识的节点类型和字段可能比本页列出的更多，而每个客户端对它不认识的东西都遵循同样的规则：

- **不认识的字段**会被忽略；
- `tone`、`layout`、`size`、`fit`、`ratio` 或 `anchor` 的**不认识的值**取默认值；
- **不认识的动作**让它的控件保持禁用；
- **不认识的节点类型**如果带有 `fallback`，就用它来代替，否则被丢弃。

插件靠 `fallback` 使用较新的节点，同时不会在较旧的客户端上留下空洞：

```json
{ "type": "gauge", "value": 2, "max": 2, "fallback": { "type": "text", "value": "Score: 2 / 2" } }
```

认识 `gauge` 的客户端会把它画出来；其他客户端画那段文本。后备节点自己也可以带后备节点。

`image`、`video`、`overlay`、`layers`、`input`、`options`、文本的 `size` 和 `weight`，以及叠在同一锚点上的图层，都是在版本 1 首次发布之后才加入的。比它们更早的应用遵循上面的规则：如果界面区在那个位置仍然必须有内容可说，就给这些节点各配一个 `fallback`（`layers` 画框里的数字改用 `panel`，`video` 改用它的静态 `image`）。

较旧的客户端无法承受的改动才会成为版本 2。请求里的 `schema_version` 说明服务器期望哪个版本；请按那个版本回答。声明了其他版本的文档会被服务器拒绝，也不会被任何客户端绘制。

## 在各种屏幕上 { #on-each-screen }

- **网页**：`grid` 布局把面板并排放置，`layers` 画框独占一行。链接和行是真正的链接（需要时可以在新标签页里打开）。视频在它的界面区滚动进入视野时才获取，离开视野就暂停；在系统里要求减少动态效果的观看者看到的是封面图。
- **手机**：节点上下堆叠，控件是触摸目标，屏幕阅读器会读出每个控件的标签。视频只在它所在的屏幕位于前台、并且它的界面区在视野内时播放。
- **电视**：`grid` 布局最多把三个节点并排放置，`layers` 画框独占一行；其他文档都上下堆叠。每个链接、每个可导航的行、每个按钮、每个选项和每个输入框都是遥控器的一个停靠点，顺序与文档一致；没有控件的文档完全不占焦点。页面只会滚动到持有焦点的控件，不会滚动到别的任何东西：里面没有控件的画框可能一直留在屏幕之外，所以必须让人看到的内容里请放一个控件（天气示例在 `surface` 为 `tv` 时，会把它的刷新按钮移到天空里）。在输入框上按 OK 会打开屏幕键盘，键盘上的搜索键负责发送文本。控件要少，标签要短。视频只在它所在的屏幕位于前台时占用设备的视频解码器：影片开始之前解码器就会被交还，这期间由封面图顶替。`/media`、`/library` 和 `/player` 之下的目标，以及 `/home`、`/search`、`/settings`，会打开对应的界面；更深的设置路径在电视上哪里也去不了。
- 面向电视浏览器的网页应用只绘制框架：只声明了原生界面区的插件在那里什么都不显示。[两种方式都声明](#both-in-one-slot)的插槽在那里显示它的网页模块。

## 测试 { #test-it }

三个示例里的 `surface.js` 都用普通数据构建文档，没有任何依赖，所以不需要服务器就能在任意测试运行器里运行。想看服务器怎么处理一份文档，就安装插件，然后看客户端收到了什么：

```bash
curl -s "$SERVER/api/v1/plugins/$PLUGIN_ID/sdui/home.section" -H "Authorization: Bearer $TOKEN" | jq
```

[一致性向量](../api/native-ui-client.md#conformance-vectors)逐条列出了校验对一份文档做的处理。

<!-- sources
manifest: internal/domain/plugin/model.go - PluginManifest.Sdui, validateSdui, validateWebRoot, SlotNames ; internal/domain/plugin/slots.go - SduiSlots, IsAdminSlot ; internal/domain/plugin/sdui_manifest_test.go
admin slots: internal/adapters/driving/http/plugin_sdui_handler.go - pluginSduiRequest ; internal/adapters/driving/http/plugin_sdui_handler_test.go - TestPluginSdui_AdminSlot
pictures: internal/domain/sdui/sdui.go - SafeAsset, MaxVideoBytes, MaxImageBytes, MaxVideos ; internal/app/plugin/sdui_assets.go - SduiAssetDir.Check, isH264MP4 ; internal/app/plugin/sdui_assets_test.go ; internal/adapters/driving/http/plugin_asset_handler.go
input, options: frontend/packages/client/src/sdui/useSduiSurface.ts - withTypedValues
video on each client: frontend/apps/web/src/features/sdui/sduiAssets.ts ; frontend/apps/tv/src/features/sdui/SduiVideo.tsx ; frontend/packages/client/src/sdui/videoGate.ts ; frontend/apps/tv/app/(auth)/player/[id].tsx - holdSduiVideos
consent: internal/app/plugin/permissions.go - DiffSlots ; internal/app/plugin/sdui_escalation_internal_test.go
events, payload, timeout: internal/app/plugin/sdui_surface.go - SduiRenderEvent, SduiActionEvent, sduiPayload, sduiAskTimeout ; internal/app/plugin/sdui_surface_test.go
schema, limits, validation: internal/domain/sdui/sdui.go - Sanitize, SafePath, NodeTypes ; frontend/packages/client/src/sdui/schema.ts - sanitizeSduiDocument ; frontend/packages/client/src/sdui/conformance.json
renderers: frontend/apps/web/src/features/sdui/SduiRenderer.tsx ; frontend/packages/client/src/native/SduiView.tsx ; frontend/apps/tv/src/features/sdui/SduiSurface.tsx - tvSduiNavTarget ; frontend/apps/mobile/src/features/sdui/SduiSurface.tsx
examples: frontend/packages/client/src/sdui/examplePlugins.test.ts ; frontend/packages/client/src/sdui/weatherExample.test.ts
decision: docs/adr/0021-plugins-on-tv.md
-->
