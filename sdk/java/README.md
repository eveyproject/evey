# Evey Plugin SDK - Java/Kotlin

Proto file for Evey plugin development.

## Compiled plugins (.jar)

Add to your `build.gradle`:

```groovy
plugins {
    id 'com.google.protobuf' version '0.9.4'
}

protobuf {
    protoc { artifact = "com.google.protobuf:protoc:3.25.1" }
    plugins {
        grpc { artifact = "io.grpc:protoc-gen-grpc-java:1.61.0" }
    }
}
```

The `.jar` plugin is self-contained - Evey just runs `java -jar plugin.jar`:

```yaml
language: java
entrypoint: java -jar plugin.jar
permissions:
  - native-binary   # a .jar cannot be statically analyzed
```

Requires a JRE in the server image (Debian 13: `openjdk-21-jre-headless`, see
`docker/Dockerfile.plugins.example`); without one the install is refused.

## Plugin API version 2

Declare `api_version` `"2"` in `getCapabilities`. The API then uses only
strings, `int32`, `double`, booleans, messages, lists and string maps: an
event's payload arrives as a JSON object in `payload_json` and its date as an
RFC 3339 string in `occurred_at`; an answer goes in its typed field
(`metadata`, `history_users`, `history_export`) or, for an event without one,
as a JSON object in `result_json`. Never use the `com.google.protobuf.Struct`
fields (`payload`, `timestamp`, `result`): they are deprecated, and Evey
0.2.0 refuses to start a plugin that does not declare version 2. The
generated classes are nested in `plugin.v1.PluginApi`; read `payload_json`
with any JSON library (Gson here).

```java
import com.google.gson.JsonParser;
import io.grpc.stub.StreamObserver;
import static plugin.v1.PluginApi.*;

@Override
public void getCapabilities(GetCapabilitiesRequest req, StreamObserver<GetCapabilitiesResponse> out) {
    out.onNext(GetCapabilitiesResponse.newBuilder().setApiVersion("2")
        .addCapabilities(PluginCapability.newBuilder().setName("metadata.provider")).build());
    out.onCompleted();
}

@Override
public void onEvent(EventNotification req, StreamObserver<EventResponse> out) {
    EventResponse.Builder res = EventResponse.newBuilder().setHandled(false);
    if (req.getEventType().equals("metadata.request")) {
        var item = JsonParser.parseString(req.getPayloadJson().isEmpty() ? "{}" : req.getPayloadJson()).getAsJsonObject();
        System.err.println("asked at " + req.getOccurredAt() + " for " + item.get("title"));
        res.setHandled(true).setMetadata(MetadataResult.newBuilder()
            .addTexts(MetadataText.newBuilder().setLocale("fr").setOverview("...")));
    }
    out.onNext(res.build());
    out.onCompleted();
}
```

## A server of the administrator's network

With the `network.lan` permission, `fetchLan` reaches the one server the
administrator granted to the plugin. The plugin gives a path; the host adds the
scheme, the host, the port and the API key, which the plugin never sees. The
generated classes are nested in `plugin.v1.PluginApi`.

```java
import plugin.v1.HostServiceGrpc;
import static plugin.v1.PluginApi.*;

HostServiceGrpc.HostServiceBlockingStub host = HostServiceGrpc.newBlockingStub(channel); // channel on EVEY_HOST_SOCK

try {
    FetchResponse res = host.fetchLan(FetchLanRequest.newBuilder()
        .setPath("/Users").setMethod("GET")
        .putHeaders("Accept", "application/json")
        .build());
    if (!res.getTruncated()) parseUsers(res.getBody().toStringUtf8()); // truncated: over 8 MiB
} catch (io.grpc.StatusRuntimeException e) {
    // FAILED_PRECONDITION: no destination granted
}
```

## Watch history import

With the `history.import` permission, the server sends two events to
`onEvent` while the administrator runs an import: `history.users` (answer the
source server's users in `history_users`) and `history.export` (send one
user's history with `importWatchHistory`, at most 500 records per call, then
answer in `history_export`). Calls made outside a running import are refused
with `FAILED_PRECONDITION`.

```java
@Override
public void onEvent(EventNotification req, StreamObserver<EventResponse> out) {
    EventResponse.Builder res = EventResponse.newBuilder().setHandled(true);
    switch (req.getEventType()) {
        case "history.users" -> res.setHistoryUsers(HistoryUsersResult.newBuilder()
            .addUsers(HistoryUser.newBuilder().setId("a1b2").setName("alice"))); // read from the source server
        case "history.export" -> {
            var payload = JsonParser.parseString(req.getPayloadJson().isEmpty() ? "{}" : req.getPayloadJson()).getAsJsonObject();
            WatchRecord rec = WatchRecord.newBuilder()
                .setSourceUserId(payload.get("source_user_id").getAsString()).setKind("movie")
                .putIds("tmdb", "603").putIds("imdb", "tt0133093")
                .setTitle("The Matrix").setYear(1999)
                .setPlayed(true).setPlayCount(2)
                .setLastPlayedAt("2023-11-14T22:13:20Z") // RFC 3339; "" when unknown
                .addFiles(SourceFile.newBuilder()
                    .setPath("/media/movies/The Matrix (1999)/The Matrix.mkv")
                    .setLibraryRelativePath("The Matrix (1999)/The Matrix.mkv")
                    .setSizeBytes(8589934592d))
                .build();
            try {
                host.importWatchHistory(ImportWatchHistoryRequest.newBuilder().addRecords(rec).build());
                res.setHistoryExport(HistoryExportResult.newBuilder().setSent(1));
            } catch (io.grpc.StatusRuntimeException e) {
                res.setHistoryExport(HistoryExportResult.newBuilder()
                    .setSent(0).setError(String.valueOf(e.getStatus().getDescription())));
            }
        }
        default -> res.setHandled(false);
    }
    out.onNext(res.build());
    out.onCompleted();
}
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
