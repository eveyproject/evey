---
source_sha: 5d567772fdacb82a9f45a4a00b4237ce5e76f99558e7cca5be7963566e9dc73b
reviewed: true
---
# 权限与插槽 { #permissions-and-slots }

写给插件作者：清单里可以声明什么，安装程序会检查什么，以及插件运行时要遵守哪些规则。
下面的目录列出了可供选择的项；服务器如何隔离插件、这种隔离无法阻止什么，请看
[插件沙箱与威胁模型](../SECURITY.md)。

## 安装时检查什么 { #what-is-checked-at-install }

出现以下情况时，插件会在安装时被拒绝：

- 它的来源既不是上传的 ZIP，也不是 `https://` 链接：服务器上的路径和普通的 `http://` 链接都会被拒绝（参见[安装包从哪里来](../SECURITY.md#where-the-package-comes-from)）；
- 缺少 `kind`，或者它既不是 `plugin` 也不是 `theme`；
- `kind: plugin` 缺少 `language` 或 `entrypoint`；或者 `kind: theme` 声明了它们，或声明了 `permissions` 或 `capabilities`；
- 某个权限或能力是未知的；
- 某个前端模块指向了[插槽列表](#slot-whitelist)之外的插槽；
- 某条 `external_fetch` 条目违反了[外部请求规则](#external-fetch-rules)，或者声明了 `network` 却一个条目都没有；
- ZIP 包违反了[解压限制](../SECURITY.md#zip-extraction)；
- 静态分析发现了严重的模式，或者安装程序按严重处理的警告（不安全的反序列化、代码混淆）。
  编译好的二进制文件、内嵌的压缩包和原生代码都会被拒绝，除非清单声明了 `native-binary`。

分析之前会先去掉注释，所以被注释掉的行不会被报告。
各个类别列在[插件沙箱与威胁模型](../SECURITY.md#static-analysis)里。

安装之前，管理员会看到插件声明的权限和能力，以及分析发现了什么；插槽、主机和签名会在更新时以及安全仪表板里显示。插件声明的任何内容都不会在管理员不知情的情况下被授予。

## 插件在什么条件下运行 { #what-the-plugin-runs-under }

无论清单里声明了什么：

- 插件只看得到它自己的目录，看不到服务器的数据；
- 它没有直接的网络访问：带 `network` 权限的插件，只能通过宿主的 `Fetch` 调用访问它 `external_fetch` 列表里的主机，不能访问其他任何主机；有 `network.lan` 时，它还能通过 `FetchLan` 访问管理员授予它的、管理员网络中的那些服务器；
- 没有 `subprocess` 权限时，它不能启动子进程（线程可以正常使用）；
- 它在资源限制下运行，管理员可以调整这些限制：默认 256 MiB 内存、64 个进程和线程、它的目录 100 MiB 磁盘空间，以及较低的 CPU 优先级。

开发期间签名是可选的。怎样给插件签名，以及服务器可以强制执行的签名策略，请看[编写插件](dev-setup.md#7-sign-your-plugin)。

## 权限目录 { #permissions-catalog }

权限写在 `permissions` 下；任何不在表里的值都会导致安装被拒绝。接收 Webhook（`webhook.receiver`）和提供元数据
（`metadata.provider`）是能力，写在 `capabilities` 下：请看[插件 API 参考](api-reference.md#capabilities)。

| 权限 | 授予什么 |
|---|---|
| `network` | 后端可以调用 `Fetch`。必须同时提供一个非空的 `external_fetch` 列表；没有的话安装会被拒绝。进程本身仍然没有任何套接字。 |
| `network.lan` | 后端可以调用 `FetchLan`，访问管理员在安装之后授予的、管理员网络中的那些服务器，每台都是一个有自己地址和密钥的来源。清单不指定任何主机。没有授权时，每次调用都会被拒绝。请看[局域网目标规则](#lan-destination-rules)。清单必须在 `lan_routes` 中列出插件在那里发起的调用。 |
| `history.import` | 后端可以调用 `ImportWatchHistory`，并接收 `history.users` 和 `history.export` 事件，仅限管理员为此插件准备或运行导入时。请看[观看历史导入](api-reference.md#watch-history-import)。 |
| `subprocess` | 后端可以创建子进程。没有这个权限时，启动器的内核过滤器会拒绝 `fork`、`vfork` 以及不带 `CLONE_THREAD` 的 `clone`；对于解释型插件，seccomp 垫片还会拒绝 `execve`。无论哪种情况，线程都能正常工作。管理员会看到一条专门的警告。 |
| `native-binary` | 包里可以带 `.so`、`.dll`、`.exe`、`.wasm`、`.jar`、内嵌的压缩包，或分析无法读取的原生代码。管理员会看到这些不透明的代码，并且必须接受。`go` 插件必须声明它。 |
| `filesystem` | 声明有意访问插件目录之外的文件系统。它会被记录下来并展示给管理员；但无论声明了什么，沙箱都不会给予插件目录之外的任何文件访问。 |
| `media.read` | 宿主上的 `GetMediaItem` 和 `ListMediaItems`：完整的媒体记录。 |
| `media.write` | 宿主上的 `UpdateMetadata`，用于同时声明了 `metadata.provider` 能力的插件。 |
| `api.library` | 和 `media.read` 相同的媒体读取调用。 |
| `api.user` | 把正在观看的用户和个人资料的 id 放进[原生界面](native-ui.md#answer-the-request)的请求里。同时为 `GetUserPreferences` 预留，目前还没有提供。 |
| `api.metadata` | 与 `media.write` 相同的 `UpdateMetadata` 调用，能力条件也相同。 |
| `notification.sender` | 为 `SendNotification` 预留，目前还没有提供。 |
| `public` | 插件界面可以读取媒体条目的一个安全投影（id、标题、类型、年份、简介、海报），永远读不到路径或流。请看 [`evey.media.*`](api-reference.md#eveymedia-permission-public)。 |
| `media.files` | 在 `public` 返回的内容上，加上每个媒体条目的文件路径和大小。只有正在查看的人是管理员时，令牌才带有它；对其他任何人，签发令牌时就会去掉。路径会暴露服务器的文件夹名，所以管理员会在安装同意中看到它。 |
| `media.gaps` | 插件界面可以读取媒体库缺少的内容（已有剧集的已播单集、已开始系列的已上映电影），由 Evey 根据其保存的 TMDB 信息计算。插件从不调用 TMDB。只有正在查看的人是管理员时，令牌才带有它。在其 `admin.nav` 页面上，界面还可以请宿主页面获取缺失电影的海报：见下文关于海报的说明。 |
| `media.trash` | 在自己的 `admin.nav` 页面上，插件界面可以请求 Evey 把媒体文件移到媒体库回收站。它从不是令牌作用域：宿主页面根据 Evey 的记录显示 Evey 自己的确认窗口，只有管理员在那里确认，才会以管理员的会话调用管理端点。文件被移到 `.evey-trash`，一次调用最多请求 200 个。在同一页面上，它还可以列出回收站文件夹里的内容（路径、大小、媒体库名称：仅限管理员的会话），把文件移回原处，并请求 Evey 把回收站里的文件从磁盘上永久删除。删除同样只是一个请求：Evey 自己读取回收站，根据这份列表显示自己的确认窗口（文件数量、释放的空间、文件本身，超过 500 个时列出前 500 个，而计数始终涵盖全部，以及无法撤销的说明），只删除管理员在那里确认的内容，而且只在媒体库的回收站之内。插件从不删除文件，从不决定确认窗口里写什么，也无法替管理员作答。 |
| `media.request` | 在其 `admin.nav` 页面上，界面可以请 Evey 请求媒体库缺失的电影。它只是提出请求，而且只能在那里：绝不是令牌作用域，在其他任何插槽都会被拒绝。插件只用 TMDB id 指定电影，别无其他；宿主页面显示 Evey 自己的确认窗口，由 Evey 对每个 id 的解析构建（标题、年份、海报、将被略过的电影及原因），只有管理员在那里同意，才会以管理员的会话创建这些请求，并以其名义直接批准。随后，针对已批准请求的自动化把它们发送到管理员的工具：插件永远接触不到这些工具，永远不能决定确认窗口的内容，也无法替管理员作答。仅限电影，每次调用 50 部。参见 [`evey.media.request`](api-reference.md#eveymediarequestitems-permission-mediarequest-slot-adminnav-only)。 |
| `media.merge` | 在其 `admin.nav` 页面上，界面可以请 Evey 合并同一部剧集的两个条目：其中一个条目的单集文件会移动到另一个条目的文件夹，被清空的条目离开媒体库。它只是提出请求，而且只能在那里：绝不是令牌作用域，在其他任何插槽都会被拒绝。插件只用 id 指定这两个条目，别无其他；宿主页面显示 Evey 自己的确认窗口，由 Evey 自己的预览构建（两个条目及其标题、年份和文件夹，每个将要移动的文件及其去向，留下的单集及原因），只有管理员在那里同意，才会以管理员的会话移动文件。文件只在同一个媒体库内移动，不会删除任何文件。插件永远不会移动文件，永远不能决定确认窗口的内容，也无法替管理员作答。参见 [`evey.media.mergeSeries`](api-reference.md#eveymediamergeseriespair-permission-mediamerge-slot-adminnav-only)。 |
| `prefs` | 插件界面可以在插件自己的命名空间里读写当前用户的偏好。请看 [`evey.prefs.*`](api-reference.md#eveyprefs-permission-prefs)。 |
| `hardware.gpu` | 进程会拿到宿主的 DRM 渲染节点（真实的 `renderD1xx`，绝不会是 card 节点）。这会暴露内核驱动的攻击面，而且显存的边界和转码器共用：GPU 一旦挂起，转码也可能停滞。没有这个权限时，GPU 节点完全不在 Landlock 允许列表里；有了它，启动器会添加一条只针对这一个文件的 `IOCTL_DEV` 规则（需要 Landlock ABI 5 或更高；在更旧的内核上，仅有读写权限就足以提交命令）。插件安装后，安全仪表板会显示一条严重警告。只把它授予那些您愿意在沙箱外运行的插件。 |

**插件请求的确认。** `media.trash`、`media.request` 和 `media.merge` 最终都会落到 Evey 自己绘制的对话框上。对话框会写明提出请求的插件，用的是 Evey 记录的名称，绝不是插件发来的字符串，并且同一时间只会打开一个。两道防护阻止插件左右答复。对话框打开后，确认按钮会保持禁用约一秒，这样插件诱导的、本想点别处的点击就不会落在它上面。管理员拒绝后，同一插件在两秒内不能再打开确认（调用会被拒绝），因此它无法反复询问直到管理员让步。离开页面，或把页面切换到另一个插件，会把等待中的对话框当作拒绝关闭；已经确认的操作会执行到底，插件会得到真实结果。

**宿主为插件获取的海报。** 框架无法从其他主机加载图片，因此桥接的两个调用让宿主页面去获取图片，并以 `data:` URL 交给插件。`evey.media.trashedPoster`（权限 `media.trash`）从 Evey 自己的服务器、在管理员的会话上读取 Evey 为回收站文件保留的海报。`evey.media.catalogPoster`（权限 `media.gaps`）是唯一会让管理员的浏览器访问其他主机的调用，所以它只接受一种形式的 URL，别无其他：`https://image.tmdb.org/t/p/<size>/<file>`，即带图片扩展名的单个文件名。Evey 永远不会获取插件发来的字符串：它根据文件名重新构建 URL，使用自己选定的尺寸，不发送 cookie 和 referrer，不跟随重定向，并且只接受大小有限的图片。插件能决定的只有文件名。它可以让宿主获取这一个图片主机上的海报文件；它无法让宿主在管理员的会话上调用 Evey 自己的 API，无法访问本地网络中的机器，也无法访问任何其他网站。它得到的只是图片，或者没有图片这一事实。

## 外部请求规则 { #external-fetch-rules }

写在 `external_fetch: [...]` 里，安装时检查（`validateExternalFetch`）。要么全部通过，要么全部不通过：只要有一条无效，整个安装就会被拒绝。

每一条是一个**主机名**。协议前缀和末尾的路径在解析时会被丢弃，只保留主机名。主机必须完全匹配，`*.example.com` 这样的通配符在安装时会被拒绝。不带端口的条目只允许 80 和 443 端口；`host:port` 只允许该端口。

| 条目 | 是否有效 | 原因 |
|---|---|---|
| `api.tmdb.org` | 是 | 精确的主机名，标准写法 |
| `https://api.tmdb.org` | 是 | 协议和路径在解析时被丢弃，保留主机名 |
| `api.example.com:8443` | 是 | 该主机，仅限 8443 端口 |
| `*.tmdb.org` | 否 | 通配符在安装时会被拒绝；请逐个列出主机 |
| `*` | 否 | 单独的通配符会被拒绝 |
| `192.168.1.1`、`::1` | 否 | 不接受 IP 地址，IPv4 和 IPv6 都不行 |

运行时，宿主的代理还会加上自己的限制，清单无法放宽这些限制：只允许 `http` 和 `https`，只允许 `GET` 和 `HEAD`；
目标主机要和您的列表匹配（不区分大小写），目标端口要和条目匹配（未声明端口时为 80 或 443）；DNS 解析之后，私有或保留地址一律拒绝；
响应体最大 8 MiB，一次请求最长 20 秒。重定向会再次按列表、端口规则和地址规则检查。

同一份主机列表，加上 `https://` 前缀，也就是插件框架的 `connect-src`：小组件可以直接调用这些主机，但只能走 `https`。

## 局域网目标规则 { #lan-destination-rules }

`network.lan` 让插件可以访问管理员网络中的服务器，例如 `192.168.1.10` 上的一台 Jellyfin 或 Plex。
每台获得授权的服务器都是插件的一个*来源*，有自己的 id、标签、地址、密钥和服务器类型；一个插件最多有 16 个。
清单不指定任何主机：管理员在安装之后于插件页面上输入每台服务器的地址，查看它解析到的地址，以及通过 HTTPS 时其证书公钥的指纹，
然后确认这两者（[让插件访问您网络中的一台服务器](../plugins.md#give-a-plugin-access-to-a-server-of-your-network)）。
只有这次确认才会写入授权；插件既不能读取也不能修改它。插件用 `source_id` 指明每个请求的来源，宿主在 `history.users` 和 `history.export` 事件中把它交给插件；
空的 `source_id` 仅当插件恰好有一个来源时才被接受。

插件在那里能调用什么，由它的清单决定。
服务器添加的密钥通常能打开整个工具（在 Radarr 中它还能连同文件删除一部电影）：因此清单要在 `lan_routes` 中列出插件的每一个调用，一个方法（`GET`、`HEAD` 或 `POST`）加一个路径前缀：`POST /api/v3/movie`、`GET /api/v3/rootfolder`。
管理员在授予来源时会在插件页面上看到这份列表，新增路由的更新会等待管理员确认。
服务器会在其他任何调用发出前拒绝它，只读的插件（从 Jellyfin 或 Plex 导入）也一样：

- 方法必须是某条路由的方法（`GET` 路由也覆盖 `HEAD`），路径必须是路由的前缀或位于其下，逐段比较：`POST /api/v3/movie` 覆盖 `/api/v3/movie/import`，从不覆盖 `/api/v3/movies`；
- 含有 `.` 或 `..` 段的路径（包括后面跟着 `;` 参数的 `..;`，Java 服务器会把它读成 `..`）、空段、百分号编码的 `/`、`\` 或 `.`，或过长的 UTF-8 字节 `%c0` 和 `%c1`，不论路由如何都会被拒绝：服务器可能把它读成另一个路径；
- 用于改变方法的请求头（`X-HTTP-Method-Override`、`X-HTTP-Method`、`X-Method-Override`）会被去掉，查询中的 `_method` 参数会被拒绝：声明的 `POST` 不会在遵循它们的服务器上变成 `DELETE`。

插件提供什么，以及它永远看不到什么：

- 插件提供一个以 `/` 开头、带查询串的**路径**（`/Items?userId=...&limit=500`）。完整的 URL、以 `//` 开头的路径、
  反斜杠或控制字符都会被拒绝。服务器根据授权的协议、主机、端口和基础路径构建 URL：恰好是这些，没有通配符。
- **基础路径**是工具在其主机上响应时所在的路径，由管理员写在端口之后（`http://192.168.1.20:8264/radarr`），并在保存来源时检查，拒绝规则与插件路径相同（`.` 和 `..` 段、`..;`、空段、用 `%` 编码的 `/`、`\` 和 `.`、`%c0`、`%c1`），也不能带查询、片段、凭据或 `@`。服务器把它放在插件路径前面，并且只用插件自己的路径比较 `lan_routes`，就像路由从它之后才开始：基础路径为 `/radarr` 时，`POST /api/v3/movie` 到达 `/radarr/api/v3/movie`，但依然永远不覆盖 `/radarr/api/v3/moviefile`。插件永远读不到它：没有任何 API 提供它，位于它之下的重定向返回时会去掉它（`/radarr/login` 读作 `/login`），试图离开它的路径（`/..`、`/%2e%2e`）会被拒绝。工具在自己响应体中写的内容会原样返回。和地址一样，修改基础路径需要重新输入密钥。
- 插件永远看不到主机、地址或密钥。密钥由管理员输入，并由管理员选择服务器如何添加它：放在请求头或查询参数中，
  使用管理员选定的名称，可以是密钥本身，也可以放在管理员围绕它写出的值中（`MediaBrowser Token="{key}"`：
  `{key}` 恰好一次，仅限可打印字符，不含换行，最多 256 个）。插件发送的同名请求头或查询参数会先被丢弃。
  返回给插件的错误信息不包含 URL，密钥和发送的完整值都会从响应头中删去（回显查询串的 `Location`），
  长度为 8 个字符或以上时，也会从响应体中删去。
- 该密钥以加密形式保存在数据库中（见[机密的静态加密](../backups.md#secrets-encrypted-at-rest)），只在把它加入的那一次请求中解密。它与所属插件和来源绑定：被复制到另一个来源上的已封存密钥无法打开。主密钥文件位于数据文件夹的 `keys` 目录中，任何插件沙箱都无法读取。
- `X-Forwarded-*`、`Forwarded`、`X-Real-IP`、`Via`，以及服务器用来读取客户端地址的请求头，都会从插件的请求头中丢弃，
  `FetchLan` 和 `Fetch` 都是如此。

服务器在每个请求上强制执行的规则：

- 只允许 `GET`、`HEAD` 和 `POST`，且只能用于已声明的路由；`POST` 请求体最大 1 MiB，响应体最大 8 MiB（`truncated` 会注明是否被截断），请求最长 20 秒，请求头最大 8 KiB，
  一个插件同时最多有 4 个进行中的请求，`Fetch` 和 `FetchLan` 合计。
- 3xx 会原样返回给插件，从不跟随。
- 服务器只连接管理员确认过的地址，不连接其他任何地址。名称在连接之前会重新解析：当它不再指向已确认的地址时，
  请求会被拒绝，直到管理员确认新的地址。服务器自身 Docker 网络中某个容器的名称（例如 `jellyfin`）是例外：
  Docker 在反向解析该容器的地址时会给出这个容器的名称，后面跟着网络的名称，也就是它为服务器自身地址给出的那个网络名称，因此服务器在每次请求时重新识别它，只连接这些网络内的这一个地址，端口保持固定。
  其他任何单标签名称，无论是网络别名还是由上游解析器应答的名称，都和普通名称一样需要确认并固定。仍有一种情况未被排除：如果 Docker 上游的解析器在反向解析这些网络中某个空闲地址时，应答了所填名称加上同一个网络名称，它会被当作容器。回环地址、链路本地地址、未指定地址和多播地址，服务器自己的地址，服务器自身网络的网络地址和广播地址，以及云元数据服务（`100.100.100.200`、`fd00:ec2::254`，以及名称 `metadata.google.internal`、`metadata` 和 `instance-data`），在任何情况下都会被拒绝：在检查时、授权时以及每次连接时都是如此，之前确认过的地址也不例外。自动化拒绝的是同一份列表。
- 通过 HTTPS 时，服务器的证书必须带有管理员确认过其 SHA-256 指纹的那把公钥。证书链和名称不做检查：
  家庭网络中的服务器使用自签名证书，或者为另一个名称签发的证书（Plex：`*.plex.direct`），所以固定的密钥就是检查本身。
  这项检查无法关闭。
- 接受普通 HTTP：管理员会收到警告，密钥和数据将以未加密方式传输。

撤销一个来源会删除它，连同它的密钥、其用户的导入对应关系和它上一次的导入报告。当更新增加或删除插件的某个权限时，该插件的每个来源都会被删除，由管理员重新授予。在演示实例上，`FetchLan` 总是被拒绝。

| 情况 | 代码 |
|---|---|
| 没有授予目标、授权已被撤销，或者 `source_id` 不是插件任何一个来源 | `FAILED_PRECONDITION` |
| 插件有多个来源而 `source_id` 为空（"several sources: say which one"） | `FAILED_PRECONDITION` |
| 名称不再解析到管理员确认过的地址 | `FAILED_PRECONDITION` |
| 服务器的证书不再带有固定的密钥 | `FAILED_PRECONDITION` |
| 插件已被禁用、实例是演示实例、该地址属于始终被拒绝的地址，或者 `lan_routes` 中没有路由覆盖该调用 | `PERMISSION_DENIED` |
| 不是路径的路径、`GET`、`HEAD` 或 `POST` 之外的方法、`GET` 或 `HEAD` 带请求体、超过 1 MiB 的请求体、超过 8 KiB 的请求头 | `INVALID_ARGUMENT` |
| 该插件已有 4 个进行中的请求 | `RESOURCE_EXHAUSTED` |
| 请求耗时超过 20 秒 | `DEADLINE_EXCEEDED` |
| 服务器无法访问 | `UNAVAILABLE` |

## 插槽白名单 { #slot-whitelist }

插件只能在明确允许的插槽里注入界面。关键的路径有意不在其中。

| 插槽 | 需要登录 | 说明 |
|---|---|---|
| `home.section` | 是 | 首页的主要内容区 |
| `home.hero` | 是 | 首页顶部的大横幅区 |
| `library.sidebar` | 是 | 媒体库视图的侧边栏 |
| `media.detail.sidebar` | 是 | 媒体详情页的侧边栏 |
| `player.overlay` | 是 | 播放器上的浮层界面 |
| `settings.user.appearance` | 是 | 用户设置里的外观部分 |
| `sidebar.bottom` | 是 | 导航栏的底部区域 |
| `admin.nav` | 是 | 管理面板里的一个导航入口，打开插件自己的沙箱页面；它不会注入到已有的管理界面里 |
| `admin.plugin.config` | 是 | 插件自己的配置面板，取代生成的表单，位于管理员插件界面中它自己的卡片里 |

**永远不允许：** `admin.*`（`admin.nav` 和 `admin.plugin.config` 除外）、`login.*`、`setup.*`、`profile.security.*`。
这些路径事关身份验证或权限，在那里注入内容可能被用来提升权限或钓鱼。

`admin.nav` 的内容和其他插槽一样在沙箱中运行：它在一个不带 `allow-same-origin` 的 `<iframe sandbox="allow-scripts">` 里渲染，
所在页面的策略是 `default-src 'none'`。所以它只是显示在管理区域里的第三方内容，并不是授予插件的管理能力。`admin.plugin.config` 同样如此，只是该插槽里多一个桥接调用：
`evey.config.save` 只写入这个插件自己的配置，别的什么都不写，使用管理员的会话，并像生成的表单一样按模式校验。
宿主只在该插槽里响应它。

桥接层限制了框架能向页面提出的请求：`evey.toast` 每秒最多 3 条消息，每条 200 个字符，不能含 HTML；
`evey.navigate` 只能导航到 `/home`、`/library`、`/media`、`/player`、`/settings` 和 `/search`；`evey.openExternal` 只能在新标签页中打开 `themoviedb.org` 和 `imdb.com` 的 https 页面，且必须是在框架内点击之后（仅限网页端）；`evey.resize` 被限制在 50 到 800 px 之间。
框架本身不持有令牌：宿主为 `public` 和 `prefs` 调用签发一个限定于（插件，用户）、有效期五分钟的令牌，
而服务器默认拒绝这个令牌没有列出的所有方法。

## 更新流程 { #update-workflow }

1. 管理员上传新的 ZIP 包。`PreviewPluginUpdate` 会运行静态分析和签名检查，并返回与已安装版本相比，
   权限、能力、插槽、`external_fetch` 和 `lan_routes` 有哪些不同。
2. 如果有不同，管理员必须先确认，更新才会应用（`requires_ack = true`；通过上传路由时为 `accept_permission_changes=true`）。
3. 包的哈希值在预览时记下，在应用时核对：被分析的 ZIP，就是被安装的那个 ZIP。
4. 当差异增加或删除了某个权限时，插件的[局域网目标](#lan-destination-rules)（如果有）会在应用时被撤销：
   管理员需要重新授予它们。
5. 签名密钥要检查连续性：用与已安装版本不同的密钥签名、或不再签名的更新会被拒绝，直到管理员接受新的发布者。在 `EVEY_PLUGINS_COSIGN_POLICY=enforce` 下，即使预览通过了，只要应用这一步的签名不受信任或无效，更新就会被阻止。

## 自动更新 { #automatic-updates }

插件可以关联它的安装来源仓库（`https://github.com/<owner>/<repo>`）。服务器每小时
通过 GitHub API 读取最新 release，只下载一次它的 zip，判断这些字节，并通过上文所述
的完整安装流程安装同样的这些字节。

- **拒绝**：静态分析拒绝该代码，即出现严重级别的问题，或出现安装本身就会阻止的警告
  （`deserialization`、`obfuscation`、未声明 `native-binary` 的 `native_code`）。
  管理员会收到通知；不安装任何内容。
- **等待管理员**：release 要求已安装版本没有的权限、能力、显示位置或
  `external_fetch` 主机，带有已安装版本没有的分析警告类型，改变了 `kind`（主题与插件之间）或 `language`，是预发布版本，使用了另一把密钥签名
  或不再有签名；或者已安装的版本根本没有签名；或者管理员关闭了自动更新。每个
  release 只通知管理员一次。
- **应用**：其他所有情况。版本必须更高，zip 必须与 release 发布的 sha256 一致，
  release 必须是同一个插件（相同的 `name`），并且 zip 必须来自该仓库自己的
  release 文件。

保证安全的是签名：分析只能识别已知模式，无法发现所有恶意代码，因此自动安装的
release 必须使用插件安装时固定下来的密钥签名。没有这把密钥却接管了仓库的人，
得到的是一个等待中的 release，而不是已安装的 release。

围绕这条规则还有三道防护：

- 仓库按其永久的 GitHub id 关联，而不是按名称：在重命名或删除后被他人抢注的
  名称无法关联到任何东西。
- 只会在与判断时完全一致的插件上安装。如果在判断某个 release 期间，管理员卸载
  或更新了该插件，或者更改了它的密钥、所关联的仓库或开关，则不会安装任何内容。
- 通过仓库链接进行的安装会固定到预览显示的字节：预览返回该 release 的 zip 链接
  及其 sha256，安装收到的正是这个链接和 sha256。

<!-- sources
manifest validation: internal/adapters/driven/pluginrunner/manifest.go - validateManifest, validateExternalFetch ; internal/domain/plugin/model.go - Validate ; capabilities.go - KnownPermissions, KnownCapabilities
escalated warnings, native-binary: internal/app/plugin/install.go - checkEscalatedWarnings, validateStagedPlugin
comments stripped before analysis: docs/SECURITY.md (Static analysis) ; internal/adapters/driven/pluginrunner/analyzer_normalize.go
subprocess, deny-fork, deny-inet, render-dev: cmd/evey-plugin-launcher/main.go ; i18n admin.plugins.subprocessWarning
resource defaults: internal/config/config.go - Plugins
permission per RPC: internal/adapters/driving/grpcapi/plugin_interceptor.go ; served or not: internal/adapters/driving/pluginhost/host_server.go
broker: internal/adapters/driving/pluginhost/fetch.go - Fetch, hostAllowed, maxFetchBytes, fetchTimeout
LAN routes: internal/domain/plugin/lan_routes.go - ParseLanRoute, LanRouteAllowed, checkLanRoutePath ; lan_routes_test.go ; pluginhost/fetch_lan_test.go - TestFetchLan_UndeclaredRoutesRefused ; fetch_lan.go - methodOverrideHeaders, maxLanBodyBytes ; internal/app/plugin/update.go - checkPermissionEscalation (lan_route:)
min_evey_version first: internal/domain/plugin/min_version.go - CheckMinEveyVersion ; pluginrunner/manifest.go - checkVersionFirst ; internal/app/plugin/min_version_chain_test.go
LAN destination: internal/adapters/driving/pluginhost/fetch_lan.go - FetchLan ; key sealed at rest: internal/app/plugin/lan_destination.go - Set, ResolveForFetch ; internal/pkg/ssrf/lan.go ; internal/domain/plugin/lan_destination.go ; internal/adapters/driven/postgres/migrations/000205_plugin_lan_destination_history_import.up.sql
frame connect-src: frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc ; internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy
slots: internal/domain/plugin/slots.go - AllowedSlots
bridge limits: frontend/packages/client/src/plugins/hostProtocol.ts ; token: internal/app/plugin/token_service.go - PluginTokenTTL ; docs/adr/0012-plugin-token-deny-by-default.md
update workflow: internal/app/plugin/update.go - ApplyUpdate ; internal/app/plugin/install.go - resolveExistingPlugin ; proto/evey/v1/admin_plugin.proto - PreviewPluginUpdate, ApplyPluginUpdate
automatic updates: internal/app/plugin/auto_update.go - updateFromRelease, newWarningCategories, checkUpdateExpectation ; update.go - KindChange, LanguageChange ; preview.go - ResolvedSource ; install.go - blockingWarning ; internal/adapters/driven/pluginrelease/github.go - Latest (asset prefix check) ; internal/domain/plugin/update.go - NormalizeRepoURL
-->
