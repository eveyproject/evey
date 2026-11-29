# Evey Plugin SDK - Ruby

Proto file for Evey plugin development. Generate stubs with:

```bash
grpc_tools_ruby_protoc --ruby_out=. --grpc_out=. plugin_api.proto
```

## A server of the administrator's network

With the `network.lan` permission, `fetch_lan` reaches the one server the
administrator granted to the plugin. The plugin gives a path; the host adds the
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
source server's users) and `history.export` (send one user's history with
`import_watch_history`, at most 500 records per call, then answer). Calls made
outside a running import are refused with `GRPC::FailedPrecondition`.

```ruby
require "google/protobuf/well_known_types"

class HistoryPlugin < Plugin::V1::PluginService::Service
  def on_event(req, _call)
    case req.event_type
    when "history.users"
      result = { "users" => [{ "id" => "a1b2", "name" => "alice" }] } # read from the source server
    when "history.export"
      user_id = req.payload["source_user_id"]
      batch = [Plugin::V1::WatchRecord.new(
        source_user_id: user_id, kind: "movie",
        ids: { "tmdb" => "603", "imdb" => "tt0133093" },
        title: "The Matrix", year: 1999, played: true, play_count: 2,
        last_played_at: Google::Protobuf::Timestamp.new(seconds: 1_700_000_000)
      )]
      begin
        @host.import_watch_history(Plugin::V1::ImportWatchHistoryRequest.new(records: batch))
        result = { "sent" => batch.size }
      rescue GRPC::BadStatus => e
        result = { "sent" => 0, "error" => e.details }
      end
    else
      return Plugin::V1::EventResponse.new(handled: false)
    end
    Plugin::V1::EventResponse.new(handled: true, result: Google::Protobuf::Struct.from_hash(result))
  end
end
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
