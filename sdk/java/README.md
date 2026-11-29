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
source server's users) and `history.export` (send one user's history with
`importWatchHistory`, at most 500 records per call, then answer). Calls made
outside a running import are refused with `FAILED_PRECONDITION`.

```java
import com.google.protobuf.*;

static Value str(String s) { return Value.newBuilder().setStringValue(s).build(); }
static Value num(double n) { return Value.newBuilder().setNumberValue(n).build(); }

@Override
public void onEvent(EventNotification req, io.grpc.stub.StreamObserver<EventResponse> out) {
    Struct.Builder result = Struct.newBuilder();
    switch (req.getEventType()) {
        case "history.users" -> {
            Struct user = Struct.newBuilder().putFields("id", str("a1b2")).putFields("name", str("alice")).build();
            result.putFields("users", Value.newBuilder().setListValue(
                ListValue.newBuilder().addValues(Value.newBuilder().setStructValue(user))).build());
        }
        case "history.export" -> {
            String userId = req.getPayload().getFieldsOrThrow("source_user_id").getStringValue();
            WatchRecord rec = WatchRecord.newBuilder()
                .setSourceUserId(userId).setKind("movie")
                .putIds("tmdb", "603").putIds("imdb", "tt0133093")
                .setTitle("The Matrix").setYear(1999)
                .setPlayed(true).setPlayCount(2)
                .setLastPlayedAt(Timestamp.newBuilder().setSeconds(1700000000L))
                .build();
            try {
                host.importWatchHistory(ImportWatchHistoryRequest.newBuilder().addRecords(rec).build());
                result.putFields("sent", num(1));
            } catch (io.grpc.StatusRuntimeException e) {
                result.putFields("sent", num(0)).putFields("error", str(String.valueOf(e.getStatus().getDescription())));
            }
        }
        default -> { out.onNext(EventResponse.newBuilder().setHandled(false).build()); out.onCompleted(); return; }
    }
    out.onNext(EventResponse.newBuilder().setHandled(true).setResult(result).build());
    out.onCompleted();
}
```

The records, the events and the errors are described in the
[plugin API reference](../../docs/plugins/api-reference.md#watch-history-import).
