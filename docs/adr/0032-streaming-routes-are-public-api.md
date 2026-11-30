# ADR-0032: The streaming routes are public API

- Status: Accepted

## Context

A playback client needs more than the gRPC gateway: the playback decision for
its device (`/media/{id}/playback-info`), the stream token, the file, the HLS
and DASH manifests and their segments, subtitles, trickplay, artwork, intro
segments, and the PIN and opening-hours checks of a kids profile. These routes
are registered directly on the HTTP mux, so they never appeared in the OpenAPI
files generated from the protos, and nothing held them to a contract: a client
outside this repository could only learn them by reading the server and the
first-party apps.

ADR-0004 protects the gateway surface: a field or an RPC is deprecated before
it is removed, and `buf breaking` catches a removal. Nothing equivalent existed
for a route registered by hand.

## Decision

1. The routes a third-party playback client needs are described in
   `docs/api/public/streaming.swagger.json`, written by hand and published with
   the generated files. The guide `docs/api/playback-client.md` walks through
   them in order.
2. They follow ADR-0004's policy: a route, a path parameter or a query
   parameter in that file is not removed or renamed in place. It is marked
   `deprecated: true` in the file, its replacement is added, and both are
   served for at least two server releases.
3. `internal/contractguard/streaming_spec_test.go` holds the file to the code:
   every operation is a registered route with the same path parameters and the
   same auth middleware, every route under the playback prefixes is in the file
   or excluded with a reason, and the query parameters an operation lists (plus
   those it marks as written by the server) are the ones its handler reads.
4. Parameters the server writes into the URIs it hands out (`fp`, `vd`, `src`,
   ...) are listed as reserved (`x-evey-reserved-query`), not documented: a
   client copies those URIs, so the server may change them freely.
5. Routes of the same prefixes that serve only the first-party apps (downloads,
   player telemetry, warm-up and cast hints) stay out of the file, each with
   its reason in the test, and carry no promise.

## Consequences

- A change to a documented route or parameter fails the test until the spec
  says the same; the reviewer then sees the contract change in the diff.
- The test reads the source, not a running server: what it cannot follow (a
  query read moved to another package, a key built at run time) it does not
  see. Its header lists these limits.
- The response bodies are described but not checked by the test; a field
  removed from a response is caught in review only, as for the gateway's JSON.
