# Native interface (server-driven UI)

A plugin can show an interface without shipping a web page. It declares a
*surface* in a slot, and when a client draws that slot the server asks the
plugin for a **document**: a small tree of nodes (a panel, a table, a
button...) written as JSON. Each client draws the document with its own
components: the web app, the phone, the television, and third-party clients.

This is the way to reach every screen with one answer:

| | Frame (`frontend`) | Native surface (`sdui`) |
|---|---|---|
| What the plugin ships | A JavaScript module, loaded in a sandboxed frame | Nothing: it answers an event with JSON |
| Look | The plugin's own | The app's own: theme, fonts, focus ring |
| Television | A hidden page engine per widget, heavy on small boxes | Native views, driven with the remote like the rest of the app |
| Third-party clients | Need an embedded browser | Draw it with their own widgets |
| Freedom | Anything a web page can do | The nodes below, nothing else |

Choose a frame for a rich, animated widget; choose a native surface for
information and a few controls. A plugin may declare both, in different slots.

Two complete plugins are in the repository, and together they use every node
of the schema:

- [`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md): a read-only
  panel (`panel`, `statBar`, `kv`, `table`, `text`, `link`);
- [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md): an interactive
  panel (`button` and its three actions, the viewer's identity, a fallback).

## Declare a surface

```yaml title="plugin.yaml"
min_evey_version: "0.1.22"   # the first server that knows `sdui`
permissions:
  - api.user                 # optional: the request then names the viewer
sdui:
  - slot: home.section
  - slot: media.detail.sidebar
```

- A native surface needs a backend (`kind: plugin` with an `entrypoint`): the
  document comes from the plugin's process. A theme cannot declare one.
- The slots a native surface may fill are `home.section`, `home.hero`,
  `library.sidebar`, `media.detail.sidebar` and `sidebar.bottom`.
- A slot is listed once, and not under both `sdui` and `frontend`.
- No `web_root`, no build step, no `external_fetch` for the interface.

A surface is something the administrator consents to, like a frame: the
install screen lists it, and a surface added by an update waits for an
administrator before the update is applied.

## Answer the request

The server sends the plugin an `OnEvent` call and waits for the answer, as it
does for a metadata request:

| `event_type` | When | Answer |
|---|---|---|
| `sdui.render` | A client draws the slot, or reloads it | The document |
| `sdui.action` | The viewer pressed a button whose action is `invoke` | The new document, drawn in place of the old one |

`payload_json` is the request:

```json
{
  "slot": "media.detail.sidebar",
  "schema_version": 1,
  "surface": "tv",
  "locale": "fr",
  "context": { "media_id": "0196f0c2-7d3e-7c55-9a41-2f7f6f1f8a10", "library_id": "" },
  "user": { "id": "0196e9aa-10b2-7e0f-8e0b-51c1c1a6f3d2", "profile_id": "0196e9aa-2c44-7b1a-b0d3-9c2f0e1d4a77" },
  "action": { "name": "verdict", "params": { "value": "like" } }
}
```

| Field | Meaning |
|---|---|
| `slot` | The slot being drawn. One plugin may fill several. |
| `schema_version` | The schema version the server expects back: `1`. |
| `surface` | Who draws: `web`, `mobile`, `tv` or `other` (a third-party client that did not say). A hint for how much to show, never a reason to change the format. |
| `locale` | The viewer's language. |
| `context.media_id` | The title on screen, in `media.detail.sidebar`; empty elsewhere. |
| `context.library_id` | The library on screen, in `library.sidebar`; empty elsewhere. |
| `user` | The viewer's user and profile ids. Present only when the plugin holds the `api.user` permission. |
| `action` | Only in `sdui.action`: the `name` and `params` of the pressed button. |

The answer is an event response with `handled: true` and the document in
`result_json`:

```js
OnEvent(call, callback) {
  if (call.request.event_type !== "sdui.render") return callback(null, { handled: false });
  const request = JSON.parse(call.request.payload_json || "{}");
  const doc = {
    version: 1,
    nodes: [{ type: "panel", title: "Hello", children: [{ type: "text", value: `Drawn on ${request.surface}` }] }],
  };
  callback(null, { handled: true, result_json: JSON.stringify(doc) });
}
```

Rules of the exchange:

- **Five seconds.** A slot is drawn while a screen opens. Past five seconds
  the client is told the plugin did not answer. Answer from what the plugin
  already holds, and let a `refresh` bring the rest.
- **Nothing to show** is `handled: false`, or a document with no node: the
  slot takes no room.
- **An action is input.** A client sends back the `name` and `params` the
  document gave the button, but a client can send anything. Check the name,
  check each parameter, and answer the document as it now stands.
- **The document is per request.** The server keeps none: every draw asks
  again, and nothing is cached between viewers.
- The answer is limited to 1 MiB.

## The document

```json
{
  "version": 1,
  "layout": "stack",
  "refresh": 60,
  "nodes": [ { "type": "text", "value": "Hello" } ]
}
```

| Field | Value | Default |
|---|---|---|
| `version` | `1`. A document of another version is not drawn. | `1` |
| `layout` | `stack`: nodes one under the other. `grid`: side by side where there is room (the web); the phone and the television stack them. | `stack` |
| `refresh` | Seconds between two automatic reloads while the surface is on screen, from 10 to 3600. `0`: never. | `0` |
| `nodes` | The nodes, top to bottom. | none |

The server validates the document before a client sees it, and corrects
rather than refuses: a wrong value takes its default, an oversized one is
cut. What is validated:

- every visible value is **plain text**. Markup is shown as typed; there is
  no HTML, no Markdown, no image and no colour in the schema;
- a number where text is expected is written in decimal digits; any other
  value becomes empty;
- a **tone** is one of `default`, `accent`, `ok`, `warn`, `muted`. The app
  picks the colour;
- a **target** (`to`) is a screen of the app: a path under `/home`,
  `/library`, `/media`, `/player`, `/settings` or `/search`, made of letters,
  digits and `/ . _ ~ -`. A URL, a query string or `..` is not a target: the
  control is then drawn as text, or disabled.

## Nodes

### panel

A titled box that holds other nodes.

```json
{ "type": "panel", "title": "Library", "subtitle": "All libraries", "children": [ ] }
```

| Field | Value |
|---|---|
| `title`, `subtitle` | Text, optional. |
| `children` | Nodes. Panels nest six deep; deeper children are dropped. |

### text

A paragraph.

```json
{ "type": "text", "value": "Nothing here yet.", "tone": "muted" }
```

### kv

Labelled values, one per line.

```json
{ "type": "kv", "pairs": [ { "k": "Films", "v": "120", "tone": "accent" } ] }
```

### table

Rows of cells under column titles. A row with a `to` is a control: a click, a
tap or OK on the remote opens the target.

```json
{
  "type": "table",
  "columns": ["Kind", "Titles"],
  "rows": [ { "cells": ["Films", "120"], "tone": "default", "to": "/library/0196e9ab-55d0-7a3c-93f1-0b6d2a4c8e19" } ]
}
```

| Field | Value |
|---|---|
| `columns` | Up to 12 titles. |
| `rows[].cells` | Up to 12 cells. |
| `rows[].tone` | Optional. |
| `rows[].to` | Optional target. |

### statBar

Labelled bars, each filled in proportion of its own maximum.

```json
{ "type": "statBar", "items": [ { "label": "Films", "value": 120, "max": 200 } ] }
```

`value` and `max` are numbers; `max` is at least 1, and a bar never draws
past full.

### link

A line that opens a screen of the app.

```json
{ "type": "link", "label": "Open the library", "to": "/library/0196e9ab-55d0-7a3c-93f1-0b6d2a4c8e19", "tone": "accent" }
```

### button

A control with an action.

```json
{ "type": "button", "label": "I liked it", "tone": "accent", "action": { "type": "invoke", "name": "verdict", "params": { "value": "like" } } }
```

| Action | Effect |
|---|---|
| `{ "type": "invoke", "name": "...", "params": { } }` | The plugin receives `sdui.action` and answers the new document. `name` starts with a letter, then letters, digits, `.`, `_` or `-`, 64 characters at most. `params` is a flat map of text, 16 entries at most, with names of the same form. |
| `{ "type": "refresh" }` | The client asks for the document again (`sdui.render`). |
| `{ "type": "navigate", "to": "/search" }` | The client opens a screen of its own. The plugin hears nothing. |

A button whose action is missing or not understood is drawn disabled. While
an `invoke` is on its way, the buttons of the surface are held.

## Limits

| What | Limit |
|---|---|
| Nodes in a document | 250 |
| Panel nesting | 6 levels |
| Text | 500 characters per value |
| Children, pairs, rows, items | 100 per node |
| Columns, cells per row | 12 |
| Parameters of an `invoke` | 16 |
| `refresh` | 10 to 3600 seconds |

Past a limit the document is cut, not refused.

## Versions and older clients

The schema only grows. Within version 1, a later server and later apps may
know more node types and more fields than the ones on this page, and every
client follows the same rules for what it does not know:

- an **unknown field** is ignored;
- an **unknown value** of `tone` or `layout` takes the default;
- an **unknown action** leaves its button disabled;
- an **unknown node type** is replaced by its `fallback` when it carries
  one, and dropped otherwise.

`fallback` is how a plugin uses a newer node without leaving older clients
with a hole:

```json
{ "type": "gauge", "value": 2, "max": 2, "fallback": { "type": "text", "value": "Score: 2 / 2" } }
```

A client that knows `gauge` draws it; any other draws the text. A fallback
may carry a fallback of its own.

A change that older clients could not survive would be a version 2. The
request's `schema_version` says which version the server expects; answer
that one. A document that declares another version is refused by the server
and drawn by no client.

## On each screen

- **Web**: a `grid` layout puts panels side by side. Links and rows are real
  links (they open in a new tab on demand).
- **Phone**: nodes are stacked, controls are touch targets, a screen reader
  reads each control's label.
- **Television**: nodes are stacked. Every link, navigable row and button is
  one stop for the remote, in document order; a document with no control
  takes no focus at all. Keep controls few and labels short. Targets under
  `/media`, `/library` and `/player`, and `/home`, `/search`, `/settings`
  open the matching screen; a deeper settings path goes nowhere on the
  television.
- The web app for television browsers draws frames only: a plugin that
  declares only native surfaces shows nothing there.

## Test it

`surface.js` in both examples builds the document from plain data, with no
dependency, so it runs under any test runner without a server. To see what
the server makes of a document, install the plugin and read what a client
receives:

```bash
curl -s "$SERVER/api/v1/plugins/$PLUGIN_ID/sdui/home.section" -H "Authorization: Bearer $TOKEN" | jq
```

The [conformance vectors](../api/native-ui-client.md#conformance-vectors)
list, case by case, what validation does to a document.

<!-- sources
manifest: internal/domain/plugin/model.go - PluginManifest.Sdui, validateSdui, SlotNames ; internal/domain/plugin/slots.go - SduiSlots ; internal/domain/plugin/sdui_manifest_test.go
consent: internal/app/plugin/permissions.go - DiffSlots ; internal/app/plugin/sdui_escalation_internal_test.go
events, payload, timeout: internal/app/plugin/sdui_surface.go - SduiRenderEvent, SduiActionEvent, sduiPayload, sduiAskTimeout ; internal/app/plugin/sdui_surface_test.go
schema, limits, validation: internal/domain/sdui/sdui.go - Sanitize, SafePath, NodeTypes ; frontend/packages/client/src/sdui/schema.ts - sanitizeSduiDocument ; frontend/packages/client/src/sdui/conformance.json
renderers: frontend/apps/web/src/features/sdui/SduiRenderer.tsx ; frontend/packages/client/src/native/SduiView.tsx ; frontend/apps/tv/src/features/sdui/SduiSurface.tsx - tvSduiNavTarget ; frontend/apps/mobile/src/features/sdui/SduiSurface.tsx
examples: frontend/packages/client/src/sdui/examplePlugins.test.ts
decision: docs/adr/0021-plugins-on-tv.md
-->
