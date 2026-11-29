# Evey Plugin SDK - PHP

Proto file for Evey plugin development. Generate stubs with:

```bash
protoc --php_out=. --grpc_out=. plugin_api.proto
```

The server side (`PluginServiceStub`, which `OnEvent` below overrides) is
generated with `--grpc_out=generate_server:.`.

## A server of the administrator's network

With the `network.lan` permission, `FetchLan` reaches the one server the
administrator granted to the plugin. The plugin gives a path; the host adds the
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
source server's users) and `history.export` (send one user's history with
`ImportWatchHistory`, at most 500 records per call, then answer). Calls made
outside a running import are refused with `FAILED_PRECONDITION`.

```php
use Google\Protobuf\{Struct, Timestamp};
use Plugin\V1\{EventNotification, EventResponse, ImportWatchHistoryRequest, WatchRecord};

public function OnEvent(EventNotification $req, \Grpc\ServerContext $ctx): ?EventResponse
{
    switch ($req->getEventType()) {
        case 'history.users':
            $result = ['users' => [['id' => 'a1b2', 'name' => 'alice']]]; // read from the source server
            break;
        case 'history.export':
            $userId = $req->getPayload()->getFields()['source_user_id']->getStringValue();
            $batch = [new WatchRecord([
                'source_user_id' => $userId, 'kind' => 'movie',
                'ids' => ['tmdb' => '603', 'imdb' => 'tt0133093'],
                'title' => 'The Matrix', 'year' => 1999, 'played' => true, 'play_count' => 2,
                'last_played_at' => (new Timestamp())->setSeconds(1700000000),
            ])];
            [, $status] = $this->host->ImportWatchHistory(new ImportWatchHistoryRequest(['records' => $batch]))->wait();
            $result = $status->code === \Grpc\STATUS_OK
                ? ['sent' => count($batch)]
                : ['sent' => 0, 'error' => $status->details];
            break;
        default:
            return new EventResponse(['handled' => false]);
    }
    $struct = new Struct();
    $struct->mergeFromJsonString(json_encode($result));
    return new EventResponse(['handled' => true, 'result' => $struct]);
}
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
