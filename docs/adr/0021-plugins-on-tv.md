# ADR 0021 - Plugins on TV: WebView portage, then a native SDUI renderer

Status: Accepted
Scope: phase 1 and phase 2 implemented

## Context

Evey plugins ship a sandboxed FRONTEND (iframe on web, WebView on mobile)
talking to the host through a tiny postMessage bridge (`window.evey`:
resize, navigate, toast, prefs per profile, media APIs and asset reads
proxied by the PARENT with a scoped plugin token the plugin never sees).
The mobile app already carries a hardened 1:1 portage of the web protocol
(`apps/mobile/src/features/plugins/PluginSlot.tsx`: disk-cached bundles,
three-stage lazy arming, hardware layer for WebGL, navigation blocking,
path-traversal guards) - "plugins built for web run unchanged on mobile".

The TV app needs plugin surfaces too. Requirements from the product owner:
simple, easily portable, good performance on weak Android TV hardware.

Options considered:

1. **WebView portage** (copy the mobile component). Maximal simplicity and
   portability - existing plugins run unchanged, the protocol is already
   proven on two platforms. Perf mitigations already exist (lazy arming,
   bundle cache, hardware layer); the flagship plugins were rewritten
   zero-dependency (~50-90 KB WebGL bundles) precisely for weak clients.
   Limits: no WebKit on tvOS (Apple TV builds get no plugins this way),
   and a WebView does not participate in D-pad focus - slots are
   display-only on TV.
2. **Native SDUI renderer**. The sanitized server-driven UI schema
   (`apps/web/src/features/sdui/schema.ts`) was explicitly designed to be
   consumed by React Native renderers: pure data, allow-listed node types,
   anti-DoS budgets. Perfect D-pad focus, perfect perf, works on tvOS. But
   no RN renderer exists yet, no plugin emits SDUI documents yet (no
   manifest surface / endpoint), and it breaks "web plugins run unchanged".
3. **Hybrid** - WebView for today's visual widgets, SDUI as the growth path
   for interactive/tvOS surfaces.

## Decision

Hybrid, phased:

- **Phase 1 (done)**: port the mobile `PluginSlot` + `pluginBridge` to
  `apps/tv/src/features/plugins/`, mounted on `home.section` under the home
  hero, WebView `focusable={false}` (display-only, never traps the D-pad),
  with the same lazy-arming/caching pattern and the same security guards
  (`pluginIdShape`, asset path traversal checks).
- **Phase 2 (as first planned)**: move the SDUI schema into a shared `packages/`
  module, write an RN renderer with native D-pad focus, and add a plugin
  manifest surface for SDUI documents - the path for interactive TV
  widgets and for tvOS, where WebView does not exist. Plugins may then
  declare a perf hint (e.g. `heavy: webgl`) so weak TV profiles skip
  arming 3D plugins entirely.

## Phase 2 as built

Phase 2 is implemented. It follows the decision above, with the deviations
listed here. The contract itself is documented for plugin authors in
`docs/plugins/native-ui.md` and for client authors in
`docs/api/native-ui-client.md`.

What was built:

- **Manifest**: a top-level `sdui: [{slot}]` list. A slot filled natively is
  consented to like a frame: it shows in the slot diff as `sdui:<slot>`, and
  one added by an update is an escalation.
- **Server**: `GET /api/v1/plugins/{id}/sdui/{slot}` returns the document,
  `POST .../actions` hands the plugin a pressed button. Both ask the plugin
  through `OnEvent` (`sdui.render`, `sdui.action`), like a metadata request:
  no new RPC. The answer is sanitized server-side (`internal/domain/sdui`)
  before any client sees it.
- **Clients**: one schema and sanitizer in `packages/client`, a web renderer,
  and one React Native renderer shared by the phone and the television. The
  television wraps each control in the app's focusable card, so a surface is
  driven with the D-pad like the rest of the app.
- **Two reference plugins** (`examples/plugins/sdui-library-stats`,
  `examples/plugins/sdui-watch-notes`) that together use every node type.

Deviations from the phase 2 plan:

- **No new package.** The schema went into the existing shared
  `packages/client` (already platform-free and already holding the plugin
  slot logic), not into a package of its own.
- **Two implementations of the sanitizer, held together by data.** The
  server needs the schema too, in Go. The Go and TypeScript sanitizers
  replay the same vectors (`packages/client/src/sdui/conformance.json`),
  and that file is also the contract a third-party client can test against.
- **The schema grew**: a `button` node with three actions (`navigate`,
  `refresh`, `invoke`), a `refresh` interval on the document, and a
  `fallback` on any node. Interaction was the point of phase 2 on the
  television, and the first schema had none.
- **Versioning is explicit.** A document carries `version`. Within a
  version the schema only grows: unknown fields are ignored, unknown enum
  values take their default, an unknown node type is replaced by its
  `fallback` or dropped. A document of another version is drawn by no
  client; the server refuses to serve a version it does not speak.
- **A subset of the slots.** A native surface may fill `home.section`,
  `home.hero`, `library.sidebar`, `media.detail.sidebar` and
  `sidebar.bottom`. The player overlay, the settings and the admin slots
  stay frame-only: nothing in the schema fits them yet, and the admin slots
  are a consent boundary of their own.
- **The viewer's identity is a permission.** The request names the user and
  the profile only for a plugin that holds `api.user`.
- **No perf hint.** `heavy: webgl` was not added: it concerns frames, not
  native surfaces, and the television already lets go of a frame whose page
  engine dies.
- **The web app for television browsers is not covered.** `apps/tv-web`
  still draws frames only; a plugin that declares only native surfaces
  shows nothing there.
- **tvOS is unblocked, not built.** No first-party tvOS app exists; the
  third-party client contract is what makes one possible without a WebView.

## Consequences

- Every existing plugin (weather-v2, cosmos, marquee) appears on TV with
  zero plugin-side changes.
- A plugin that declares a native surface is drawn by every first-party app
  without a WebView, and is interactive on the television.
- A frame on the television stays ambient and display-only; interaction on
  the television goes through a native surface.
- The schema is now a public contract: a change that an older client could
  not survive needs a new schema version, never an edit in place.
