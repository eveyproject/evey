# Evey Plugin SDK - Python

Pre-generated gRPC stubs for Evey plugin development.

## Usage

Copy `plugin_api_pb2.py` and `plugin_api_pb2_grpc.py` into your plugin directory, or let Evey copy them automatically at install.

```python
import plugin_api_pb2 as pb
import plugin_api_pb2_grpc as rpc
```

Requires `grpcio` at runtime (provided by the Evey image).

## A server of the administrator's network

With the `network.lan` permission, `FetchLan` reaches the one server the
administrator granted to the plugin. The plugin gives a path; the host adds the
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
source server's users) and `history.export` (send one user's history with
`ImportWatchHistory`, at most 500 records per call, then answer). Calls made
outside a running import are refused with `FAILED_PRECONDITION`.

```python
from google.protobuf import struct_pb2, timestamp_pb2

def OnEvent(self, request, context):
    result = struct_pb2.Struct()
    if request.event_type == "history.users":
        result.update({"users": [{"id": "a1b2", "name": "alice"}]})  # read from the source server
        return pb.EventResponse(handled=True, result=result)
    if request.event_type == "history.export":
        user_id = request.payload["source_user_id"]
        batch = [pb.WatchRecord(
            source_user_id=user_id, kind="movie",
            ids={"tmdb": "603", "imdb": "tt0133093"},
            title="The Matrix", year=1999,
            played=True, play_count=2,
            last_played_at=timestamp_pb2.Timestamp(seconds=1700000000),
        )]
        try:
            self.host.ImportWatchHistory(pb.ImportWatchHistoryRequest(records=batch))
            result.update({"sent": len(batch)})
        except grpc.RpcError as e:
            result.update({"sent": 0, "error": e.details()})
        return pb.EventResponse(handled=True, result=result)
    return pb.EventResponse(handled=False)
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
