# Evey Plugin SDK - Node.js

Proto file for Evey plugin development. Loaded at runtime via `@grpc/proto-loader`.

## Usage

```js
const protoLoader = require("@grpc/proto-loader");
const grpc = require("@grpc/grpc-js");
const pkgDef = protoLoader.loadSync("plugin_api.proto", { keepCase: true });
const proto = grpc.loadPackageDefinition(pkgDef).plugin.v1;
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
source server's users) and `history.export` (send one user's history with
`ImportWatchHistory`, at most 500 records per call, then answer). Calls made
outside a running import are refused with `FAILED_PRECONDITION`.

```js
// google.protobuf.Struct keeps its camelCase names (stringValue), even with keepCase.
const str = (v) => ({ stringValue: String(v) });
const num = (v) => ({ numberValue: v });

const pluginImpl = {
  OnEvent(call, callback) {
    const { event_type, payload } = call.request;
    if (event_type === "history.users") {
      const users = [{ id: "a1b2", name: "alice" }]; // read from the source server
      return callback(null, { handled: true, result: { fields: {
        users: { listValue: { values: users.map((u) => ({ structValue: { fields: { id: str(u.id), name: str(u.name) } } })) } },
      } } });
    }
    if (event_type === "history.export") {
      const userId = payload.fields.source_user_id.stringValue;
      const batch = [{
        source_user_id: userId, kind: "episode",
        ids: { tvdb: "349232" }, show_ids: { tmdb: "1399" },
        title: "Show title", year: 2011, season: 1, episode: 3,
        played: true, play_count: 1,
        last_played_at: { seconds: 1700000000, nanos: 0 },
      }];
      host.ImportWatchHistory({ records: batch }, (err, res) => {
        if (err) return callback(null, { handled: true, result: { fields: { sent: num(0), error: str(err.details) } } });
        callback(null, { handled: true, result: { fields: { sent: num(batch.length) } } });
      });
      return;
    }
    callback(null, { handled: false });
  },
};
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
