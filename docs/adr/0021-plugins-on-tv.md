# ADR 0021 - Plugins on TV: WebView portage, then a native SDUI renderer

Status: Accepted
Scope: phase 1 and phase 2 implemented; schema version 1 extended once (pictures and input)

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
- **A subset of the slots.** A native surface could first fill
  `home.section`, `home.hero`, `library.sidebar`, `media.detail.sidebar`
  and `sidebar.bottom`. The settings and the plugin's admin panel joined
  them with the extension below; the player overlay and `admin.nav` stay
  frame-only.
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

## Version 1, extended: pictures and input

The first schema could not carry what the weather plugin shows on the web: a
sky, a sun, a moon, and a city chosen by typing its name. Reaching parity on
the television meant growing the schema. It grew **inside version 1**, by
the rule above: new node types and one new field, nothing changed or
removed. A client from before draws their `fallback` or skips them.

What was added:

- **`image` and `video`**, both a *file of the plugin* named by a relative
  path, never an address. The plugin's `web_root` (until then the folder of
  its web modules) is also the folder of its pictures, served by the route
  that already serves a frame's assets, to the signed-in viewer. A picture a
  plugin makes while it runs (a chart, a photo read through the brokered
  `Fetch`) is a file it writes there, with a `rev` so clients know when it
  changed.
- **`layers`**: children drawn over one another in a frame of a named
  ratio, each placed by an **anchor** from a fixed list. No coordinates, no
  sizes in pixels: the app keeps its margins and its type scale.
- **`input` and `options`**: a text field whose value joins the parameters
  of an `invoke` action, and a list where one line is chosen.
- **`size` on `text`**: four steps of the app's type scale.
- **Two slots**: `settings.user.appearance` and `admin.plugin.config`.

Decisions taken with it:

- **No external picture, ever.** A document that could name an address
  would let a plugin make every client fetch from a host of its choosing:
  a tracker, and a hole in the egress policy that `external_fetch` exists
  to enforce. So the sanitizer accepts a path and nothing else, and what a
  plugin wants from elsewhere it reads through the host and writes to its
  own folder.
- **The server opens the file.** Limits written in a schema are promises;
  a 200 MB "background" would still reach a television. Before a document
  leaves, each picture it names is read from disk: an image must be a PNG,
  a JPEG or a WebP of at most 2 MiB, a video an MP4 of at most 3 MiB whose
  video tracks are all H.264 (the one codec every first-party client and
  every television decodes in hardware). A file that fails is replaced by
  the node's `fallback`. The check lives in the application layer
  (`SduiAssetDir`); the pure sanitizer takes it as a function, so the
  conformance vectors stay independent of any disk.
- **One video per document, the one of the current state.** Preloading the
  variants of other states is what makes "a small loop" cost eighteen
  downloads. The schema allows one; clients download it only when its
  surface is visible, and keep it (object URLs on the web, the player's
  disk cache on the phone and the television), so a refresh that names the
  same file costs nothing.
- **A video is a background, not a player.** Always muted, looping, without
  controls, never a focus stop. It is the only thing in a native surface
  that holds a hardware decoder, and many televisions have one: the
  television app releases it when the surface's screen loses the front,
  and the player screen holds every background video from the moment it
  opens (`videoGate`), before the film's stream is even known.
- **Admin slots keep their consent, and gain a gate.** A native surface in
  `admin.plugin.config` is consented to like any slot (`sdui:<slot>` in the
  diff, an escalation when added by an update). The server draws it, and
  takes its actions, for administrators only: anyone else gets the `404`
  of a surface that does not exist. The plugin's host calls still run with
  the plugin's own permissions, so the request's `slot` is what tells it an
  administrator is acting; a plugin writes a server-wide value (`SetConfig`)
  only then.
- **Input is text in an action, not a form language.** One field, one
  action, the value sent under the field's name and bounded like any other
  parameter. No validation rules, no multi-field forms: a plugin that needs
  more answers a new document.

Not done, on purpose:

- No audio, no controls, no seeking: a plugin that needs a player has the
  player slot's frame.
- No image fetched by the server on a plugin's behalf: the brokered `Fetch`
  already does it, under the plugin's own allow-list.
- The generated settings form of the administration is not drawn inside a
  native surface: a plugin that fills `admin.plugin.config` replaces it, as
  a frame does.

The third reference plugin, `examples/plugins/sdui-weather`, is the weather
plugin rebuilt on these nodes: eighteen sky loops (six conditions, three
moments of the day, the largest under half a mebibyte), the moon in sixteen
phases, a city search for each profile and for the server's default.

## One slot, both ways

A manifest first refused a slot listed under both `frontend` and `sdui`: a
client would not have known which of the two to draw. It is now accepted,
and the server decides.

- **Who chooses.** The author names a preference (`preferred_ui`: `native`,
  which also applies when it is left out, or `webview`). The administrator
  may override it for each plugin; that choice is stored apart from the
  manifest, so an update keeps it.
- **Where it is resolved.** In the viewer list (`GET /api/v1/plugins`), not
  in the clients. A dual slot is listed once, under the chosen kind, in the
  same `frontend` and `sdui` arrays as before; the other half goes under
  `held`. A client released before this change therefore draws one of the
  two without knowing modes exist, which a client-side choice could not
  have guaranteed.
- **Fallback.** A client that cannot draw the chosen kind reads `held`: the
  web app for television browsers has no native renderer and keeps the web
  module; a third-party client with no embedded browser keeps the surface.
- **Not merged.** The two halves stay two interfaces of one backend. Nothing
  keeps a web module's own state and a surface's in step: that is the
  plugin's to do, if it wants it.

## Consequences

- Every existing plugin (weather-v2, cosmos, marquee) appears on TV with
  zero plugin-side changes.
- A plugin that declares a native surface is drawn by every first-party app
  without a WebView, and is interactive on the television.
- A frame on the television stays ambient and display-only; interaction on
  the television goes through a native surface.
- The schema is now a public contract: a change that an older client could
  not survive needs a new schema version, never an edit in place.
- A plugin's `web_root` is served for a plugin without any web module, and
  the files in it are part of what a document can show: the same route, the
  same session, the same size cap.
- A plugin can now be configured from the television and from a third-party
  client: its settings no longer need a browser.
