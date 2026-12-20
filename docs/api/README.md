# Server API

The server's HTTP API, described as OpenAPI (Swagger 2.0) files, one per
service. This index tells you which folder holds what and how a call is
authenticated; the files themselves are the reference.

| Section | Contents |
|---------|-------------|
| [Writing a playback client](playback-client.md) | The calls of one playback, in order, for an app that plays media from the server. |
| [Web Push](web-push.md) | Subscribing a browser or a native app to a profile's notifications, what the server sends, and the relay a native app needs. |
| [Rendering plugin interfaces](native-ui-client.md) | The calls and the rendering rules for an app that draws the interfaces plugins describe as data. |
| [Public API](public/README.md) | What a signed-in user can do: browse, play, collect, request. |
| [Admin API](admin/README.md) | Server administration: configuration, transcoding, backups, metadata, users. |
| [Plugin API](plugins/README.md) | Plugin management, webhooks, and the preferences a plugin's interface keeps per user. |

Every `.swagger.json` file imports into any OpenAPI tool (Swagger UI, Postman,
Insomnia). The HTTP routes are generated from the gRPC definitions in
`proto/evey/v1/`, so a method name in a file is the gRPC method behind it.
One file is the exception: `public/streaming.swagger.json` describes the
routes a player loads directly (the file, HLS and DASH, subtitles, artwork),
which are not gRPC methods. It is written by hand, and a test fails when it
stops matching the routes and parameters of the code
([ADR-0032](../adr/0032-streaming-routes-are-public-api.md)).

## Authentication

Four kinds of credential reach the API, all accepted in the `Authorization`
header:

| Credential | Who | How |
|---|---|---|
| Session token | A person signed in through an app | `Bearer <token>`, obtained by signing in and renewed by the app. |
| API key | A script, on behalf of the administrator who created it | `Bearer evey_...` (the `Bearer` prefix is optional). Scoped, revocable: [Webhooks and API keys](../webhooks-api-keys.md). |
| Stream token | A media player, for one media item | Minted with `POST /api/v1/media/{id}/stream-token`, accepted only by the streaming routes of that item. A player that cannot send a header puts it in the URL (`?token=`); a session token in a streaming URL is refused. |
| Plugin token | A plugin's interface, through the host page | Minted for five minutes for one plugin and one user, it may carry other scopes the plugin was granted, but only the methods mapped to `public` and `prefs` accept it; every other method refuses it. The frame never holds it: the host page proxies the calls. |

A plugin token can never reach an administration method, whatever its scopes
([ADR-0003](../adr/0003-plugin-scoped-tokens.md),
[ADR-0012](../adr/0012-plugin-token-deny-by-default.md)).

## Regeneration

For contributors: the generated files are regenerated from the protobuf
definitions. `sync.py` leaves `public/streaming.swagger.json` alone; edit it
by hand with the routes it describes.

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
