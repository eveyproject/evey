# Evey Plugin SDK - Dart

Proto file for Evey plugin development.

## Usage

```bash
protoc --dart_out=grpc:lib/src/generated plugin_api.proto
```

Requires `protoc-gen-dart` (`dart pub global activate protoc_plugin`).

## Typed fields and deprecated fields

Prefer the typed fields of the plugin API: an event's payload arrives as a
JSON object in `payloadJson` and its date as an RFC 3339 string in
`occurredAt`; an answer goes in its typed field (`metadata`, `historyUsers`,
`historyExport`) or, for an event without one, as a JSON object in
`resultJson`. The `google.protobuf.Struct` fields (`payload`, `timestamp`,
`result`) are deprecated: they are still filled and read, but a plugin that
sends one is logged and flagged **Deprecated API** on its card.

```dart
import 'dart:convert';

class Plugin extends PluginServiceBase {
  @override
  Future<GetCapabilitiesResponse> getCapabilities(ServiceCall call, GetCapabilitiesRequest req) async =>
      GetCapabilitiesResponse(apiVersion: '1', capabilities: [PluginCapability(name: 'metadata.provider')]);

  @override
  Future<EventResponse> onEvent(ServiceCall call, EventNotification req) async {
    if (req.eventType != 'metadata.request') return EventResponse(handled: false);
    final item = jsonDecode(req.payloadJson.isEmpty ? '{}' : req.payloadJson) as Map<String, dynamic>;
    print('asked at ${req.occurredAt} for ${item['title']}');
    return EventResponse(
      handled: true,
      metadata: MetadataResult(texts: [MetadataText(locale: 'fr', overview: '...')]),
    );
  }
  // initialize, shutdown, healthCheck...
}
```

## A server of the administrator's network

With the `network.lan` permission, `fetchLan` reaches the servers the
administrator granted to the plugin (its "sources"). The plugin names the
source with `source_id`, as the host gives it in the event payloads; it may
leave it empty only when the plugin has exactly one. The plugin gives a path; the host adds the
scheme, the host, the port and the API key, which the plugin never sees.

```dart
import 'dart:convert';
import 'dart:io';
import 'package:grpc/grpc.dart';
import 'src/generated/plugin_api.pbgrpc.dart';

final host = HostServiceClient(ClientChannel(
  InternetAddress(Platform.environment['EVEY_HOST_SOCK']!, type: InternetAddressType.unix),
  port: 0,
  options: const ChannelOptions(credentials: ChannelCredentials.insecure()),
));

try {
  final res = await host.fetchLan(FetchLanRequest(path: '/Users', method: 'GET')
    ..headers['Accept'] = 'application/json');
  if (!res.truncated) print(jsonDecode(utf8.decode(res.body))); // truncated: over 8 MiB
} on GrpcError catch (e) {
  print('${e.codeName} ${e.message}'); // FAILED_PRECONDITION: no destination granted
}
```

## Watch history import

With the `history.import` permission, the server sends two events to
`onEvent` while the administrator runs an import: `history.users` (answer the
source server's users in `historyUsers`) and `history.export` (send one
user's history with `importWatchHistory`, at most 500 records per call, then
answer in `historyExport`). Calls made outside a running import are refused
with `FAILED_PRECONDITION`.

```dart
class HistoryPlugin extends PluginServiceBase {
  @override
  Future<EventResponse> onEvent(ServiceCall call, EventNotification req) async {
    switch (req.eventType) {
      case 'history.users':
        return EventResponse(
          handled: true, // users read from the source server
          historyUsers: HistoryUsersResult(users: [HistoryUser(id: 'a1b2', name: 'alice')]),
        );
      case 'history.export':
        final payload = jsonDecode(req.payloadJson.isEmpty ? '{}' : req.payloadJson) as Map<String, dynamic>;
        final rec = WatchRecord(
          sourceUserId: payload['source_user_id'] as String? ?? '', kind: 'movie',
          title: 'The Matrix', year: 1999, played: true, playCount: 2,
          lastPlayedAt: '2023-11-14T22:13:20Z', // RFC 3339; '' when unknown
          files: [SourceFile(
            path: '/media/movies/The Matrix (1999)/The Matrix.mkv',
            libraryRelativePath: 'The Matrix (1999)/The Matrix.mkv',
            sizeBytes: 8589934592,
          )],
        )..ids.addAll({'tmdb': '603', 'imdb': 'tt0133093'});
        try {
          await host.importWatchHistory(ImportWatchHistoryRequest()..records.add(rec));
          return EventResponse(handled: true, historyExport: HistoryExportResult(sent: 1));
        } on GrpcError catch (e) {
          return EventResponse(handled: true, historyExport: HistoryExportResult(sent: 0, error: e.message ?? e.codeName));
        }
      default:
        return EventResponse(handled: false);
    }
  }
  // initialize, shutdown, healthCheck, getCapabilities...
}
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
