# Evey Plugin SDK - Node.js

Proto file for Evey plugin development. Loaded at runtime via `@grpc/proto-loader`.

## Usage

```js
const protoLoader = require("@grpc/proto-loader");
const grpc = require("@grpc/grpc-js");
const pkgDef = protoLoader.loadSync("plugin_api.proto", { keepCase: true });
const proto = grpc.loadPackageDefinition(pkgDef).plugin.v1;
```

## Plugin API version 2

Declare `api_version: "2"` in `GetCapabilities`. The API then uses only
strings, `int32`, `double`, booleans, messages, lists and string maps: an
event's payload arrives as a JSON object in `payload_json` and its date as an
RFC 3339 string in `occurred_at`; an answer goes in its typed field
(`metadata`, `history_users`, `history_export`) or, for an event without one,
as a JSON object in `result_json`. Never use the `google.protobuf.Struct`
fields (`payload`, `timestamp`, `result`): they are deprecated, and Evey
0.2.0 refuses to start a plugin that does not declare version 2.

```js
const pluginImpl = {
  GetCapabilities(_call, callback) {
    callback(null, { api_version: "2", capabilities: [{ name: "metadata.provider" }] });
  },
  OnEvent(call, callback) {
    const { event_type, payload_json, occurred_at } = call.request;
    if (event_type !== "metadata.request") return callback(null, { handled: false });
    const req = JSON.parse(payload_json || "{}"); // {media_item_id, type, title, year, ...}
    console.log("asked at", occurred_at, "for", req.title);
    callback(null, { handled: true, metadata: { texts: [{ locale: "fr", overview: "..." }] } });
  },
};
```

## A server of the administrator's network

With the `network.lan` permission, `FetchLan` reaches the one server the
administrator granted to the plugin. The plugin gives a path; the host adds the
scheme, the host, the port and the API key, which the plugin never sees.

```js
const host = new proto.HostService(`unix:${process.env.EVEY_HOST_SOCK}`, grpc.credentials.createInsecure());

host.FetchLan({ path: "/Users", method: "GET", headers: { Accept: "application/json" } }, (err, res) => {
  if (err) return console.error(err.code, err.details); // FAILED_PRECONDITION: no destination granted
  if (res.truncated) return console.error("answer over 8 MiB");
  const users = JSON.parse(res.body.toString("utf8"));
});
```

## Watch history import

With the `history.import` permission, the server sends two events to
`OnEvent` while the administrator runs an import: `history.users` (answer the
source server's users in `history_users`) and `history.export` (send one
user's history with `ImportWatchHistory`, at most 500 records per call, then
answer in `history_export`). Calls made outside a running import are refused
with `FAILED_PRECONDITION`.

```js
const pluginImpl = {
  OnEvent(call, callback) {
    const { event_type, payload_json } = call.request;
    if (event_type === "history.users") {
      const users = [{ id: "a1b2", name: "alice" }]; // read from the source server
      return callback(null, { handled: true, history_users: { users } });
    }
    if (event_type === "history.export") {
      const { source_user_id: userId } = JSON.parse(payload_json || "{}");
      const batch = [{
        source_user_id: userId, kind: "episode",
        ids: { tvdb: "349232" }, show_ids: { tmdb: "1399" },
        title: "Show title", year: 2011, season: 1, episode: 3,
        played: true, play_count: 1,
        last_played_at: "2023-11-14T22:13:20Z", // RFC 3339; "" when unknown
        files: [{ path: "/media/tv/Show/S01E03.mkv", library_relative_path: "Show/S01E03.mkv", size_bytes: 1468006400 }],
      }];
      host.ImportWatchHistory({ records: batch }, (err) => {
        if (err) return callback(null, { handled: true, history_export: { sent: 0, error: err.details } });
        callback(null, { handled: true, history_export: { sent: batch.length } });
      });
      return;
    }
    callback(null, { handled: false });
  },
};
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
