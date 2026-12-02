# Evey Plugin SDK - PHP

Proto file for Evey plugin development. Generate stubs with:

```bash
protoc --php_out=. --grpc_out=. plugin_api.proto
```

The server side (`PluginServiceStub`, which `OnEvent` below overrides) is
generated with `--grpc_out=generate_server:.`.

## Typed fields and deprecated fields

Prefer the typed fields of the plugin API: an event's payload arrives as a
JSON object in `payload_json` and its date as an RFC 3339 string in
`occurred_at`; an answer goes in its typed field (`metadata`,
`history_users`, `history_export`) or, for an event without one, as a JSON
object in `result_json`. The `Google\Protobuf\Struct` fields (`payload`,
`timestamp`, `result`) are deprecated: they are still filled and read, but a
plugin that sends one is logged and flagged **Deprecated API** on its card.

```php
use Plugin\V1\{EventNotification, EventResponse, GetCapabilitiesRequest, GetCapabilitiesResponse,
    MetadataResult, MetadataText, PluginCapability};

public function GetCapabilities(GetCapabilitiesRequest $req, \Grpc\ServerContext $ctx): ?GetCapabilitiesResponse
{
    return new GetCapabilitiesResponse([
        'api_version' => '1',
        'capabilities' => [new PluginCapability(['name' => 'metadata.provider'])],
    ]);
}

public function OnEvent(EventNotification $req, \Grpc\ServerContext $ctx): ?EventResponse
{
    if ($req->getEventType() !== 'metadata.request') {
        return new EventResponse(['handled' => false]);
    }
    $item = json_decode($req->getPayloadJson() ?: '{}', true); // media_item_id, type, title, year...
    error_log('asked at ' . $req->getOccurredAt() . ' for ' . ($item['title'] ?? ''));
    return new EventResponse(['handled' => true, 'metadata' => new MetadataResult([
        'texts' => [new MetadataText(['locale' => 'fr', 'overview' => '...'])],
    ])]);
}
```

## A server of the administrator's network

With the `network.lan` permission, `FetchLan` reaches the servers the
administrator granted to the plugin (its "sources"). The plugin names the
source with `source_id`, as the host gives it in the event payloads; it may
leave it empty only when the plugin has exactly one. The plugin gives a path; the host adds the
scheme, the host, the port and the API key, which the plugin never sees.

```php
use Plugin\V1\{HostServiceClient, FetchLanRequest};

$host = new HostServiceClient('unix:' . getenv('EVEY_HOST_SOCK'),
    ['credentials' => \Grpc\ChannelCredentials::createInsecure()]);

[$res, $status] = $host->FetchLan(new FetchLanRequest([
    'path' => '/Users', 'method' => 'GET', 'headers' => ['Accept' => 'application/json'],
]))->wait();
if ($status->code !== \Grpc\STATUS_OK) {
    error_log($status->details); // FAILED_PRECONDITION: no destination granted
} elseif (!$res->getTruncated()) { // truncated: over 8 MiB
    $users = json_decode($res->getBody(), true);
}
```

## Watch history import

With the `history.import` permission, the server sends two events to
`OnEvent` while the administrator runs an import: `history.users` (answer the
source server's users in `history_users`) and `history.export` (send one
user's history with `ImportWatchHistory`, at most 500 records per call, then
answer in `history_export`). Calls made outside a running import are refused
with `FAILED_PRECONDITION`.

```php
use Plugin\V1\{EventNotification, EventResponse, HistoryExportResult, HistoryUser, HistoryUsersResult,
    ImportWatchHistoryRequest, SourceFile, WatchRecord};

public function OnEvent(EventNotification $req, \Grpc\ServerContext $ctx): ?EventResponse
{
    switch ($req->getEventType()) {
        case 'history.users':
            $users = [new HistoryUser(['id' => 'a1b2', 'name' => 'alice'])]; // read from the source server
            return new EventResponse(['handled' => true, 'history_users' => new HistoryUsersResult(['users' => $users])]);
        case 'history.export':
            $userId = json_decode($req->getPayloadJson() ?: '{}', true)['source_user_id'] ?? '';
            $batch = [new WatchRecord([
                'source_user_id' => $userId, 'kind' => 'movie',
                'ids' => ['tmdb' => '603', 'imdb' => 'tt0133093'],
                'title' => 'The Matrix', 'year' => 1999, 'played' => true, 'play_count' => 2,
                'last_played_at' => '2023-11-14T22:13:20Z', // RFC 3339; '' when unknown
                'files' => [new SourceFile([
                    'path' => '/media/movies/The Matrix (1999)/The Matrix.mkv',
                    'library_relative_path' => 'The Matrix (1999)/The Matrix.mkv',
                    'size_bytes' => 8589934592,
                ])],
            ])];
            [, $status] = $this->host->ImportWatchHistory(new ImportWatchHistoryRequest(['records' => $batch]))->wait();
            $result = $status->code === \Grpc\STATUS_OK
                ? new HistoryExportResult(['sent' => count($batch)])
                : new HistoryExportResult(['sent' => 0, 'error' => $status->details]);
            return new EventResponse(['handled' => true, 'history_export' => $result]);
        default:
            return new EventResponse(['handled' => false]);
    }
}
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
