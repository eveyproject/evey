# Rendering plugin interfaces in a client

This page is for someone writing a client of an Evey server (a phone or TV
app in another toolkit, a desktop client) who wants plugins to show up in it.
A plugin can describe its interface as data, a **document** of nodes, instead
of shipping a web page. A client fetches the document over HTTP and draws it
with its own widgets: no embedded browser, no JavaScript to run.

The first-party apps do exactly what this page describes. What a plugin
author sees of the same contract is in
[Native interface](../plugins/native-ui.md), which also holds the reference
of every node.

## The calls

All calls take the session token of a signed-in user,
`Authorization: Bearer <accessToken>`, obtained as in
[Writing a playback client](playback-client.md#1-sign-in). An API key is not
accepted on these routes.

### 1. Find the surfaces

```http
GET /api/v1/plugins
```

```json
{
  "plugins": [
    {
      "id": "0196f1d3-8a44-7f0e-b6a1-3c5d7e9f1b20",
      "name": "sdui-library-stats",
      "version": "1.0.0",
      "kind": "plugin",
      "webRoot": "",
      "frontend": [],
      "externalFetch": [],
      "hostPermissions": [],
      "sdui": [ { "slot": "home.section" }, { "slot": "library.sidebar" } ],
      "held": { "frontend": [], "sdui": [] }
    }
  ]
}
```

The list holds the enabled plugins. `sdui` names the slots a plugin fills
with a native surface; it is always an array. `frontend` lists web modules
for a sandboxed frame: a client without an embedded browser ignores it.

A plugin may provide the same slot both as a web module and as a native
surface. The list then names that slot once, under the kind to draw: in
`sdui` when the native surface is chosen (by the plugin's author or by the
administrator), in `frontend` when the web module is. The half left out is
under `held`, with the same two arrays. A client that draws native surfaces
only reads `sdui` and `held.sdui`: it then shows the plugin's surface even
where the web module was chosen. A client that draws both kinds reads
`sdui` and `frontend`, and ignores `held`.

A slot is a place in the app:

| Slot | Where to draw it | Context to send |
|---|---|---|
| `home.section` | A section of the home screen | none |
| `home.hero` | The top of the home screen | none |
| `library.sidebar` | Beside or under a library's content | `libraryId` |
| `media.detail.sidebar` | On the page of a film, series or episode | `mediaId` |
| `sidebar.bottom` | The foot of the main navigation | none |
| `settings.user.appearance` | The plugin's own page in the signed-in profile's settings | none |
| `admin.plugin.config` | The plugin's own panel in the administration, in place of the generated settings form. Administrators only: anyone else is answered `404`. | none |

Draw the slots your app has a place for and skip the others. Fetch the list
again when the app comes back to the foreground: plugins are installed,
updated and disabled while it runs.

### 2. Fetch a surface's document

```http
GET /api/v1/plugins/{id}/sdui/{slot}?surface=tv&version=1&mediaId={mediaId}
```

| Query | Value |
|---|---|
| `surface` | `web`, `mobile`, `tv` or `other` (the default). Passed to the plugin as a hint. |
| `version` | The schema version the client draws: `1`. Send it. |
| `mediaId` | The item on screen, for `media.detail.sidebar`. |
| `libraryId` | The library on screen, for `library.sidebar`. |

```json
{
  "version": 1,
  "layout": "grid",
  "refresh": 300,
  "nodes": [
    {
      "type": "panel",
      "title": "Library at a glance",
      "subtitle": "All libraries",
      "children": [
        { "type": "kv", "pairs": [ { "k": "Titles in all", "v": "100", "tone": "accent" } ] },
        { "type": "statBar", "items": [ { "label": "Films", "value": 30, "max": 100 } ] },
        { "type": "text", "value": "Counted when this panel was drawn.", "tone": "muted" }
      ]
    },
    {
      "type": "panel",
      "title": "Share of the titles",
      "subtitle": "",
      "children": [
        { "type": "table", "columns": ["Kind", "Titles", "%"], "rows": [ { "cells": ["Films", "30", "30 %"], "tone": "default", "to": "" } ] },
        { "type": "link", "label": "Search the library", "to": "/search", "tone": "accent" }
      ]
    }
  ]
}
```

The server has already validated the document: every field of every node is
present with its type, defaults filled in. A document with no node means the
plugin has nothing to show: give the slot no room.

### 3. Send an action

For a button, an option or an input whose action is `invoke`:

```http
POST /api/v1/plugins/{id}/sdui/{slot}/actions?surface=tv&version=1&mediaId={mediaId}
Content-Type: application/json

{ "name": "verdict", "params": { "value": "like" } }
```

Send the `name` and `params` of the control's action, unchanged, with the
same query as the fetch. An `input` adds one parameter: the text the viewer
typed, under the input's `name`. It never replaces a parameter the action
already carries, and the map stays within 16 entries.

```json
{ "name": "search", "params": { "q": "Springfield" } }
```

The answer is the surface's new document, in the same format: draw it in
place of the old one. The body is limited to 16 KiB.

### 4. Fetch a picture

An `image` and a `video` name a file of the plugin by a path, `src`:

```http
GET /api/v1/plugins/{id}/assets/{src}?v={rev}
Authorization: Bearer <accessToken>
```

Build the address from the plugin's id and the node's `src`, each path
segment percent-encoded; add `?v={rev}` when the node's `rev` is not empty.
`src` is never an address: there is nothing else to fetch a picture from,
and a client never follows one found in a document.

- The file needs the session token, in the header. A player or an image
  view that cannot send a header may pass it as `?token=`; prefer the
  header, an address ends up in logs.
- The answer carries an `ETag` and supports `Range`. **Keep what you
  download**, keyed by the address (`rev` included): a document that names
  the same file again, on a reload or after an action, must not download it
  again. A new `rev` is a new file.
- An image is a PNG, a JPEG or a WebP of at most 2 MiB; a video is an H.264
  MP4 of at most 3 MiB. The server checked both before it served the
  document.
- `404`: the file is gone (the plugin was updated). Draw the node empty and
  fetch the document again.

### Statuses

| Status | Meaning | What to do |
|---|---|---|
| `200` | The document. | Draw it. |
| `400` | A malformed request. With `{"message": "unsupported schema version", "supported": [1]}`: the server does not speak the `version` sent. | Do not retry. Draw nothing. |
| `401` | The session token is missing or expired. | Refresh the token, retry once. |
| `404` | No such surface: the plugin is gone, disabled, stopped, or no longer fills that slot. The same answer is given when the signed-in user may not open the `mediaId` or the `libraryId` of the request, and when a user who is not an administrator asks for a slot whose name starts with `admin.`, so these cannot be told apart. | Drop the surface; fetch the plugin list again. |
| `429` | Too many requests. | Wait before the next fetch. |
| `502` | The plugin answered a document the server cannot serve. | Show a short "could not load" line; retry later. |
| `504` | The plugin did not answer in five seconds. | Same. |

Answers are never cacheable (`Cache-Control: no-store`): a document depends
on the viewer. Keep a document, and any picture you store, under the account
and the profile it was fetched as, and drop the answer to a request sent as
a viewer who has since left: what one profile was shown is never what the
next one finds.

## The document

```json
{ "version": 1, "layout": "stack", "refresh": 0, "nodes": [] }
```

| Field | Value |
|---|---|
| `version` | `1`. |
| `layout` | `stack` (one node under the other) or `grid` (side by side where the screen is wide; stacking is always a correct rendering). |
| `refresh` | Seconds between automatic reloads while the surface is visible, `0` for none or `10` to `3600`. |
| `nodes` | The nodes to draw, in order. |

Version 1 has twelve node types. Their fields are described in the
[node reference](../plugins/native-ui.md#nodes); as served, they are:

| `type` | Fields |
|---|---|
| `panel` | `title`, `subtitle`: text. `children`: nodes. |
| `text` | `value`: text. `tone`. `size`: `sm`, `md`, `lg` or `xl`. `weight`: `regular` or `bold`. |
| `kv` | `pairs`: list of `{k, v, tone}`. |
| `table` | `columns`: list of text. `rows`: list of `{cells, tone, to}`. |
| `statBar` | `items`: list of `{label, value, max}`; numbers, `max` at least 1. |
| `link` | `label`: text. `to`: target. `tone`. |
| `button` | `label`: text. `tone`. `action`: an action or `null`. |
| `image` | `src`: a picture's path. `alt`: text. `fit`: `contain` or `cover`. `size`: `auto`, `sm`, `md`, `lg` or `fill`. `rev`. |
| `video` | `src`: a picture's path, an MP4. `poster`: a picture's path or empty. `alt`: text. `rev`. |
| `overlay` | `src`: a picture's path, an MP4. `blend`: `screen`. `rev`. |
| `layers` | `ratio`: `16:9`, `21:9`, `32:9`, `4:3`, `3:1` or `1:1`. `layers`: list of `{anchor, child}`, `child` one node. Layers sharing an anchor stand one under the other, in their order. |
| `input` | `name`, `label`, `placeholder`, `value`, `submit`: text. `action`: an `invoke` action or `null`. |
| `options` | `label`: text. `items`: list of `{label, detail, selected, action}`. |

- **Text** is plain text of at most 500 characters. Never interpret it as
  markup.
- **`tone`** is `default`, `accent`, `ok`, `warn` or `muted`. Map each to a
  colour of your theme. The schema carries no colour.
- **A target** (`to`) is either empty or a path of the app: `/home`,
  `/search`, `/settings` and what lies under them, `/library/{id}`,
  `/media/{id}`, `/player/{id}`. Map it to your own screen for that thing.
  It is never a URL.
- **A picture's path** (`src`, `poster`) is a relative path of names made
  of letters, digits and `. _ -`, ending in `.png`, `.jpg`, `.jpeg`,
  `.webp` or, for a video, `.mp4`. It is never a URL. **`rev`** is empty or
  a short token of the same characters.
- **An anchor** is `fill`, `top-start`, `top`, `top-end`, `start`,
  `center`, `end`, `bottom-start`, `bottom` or `bottom-end`.
- **An action** is `{"type": "navigate", "to": "..."}`,
  `{"type": "refresh"}` or `{"type": "invoke", "name": "...", "params": {...}}`
  where `params` maps text to text.

## Rendering rules

1. **Draw nodes in order**, with your own widgets and your own theme. A
   panel is a titled group; a `statBar` item is a bar filled to
   `value / max`, clamped between empty and full.
2. **Controls.** A `link` with a target, a table row with a target and a
   `button` with an action are controls: focusable, activated by a tap, a
   click, or OK on a remote. A `link` or a row whose `to` is empty is plain
   text, and a `button` whose `action` is `null` is drawn disabled. On a
   television, make each control one focus stop, in document order, and give
   a document without controls no focus stop. A television page usually
   scrolls to the focused control only: when a control inside a `layers`
   frame takes the focus, bring the whole frame on screen if it fits.
3. **Navigation.** On a `link`, a row or a `navigate` action, open your
   screen for the target. If your app has no screen for it, do nothing.
4. **`refresh` action.** Fetch the document again.
5. **`invoke` action.** Post it, hold the surface's controls until the
   answer arrives, draw the answered document. One press sends one action:
   ignore a second press until the first is answered. The answer is the
   newest document: a refresh still on its way when it arrives, asked before
   the action or while it ran, carries an older one, so drop its answer.
   Give up an action that is not answered after about fifteen seconds and
   give the controls back. On an error keep the document that is on screen
   and tell the viewer, in one short line, that it did not go through.
6. **Automatic reload.** While the surface is visible and `refresh` is not
   `0`, fetch again every `refresh` seconds. Stop when it leaves the screen.
   Keep the current document on screen while the next one loads, and keep
   the focus where it is when the control it sits on still exists.
7. **Failure.** A surface that fails to load takes one short line, or
   nothing; it never blocks the screen it sits in. When a refresh fails,
   keep the last document on screen and say, in one short line, that it is
   not current. After a `429`, a `502`, a `504` or no answer, ask again
   after 2, 5 and 15 seconds, then no more often than every 30 seconds: a
   plugin put to sleep is woken by the request and answers a few seconds
   later. After a `400`, a `403` or a `404`, draw nothing, say nothing and
   do not ask again on a timer: ask again when the list of surfaces changes
   or the screen is opened again.
8. **`text` sizes.** `sm`, `md`, `lg`, `xl` are four steps of your own type
   scale, `md` your body text.
9. **`image`.** Draw the file at a size of your choosing for `sm`, `md`,
   `lg`; `fill` takes the container's width; `auto` is the picture's own
   size within the container. `alt` is the accessible name; an empty `alt`
   is decoration, hidden from a screen reader.
10. **`layers`.** A frame as wide as the surface, of the given `ratio`: in
    a `grid` it takes a row of its own, the nodes before and after it share
    the other rows. Draw
    the layers in order, the first the lowest. `fill` covers the frame;
    every other anchor places the child at that corner, edge or centre,
    inside a margin of your choosing, `start` and `end` following the
    reading direction. Text in a layer is read over a picture: draw it
    light with a shadow or a scrim, whatever your theme; keep a tone the
    document asked for. Clip the frame's content to its shape.
11. **`video`.** A background, never a player:
    - play it **muted**, in a **loop**, **without controls**, scaled to
      cover its box; it is not a focus stop and never goes full screen or
      picture in picture;
    - a document holds at most one. **Download it only when its surface is
      visible** (on screen, on the screen in front), and download nothing
      the document does not name: no preloading of the videos of other
      states;
    - **keep the file** (rule of [the picture fetch](#4-fetch-a-picture)): a
      reload that names the same video must reuse it;
    - show `poster` until the first frame, and in the video's place
      whenever it does not play;
    - stop it, and **release its decoder**, when the surface leaves the
      screen or another screen comes in front;
    - on a device with a single hardware video decoder (most televisions),
      release it **before** your player opens a film, and do not start a
      background video while one plays. The first-party television app
      holds every background video from the moment its player screen opens
      until it closes;
    - a client that plays no video draws `poster` as an image, or nothing.
    - an **`overlay`** is a second loop drawn over the layers before it with
      the `screen` blend (black vanishes, light adds), clipped to the frame
      and blending with nothing outside it. Play and release it like the
      `video`, with no poster; outside a `layers` frame, or in a client
      that cannot blend, draw nothing. A document holds at most one.
12. **`input`.** A single-line text field with its `label`, `placeholder`
    and initial `value`, limited to 100 characters, and a button labelled
    `submit` when it is not empty. Submitting (the button, or the
    keyboard's own key) posts the `action` with the typed text added to
    its `params` under `name`. An `action` of `null` draws the field
    disabled. When a new document arrives with another `value`, show that
    one. On a television the field is a focus stop: OK opens the on-screen
    keyboard, and the submit button is the next stop.
13. **`options`.** A list where one line is chosen: draw `label` as its
    title, each item as a line with its `detail` under or beside it, and
    mark the items whose `selected` is true. Each item with an action is a
    control (a focus stop on a television); choosing it runs the action.
    Expose it as a single-choice group to a screen reader.

## Unknown types, fields and versions

The schema grows without breaking a client that follows these rules. They
are the same for every client, and the server applies them too, so a client
normally receives nothing it does not know. It still must apply them: a
client may be older than the server it talks to.

| What the client meets | What it does |
|---|---|
| A field it does not know | Ignores it. |
| A `tone` or `layout` it does not know | Uses `default`, `stack`. |
| A `size`, `fit`, `ratio` or `anchor` it does not know | Uses the default: `md` (text) or `auto` (image), `contain`, `16:9`, `center`. |
| An action `type` it does not know | Draws the control disabled. |
| A node `type` it does not know, with a `fallback` field | Draws the `fallback` node instead (which may itself be unknown and carry a fallback). |
| A node `type` it does not know, without `fallback` | Skips the node. Its siblings are drawn. |
| A document whose `version` is not one it draws | Draws nothing for that surface. |
| A `400` that lists `supported` versions | Draws nothing for that surface, on this server. |

A server only ever serves the version asked for in `version`. A newer server
that speaks several versions keeps answering `version=1` to a client that
asks for it.

Version 1 grew this way once already: `image`, `video`, `overlay`, `layers`, `input`,
`options` and the `size` of a text were added after its first release. A
client written against the seven first node types draws their `fallback`,
or skips them, and stays correct.

## Conformance vectors

[`conformance.json`](https://github.com/eveyproject/evey/blob/master/frontend/packages/client/src/sdui/conformance.json) holds the
rules of this page as data: a list of `{name, input, output}` where `output`
is exactly what validating `input` must give. The server and the first-party
apps replay it in their tests, which is what keeps them in agreement.

A client that validates documents itself (recommended: it is what makes an
older client safe against a newer server) can replay the same file. A client
that trusts the server's validation can use each `output` as a rendering
fixture: together they contain every node type, every action and every
default.

Three reference plugins produce real documents to develop against, and
together use every node type:
[`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md) (read-only),
[`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md) (buttons, a
fallback) and
[`sdui-weather`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-weather/README.md) (a video
behind layers, images, a text field and lists of options).

## A complete example

```bash
SERVER=https://evey.example.com
AUTH="Authorization: Bearer $TOKEN"

# The surfaces of the home screen.
curl -s "$SERVER/api/v1/plugins" -H "$AUTH" \
  | jq -r '.plugins[] | select(any(.sdui[]; .slot == "home.section")) | .id'

# One surface's document, as a television.
curl -s "$SERVER/api/v1/plugins/$PLUGIN/sdui/home.section?surface=tv&version=1" -H "$AUTH" | jq

# A pressed button on a title's page.
curl -s -X POST "$SERVER/api/v1/plugins/$PLUGIN/sdui/media.detail.sidebar/actions?surface=tv&version=1&mediaId=$MEDIA" \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"name": "verdict", "params": {"value": "like"}}' | jq

# What was typed in an input named "q", in a profile's settings.
curl -s -X POST "$SERVER/api/v1/plugins/$PLUGIN/sdui/settings.user.appearance/actions?surface=tv&version=1" \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"name": "search", "params": {"q": "Springfield"}}' | jq

# The video a document names, kept on disk.
curl -s "$SERVER/api/v1/plugins/$PLUGIN/assets/sky/clear-day.mp4" -H "$AUTH" -o clear-day.mp4
```

<!-- sources
routes, query, statuses: internal/adapters/driving/http/plugin_sdui_handler.go - registerPluginSduiRoutes, pluginSduiRequest, writePluginSdui ; internal/adapters/driving/http/plugin_sdui_handler_test.go
admin slots: internal/domain/plugin/slots.go - IsAdminSlot ; internal/adapters/driving/http/plugin_sdui_handler_test.go - TestPluginSdui_AdminSlot
pictures: internal/adapters/driving/http/plugin_asset_handler.go - handlePluginAsset ; internal/domain/sdui/sdui.go - SafeAsset ; internal/app/plugin/sdui_assets.go ; frontend/packages/client/src/sdui/schema.ts - sduiAssetPath
video on first-party clients: frontend/apps/web/src/features/sdui/sduiAssets.ts ; frontend/apps/tv/src/features/sdui/SduiVideo.tsx ; frontend/apps/mobile/src/features/sdui/SduiVideo.tsx ; frontend/packages/client/src/sdui/videoGate.ts ; frontend/apps/tv/app/(auth)/player/[id].tsx - holdSduiVideos
typed values: frontend/packages/client/src/sdui/useSduiSurface.ts - withTypedValues
plugin list: internal/adapters/driving/http/plugin_public_handler.go - publicPlugin
service: internal/app/plugin/sdui_surface.go - Render, Invoke, ErrSduiNotFound, ErrSduiNoAnswer, ErrSduiBadAnswer
schema and rules: internal/domain/sdui/sdui.go - Sanitize, SupportedVersion ; frontend/packages/client/src/sdui/schema.ts ; frontend/packages/client/src/sdui/conformance.json
first-party client behaviour: frontend/packages/client/src/sdui/useSduiSurface.ts - useSduiSurface, sduiViewer, sduiRetryDelay, SDUI_ERROR_BACKOFF_MS, SDUI_ERROR_RETRY_MS, SDUI_REQUEST_TIMEOUT_MS ; frontend/apps/web/src/features/sdui/sduiAssets.ts - useSduiAsset ; frontend/packages/client/src/native/SduiView.tsx
rate limit: cmd/evey/http.go - pluginSduiRL
-->
