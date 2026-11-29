# Evey Plugin SDK - Python

Pre-generated gRPC stubs for Evey plugin development.

## Usage

Copy `plugin_api_pb2.py` and `plugin_api_pb2_grpc.py` into your plugin directory, or let Evey copy them automatically at install.

```python
import plugin_api_pb2 as pb
import plugin_api_pb2_grpc as rpc
```

Requires `grpcio` at runtime (provided by the Evey image).

## Typed fields and deprecated fields

Prefer the typed fields of the plugin API: an event's payload arrives as a
JSON object in `payload_json` and its date as an RFC 3339 string in
`occurred_at`; an answer goes in its typed field (`metadata`,
`history_users`, `history_export`) or, for an event without one, as a JSON
object in `result_json`. The `google.protobuf.Struct` fields (`payload`,
`timestamp`, `result`) are deprecated: they are still filled and read, but a
plugin that sends one is logged and flagged **Deprecated API** on its card.

```python
import json

class Plugin(rpc.PluginServiceServicer):
    def GetCapabilities(self, request, context):
        return pb.GetCapabilitiesResponse(
            api_version="1", capabilities=[pb.PluginCapability(name="metadata.provider")])

    def OnEvent(self, request, context):
        if request.event_type != "metadata.request":
            return pb.EventResponse(handled=False)
        req = json.loads(request.payload_json or "{}")  # {media_item_id, type, title, year, ...}
        print("asked at", request.occurred_at, "for", req.get("title"))
        return pb.EventResponse(handled=True, metadata=pb.MetadataResult(
            texts=[pb.MetadataText(locale="fr", overview="...")]))
```

## A server of the administrator's network

With the `network.lan` permission, `FetchLan` reaches the servers the
administrator granted to the plugin (its "sources"). The plugin names the
source with `source_id`, as the host gives it in the event payloads; it may
leave it empty only when the plugin has exactly one. The plugin gives a path; the host adds the
scheme, the host, the port and the API key, which the plugin never sees.

```python
import json
host = rpc.HostServiceStub(grpc.insecure_channel(f"unix://{os.environ['EVEY_HOST_SOCK']}"))

try:
    res = host.FetchLan(pb.FetchLanRequest(path="/Users", method="GET",
                                           headers={"Accept": "application/json"}))
except grpc.RpcError as e:
    print(e.code(), e.details())  # FAILED_PRECONDITION: no destination granted
else:
    users = json.loads(res.body) if not res.truncated else None  # truncated: over 8 MiB
```

## Watch history import

With the `history.import` permission, the server sends two events to
`OnEvent` while the administrator runs an import: `history.users` (answer the
source server's users in `history_users`) and `history.export` (send one
user's history with `ImportWatchHistory`, at most 500 records per call, then
answer in `history_export`). Calls made outside a running import are refused
with `FAILED_PRECONDITION`.

```python
def OnEvent(self, request, context):
    if request.event_type == "history.users":
        users = [pb.HistoryUser(id="a1b2", name="alice")]  # read from the source server
        return pb.EventResponse(handled=True, history_users=pb.HistoryUsersResult(users=users))
    if request.event_type == "history.export":
        user_id = json.loads(request.payload_json or "{}").get("source_user_id", "")
        batch = [pb.WatchRecord(
            source_user_id=user_id, kind="movie",
            ids={"tmdb": "603", "imdb": "tt0133093"},
            title="The Matrix", year=1999,
            played=True, play_count=2,
            last_played_at="2023-11-14T22:13:20Z",  # RFC 3339; "" when unknown
            files=[pb.SourceFile(path="/media/movies/The Matrix (1999)/The Matrix.mkv",
                                 library_relative_path="The Matrix (1999)/The Matrix.mkv",
                                 size_bytes=8589934592)],
        )]
        try:
            self.host.ImportWatchHistory(pb.ImportWatchHistoryRequest(records=batch))
            result = pb.HistoryExportResult(sent=len(batch))
        except grpc.RpcError as e:
            result = pb.HistoryExportResult(sent=0, error=e.details())
        return pb.EventResponse(handled=True, history_export=result)
    return pb.EventResponse(handled=False)
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
