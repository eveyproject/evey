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
      "sdui": [ { "slot": "home.section" }, { "slot": "library.sidebar" } ]
    }
  ]
}
```

The list holds the enabled plugins. `sdui` names the slots a plugin fills
with a native surface; it is always an array. `frontend` lists web modules
for a sandboxed frame: a client without an embedded browser ignores it.

A slot is a place in the app:

| Slot | Where to draw it | Context to send |
|---|---|---|
| `home.section` | A section of the home screen | none |
| `home.hero` | The top of the home screen | none |
| `library.sidebar` | Beside or under a library's content | `libraryId` |
| `media.detail.sidebar` | On the page of a film, series or episode | `mediaId` |
| `sidebar.bottom` | The foot of the main navigation | none |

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

### 3. Send a pressed button

Only for a button whose action is `invoke`:

```http
POST /api/v1/plugins/{id}/sdui/{slot}/actions?surface=tv&version=1&mediaId={mediaId}
Content-Type: application/json

{ "name": "verdict", "params": { "value": "like" } }
```

Send the `name` and `params` of the button's action, unchanged, with the same
query as the fetch. The answer is the surface's new document, in the same
format: draw it in place of the old one. The body is limited to 16 KiB.

### Statuses

| Status | Meaning | What to do |
|---|---|---|
| `200` | The document. | Draw it. |
| `400` | A malformed request. With `{"message": "unsupported schema version", "supported": [1]}`: the server does not speak the `version` sent. | Do not retry. Draw nothing. |
| `401` | The session token is missing or expired. | Refresh the token, retry once. |
| `404` | No such surface: the plugin is gone, disabled, stopped, or no longer fills that slot. | Drop the surface; fetch the plugin list again. |
| `429` | Too many requests. | Wait before the next fetch. |
| `502` | The plugin answered a document the server cannot serve. | Show a short "could not load" line; retry later. |
| `504` | The plugin did not answer in five seconds. | Same. |

Answers are never cacheable (`Cache-Control: no-store`): a document depends
on the viewer.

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

Version 1 has seven node types. Their fields are described in the
[node reference](../plugins/native-ui.md#nodes); as served, they are:

| `type` | Fields |
|---|---|
| `panel` | `title`, `subtitle`: text. `children`: nodes. |
| `text` | `value`: text. `tone`. |
| `kv` | `pairs`: list of `{k, v, tone}`. |
| `table` | `columns`: list of text. `rows`: list of `{cells, tone, to}`. |
| `statBar` | `items`: list of `{label, value, max}`; numbers, `max` at least 1. |
| `link` | `label`: text. `to`: target. `tone`. |
| `button` | `label`: text. `tone`. `action`: an action or `null`. |

- **Text** is plain text of at most 500 characters. Never interpret it as
  markup.
- **`tone`** is `default`, `accent`, `ok`, `warn` or `muted`. Map each to a
  colour of your theme. The schema carries no colour.
- **A target** (`to`) is either empty or a path of the app: `/home`,
  `/search`, `/settings` and what lies under them, `/library/{id}`,
  `/media/{id}`, `/player/{id}`. Map it to your own screen for that thing.
  It is never a URL.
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
   a document without controls no focus stop.
3. **Navigation.** On a `link`, a row or a `navigate` action, open your
   screen for the target. If your app has no screen for it, do nothing.
4. **`refresh` action.** Fetch the document again.
5. **`invoke` action.** Post it, hold the surface's buttons until the answer
   arrives, draw the answered document. On an error keep the document that
   is on screen.
6. **Automatic reload.** While the surface is visible and `refresh` is not
   `0`, fetch again every `refresh` seconds. Stop when it leaves the screen.
   Keep the current document on screen while the next one loads, and keep
   the focus where it is when the control it sits on still exists.
7. **Failure.** A surface that fails to load takes one short line, or
   nothing; it never blocks the screen it sits in. Retry no more often than
   every 30 seconds.

## Unknown types, fields and versions

The schema grows without breaking a client that follows these rules. They
are the same for every client, and the server applies them too, so a client
normally receives nothing it does not know. It still must apply them: a
client may be older than the server it talks to.

| What the client meets | What it does |
|---|---|
| A field it does not know | Ignores it. |
| A `tone` or `layout` it does not know | Uses `default`, `stack`. |
| An action `type` it does not know | Draws the button disabled. |
| A node `type` it does not know, with a `fallback` field | Draws the `fallback` node instead (which may itself be unknown and carry a fallback). |
| A node `type` it does not know, without `fallback` | Skips the node. Its siblings are drawn. |
| A document whose `version` is not one it draws | Draws nothing for that surface. |
| A `400` that lists `supported` versions | Draws nothing for that surface, on this server. |

A server only ever serves the version asked for in `version`. A newer server
that speaks several versions keeps answering `version=1` to a client that
asks for it.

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

Two reference plugins produce real documents to develop against, and
together use every node type:
[`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md) (read-only) and
[`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md) (buttons, a
fallback).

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
```

<!-- sources
routes, query, statuses: internal/adapters/driving/http/plugin_sdui_handler.go - registerPluginSduiRoutes, pluginSduiRequest, writePluginSdui ; internal/adapters/driving/http/plugin_sdui_handler_test.go
plugin list: internal/adapters/driving/http/plugin_public_handler.go - publicPlugin
service: internal/app/plugin/sdui_surface.go - Render, Invoke, ErrSduiNotFound, ErrSduiNoAnswer, ErrSduiBadAnswer
schema and rules: internal/domain/sdui/sdui.go - Sanitize, SupportedVersion ; frontend/packages/client/src/sdui/schema.ts ; frontend/packages/client/src/sdui/conformance.json
first-party client behaviour: frontend/packages/client/src/sdui/useSduiSurface.ts - useSduiSurface, SDUI_ERROR_RETRY_MS ; frontend/packages/client/src/native/SduiView.tsx
rate limit: cmd/evey/http.go - pluginSduiRL
-->
