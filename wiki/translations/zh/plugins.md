---
source_sha: d1f18db41f6941dd9f26c328e9633edc572c69dc96f84fa9831c313b86c0ae1e
reviewed: true
---
# 插件 { #plugins }

本页面向管理员：怎样安装插件或主题，安装时您接受了什么，以及服务器允许它访问您主机上的哪些资源。
所有操作都在**管理 → 插件**里进行；写给插件作者的页面列在[本页末尾](#writing-a-plugin)。

插件为 Evey 添加它本身不具备的功能：首页上的一个栏目、播放器上的一层叠加内容、一个元数据来源、一个主题。
每个插件都是一个单独的进程，通过本机的套接字和服务器通信，受沙箱限制，并且只能使用它的清单（manifest）里声明的权限。
如果插件有界面，界面在页面里一个隔离的框架中运行。

<div class="evey-shot-pair" markdown>

<figure class="evey-shot" markdown="span">
  ![没有插件的首页](images/home-no-plugin.webp){ loading=lazy }
  <figcaption>没有插件（界面为英文）。</figcaption>
</figure>

<figure class="evey-shot" markdown="span">
  ![装了天气插件的首页](images/home.webp){ loading=lazy }
  <figcaption>装了示例天气插件：最上面多了一个栏目，在它自己的框架里绘制（界面为英文）。</figcaption>
</figure>

</div>

## 官方插件 { #official-plugins }

Evey 项目发布了下面这些插件和主题，每个都有自己的仓库。要安装其中一个，
把它的仓库链接粘贴到**安装插件**的**从 URL 安装**选项卡里：服务器会取最新的 release，
之后安装包会关联这个仓库来获取更新。它们的 release 用项目的密钥签名，这个密钥从一开始就受信任。

| 名称 | 类型 | 作用 | 仓库 |
| --- | --- | --- | --- |
| 天气 | 插件 | 在首页显示本地天气，背景是与之相符的天空。 | [evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) |
| Marquee | 插件 | 用您的媒体库拼成的海报墙，还有一个轮盘帮您挑选今晚看什么。 | [evey-plugin-marquee](https://github.com/eveyproject/evey-plugin-marquee) |
| Librarian | 插件 | 列出可能重复的影片，以及带编号的系列中缺少的影片。它只读取媒体库，从不改动任何文件。 | [evey-plugin-librarian](https://github.com/eveyproject/evey-plugin-librarian) |
| Switcher | 插件 | 从一台或多台服务器带来 Jellyfin 或 Plex 服务器上各个用户看过的内容，以及您选择的其他内容（[见下文](#import-watch-history-from-jellyfin-or-plex)）。 | [evey-plugin-switcher](https://github.com/eveyproject/evey-plugin-switcher) |
| CShell | 主题 | 终端风格：纯黑、琥珀色、等宽字体。 | [evey-theme-cshell](https://github.com/eveyproject/evey-theme-cshell) |
| 深蓝 | 主题 | 一个深蓝色的配色主题。 | [evey-theme-dark-blue](https://github.com/eveyproject/evey-theme-dark-blue) |

想自己写一个，可以从 [evey-plugin-template](https://github.com/eveyproject/evey-plugin-template) 这个仓库开始：一个最小的插件、它的测试，以及为其 release 签名的 workflow。

## 安装插件 { #install-a-plugin }

1. 在**管理 → 插件**里，打开**安装插件**，选择**插件文件 (.zip)**。如果作者提供了签名，
   把它加到**签名文件（.zip.sig，可选）**里。**从 URL 安装**选项卡则是通过 `https://` 链接安装；
   普通的 `http://` 链接或服务器上的路径会被拒绝（参见
   [安装包从哪里来](SECURITY.md#where-the-package-comes-from)）。
   在链接后面加上 `#sha256:<hash>`，下载的文件就会被核对。
   仓库链接 `https://github.com/<owner>/<repo>` 会安装其最新 release 的 zip，
   并用该 release 发布的 sha256 校验；之后插件会关联这个仓库来获取更新（参见
   [自动更新](#automatic-updates)）。
2. **预览并安装**会分析这个安装包，但不安装它。预览显示插件请求的**权限**和**能力**、
   **静态分析**的结果，以及（如果提供了签名）带有发布者的**签名**结论。插槽和主机会在更新时以及**安全仪表板**里显示。
3. 请把这份清单视为插件的约定范围：插件能做的事，只有这些。确认后，插件就会启动。

<figure class="evey-shot" markdown="span">
  ![演示服务器上的管理 → 插件](images/admin-plugins.webp){ loading=lazy }
  <figcaption><strong>管理 → 插件</strong>：可用的运行时、资源限制，以及每个插件各一张卡片（界面为英文）。</figcaption>
</figure>

如果分析在安装包里发现了严重的问题，不管您怎么回答，安装都会被拒绝。警告会显示出来，由您决定。
启动插件的运行时必须在服务器的镜像里：默认镜像带有 Python、Node.js、PHP、Ruby 和 Lua，`-nodejs` 镜像保留 Python 和 Node.js，
`-lean` 镜像只保留 Python，[其他运行时则要加进镜像](plugins/dev-setup.md#a-runtime-the-image-does-not-carry)。
**可用运行时**列出服务器找到的运行时，以及每个已安装插件所用的那个。

!!! tip "签名的插件"
    插件作者可以用 [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) 给 ZIP 签名，
    作者的公钥随包一起分发。Evey 自己检查签名（不需要 `cosign` 程序）：密钥在您的**受信任的发布者**列表里时显示**由 <发布者> 签名**，否则显示**已签名，未知密钥**和它的指纹（点一下即可信任），或者**未签名**、**无效**。
    更换密钥或去掉签名的更新，要等您明确接受。其余由策略决定：

    ```sh
    EVEY_PLUGINS_COSIGN_POLICY=enforce   # off | warn | enforce（默认）
    ```

    设为 `enforce` 时，只有受信任的发布者才能安装：Evey 项目的密钥一开始就受信任，其他发布者的密钥可以在安装预览里设为受信任。设为 `warn` 时，只显示结论，不阻止任何东西。插件作者请看
    [给插件签名](plugins/dev-setup.md#7-sign-your-plugin)。

## 更新插件 { #update-a-plugin }

在插件的卡片上，**从源更新…**接收新 ZIP 的 `https://` 链接，并显示同样的预览。
更新的版本号必须比已安装的高。如果更新请求了新的权限、能力、插槽或主机，预览会显示**此更新请求新权限**，
并列出差别：在您选择**批准并安装**之前，什么都不会生效。被分析的安装包就是被安装的安装包：
真正应用更新时，会再核对一次它的哈希值。

来源也可以是插件的仓库链接：此时预览的是它的最新 release。

### 自动更新 { #automatic-updates }

通过仓库链接，或该仓库的某个 release 链接安装的插件，会关联这个仓库。插件卡片的
**更新**部分显示所关联的仓库（**更改**可以指定另一个仓库，或不关联任何仓库）、
默认开启的**自动更新**开关，以及上一次检查的结果。Evey 在启动几分钟后查看最新
release，之后每小时一次；**立即检查**会马上查看。

较新的 release 在任何代码运行之前都会先经过判断：

| release 包含的内容 | 结果 |
|---|---|
| 没有任何新内容：没有新的权限、能力、显示位置或主机，没有新类型的分析警告，签名密钥相同 | 自动安装：**已自动安装 … 版本**。 |
| 有新内容（某个权限、某个主机、主题与插件之间的转换、另一种语言）、预发布版本、未签名的已安装版本，或开关已关闭 | **… 版本等待您批准**，管理员会收到通知。**查看**会打开常规的更新预览，您在其中批准这些差异。 |
| 静态分析拒绝的代码 | **… 版本已被拒绝**，并附上原因，管理员会收到通知。它既不会自动安装，也不能手动安装。 |

未签名的插件永远不会自动更新：接管了其仓库的人可能发布分析无法发现的代码，只有
一把他不持有的签名密钥才能阻止他。每个 release 只发送一次通知，而不是每小时一次。
检查会访问 GitHub API，并且只从该仓库的 release 文件下载，不会从其他任何地方下载。

仓库是按 GitHub 为其分配的永久编号关联的，而不是按名称：重命名或转移后的仓库
仍然会被关联，而重新注册一个被弃用名称的人不会因此被关联。通过仓库链接安装时，
安装的是预览中显示的 release，即使在此期间发布了更新的版本。已经判断过的
release 在任一方都没有变化之前不会被重新下载。Evey 不使用令牌访问 GitHub，
每个地址每小时可发送 60 次请求：每个关联的插件每小时一次；配额用尽时，检查会
停止，直到下一次运行。

## 管理已安装的插件 { #manage-the-installed-plugins }

每张卡片都显示插件的状态（**已启用**或**已禁用**），并提供下列操作。当正在运行的插件自启动以来发送过插件 API 的已弃用字段时，会出现 **已弃用的 API** 徽章：插件照常工作，徽章的提示会指出该字段及其替代项。请更新插件，或请作者改用当前字段。

| 操作 | 作用 |
| --- | --- |
| **已启用** / **已禁用** | 启动或停止插件的进程。被禁用的插件保留它的文件和配置。 |
| **配置** | 插件声明的设置（一个 API 密钥、一个城市、一个单位……）。机密字段以遮盖的方式显示，永远不会再发回浏览器。 |
| **日志** | 插件通过主机写下的最后几行。 |
| **元数据** | 仅限元数据插件：它替换的字段，以及获取已有媒体库（[见下文](#metadata-plugins)）。 |
| **卸载** | 删除插件的进程、文件和它保存的数据。 |

页面顶部的**资源限制**为每个插件进程设定上限。面板里的值就是默认值；
如果面板从来没有保存过，就由环境变量来设定它们。

| 字段 | 默认值 | 环境变量 |
| --- | --- | --- |
| **最大内存（MiB）** | 256 | `EVEY_PLUGINS_MEMORY_MB` |
| **最大进程数** | 64 | `EVEY_PLUGINS_PIDS_MAX` |
| **最大磁盘 (MiB)** | 100 | `EVEY_PLUGINS_DISK_MAX_MB` |
| **CPU 优先级（nice，0-19）** | 10 | `EVEY_PLUGINS_CPU_NICE` |
| **沙箱模式** | `auto` | `EVEY_PLUGINS_SANDBOX_MODE` |

内存、进程和磁盘的限制在监控程序下一次检查时生效，超出限制的插件会被停止；
CPU 优先级对之后启动的插件生效；更改沙箱模式会立即重启正在运行的插件。`0` 会为内存和进程恢复默认值；只有磁盘限制把 `0` 当作关闭。

**安全仪表板**按插件保存分析发现的问题、签名结果和最近一次错误。它的**主机沙箱**一行显示这台机器上实际生效的沙箱模式：
如果显示 `basic`，说明主机无法按路径隔离文件系统，[插件沙箱设置](plugins/sandbox-deployment.md)说明了要改什么。

插件默认是开启的。`EVEY_PLUGINS_ENABLED=false` 会关闭整个插件子系统。

## 元数据插件 { #metadata-plugins }

元数据插件（能力 `metadata.provider`）从 TMDB 之外的来源，为您的电影和剧集提供它自己的文本。它不会取代 TMDB：每部作品仍由 TMDB 识别，演职员、图片、评分、合集和翻译也仍来自 TMDB。插件的文本与 TMDB 的文本分开保存，并逐个字段地显示在 TMDB 文本的位置上。

观众看到的内容，按优先级从低到高：

1. TMDB 的文本，在 TMDB 有观众所用语言时使用该语言；
2. 插件在该语言下的文本，仅限插件被允许替换的字段；
3. 您自己对该作品的修改（在其页面上的 **编辑元数据**），始终优先。

插件卡片上的 **元数据** 用于在 **标题**、**简介** 和 **宣传语** 中选择插件替换的字段。在您做出选择之前，插件替换简介和宣传语，从不替换标题。修改会立即作用于插件已经提供的内容，不会重新获取任何内容。

每部电影和剧集在被识别或刷新时都会向插件查询。同一面板上的 **为整个媒体库获取** 会逐个查询媒体库中已有的作品，显示进度，并在结束时显示找到了多少、多少没有响应。从 TMDB 刷新作品永远不会覆盖插件的文本；禁用插件会隐藏这些文本，卸载插件会删除这些文本。

季和单集仍使用 TMDB 的文本，搜索也仍然匹配 TMDB 的标题。

## 让插件访问您网络中的一台服务器 { #give-a-plugin-access-to-a-server-of-your-network }

拥有 `network.lan` 权限的插件可以与您授予它的、您自己网络中的服务器通信：Jellyfin、Plex、NAS，一台或多台。
它的清单不指定任何服务器：安装之后，由您在插件页面上的**你网络中的服务器**里逐台添加，在您添加之前，
插件什么也访问不到。插件永远不会知道服务器的地址和密钥；它向 Evey 服务器请求其某台服务器上的一个路径，其余部分由 Evey 补上。

每台服务器都是一张独立的卡片，带有名称、类型和地址：**添加服务器**会打开下面的表单，并多出两个字段。**标签**是您给它起的名字
（“客厅的 Jellyfin”），必填，且在该插件内唯一。**服务器类型**（*自动检测*、*Jellyfin*、*Plex*）告诉插件它在与什么通信；
选择一种类型也会预先选好发送其密钥的方式。保持为*自动检测*时，插件会自行判断。

1. 在**服务器地址**里**输入服务器的地址**，包括协议、主机和端口：`http://192.168.1.10:8096`、`https://192.168.1.10:8920`，或者同一 Docker 网络中某个容器的名称 `http://jellyfin:8096`。
   如果工具不是在主机根路径、而是在某个路径下响应（**URL Base** 为 `/radarr` 的 Radarr、在反向代理 `/radarr` 后面的 Radarr、在 `/radarr` 和 `/sonarr` 下提供多个工具的同一主机），请在端口后加上这个路径：`http://192.168.1.20:8264/radarr`。
   Evey 会把它放在插件请求的每个路径前面，插件永远看不到它：调用 `/api/v3/movie` 的插件会到达 `/radarr/api/v3/movie`。
   如果服务器可能把该路径读成另一个路径（`..`、`..;`、用 `%` 编码的 `/`、`\` 或 `.`、`%c0`、`%c1`），它会被拒绝；地址中的查询、片段以及用户名和密码也一样。
   **检查**会连接它，并显示 Evey 找到的信息。
2. **确认地址**（**这个地址是我的服务器**）。检查会显示该名称解析到的 IP 地址。Evey 只连接这个地址，不连接其他地址：
   如果这个名称之后指向别处（新的 DHCP 租约、修改过的 DNS 记录），插件的请求会被拒绝，卡片会提示地址已变更，
   直到您确认新的地址。Evey 所在 Docker 网络中某个容器的名称（容器自己的名称，不是网络别名）是例外：容器的地址在每次重启时都会变化，
   所以 Evey 在每次请求时重新识别这个容器，并且只连接它；没有需要确认的地址。其他不带点的名称和普通名称一样需要确认。
3. **通过 HTTPS 时，确认证书。** 检查会显示证书公钥的 SHA-256 指纹，以及它的主体和到期时间。
   请把它与您服务器的证书核对。确认之后，Evey 只接受这把密钥，不接受其他密钥。正因如此，
   自签名证书或 Plex 为 `*.plex.direct` 签发的证书才能使用：这两者都无法像公共网站的证书那样验证，
   所以您确认的密钥就是检查本身。获得新密钥的服务器（重新安装、用新密钥续期的证书）会被拒绝，
   直到您确认新的指纹。允许使用普通 HTTP，但会有警告：此时密钥和数据以未加密方式穿过您的网络。
4. **提供密钥，并说明它的发送方式。** 在**服务器类型**中选择您的服务器，把密钥粘贴到**密钥**里，
   然后点**授予访问权限**。其他服务器请选择**自定义**：在**密钥发送方式**中选择**放在请求头中**或
   **放在查询参数中**，在**请求头或参数名称**中输入名称；服务器需要的不只是密钥本身时，
   在**发送的值**中写出完整的值，在密钥的位置写一次 `{key}`。
   插件的 README 会说明它需要什么；两种常见服务器如下：

    | 服务器类型 | 发送形式 | 密钥 |
    | --- | --- | --- |
    | Jellyfin（Authorization 请求头） | 请求头 `Authorization: MediaBrowser Token="<密钥>"` | 在 Jellyfin 的 **Dashboard > API Keys** 中创建的 API 密钥。 |
    | Jellyfin（ApiKey 查询参数，备用方案） | 查询参数 `ApiKey` | 同一个 Jellyfin API 密钥。仅当请求头到不了 Jellyfin 时使用（见下文）。 |
    | Plex（X-Plex-Token） | 查询参数 `X-Plex-Token` | 服务器所有者的令牌。 |

    密钥保存在 Evey 服务器上，不会再显示，也只会发送给那台服务器：一台服务器的密钥永远打不开另一台。
    **更改**用于修改授权；更改地址会丢弃密钥：需要重新输入。

**插件可以调用的内容**在表单上方列出其清单为该服务器声明的每个调用，一个方法加一个路径（`POST /api/v3/movie`、`GET /api/v3/rootfolder`）。
密钥通常能打开整个服务器，包括删除；Evey 会在调用发出前拒绝任何不在这份列表中的调用。
只读的插件只列出 `GET` 调用。
新增调用的更新会像新权限一样等待您确认。

插件收到的是那台服务器返回的内容，插件可能会在它的小部件里把这些内容展示给非管理员用户。
只把服务器授予您信任的插件，信任它能处理那把密钥可以读取的内容。

**撤销**会立即删除该服务器，连同已保存的密钥、其用户的对应关系和它上一次导入的报告；插件的其他服务器保持原样。
增加或删除权限的插件更新会删除它的每一台服务器，您在阅读新的权限之后再重新授予。
每一次授予、更改和撤销都会写入审计日志，但不包含密钥。

## 把已批准的请求交给插件 { #hand-approved-requests-to-a-plugin }

具有 `request.fulfiller` 能力的插件可以接收您批准的媒体请求，并转交给您网络中的某个工具，例如电影用 Radarr、电视剧用 Sonarr、音乐用 Lidarr。
您在**管理 → 媒体请求**中选择它，并在那里跟踪它接收的每个请求（[请求](administration/users.md#requests)）。
同一时间只有一个插件接收请求。

插件会收到您批准的每一条电影、电视剧或音乐请求，而且只收到这些：待处理、已拒绝或已推迟的请求永远不会到达它，已安装但未被选中的插件什么都收不到。
它收到请求的标题、年份、类型、id（TMDB、TVDB、IMDb，音乐则为 MusicBrainz）、季，以及一个指向请求者的不透明引用：同一个人发给此插件的所有请求都相同，对任何其他插件都不同；不会收到请求者的名字，也不会收到关于您的用户、他们的其他请求或您的备注的任何其他内容。
它通过您在**你网络中的服务器**中授予它的服务器访问工具（[见上文](#give-a-plugin-access-to-a-server-of-your-network)），只能使用清单列出的调用，并且只报告交给它的请求，直到每一条结束。
对其他请求的报告，或在您选择了另一个插件之后的报告，都会被拒绝并写入审计日志。

自动化仍是另一条路：在**请求：已批准**上设置一个 webhook，不需要插件（[自动化](administration/automations.md)）。

## 从 Jellyfin 或 Plex 导入观看历史 { #import-watch-history-from-jellyfin-or-plex }

Switcher 插件读取 Jellyfin 或 Plex 服务器上每个用户看过的内容，Evey 则在您选择的档案中标记相同的电影和单集：
是否看过、播放停在哪里、看了几次，以及什么时候看的。它可以同时持有多台服务器，例如一台 Jellyfin 和一台 Plex：
每一台在插件页面的卡片里都有自己的对应关系、自己的模拟和自己的报告。

**导入会复制什么。** 观看历史，始终复制。此外，只有在您为某个用户勾选时才复制：音频和字幕语言、收藏、喜欢和不喜欢、播放列表、头像、家长限制，以及媒体库访问权限。

**它从不触碰什么。** Evey 的作品及其识别结果、任何已看过的内容（导入从不取消已看标记）、密码，以及只被读取的源服务器。

1. 从[官方插件](#official-plugins)中**安装 Switcher**。它会请求 `network.lan` 和 `history.import`。
2. 按照[上文](#give-a-plugin-access-to-a-server-of-your-network)**把您的服务器授予它**，每台服务器一张卡片。
3. **对应用户。** 通过插件卡片上的链接，在管理后台打开插件自己的页面，再打开要从中导入的那台服务器的卡片。**加载用户**会列出该服务器的用户。为每个用户选择其历史要写入的
   **Evey 用户**和**档案**，然后保存对应关系。保持为**不导入**的源用户会被跳过：不会写入他们的任何内容。
   来源有头像和语言设置时，列表也会显示每个用户的头像和语言设置。当某个源用户的名称恰好与一个 Evey 用户相同时，会建议该用户，并建议其同名档案，否则建议其默认档案：在您保存之前，什么都不会保留。
4. **模拟。** 插件在后台逐个读取每个已对应用户的历史，Evey 计算导入会改变什么，此时还不写入任何内容。同一个插件同一时间只运行一次模拟：下一台服务器的模拟要等到它结束。
   此时两台服务器的预览可以并排等待，各自单独应用。
5. **查看预览。** 按用户列出：新标为已看的媒体、新增的续播位置、导入将替换的 Evey 位置（单独显示：来源中较新的位置胜过 Evey 中较旧的位置）、因更新而保留的 Evey 位置、在 Evey 已标为看过的作品上提高的播放次数、更新的最后观看日期，以及未找到的媒体。排除某个用户即可让他不参与这次导入。
   下面列出您可以追加的类别，每个都带一个默认不勾选的复选框，只在有事可做时才显示：
   - **语言**：当来源的音频或字幕语言与档案的不同时。
   - **收藏**：新增的收藏；收藏永远不会被移除。
   - **喜欢**：只在档案没有意见的地方设置；Evey 中已有的其他意见会被保留。
   - **播放列表**：按名称对应到档案上：新的播放列表会用找到的媒体按来源的顺序创建；已存在的播放列表会补上它缺少的媒体。同名的智能播放列表保持不变。
   - **头像**：来源的头像替换档案的头像。
   - **家长限制**：来源的年龄限制和被屏蔽的标签替换档案的设置，并开启家长控制。PIN 码和儿童档案标记永远不会被改变：在不是儿童档案的档案上，限制只有在它设置了 PIN 码之后才生效。
   - **媒体库访问权限**：针对 Evey 用户，因此作用于其每一个档案。来源的媒体库按名称与您的媒体库对应，否则按其文件夹名称对应；没有对应项的会被标出。当对应到同一个 Evey 用户的两个源用户看到的媒体库不同时，不提供此项。
6. **应用。** Evey 为未被排除的用户严格写入预览所显示的内容，以及您勾选的类别：语言写入档案设置以及 Evey 用来选择音轨和字幕轨的设置，其余按上文所述写入。预览在一小时内可以应用。当模拟之后某个档案播放了其中的媒体、应用要写入的某个档案、用户或播放列表发生了变化，或某个包含在内的用户的对应关系发生了变化时，应用会被拒绝：请重新模拟，新的预览从当前状态开始。在此期间您设置的收藏或喜欢会直接保留。**放弃** 会删除预览，不写入任何内容。
7. **阅读已应用导入的报告**：何时由谁应用，然后每个被包含的用户一句话，说明其得到了什么（变为已看的标题、新增或替换的续播位置、增加的播放次数，以及写入的可选类别，例如新增的收藏或创建的播放列表），提醒没有取消任何已看，以及收到的记录如何分为已写入、已是最新和在 Evey 中未找到。下方列出未找到的媒体（前面的会连同标题和年份列出）、未对应的用户，以及某个源用户遇到的错误。

再次运行是安全的：导入永远不会取消标记已看过的内容，永远不会降低播放次数，也永远不会替换更近的日期，
所以第二次运行不会改动第一次已经做过的任何事，只会补上此后看过的内容。

**如何找到媒体。** 先按文件：文件在其媒体库中的路径，然后是文件名和大小。这样找到的文件起决定作用，即使源服务器的 ID 指向另一部作品，Evey 自身对该作品的匹配也永远不会被改变。
没有文件时，按源服务器所知道的 ID（TMDB、IMDb、TVDB），再按标题和年份（源服务器不知道年份的电影只按 ID 查找）。
单集先通过它的文件找到，否则通过它的剧集找到，再按季和集号找到。同时存在于您两个媒体库中的媒体会在两个库中都被标记。
Evey 找不到的媒体会列在报告中，不会为它写入任何内容：请检查它在 Evey 中的匹配，然后再次运行导入。

**每种来源能提供什么。** 两种服务器都不提供电子邮件地址，因此建议只按名称进行。语言以 Evey 存储的两字母代码导入；来源未设置的语言，或 Evey 不认识的语言，不会显示。

- **Plex。** 插件只与您的服务器通信，从不访问 plex.tv，使用的是所有者的令牌。对于服务器所有者，它读取完整的状态：
  是否看过、续播位置、播放次数和日期。对于其他账户（受管用户、在该服务器上播放过的朋友），Plex 的历史中只保留
  播放到结尾的记录：这些记录会以已看过的状态导入，带有次数和日期，但没有续播位置，而未经播放、手动标记为已看过的内容会被遗漏。
  如果 Plex 的 **Secure connections** 设置为 **Required**，请使用 `https` 地址：普通的 `http` 会被拒绝。即使服务器没有关联任何 Plex 账户，也请填写令牌：这样的服务器只对它认为是本地的网络免令牌应答，而在 Docker 中，这只是它第一个网络的子网，因此来自另一个 Docker 网络的请求会收到 *401*。
  保存在 plex.tv 上的头像（关联了 Plex 账户时的常见情况）不会显示：插件不访问互联网。
  服务器本身不保存收藏，因此不会导入收藏；播放列表是所有者的，8 分及以上的评分算作喜欢，2 分及以下的算作不喜欢；账户的家长限制和媒体库访问权限保存在 plex.tv 上，因此都不提供。
- **Jellyfin。** 每个用户的完整状态，包括头像、语言设置、收藏、喜欢（没有喜欢或不喜欢的评分不算）、播放列表、家长限制和媒体库访问权限。请使用**Jellyfin（Authorization 请求头）**服务器类型。从 Jellyfin 12 起，`X-Emby-Token` 和 `api_key` 默认会被拒绝。**Jellyfin（ApiKey 查询参数，备用方案）**服务器类型也可用，但它会把密钥放进 URL，代理的日志可能会留下它：只有在请求头到不了 Jellyfin 时才选择它，例如在会删除或替换 `Authorization` 的反向代理之后。Evey 绝不会自行切换到它：在您更改服务器类型之前，*401* 始终是 *401*。

!!! tip "Jellyfin 返回空的 503"
    当 Jellyfin 的 **LAN networks** 已填写且远程连接已关闭时，Jellyfin 会以空的 `503` 拒绝这些网络之外的任何客户端，
    而位于自己 Docker 网络中的 Evey 就在这些网络之外。请在 Jellyfin 的 **Dashboard > Networking** 中，
    把 Evey 的 Docker 子网加入 **LAN networks**，或者允许远程连接。子网可以用
    `docker network inspect <network> --format '{{(index .IPAM.Config 0).Subnet}}'` 查看。

## 插件在您的主机上能做什么 { #what-a-plugin-can-do-on-your-host }

不管它的清单怎么写，一个插件：

- 只看得到它自己的目录，看不到服务器的数据，也看不到媒体文件；
- 没有直接的网络访问：有 `network` 权限的插件，也只能经过服务器、用 `GET` 和 `HEAD` 访问它声明过的主机；有 `network.lan` 权限的插件，只能访问您授予它的、您网络中的那些服务器，别的都访问不到；
- 不能启动子进程，除非它声明了 `subprocess`；
- 受上面那些资源限制的约束；如果主机允许，还会以一个单独的用户运行。

它的界面只能出现在清单声明的插槽里：首页的一个栏目或顶部的大图区域、媒体库或详情页的一个侧边面板、
播放器上的一层叠加内容、外观设置、导航侧栏的底部，或者管理菜单里的一个条目（点开是插件自己的页面）。
插件永远不能在登录、初始设置、安全相关的页面或现有的管理页面里绘制任何东西。在它的框架里，
它无法访问页面、您的 Cookie 或您的会话：它从服务器读取的内容，都要经过一个短时有效的令牌，
这个令牌只限于它可以申请的两种权限（`public`：媒体标题和海报的安全视图；`prefs`：当前用户在它自己命名空间里的偏好设置）。

插件可以申请的权限列在[权限与插槽](plugins/security-model.md)里。沙箱怎样工作，以及它仍然无法防止什么，
见[插件沙箱与威胁模型](SECURITY.md)。

!!! warning "服务器检查插件连接的目标，而不检查它发送的内容"
    一旦某个主机出现在插件的列表里，服务器就无法检查插件发给它的内容。安装第三方插件之前，
    请像对待任何软件一样先审查它，并把它的主机列表看作可能收到您媒体库标题的各方的名单。

## 主题 { #themes }

主题是一个 `kind: theme` 的安装包，没有进程：一个样式表，还可以带一个在隐藏框架中受限运行的脚本。
它也是通过同一个**安装插件**对话框安装的；样式表在安装时会被清理。之后，每个用户在**设置 → 外观 → 主题**里选择它。
主题可以包含什么，见[主题](themes.md)。

项目自己的主题列在[官方插件](#official-plugins)里。

## 编写插件 { #writing-a-plugin }

| 页面 | 内容 |
| --- | --- |
| [编写插件](plugins/dev-setup.md) | 一步一步做出第一个插件，安装调试循环、签名、发布。从这里开始。 |
| [插件 API 参考](plugins/api-reference.md) | 清单、后端调用和数据存储、界面的 `evey.*` 桥接接口。 |
| [权限与插槽](plugins/security-model.md) | 清单可以声明什么，安装时检查什么，访问外部的规则，各个插槽。 |
| [主题](themes.md) | 用 CSS 和一个沙箱里的脚本重新设计界面的样式。 |
| [Webhook 与 API 密钥](webhooks-api-keys.md) | 不写插件，也能把 Evey 和其他工具集成起来。 |

<!-- sources
official plugins, install by repository link whatever the kind, project key trusted: github.com/eveyproject (evey-plugin-weather, evey-plugin-marquee, evey-plugin-librarian, evey-theme-cshell, evey-theme-dark-blue, evey-plugin-template - plugin.yaml) ; internal/app/plugin/install_source.go - resolveInstallSource, followRepository ; migration 000196
install dialog, from URL with #sha256: i18n admin.plugins.installPlugin, pluginFileZip, sigFileOptional, fromUrl, installFromUrlHint, previewInstall, staticAnalysis ; internal/app/plugin/install.go - downloadIfURL, CheckRequestedSource ; internal/adapters/driving/grpcapi/admin_plugin.go - InstallPlugin, PreviewPluginUpdate, ApplyPluginUpdate ; i18n admin.plugin.updateSourceLabel
critical findings refuse, warnings: internal/app/plugin/install.go - validateStagedPlugin, checkEscalatedWarnings ; i18n admin.plugins.blockedByAnalysis, installAnyway
runtimes: internal/adapters/driven/pluginrunner/runtime_availability.go - runtimeBinaries ; i18n admin.plugins.availableRuntimes
cosign policy: internal/config/config.go - CosignPolicy, CosignPublicKey ; internal/adapters/driven/pluginrunner/cosign.go
update, version higher, escalation, hash re-checked: internal/app/plugin/install.go - resolveExistingPlugin ; internal/app/plugin/update.go - ApplyUpdate ; internal/app/plugin/permissions.go - DiffPermissions ; i18n admin.plugin.update, admin.plugins.permissionEscalation.*
card actions: i18n admin.plugin.enabled, disabled, config, logs, uninstall, metadata.title ;
deprecated API badge: frontend/apps/web/src/features/admin/PluginCard.tsx ; i18n admin.plugin.deprecatedApi, deprecatedApiHint ; internal/domain/plugin/api_usage.go
metadata plugins: internal/app/metadata/enricher.go - enrichPluginTexts, takesPluginTexts ; internal/app/library/query_service.go - GetMediaItemTranslations, pluginTextsFor ; internal/domain/library/plugin_text.go - OverlayPluginTexts ; internal/adapters/driving/grpcapi/media_item_overlay.go - overlayItems (admin edits after) ; internal/domain/plugin/metadata_fields.go - DefaultMetadataFields ; internal/adapters/driven/postgres/plugin_text_repo.go - DisplayedForLocale (enabled plugins only) ; migration 000182 (ON DELETE CASCADE) ; internal/app/metadata/plugin_text_refresh.go ; i18n admin.plugin.metadata.* ; search: internal/app/library/search_reindex.go (TMDB translations only)
 secrets masked: internal/domain/plugin/model.go - IsSecretConfigField ; internal/adapters/driving/grpcapi/admin_plugin.go
resource limits defaults and env: internal/config/config.go - Plugins (MemoryMB, PIDsMax, DiskMaxMB, CPUNice, SandboxMode) ; i18n admin.plugins.resourceLimits.*
security dashboard, host sandbox: i18n admin.plugins.security.* ; internal/app/plugin/security_dashboard_service.go
plugins enabled flag: internal/config/config.go - PluginsEnabled
fetch broker GET/HEAD: internal/adapters/driving/pluginhost/fetch.go - Fetch
subprocess: docs/plugins/security-model.md (Permissions catalog)
slots: internal/domain/plugin/slots.go - AllowedSlots
scoped token, public/prefs: docs/adr/0012-plugin-token-deny-by-default.md ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes
theme selection: frontend/apps/web/src/features/user/ThemeSettings.tsx ; i18n common.appearance, common.theme
LAN destination: proto/evey/v1/admin_plugin.proto - ListPluginLanDestinations, GetPluginLanDestination, ProbePluginLanDestination, SetPluginLanDestination ; internal/app/plugin/lan_destination.go - MaxLanSources, checkLabelAndKind, pickSource ; internal/domain/plugin/lan_destination.go - NormalizeLanLabel, NormalizeLanServerKind ; migration 000205 ; internal/adapters/driving/pluginhost/fetch_lan.go - FetchLan ; internal/pkg/ssrf/lan.go ; frontend/apps/web/src/features/admin/PluginLanDestination.tsx ; i18n admin.plugin.lan.*
history import: internal/app/historyimport/ (resolve.go - Resolve, tally, preview.go - ApplyChoices, sourceinfo.go - AvatarDataURL, NormalizeLanguage, EffectiveLanguages, extras.go - previewExtras, resolveSourceLibraries, gatherExtras, writeExtras, libraryConflicts) ; internal/adapters/driven/postgres/history_import_extras.go ; internal/pkg/avatarfile ; proto/evey/v1/admin_plugin.proto - StartHistoryImportPreview, GetHistoryImportPreview, ApplyHistoryImport, DiscardHistoryImportPreview, GetHistoryImportStatus ; frontend/apps/web/src/features/admin/PluginHistoryImport.tsx ; i18n admin.plugin.historyImport.*
automatic updates: internal/app/plugin/auto_update.go - AutoUpdater, updateFromRelease ; install_source.go - resolveInstallSource, followRepository, settleUpdateState ; internal/adapters/driven/pluginrelease/github.go ; frontend/apps/web/src/features/admin/PluginAutoUpdate.tsx ; i18n admin.plugin.autoUpdate.*, common.notifications.pluginUpdateHeld, pluginUpdateRefused
-->
