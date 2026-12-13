# Plugins

This page is for the administrator: how to install a plugin or a theme, what
you accept when you do, and what the server lets it touch on your host.
Everything happens in **Admin → Plugins**; the pages for plugin authors are
listed [at the end](#writing-a-plugin).

A plugin adds to Evey what it does not do by itself: a section on the home
page, an overlay in the player, a metadata source, a theme. Each plugin is a
separate process that talks to the server through a local socket, confined by
a sandbox and limited to the permissions its manifest declares. Its interface,
when it has one, runs in an isolated frame of the page.

<div class="evey-shot-pair" markdown>

<figure class="evey-shot" markdown="span">
  ![The home page without plugins](images/home-no-plugin.webp){ loading=lazy }
  <figcaption>Without plugins.</figcaption>
</figure>

<figure class="evey-shot" markdown="span">
  ![The home page with the weather plugin](images/home.webp){ loading=lazy }
  <figcaption>With the example weather plugin: a section at the top, drawn in its own frame.</figcaption>
</figure>

</div>

## Official plugins

The Evey project publishes the plugins and themes below, each in its own
repository. To install one, paste the link of its repository in the **From
URL** tab of **Install Plugin**: the server takes the latest release, and the
package then follows that repository for its updates. Their releases are
signed with the project's key, which is trusted from the start.

| Name | Kind | What it does | Repository |
| --- | --- | --- | --- |
| Weather | Plugin | The local weather on the home page, behind a sky that matches it. | [evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) |
| Marquee | Plugin | A poster wall built from your library, with a roulette to pick what to watch tonight. | [evey-plugin-marquee](https://github.com/eveyproject/evey-plugin-marquee) |
| Librarian | Plugin | Lists the probable duplicates and the films missing from a numbered saga. It reads the library and never touches a file. | [evey-plugin-librarian](https://github.com/eveyproject/evey-plugin-librarian) |
| Switcher | Plugin | Brings what the users of a Jellyfin or a Plex server watched, and the rest you choose, from one server or several ([below](#import-watch-history-from-jellyfin-or-plex)). | [evey-plugin-switcher](https://github.com/eveyproject/evey-plugin-switcher) |
| CShell | Theme | A terminal look: true black, amber, monospace. | [evey-theme-cshell](https://github.com/eveyproject/evey-theme-cshell) |
| Dark Blue | Theme | A dark blue colour theme. | [evey-theme-dark-blue](https://github.com/eveyproject/evey-theme-dark-blue) |

To write your own, [evey-plugin-template](https://github.com/eveyproject/evey-plugin-template) is a repository to start from: a
minimal plugin, its tests, and the workflow that signs its releases.

## Install a plugin

1. In **Admin → Plugins**, open **Install Plugin** and choose the **Plugin
   file (.zip)**. If the author ships a signature, add it in **Signature file
   (.zip.sig, optional)**. The **From URL** tab installs from an `https://`
   link instead; a plain `http://` link or a path on the server is refused
   (see [Where the package comes from](SECURITY.md#where-the-package-comes-from)).
   Append `#sha256:<hash>` to the link to have the download checked. A
   repository link, `https://github.com/<owner>/<repo>`, installs the zip of
   its latest release, checked against the sha256 the release publishes, and
   the plugin then follows that repository for its updates (see
   [Automatic updates](#automatic-updates)).
2. **Preview & Install** analyses the package without installing it. The
   preview shows the **Permissions** and **Capabilities** the plugin asks for,
   the result of the **Static Analysis** and, when a signature was given, the
   **Signature** verdict with the publisher. The slots and the hosts are shown
   at update and on the **Security Dashboard**.
3. Read that list as the contract: those are the only things the plugin will
   be able to do. Confirm, and the plugin starts.

<figure class="evey-shot" markdown="span">
  ![Admin → Plugins on the demo server](images/admin-plugins.webp){ loading=lazy }
  <figcaption><strong>Admin → Plugins</strong>: the runtimes available, the resource limits, and one card per plugin.</figcaption>
</figure>

A package whose analysis finds a critical pattern is refused, whatever you
answer. Warnings are shown and left to you. The runtime that starts the
plugin must be in the server's image: the default image ships
Python, Node.js, PHP, Ruby and Lua; the `-nodejs` image keeps Python and
Node.js and the `-lean` image keeps Python only, and
[any other is added to the image](plugins/dev-setup.md#a-runtime-the-image-does-not-carry).
**Available Runtimes** lists the ones the server found, and the one each
installed plugin starts through.

!!! tip "Signed plugins"
    A plugin author can sign the ZIP with [cosign](https://docs.sigstore.dev/cosign/system_config/installation/);
    the author's public key travels inside the package. Evey checks the
    signature on its own (no `cosign` binary) and tells you **Signed by
    <publisher>** when the key is in your **Trusted publishers** list,
    **Signed, unknown key** with its fingerprint otherwise (one click trusts
    it), **Unsigned** or **Invalid**. An update that changes key, or drops the
    signature, waits for your explicit acceptance. The policy decides the
    rest:

    ```sh
    EVEY_PLUGINS_COSIGN_POLICY=enforce   # off | warn | enforce (default)
    ```

    With `enforce`, only trusted publishers install: the Evey project's key is
    trusted from the start, and another publisher's key can be trusted from
    the install preview. With `warn`, the verdict is shown and nothing is
    blocked. Authors: see
    [Sign your plugin](plugins/dev-setup.md#7-sign-your-plugin).

## Update a plugin

On the plugin's card, **Update from source…** takes the `https://` link of the
new ZIP and shows the same preview. An update must carry a higher version than
the installed one. When it asks for new permissions, capabilities, slots or
hosts, the preview says **This update requests new permissions** and lists the
difference: nothing is applied until you choose **Approve and install**. The
package analysed is the package installed: its hash is checked again when the
update is applied. The source can also be the plugin's repository link: the
preview is then of its latest release.

### Automatic updates

A plugin installed from its repository link, or from one of that repository's
release links, follows the repository. The **Updates** section of its card
shows the repository (**Change** sets another one, or none), the **Automatic
updates** switch, on by default, and what the last look found. Evey looks at
the latest release a few minutes after it starts, then every hour; **Check
now** looks at once.

A newer release is judged before anything runs:

| What the release holds | What happens |
|---|---|
| Nothing new: no new permission, capability, slot or host, no new kind of analysis warning, the same signing key | Installed on its own: **Version … installed automatically**. |
| Something new (a permission, a host, a change between theme and plugin, another language), a pre-release, an installed version that is not signed, or the switch off | **Version … awaits your approval**, and the admins get a notification. **Review** opens the usual update preview, where you approve the difference. |
| Code the static analysis refuses | **Version … refused**, with the reason, and the admins get a notification. It is not installed, automatically or by hand. |

An unsigned plugin never updates on its own: whoever took over its repository
could publish code the analysis does not catch, and only a signing key they do
not hold stops them. A notification is sent once per release, not every hour.
The check reads the GitHub API and downloads from the repository's release
files, and from nowhere else.

The repository is followed by the permanent number GitHub gives it, not by
its name: a renamed or transferred repository is still followed, and whoever
registers an abandoned name gets nothing followed. Installing from the
repository link installs the release the preview showed, even if a newer one
is published in between. A release already judged is not downloaded again
until something changes on either side. Evey asks GitHub without a token,
which allows 60 requests an hour per address: one per followed plugin and per
hour; when the quota is spent, the check stops until its next run.

## Manage the installed plugins

Each card shows the plugin's state (**Enabled** or **Disabled**) and offers
the actions below. A **Deprecated API** badge appears when the running
plugin has sent a deprecated field of the plugin API since it started: it
works as before, and its tooltip names the field and its replacement. Update
the plugin, or ask its author to use the current fields.

| Action | What it does |
| --- | --- |
| **Enabled** / **Disabled** | Starts or stops the plugin's process. A disabled plugin keeps its files and its configuration. |
| **Config** | The settings the plugin declares (an API key, a city, a unit...). Secret fields are shown masked and are never sent back to the browser. |
| **Logs** | The last lines the plugin wrote through the host. |
| **Metadata** | On a metadata plugin only: the fields it replaces and the fetch of the existing library ([below](#metadata-plugins)). |
| **Uninstall** | Removes the process, the files and the plugin's stored data. |

**Resource limits**, at the top of the page, caps every plugin process. The
values in the panel are the defaults; the environment variable sets them when
the panel has never been saved.

| Field | Default | Environment variable |
| --- | --- | --- |
| **Max memory (MiB)** | 256 | `EVEY_PLUGINS_MEMORY_MB` |
| **Max processes** | 64 | `EVEY_PLUGINS_PIDS_MAX` |
| **Max disk (MiB)** | 100 | `EVEY_PLUGINS_DISK_MAX_MB` |
| **CPU nice (0-19)** | 10 | `EVEY_PLUGINS_CPU_NICE` |
| **Sandbox mode** | `auto` | `EVEY_PLUGINS_SANDBOX_MODE` |

Memory, processes and disk apply at the next sweep of the monitor, which stops
a plugin that exceeds them; the CPU priority applies to plugins started
afterwards, and a sandbox-mode change restarts the running plugins at once. `0` restores the default for memory and processes; only the disk limit treats
`0` as off.

The **Security Dashboard** keeps, per plugin, the findings of the analysis, the
signature result and the last error. Its **Host sandbox** line shows the
sandbox mode actually in force on this machine: if it reads `basic`, the host
offers no per-path filesystem isolation, and
[Plugin sandbox setup](plugins/sandbox-deployment.md) explains what to change.

Plugins are enabled by default. `EVEY_PLUGINS_ENABLED=false` turns the whole
subsystem off.

## Metadata plugins

A metadata plugin (capability `metadata.provider`) gives its own text for your
movies and series, from a source other than TMDB. It does not replace TMDB:
TMDB still identifies each title and gives its cast, its artwork, its ratings,
its collections and its translations. The plugin's text is kept beside TMDB's,
and shown in its place field by field.

What a viewer reads, from the weakest to the strongest:

1. TMDB's text, in the viewer's language when TMDB has it;
2. the plugin's text in that language, for the fields the plugin is allowed to
   replace;
3. your own edit of the title (**Edit metadata** on its page), which always
   wins.

**Metadata** on the plugin's card chooses the fields it replaces among
**Title**, **Overview** and **Tagline**. Until you choose, a plugin replaces
the overview and the tagline, never the title. A change applies at once to
what the plugin already gave; nothing is fetched again.

The plugin is asked about every movie and series as it is matched or
refreshed. **Fetch for the whole library**, on the same panel, asks it about
the titles already there, one after the other, and shows how far it has gone
and, at the end, how many it found and how many got no answer. A refresh of
the title from TMDB never overwrites the plugin's text; disabling the plugin
hides that text, uninstalling it deletes it.

Seasons and episodes keep TMDB's text, and search still matches TMDB's titles.

## Give a plugin access to a server of your network

A plugin with the `network.lan` permission may talk to the servers of your
own network you grant it: a Jellyfin, a Plex, a NAS, one or several. Its
manifest names no server: you add each one in **Servers on your network**, on
the plugin's page, after the install, and until you do,
the plugin reaches nothing. The plugin never learns a server's address nor
its key; it asks the Evey server for a path on one of its servers, and Evey
adds the rest.

Each server is a card of its own, with its name, its type and its address:
**Add a server** opens the form below, with two more fields. **Label** is
your name for it ("Living room Jellyfin"), required and unique for the
plugin. **Server type** (*Detect automatically*, *Jellyfin*, *Plex*) tells
the plugin what it talks to; choosing a type also preselects the way its key
is sent. Left on *Detect automatically*, the plugin finds out by itself.

1. **Type the server's address** in **Server address**, scheme, host and
   port: `http://192.168.1.10:8096`, `https://192.168.1.10:8920`, or the name
   of a container of the same Docker network, `http://jellyfin:8096`. When
   the tool answers under a path of its host rather than at its root (a
   Radarr with a **URL Base** of `/radarr`, a Radarr behind a reverse proxy
   on `/radarr`, one host serving several tools under `/radarr` and
   `/sonarr`), add that path after the port:
   `http://192.168.1.20:8264/radarr`. Evey puts it before every path the
   plugin asks for, and the plugin never sees it: a plugin that calls
   `/api/v3/movie` reaches `/radarr/api/v3/movie`. The path is refused
   when a server could read it as another one (`..`, `..;`, `/`, `\` or `.`
   written in `%`, `%c0`, `%c1`), and so are a query, a fragment and a name
   and password in the address. **Check** connects to it and shows what
   Evey found.
2. **Confirm the address** (**This address is my server**). The check shows
   the IP address the name resolves to. Evey connects to that address and to no other: if the name later points
   somewhere else (a new DHCP lease, a DNS entry changed), the plugin's
   requests are refused and the card says the address changed, until you
   confirm the new one. The name of a container on a Docker network Evey is on
   (the container's own name, not a network alias) is the exception: the
   container's address changes at each restart, so Evey recognizes that
   container again at each request and connects to it alone; there is no
   address to confirm. Any other name without a dot is confirmed like the
   rest.
3. **Over HTTPS, confirm the certificate.** The check shows the SHA-256
   fingerprint of the certificate's public key, with its subject and expiry.
   Compare it with your server's certificate. Once you confirm it, Evey accepts that key and no other. This is what makes
   a self-signed certificate, or Plex's certificate for `*.plex.direct`, work:
   neither can be verified the way a public site's certificate is, so the key
   you confirmed is the check. A server that gets a new key (a reinstall, a
   certificate renewed with a new key) is refused until you confirm the new
   fingerprint. Plain HTTP is allowed, with a warning: the key and the data
   then cross your network unencrypted.
4. **Give the key and say how it is sent.** In **Server type**, choose
   your server, paste the key in **Key**, then **Grant access**. For another
   server, choose **Custom**: pick **In a header** or **In a query parameter**
   in **How the key is sent**, type its name in **Header or parameter name**
   and, when the server wants more than the bare key, write the whole value
   in **Value sent**, with `{key}` once where the key goes. The plugin's
   README says what it needs; for the two common servers:

    | Server type | Sent as | Key |
    | --- | --- | --- |
    | Jellyfin (Authorization header) | the header `Authorization: MediaBrowser Token="<key>"` | An API key from Jellyfin's **Dashboard > API Keys**. |
    | Jellyfin (ApiKey query parameter, fallback) | the query parameter `ApiKey` | The same Jellyfin API key. Only when the header does not reach Jellyfin (below). |
    | Plex (X-Plex-Token) | the query parameter `X-Plex-Token` | The server owner's token. |

    The key is stored on the Evey server, never shown again, and sent only to
    that server: the key of one server never opens for another. **Change**
    edits the grant; changing the address drops the key: type it again.

**What the plugin may call** lists, above the form, each call its manifest
declares on that server, a method and a path (`POST /api/v3/movie`,
`GET /api/v3/rootfolder`). The key usually opens the whole server, deleting
included; Evey refuses every call that is not in this list, before it
leaves. A plugin that only reads lists only `GET` calls. An update that adds
a call waits for you, like a new permission.

What the plugin receives is what that server answers, and the plugin may show
it to people who are not administrators, in its widgets. Grant a server only to
a plugin you trust with what that key can read.

**Revoke** removes that server at once, with its stored key, the mapping of
its users and the report of its last import; the plugin's other servers are
left as they are. An update of the plugin that
adds or removes a permission removes every one of its servers, and you grant
them again after reading the new permissions. Every grant, change and revocation is written to
the audit log, without the key.

## Hand approved requests to a plugin

A plugin with the `request.fulfiller` capability can take the media requests
you approve and pass them on to a tool of your network, such as Radarr for
movies, Sonarr for series or Lidarr for music. You choose it, and follow each request it
takes, in **Admin → Media Requests**
([Requests](administration/users.md#requests)). Only one plugin takes them
at a time.

The plugin is handed each request you approve, for a movie, a series or
music, and only those: a request still pending, rejected or postponed never reaches it, and
a plugin installed but not chosen receives nothing. It receives the
request's title, year, type, ids (TMDB, TVDB, IMDb, or MusicBrainz for music) and seasons, and an
opaque reference to the requester, the same for all of one person's
requests to this plugin and different for any other plugin; not their name,
nothing else of your users, of their other requests or of your notes. It reaches the tool through the server you grant it in
**Servers on your network**
([above](#give-a-plugin-access-to-a-server-of-your-network)), only with the
calls its manifest lists, and reports on the requests it was handed alone,
until each one is over. A report on any other request, or after you chose
another plugin, is refused and written to the audit log.

Automations stay the other way: a webhook on **Request: approved**, without a
plugin ([Automations](administration/automations.md)).

## Import watch history from Jellyfin or Plex

The Switcher plugin reads what each user of a Jellyfin or a Plex server
watched, and Evey marks the same movies and episodes in the profiles you
choose: watched or not, where playback stopped, how many times, and when. It
may hold several servers side by side, a Jellyfin and a Plex for example:
each one has its own mapping, its own simulation and its own report, in its
card on the plugin's page.

**What the import copies.** The watch history, always. And, only when you
tick them for a user: the audio and subtitle languages, the favorites, the
likes and dislikes, the playlists, the picture, the parental limits, and the
library access.

**What it never touches.** Evey's titles and their identification, anything
already watched (an import never unwatches), the passwords, and the source
server, which is only read.

1. **Install Switcher** from
   [Official plugins](#official-plugins). It asks for `network.lan` and
   `history.import`.
2. **Grant it your servers**, as [above](#give-a-plugin-access-to-a-server-of-your-network),
   one card per server.
3. **Map the users.** Open the plugin's own page in the administration, from
   the link on its card, and the card of the server to import from.
   **Load users** lists the users of that server,
   with their picture and their language settings when the source has them.
   Choose, for each one, the **Evey user** and the **Profile** its history
   goes to, then save the mapping. When a source user has the name of exactly
   one Evey user, that user is suggested, with its profile of the same name,
   else its default profile: nothing is kept until you save. A source user
   left on **Do not import** is skipped: nothing of theirs is written.
4. **Simulate.** The plugin reads the history of each mapped user, in the
   background, one after the other, and Evey works out what the import would
   change, writing nothing yet. One simulation runs at a time for the
   plugin: the next server's waits until it ends. The previews of two
   servers may then wait side by side, each applied on its own.
5. **Review the preview.** Per user: the media newly marked watched, the
   resume positions added, the Evey positions the import would replace
   (shown apart: a more recent position from the source wins over an older
   one in Evey), the Evey positions kept because they are more recent, the
   play counts raised on titles Evey already had as watched, the last
   watched dates updated, and the media not found. Exclude a user to leave
   them out of this import. Below come the categories you may add, each with
   a box left unchecked, shown only when there is something to do:
   - **Languages**, when the source's audio or subtitle language differs
     from the profile's.
   - **Favorites**: the new ones; a favorite is never removed.
   - **Likes**: set only where the profile has no opinion; another opinion
     in Evey is kept.
   - **Playlists**, by name on the profile: a new one is created with the
     media found, in the source's order; one that exists is completed with
     the media it lacks. A smart playlist of that name is left alone.
   - **Picture**: the source's replaces the profile's.
   - **Parental limits**: the source's age limit and blocked tags replace the
     profile's, with parental controls on. The PIN and the kids flag are
     never changed: on a profile that is not a kids profile, the limit takes
     effect only once it has a PIN.
   - **Library access**: for the Evey user, so for every one of its
     profiles. The source's libraries are matched to yours by name, else by
     the name of their folder; one without a counterpart is shown. When two
     source users mapped to the same Evey user see different libraries, it
     is not offered.
6. **Apply.** Evey writes exactly what the preview showed, for the users not
   excluded, and the categories you checked: the languages in the profile
   settings and in what Evey uses to choose the audio and subtitle tracks,
   the rest as listed above. A preview can be applied for an hour. It is
   refused when a profile played one of its media since the simulation, when
   a profile, a user or a playlist the apply writes to changed, or when the
   mapping of an included user changed: simulate again, the new preview
   starts from the current state. A favorite or a like you set meanwhile is
   simply kept. **Discard** drops a preview without writing anything.
7. **Read the report** of the applied import: when it was applied and by
   whom, then one sentence per included user saying what it got (titles that
   became watched, resume points added or replaced, play counts raised, and
   the optional categories written, such as favorites added or playlists
   created), a reminder that nothing was unwatched, and the records received
   split into written, already up to date and not found in Evey. The media
   not found are listed below (the first ones, with their title and year),
   with the users not mapped and the errors a source user met.

Running it again is safe: an import never unmarks a watched item, never lowers
a play count, and never replaces a more recent date, so a second run changes
nothing that the first one already did, and adds what was watched since.

**How the media are found.** By their file first: the path of the file
inside its library, then its name and size. A file found this way decides,
even when the source's ids point to another title, and Evey's own match of
the title is never changed. Without a file, by their ids (TMDB, IMDb, TVDB),
as the source server knows them, then by title and year (a movie whose year
the source does not know is found by its ids only). An episode is found
through its file, else through its series, then by its season and number. A media that is in two of your
libraries is marked in both. A media Evey cannot find is listed in the report
and nothing is written for it: check its match in Evey, then run the import
again.

**What each source can give.** Neither server gives an email address, so the
suggestion goes by name only. The languages come over as the two-letter code
Evey stores; a language the source leaves unset, or one Evey does not know, is
not shown.

- **Plex.** The plugin talks to your server only, never to plex.tv, with the
  owner's token. For the server owner, it reads the full state: watched,
  resume positions, play counts and dates. For the other accounts (managed
  users, friends who played on the server), Plex keeps only the plays that
  went to the end, in its history: they come over as watched, with their
  count and date, but without a resume position, and an item marked watched
  by hand without being played is missed. If Plex's **Secure connections** is
  set to **Required**, use the `https` address: plain `http` is refused.
  Give the token even on a server not linked to a Plex account: such a
  server answers without one only to the networks it counts as local, and in
  Docker that is the subnet of its first network alone, so a request from
  another Docker network gets a *401*.
  A picture kept on plex.tv, the usual case for an account linked to Plex,
  is not shown: the plugin does not reach the internet.
  A server keeps no favorites of its own, so none come over; the playlists
  are the owner's, a rating of 8 and over is a like and one up to 2 a
  dislike; the parental limits and the library access of an account are on
  plex.tv, so none is offered.
- **Jellyfin.** Every user's full state, picture, language settings,
  favorites, likes (a score without a like or dislike is not one),
  playlists, parental limits and library access. Use the **Jellyfin (Authorization
  header)** server type. `X-Emby-Token` and `api_key` are refused by default
  from Jellyfin 12. The **Jellyfin (ApiKey query parameter, fallback)**
  server type also works, but it puts the key in the URL, where a proxy's
  logs can keep it: choose it only when the header does not reach Jellyfin,
  behind a reverse proxy that drops or replaces `Authorization`. Evey never
  switches to it on its own: a *401* stays a *401* until you change the
  server type.

!!! tip "Jellyfin answers an empty 503"
    When Jellyfin's **LAN networks** is filled in and remote connections are
    off, Jellyfin refuses any client outside those networks with an empty
    `503`, and Evey, in its Docker network, is outside them. Add Evey's Docker
    subnet to **LAN networks**, or allow remote connections, in Jellyfin's
    **Dashboard > Networking**. The subnet is shown by
    `docker network inspect <network> --format '{{(index .IPAM.Config 0).Subnet}}'`.

## What a plugin can do on your host

Whatever its manifest says, a plugin:

- sees its own directory, not the server's data nor the media files;
- has no direct network access: a plugin with the `network` permission reaches
  only the hosts it declared, through the server, with `GET` and `HEAD`; a
  plugin with `network.lan` reaches the servers of your network you granted
  it, and nothing else;
- cannot start child processes unless it declares `subprocess`;
- runs under the resource limits above and, when the host allows it, under a
  separate user.

Its interface is confined to the slots the manifest declares: a section or the
hero area of the home page, a sidebar panel in a library or on a detail page,
an overlay of the player, the appearance settings, the bottom of the
navigation sidebar, or one entry in the admin menu that opens the plugin's own
page. A plugin can never draw into the sign-in, setup, security or existing
admin screens. In its frame, it has no access to the page, your cookies or
your session: what it reads from the server goes through a short-lived token
limited to the two permissions it may ask for (`public` for a safe projection
of media titles and posters, `prefs` for the current user's preferences in its
own namespace).

The permissions a plugin can ask for are listed in
[Permissions and slots](plugins/security-model.md). How the sandbox works,
and what it still cannot prevent, is in
[Plugin sandbox and threat model](SECURITY.md).

!!! warning "The server checks where a plugin talks, not what it says"
    Once a host is on a plugin's list, the server cannot inspect what the
    plugin sends to it. Review a third-party plugin before installing it, as
    you would any software, and treat its host list as the list of parties
    that may receive your library's titles.

## Themes

A theme is a package of `kind: theme` with no process: a stylesheet, and
optionally a script confined to a hidden frame. It is installed from the same
**Install Plugin** dialog; the stylesheet is sanitized at install. Each user
then picks it under **Settings → Appearance → Theme**. What a theme may
contain is described in [Themes](themes.md).

The project's own themes are listed under
[Official plugins](#official-plugins).

## Writing a plugin

| Page | Contents |
| --- | --- |
| [Writing a plugin](plugins/dev-setup.md) | A first plugin step by step, the install loop, signing, distribution. Start here. |
| [Plugin API reference](plugins/api-reference.md) | The manifest, the backend calls and data store, the `evey.*` bridge of the interface. |
| [Permissions and slots](plugins/security-model.md) | What a manifest may declare, what is checked at install, the external fetch rules, the slots. |
| [Themes](themes.md) | Restyling the interface with CSS and a sandboxed script. |
| [Webhooks and API keys](webhooks-api-keys.md) | Integrating Evey with other tools without writing a plugin. |

<!-- sources
official plugins, install by repository link whatever the kind, project key trusted: github.com/eveyproject (evey-plugin-weather, evey-plugin-marquee, evey-plugin-librarian, evey-theme-cshell, evey-theme-dark-blue, evey-plugin-template - plugin.yaml) ; internal/app/plugin/install_source.go - resolveInstallSource, followRepository ; migration 000196
install dialog, from URL with #sha256: i18n admin.plugins.installPlugin, pluginFileZip, sigFileOptional, fromUrl, installFromUrlHint, previewInstall, staticAnalysis ; internal/app/plugin/install.go - downloadIfURL, CheckRequestedSource ; internal/adapters/driving/grpcapi/admin_plugin.go - InstallPlugin, PreviewPluginUpdate, ApplyPluginUpdate ; i18n admin.plugin.updateSourceLabel
critical findings refuse, warnings: internal/app/plugin/install.go - validateStagedPlugin, checkEscalatedWarnings ; i18n admin.plugins.blockedByAnalysis, installAnyway
runtimes: internal/adapters/driven/pluginrunner/runtime_availability.go - runtimeBinaries ; i18n admin.plugins.availableRuntimes
cosign policy: internal/config/config.go - CosignPolicy, CosignPublicKey ; internal/adapters/driven/pluginrunner/cosign.go
update, version higher, escalation, hash re-checked: internal/app/plugin/install.go - resolveExistingPlugin ; internal/app/plugin/update.go - ApplyUpdate ; internal/app/plugin/permissions.go - DiffPermissions ; i18n admin.plugin.update, admin.plugins.permissionEscalation.*
card actions: i18n admin.plugin.enabled, disabled, config, logs, uninstall, metadata.title ;
deprecated API badge: frontend/apps/web/src/features/admin/PluginCard.tsx ; i18n admin.plugin.deprecatedApi, deprecatedApiHint ; internal/domain/plugin/api_usage.go
metadata plugins: internal/app/metadata/enricher.go - enrichPluginTexts, takesPluginTexts ; internal/app/library/query_service.go - GetMediaItemTranslations, pluginTextsFor ; internal/domain/library/plugin_text.go - OverlayPluginTexts ; internal/adapters/driving/grpcapi/media_item_overlay.go - overlayItems (admin edits after) ; internal/domain/plugin/metadata_fields.go - DefaultMetadataFields ; internal/adapters/driven/postgres/plugin_text_repo.go - DisplayedForLocale (enabled plugins only) ; migration 000182 (ON DELETE CASCADE) ; internal/app/metadata/plugin_text_refresh.go ; i18n admin.plugin.metadata.* ; search: internal/app/library/search_reindex.go (TMDB translations only)
 secrets masked: internal/domain/plugin/model.go - IsSecretConfigField ; internal/adapters/driving/grpcapi/admin_plugin.go
resource limits defaults and env: internal/config/config.go - Plugins (MemoryMB, PIDsMax, DiskMaxMB, CPUNice, SandboxMode) ; i18n admin.plugins.resourceLimits.*
security dashboard, host sandbox: i18n admin.plugins.security.* ; internal/app/plugin/security_dashboard_service.go
plugins enabled flag: internal/config/config.go - PluginsEnabled
fetch broker GET/HEAD: internal/adapters/driving/pluginhost/fetch.go - Fetch
subprocess: docs/plugins/security-model.md (Permissions catalog)
slots: internal/domain/plugin/slots.go - AllowedSlots
scoped token, public/prefs: docs/adr/0012-plugin-token-deny-by-default.md ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes
theme selection: frontend/apps/web/src/features/user/ThemeSettings.tsx ; i18n common.appearance, common.theme
LAN destination: proto/evey/v1/admin_plugin.proto - ListPluginLanDestinations, GetPluginLanDestination, ProbePluginLanDestination, SetPluginLanDestination ; internal/app/plugin/lan_destination.go - MaxLanSources, checkLabelAndKind, pickSource ; internal/domain/plugin/lan_destination.go - NormalizeLanLabel, NormalizeLanServerKind ; migration 000205 ; internal/adapters/driving/pluginhost/fetch_lan.go - FetchLan ; internal/pkg/ssrf/lan.go ; frontend/apps/web/src/features/admin/PluginLanDestination.tsx ; i18n admin.plugin.lan.*
history import: internal/app/historyimport/ (resolve.go - Resolve, tally, preview.go - ApplyChoices, sourceinfo.go - AvatarDataURL, NormalizeLanguage, EffectiveLanguages, extras.go - previewExtras, resolveSourceLibraries, gatherExtras, writeExtras, libraryConflicts) ; internal/adapters/driven/postgres/history_import_extras.go ; internal/pkg/avatarfile ; proto/evey/v1/admin_plugin.proto - StartHistoryImportPreview, GetHistoryImportPreview, ApplyHistoryImport, DiscardHistoryImportPreview, GetHistoryImportStatus ; frontend/apps/web/src/features/admin/PluginHistoryImport.tsx ; i18n admin.plugin.historyImport.*
automatic updates: internal/app/plugin/auto_update.go - AutoUpdater, updateFromRelease ; install_source.go - resolveInstallSource, followRepository, settleUpdateState ; internal/adapters/driven/pluginrelease/github.go ; frontend/apps/web/src/features/admin/PluginAutoUpdate.tsx ; i18n admin.plugin.autoUpdate.*, common.notifications.pluginUpdateHeld, pluginUpdateRefused
-->
