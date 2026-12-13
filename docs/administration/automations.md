# Automations

An automation sends a request to one of your tools when something happens in
Evey: an approved media request goes to the tool that fetches movies or
series, a finished scan reaches the dashboard of your home. The tool may live
on the internet or on your local network.

**Admin → Automations → New automation**:

- **When**: the event that starts it. Every webhook event is offered, plus
  `media.request.approved` (a request was answered with "approved"). The menu
  shows each event under a translated name, with its technical name written
  below it.
- **Only for** (optional): a media type, a library, a user. An event that does
  not carry the field never matches a filter set on it.
- **Action**: an **HTTP request** you write (method, URL, headers, body with
  variables), or an **Evey webhook** (the webhook payload, signed exactly like
  the webhooks of [Webhooks and API keys](../webhooks-api-keys.md)).
- **Check address** before saving: Evey resolves the address and connects.

**Simulate**, in the form, shows the request as it would leave for that same
synthetic event: the method, the URL, the headers and the body once the
variables are filled in. Nothing is sent, the address is not resolved, and
the key is replaced by `hidden-key`. Under the body, **Insert an example**
writes a starting JSON, and a click on a variable inserts it at the cursor.

**Test** sends a synthetic event (fake values: `tmdb_id` 0, title
`Evey test`) once and shows only the HTTP status code, never the answer's
body. **History** lists each send with its status code or the reason it
failed: green when it was delivered, red when it failed, and marked
**Uncertain** when it may have reached the tool (see
[Sending once](#sending-once)).

## Variables

Variables are written `{{name}}`, in the body, the path and the query. They are
never allowed in the host. In a JSON body (the default `Content-Type`) a
variable written where a value is expected is the whole value: a text gets its
quotes (`"title": {{title}}` sends `"title": "Dune"`), a number stays a number
and a JSON value is inserted as it is. Inside a string
(`"note": "Request for {{title}}"`) the same variable is only its text, escaped,
so a title with a quote cannot break out of the string it sits in. A body that
does not parse once filled in is not sent.

| Variable | Filled by | Value |
| --- | --- | --- |
| `tmdb_id` | request events | TMDB id of the requested title |
| `tvdb_id` | request events | TVDB id, from TMDB's external ids |
| `imdb_id` | request events | IMDb id, from TMDB's external ids |
| `musicbrainz_id` | music request events | MusicBrainz id of the requested album (its release group) |
| `title`, `year`, `media_type` | request events | as requested (`movie`, `tv`, `music`) |
| `seasons` | request events | JSON list of the season numbers TMDB knows, `[]` for a movie |
| `requested_by` | request events | user name of the requester |
| `request_id` | request events | Evey's id of the request |
| `event`, `occurred_at` | every event | event name, RFC 3339 time |
| `payload` | every event | the event as JSON (inserted as is) |

A number (`tmdb_id`, `tvdb_id`, `year`) written as a value
(`"tmdbId": {{tmdb_id}}`) makes the body invalid when the value is missing:
the send then fails with that reason instead of reaching the tool with an
empty id.

## The key

**Send the key** puts a key in a header or a query parameter, with a value
template (`{key}` stands for the key, for example `Bearer {key}`). The key is
stored encrypted, never shown again, never written to the audit log, and
redacted from error messages. Leave it empty when editing to keep it; it is
kept only while the scheme, host, port and address stay the same.

## Local network

An address of your network (private, carrier-grade NAT, unique local) is a
**local network** destination:

- the address Evey resolved is shown and must be confirmed; only that address,
  on that port, is ever contacted. When the name later resolves elsewhere,
  nothing is sent until the address is checked and confirmed again;
- a single-label name (a container name) that resolves inside one of the
  server's own Docker networks is resolved at each send instead, and every
  answer must stay inside those networks; Evey takes it for a container only
  when Docker answers the reverse lookup of its address with that name
  followed by the network's name, the one it also gives Evey's own address.
  Any other name is pinned like an address, since Docker's DNS passes the
  names and the reverse lookups it does not know to the next resolver. One
  case stays open: a resolver upstream of Docker that answers with the typed
  name and that same network name, for a free address of those networks, is
  taken for a container;
- loopback, link-local, multicast, the metadata services and the server's own
  addresses are refused whatever you type, and so are the network and
  broadcast addresses of the server's own networks;
- the Docker gateway of the server's network (`172.17.0.1`, `172.18.0.1`...)
  is accepted: it is the host Evey runs on, and a tool published on the host
  or running in the host's network (`network_mode: host`, common for Home
  Assistant) is reached there. It is confirmed and pinned like any address;
- over HTTPS the certificate's key is shown and pinned (self-signed certificates
  work); plain HTTP is allowed, with a warning;
- redirects are never followed; the answer's status code is recorded as is.

A public address is reached as webhooks are: resolved at each connection,
refused if it turns out private. Automations are locked on the demo instance.

## Sending once

Every send gets a delivery id, sent in the `X-Evey-Delivery` header by both
actions. It stays the same at every attempt and at a manual resend, so a tool
that keeps the ids it saw can drop a send it already acted on.

A send is retried on its own (after 5 s, 30 s, 2 min and 10 min) only when it
cannot have been acted on twice:

- nothing reached the tool: the name did not resolve, the connection was
  refused or timed out before it opened, the TLS handshake failed. No byte
  of the request was written, so it is sent again whatever its method;
- or the request is idempotent: a `GET`, `PUT` or `DELETE` you wrote, retried
  also when the connection broke after it was written or the tool answered
  `5xx` or `429`.

A `POST` or `PATCH`, and every Evey webhook, that may have reached the tool is
never sent again on its own. When the connection breaks after the request was
written, or no answer comes back in time, the send is **Uncertain**: the tool
may have created the movie and lost only its answer. A `5xx` answer to a
`POST` is a failure, also not retried: the tool may have acted before
failing. Both stay in the history with **Resend**, which sends the same
request once more, with the same delivery id; check the tool first. They are
kept for 7 days.

### The queue survives a restart

Sends wait in a queue stored in the database, not in memory. Before the
request is written, Evey records that a connection to the tool is open. At
start:

- a send that was waiting, or whose connection never opened, is sent once;
- a send whose request may have been written when the server stopped is
  **Uncertain** (for a `POST`, a `PATCH` or a webhook) and waits for
  **Resend**, or is sent again (for a `GET`, `PUT` or `DELETE`).

A normal stop waits up to 15 seconds for the sends in flight to finish. The
queue holds at most 10,000 sends; an event beyond that is dropped and the drop
is written in the history. A send still waiting a day after its event (the
server was off) is dropped the same way.

A send is kept from the moment it is in the queue. Between the event and the
queue it exists in memory only: a normal stop still queues the events it
holds, a server killed or cut off at that instant loses them, and so does an
event that arrives while the server is too busy to take it in. Nothing is
written in the history for those.

## Follow-up of a media request

When a `media.request.approved` automation sends a request, the request page
shows which automation it went to and the status code. At each scan, an open
request whose TMDB id matches a new movie or series of the library, or whose
album is complete in a music library ([how an album is recognized](users.md#requests)),
becomes **Available** (event `media.request.available`).

## Requests made from a plugin page

A plugin granted `media.request` may offer, on its admin page, to request
films your sagas miss. Evey shows you its own confirmation, and on yes
creates the requests in your name, **already approved**: they do not wait in
**Admin → Media Requests**, no notification is sent for them, and every
enabled `media.request.approved` automation that matches movies receives them
at once, exactly as if you had approved them by hand. Only
`media.request.answered` is published for them, not `media.request.created`.
When no such automation exists, the confirmation says so: the requests are
approved but nothing forwards them until you create one.

## Examples

The bodies below were checked against the tools' current API (v3). Replace the
quality profile and root folder by yours (`GET /api/v3/qualityprofile`,
`GET /api/v3/rootfolder`).

### Radarr: approved movie requests

- When: `media.request.approved`, only for: Movie
- `POST http://192.168.1.20:7878/api/v3/movie`
- Send the key: in a header, `X-Api-Key`, value `{key}`, key: Radarr's API key

```json
{
  "title": {{title}},
  "tmdbId": {{tmdb_id}},
  "year": {{year}},
  "qualityProfileId": 1,
  "rootFolderPath": "/movies",
  "monitored": true,
  "minimumAvailability": "released",
  "addOptions": { "searchForMovie": true, "monitor": "movieOnly" }
}
```

### Sonarr: approved series requests

- When: `media.request.approved`, only for: Series
- `POST http://192.168.1.20:8989/api/v3/series`
- Send the key: in a header, `X-Api-Key`, value `{key}`, key: Sonarr's API key

```json
{
  "title": {{title}},
  "tvdbId": {{tvdb_id}},
  "qualityProfileId": 1,
  "rootFolderPath": "/tv",
  "monitored": true,
  "seasonFolder": true,
  "seriesType": "standard",
  "addOptions": { "monitor": "all", "searchForMissingEpisodes": true }
}
```

Sonarr finds a series by its TVDB id, which Evey reads from TMDB.

### Home Assistant: a webhook automation

In Home Assistant, an automation with a **Webhook** trigger (`webhook_id`
`evey_events`, local only) receives what Evey sends.

- When: `media.request.available` (or any event)
- `POST http://192.168.1.30:8123/api/webhook/evey_events`
- Action: HTTP request, no key (the webhook id is the secret: make it long)

```json
{ "event": {{event}}, "title": {{title}}, "requested_by": {{requested_by}}, "at": {{occurred_at}} }
```

To check the origin with a signature instead, choose the **Evey webhook**
action and verify `X-Evey-Signature-V2` on the receiving side, as described in
[Webhooks and API keys](../webhooks-api-keys.md).
