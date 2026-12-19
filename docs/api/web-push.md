# Web Push

Evey sends the notifications of a profile to the devices that subscribed to
them, with the standard Web Push protocol: a browser subscribes through its
Push API, a native app through a relay ([Native apps](#native-apps)). The
server has no other push channel: it holds no APNs or FCM client of its own.

Every call below takes the session token (`Authorization: Bearer
<accessToken>`, see [Writing a playback client](playback-client.md#1-sign-in)).
The routes are in [push.swagger.json](public/push.swagger.json).

## Get the server key

```http
GET /api/v1/push/vapid-key
Authorization: Bearer <accessToken>
```

```json
{"publicKey": "BNc..."}
```

`publicKey` is the server's VAPID public key: an uncompressed P-256 point,
base64url without padding. It is the `applicationServerKey` a browser passes to
`pushManager.subscribe`, and the key a native app checks the `Authorization`
header of a push against. The server generates the key pair on its first start
and keeps it in its database, the private half encrypted; the
`VAPID_PUBLIC_KEY` and `VAPID_PRIVATE_KEY` environment variables replace them
(both or neither). An empty `publicKey` means the server has no key: nothing
will be delivered. A demo server refuses the registration and sends nothing.

## Subscribe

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

The answer is `{"ok": true}`.

- `endpoint` is the URL the server will post to; `keys.p256dh` is the
  device's P-256 public key and `keys.auth` its 16-byte authentication
  secret, both base64 (standard or URL alphabet, padded or not). A missing
  field answers 400 `errors.push.endpoint_and_keys_required`, a key that does
  not decode 400 `errors.push.invalid_key_encoding`.
- `consent` is accepted and not read: registering is the consent.
- `platform` says where the endpoint ends when it is not a browser: `"apns"`
  for a relay to Apple's push service ([Native apps](#native-apps)); empty or
  `"web"` otherwise. Any other value answers 400
  `errors.push.invalid_platform`. Registering the endpoint again replaces it.
- **A subscription belongs to a profile.** It is saved for the account and the
  profile of the session token that registered it, and it receives that
  profile's notifications only.
- **The endpoint is the key.** Registering an endpoint the server already
  knows replaces the earlier row: new keys, and the account and profile of the
  new call. A device that switches profile registers again and from then on
  receives the notifications of the new profile.
- An account may register 10 subscriptions a minute; past that the answer is
  429 `errors.push.too_many_registrations`.

## List and remove

| Route | What it does |
| --- | --- |
| `GET /api/v1/push/subscriptions` | The account's subscriptions, every profile included: `{"subscriptions": [{"endpoint": "...", "createdAt": "..."}]}`. |
| `DELETE /api/v1/push/web/unregister?endpoint=...` | Removes that endpoint from the account. |
| `DELETE /api/v1/push/subscriptions?endpoint=...` | The same, under another name. |
| `GET /api/v1/push/consent` | `{"pushConsent": true}` when the account has at least one subscription. |
| `PUT /api/v1/push/consent` | `{"consent": false}` removes every subscription of the account; `{"consent": true}` changes nothing. |
| `GET /api/v1/push/devices` | Deprecated, always an empty list. |

A missing `endpoint` answers 400 `errors.push.endpoint_required`.

## What the server sends

**When.** Each notification the server records for a profile (the ones
`GET /api/v1/notifications` lists) is sent at once to every subscription of
that profile, one request per endpoint. There is no retry: a delivery that
fails is logged and the notification stays in the in-app list.

**How.** The payload is encrypted for the subscription as RFC 8291 describes,
with the `aes128gcm` content coding of RFC 8188: the salt and the server's
one-time public key travel in the body, not in headers. Every message is padded
to one record, whatever its length: 4096 bytes, or 2048 for a subscription
registered with `"platform": "apns"`; a text too long for the record has its
`body` shortened. The request carries a VAPID
`Authorization` header (RFC 8292) signed with the server key; its subject is
`VAPID_SUBJECT` (`mailto:admin@localhost` unless the administrator sets it).
The server sends `TTL: 0` and no `Urgency` or `Topic`: a push service may drop
a message for a device it cannot reach at that moment.

**The payload.** Decrypted, it is a JSON object:

```json
{"title": "New Movie: Spring", "body": "..."}
```

`title` is written in the profile's language (here the English title of a new
movie); `body` is the notification's message, the text the in-app list shows. The sender also knows an optional `data` field (an object of
strings), but no notification sets it today, so it is absent: a client must
not depend on it, and opens its notifications list when the user taps one.

**What happens next.** An endpoint that answers 410 Gone is deleted at once
and never tried again. Any other failure (404, 413, 429, a 5xx, a timeout after
30 seconds) is logged and the subscription is kept.

**Only public endpoints.** The endpoint is given by the client, so the server
resolves its host and refuses to connect to a private, loopback, link-local,
shared (CGNAT), multicast or reserved address. Registering such an endpoint
succeeds, but nothing is ever delivered to it. A proxy set in `HTTPS_PROXY` /
`HTTP_PROXY` is used when the administrator configured one.

## Native apps

A native app takes part in Web Push like a browser does:

1. After sign-in, it generates a P-256 key pair and a 16-byte authentication
   secret for this installation and keeps the private key on the device.
2. It registers one subscription for the device, with the public key as
   `p256dh` and the secret as `auth`, and registers again after a profile
   switch (the subscription follows the profile it was last registered with).
3. On sign-out it removes it (`DELETE /api/v1/push/web/unregister`).
4. It decrypts each message with its private key and the secret (RFC 8291,
   `aes128gcm`) and shows `title` and `body`.

What changes between the two platforms is where the endpoint comes from.

**Android.** [UnifiedPush](https://unifiedpush.org/developers/intro/) gives an
app a standard Web Push endpoint: the app registers with a distributor (a push
app the user installs, or one embedded in the app that goes through FCM) and
receives an endpoint URL, which it registers with Evey as it is, without
`platform`. UnifiedPush requires the `aes128gcm` coding Evey sends. Some
distributors ask for the server's VAPID key at registration: give them the
`publicKey` from `GET /api/v1/push/vapid-key`.

**iOS.** Apple gives an app no Web Push endpoint, only APNs, so a relay bridges
the two: the endpoint the app registers is a URL of the relay that names the
device token, and the relay forwards the encrypted body to APNs inside a
notification that a notification service extension of the app decrypts. The
relay never holds the device's private key, so it sees only ciphertext and the
headers, and it must be reachable on a public address. Register such an
endpoint with `"platform": "apns"`: an APNs payload is capped at 4 KB and the
relay re-encodes the body to fit it in, so the server pads these messages to a
2048-byte record instead of 4096. A message whose text would not fit has its
`body` shortened, ending with "…". One open relay of this kind that accepts
`aes128gcm` is the [toot-relay fork on Codeberg](https://codeberg.org/juandjara/toot-relay):
its endpoints read `/relay-to/<environment>/<device-token>`, it puts the
body, base85-encoded, in the `p` key of the APNs payload, and it turns the
`TTL` header into the APNs expiry, so with `TTL: 0` APNs tries once and does
not keep the message for later.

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
