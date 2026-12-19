---
source_sha: 457d3ed5509f6fcb6982616f657bc0a9b1efc33483d2e9123b67796e78104317
reviewed: true
---
# 服务器 API { #server-api }

服务器的 HTTP API 用 OpenAPI（Swagger 2.0）文件来描述，每个服务一个文件。
本页告诉您哪个文件夹里有什么，以及调用是怎样验证身份的；真正的参考是这些文件本身。

| 部分 | 内容 |
|---------|-------------|
| [编写播放客户端](playback-client.md) | 一次播放按顺序要调用的接口，写给从服务器播放媒体的应用。 |
| [Web 推送](web-push.md) | 让浏览器或原生应用订阅某个配置文件的通知、服务器发送的内容，以及原生应用需要的中继。 |
| [渲染插件界面](native-ui-client.md) | 需要调用的接口和渲染规则，写给要把插件以数据描述的界面画出来的应用。 |
| [公开 API](public/README.md) | 已登录用户能做的事：浏览、播放、收藏、提交请求。 |
| [管理 API](admin/README.md) | 服务器管理：配置、转码、备份、元数据、用户。 |
| [插件 API](plugins/README.md) | 插件管理、Webhook，以及插件界面为每个用户保存的偏好。 |

每个 `.swagger.json` 文件都可以导入任何 OpenAPI 工具（Swagger UI、Postman、Insomnia）。
HTTP 路由是根据 `proto/evey/v1/` 里的 gRPC 定义生成的，所以文件里的方法名就是它背后的 gRPC 方法。
只有一个文件例外：`public/streaming.swagger.json` 描述播放器直接加载的路由（文件本身、HLS 和 DASH、字幕、图片），它们不是 gRPC 方法。
这个文件是手写的，一旦它与代码中的路由和参数不再一致，就会有一个测试失败
（[ADR-0032](https://github.com/eveyproject/evey/blob/master/docs/adr/0032-streaming-routes-are-public-api.md)）。

## 身份验证 { #authentication }

可用于访问 API 的凭据有四种，都可以放在 `Authorization` 请求头里：

| 凭据 | 谁使用 | 怎样使用 |
|---|---|---|
| 会话令牌 | 通过应用登录的人 | `Bearer <token>`，登录时获得，由应用负责续期。 |
| API 密钥 | 脚本，代表创建它的管理员 | `Bearer evey_...`（`Bearer` 前缀可以省略）。有权限范围，可以撤销：[Webhook 与 API 密钥](../webhooks-api-keys.md)。 |
| 流令牌 | 播放器，只针对一个媒体 | 通过 `POST /api/v1/media/{id}/stream-token` 签发，只有该媒体的播放路由接受它。无法发送请求头的播放器把它放在 URL 里（`?token=`）；播放 URL 中的会话令牌会被拒绝。 |
| 插件令牌 | 插件的界面，经由宿主页面 | 为一个插件和一个用户签发，有效期五分钟，它可能带有该插件获准的其他权限范围，但只有对应到 `public` 和 `prefs` 的方法才接受它；其他所有方法都会拒绝它。插件的框架页面从不持有这个令牌：调用由宿主页面代为转发。 |

无论带有什么权限范围，插件令牌都无法调用任何管理方法
（[ADR-0003](https://github.com/eveyproject/evey/blob/master/docs/adr/0003-plugin-scoped-tokens.md)，
[ADR-0012](https://github.com/eveyproject/evey/blob/master/docs/adr/0012-plugin-token-deny-by-default.md)）。

## 重新生成 { #regeneration }

写给贡献者：生成的文件是根据 protobuf 定义重新生成的。`sync.py` 不会改动
`public/streaming.swagger.json`；它需要与所描述的路由一起手工修改。

```bash
buf generate --template buf.gen.local.yaml
python3 docs/api/sync.py
```

<!-- sources
session token, api key, plugin token: internal/adapters/driving/grpcapi/interceptors/auth.go - authenticate, authenticateAPIKey, authorizePluginToken
plugin token: internal/app/plugin/token_service.go - PluginTokenTTL ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes ; docs/adr/0003-plugin-scoped-tokens.md ; docs/adr/0012-plugin-token-deny-by-default.md
stream token: internal/adapters/driving/http/stream_token_handler.go ; internal/adapters/driving/http/helpers.go - tokenRedactMiddlewareFn, jwtQueryAllowed
generation: docs/api/sync.py ; buf.gen.local.yaml ; streaming spec: internal/contractguard/streaming_spec_test.go
-->
