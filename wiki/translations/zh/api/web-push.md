---
source_sha: 616d6311b5c8d1efda021d8505cd119747aef4318999b9b3e951cca2b7468bdf
reviewed: true
---
# Web 推送

Evey 用标准的 Web Push 协议，把一个配置文件的通知发送给订阅了它们的设备：
浏览器通过自己的 Push API 订阅，原生应用通过一个中继订阅
（[原生应用](#native-apps)）。服务器没有其他推送通道：它自身不含任何 APNs
或 FCM 客户端。

下面的每个调用都使用会话令牌（`Authorization: Bearer <accessToken>`，见
[编写播放客户端](playback-client.md#1-sign-in)）。这些路由在
[push.swagger.json](public/push.swagger.json) 中。

## 获取服务器密钥

```http
GET /api/v1/push/vapid-key
Authorization: Bearer <accessToken>
```

```json
{"publicKey": "BNc..."}
```

`publicKey` 是服务器的 VAPID 公钥：一个未压缩的 P-256 点，采用不带填充的
base64url 编码。它就是浏览器传给 `pushManager.subscribe` 的
`applicationServerKey`，也是原生应用用来校验消息 `Authorization` 头的密钥。
服务器在首次启动时生成这对密钥并保存在数据库中，私钥部分加密存储；环境变量
`VAPID_PUBLIC_KEY` 和 `VAPID_PRIVATE_KEY` 可以替换它们（两个都设或都不设）。
`publicKey` 为空表示服务器没有密钥：什么都不会送达。演示服务器会拒绝订阅，
也不发送任何内容。

## 订阅

```http
POST /api/v1/push/web/register
Authorization: Bearer <accessToken>
Content-Type: application/json

{
  "endpoint": "https://push.example.net/send/abc123",
  "keys": {"p256dh": "BOr...", "auth": "k3X..."},
  "consent": true
}
```

响应为 `{"ok": true}`。

- `endpoint` 是服务器将要投递的 URL；`keys.p256dh` 是设备的 P-256 公钥，
  `keys.auth` 是它的 16 字节认证密钥，两者都用 base64（标准或 URL 字母表，
  带或不带填充）。缺少字段时返回 400 `errors.push.endpoint_and_keys_required`，
  密钥无法解码时返回 400 `errors.push.invalid_key_encoding`。
- `consent` 会被接受但不会被读取：订阅本身就是同意。
- `platform` 说明 endpoint 不是浏览器时的去向：转发到 Apple 推送服务的中继用
  `"apns"`（[原生应用](#native-apps)）；其他情况为空或 `"web"`。其他任何值都返回
  400 `errors.push.invalid_platform`。再次注册该 endpoint 会替换它。
- **订阅属于一个配置文件。** 它按注册时所用会话令牌的账户和配置文件保存，
  只接收该配置文件的通知。
- **endpoint 就是键。** 再次注册服务器已知的 endpoint 会替换原来的记录：
  新的密钥，以及新调用的账户和配置文件。切换配置文件的设备需要重新注册，
  之后接收新配置文件的通知。
- 每个账户每分钟最多注册 10 个订阅；超过时返回 429
  `errors.push.too_many_registrations`。

## 列出与删除

| 路由 | 作用 |
| --- | --- |
| `GET /api/v1/push/subscriptions` | 账户的所有订阅，包括所有配置文件：`{"subscriptions": [{"endpoint": "...", "createdAt": "..."}]}`。 |
| `DELETE /api/v1/push/web/unregister?endpoint=...` | 从账户中移除该 endpoint。 |
| `DELETE /api/v1/push/subscriptions?endpoint=...` | 同上，只是名称不同。 |
| `GET /api/v1/push/consent` | 账户至少有一个订阅时返回 `{"pushConsent": true}`。 |
| `PUT /api/v1/push/consent` | `{"consent": false}` 删除账户的全部订阅；`{"consent": true}` 不做任何改变。 |
| `GET /api/v1/push/devices` | 已弃用，始终返回空列表。 |

缺少 `endpoint` 时返回 400 `errors.push.endpoint_required`。

## 服务器发送的内容

**何时。** 服务器为某个配置文件记录的每条通知（即
`GET /api/v1/notifications` 列出的那些）都会立即发送给该配置文件的每个订阅，
每个 endpoint 一个请求。不会重试：发送失败会写入日志，通知仍保留在应用内的列表中。

**如何。** 内容按照 RFC 8291 为该订阅加密，使用 RFC 8188 的 `aes128gcm` 内容
编码：盐值和服务器的一次性公钥放在请求体中，而不是请求头中。无论长度如何，
每条消息都会被填充到一个记录：4096 字节，对于以 `"platform": "apns"` 注册的订阅
则为 2048 字节；超出记录长度的文本会截短其 `body`。请求带有用服务器密钥签名的 VAPID
`Authorization` 头（RFC 8292）；其主体为 `VAPID_SUBJECT`（管理员未设置时为
`mailto:admin@localhost`）。服务器发送 `TTL: 0`，不发送 `Urgency` 和
`Topic`：推送服务可能会丢弃发往当时无法连接的设备的消息。

**内容格式。** 解密后是一个 JSON 对象：

```json
{"title": "New Movie: Spring", "body": "..."}
```

`title` 使用配置文件的语言（这里是一部新电影的英文标题）；`body` 是通知的
消息，即应用内列表显示的文字。发送端还支持一个可选的 `data` 字段（字符串
对象），但目前没有任何通知会设置它，因此它不会出现：客户端不应依赖它，
用户点击通知时应打开自己的通知列表。

**之后。** 返回 410 Gone 的 endpoint 会被立即删除，不再尝试。其他任何失败
（404、413、429、5xx、30 秒后超时）都会写入日志，订阅予以保留。

**只投递公共 endpoint。** endpoint 由客户端提供，因此服务器会解析其主机，并
拒绝连接私有、回环、链路本地、共享（CGNAT）、组播或保留地址。注册这样的
endpoint 会成功，但永远不会有任何内容送达。若管理员在 `HTTPS_PROXY` /
`HTTP_PROXY` 中配置了代理，则会使用该代理。

## 原生应用

原生应用以与浏览器相同的方式参与 Web Push：

1. 登录后，它为这次安装生成一对 P-256 密钥和一个 16 字节的认证密钥，并把私钥
   保存在设备上。
2. 它为设备注册一个订阅，以公钥作为 `p256dh`、以认证密钥作为 `auth`，并在
   切换配置文件后重新注册（订阅跟随最后一次注册时的配置文件）。
3. 退出登录时将其移除（`DELETE /api/v1/push/web/unregister`）。
4. 它用自己的私钥和认证密钥解密每条消息（RFC 8291，`aes128gcm`），并显示
   `title` 和 `body`。

两个平台的区别在于 endpoint 的来源。

**Android。** [UnifiedPush](https://unifiedpush.org/developers/intro/) 为应用提供标准的 Web Push endpoint：应用向一个分发器注册（用户安装的推送应用，或内置在应用中、经由 FCM 的分发器），并得到一个 endpoint URL，原样注册到 Evey，不带 `platform`。UnifiedPush 要求使用 Evey 所发送的 `aes128gcm` 编码。有些分发器在注册时需要服务器的 VAPID 密钥：把 `GET /api/v1/push/vapid-key` 返回的 `publicKey` 交给它们。

**iOS。** Apple 不为应用提供 Web Push endpoint，只有 APNs，因此需要中继在两者之间架桥：应用注册的 endpoint 是中继的一个 URL，其中包含设备令牌；中继把加密后的请求体放进一条通知转发给 APNs，由应用的通知服务扩展（notification service extension）解密。中继从不持有设备的私钥，因此只能看到密文和请求头，并且必须能通过公共地址访问。注册这样的 endpoint 时请带上 `"platform": "apns"`：APNs 负载上限为 4 KB，中继会重新编码请求体以放入其中，因此服务器把这类消息填充到 2048 字节而不是 4096 字节的记录。文本放不下的消息会截短 `body`，并以"…"结尾。一个接受 `aes128gcm` 的此类开源中继是 [Codeberg 上的 toot-relay 分支](https://codeberg.org/juandjara/toot-relay)：它的 endpoint 形如 `/relay-to/<environment>/<device-token>`，它把请求体以 base85 编码放进 APNs 负载的 `p` 键，并把 `TTL` 头转换为 APNs 过期时间，因此在 `TTL: 0` 下 APNs 只尝试一次，不会把消息留到以后。

<!-- sources
routes and checks: proto/evey/v1/push.proto ; internal/adapters/driving/grpcapi/push_handler.go - RegisterWebPush, isBase64, UpdatePushConsent, GetPushConsent
register limit: cmd/evey/grpc.go - PushRegisterRL
keys: cmd/evey/wire_helpers.go - resolveVAPIDKeys ; cmd/evey/wire_services.go ; internal/config/config.go - VAPIDConfig
per profile, upsert on endpoint: internal/adapters/driven/postgres/push_subscription_repo.go - Upsert
fan-out, 410 prune: internal/app/notification/push.go - persistAndDispatch, sendPush
payload, encryption, public addresses: internal/adapters/driven/webpush/sender.go - Send ; internal/pkg/ssrf/dialer.go - SafeHTTPClient
platform and record size: internal/domain/notification/model.go - ParsePushPlatform ; internal/adapters/driven/webpush/sender.go - recordSizeFor, fitPayload
web client: frontend/apps/web/src/lib/webpush.ts ; frontend/apps/web/public/sw.js
-->
