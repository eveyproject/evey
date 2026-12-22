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

Choose a native surface for information, pictures and a few controls, the
television included; choose a frame for what the nodes below cannot draw. A
plugin may declare both, in different slots or
[in the same one](#both-in-one-slot).

Three complete plugins are in the repository, and together they use every
node of the schema:

- [`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md): a read-only
  panel (`panel`, `statBar`, `kv`, `table`, `text`, `link`);
- [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md): an interactive
  panel (`button` and its three actions, the viewer's identity, a fallback);
- [`sdui-weather`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-weather/README.md): pictures and
  input (`layers`, `video`, `overlay`, `image`, `input`, `options`), on the home screen,
  in each profile's settings and in the administration.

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
  `library.sidebar`, `media.detail.sidebar`, `sidebar.bottom`,
  `settings.user.appearance` (the plugin's page in each profile's settings)
  and `admin.plugin.config` (the plugin's own panel in the administration,
  [drawn for administrators only](#administration-surfaces)).
- A slot is listed once under `sdui`. It may be listed under `frontend` too:
  see [Both in one slot](#both-in-one-slot).
- No build step, and no `external_fetch` for the interface. A `web_root` is
  needed only by a plugin whose documents show [pictures](#pictures): it is
  the folder they are served from.

A surface is something the administrator consents to, like a frame: the
install screen lists it, and a surface added by an update waits for an
administrator before the update is applied.

## Both in one slot

A plugin may fill the same slot both ways: a web module under `frontend` and
a native surface under `sdui`. One of the two is drawn, never both.

```yaml title="plugin.yaml"
min_evey_version: "0.1.24"   # the first server that accepts a slot declared both ways
web_root: dist
preferred_ui: native         # or webview, or auto
frontend:
  - slot: home.section
    src: dist/home.js
sdui:
  - slot: home.section
```

- `preferred_ui` is the author's choice for those slots: `native` (also what
  applies when it is left out), `webview` or `auto`. It changes nothing for a
  slot declared one way only.
- `auto` leaves the choice to each device. A television draws the native
  surface. Elsewhere the web module is drawn where the device holds it, and
  the native surface on a device with little memory, in a browser without
  WebGL, or on a device that fell behind on the module: the host measures the
  frames the module's page asks for against those it gets while the page is
  in view, and a page that gets fewer than half of what its frame budget
  allows for ten seconds, or that is frozen for its time, makes the device
  draw the plugin natively, for a day the first time and for two weeks when
  it happens again. What a device draws, and why, is written to the plugin's
  log when it changes. A client that predates `auto` draws the web module.
- The administrator may choose otherwise, plugin by plugin, on the plugin's
  card in the administration: the author's choice, native, the web module,
  or automatic. Their choice is kept when the plugin is updated.
- A client that cannot draw the chosen kind draws the other one. The web app
  for television browsers shows the web module even in native mode; a
  third-party client with no embedded browser shows the native surface even
  in webview mode.
- The two are separate interfaces of the same backend. A viewer's values are
  shared when both keep them in the viewer's `prefs`: the web module through
  `evey.prefs`, the backend through the request's [`viewer`](#answer-the-request)
  grant. Values the backend keeps in its own store are its own.
- An earlier server refuses such a manifest: name the version in
  `min_evey_version`.

## Answer the request

The server sends the plugin an `OnEvent` call and waits for the answer, as it
does for a metadata request:

| `event_type` | When | Answer |
|---|---|---|
| `sdui.render` | A client draws the slot, or reloads it | The document |
| `sdui.action` | The viewer pressed a button, chose an option or submitted an input whose action is `invoke` | The new document, drawn in place of the old one |

`payload_json` is the request:

```json
{
  "slot": "media.detail.sidebar",
  "schema_version": 1,
  "surface": "tv",
  "locale": "fr",
  "context": { "media_id": "0196f0c2-7d3e-7c55-9a41-2f7f6f1f8a10", "library_id": "" },
  "user": { "id": "0196e9aa-10b2-7e0f-8e0b-51c1c1a6f3d2", "profile_id": "0196e9aa-2c44-7b1a-b0d3-9c2f0e1d4a77" },
  "viewer": "q3J0Yk1uV2s4dE5aR2hMc1pvQ2VjVzNyX2x0bUNkR0E",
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
| `viewer` | A grant on the viewer's `prefs`, present only when the plugin holds the `prefs` permission. Passed as `viewer` to `GetData`, `SetData`, `DeleteData` or `ListDataKeys`, it reaches the values the plugin's web module keeps for this viewer. It names no one, and lapses once the plugin has answered. |
| `action` | Only in `sdui.action`: the `name` and `params` of the control. An [input](#input) adds what the viewer typed to `params`, under its own name. |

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
  already holds, and let a `refresh` bring the rest. A client that got no
  answer keeps the document it had, says so in one short line, and asks
  again two seconds later, then less and less often: a plugin Evey had put
  to sleep is woken by the request and answers the next one.
- **One viewer at a time.** A client keeps a document for the profile that
  asked for it and for no one else, sends one action per press, and draws
  the answer to an action over any refresh that was still on its way.
- **Nothing to show** is `handled: false`, or a document with no node: the
  slot takes no room.
- **An action is input.** A client sends back the `name` and `params` the
  document gave the button, but a client can send anything. Check the name,
  check each parameter, and answer the document as it now stands.
- **The document is per request.** The server keeps none: every draw asks
  again, and nothing is cached between viewers.
- The answer is limited to 1 MiB.

### Whose permissions

The context is checked before the plugin is asked. A `media_id` or a
`library_id` reaches the plugin only when the viewer may open it: the item
exists, its library is one of theirs, and their profile's parental settings
let it through. A request that names anything else is answered `404`, like a
surface that does not exist, and the plugin hears nothing.

That check covers the context and nothing more. **Every call the plugin
makes to the host runs with the plugin's own permissions, not the
viewer's.** `GetMediaItem`, `ListMediaItems` or `SearchMedia` answer what
`api.library` grants the plugin: every library, whatever the viewer's
grants, and titles their parental settings would hide. The host does not
know which viewer a call is made for.

So a document that shows more than the request's own context is the
plugin's responsibility:

- Show the `media_id` and the `library_id` of the request freely: the
  viewer was checked against them.
- Anything else read from the host (a list, a search, another library, an
  item named by an action's `params`) must not put titles, artwork or
  figures about single items in a document, unless every viewer of the
  server may see them. Counts over a whole library say little; a list of
  titles says what a profile was kept from.
- An action's `params` come from the client. An id in them was **not**
  checked: do not read it from the host and show the result.

The same holds for what a plugin **writes**. `SetData` and `SetConfig` run as
the plugin: the host does not ask whether the viewer may change the value.
Keep what belongs to a viewer in the viewer's `prefs`, through the request's
`viewer` grant (or under a key made from the request's `user`), and write a
server-wide value only for an action that comes from an administration
surface.

### Administration surfaces

A surface in a slot whose name starts with `admin.` is for administrators:
the server draws it, and takes its actions, for an administrator only.
Anyone else is answered `404`, like a surface that does not exist, and the
plugin hears nothing. So in such a slot, and only there, the request's
`slot` is the proof that an administrator is acting.

A plugin that fills both `settings.user.appearance` and
`admin.plugin.config` therefore reads `slot` before it applies an action:

```js
// A profile's own choice, from the profile's settings.
if (request.slot === "settings.user.appearance") await setData(`place:${request.user.profile_id}`, value);
// The server's default, from the administration only.
if (request.slot === "admin.plugin.config") await setConfig("city", value);
```

`SetConfig` writes a key of the plugin's `config_schema`, validated like
the administration's own form; the generated form and the surface then show
the same value. A plugin that fills `admin.plugin.config` has its surface
drawn in place of that form.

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
| `layout` | `stack`: nodes one under the other. `grid`: side by side where there is room (the web, the television); the phone stacks them. A `layers` frame always takes a row of its own. | `stack` |
| `refresh` | Seconds between two automatic reloads while the surface is on screen, from 10 to 3600. `0`: never. | `0` |
| `nodes` | The nodes, top to bottom. | none |

The server validates the document before a client sees it, and corrects
rather than refuses: a wrong value takes its default, an oversized one is
cut. What is validated:

- every visible value is **plain text**. Markup is shown as typed; there is
  no HTML, no Markdown and no colour in the schema;
- a **picture** is a file of the plugin, named by its path: never an
  address. See [Pictures](#pictures);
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
{ "type": "text", "value": "Nothing here yet.", "tone": "muted", "size": "md" }
```

`size` is `sm`, `md` (the default), `lg` or `xl`: steps of the app's own
type scale, not a measure. `weight` is `regular` (the default) or `bold`.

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
an `invoke` is on its way, the controls of the surface are held.

### image

A picture of the plugin.

```json
{ "type": "image", "src": "moon/8.png", "alt": "Full moon", "fit": "contain", "size": "md", "rev": "" }
```

| Field | Value |
|---|---|
| `src` | The file, as a path under the plugin's `web_root`. See [Pictures](#pictures). |
| `alt` | What the picture shows, for a screen reader. Empty for decoration. |
| `fit` | `contain` (the default): the whole picture. `cover`: fills its box, cropped. |
| `size` | `auto` (the default), `sm`, `md`, `lg`: steps the app chooses. `fill`: the width of its container. |
| `rev` | Optional revision of the file. See [Pictures](#pictures). |

### video

A short, silent, looping video: a moving background, not a film.

```json
{ "type": "video", "src": "sky/clear-day.mp4", "poster": "sky/clear-day.jpg", "alt": "Clear sky" }
```

| Field | Value |
|---|---|
| `src` | An MP4 file under the plugin's `web_root`, encoded in H.264. |
| `poster` | Optional image shown until the video plays, and in its place wherever it does not play. |
| `alt`, `rev` | As for an image. |

It always plays muted, in a loop, without controls, and takes no focus. A
document carries **one** video; a second one is replaced by its `fallback`.
Name the video of the state the document is in (the sky of this hour), not
one per state: a client downloads what the document names and nothing else.

### overlay

A short, silent, looping video drawn over the layers under it in `screen`:
its black vanishes and its light adds to the picture. Rain or snow recorded
alone on black, laid over a sky.

```json
{ "type": "overlay", "src": "fx/rain.mp4", "blend": "screen" }
```

| Field | Value |
|---|---|
| `src` | An MP4 file under the plugin's `web_root`, encoded in H.264, light on black. |
| `blend` | `screen`, the only blend; any other value reads as `screen`. |
| `rev` | As for an image. |

It is drawn only as a layer of a `layers` frame, over what comes before it,
and plays like a `video`: muted, in a loop, without a poster. A document
carries **one** overlay; a second one is replaced by its `fallback`. A client
that does not know it skips it: the picture under it shows as it is. Kept
apart from the sky, the same three loops of rain and snow serve every sky
of a plugin instead of each sky carrying its own.

### layers

A frame whose children are drawn over one another: a background, and what is
read over it.

```json
{
  "type": "layers",
  "ratio": "3:1",
  "layers": [
    { "anchor": "fill", "child": { "type": "video", "src": "sky/clear-day.mp4", "poster": "sky/clear-day.jpg" } },
    { "anchor": "top-end", "child": { "type": "image", "src": "sun.png", "alt": "Sun", "size": "lg" } },
    { "anchor": "start", "child": { "type": "text", "value": "7 °C", "size": "xl" } }
  ]
}
```

| Field | Value |
|---|---|
| `ratio` | The frame's shape: `16:9` (the default), `21:9`, `32:9`, `4:3`, `3:1` or `1:1`. Its width is the surface's. In `home.section` the frame takes the height the home gives every plugin there, a web module's as well, and the ratio does not apply. |
| `layers` | Up to 12 layers, the first the lowest. |
| `layers[].anchor` | Where the child sits: `fill` (covers the frame), `top-start`, `top`, `top-end`, `start`, `center` (the default), `end`, `bottom-start`, `bottom`, `bottom-end`. `start` and `end` follow the reading direction. |
| `layers[].child` | One node: `text`, `image`, `video`, `overlay`, `kv`, `statBar`, `link` or `button`. |

Layers that share an anchor stand one under the other, in their order: a
temperature with the city under it is two `top-end` layers.

There are no coordinates: an anchor names a corner, an edge or the centre,
and the app keeps a margin. Text over a picture is drawn light with a
shadow, whatever the theme, so keep the picture under it dark enough to
read on.

### input

A text field whose value is sent to the plugin.

```json
{ "type": "input", "name": "q", "label": "Change city", "placeholder": "City name", "value": "", "submit": "Search", "action": { "type": "invoke", "name": "search" } }
```

| Field | Value |
|---|---|
| `name` | The name the typed value is sent under. Same form as an action's parameter name. |
| `label`, `placeholder` | Text. |
| `value` | What the field holds when the document is drawn, 100 characters at most. |
| `submit` | The label of the button that sends it. Without one, the keyboard's own key sends it. |
| `action` | An `invoke` action. Nothing else is accepted: an input without one is drawn disabled. |

When the viewer submits, the plugin receives `sdui.action` with the action's
`params` and the typed text added under `name`: here
`{ "name": "search", "params": { "q": "Springfield" } }`. The text is the
viewer's: 100 characters at most, anything in it. Answer the new document
with the field's `value` set to what was searched, and the results under
it.

### options

A list where the viewer picks one line.

```json
{
  "type": "options",
  "label": "Choose a city",
  "items": [
    { "label": "Springfield", "detail": "Illinois, United States", "selected": true, "action": { "type": "invoke", "name": "city", "params": { "lat": "39.80172", "lon": "-89.64371" } } }
  ]
}
```

| Field | Value |
|---|---|
| `label` | Text, optional: what is being chosen. |
| `items[].label` | The line. |
| `items[].detail` | Optional second line: what tells two lines of the same label apart. |
| `items[].selected` | `true` on the line in force. |
| `items[].action` | Run when the line is chosen. A line without one is drawn disabled. |

## Pictures

An `image` and a `video` name a **file of the plugin**, by its path under
the plugin's `web_root`:

```yaml title="plugin.yaml"
web_root: assets          # assets/sky/clear-day.mp4 is "sky/clear-day.mp4"
```

- A path is made of names of letters, digits and `. _ -`, separated by `/`.
  An address (`https://...`, `//host/...`, `data:`), a leading `/`, a query
  string or `..` is not a path: the node is replaced by its `fallback`, or
  dropped. A document cannot make a client fetch anything from another host.
- An image is a PNG, a JPEG or a WebP of at most **2 MiB**. A video is an
  MP4 whose picture is **H.264**, of at most **3 MiB**. The server opens the
  file before the document leaves: one that is missing, too heavy or of
  another kind is replaced by its `fallback`, or dropped.
- Evey serves the file to the signed-in viewer. Clients keep what they
  downloaded: a document that names the same file again costs nothing.
- **A file is the same for everyone.** Any signed-in viewer may fetch it,
  and a television or a phone keeps it for whoever uses the device next.
  What is personal goes in the document, never in a file.
- **`rev`** tells them when to fetch it again. A file whose content changes
  under the same name (a picture the plugin rewrites) carries a `rev` that
  changes with it: letters, digits and `. _ -`, 32 characters at most.

**A picture the plugin makes.** The plugin's folder is its own: it can write
a file under its `web_root` while it runs (a chart it drew, a photo it read
through the host's `Fetch`), then name it like any other, with a `rev`. The
server checks it like the files of the package.

**Keep videos light.** A background loop is a few seconds of soft shapes at
a modest size (640 by 360 is enough behind text), encoded for the web: H.264,
no audio track, the index at the front of the file (`-movflags +faststart`
with ffmpeg). Most fit in a few hundred kilobytes. Draw them so the last
frame runs into the first.

## Limits

| What | Limit |
|---|---|
| Nodes in a document | 250 |
| Panel nesting | 6 levels |
| Text | 500 characters per value |
| Children, pairs, rows, items | 100 per node |
| Columns, cells per row | 12 |
| Parameters of an `invoke` | 16 |
| Layers in a `layers` node | 12 |
| Videos in a document | 1 |
| A video file | 3 MiB, H.264 in MP4 |
| An image file | 2 MiB, PNG, JPEG or WebP |
| A picture's path | 200 characters |
| The value of an `input` | 100 characters |
| `refresh` | 10 to 3600 seconds |

Past a limit the document is cut, not refused.

## Versions and older clients

The schema only grows. Within version 1, a later server and later apps may
know more node types and more fields than the ones on this page, and every
client follows the same rules for what it does not know:

- an **unknown field** is ignored;
- an **unknown value** of `tone`, `layout`, `size`, `fit`, `ratio` or
  `anchor` takes the default;
- an **unknown action** leaves its control disabled;
- an **unknown node type** is replaced by its `fallback` when it carries
  one, and dropped otherwise.

`fallback` is how a plugin uses a newer node without leaving older clients
with a hole:

```json
{ "type": "gauge", "value": 2, "max": 2, "fallback": { "type": "text", "value": "Score: 2 / 2" } }
```

A client that knows `gauge` draws it; any other draws the text. A fallback
may carry a fallback of its own.

`image`, `video`, `overlay`, `layers`, `input`, `options`, the `size` and the `weight`
of a text, and layers stacked on one anchor joined version 1 after its first
release. An app from before them follows
the rules above: give each of those nodes a `fallback` when the surface must
still say something there (the figures of a `layers` frame as a `panel`, a
`video` as its still `image`).

A change that older clients could not survive would be a version 2. The
request's `schema_version` says which version the server expects; answer
that one. A document that declares another version is refused by the server
and drawn by no client.

## On each screen

- **Web**: a `grid` layout puts panels side by side, a `layers` frame on a
  row of its own. Links and rows are real
  links (they open in a new tab on demand). A video is fetched when its
  surface scrolls into view and pauses out of it; a viewer who asked their
  system for less motion sees the poster.
- **Phone**: nodes are stacked, controls are touch targets, a screen reader
  reads each control's label. A video plays while its screen is in front
  and its surface is in view.
- **Television**: a `grid` layout puts up to three nodes side by side, a
  `layers` frame on a row of its own; any other document is stacked. Every
  link, navigable row, button, option and input is one stop for the remote,
  in document order; a document with no control takes no focus at all. The
  page scrolls to the control that holds the focus and to nothing else: a
  frame with no control in it may stay off screen, so put a control in what
  must be seen (the weather example moves its refresh button into the sky
  when `surface` is `tv`). OK on an input opens the
  on-screen keyboard, whose search key sends the text. Keep controls few
  and labels short. A video holds the device's video decoder only while its
  screen is in front: it is given back before a film starts, and the poster
  stands in meanwhile. Targets under
  `/media`, `/library` and `/player`, and `/home`, `/search`, `/settings`
  open the matching screen; a deeper settings path goes nowhere on the
  television.
- The web app for television browsers draws frames only: a plugin that
  declares only native surfaces shows nothing there. A slot declared
  [both ways](#both-in-one-slot) shows its web module there.

## Test it

`surface.js` in the three examples builds the document from plain data, with no
dependency, so it runs under any test runner without a server. To see what
the server makes of a document, install the plugin and read what a client
receives:

```bash
curl -s "$SERVER/api/v1/plugins/$PLUGIN_ID/sdui/home.section" -H "Authorization: Bearer $TOKEN" | jq
```

The [conformance vectors](../api/native-ui-client.md#conformance-vectors)
list, case by case, what validation does to a document.

<!-- sources
manifest: internal/domain/plugin/model.go - PluginManifest.Sdui, validateSdui, validateWebRoot, SlotNames ; internal/domain/plugin/slots.go - SduiSlots, IsAdminSlot ; internal/domain/plugin/sdui_manifest_test.go
admin slots: internal/adapters/driving/http/plugin_sdui_handler.go - pluginSduiRequest ; internal/adapters/driving/http/plugin_sdui_handler_test.go - TestPluginSdui_AdminSlot
pictures: internal/domain/sdui/sdui.go - SafeAsset, MaxVideoBytes, MaxImageBytes, MaxVideos ; internal/app/plugin/sdui_assets.go - SduiAssetDir.Check, isH264MP4 ; internal/app/plugin/sdui_assets_test.go ; internal/adapters/driving/http/plugin_asset_handler.go
input, options: frontend/packages/client/src/sdui/useSduiSurface.ts - withTypedValues
video on each client: frontend/apps/web/src/features/sdui/sduiAssets.ts ; frontend/apps/tv/src/features/sdui/SduiVideo.tsx ; frontend/packages/client/src/sdui/videoGate.ts ; frontend/apps/tv/app/(auth)/player/[id].tsx - holdSduiVideos
consent: internal/app/plugin/permissions.go - DiffSlots ; internal/app/plugin/sdui_escalation_internal_test.go
events, payload, timeout: internal/app/plugin/sdui_surface.go - SduiRenderEvent, SduiActionEvent, sduiPayload, sduiAskTimeout ; internal/app/plugin/sdui_surface_test.go
schema, limits, validation: internal/domain/sdui/sdui.go - Sanitize, SafePath, NodeTypes ; frontend/packages/client/src/sdui/schema.ts - sanitizeSduiDocument ; frontend/packages/client/src/sdui/conformance.json
renderers: frontend/apps/web/src/features/sdui/SduiRenderer.tsx ; frontend/packages/client/src/native/SduiView.tsx ; frontend/apps/tv/src/features/sdui/SduiSurface.tsx - tvSduiNavTarget ; frontend/apps/mobile/src/features/sdui/SduiSurface.tsx
examples: frontend/packages/client/src/sdui/examplePlugins.test.ts ; frontend/packages/client/src/sdui/weatherExample.test.ts
decision: docs/adr/0021-plugins-on-tv.md
-->
