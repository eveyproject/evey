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
to one 4096-byte record, whatever its length. The request carries a VAPID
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

iOS and Android give a native app no Web Push endpoint of its own: their push
services are APNs and FCM. A relay bridges the two. The endpoint the app
registers is a URL of the relay that names the device token; the relay
receives the encrypted request from Evey and forwards the body to APNs or FCM
as it is. It never holds the device's private key, so it sees only ciphertext
and the headers. Because Evey connects only to public addresses, the relay
must be reachable on one.

Mastodon publishes two such relays:
[webpush-apn-relay](https://github.com/mastodon/webpush-apn-relay) for APNs and
[webpush-fcm-relay](https://github.com/mastodon/webpush-fcm-relay) for FCM. As
published, both expect the older `aesgcm` coding, with its `Crypto-Key` and
`Encryption` headers; Evey sends `aes128gcm`, which has neither. The APNs
relay's README says accepting `aes128gcm` is a one-line change; the FCM relay
requires the two headers. A relay for Evey must accept `aes128gcm`, and the app
must decrypt it. Every message is about 4 KB once padded: check it fits the
payload limit of the service the relay forwards to. With `TTL: 0`, a relay that
turns the TTL into an expiry asks APNs or FCM to deliver now or never.

<!-- sources
routes and checks: proto/evey/v1/push.proto ; internal/adapters/driving/grpcapi/push_handler.go - RegisterWebPush, isBase64, UpdatePushConsent, GetPushConsent
register limit: cmd/evey/grpc.go - PushRegisterRL
keys: cmd/evey/wire_helpers.go - resolveVAPIDKeys ; cmd/evey/wire_services.go ; internal/config/config.go - VAPIDConfig
per profile, upsert on endpoint: internal/adapters/driven/postgres/push_subscription_repo.go - Upsert
fan-out, 410 prune: internal/app/notification/push.go - persistAndDispatch, sendPush
payload, encryption, public addresses: internal/adapters/driven/webpush/sender.go - Send ; internal/pkg/ssrf/dialer.go - SafeHTTPClient
web client: frontend/apps/web/src/lib/webpush.ts ; frontend/apps/web/public/sw.js
-->
