# Evey Plugin SDK - Dart

Proto file for Evey plugin development.

## Usage

```bash
protoc --dart_out=grpc:lib/src/generated plugin_api.proto
```

Requires `protoc-gen-dart` (`dart pub global activate protoc_plugin`).

## A server of the administrator's network

With the `network.lan` permission, `fetchLan` reaches the one server the
administrator granted to the plugin. The plugin gives a path; the host adds the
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
source server's users) and `history.export` (send one user's history with
`importWatchHistory`, at most 500 records per call, then answer). Calls made
outside a running import are refused with `FAILED_PRECONDITION`.

```dart
class Plugin extends PluginServiceBase {
  @override
  Future<EventResponse> onEvent(ServiceCall call, EventNotification req) async {
    final Map<String, Object> result;
    switch (req.eventType) {
      case 'history.users':
        result = {'users': [{'id': 'a1b2', 'name': 'alice'}]}; // read from the source server
      case 'history.export':
        final userId = req.payload.fields['source_user_id']!.stringValue;
        final rec = WatchRecord(
          sourceUserId: userId, kind: 'movie',
          title: 'The Matrix', year: 1999, played: true, playCount: 2,
        )..ids.addAll({'tmdb': '603', 'imdb': 'tt0133093'});
        rec.ensureLastPlayedAt().mergeFromProto3Json('2023-11-14T22:13:20Z');
        try {
          await host.importWatchHistory(ImportWatchHistoryRequest()..records.add(rec));
          result = {'sent': 1};
        } on GrpcError catch (e) {
          result = {'sent': 0, 'error': e.message ?? e.codeName};
        }
      default:
        return EventResponse(handled: false);
    }
    final res = EventResponse(handled: true);
    res.ensureResult().mergeFromProto3Json(result);
    return res;
  }
  // initialize, shutdown, healthCheck, getCapabilities...
}
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
