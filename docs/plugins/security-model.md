# Permissions and slots

For plugin authors: what a manifest may declare, what the installer checks,
and the rules that apply to a plugin at run time. The catalog below is the
list to pick from; how the server contains a plugin, and what that
containment cannot stop, is described in
[Plugin sandbox and threat model](../SECURITY.md).

## What is checked at install

A plugin is refused at install when:

- its source is neither an uploaded ZIP nor an `https://` link: a path on the
  server and a plain `http://` link are refused (see
  [Where the package comes from](../SECURITY.md#where-the-package-comes-from));
- `kind` is missing, or is neither `plugin` nor `theme`;
- a `kind: plugin` lacks `language` or `entrypoint`, or a `kind: theme`
  declares them, or declares `permissions` or `capabilities`;
- a permission or a capability is unknown;
- a frontend module targets a slot outside the [slot list](#slot-whitelist);
- an `external_fetch` entry breaks the [fetch rules](#external-fetch-rules),
  or `network` is declared without any entry;
- the ZIP breaks the [extraction limits](../SECURITY.md#zip-extraction);
- the static analysis finds a critical pattern, or a warning the installer
  treats as one (unsafe deserialization, obfuscation). Compiled binaries,
  embedded archives and native code are refused unless the manifest declares
  `native-binary`.

Comments are stripped before the analysis, so a commented-out line is not
reported. The categories are listed in [Plugin sandbox and threat model](../SECURITY.md#static-analysis).

Before installing, the administrator sees the declared permissions and
capabilities, and what the analysis found; slots, hosts and the signature are
shown at update and on the Security Dashboard. Nothing a plugin declares is granted
silently.

## What the plugin runs under

Whatever the manifest declares:

- the plugin sees its own directory, not the server's data;
- it has no direct network access: a plugin with the `network` permission
  reaches the hosts of its `external_fetch` list through the host's `Fetch`
  call, and nothing else; with `network.lan`, it also reaches the servers
  of the administrator's network the administrator granted to it, through
  `FetchLan`;
- without `subprocess`, it cannot start child processes (threads work);
- it runs under resource limits the administrator can adjust: 256 MiB of
  memory, 64 processes and threads, 100 MiB of disk for its directory, and a
  lower CPU priority by default.

Signing is optional during development. How to sign a plugin, and the
signature policy a server can enforce: [Writing a plugin](dev-setup.md#7-sign-your-plugin).

## Permissions catalog

A permission is declared under `permissions`; any other value refuses the
install. Receiving webhooks (`webhook.receiver`) and providing metadata
(`metadata.provider`) are capabilities, declared under `capabilities`: see
[Plugin API reference](api-reference.md#capabilities).

| Permission | What it grants |
|---|---|
| `network` | The backend may call `Fetch`. Must be combined with a non-empty `external_fetch` list; refused at install without it. The process itself still has no socket. |
| `network.lan` | The backend may call `FetchLan`, toward the servers of the administrator's network that the administrator grants after the install, each one a source with its own address and key. The manifest names no host, and must list the calls the plugin makes there in `lan_routes`. Without a grant every call is refused. See [LAN destination rules](#lan-destination-rules). |
| `history.import` | The backend may call `ImportWatchHistory` and receives the `history.users` and `history.export` events, only while the administrator prepares or runs an import for this plugin. See [Watch history import](api-reference.md#watch-history-import). |
| `subprocess` | The backend may spawn child processes. Without it, the launcher's kernel filter refuses `fork`, `vfork` and `clone` without `CLONE_THREAD`, and the seccomp shim refuses `execve` for interpreted plugins. Threads keep working either way. The administrator sees a dedicated warning. |
| `native-binary` | The package may ship `.so`, `.dll`, `.exe`, `.wasm`, `.jar`, embedded archives or native code the analysis cannot read. The administrator sees and must accept opaque code. Required for a `go` plugin. |
| `filesystem` | Declared intent to touch the filesystem beyond the plugin's directory. Recorded and shown to the administrator; the sandbox grants no file access outside the plugin's directory whatever is declared. |
| `media.read` | `GetMediaItem` and `ListMediaItems` on the host: the full media record. |
| `media.write` | `UpdateMetadata` on the host, for a plugin that also declares the `metadata.provider` capability. |
| `api.library` | The same media read calls as `media.read`. |
| `api.user` | Puts the viewer's user and profile ids in the request of a [native interface](native-ui.md#answer-the-request). Also reserved for `GetUserPreferences`, not served today. |
| `api.metadata` | The same `UpdateMetadata` call as `media.write`, under the same capability condition. |
| `notification.sender` | Reserved for `SendNotification`, not served today. |
| `public` | The interface may read a safe projection of media items (id, title, type, year, overview, poster), never paths or streams. See [`evey.media.*`](api-reference.md#eveymedia-permission-public). |
| `media.files` | Adds each media item's file path and size to what `public` returns. The token carries it only when the viewer is an administrator; for anyone else it is dropped when the token is minted. A path names the server's folders, so the administrator sees it in the install consent. |
| `media.gaps` | The interface may read what the libraries miss (aired episodes of held series, released films of started sagas), worked out by Evey from what it stored of TMDB. Never a call to TMDB by the plugin. The token carries it only when the viewer is an administrator. On its `admin.nav` page the interface may also ask the host page for the poster of a missing film: see the note on posters below. |
| `media.trash` | On its `admin.nav` page, the interface may ask Evey to move media files to the library trash. Never a token scope: the host page shows Evey's own confirmation, from Evey's records, and only the administrator's yes there calls the admin endpoint, on the administrator's session. Files are moved to `.evey-trash`, and one call asks for 200 at most. On the same page it may list what the trash folders hold (paths, sizes, library names: an administrator's session only), put files back, and ask Evey to delete trashed files from the disk for good. Deleting is again only a request: Evey reads the trash itself, shows its own confirmation from that list (number of files, space freed, the files, the first 500 when there are more, with a count that always covers all of them, and that it cannot be undone) and deletes only what the administrator confirmed there, and only inside a library trash. The plugin never deletes a file, never chooses what the confirmation says, and cannot answer it. |
| `media.request` | On its `admin.nav` page, the interface may ask Evey to request films the libraries miss. It only asks, and only there: never a token scope, and refused in every other slot. The plugin names films by their TMDB id and nothing else; the host page shows Evey's own confirmation, built from Evey's resolution of each id (title, year, poster, the films it will leave out and why), and only the administrator's yes there creates the requests, on the administrator's session, already approved in the administrator's name. The automations on approved requests then send them to the administrator's tools: the plugin never reaches those tools, never chooses what the confirmation says, and cannot answer it. Films only, 50 a call. See [`evey.media.request`](api-reference.md#eveymediarequestitems-permission-mediarequest-slot-adminnav-only). |
| `media.merge` | On its `admin.nav` page, the interface may ask Evey to merge two entries of one series: the episode files of one move into the folder of the other, and the emptied entry leaves the library. It only asks, and only there: never a token scope, and refused in every other slot. The plugin names the two entries by their id and nothing else; the host page shows Evey's own confirmation, built from Evey's own preview (both entries with their title, year and folder, every file that will move and where, the episodes that stay and why), and only the administrator's yes there moves the files, on the administrator's session. Files move inside one library and none is deleted. The plugin never moves a file, never chooses what the confirmation says, and cannot answer it. See [`evey.media.mergeSeries`](api-reference.md#eveymediamergeseriespair-permission-mediamerge-slot-adminnav-only). |
| `prefs` | The interface may read and write the current user's preferences in the plugin's own namespace. See [`evey.prefs.*`](api-reference.md#eveyprefs-permission-prefs). |
| `hardware.gpu` | The process gets the host's DRM render node (the real `renderD1xx`, never a card node). A kernel-driver attack surface and a GPU-memory boundary shared with the transcoder: a hung GPU can stall transcoding. Without it, GPU nodes are excluded from the Landlock allowlist entirely; with it, the launcher adds an `IOCTL_DEV` rule scoped to that one file (Landlock ABI 5 or later; on older kernels, read and write access alone permits command submission). The Security Dashboard shows a critical warning once the plugin is installed. Grant it only to plugins you would run outside a sandbox. |

**Confirmations a plugin asks for.** `media.trash`, `media.request` and
`media.merge` end in a dialog Evey draws itself. The dialog names the plugin that asks, by the
name Evey lists it under, never by a string the plugin sent, and only one is
open at a time. Two guards keep a plugin from steering the answer. The
confirm button stays disabled for about a second after the dialog opens, so
a click the plugin timed for something else cannot land on it. After a no,
the same plugin cannot open another confirmation for two seconds (the call is
rejected), so it cannot ask again and again until the administrator gives in.
Leaving the page, or turning it to another plugin, closes a pending dialog as
a no; an action already confirmed runs to its end and the plugin gets its
real result.

**Posters the host fetches for a plugin.** A frame cannot load an image from
another host, so two bridge calls have the host page fetch one and hand it
over as a `data:` URL. `evey.media.trashedPoster` (permission `media.trash`)
reads the poster Evey kept of a trashed file, from Evey's own server, on the
administrator's session. `evey.media.catalogPoster` (permission `media.gaps`)
is the only call that makes the administrator's browser reach another host,
so it accepts one shape of URL and nothing else:
`https://image.tmdb.org/t/p/<size>/<file>`, a single file name with an image
extension. Evey never fetches the string the plugin sent: it builds the URL
again from the file name, at a size it chose, sends no cookie and no
referrer, follows no redirect, and takes only an image of bounded size. The
file name is all a plugin chooses. It can make the host fetch a poster file
of that one image host; it cannot make it call Evey's own API on the
administrator's session, reach a machine of the local network, or reach any
other site. What it gets back is the image, or that there is none.

## External fetch rules

Declared in `external_fetch: [...]` and checked at install
(`validateExternalFetch`). All-or-nothing: one invalid entry refuses the
whole install.

An entry is a **hostname**. A scheme prefix and a trailing path are dropped at
parse; only the hostname is kept. Hosts match exactly and a `*.example.com`
wildcard is refused at install. An entry without a port allows ports 80 and
443 only; `host:port` allows that port only.

| Entry | Valid | Reason |
|---|---|---|
| `api.tmdb.org` | Yes | Exact hostname, the normal form |
| `https://api.tmdb.org` | Yes | Scheme and path dropped at parse, hostname kept |
| `api.example.com:8443` | Yes | That host on port 8443 only |
| `*.tmdb.org` | No | Wildcards are refused at install; list each host |
| `*` | No | A bare wildcard is refused |
| `192.168.1.1`, `::1` | No | IP literals are refused, both families |

At run time the host broker adds its own limits, which the manifest cannot
widen: `http` and `https` only, `GET` and `HEAD` only, the target host matched
case-insensitively against your list, the target port matched against the
entry (80 or 443 without a declared port), private or reserved addresses refused after DNS resolution, a body
capped at 8 MiB and a request at 20 seconds. Redirects are re-checked against
the list, the port rule and the address rule.

The same host list is the `connect-src` of the plugin's frame, prefixed with
`https://`: a widget may call those hosts directly, over `https` only.

## LAN destination rules

`network.lan` lets a plugin reach servers of the administrator's network,
such as a Jellyfin or a Plex on `192.168.1.10`. Each granted server is a
*source* of the plugin, with its own id, label, address, key and server kind;
a plugin holds 16 at most. The manifest names
no host: the administrator types each server's address on the plugin's page
after the install, sees what it resolves to and, over HTTPS, the fingerprint
of its certificate's public key, and confirms both
([Give a plugin access to a server of your network](../plugins.md#give-a-plugin-access-to-a-server-of-your-network)).
Only that confirmation writes the grant; the plugin can neither read nor
change it. The plugin names the source of each request by its `source_id`,
which the host gives it in the `history.users` and `history.export` events;
an empty one is accepted only when the plugin holds exactly one source.

What the plugin may call there is fixed by its manifest. The key the
server adds usually opens the whole tool (in Radarr it also deletes a film
with its files), so the manifest lists each call the plugin makes in
`lan_routes`, a method (`GET`, `HEAD` or `POST`) and a path prefix:
`POST /api/v3/movie`, `GET /api/v3/rootfolder`. The administrator reads the
list on the plugin's page when granting a source, and an update that adds a
route waits for an administrator. The server refuses every other call before
it leaves, a plugin that only reads (an import from Jellyfin or Plex)
included:

- the method must be the one a route names (a `GET` route also covers
  `HEAD`), and the path must be the route's prefix or lie below it, segment
  by segment: `POST /api/v3/movie` covers `/api/v3/movie/import`, never
  `/api/v3/movies`;
- a path with a `.` or `..` segment (also followed by a `;` parameter:
  `..;`, which Java servers read as `..`), an empty segment, a
  percent-encoded `/`, `\` or `.`, or the overlong UTF-8 bytes `%c0` and
  `%c1`, is refused whatever the routes: a server could read it as another
  path;
- the method-override headers (`X-HTTP-Method-Override`, `X-HTTP-Method`,
  `X-Method-Override`) are dropped, and a `_method` query parameter is
  refused, so a declared `POST` cannot become a `DELETE` on a server that
  honours them.

What the plugin gives, and what it never sees:

- The plugin gives a **path**, starting with `/`, with its query
  (`/Items?userId=...&limit=500`). A full URL, a path starting with `//`, a
  backslash or a control character is refused. The server builds the URL
  from the granted scheme, host, port and base path: exactly those, no
  wildcard.
- The **base path** is the path the tool answers under on its host, typed
  by the administrator after the port (`http://192.168.1.20:8264/radarr`)
  and checked when the source is saved, with the same refusals as a
  plugin's path (`.` and `..` segments, `..;`, an empty segment, `/`, `\`
  and `.` encoded in `%`, `%c0`, `%c1`), no query, fragment, credentials or
  `@`. The server puts it before the plugin's path and matches `lan_routes`
  on the plugin's path alone, as if the routes began after it: with the base
  path `/radarr`, `POST /api/v3/movie` reaches `/radarr/api/v3/movie` and
  still never covers `/radarr/api/v3/moviefile`. The plugin never reads it:
  no API hands it over, a redirect under it comes back without it
  (`/radarr/login` reads `/login`), and a path that would leave it (`/..`,
  `/%2e%2e`) is refused. What the tool writes in its own response bodies is
  returned as it is. Changing the base path, like the address, asks for the
  key again.
- The plugin never sees the host, the address or the key. The administrator
  types the key and chooses how the server adds it: a header or a query
  parameter, under the name they chose, as the bare key or inside a value
  they write around it (`MediaBrowser Token="{key}"`: `{key}` exactly once,
  printable characters only, no line break, 256 at most). A header or query
  parameter of the same name sent by the plugin is dropped first. Error
  messages returned to the plugin carry no URL, and the key and the whole
  value sent are cut out of the response headers (a `Location` echoing the
  query) and, when 8 characters or longer, out of the body.
- The key is stored encrypted in the database (see
  [Secrets encrypted at rest](../backups.md#secrets-encrypted-at-rest)) and
  decrypted only for the request it is added to. It is bound to its plugin
  and its source: a sealed key copied onto another source does not open. The master key file lives in
  the data folder's `keys` directory, which no plugin sandbox can read.
- `X-Forwarded-*`, `Forwarded`, `X-Real-IP`, `Via` and the header the server
  reads the client's address from are dropped from the plugin's headers, on
  `FetchLan` and on `Fetch` alike.

What the server enforces at each request:

- `GET`, `HEAD` and `POST`, on a declared route only; a `POST` body is
  capped at 1 MiB; the response body is capped at 8 MiB (`truncated` says so),
  the request at 20 seconds, the headers at 8 KiB, and a plugin has at most
  4 requests in flight, `Fetch` and `FetchLan` together.
- A 3xx is returned to the plugin as it is, never followed.
- The server connects to the address the administrator confirmed and to
  nothing else. A name is resolved again before connecting: when it no longer
  points to the confirmed address, the request is refused until the
  administrator confirms the new one. The name of a container of the
  server's own Docker networks (such as `jellyfin`) is the exception: Docker
  answers the reverse lookup of that container's address with its name
  followed by the network's name, the one it also gives the server's own
  address, so the server
  recognizes it again at each request and connects to that address alone,
  inside those networks, the port stays fixed. Any other single-label name, a
  network alias or a name the upstream resolver answers, is confirmed and
  pinned like every name. One case stays open: a resolver upstream of Docker
  that answers the reverse lookup of a free address of those networks with
  the typed name and that same network name is taken for a container.
  Loopback, link-local,
  unspecified and multicast addresses, the server's own addresses, the
  network and broadcast addresses of the server's own networks, and the
  cloud metadata services (`100.100.100.200`, `fd00:ec2::254`, the names
  `metadata.google.internal`, `metadata` and `instance-data`) are refused in
  every case: at the check, at the grant and at each connection, an address
  confirmed earlier included. Automations refuse the same list.
- Over HTTPS, the server's certificate must carry the public key whose
  SHA-256 fingerprint the administrator confirmed. Its chain and its name are
  not checked: a server of a home network has a self-signed certificate, or
  one for another name (Plex: `*.plex.direct`), so the pinned key is the
  check. It cannot be turned off.
- Plain HTTP is accepted: the administrator is warned that the key and the
  data travel unencrypted.

Revoking a source deletes it with its key, the import mapping of its users
and its last import report. Every source of the plugin is deleted when an
update adds or removes a permission of the plugin, and the administrator
grants them again. On a demo instance `FetchLan`
is always refused.

| Case | Code |
|---|---|
| No destination granted, the grant was revoked, or `source_id` names none of the plugin's sources | `FAILED_PRECONDITION` |
| `source_id` empty while the plugin holds several sources ("several sources: say which one") | `FAILED_PRECONDITION` |
| The name no longer resolves to the address the administrator confirmed | `FAILED_PRECONDITION` |
| The server's certificate no longer carries the pinned key | `FAILED_PRECONDITION` |
| The plugin is disabled, the instance is a demo, the address is one that is always refused, or no route of `lan_routes` covers the call | `PERMISSION_DENIED` |
| A path that is not a path, a method other than `GET`, `HEAD` or `POST`, a body on a `GET` or `HEAD`, a body over 1 MiB, headers over 8 KiB | `INVALID_ARGUMENT` |
| 4 requests already in flight for the plugin | `RESOURCE_EXHAUSTED` |
| The request took longer than 20 seconds | `DEADLINE_EXCEEDED` |
| The server is unreachable | `UNAVAILABLE` |

## Slot whitelist

Plugins may inject UI only in explicitly allowed slots. Critical paths are
intentionally absent.

| Slot | Auth required | Notes |
|---|---|---|
| `home.section` | Yes | Main page content area |
| `home.hero` | Yes | Hero banner area |
| `library.sidebar` | Yes | Library view sidebar |
| `media.detail.sidebar` | Yes | Media detail sidebar |
| `player.overlay` | Yes | Player overlay UI |
| `settings.user.appearance` | Yes | Appearance section in user settings |
| `sidebar.bottom` | Yes | Bottom area of the navigation tray |
| `admin.nav` | Yes | One nav entry in the admin panel opening the plugin's own sandboxed page; it does not inject into existing admin screens |
| `admin.plugin.config` | Yes | The plugin's own config panel, in place of the generated form inside its own card on the admin plugins screen |

**Never allowed:** `admin.*` (except `admin.nav` and `admin.plugin.config`), `login.*`, `setup.*`,
`profile.security.*`. These paths are authentication- or privilege-critical,
and injection there is a privilege-escalation or phishing vector.

`admin.nav` content is sandboxed like any other slot: it renders in an
`<iframe sandbox="allow-scripts">` without `allow-same-origin`, in a page
whose policy is `default-src 'none'`, so it is third-party content displayed
in the admin area, not an admin capability granted to the plugin. The same
holds for `admin.plugin.config`, with one more bridge call there:
`evey.config.save` writes this plugin's own config and nothing else, on the
administrator's session, validated against the schema like the generated
form. The host answers it in that slot only.

The bridge limits what a frame can ask of the page: `evey.toast` at most 3
messages per second, 200 characters, no HTML; `evey.navigate` only `/home`,
`/library`, `/media`, `/player`, `/settings` and `/search`;
`evey.openExternal` only https pages of `themoviedb.org` and `imdb.com`, in a
new tab, on a click in the frame (web only); `evey.resize` clamped to
50-800 px. The frame holds no token: the host mints a five-minute
token scoped to (plugin, user) for the `public` and `prefs` calls, and the
server refuses by default every method that token does not name.

## Update workflow

1. The administrator uploads a new ZIP. `PreviewPluginUpdate` runs the static
   analysis and the signature check and returns the difference in
   permissions, capabilities, slots, `external_fetch` and `lan_routes`
   against the installed version.
2. If the difference is not empty, the administrator must acknowledge it
   before the update is applied (`requires_ack = true`; through the upload
   route, `accept_permission_changes=true`).
3. The hash of the package is captured at preview and verified at apply: the
   ZIP that was analysed is the ZIP that gets installed.
4. When the difference adds or removes a permission, the plugin's
   [LAN destinations](#lan-destination-rules), if any, are revoked at apply:
   the administrator grants them again.
5. The signing key is checked for continuity: an update signed by another
   key than the installed version, or no longer signed, is refused until the
   administrator accepts the new publisher. Under
   `EVEY_PLUGINS_COSIGN_POLICY=enforce`, an untrusted or invalid signature at
   the apply step blocks the update even if the preview passed.

## Automatic updates

A plugin can follow the repository it was installed from
(`https://github.com/<owner>/<repo>`). Every hour the server reads the latest
release through the GitHub API, downloads its zip once, judges those bytes and
installs those same bytes, through the full install pipeline above.

- **Refused** when the static analysis refuses the code: a critical finding,
  or a warning the install itself blocks (`deserialization`, `obfuscation`,
  `native_code` without `native-binary`). The admins are notified; nothing is
  installed.
- **Held for an admin** when the release asks for any permission, capability,
  slot or `external_fetch` host the installed version does not have, carries
  a kind of analysis warning the installed version did not, changes the
  `kind` (theme and plugin) or the `language`, is a pre-release, is signed by
  another key or no longer signed, or when the installed version is not
  signed at all, or when the admin turned automatic updates off. The admins
  are notified once per release.
- **Applied** otherwise. The version must be higher, the zip must match the
  sha256 the release publishes, the release must be the same plugin (same
  `name`), and the zip must be served from the repository's own release files.

Signing is what makes this safe: the analysis catches known patterns, not
every piece of malicious code, so a release that installs on its own must be
signed by the key pinned when the plugin was installed. Whoever takes over the
repository without that key gets a held release, not an installed one.

Three more guards hold around that rule:

- The repository is followed by its permanent GitHub id, not by its name: a
  name taken over after a rename or a deletion reaches nothing.
- The install proceeds only onto the plugin as it was judged. If an admin
  uninstalls it, updates it, changes its key, the repository it follows or
  its switch while a release is being judged, nothing is installed.
- An install from a repository link is pinned to the bytes the preview
  showed: the preview returns the release's zip link with its sha256, and
  the install is sent that.

<!-- sources
manifest validation: internal/adapters/driven/pluginrunner/manifest.go - validateManifest, validateExternalFetch ; internal/domain/plugin/model.go - Validate ; capabilities.go - KnownPermissions, KnownCapabilities
escalated warnings, native-binary: internal/app/plugin/install.go - checkEscalatedWarnings, validateStagedPlugin
comments stripped before analysis: docs/SECURITY.md (Static analysis) ; internal/adapters/driven/pluginrunner/analyzer_normalize.go
subprocess, deny-fork, deny-inet, render-dev: cmd/evey-plugin-launcher/main.go ; i18n admin.plugins.subprocessWarning
resource defaults: internal/config/config.go - Plugins
permission per RPC: internal/adapters/driving/grpcapi/plugin_interceptor.go ; served or not: internal/adapters/driving/pluginhost/host_server.go
broker: internal/adapters/driving/pluginhost/fetch.go - Fetch, hostAllowed, maxFetchBytes, fetchTimeout
LAN routes: internal/domain/plugin/lan_routes.go - ParseLanRoute, LanRouteAllowed, checkLanRoutePath, NormalizeLanBasePath ; base path: internal/app/plugin/lan_destination.go - ParseLanURL, sameEndpoint ; pluginhost/fetch_lan.go - buildLanURL, hideBasePath ; fetch_lan_test.go - TestFetchLan_BasePath ; lan_routes_test.go ; pluginhost/fetch_lan_test.go - TestFetchLan_UndeclaredRoutesRefused ; fetch_lan.go - methodOverrideHeaders, maxLanBodyBytes ; internal/app/plugin/update.go - checkPermissionEscalation (lan_route:)
min_evey_version first: internal/domain/plugin/min_version.go - CheckMinEveyVersion ; pluginrunner/manifest.go - checkVersionFirst ; internal/app/plugin/min_version_chain_test.go
LAN destination: internal/adapters/driving/pluginhost/fetch_lan.go - FetchLan ; key sealed at rest: internal/app/plugin/lan_destination.go - Set, ResolveForFetch ; internal/pkg/ssrf/lan.go ; internal/domain/plugin/lan_destination.go ; internal/adapters/driven/postgres/migrations/000205_plugin_lan_destination_history_import.up.sql
frame connect-src: frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc ; internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy
slots: internal/domain/plugin/slots.go - AllowedSlots
bridge limits: frontend/packages/client/src/plugins/hostProtocol.ts ; token: internal/app/plugin/token_service.go - PluginTokenTTL ; docs/adr/0012-plugin-token-deny-by-default.md
update workflow: internal/app/plugin/update.go - ApplyUpdate ; internal/app/plugin/install.go - resolveExistingPlugin ; proto/evey/v1/admin_plugin.proto - PreviewPluginUpdate, ApplyPluginUpdate
automatic updates: internal/app/plugin/auto_update.go - updateFromRelease, newWarningCategories, checkUpdateExpectation ; update.go - KindChange, LanguageChange ; preview.go - ResolvedSource ; install.go - blockingWarning ; internal/adapters/driven/pluginrelease/github.go - Latest (asset prefix check) ; internal/domain/plugin/update.go - NormalizeRepoURL
-->
