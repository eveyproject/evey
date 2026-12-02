# Evey Plugin SDK - Ruby

Proto file for Evey plugin development. Generate stubs with:

```bash
grpc_tools_ruby_protoc --ruby_out=. --grpc_out=. plugin_api.proto
```

## Typed fields and deprecated fields

Prefer the typed fields of the plugin API: an event's payload arrives as a
JSON object in `payload_json` and its date as an RFC 3339 string in
`occurred_at`; an answer goes in its typed field (`metadata`,
`history_users`, `history_export`) or, for an event without one, as a JSON
object in `result_json`. The `Google::Protobuf::Struct` fields (`payload`,
`timestamp`, `result`) are deprecated: they are still filled and read, but a
plugin that sends one is logged and flagged **Deprecated API** on its card.

```ruby
require "json"
require_relative "plugin_api_services_pb"

class MetadataPlugin < Plugin::V1::PluginService::Service
  def get_capabilities(_req, _call)
    Plugin::V1::GetCapabilitiesResponse.new(
      api_version: "1", capabilities: [Plugin::V1::PluginCapability.new(name: "metadata.provider")]
    )
  end

  def on_event(req, _call)
    return Plugin::V1::EventResponse.new(handled: false) unless req.event_type == "metadata.request"

    item = JSON.parse(req.payload_json.empty? ? "{}" : req.payload_json) # {media_item_id, type, title, year, ...}
    warn "asked at #{req.occurred_at} for #{item['title']}"
    Plugin::V1::EventResponse.new(handled: true, metadata: Plugin::V1::MetadataResult.new(
      texts: [Plugin::V1::MetadataText.new(locale: "fr", overview: "...")]
    ))
  end
end
```

## A server of the administrator's network

With the `network.lan` permission, `fetch_lan` reaches the servers the
administrator granted to the plugin (its "sources"). The plugin names the
source with `source_id`, as the host gives it in the event payloads; it may
leave it empty only when the plugin has exactly one. The plugin gives a path; the host adds the
scheme, the host, the port and the API key, which the plugin never sees.

```ruby
require "json"
require_relative "plugin_api_services_pb"

host = Plugin::V1::HostService::Stub.new("unix:#{ENV['EVEY_HOST_SOCK']}", :this_channel_is_insecure)

begin
  res = host.fetch_lan(Plugin::V1::FetchLanRequest.new(path: "/Users", method: "GET",
                                                       headers: { "Accept" => "application/json" }))
  users = JSON.parse(res.body) unless res.truncated # truncated: over 8 MiB
rescue GRPC::FailedPrecondition => e
  warn e.details # no destination granted
end
```

## Watch history import

With the `history.import` permission, the server sends two events to
`on_event` while the administrator runs an import: `history.users` (answer the
source server's users in `history_users`) and `history.export` (send one
user's history with `import_watch_history`, at most 500 records per call, then
answer in `history_export`). Calls made outside a running import are refused
with `GRPC::FailedPrecondition`.

```ruby
class HistoryPlugin < Plugin::V1::PluginService::Service
  def on_event(req, _call)
    case req.event_type
    when "history.users"
      users = [Plugin::V1::HistoryUser.new(id: "a1b2", name: "alice")] # read from the source server
      Plugin::V1::EventResponse.new(handled: true, history_users: Plugin::V1::HistoryUsersResult.new(users: users))
    when "history.export"
      user_id = JSON.parse(req.payload_json.empty? ? "{}" : req.payload_json)["source_user_id"].to_s
      batch = [Plugin::V1::WatchRecord.new(
        source_user_id: user_id, kind: "movie",
        ids: { "tmdb" => "603", "imdb" => "tt0133093" },
        title: "The Matrix", year: 1999, played: true, play_count: 2,
        last_played_at: "2023-11-14T22:13:20Z", # RFC 3339; "" when unknown
        files: [Plugin::V1::SourceFile.new(
          path: "/media/movies/The Matrix (1999)/The Matrix.mkv",
          library_relative_path: "The Matrix (1999)/The Matrix.mkv", size_bytes: 8_589_934_592
        )]
      )]
      result = begin
        @host.import_watch_history(Plugin::V1::ImportWatchHistoryRequest.new(records: batch))
        Plugin::V1::HistoryExportResult.new(sent: batch.size)
      rescue GRPC::BadStatus => e
        Plugin::V1::HistoryExportResult.new(sent: 0, error: e.details)
      end
      Plugin::V1::EventResponse.new(handled: true, history_export: result)
    else
      Plugin::V1::EventResponse.new(handled: false)
    end
  end
end
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
