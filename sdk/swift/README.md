# Evey Plugin SDK - Swift

Proto file for Evey plugin development.

## Usage

Add `grpc-swift` to your `Package.swift` and use `protoc-gen-swift` + `protoc-gen-grpc-swift` to generate stubs.

The compiled binary is self-contained.

## A server of the administrator's network

With the `network.lan` permission, `fetchLan` reaches the one server the
administrator granted to the plugin. The plugin gives a path; the host adds the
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
source server's users) and `history.export` (send one user's history with
`importWatchHistory`, at most 500 records per call, then answer). Calls made
outside a running import are refused with `failedPrecondition`.

```swift
import SwiftProtobuf

final class Plugin: Plugin_V1_PluginServiceAsyncProvider {
    func onEvent(request: Plugin_V1_EventNotification,
                 context: GRPCAsyncServerCallContext) async throws -> Plugin_V1_EventResponse {
        var result = Google_Protobuf_Struct()
        switch request.eventType {
        case "history.users":
            let user = Google_Protobuf_Struct(fields: ["id": .init(stringValue: "a1b2"), "name": .init(stringValue: "alice")])
            result.fields["users"] = .init(listValue: .init(values: [.init(structValue: user)]))
        case "history.export":
            let userId = request.payload.fields["source_user_id"]?.stringValue ?? ""
            let rec = Plugin_V1_WatchRecord.with {
                $0.sourceUserID = userId
                $0.kind = "movie"
                $0.ids = ["tmdb": "603", "imdb": "tt0133093"]
                $0.title = "The Matrix"
                $0.year = 1999
                $0.played = true
                $0.playCount = 2
                $0.lastPlayedAt = Google_Protobuf_Timestamp(seconds: 1_700_000_000)
            }
            do {
                _ = try await host.importWatchHistory(.with { $0.records = [rec] })
                result.fields["sent"] = .init(numberValue: 1)
            } catch let status as GRPCStatus {
                result.fields["sent"] = .init(numberValue: 0)
                result.fields["error"] = .init(stringValue: status.message ?? "\(status.code)")
            }
        default:
            return .with { $0.handled = false }
        }
        return .with { $0.handled = true; $0.result = result }
    }
    // initialize, shutdown, healthCheck, getCapabilities...
}
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
