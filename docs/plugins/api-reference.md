# Plugin API reference

The contract a plugin is written against: the fields of `plugin.yaml`, the
two gRPC services the backend and the server exchange, and the `window.evey`
bridge an interface module gets in its frame. The walkthrough that uses them
is [Writing a plugin](dev-setup.md); what each permission allows and what the
installer refuses is in [Permissions and slots](security-model.md).

## Manifest

Every ZIP carries a `plugin.yaml` (or `plugin.yml`) at its root, 1 MB at
most.

```yaml title="plugin.yaml"
name: my-plugin              # required; unique, kebab-case
version: 1.2.3               # required; semver, X.Y.Z or X.Y.Z-label
kind: plugin                 # required; "plugin" or "theme"
language: nodejs             # required for a plugin; picks the stubs copied
entrypoint: node index.js    # required for a plugin; the command line the server runs

display_name: My Plugin      # optional; a string, or a map {en: ..., fr: ...}
description: "..."           # optional
author: "..."                # optional
min_evey_version: "1.0.0"    # optional; install/update refused when above the server version

permissions:                 # what the backend and the interface may call
  - network
  - media.read
external_fetch:              # required with "network"; bare hostnames only
  - api.themoviedb.org
capabilities:                # the roles the plugin says it fulfils
  - metadata.provider

web_root: public/            # required when frontend is declared; served as static assets
frontend:
  - slot: home.section       # one of the allowed slots
    src: public/front.js     # must be under web_root

config_schema:               # the fields of the Config panel on the plugin's card
  api_key:
    type: password           # never sent back to any client
    label: API key           # not rendered: the panel labels fields by key
    required: true
  city:
    type: string
    default: Paris
    description: Resolved through geocoding
```

| Field | Rule |
|---|---|
| `name`, `version`, `kind` | Required. `version` must match `X.Y.Z` or `X.Y.Z-label`; an update must carry a higher version than the installed one. |
| `display_name` | The name people see; `name` stays the identifier an update is matched on. One string counts as English and stands for every language; a map is keyed by language tag (`en`, `fr`, `pt-BR`). Each value is 1 to 40 characters, without surrounding spaces or control characters. Today the theme picker shows it. |
| `language` | Required for `kind: plugin`, any value. It picks the stubs copied next to the entrypoint (those of `sdk/<language>/`). For a script started through its shebang (`entrypoint: main.py`), `python`, `nodejs`, `php`, `ruby`, `lua`, `bash` and `sh` also require that interpreter in the image. It does not launch anything. |
| `entrypoint` | Required for `kind: plugin`. The first token is a file of the package (a binary, with `native-binary`, or a script) or else a command of the image found on its `PATH` (`node`, `python3`, `java`, `dotnet`), the rest its arguments; a missing command refuses the install. The process runs in the plugin's directory. |
| `permissions` | Each value must be in the [permissions catalog](security-model.md#permissions-catalog). `network` requires a non-empty `external_fetch`. `network.lan` names no host: the administrator grants the destination after the install ([LAN destination rules](security-model.md#lan-destination-rules)). |
| `external_fetch` | Hostnames. A scheme and a trailing path are dropped at parse; hosts match exactly, a `*.example.com` wildcard is refused at install; an entry without a port allows ports 80 and 443 only, `host:port` allows that port only; an IP literal refuses the install ([rules](security-model.md#external-fetch-rules)). |
| `capabilities` | `metadata.provider`, `media.read`, `media.write`, `webhook.receiver` or `notification.sender`; anything else is refused. A theme may declare none. |
| `web_root` | Required when `frontend` is non-empty; relative, no `..`, no backslash. `.` serves the whole plugin directory and only logs a warning. |
| `frontend[]` | `slot` must be in the [slot list](#slots); `src` must be under `web_root`. |
| `config_schema` | A map of field name to `{type, label, description, required, default, min, max, options}`; `label` is not rendered, the panel labels fields by key. Types: `string`, `text`, `password`, `boolean`, `integer`, `number`, `select` (with `options: [{value, label}]`). |

A theme (`kind: theme`) must not declare `language`, `entrypoint`,
`permissions` or `capabilities`; its format is in [Themes](../themes.md).

**Secrets.** A field of `type: password`, or with `secret: true`, is stored
and handed to the backend as usual but comes back masked from every read
route, the admin **Config** panel included. Saving the panel with the mask
unchanged keeps the stored value, so editing another field never wipes a
secret. The server encrypts it at rest, and decrypts it only for the backend.
A field that a new version of the plugin marks secret is encrypted by the
update itself; without the server's master key that update is refused.

## Backend: the two services

The backend process and the server speak gRPC over two Unix sockets whose
paths arrive in the environment:

```
EVEY_PLUGIN_ID=<plugin id>
EVEY_PLUGIN_SOCK=<path>   # your process listens here and serves PluginService
EVEY_HOST_SOCK=<path>     # your process dials here to call HostService
```

The server authenticates the process on its socket by the PID the kernel
reports (`SO_PEERCRED`); no token is handed to the process. Calls are limited
to 600 per minute per plugin. `proto/plugin/v1/plugin_api.proto` is the
contract; stubs for the bundled languages are copied next to the entrypoint
when the plugin starts ([prerequisites](dev-setup.md#1-prerequisites)).

### Types and deprecated fields

New fields of the plugin API use only types every language reads the same
way: `string`, `int32`, `double`, `bool`, messages, `repeated` and
`map<string, string>`. They have no `google.protobuf.Struct`, `Value`, `Any`
or `Timestamp`, and no 64-bit integer. Ids are strings, dates are RFC 3339
strings in UTC, and a free payload is a JSON object carried in a string
field whose name ends in `_json`.

Six fields that predate this rule are deprecated (`[deprecated = true]` in
the proto). They keep working, and each has a replacement to prefer:

| Deprecated field | Replacement |
|---|---|
| `EventNotification.payload` (Struct) | `payload_json`, a JSON object (`{}` when empty) |
| `EventNotification.timestamp` (Timestamp) | `occurred_at`, RFC 3339 |
| `EventResponse.result` (Struct) | the typed answer of the event (`metadata`, `history_users`, `history_export`), else `result_json` |
| `EmitEventRequest.payload` (Struct) | `payload_json` |
| `MediaItem.extra_fields` (Struct) | `extra_fields_json` |
| `MediaStream.bitrate` (int64) | `bitrate_bps` (int32, bits per second) |

Three fields of `WatchRecord` changed type in place, with no old form kept:
`last_played_at` is an RFC 3339 string (empty when unknown), and
`position_ms` and `duration_ms` are `int32`.

**What the server sends.** Always both forms, to every plugin: the Struct
`payload` and `timestamp` of an event beside `payload_json` and
`occurred_at`, `MediaItem.extra_fields` beside `extra_fields_json`, and
`MediaStream.bitrate` beside `bitrate_bps`. A plugin can move field by
field, and no plugin declares or negotiates anything.

**What the server reads.** For an answer, the typed field that matches the
event it asked comes first, then `result_json`, then the deprecated `result`.
`result_json` and `payload_json` must hold a JSON object (spaces around it
are fine; an empty string counts as absent). Anything else is refused,
never guessed at: an answer whose `result_json` is not an object fails that
request with an error naming the plugin and the field, and an `EmitEvent`
whose `payload_json` is not one answers `INVALID_ARGUMENT`. Both are bounded
to 1 MiB.

**Deprecation notice.** When a plugin sends a deprecated field
(`EventResponse.result` or `EmitEventRequest.payload`), the server logs one
warning naming the plugin, the field and its replacement, once per field and
per plugin start, and the plugin's card in **Admin > Plugins** shows a
**Deprecated API** badge while that plugin runs. The badge reflects what the
running plugin actually sent, never a declared version: a plugin that
receives both forms but sends only current fields has none. A Struct value
with no kind set (an empty `Value`, which some libraries write for a null)
is logged as a warning with the plugin and the field path.

### PluginService: what the server calls

| Method | When |
|---|---|
| `Initialize(plugin_id, config, host_version)` | Once the process has bound its socket. `config` carries the values of `config_schema` the administrator set. Answer `success: false` with an `error` to refuse to start. |
| `HealthCheck()` | Periodically, to tell a live process from a hung one. Answer `healthy: true` while you can serve. |
| `Shutdown(reason)` | When the plugin is disabled, updated, uninstalled or the server stops. Exit soon after answering. |
| `OnEvent(event_type, payload_json, occurred_at, source)` | `metadata.request`, to a plugin with the `metadata.provider` capability ([metadata requests](#metadata-requests) below); `history.users` and `history.export`, to a plugin with the `history.import` permission while the administrator prepares or runs an import ([watch history import](#watch-history-import) below). Answer `handled: false` to any other event. |
| `GetCapabilities()` | Defined in the contract; the server does not call it today. |

### HostService: what the plugin can call

A call whose permission the manifest does not declare is refused with
`PermissionDenied`. Methods marked *not served* answer `Unimplemented`; they
are part of the contract for a later version and are listed so that a stub
does not mislead you.

| Method | Permission | Notes |
|---|---|---|
| `Log(level, message, fields)` | none | Written to the plugin's log, shown under **Logs** on its card. |
| `GetConfig(key)` / `SetConfig(key, value)` | none | The plugin's configuration: the values from the **Config** panel, plus keys the plugin writes itself. At most 256 keys, keys of 256 bytes, values of 16 KiB. |
| `GetData`, `SetData`, `DeleteData`, `ListDataKeys` | none | The [data store](#data-store) below. |
| `EmitEvent(event_type, payload_json)` | none | Published on the server's event bus as `plugin.event.<event_type>`, where webhooks can subscribe to it. `payload_json` is a JSON object; anything else answers `INVALID_ARGUMENT`. |
| `GetMediaItem(id)`, `ListMediaItems(library_id, type, parent_id, limit, offset)` | `api.library` or `media.read` | The full media record, including `file_path`, `provider_ids` and `genres`. |
| `Fetch(url, method, headers)` | `network` | The only way out of the sandbox: `http` or `https`, `GET` or `HEAD`, a host of `external_fetch`, private addresses refused after resolution and through redirects. The body is capped at 8 MiB (`truncated` says so) and the whole request at 20 seconds. The server attaches no credential of its own. |
| `FetchLan(path, method, headers, source_id)` | `network.lan` | A server of the administrator's network the administrator granted to this plugin, a *source*. A plugin may hold several; `source_id` names one, as the `history.users` and `history.export` payloads give it. An empty `source_id` works only when the plugin holds exactly one source; with none, or several, the call answers `FAILED_PRECONDITION` ("several sources: say which one"), as it does for an unknown `source_id`. The plugin gives a path with its query (`/Users?limit=50`); the server builds the URL from that source's grant and adds its API key, which the plugin never sees. `GET` or `HEAD`; a 3xx is returned as it is, never followed. The same limits as `Fetch` ([LAN destination rules](security-model.md#lan-destination-rules)). |
| `ImportWatchHistory(records, playlists, source_id)` | `history.import` | Hands the server up to 500 watch records and 50 playlists read from another media server, only while an import the administrator started is running for this plugin and for the source `source_id` names ([watch history import](#watch-history-import) below). |
| `GetMediaStreams(id)` | `api.library` or `media.read` | The video, audio and subtitle streams of a media item as probed (attachments left out), every `MediaStream` field filled, with `bitrate_bps` and the deprecated `bitrate` both set. Same access rule as `GetMediaItem`; an unknown id answers `NOT_FOUND`. |
| `SearchMedia`, `GetChapters`, `GetSubtitles` | `api.library` or `media.read` | *Not served.* |
| `UpdateMetadata(media_item_id, fields, provider_ids)` | `api.metadata` or `media.write`, and the `metadata.provider` capability | Gives your text for one movie or series unasked, as a [metadata answer](#metadata-requests) would. `fields` carries `locale` (required) and any of `title`, `overview`, `tagline`; the text replaces what you gave for that locale, and `fields` holding only `locale` removes it. `provider_ids` is refused: TMDB identifies the item. What one plugin stores is bounded: 16 locales per item, 200 000 texts and 128 MiB in all. Past a bound the call answers `RESOURCE_EXHAUSTED`; replacing or removing a text you already gave stays possible. |
| `GetUserPreferences` | `api.user` | *Not served.* |
| `SendNotification` | `notification.sender` | *Not served.* |

### Metadata requests

Each time the server matches or refreshes a movie or a series from TMDB, it
sends every enabled `metadata.provider` plugin an `OnEvent` with
`event_type` `metadata.request`, one plugin after the other, and waits up to
15 seconds for each. `payload_json` holds:

| Field | Content |
|---|---|
| `media_item_id` | The item's id, for a later `UpdateMetadata`. |
| `type` | `movie` or `series`. |
| `title`, `original_title` | TMDB's title in the server's language, and the original one. |
| `year` | Absent when unknown. |
| `provider_ids` | `tmdb`, `imdb` and the other ids known for the item. |
| `language` | The language of TMDB's text, for example `fr`. |
| `locales` | Every language the server shows. |

Answer `handled: true` with `metadata`, a `MetadataResult` whose `texts`
hold one `MetadataText` per language:

```js
{ handled: true, metadata: { texts: [
  { locale: "fr", title: "...", overview: "...", tagline: "..." },
  { locale: "de", overview: "..." },
] } }
```

A text without `locale` is in the request's `language`. Leave a field empty
when you do not cover it. A plugin without the typed field can still answer
the same thing as a JSON object in `result_json`: `{"locale": "fr", "title":
"...", "overview": "...", "tagline": "...", "translations": {"de":
{"overview": "..."}}}`. Language tags are cut to their language (`fr-FR` reads `fr`),
and a field over 8 KiB is ignored. An answer replaces everything you gave for
the item before; `handled: false`, or an answer with no text, says you do not
know the item and clears what you gave for it. An error or a timeout keeps what you gave.

The administrator chooses which of `title`, `overview` and `tagline` your text
replaces, and can ask you about the whole library at once
([Metadata plugins](../plugins.md#metadata-plugins)). Seasons and episodes are
not sent.

### Watch history import

A plugin with the `history.import` permission reads what the users of another
media server watched and hands it to Evey, which finds the media and the
profiles itself. In practice it reads that server through
[`FetchLan`](security-model.md#lan-destination-rules), so it declares
`network.lan` too. The plugin may hold several sources (granted servers, each
with its own address, key, label and server kind), and everything of the
import is per source: the mapping, the simulation, the apply and the report.
The administrator drives the import of each source: they map each of its
users to an Evey user and profile, simulate the import, review what it would
change, and apply it
([Import watch history](../plugins.md#import-watch-history-from-jellyfin-or-plex)).
The plugin only takes part in the simulation; the apply writes what the
simulation showed, without asking the plugin again.
The plugin receives two `OnEvent`. Both payloads carry `source_id`, the
source to read, to pass on to every `FetchLan` and `ImportWatchHistory` call,
and `server_kind`, what the administrator said the server is (`jellyfin`,
`plex`), empty when they left it to the plugin to find out:

| Event | `payload_json` | Answer (`handled: true`) |
|---|---|---|
| `history.users` | `{"source_id": "...", "server_kind": "..."}` | `history_users`: `users`, a list of `HistoryUser` (below), the users of the source server, within 60 seconds. On failure, `error` with a sentence the administrator reads. |
| `history.export` | `{"source_id": "...", "server_kind": "...", "source_user_id": "...", "source_user_name": "..."}` | Sent once per mapped source user, one after the other; the server waits up to 30 minutes for each answer. Read that user's history from the source, page by page, and call `ImportWatchHistory` for each batch; then answer `history_export` with `sent`, the number of records handed over, and `error` when the export stopped early. |

A `HistoryUser` carries what the administrator needs to map the user:

| Field | Content |
|---|---|
| `id`, `name` | The user's id and name on the source server. |
| `avatar_base64` | The user's picture, base64, small (ask the server for about 96 px). The server keeps it only when it is at most 32 KiB once decoded and its bytes are a PNG, JPEG, GIF or WebP image; anything else is dropped, and the user is listed without a picture. Empty when the user has none. |
| `audio_language`, `subtitle_language` | The user's language settings, as the source stores them (`fre`, `en`, `pt-BR`); empty when unset. The server folds them to the two-letter ISO 639-1 code Evey stores (`fre` and `fra` to `fr`, `pt-BR` to `pt`) and drops a value that names no language (`und`, Plex's `C.`). |
| `subtitle_mode` | The source's own word for its subtitle mode (`Always`, `OnlyForced`, or Plex's number), shown to the administrator as is, at most 32 characters. |
| `has_parental_limit`, `parental_max_age` | The user's age limit on the source: `parental_max_age` is the highest age rating the user may watch (`0` for all ages only), read only when `has_parental_limit` is set. The server keeps an age between 0 and 99. |
| `blocked_tags` | The tags blocked for the user on the source, at most 100, each trimmed and kept once. |
| `all_libraries`, `libraries` | The user sees every library (`all_libraries`), or only `libraries`, each a `SourceLibrary` with its `name` and the root `paths` of its folders as the source sees them. The server resolves each to the Evey library of the same name (ignoring case), else to the one whose folder ends in the same folder name; one it cannot resolve is shown as such. Sending neither says nothing: the server then offers no change of library access, never "no library". |

The server also reads `history.users` once at the start of each simulation,
for the languages, the picture, the parental limits and the libraries it shows
in the preview; a failure there only leaves them out.

`ImportWatchHistory` is accepted only between the start of a simulation and
its end, which is the time the server waits on the `history.export` answers,
and only with the `source_id` of that simulation. One simulation runs per
plugin at a time, whatever its source; the previews of two sources of one
plugin may wait side by side for the administrator.
It writes nothing: the records make the simulation's preview.
Outside that window, or for another source, it answers `FAILED_PRECONDITION`, and a batch of more than
500 records, more than 50 playlists or a playlist of more than 2000 items
`INVALID_ARGUMENT`. Its response counts the batch's records:

| Field | Records |
|---|---|
| `imported` | Matched to a media: in the preview, written if the administrator applies it. |
| `unmatched` | Whose media is not in the libraries; listed in the administrator's report. |
| `skipped_user` | Of a source user the administrator has not mapped; nothing is written. |
| `ignored` | With nothing worth keeping: not played, less than a minute in, and neither a favorite nor a rating. |

A page of the source that fails is not the end of the library: stop, and
answer with the `error`, rather than answer as if everything was sent.

#### WatchRecord

One record is what one source user did with one movie or one episode.

| Field | Content |
|---|---|
| `source_user_id` | The user's id on the source server, as `history.users` listed it. |
| `kind` | `movie` or `episode`. |
| `ids` | The item's **own** ids, keys `tmdb`, `imdb`, `tvdb`: the movie's, or the episode's. Never put a show's ids here for an episode. |
| `show_ids` | Episode only: the **show's** ids, same keys. |
| `title`, `original_title` | The movie's title, or the **show's** title for an episode, never the episode's. |
| `year` | The movie's year, or the show's first year; `0` when unknown. |
| `season`, `episode` | Episode only. Season `0` is the specials. |
| `episode_end` | Episode only: the last episode of a file that holds several (`episode` 1, `episode_end` 2); `0` otherwise. A range is cut to 10 episodes. |
| `played` | The source counts it as watched. |
| `position_ms`, `duration_ms` | The resume position and the duration, `int32` milliseconds (about 24 days at most); `0` when there is none or it is unknown. |
| `play_count` | How many times it was watched. |
| `last_played_at` | When it was last watched, RFC 3339 (`2023-11-14T22:13:20Z`). Leave it empty when the source does not know: never put the time of the export there. |
| `source_item_id` | The item's id on the source, for the report. |
| `files` | The item's files as the source sees them, one `SourceFile` per version: `path` (absolute, on the source), `library_relative_path` (relative to the root of its source library, `/` separated; empty when unknown) and `size_bytes` (a `double`, exact up to 2^53; `0` when unknown). |
| `favorite` | The user marked the item a favorite on the source. |
| `rating` | The user's own opinion, folded to Evey's: `1` likes, `-1` dislikes, `0` none. Map only an explicit opinion: a source that keeps a score fold it with a documented rule (the official plugins: a Jellyfin like or dislike only; Plex `8` and over likes, over `0` up to `2` dislikes, the rest none). The server keeps the sign. |

A record may carry only `favorite` or `rating`, unplayed: send the user's
favorites and opinions that way, even for an item never watched.

#### SourcePlaylist

`playlists` carries the user's playlists of movies and episodes, at most 50
per call. A `SourcePlaylist` has the `source_user_id`, its `id` on the
source, its `name`, and its `items` in order, at most 2000: each a
`WatchRecord` naming the media like any record (`kind`, ids, titles, numbers,
`files`), whose watch fields are not read. A playlist sent over several calls
with the same `id` is one, its items appended. The server matches the items
like records, keeps the order and counts the items it does not find; a source
user's playlists are bounded at 200.

Leave out an id the source does not really have (`0`, `none`, an empty
string), and write an IMDb id in its `tt...` form.

What the server does with a record:

- **Finding the media.** The file comes first: a `library_relative_path`
  equal to the path of an Evey file relative to its library root (exact
  first, then ignoring case when only one file matches), else the same file
  name with the same size. A file found this way decides the item, even
  when the record's ids point elsewhere; the preview counts such divergent
  ids for information, and an episode found by its file needs no season or
  number. Without a file match, a movie is looked up by its ids, then by its
  title (or original title) and year; a movie without a year is found by its
  ids only. An episode is looked up through its show (by `show_ids`, then by
  the show's title and year), then by its season and number, and last by
  its own `ids`. Every copy of the media found is written, in every library.
  The import never changes Evey's metadata or identification.
- **Keeping what counts.** A record not played and less than a minute in is
  ignored. A position at 90% or more of a known duration counts as played. A
  played record marks the item watched, with a play count of at least one,
  and keeps its position only when it is past the first minute (a rewatch in
  progress).
- **Never going back.** A record never unmarks a watched item, never lowers
  a play count, and never replaces a more recent date: running the same
  import twice changes nothing the second time. A record without
  `last_played_at` never overrides a date Evey already has.
- **Against Evey's own state.** Per profile and media, watched stays watched
  if either side says so; the resume position is the import's only when its
  date is strictly more recent than Evey's, else Evey's stays; the play count
  is the higher of the two, and one more than Evey's when the import is what
  marks the item watched; the last played date is the later one. A media
  whose result is Evey's state as it stands is not written.
- **Opt-in, per user.** Besides the history, the administrator chooses per
  source user what else the apply writes, each unchecked by default:
  favorites (added, never removed), likes (set only where the profile has no
  opinion; another opinion in Evey is kept), playlists (by name on the
  profile: created as a manual playlist with the found items in order, or
  completed with the found items it lacks; a smart playlist of that name is
  left alone; Evey's cap of 500 items holds), the picture (it replaces the
  profile's), the parental limits (the source's age and blocked tags replace
  the profile's, parental controls on; the PIN and the kids flag are never
  touched, so on a profile without a PIN that is not a kids profile the limit
  takes effect only once a PIN is set) and the library access (of the Evey
  user, every profile of it: restricted to the resolved libraries, or lifted
  for all; not offered when two source users mapped to one Evey user disagree).
- **Exactly what was shown.** The apply writes the preview's values, and
  refuses the whole import (`FAILED_PRECONDITION`) when the preview is older
  than an hour, when the mapping of a user it includes changed, when a
  watch state it covers changed in Evey since it was computed, or when a
  profile, a user or a playlist it writes to changed. A favorite or a like
  set in Evey meanwhile is simply kept. A category asked for a user excluded,
  unknown or with nothing to do is refused (`INVALID_ARGUMENT`).

### Data store

Every plugin owns a persistent key/value store, with no permission to
declare: cursors, caches, a last-sync timestamp, anything to remember across
restarts. Values are opaque strings; encode JSON yourself. The plugin id comes
from the authenticated socket, so a plugin reads and writes its own namespace
only, and the whole store is deleted with the plugin.

| Method | Purpose |
|---|---|
| `SetData(key, value)` | Create or replace a value. |
| `GetData(key)` | Returns `value` and `found`. |
| `DeleteData(key)` | Remove a key. |
| `ListDataKeys()` | The plugin's keys. |

**Never store a secret here.** The data store is kept in clear in the
database. Put an API key, a password or a token in a `config_schema` field
marked secret (`type: password`, or `secret: true`): the server encrypts
those at rest.

This store is global to the plugin. Data **per user** (a preference of the
person looking at the widget) lives on the interface side, through the
`prefs` permission below.

## Frontend API

An interface module runs in a frame with an opaque origin, under a policy of
`default-src 'none'`: no access to the host page, its cookies or its storage,
no form, no popup, and a `connect-src` limited to the hosts of
`external_fetch` over `https`. Everything else goes through `window.evey`,
injected before the module runs. The same module runs unchanged in the web
app and in the mobile and television apps.

### `evey.onInit(callback)`

Called once with the context the host sends; a callback registered after the
context arrived is called immediately.

```js
evey.onInit(function (data) {
  // data.config          - the plugin's config values (config_schema)
  // data.context         - the host context
  // data.locale          - the active locale, e.g. "en-US"
  // data.theme           - "dark" or "light"
  // data.surface         - "web", "mobile" or "tv"
  // data.suggestedHeight - home.section only: the height (px) the host recommends
  // data.viewportHeight  - tv only: the panel height in dp
});
```

### `evey.navigate(path)`

Moves the host application to `path`. Only `/home`, `/library`, `/media`,
`/player`, `/settings` and `/search` prefixes are followed; anything else
(the admin area, sign-in, an absolute URL) is dropped silently.

### `evey.openExternal(url)`

Opens a public catalog page in a new browser tab: an `https` address on
`themoviedb.org` or `imdb.com`, nothing else (any other address is dropped
silently). The tab opens only from a click in the plugin's frame, so a plugin
cannot open pages on its own. Web only: the phone and TV apps ignore it. An
older Evey has no such call; test `typeof evey.openExternal === "function"`
before showing a link.

### `evey.toast(level, message)`

Shows a toast in the host interface. `level` is `"success"`, `"error"` or
`"info"`; `message` is plain text, cut at 200 characters; at most 3 toasts
per second are shown.

### `evey.resize(height)`

Asks for the slot to be `height` pixels tall, clamped between 50 and 800.
`0` collapses the slot: a widget with nothing to show takes no room. A
`home.section` widget opens at `data.suggestedHeight` without doing anything:
the host knows the surface it put you on and recommends the height a home
widget has there, so every widget lands the same size. Resize only when you
know better.

### `evey.prefs.*` (permission `prefs`)

The current user's preferences in the plugin's own namespace, bound to
(this plugin, this user) by the token the host holds for the frame. Each
call returns a promise; a missing permission rejects it. Preferences are
stored in clear, like the data store: never put a secret in them.

```js
await evey.prefs.set("units", "celsius");
const { value, found } = await evey.prefs.get("units");
const all = await evey.prefs.list();        // [{ key, value }]
await evey.prefs.delete("units");
```

### `evey.media.*` (permission `public`)

A safe projection of media items: id, title, type, year, overview, poster
URL, and the public catalog ids of a film or a series (`tmdbId`, `0` when
unknown, and `imdbId`, empty when unknown) so a plugin can link to its TMDB or
IMDb page. Never a stream, and no file path or size unless the plugin also
holds `media.files` (below).

```js
const item  = await evey.media.get(id);
const page  = await evey.media.list({ libraryId });  // { items, total }
const data  = await evey.media.poster(id);  // the poster as a data: URL
```

`list` returns one page of at most 500 items, every type mixed (series,
seasons, episodes...) unless `type` narrows it. A plugin that needs the whole
library asks for a type and walks the pages until it has `total` items:

```js
const page = await evey.media.list({ type: "MEDIA_ITEM_TYPE_MOVIE", page: 2, pageSize: 500 });
```

With the `media.files` permission, and only when the person looking is an
administrator, each item also carries `filePath`, `fileSize` (a string, as
every 64-bit number in the API) and `quality`: `width`, `height`,
`videoCodec`, `hdrType` (empty for SDR), `bitDepth`, `bitrate` (bits per
second), `durationMs`, `container`, `audioCodec` and `audioChannels`, from
the first video track and the default audio track. For anyone else the token
is minted without that permission and these fields stay empty, so a module
shown to everyone must not rely on them; the `admin.nav` slot is where they
belong.

`poster` returns a `data:` URL because the frame's policy forbids loading an
image from the server directly; use it as an `<img>` source or a texture.

### `evey.media.gaps()` (permission `media.gaps`)

What the libraries miss, worked out by Evey: the aired episodes of the
series they hold that are not there, and the released films of the sagas
they started. Evey learns what a series or a saga contains from TMDB on its
own, at its own pace (a stored answer is renewed after a week); a plugin never
calls TMDB, it reads the result.

```js
const { series, sagas } = await evey.media.gaps();
// series: [{ seriesId, title, year, tmdbId, imdbId, fromCatalog, seasons: [{ season,
//   whole, episodes: [{ episode, title, airDate }] }] }]
// sagas: [{ collectionId, name, tmdbId, owned,
//   missing: [{ title, releaseDate, posterUrl, tmdbId }] }]
```

Only what is out counts: an episode or a film without a date, or dated after
today, is not missing yet, and specials (season 0) are left out. A series TMDB
does not know is listed from the holes in its own numbering (`fromCatalog`
false): episodes missing below the highest held, seasons missing below the
highest held (`whole`, with no episode list). On an administrator's session
only, like `media.files`.

`tmdbId` (a series, a saga, each missing film) and `imdbId` (a series) are the
public catalog ids, `0` or empty when unknown, so a finding can link to its
TMDB or IMDb page.

### `evey.media.trash(ids)` (permission `media.trash`, slot `admin.nav` only)

Asks Evey to move media files to the trash of their library. The plugin only
asks: Evey shows its own confirmation, built from its own record of each item
(title, year, path, size, quality), never from what the plugin sent, and
nothing moves until the administrator says yes there.

```js
const res = await evey.media.trash([id1, id2]);
// { trashed: [{ id, trashedPath, pending }], failed: [{ id, message }] }
```

On yes, each file goes, with its subtitles and `.nfo`, to `.evey-trash` at
the root of its library under the same relative path, and the item leaves
Evey. Nothing is deleted from the disk: the administrator empties that folder,
and a file moved back where it was comes back with the next scan. A movie or
an episode only: a series is a folder. The promise is rejected with
`cancelled` when the administrator says no, and with `method not permitted`
anywhere but an `admin.nav` page of a plugin granted `media.trash` in the
browser (the phone and TV apps do not offer it yet). A refusal per file (a
read-only mount, a file already gone) comes back in `failed`. `pending` is
true when the file is being copied to a trash folder on another disk in the
background: the item stays in `evey.media.list` until the copy is whole, and
the administrators get a notification either way.

`evey.media.restore(paths)` undoes it, under the same rule: given the
`trashedPath` values, Evey moves each file and its subtitles back where it
was and scans the library, so the title comes back, as a new entry matched
again from its name (the play state of the old entry is not restored). It
resolves to `{ restored: [{ trashedPath, restoredPath }], failed: [...] }`;
Evey refuses any path outside a library trash, and a place taken again.
No confirmation: it destroys nothing.

### `evey.assets.read(path)`

Reads one of the plugin's own `web_root` files, by relative path, as a
`data:` URL: a file the backend wrote at run time becomes usable in the frame
without a cross-origin concern. Only the plugin's own assets are reachable.

### `evey.config.save(values)` (slot `admin.plugin.config` only)

Writes the plugin's server config, the values an administrator sets against
`config_schema`. The given keys are merged into the stored config, the other
keys stay as they are, and the server validates the result against the
schema exactly as it does the generated form. Values are strings, as in the
form. The promise resolves to `{ values }`, the config as stored (secret
fields masked), and is rejected with the server's message when a value is
refused. Anywhere but `admin.plugin.config` the call is rejected.

```js
await evey.config.save({ city: "Brest", lat: "48.39", lon: "-4.49" });
```

The current values arrive in `onInit` as `config`, as in every slot.

### On a television

The television app runs the module in a WebView, and a few things that are
true in a browser stop being true there:

- **Do not size from your own viewport.** Inside the WebView,
  `window.innerHeight` is the slot the host just granted you. Size from
  `data.viewportHeight` or `data.suggestedHeight`.
- **No focus, no pointer.** The widget never receives the D-pad focus and
  there is no hover; anything interactive belongs to the web and mobile
  surfaces.
- **Keep text away from the edges.** Televisions overscan: leave about 5% of
  the width and height free on every side.
- **Test WebGL on a real box.** A shader runs on the box's GPU and driver,
  not on your desktop's; keep noise coordinates bounded. [eveyproject/evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather)
  is the reference widget for all of the above.

## Slots

| Slot | Where it appears |
|---|---|
| `home.section` | A content section on the home page |
| `home.hero` | The hero banner area of the home page |
| `library.sidebar` | A sidebar panel in library views |
| `media.detail.sidebar` | A sidebar panel on a media detail page |
| `player.overlay` | An overlay layer on the video player |
| `settings.user.appearance` | The appearance section of the user settings |
| `sidebar.bottom` | The bottom of the main navigation sidebar |
| `admin.nav` | One entry in the admin menu, opening the plugin's own page |
| `admin.plugin.config` | The plugin's own config panel, in its card on the admin plugins screen |

`admin.nav` and `admin.plugin.config` are the only admin-area slots. Neither
injects anything into existing admin screens: `admin.nav` adds a menu entry
that opens the plugin's page in the same sandboxed frame, on an admin-gated
route; `admin.plugin.config` takes the place of the form generated from
`config_schema`, inside the plugin's own card, for a value a plain field
cannot pick well (a city among homonyms, say). Asking for either shows in the
consent diff. Every other `admin.*`, `login.*`, `setup.*` and
`profile.security.*` slot is refused at install.

## Capabilities

A capability declares the role the plugin says it fulfils:
`metadata.provider`, `media.read`, `media.write`, `webhook.receiver` or
`notification.sender`. The installer checks the name, the administrator sees
the list in the preview and any addition at update, and the Security
Dashboard records it. The server routes on one of them: a
`metadata.provider` receives the [metadata requests](#metadata-requests) and
may call `UpdateMetadata`. The others route nothing today; a
`webhook.receiver` receives no inbound request. What a plugin can actually
do is decided by its **permissions**.

## Permissions of the interface

`public` and `prefs` are declared under `permissions` like the others. They
grant nothing to the backend process; they unlock `evey.media.*` and
`evey.prefs.*` in the frame. The frame never holds a token: the host mints a
five-minute token scoped to (plugin, user) and proxies the calls, and the
server refuses by default every method the token's scopes do not name
([ADR-0012](../adr/0012-plugin-token-deny-by-default.md)).

!!! note "What a plugin can never ask for"
    `admin.*`, `auth.*`, `system.*`, `user.write` and `library.write` are
    hard-locked: a manifest that names them is refused, a token can never
    carry them, and admin methods refuse a plugin token whatever its scopes.

## Examples

`examples/plugins/` holds working plugins in the current manifest format:
starters in Node.js and Python (`nodejs-example`, `python-example`), a
metadata provider (`metadata-example`), a webhook receiver
(`webhook-receiver`), the data store with the `public` and `prefs` permissions
and the `admin.nav` slot (`data-demo`) and a tour of every `config_schema`
field type, with an `admin.nav` page (`config-demo`). `make plugin-zips`
packages them all. The project's own plugins and themes - the weather widget,
CShell, Dark Blue and the others - each live in their own repository under
[eveyproject](https://github.com/eveyproject).

<!-- sources
manifest fields, validation: internal/domain/plugin/model.go - PluginManifest, Validate, validateWebRoot, validateSrcUnderWebRoot, IsSecretConfigField ; display_name.go - DisplayName ; internal/adapters/driven/pluginrunner/manifest.go - Parse, validateManifest, validateExternalFetch ; capabilities.go - KnownCapabilities, KnownPermissions
runtimes: internal/adapters/driven/pluginrunner/runtime_availability.go - CheckEntrypoint ; launchers: runner_start.go - resolveCommand ; launcher_resolve.go - lookupLauncher
config field types: frontend/apps/web/src/features/admin/PluginCard.tsx ; examples/plugins/config-demo/plugin.yaml
secrets masked: internal/adapters/driving/grpcapi/admin_plugin.go (SecretMask)
env vars, Initialize call: internal/adapters/driven/pluginrunner/runner_start.go ; ipc_client.go - Initialize, Shutdown, HealthCheck, OnEvent, Ask ; runner_control.go - SendEvent (no caller), Ask
api version: internal/adapters/driving/pluginhost/compat/compat.go - Notification, Answer, EmitPayload, MediaItem, MediaStream ; json.go - DecodeObject, MaxBytes ; proto/plugin/v1/plugin_api.proto - EventNotification, EventResponse, MetadataResult, HistoryUsersResult, HistoryExportResult ; internal/domain/plugin/api_usage.go ; internal/adapters/driving/grpcapi/admin_plugin.go (deprecated_api) ; frontend/apps/web/src/features/admin/PluginCard.tsx (Deprecated API badge)
import matching: internal/app/historyimport
import extras, playlists, parental, libraries: internal/app/historyimport/extras.go - previewExtras, resolveSourceLibraries, gatherExtras, lockExtras, writeExtras, maxPlaylistItems ; ingest.go - IngestBatch, ingestPlaylists, foldRating, maxPlaylistsPerUser ; internal/adapters/driving/pluginhost/import.go - MaxPlaylistsPerCall, MaxPlaylistItems ; compat/compat.go - maxHistoryUserTags ; internal/adapters/driven/postgres/history_import_extras.go
metadata requests: internal/app/plugin/metadata_source.go - MetadataRequestEvent, metadataAskTimeout, metadataRequestPayload, parseMetadataAnswer, maxAnswerField, normalizeLocale ; internal/app/metadata/enricher.go - enrichPluginTexts, takesPluginTexts ; internal/app/plugin/metadata_source_test.go
peer auth, rate limit: internal/adapters/driving/pluginhost/host_server.go - makePluginAuthInterceptor, pluginRPCRatePerMin ; peer_creds.go
host RPCs and permissions: internal/adapters/driving/grpcapi/plugin_interceptor.go ; fetch_lan.go - FetchLan ; import.go - ImportWatchHistory ; pluginhost/host_server.go - Log, GetConfig, SetConfig (maxConfigKeys, maxConfigKeyLen, maxConfigValueLen), EmitEvent (pluginEmittedEvent.EventName), GetMediaItem, GetMediaStreams, ListMediaItems, mediaItemToProto, UpdateMetadata (maxPluginTextField, normalizePluginLocale, library.CheckPluginTextQuota: MaxPluginTextLocalesPerItem, MaxPluginTextRows, MaxPluginTextBytes), GetUserPreferences (Unimplemented), UnimplementedHostServiceServer ; fetch.go - Fetch, maxFetchBytes, fetchTimeout
proto: proto/plugin/v1/plugin_api.proto - PluginService, HostService, InitRequest, FetchRequest, FetchResponse, MediaItem
frame policy: internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy ; frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc, ALLOWED_NAV_PREFIXES, SLOT_MAX_HEIGHT, clampSlotHeight, TOAST_MAX, TOAST_WINDOW_MS, TOAST_MAX_LENGTH ; frontend/packages/client/src/web/PluginIframe.tsx - MIN_SLOT_HEIGHT, suggestedSlotHeight ; frontend/packages/client/src/native/PluginWebView.tsx (surface)
bridge: frontend/packages/client/src/plugins/bridgeScript.ts - EveyBridge ; pluginRpc.ts - pluginRequestFor
slots: internal/domain/plugin/slots.go - AllowedSlots
token, deny by default: internal/app/plugin/token_service.go - PluginTokenTTL ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes, forbiddenPrefix ; docs/adr/0003-plugin-scoped-tokens.md ; docs/adr/0012-plugin-token-deny-by-default.md
examples: examples/plugins/* ; Makefile - plugin-zips
-->
