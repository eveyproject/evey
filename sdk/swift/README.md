# Evey Plugin SDK - Swift

Proto file for Evey plugin development.

## Usage

Add `grpc-swift` to your `Package.swift` and use `protoc-gen-swift` + `protoc-gen-grpc-swift` to generate stubs.

The compiled binary is self-contained.

## Typed fields and deprecated fields

Prefer the typed fields of the plugin API: an event's payload arrives as a
JSON object in `payloadJson` and its date as an RFC 3339 string in
`occurredAt`; an answer goes in its typed field (`metadata`, `historyUsers`,
`historyExport`) or, for an event without one, as a JSON object in
`resultJson`. The `Google_Protobuf_Struct` fields (`payload`, `timestamp`,
`result`) are deprecated: they are still filled and read, but a plugin that
sends one is logged and flagged **Deprecated API** on its card.

```swift
import Foundation

func getCapabilities(request: Plugin_V1_GetCapabilitiesRequest,
                     context: GRPCAsyncServerCallContext) async throws -> Plugin_V1_GetCapabilitiesResponse {
    .with {
        $0.apiVersion = "1"
        $0.capabilities = [.with { $0.name = "metadata.provider" }]
    }
}

func onEvent(request: Plugin_V1_EventNotification,
             context: GRPCAsyncServerCallContext) async throws -> Plugin_V1_EventResponse {
    guard request.eventType == "metadata.request" else { return .with { $0.handled = false } }
    let data = Data((request.payloadJson.isEmpty ? "{}" : request.payloadJson).utf8)
    let item = try JSONSerialization.jsonObject(with: data) as? [String: Any] ?? [:]
    print("asked at \(request.occurredAt) for \(item["title"] ?? "")")
    return .with {
        $0.handled = true
        $0.metadata.texts = [.with { $0.locale = "fr"; $0.overview = "..." }]
    }
}
```

## A server of the administrator's network

With the `network.lan` permission, `fetchLan` reaches the servers the
administrator granted to the plugin (its "sources"). The plugin names the
source with `source_id`, as the host gives it in the event payloads; it may
leave it empty only when the plugin has exactly one. The plugin gives a path; the host adds the
scheme, the host, the port and the API key, which the plugin never sees. The
snippets use the async API of `grpc-swift` 1.x.

```swift
let channel = try GRPCChannelPool.with(
    target: .unixDomainSocket(ProcessInfo.processInfo.environment["EVEY_HOST_SOCK"]!),
    transportSecurity: .plaintext,
    eventLoopGroup: group)
let host = Plugin_V1_HostServiceAsyncClient(channel: channel)

do {
    let res = try await host.fetchLan(.with {
        $0.path = "/Users"
        $0.method = "GET"
        $0.headers = ["Accept": "application/json"]
    })
    if !res.truncated { let users = try JSONSerialization.jsonObject(with: res.body) } // truncated: over 8 MiB
} catch let status as GRPCStatus where status.code == .failedPrecondition {
    // no destination granted
}
```

## Watch history import

With the `history.import` permission, the server sends two events to
`onEvent` while the administrator runs an import: `history.users` (answer the
source server's users in `historyUsers`) and `history.export` (send one
user's history with `importWatchHistory`, at most 500 records per call, then
answer in `historyExport`). Calls made outside a running import are refused
with `failedPrecondition`.

```swift
final class Plugin: Plugin_V1_PluginServiceAsyncProvider {
    func onEvent(request: Plugin_V1_EventNotification,
                 context: GRPCAsyncServerCallContext) async throws -> Plugin_V1_EventResponse {
        switch request.eventType {
        case "history.users":
            return .with { // users read from the source server
                $0.handled = true
                $0.historyUsers.users = [.with { $0.id = "a1b2"; $0.name = "alice" }]
            }
        case "history.export":
            let data = Data((request.payloadJson.isEmpty ? "{}" : request.payloadJson).utf8)
            let payload = try JSONSerialization.jsonObject(with: data) as? [String: Any] ?? [:]
            let rec = Plugin_V1_WatchRecord.with {
                $0.sourceUserID = payload["source_user_id"] as? String ?? ""
                $0.kind = "movie"
                $0.ids = ["tmdb": "603", "imdb": "tt0133093"]
                $0.title = "The Matrix"
                $0.year = 1999
                $0.played = true
                $0.playCount = 2
                $0.lastPlayedAt = "2023-11-14T22:13:20Z" // RFC 3339; "" when unknown
                $0.files = [.with {
                    $0.path = "/media/movies/The Matrix (1999)/The Matrix.mkv"
                    $0.libraryRelativePath = "The Matrix (1999)/The Matrix.mkv"
                    $0.sizeBytes = 8_589_934_592
                }]
            }
            do {
                _ = try await host.importWatchHistory(.with { $0.records = [rec] })
                return .with { $0.handled = true; $0.historyExport.sent = 1 }
            } catch let status as GRPCStatus {
                return .with {
                    $0.handled = true
                    $0.historyExport.sent = 0
                    $0.historyExport.error = status.message ?? "\(status.code)"
                }
            }
        default:
            return .with { $0.handled = false }
        }
    }
    // initialize, shutdown, healthCheck, getCapabilities...
}
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
