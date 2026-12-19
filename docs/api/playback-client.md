# Writing a playback client

This page is for someone writing an app that plays media from an Evey server
without reading the server's code: a phone or TV app, a client that talks to
several servers, a script. It walks through one playback in the order the
calls happen, lists the errors a client must handle, then the rest of what a
complete client calls.

Two sets of OpenAPI files describe the calls:

- the [Public API](public/README.md) files, generated from the server's gRPC
  definitions: signing in, profiles, the library, and the playback session
  (`/api/v1/playback/...`);
- [streaming.swagger.json](public/streaming.swagger.json), written by hand,
  for the routes a player loads directly: the playback decision, the file, the
  HLS and DASH manifests and their segments, subtitles, trickplay, artwork,
  intro segments, and the profile checks a kids profile goes through.

Both follow the same stability rule: a route or a parameter is never removed
or renamed in place; it is marked deprecated and kept for at least two server
releases ([ADR-0004](../adr/0004-proto-deprecation-strategy.md),
[ADR-0032](../adr/0032-streaming-routes-are-public-api.md)). A test in the
repository fails when the hand-written file stops matching the routes and
parameters the server reads.

## The walkthrough

1. Sign in, get a session token and a refresh token.
2. Pick the profile: list the account's profiles, switch with a refresh.
3. Find the media item to play in the library.
4. Ask `playback-info` what will be served to this device, with its
   capabilities.
5. Mint a stream token for that media item.
6. Open the URL the decision points to: the file (`/stream`) or the HLS
   master (`/hls/master.m3u8`).
7. Open a playback session, report the position while playing.
8. Report the last position, then stop the session.

Every request below goes to the server's address, for example
`https://media.example.com`. JSON field names are camelCase in requests and
responses of the gateway routes (`accessToken`, `mediaItemId`); the
`playback-info` response uses snake_case (`play_method`), as the spec says.

## 1. Sign in

```http
POST /api/v1/auth/login
Content-Type: application/json
X-Persistent-Session: true

{"username": "alice", "password": "..."}
```

The answer carries `accessToken` (the session token), `refreshToken` and
`user` (with `user.id`). Send the session token on every call as
`Authorization: Bearer <accessToken>`.

The session token is short-lived (15 minutes unless the administrator changed
`EVEY_JWT_ACCESS_TTL`). Before it expires, or on a 401, get a new pair:

```http
POST /api/v1/auth/refresh
Content-Type: application/json
X-Persistent-Session: true

{"refreshToken": "..."}
```

The refresh token rotates: keep the one each answer returns and forget the
previous one. `X-Persistent-Session: true` asks for the long-lived refresh
token a device app keeps (180 days unless changed by
`EVEY_JWT_REFRESH_LONG_TTL`); without it the refresh token lasts 7 days. A
television that has no keyboard can sign in with Quick Connect instead
(`/api/v1/auth/quick-connect/...` in `user.swagger.json`).

A session token is a JWT. Its payload says which profile it acts for
(`profile_id`) and when it expires (`exp`); a client may read them, it never
has to.

## 2. Pick the profile

Sign-in activates the account's default profile. List the profiles to offer a
choice:

```http
GET /api/v1/users/{userId}/profiles
Authorization: Bearer <accessToken>
```

Each profile says whether it is a kids profile (`isKids`) and whether it has a
PIN (`hasPin`). To switch, refresh with the profile's id:

```http
POST /api/v1/auth/refresh
Content-Type: application/json

{"refreshToken": "...", "profileId": "prf-..."}
```

The new session token acts for that profile: what the library lists, what may
be played and where the progress is saved all follow it.

**Leaving a restricted profile needs a PIN.** Switching from a kids profile
(or from a profile with parental controls and a PIN) to a less restricted one
is refused with 403 and the message *Parental PIN required to switch to this
profile* until the request carries a proof. Ask for the PIN of the target
profile, then:

```http
POST /api/v1/profiles/{targetProfileId}/parental/verify-pin
Authorization: Bearer <accessToken>
Content-Type: application/json

{"pin": "1234"}
```

The answer is `{"valid": false}`, or `{"valid": true, "pinToken": "..."}`.
Retry the refresh with `"pinToken": "..."` next to `profileId`. The proof is
short-lived: use it right away. Wrong PINs are throttled per profile; past the
limit the answer is 429 `errors.auth.too_many_attempts`. Switching into a
kids profile needs no PIN.

Switching to a restricted profile also revokes the stream tokens minted
before it, so a URL handed to a player under the previous profile stops
working: mint new ones (step 5).

**Opening hours.** A kids profile can have opening hours. Switching to it
works at any time; outside its hours, the calls made for it then answer 403
with this body (`message` is translated into the profile's language on the
gateway routes), and the streaming routes add the header
`X-Evey-Error: profile_closed`. Key on `reason: PROFILE_CLOSED`, present on
both:

```json
{
  "code": 7,
  "message": "errors.profile.closed",
  "details": [{
    "@type": "type.googleapis.com/google.rpc.ErrorInfo",
    "reason": "PROFILE_CLOSED",
    "domain": "evey",
    "metadata": {"profile_id": "prf-...", "next_open": "2026-01-01T17:00:00Z"}
  }]
}
```

A few calls still answer while the profile is closed: refresh (to switch to
another profile), sign-out, the current user (`GET /api/v1/users/me`) and
the profile list, the avatars, `verify-pin`, `GET /api/v1/profiles/{id}/schedule` (the hours,
`access.open`, `access.nextOpen`) and
`POST /api/v1/profiles/{id}/schedule/unlock` with `{"pin": "..."}` (any PIN of
an adult profile of the account opens it until the next opening of its
schedule starts). A client can thus show when the profile opens again, let a
parent open it, or go back to the profile picker. A response being written
when the hours end (a film read as one long range) is cut at that moment.

## 3. Find the media item

The library calls are in `library.swagger.json`. The ones a player needs:

- `GET /api/v1/libraries`: the libraries (`libraries[].id`, `type`
  `LIBRARY_TYPE_MOVIES` or `LIBRARY_TYPE_SHOWS` for video);
- `GET /api/v1/media?libraryId=...&type=MEDIA_ITEM_TYPE_MOVIE`: the movies
  of a library (`items[]`); `type=MEDIA_ITEM_TYPE_SERIES` for the series;
- `GET /api/v1/media?parentId=<series id>`: its seasons
  (`MEDIA_ITEM_TYPE_SEASON`), and `parentId=<season id>`: its episodes
  (`MEDIA_ITEM_TYPE_EPISODE`).

Without `type` and `parentId`, the list mixes every kind of item. A playable
item is a movie or an episode; its `id` is the media id the next steps use.

`GET /api/v1/media/{id}` returns the item with its `streams`. A client that
offers a choice of audio or subtitle track numbers them **within their kind**,
in the order the item lists them, from 0: the first audio stream is audio
track 0, whatever its `index` in the file. This is the numbering of
`audioTrack`, `subtitleTrack` and `/subtitle/{track}` below.

## 4. Ask what will be served

```http
GET /api/v1/media/{id}/playback-info?videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
Authorization: Bearer <accessToken>
```

The parameters describe the device. Absent, each falls back to what a common
browser plays, which is rarely what a native app wants: declare them.

| Parameter | Meaning |
| --- | --- |
| `videoCodecs` | Video codecs the decoder takes: `h264`, `hevc`, `vp9`, `av1`. |
| `audioCodecs` | Audio codecs the device decodes: `aac`, `mp3`, `opus`, `flac`, `ac3`, `eac3`, `dts`, `truehd`. |
| `containers` | Containers the player opens as a file. A Matroska file is handed over as is only to a client that declares `mkv`. |
| `pixelFormats` | Pixel formats the decoders take (`yuv420p`, `yuv420p10`, `hevc:yuv420p10`). |
| `hdr` | `1` when the display renders HDR10 or HLG; otherwise an HDR source is tone-mapped. |
| `dv` | `1` when the display also renders Dolby Vision and the device plays a profile 8 stream. Read beside `hdr` only: a two-layer profile 7 track is then served converted to profile 8.1, instead of as its HDR10 base layer. |
| `maxAudioChannels` | Channels of the audio output (2 for a stereo television). |
| `maxHeight`, `maxWidth` | Decoder ceiling, or the quality the viewer picked. |
| `maxH264Level`, `maxH264Height` | Limits of the H.264 decoder when they are lower than the rest. |
| `maxBitrate` | A ceiling the client sets itself, in kbit/s. |
| `networkType` | `cellular` applies the profile's cellular cap. |
| `fmp4AudioPassthrough` | `mp3` when the player takes MP3 inside fragmented MP4. |
| `audioTrack` | The audio track to play. Absent: the one the profile's languages pick. |
| `subtitleTrack` | The subtitle track turned on. Only a bitmap subtitle changes the decision: it is burnt into the picture. |

The answer:

```json
{
  "play_method": "direct_stream",
  "video_decision": "copy",
  "audio_decision": "copy",
  "subtitle_decision": "external",
  "transcode_reasons": ["container_incompatible"]
}
```

`play_method` decides the URL of step 6: `direct_play` means the device
reads the file as it is, open `/stream`; anything else (`direct_stream`,
`transcode`) means the server builds the stream, open the HLS master.

What happens to the picture and the sound is in `video_decision` and
`audio_decision`: `copy` (the track is sent as it is in the file, repackaged
into segments) or `transcode` (re-encoded; `video_codec`, `audio_codec`,
`max_height`, `max_audio_channels` say into what). `play_method: transcode`
can come with two `copy` decisions: the reason is then about the file, not
the tracks, for example `sibling_audio_undecodable` (another audio track of
the file is one the device cannot decode, so the file is not handed over
whole). `transcode_reasons` explains the choice, for display or logs; new
reasons can appear. The decision is the one the master runs: sent the same
parameters, the master serves what this answer describes. How the server reaches it is
explained in [How playback is decided](../playback/how-playback-is-decided.md).

## 5. Mint a stream token

A player loads the media URLs itself, often without a way to add a header.
Give it a stream token instead of the session token:

```http
POST /api/v1/media/{id}/stream-token?purpose=native
Authorization: Bearer <accessToken>
```

```json
{"token": "1dd3966e-...", "mediaId": "..."}
```

The token opens the streaming routes of this media item, for this profile,
and nothing else. Its lifetime slides: each request made with it renews it.
`purpose=native` gives it the longer lifetime a native player needs to survive
a long pause; without it the token lasts a few minutes between two requests,
which suits a player that keeps fetching. A session token in a URL
(`?token=<JWT>`) is refused on the streaming routes: only a stream token may
travel in the query.

The stream token works three ways: `?token=` in the URL,
`Authorization: Bearer <stream token>`, or the `evey_hls` cookie the server sets on the HLS
responses of that media item.

## 6. Open the stream

**Direct play:**

```
GET /api/v1/media/{id}/stream?token=<stream token>
```

The file as it is on disk, with byte ranges (`Range: bytes=0-` answers 206).
Open it only for `direct_play`: for any other method the device cannot read
this file.

**HLS** (`direct_stream` and `transcode`), with the same capability parameters
as step 4:

```
GET /api/v1/media/{id}/hls/master.m3u8?token=<stream token>&videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
```

Hand this URL to the player (AVPlayer, ExoPlayer/Media3, hls.js). Everything
the master references (variant playlists, audio renditions, subtitle
renditions, segments, keys) is a relative URI that already carries what the
server needs, including the token: resolve it against the master's URL and
request it as it is, never rebuild it. Segments are fragmented MP4 (CMAF).
Each audio track of the media is an audio rendition of the master
(`EXT-X-MEDIA TYPE=AUDIO`, with its language), each text subtitle a WebVTT
rendition (`TYPE=SUBTITLES`, `X-EVEY-TRACK` = its subtitle track number), so a
player switches them without a new master. `audioTrack` only picks the default
one.

**DASH:** the same route with `manifest.mpd` in place of `master.m3u8` returns
an MPD over the same segments. The subtitle URIs of the MPD do not carry the
token: a DASH player must keep the `evey_hls` cookie the manifest's response
sets, or send the stream token as `Authorization: Bearer`.

Optional parameters of the master: `startSec` (where playback will start, so
the server prepares those segments first; the manifest still starts at 0 and
the player seeks), `screenHeight` (no rendition taller than the screen),
`audioOffsetMs` (an audio delay the viewer asked for, positive = later),
`gapless=1` on an episode (one master chaining the next episodes when the
server can). The spec lists the parameters the server writes into the URIs it
hands out (`fp`, `vd`, `src`, ...): a client never sets them.

**Subtitles outside HLS.** For direct play, fetch a text track as WebVTT:

```
GET /api/v1/media/{id}/subtitle/{track}?token=<stream token>
```

`{track}` is the subtitle track number. A bitmap track (PGS, VobSub, DVB)
answers in `application/vnd.evey.pgs`, decoded pictures in a container of
Evey's own whose layout is not part of this API; a client sends
`subtitleTrack` to `playback-info` and the master instead, and plays the HLS
stream the server draws the subtitle into.

**Around the player**, all on the same token:

| Route | What for |
| --- | --- |
| `GET /api/v1/media/{id}/segments` | Intro, recap, outro and preview ranges (`startMs`, `endMs`) for a skip button; `introAutoSkip` says whether the server asks clients to skip on their own. |
| `GET /api/v1/media/{id}/chapters` | Chapter titles and times. |
| `GET /api/v1/media/{id}/trickplay` | Seek-bar thumbnails: a WebVTT index whose cues point at tiles of sprite images (`...#xywh=x,y,w,h`), URLs ready to load. Empty while none exist. |
| `GET /api/v1/media/{id}/artwork/{artType}` | `poster`, `backdrop`, `logo`, `thumb`, `still`. Public, no token. `?w=` asks for a width (WebP when the Accept header names it). |

## 7. Open the session, report progress

The playback session is what the server counts as "watching": it holds the
resume position, the watch history, the stream limits of the account and the
administrator's Now Playing panel.

```http
POST /api/v1/playback/start
Authorization: Bearer <accessToken>
Content-Type: application/json

{"mediaItemId": "...", "deviceName": "Living room TV", "clientName": "My Player"}
```

The answer is the session; keep its `id`. `deviceName` and `clientName` are
what the administrator sees; the request's `playMethod` and `deviceId` fields
are not stored today. Then, while playing, every few seconds and on pause,
resume and seek:

```http
POST /api/v1/playback/progress
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-...", "positionMs": 754000, "isPaused": false}
```

Each report with a position above 0 saves it within a few seconds (the
server batches the writes): `GET /api/v1/playback/{mediaItemId}/progress`
reads it back (`positionMs`, `durationMs`, `percentComplete`, `played`).
Start the next playback at that position with `startSec` and a seek. An item
shorter than 5 minutes keeps no resume position, and a position past 90% of
the duration marks the item watched (`played: true`).

`GET /api/v1/playback/resume` is the "continue watching" list:
`{"items": [...], "progress": [...]}`, the media items and their positions.
An item appears there once its saved position reaches 3 minutes, and leaves
it when it is watched; below 3 minutes the position is kept for the item
itself but the list does not offer it.

`start` refuses with `RESOURCE_EXHAUSTED` (HTTP 429)
`errors.playback.max_streams_reached` or `errors.playback.max_devices_reached`
when the account or the profile has reached its limit. A session that stops
reporting is ended by the server after a while, so a player that crashed does
not hold a stream slot.

## 8. Stop

Send the last position as a progress report, then stop the session:

```http
POST /api/v1/playback/stop
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-..."}
```

`stop` ends the session; it does not save a position. The `positionMs` field
its request carries is not read today: the position kept is the last one
reported.

## Errors

| Status | When | What to do |
| --- | --- | --- |
| 401 | No credential, an expired session token, an unknown or expired stream token, a session token in a streaming URL. | Refresh the session, or mint a new stream token, and retry. |
| 403 `X-Evey-Error: profile_closed` | A kids profile outside its hours. | Show `next_open`; offer the profile picker or a parent's unlock. |
| 403 other | A stream token used on another media item, a profile of another account. | Mint a token for this item. |
| 404 | No such item, or one this profile may not see (no access to the library, parental settings). The server answers the same for the three on purpose. | Do not retry. |
| 410 `X-Evey-Error: stale_rendition` | A transcoded rendition (`stream_N.m3u8` and its segments) whose playback was reshaped since the master was read: a setting changed on the server, or the parameters of the URL no longer describe the same playback. | Ask `playback-info` and the master again, and reload the player at the current position. |
| 410 without `X-Evey-Error` | A playlist or segment of a copied rendition (`od_...`) whose file was replaced on disk since the master was read (its `src` parameter no longer names the file on disk). | The same: any 410 on an HLS or DASH URL means rebuild from `playback-info`. |
| 503 with `X-Evey-Error` | The server cannot serve now. `too_many_streams`, `calibrating`, `file_not_ready`, `cache_full`: retry after `Retry-After` seconds. `file_needs_remux`, `source_too_heavy`: no retry helps (the first needs the administrator to remux the file, the second a device that reads the source as is). | Key the message on the code; the body's `message` is technical English. |
| 503 without `X-Evey-Error` | The streaming rate limit. | Retry after `Retry-After`. |

On the streaming routes, error bodies are JSON (`{"message": "..."}`) sent
with `Content-Type: text/plain`: parse the body whatever the content type
says, and key on the status and `X-Evey-Error`. The gateway routes (sign-in,
profiles, library, playback session) answer errors in the gRPC status shape,
`{"code": ..., "message": ..., "details": [...]}`, with `message` translated
into the profile's language.

## A complete example

A shell session with `curl` and `jq`, from sign-in to stop. It plays the
first movie of the first library on a device that decodes H.264 and AAC and
opens MP4 files.

```sh
SERVER=https://media.example.com

# 1. Sign in
LOGIN=$(curl -s -X POST "$SERVER/api/v1/auth/login" \
  -H 'Content-Type: application/json' -H 'X-Persistent-Session: true' \
  -d '{"username":"alice","password":"secret"}')
ACCESS=$(echo "$LOGIN" | jq -r .accessToken)
REFRESH=$(echo "$LOGIN" | jq -r .refreshToken)
USER_ID=$(echo "$LOGIN" | jq -r .user.id)
AUTH="Authorization: Bearer $ACCESS"

# 2. Profiles (the default one is already active)
curl -s "$SERVER/api/v1/users/$USER_ID/profiles" -H "$AUTH" | jq '.profiles[] | {id, name, isKids, hasPin}'

# 3. A movie
LIB=$(curl -s "$SERVER/api/v1/libraries" -H "$AUTH" | jq -r '.libraries[0].id')
MEDIA=$(curl -s "$SERVER/api/v1/media?libraryId=$LIB&type=MEDIA_ITEM_TYPE_MOVIE" -H "$AUTH" | jq -r '.items[0].id')

# 4. The decision for this device
CAPS='videoCodecs=h264&audioCodecs=aac&containers=mp4&maxAudioChannels=2'
INFO=$(curl -s "$SERVER/api/v1/media/$MEDIA/playback-info?$CAPS" -H "$AUTH")
METHOD=$(echo "$INFO" | jq -r .play_method)

# 5. A stream token
TOKEN=$(curl -s -X POST "$SERVER/api/v1/media/$MEDIA/stream-token?purpose=native" -H "$AUTH" | jq -r .token)

# 6. The URL to hand to the player
if [ "$METHOD" = direct_play ]; then
  URL="$SERVER/api/v1/media/$MEDIA/stream?token=$TOKEN"
else
  URL="$SERVER/api/v1/media/$MEDIA/hls/master.m3u8?token=$TOKEN&$CAPS"
fi
echo "$URL"

# 7. Session and progress
SESSION=$(curl -s -X POST "$SERVER/api/v1/playback/start" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"mediaItemId\":\"$MEDIA\",\"deviceName\":\"Shell\",\"clientName\":\"example\"}" | jq -r .id)
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":60000,\"isPaused\":false}"

# 8. Last position, then stop
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":90000,\"isPaused\":true}"
curl -s -X POST "$SERVER/api/v1/playback/stop" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\"}"

# The server kept the position (written within a few seconds)
sleep 6
curl -s "$SERVER/api/v1/playback/$MEDIA/progress" -H "$AUTH" | jq '{positionMs, durationMs}'
```

## The rest of a complete client

The walkthrough plays one title. An app people use every day also signs in
without a keyboard, fills a home screen, keeps watch state, downloads for
offline, plays music and photos, and talks to the account's other devices.
The routes generated from the gRPC definitions are described in the
[Public API](public/README.md) files; the ones written by hand are described
here, because no OpenAPI file covers them.

### Signing in without a password

**Quick Connect** pairs a television with a device already signed in:

1. The television calls `POST /api/v1/auth/quick-connect/initiate?secretAware=true`
   (a query parameter, not a body; add `X-Persistent-Session: true` for a
   long session). The answer holds `code`, `secret` and `expiresAt`, two minutes
   later. It shows the last six characters of `code`, in capitals.
2. On the signed-in device, the user types them:
   `POST /api/v1/auth/quick-connect/authorize` with `{"code": "K7Q2MX"}`.
   A kids profile, or one under parental controls, is refused (403
   `errors.auth.profiles_need_non_kids`); an unknown or expired code answers
   404 `errors.user.invalid_expired_code`.
3. The television collects its tokens, sending the secret in the
   `X-Quick-Connect-Secret` header (or `?secret=`): either it polls
   `GET /api/v1/auth/quick-connect/{code}`, which answers
   `{"authorized": false}` until the approval, then once
   `{"authorized": true, "auth": {"accessToken": "...", "refreshToken": "..."}}`;
   or it opens the event stream `GET /api/v1/auth/quick-connect/{code}/events`,
   which sends one `data:` line, `{"event": "authorized", "accessToken": ...,
   "refreshToken": ...}`, `{"event": "expired"}` or `{"event": "error"}`.

The new session acts for the account's default profile. Sign-out is
`POST /api/v1/auth/logout` with `{"refreshToken": "..."}`, which ends that
device's session; `GET /api/v1/users/me` returns the signed-in user.

### The home screen

`GET /api/v1/feeds/config` lists the rails the profile shows, with
`feedType`, `enabled`, `displayOrder` and `maxItems` (the administrator's
defaults merged with the profile's choices). Several rails have a route of
their own under `/api/v1/feeds/` (`recently-added`, `recommended`,
`similar/{mediaItemId}`, `resume-playback`, `next-episode`), answering
`{"items": [...]}`; the others (`most_popular`, `collections`, `library:<id>`,
`plugin:<id>`) have none there. The
"continue watching" rail of the first-party apps is
`GET /api/v1/playback/resume` ([step 7](#7-open-the-session-report-progress)),
which also carries the next episode of a series in progress;
`GET /api/v1/playback/next-up` is retired and answers an empty list. The Play
button of a series asks `GET /api/v1/playback/series/{seriesId}/play-target`:
the last episode played if it is unfinished, else the next one, else the
first.

### Browsing and watch state

All in the OpenAPI files: search (`GET /api/v1/media/search`), filters
(`GET /api/v1/media/filter`, with `/libraries/{id}/filter-facets` and
`/libraries/{id}/genres` for the values a library holds), a series with its
seasons (`GET /api/v1/media/{id}/series-aggregate`), people, collections,
favorites, thumbs up and down (`/media/{id}/rate`), playlists and media
requests. Watch state: `POST /api/v1/playback/{mediaItemId}/watched` and
`/unwatched`, the history at `GET /api/v1/playback/history`, and
`DELETE /api/v1/playback/history`, which erases all of the profile's progress.
`GET /api/v1/playback-settings` gives the lengths of the skip buttons the
administrator chose (`skipForwardSeconds`, `skipBackwardSeconds`).

### Subtitles from a provider

A viewer can fetch a subtitle from the server's subtitle provider and add it
to a title, for everyone who watches it:

- `GET /api/v1/media/{id}/subtitles/search?language=fr`:
  `{"results": [{"fileId", "fileName", "language", "format", "rating"}]}`;
- `POST /api/v1/media/{id}/subtitles/download` with
  `{"fileId": 123, "language": "fr", "format": "srt"}`: 201 with the stored
  subtitle;
- `GET /api/v1/media/{id}/subtitles`: the subtitles added this way.

Removing one (`DELETE /api/v1/media/{id}/subtitles/{subtitleId}`) is for the
administrator.

### Offline downloads

Every route below takes the stream token of the item (step 5) and refuses the
token of a watch-together guest.

- **The file as it is:** `GET /api/v1/media/{id}/download?token=...`, with
  byte ranges.
- **A copy whose audio the device can play** (video and subtitles copied,
  audio re-encoded to stereo AAC):
  `POST /api/v1/media/{id}/compat-download?renderable=aac,mp3` starts it
  and answers `{"status", "error", "permille"}`. `status` is `unnecessary`
  (the file already has an audio track among `renderable`), `preparing` (202),
  `ready`, `failed` or `absent`. Poll
  `GET /api/v1/media/{id}/compat-download/status`, then download
  `GET /api/v1/media/{id}/compat-download` (409 with the status while not
  ready).
- **A lighter 720p copy, in slices:**
  `GET /api/v1/media/{id}/reduced-download/plan` says, without starting
  anything, whether a copy is worth it (`available`), whether the server
  recommends it (`offer`), its `estimatedBytes` and its number of `slices`
  of `sliceSec` seconds. `POST /api/v1/media/{id}/reduced-download` starts it;
  the status adds `slicesReady`, `slices` and `durationMs`, and `status` may
  also be `interrupted` (POST again to resume). Fetch
  `GET .../reduced-download/slice/{n}` in order: 409 means not produced yet,
  410 already released, and fetching slice n releases the slices before it.
  The slices are Matroska files to join in order on the device; the joined
  file's duration must be set to `durationMs`. `DELETE .../reduced-download`
  frees the server when done.

These two copies exist only on a server that can produce them; otherwise the
routes answer 404, which means "do not offer". Collections, playlists, tracks
and albums download with a token of their own:
`POST /api/v1/download-token/{id}` returns `{"token": "..."}`, valid for that
id only, then `GET /api/v1/collections/{id}/download?token=...` (or
`/playlists/{id}/download`, `/music/tracks/{id}/download`,
`/music/albums/download?libraryId=...&albumId=...`, the token minted for the
`albumId`).

### Music and photos

The lists are in `music.swagger.json` and `photo.swagger.json`. A track plays
as a file, with byte ranges: `GET /api/v1/music/tracks/{id}/stream`. Because
audio players and image views often cannot set a header, a few routes accept
the session token as `?token=`, for GET only: the track stream, the track and
album art, `GET /api/v1/photos/{id}/serve` (`?w=` for a width, `?fmt=webp`),
the profile avatar, the media artwork and `GET /api/v1/media/{id}/snapshot`.
Every other route refuses a session token in the URL.

`POST /api/v1/music/tracks/{id}/played` counts a play for the profile. While
a track plays, `POST /api/v1/music/nowplaying` every ten seconds or so, with
`{"sessionId", "trackId", "deviceName", "positionMs", "isPaused"}` (and
`"stopped": true` at the end), shows it in the administrator's Now Playing
panel; the answer's `remoteCommand` (`pause`, `stop`, ...) is an order from
that panel. `GET /api/v1/music/nowplaying/{sessionId}/command` waits up to 25
seconds for one.

### Profiles

Profiles are created, edited and deleted through `user.swagger.json`. The
avatar is uploaded as `multipart/form-data`, field `avatar`, an image of at
most 5 MB: `POST /api/v1/profiles/{profileId}/avatar`. The parental settings
of a profile are at `GET` and `PUT /api/v1/profiles/{id}/parental`, its hours
at `PUT /api/v1/profiles/{id}/schedule`.

### Notifications

The in-app list, its unread count and the per-profile settings are in
`notification.swagger.json`. The server does not stream them: poll
`GET /api/v1/notifications/unread-count`. To be notified while the app is
closed, subscribe the device to [Web Push](web-push.md).

### Watch together

A room is created and joined through `syncplay.swagger.json`
(`POST /api/v1/syncplay/rooms`, `POST /api/v1/syncplay/join` with the room
code). Someone without an account joins with
`POST /api/v1/syncplay/join-code` and `{"code": "..."}`, which answers
`{"token", "roomId", "mediaId", "mediaType", "code"}`: `token` is a stream
token for that title only, for video rooms only (409 for a music room), that
cannot download.

Playback is kept together over a WebSocket,
`/api/v1/syncplay/rooms/{roomId}/ws`. The token goes in
`Authorization: Bearer` or, where a WebSocket cannot set headers, as the
subprotocol `Bearer.<token>`: the session token of a member who joined the
room, or the guest's token. Messages are JSON, at most 8 KiB.

- The server sends first `{"type": "state", "playing", "positionMs"}` (the
  live position), then `member_joined`, `member_left`, `host_changed` and the
  commands of the others.
- `play`, `pause` and `seek` (with `positionMs`) are obeyed from the host
  only. Any member may send `resync` with its position, which puts the whole
  room there and playing, or `catch_up`, which answers `state` to the asker
  alone. `next`, `prev` and `setIndex` (`trackIndex`) move the queue of a
  music room, from the host.
- Send `{"type": "ping"}` regularly: a client that pings is dropped after 90
  seconds of silence, one that never does after 5 minutes.

### Remote control between devices

Each app of the account can hold a WebSocket at `/api/v1/devices/ws` (same
token rules) to receive commands from the account's other devices. Its first
frame, within 10 seconds:

```json
{"type": "register", "deviceId": "a stable id per install", "name": "Living room TV", "deviceType": "tv"}
```

`deviceType` is `tv`, `mobile` or `web`; `"listenOnly": true` registers a
device that hears setting changes but is never offered as a target. The device
then receives `{"type": "loadAndPlay", "mediaId", "positionMs"}`, `play`,
`pause`, `seek` (`positionMs`), and `{"type": "settingsChanged", "scope":
"profile" | "homeLayout", "profileId"}` when a setting stored on the server
changed elsewhere. The server closes a socket silent for 120 seconds; the
first-party apps send `{"type": "ping"}` every 45 seconds or so. An account
holds at most 50 devices.

To drive one: `GET /api/v1/devices` lists the targets connected now
(`{"devices": [{"id", "name", "type", "connectedAt"}]}`), and
`POST /api/v1/devices/{id}/command` sends one of the commands above (404 when
that device is no longer connected).

`POST /api/v1/presence/heartbeat` while the app is in the foreground shows
the user as online in the administrator's panel.

## What this API does not cover yet

Signing in through the server's single sign-on (OpenID Connect) returns to the
first-party apps' own address (`evey://oidc-callback`): a third-party app
cannot complete it, and signs in with a password or Quick Connect. The
over-the-air updates under `/api/v1/client-updates/` serve the first-party
apps only.

<!-- sources
login, refresh, profile switch, PIN proof: internal/app/user/auth.go - RefreshToken ; internal/adapters/driving/http/auth_handler.go - verifyPIN, writePINResult ; proto/evey/v1/user.proto - RefreshTokenRequest
persistent session: cmd/evey/gateway.go - gatewayHeaderMatcher ; internal/adapters/driving/grpcapi/user_handler.go - refreshTTLOverride ; internal/config/config.go - EVEY_JWT_ACCESS_TTL, EVEY_JWT_REFRESH_TTL, EVEY_JWT_REFRESH_LONG_TTL
opening hours: internal/adapters/driving/http/profile_closed.go - allowedWhileClosed, gateProfile, WriteProfileClosed ; internal/adapters/driving/http/schedule_handler.go ; internal/domain/user/schedule.go - OverrideUntil
track numbering: internal/adapters/driving/http/transcode_vod_fingerprint.go - explicitAudioTrack ; internal/app/transcoding/source_facts.go - SourceSubtitleCodec ; internal/adapters/driving/http/subtitle_handler.go
capabilities: internal/adapters/driving/http/client_capabilities.go - parseClientCapabilities ; internal/domain/transcoding/playback_decision.go - DefaultWebProfile ; internal/app/transcoding/decision.go - checkContainer
playback-info: internal/adapters/driving/http/transcode_handler.go - playbackInfoDTO ; docs/adr/0030-one-plan-one-decision.md
stream token: internal/adapters/driving/http/stream_token_handler.go ; internal/app/media/stream_token_store.go ; internal/adapters/driving/http/helpers.go - tokenRedactMiddlewareFn, jwtQueryRoutes
HLS dispatch, stale rendition: internal/adapters/driving/http/transcode_handler_vod.go - serveHTTP, refuseStaleFP
shed codes: internal/adapters/driving/http/transcode_vod_admission.go - writeShed ; internal/pkg/ratelimit/limiter.go - RefuseStreaming
session: internal/adapters/driving/grpcapi/playback_handler.go - StartStream, StopStream ; internal/app/playback/command_service.go - StopStream, EndStaleSessions, reportProgress, MinAutoResumeDurationMs ; internal/domain/playback/model.go - MinResumeRailPosition ; internal/adapters/driven/postgres/watch_progress_repo.go - GetResumeItems ; internal/app/playback/watch_progress_buffer.go
closed profile on the gateway: internal/adapters/driving/grpcapi/interceptors/profile_hours.go
quick connect: internal/adapters/driving/grpcapi/user_handler_quickconnect.go ; internal/adapters/driving/http/quickconnect_sse.go ; internal/adapters/driven/postgres/quick_connect_repo.go - GetByShortCode
home rails: internal/adapters/driving/grpcapi/feed_handler.go ; internal/adapters/driving/grpcapi/playback_handler.go - GetNextUp ; proto/evey/v1/playback.proto - GetSeriesPlayTarget
provider subtitles: internal/adapters/driving/http/subtitle_handler.go
offline: internal/adapters/driving/http/compat_download_handler.go ; internal/adapters/driving/http/reduced_download_handler.go ; internal/adapters/driving/http/download_token.go ; internal/pkg/reduceddl/reduceddl.go
session token in the URL: internal/adapters/driving/http/helpers.go - jwtQueryRoutes
music: internal/adapters/driving/http/music_handler.go ; avatar: internal/adapters/driving/http/avatar_handler.go
watch together: internal/adapters/driving/http/syncplay_handler.go - syncplayJoinByCodeHandler, extractWSToken ; internal/app/syncplay/hub.go - HandleCommand, ConnectMember
remote control: internal/adapters/driving/http/devices_handler.go ; internal/app/syncplay/device_registry.go ; internal/domain/syncplay/device.go ; frontend/packages/client/src/lib/deviceRegistrationCore.ts - PING_INTERVAL_MS
sso app flow: internal/adapters/driving/http/oidc_app_flow.go - oidcAppRedirect
play method vs track decisions: internal/app/transcoding/decision.go - applySiblingAudioUndecodable
410 on the packaged path: internal/adapters/driving/http/transcode_ondemand.go
spec conformance: internal/contractguard/streaming_spec_test.go
-->
