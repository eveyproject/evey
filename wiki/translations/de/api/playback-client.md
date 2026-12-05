---
source_sha: 949637a94314890c65667ac6d43d7cfbebb240e912e62304559100227afcfd85
reviewed: true
---
# Einen Wiedergabe-Client schreiben { #writing-a-playback-client }

Diese Seite ist für alle, die eine App schreiben, die Medien von einem
Evey-Server abspielt, ohne den Code des Servers zu lesen: eine App für Telefon
oder Fernseher, ein Client, der mit mehreren Servern spricht, ein Skript. Sie
folgt einer Wiedergabe in der Reihenfolge der Aufrufe und listet danach die
Fehler auf, die ein Client behandeln muss.

Zwei Gruppen von OpenAPI-Dateien beschreiben die Aufrufe:

- die Dateien der [Öffentlichen API](public/README.md), erzeugt aus den
  gRPC-Definitionen des Servers: Anmeldung, Profile, Bibliothek und die
  Wiedergabesitzung (`/api/v1/playback/...`);
- [streaming.swagger.json](public/streaming.swagger.json), von Hand
  geschrieben, für die Routen, die ein Player direkt lädt: die
  Wiedergabeentscheidung, die Datei, die HLS- und DASH-Manifeste und ihre
  Segmente, Untertitel, Trickplay, Bilder, Intro-Segmente und die Prüfungen,
  die ein Kinderprofil durchläuft.

Beide folgen derselben Stabilitätsregel: Eine Route oder ein Parameter wird
nie an Ort und Stelle entfernt oder umbenannt; beides wird als veraltet markiert
und mindestens zwei Serverversionen lang behalten
([ADR-0004](https://github.com/eveyproject/evey/blob/master/docs/adr/0004-proto-deprecation-strategy.md),
[ADR-0032](https://github.com/eveyproject/evey/blob/master/docs/adr/0032-streaming-routes-are-public-api.md)). Ein Test im
Repository schlägt fehl, sobald die von Hand geschriebene Datei nicht mehr zu
den Routen und Parametern passt, die der Server liest.

## Der Ablauf { #the-walkthrough }

1. Anmelden, ein Sitzungstoken und ein Erneuerungstoken erhalten.
2. Das Profil wählen: die Profile des Kontos auflisten, per Erneuerung
   wechseln.
3. Das abzuspielende Medium in der Bibliothek finden.
4. `playback-info` mit den Fähigkeiten des Geräts fragen, was ihm geliefert
   wird.
5. Ein Stream-Token für dieses Medium ausstellen.
6. Die URL öffnen, auf die die Entscheidung zeigt: die Datei (`/stream`) oder
   den HLS-Master (`/hls/master.m3u8`).
7. Eine Wiedergabesitzung öffnen, während der Wiedergabe die Position melden.
8. Die letzte Position melden, dann die Sitzung beenden.

Jede Anfrage unten geht an die Adresse des Servers, zum Beispiel
`https://media.example.com`. JSON-Feldnamen sind in Anfragen und Antworten
der Gateway-Routen in camelCase (`accessToken`, `mediaItemId`); die Antwort
von `playback-info` ist in snake_case (`play_method`), wie die Spezifikation
sagt.

## 1. Anmelden { #1-sign-in }

```http
POST /api/v1/auth/login
Content-Type: application/json
X-Persistent-Session: true

{"username": "alice", "password": "..."}
```

Die Antwort enthält `accessToken` (das Sitzungstoken), `refreshToken` und
`user` (mit `user.id`). Senden Sie das Sitzungstoken bei jedem Aufruf als
`Authorization: Bearer <accessToken>`.

Das Sitzungstoken ist kurzlebig (15 Minuten, sofern der Administrator
`EVEY_JWT_ACCESS_TTL` nicht geändert hat). Holen Sie vor dem Ablauf oder bei
einem 401 ein neues Paar:

```http
POST /api/v1/auth/refresh
Content-Type: application/json
X-Persistent-Session: true

{"refreshToken": "..."}
```

Das Erneuerungstoken wechselt: Behalten Sie das, das jede Antwort liefert, und
vergessen Sie das vorherige. `X-Persistent-Session: true` verlangt das
langlebige Erneuerungstoken, das eine Geräte-App aufbewahrt (180 Tage, sofern
`EVEY_JWT_REFRESH_LONG_TTL` nicht geändert wurde); ohne diesen Header gilt es
7 Tage. Ein Fernseher ohne Tastatur kann sich stattdessen mit Quick Connect
anmelden (`/api/v1/auth/quick-connect/...` in `user.swagger.json`).

Ein Sitzungstoken ist ein JWT. Sein Inhalt sagt, für welches Profil es gilt
(`profile_id`) und wann es abläuft (`exp`); ein Client darf das lesen, muss es
aber nie.

## 2. Das Profil wählen { #2-pick-the-profile }

Die Anmeldung aktiviert das Standardprofil des Kontos. Listen Sie die Profile
auf, um eine Auswahl anzubieten:

```http
GET /api/v1/users/{userId}/profiles
Authorization: Bearer <accessToken>
```

Jedes Profil sagt, ob es ein Kinderprofil ist (`isKids`) und ob es eine PIN
hat (`hasPin`). Zum Wechseln erneuern Sie mit der ID des Profils:

```http
POST /api/v1/auth/refresh
Content-Type: application/json

{"refreshToken": "...", "profileId": "prf-..."}
```

Das neue Sitzungstoken handelt für dieses Profil: Was die Bibliothek
auflistet, was abgespielt werden darf und wo der Fortschritt gespeichert wird,
richtet sich danach.

**Ein eingeschränktes Profil zu verlassen, verlangt eine PIN.** Der Wechsel
von einem Kinderprofil (oder einem Profil mit Jugendschutz und PIN) zu einem
weniger eingeschränkten wird mit 403 und der Meldung *Parental PIN required to
switch to this profile* abgelehnt, solange die Anfrage keinen Nachweis trägt.
Fragen Sie nach der PIN des Zielprofils, dann:

```http
POST /api/v1/profiles/{targetProfileId}/parental/verify-pin
Authorization: Bearer <accessToken>
Content-Type: application/json

{"pin": "1234"}
```

Die Antwort ist `{"valid": false}` oder `{"valid": true, "pinToken": "..."}`.
Wiederholen Sie die Erneuerung mit `"pinToken": "..."` neben `profileId`. Der
Nachweis ist kurzlebig: Verwenden Sie ihn sofort. Falsche PINs werden pro
Profil gedrosselt; über der Grenze lautet die Antwort 429
`errors.auth.too_many_attempts`. Der Wechsel in ein Kinderprofil braucht keine
PIN.

Der Wechsel zu einem eingeschränkten Profil widerruft außerdem die vorher
ausgestellten Stream-Tokens: Eine URL, die einem Player unter dem vorherigen
Profil übergeben wurde, funktioniert nicht mehr. Stellen Sie neue aus
(Schritt 5).

**Nutzungszeiten.** Ein Kinderprofil kann Nutzungszeiten haben. Der Wechsel zu
ihm funktioniert jederzeit; außerhalb seiner Zeiten antworten die Aufrufe für
dieses Profil dann mit 403 und diesem Inhalt (`message` ist auf den
Gateway-Routen in die Sprache des Profils übersetzt), und die Wiedergaberouten
fügen den Header `X-Evey-Error: profile_closed` hinzu. Richten Sie sich nach
`reason: PROFILE_CLOSED`, das in beiden Fällen vorhanden ist:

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

Einige Aufrufe antworten weiterhin, während das Profil geschlossen ist: die
Erneuerung (um zu einem anderen Profil zu wechseln), die Abmeldung, der
aktuelle Benutzer (`GET /api/v1/users/me`) und die Profilliste, die Avatare,
`verify-pin`, `GET /api/v1/profiles/{id}/schedule` (die Zeiten,
`access.open`, `access.nextOpen`) und
`POST /api/v1/profiles/{id}/schedule/unlock` mit `{"pin": "..."}` (jede PIN
eines Erwachsenenprofils des Kontos öffnet es, bis der nächste Zeitraum seines
Plans beginnt). Ein Client kann so anzeigen, wann das Profil wieder öffnet,
einen Elternteil es öffnen lassen oder zur Profilauswahl zurückkehren. Eine
Antwort, die gerade geschrieben wird, wenn die Zeit endet (ein Film, der als
ein langer Bereich gelesen wird), wird in diesem Moment abgebrochen.

## 3. Das Medium finden { #3-find-the-media-item }

Die Bibliotheksaufrufe stehen in `library.swagger.json`. Die, die ein Player
braucht:

- `GET /api/v1/libraries`: die Bibliotheken (`libraries[].id`, `type`
  `LIBRARY_TYPE_MOVIES` oder `LIBRARY_TYPE_SHOWS` für Video);
- `GET /api/v1/media?libraryId=...&type=MEDIA_ITEM_TYPE_MOVIE`: die Filme
  einer Bibliothek (`items[]`); `type=MEDIA_ITEM_TYPE_SERIES` für die Serien;
- `GET /api/v1/media?parentId=<Serien-ID>`: ihre Staffeln
  (`MEDIA_ITEM_TYPE_SEASON`), und `parentId=<Staffel-ID>`: ihre Folgen
  (`MEDIA_ITEM_TYPE_EPISODE`).

Ohne `type` und `parentId` mischt die Liste alle Arten von Einträgen. Ein
abspielbarer Eintrag ist ein Film oder eine Folge; seine `id` ist die
Medien-ID, die die nächsten Schritte verwenden.

`GET /api/v1/media/{id}` liefert den Eintrag mit seinen `streams`. Ein Client,
der eine Auswahl an Audio- oder Untertitelspuren anbietet, nummeriert sie
**innerhalb ihrer Art**, in der Reihenfolge, in der der Eintrag sie auflistet,
ab 0: Der erste Audiostream ist Audiospur 0, unabhängig von seinem `index` in
der Datei. Das ist die Nummerierung von `audioTrack`, `subtitleTrack` und
`/subtitle/{track}` unten.

## 4. Fragen, was geliefert wird { #4-ask-what-will-be-served }

```http
GET /api/v1/media/{id}/playback-info?videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
Authorization: Bearer <accessToken>
```

Die Parameter beschreiben das Gerät. Fehlt einer, gilt, was ein gängiger
Browser abspielt, was selten zu einer nativen App passt: Geben Sie sie an.

| Parameter | Bedeutung |
| --- | --- |
| `videoCodecs` | Videocodecs, die der Decoder annimmt: `h264`, `hevc`, `vp9`, `av1`. |
| `audioCodecs` | Audiocodecs, die das Gerät dekodiert: `aac`, `mp3`, `opus`, `flac`, `ac3`, `eac3`, `dts`, `truehd`. |
| `containers` | Container, die der Player als Datei öffnet. Eine Matroska-Datei wird nur einem Client unverändert übergeben, der `mkv` angibt. |
| `pixelFormats` | Pixelformate, die die Decoder annehmen (`yuv420p`, `yuv420p10`, `hevc:yuv420p10`). |
| `hdr` | `1`, wenn der Bildschirm HDR10 oder HLG darstellt; sonst wird eine HDR-Quelle auf SDR umgerechnet. |
| `dv` | `1`, wenn der Bildschirm auch Dolby Vision darstellt und das Gerät einen Stream im Profil 8 abspielt. Wird nur neben `hdr` gelesen: Eine zweischichtige Spur im Profil 7 wird dann in Profil 8.1 umgewandelt ausgeliefert, statt nur als ihre HDR10-Basisschicht. |
| `maxAudioChannels` | Kanäle des Audioausgangs (2 für einen Stereo-Fernseher). |
| `maxHeight`, `maxWidth` | Obergrenze des Decoders oder die vom Zuschauer gewählte Qualität. |
| `maxH264Level`, `maxH264Height` | Grenzen des H.264-Decoders, wenn sie niedriger als der Rest sind. |
| `maxBitrate` | Eine Obergrenze, die sich der Client selbst setzt, in kbit/s. |
| `networkType` | `cellular` wendet die Mobilfunk-Obergrenze des Profils an. |
| `fmp4AudioPassthrough` | `mp3`, wenn der Player MP3 in fragmentiertem MP4 annimmt. |
| `audioTrack` | Die abzuspielende Audiospur. Fehlt er: die, die die Sprachen des Profils wählen. |
| `subtitleTrack` | Die eingeschaltete Untertitelspur. Nur ein Bilduntertitel ändert die Entscheidung: Er wird ins Bild eingebrannt. |

Die Antwort:

```json
{
  "play_method": "direct_stream",
  "video_decision": "copy",
  "audio_decision": "copy",
  "subtitle_decision": "external",
  "transcode_reasons": ["container_incompatible"]
}
```

`play_method` bestimmt die URL von Schritt 6: `direct_play` heißt, das Gerät
liest die Datei unverändert, öffnen Sie `/stream`; jeder andere Wert
(`direct_stream`, `transcode`) heißt, der Server baut den Stream, öffnen Sie
den HLS-Master.

Was mit Bild und Ton geschieht, steht in `video_decision` und
`audio_decision`: `copy` (die Spur wird so gesendet, wie sie in der Datei ist,
in Segmente neu verpackt) oder `transcode` (neu kodiert; `video_codec`,
`audio_codec`, `max_height`, `max_audio_channels` sagen, in welches Format).
`play_method: transcode` kann mit zwei `copy`-Entscheidungen kommen: Der Grund
betrifft dann die Datei, nicht die Spuren, zum Beispiel
`sibling_audio_undecodable` (eine andere Audiospur der Datei kann das Gerät
nicht dekodieren, also wird die Datei nicht als Ganzes übergeben).
`transcode_reasons` erklärt die Wahl, für Anzeige oder Protokolle; neue Gründe
können hinzukommen. Die Entscheidung ist die, die der Master trifft: Mit
denselben Parametern liefert der Master, was diese Antwort beschreibt. Wie der
Server dazu kommt, erklärt
[Wie die Wiedergabe entschieden wird](../playback/how-playback-is-decided.md).

## 5. Ein Stream-Token ausstellen { #5-mint-a-stream-token }

Ein Player lädt die Medien-URLs selbst, oft ohne Möglichkeit, einen Header
hinzuzufügen. Geben Sie ihm ein Stream-Token statt des Sitzungstokens:

```http
POST /api/v1/media/{id}/stream-token?purpose=native
Authorization: Bearer <accessToken>
```

```json
{"token": "1dd3966e-...", "mediaId": "..."}
```

Das Token öffnet die Wiedergaberouten dieses Mediums, für dieses Profil, und
sonst nichts. Seine Lebensdauer gleitet: Jede Anfrage damit verlängert sie.
`purpose=native` gibt ihm die längere Lebensdauer, die ein nativer Player
braucht, um eine lange Pause zu überstehen; ohne das hält das Token zwischen
zwei Anfragen einige Minuten, was zu einem Player passt, der ständig lädt. Ein
Sitzungstoken in einer URL (`?token=<JWT>`) wird auf den Wiedergaberouten
abgelehnt: Nur ein Stream-Token darf in der URL stehen.

Das Stream-Token funktioniert auf drei Arten: `?token=` in der URL,
`Authorization: Bearer <Stream-Token>` oder das Cookie `evey_hls`, das der
Server auf die HLS-Antworten dieses Mediums setzt.

## 6. Den Stream öffnen { #6-open-the-stream }

**Direkte Wiedergabe:**

```
GET /api/v1/media/{id}/stream?token=<Stream-Token>
```

Die Datei, wie sie auf der Festplatte liegt, mit Bytebereichen
(`Range: bytes=0-` antwortet 206). Öffnen Sie sie nur bei `direct_play`: Bei
jeder anderen Methode kann das Gerät diese Datei nicht lesen.

**HLS** (`direct_stream` und `transcode`), mit denselben Fähigkeitsparametern
wie in Schritt 4:

```
GET /api/v1/media/{id}/hls/master.m3u8?token=<Stream-Token>&videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
```

Übergeben Sie diese URL dem Player (AVPlayer, ExoPlayer/Media3, hls.js). Alles,
worauf der Master verweist (Varianten-Playlists, Audio-Renditions,
Untertitel-Renditions, Segmente, Schlüssel), ist eine relative URI, die schon
trägt, was der Server braucht, das Token eingeschlossen: Lösen Sie sie gegen
die URL des Masters auf und fordern Sie sie unverändert an, bauen Sie sie nie
neu. Segmente sind fragmentiertes MP4 (CMAF). Jede Audiospur des Mediums ist
eine Audio-Rendition des Masters (`EXT-X-MEDIA TYPE=AUDIO`, mit ihrer Sprache),
jeder Textuntertitel eine WebVTT-Rendition (`TYPE=SUBTITLES`,
`X-EVEY-TRACK` = ihre Untertitelspurnummer): Ein Player wechselt sie ohne
neuen Master. `audioTrack` wählt nur die Standardspur.

**DASH:** Dieselbe Route mit `manifest.mpd` statt `master.m3u8` liefert eine
MPD über dieselben Segmente. Die Untertitel-URIs der MPD tragen das Token
nicht: Ein DASH-Player muss das Cookie `evey_hls` behalten, das die Antwort
des Manifests setzt, oder das Stream-Token als `Authorization: Bearer` senden.

Optionale Parameter des Masters: `startSec` (wo die Wiedergabe beginnt, damit
der Server diese Segmente zuerst vorbereitet; das Manifest beginnt trotzdem
bei 0 und der Player springt), `screenHeight` (keine Rendition höher als der
Bildschirm), `audioOffsetMs` (eine vom Zuschauer gewünschte Tonverschiebung,
positiv = später), `gapless=1` bei einer Folge (ein Master, der die nächsten
Folgen verkettet, wenn der Server es kann). Die Spezifikation listet die
Parameter, die der Server in die URIs schreibt, die er ausgibt (`fp`, `vd`,
`src`, ...): Ein Client setzt sie nie.

**Untertitel außerhalb von HLS.** Für die direkte Wiedergabe holen Sie eine
Textspur als WebVTT:

```
GET /api/v1/media/{id}/subtitle/{track}?token=<Stream-Token>
```

`{track}` ist die Untertitelspurnummer. Eine Bildspur (PGS, VobSub, DVB)
antwortet in `application/vnd.evey.pgs`, dekodierte Bilder in einem
Evey-eigenen Container, dessen Aufbau nicht Teil dieser API ist; ein Client
sendet stattdessen `subtitleTrack` an `playback-info` und den Master und
spielt den HLS-Stream ab, in den der Server den Untertitel zeichnet.

**Rund um den Player**, alle mit demselben Token:

| Route | Wofür |
| --- | --- |
| `GET /api/v1/media/{id}/segments` | Bereiche für Intro, Rückblick, Abspann und Vorschau (`startMs`, `endMs`) für eine Überspringen-Taste; `introAutoSkip` sagt, ob der Server die Clients bittet, von selbst zu überspringen. |
| `GET /api/v1/media/{id}/chapters` | Kapiteltitel und -zeiten. |
| `GET /api/v1/media/{id}/trickplay` | Vorschaubilder der Zeitleiste: ein WebVTT-Index, dessen Einträge auf Kacheln von Sprite-Bildern zeigen (`...#xywh=x,y,w,h`), URLs fertig zum Laden. Leer, solange es keine gibt. |
| `GET /api/v1/media/{id}/artwork/{artType}` | `poster`, `backdrop`, `logo`, `thumb`, `still`. Öffentlich, ohne Token. `?w=` fordert eine Breite an (WebP, wenn der Accept-Header es nennt). |

## 7. Die Sitzung öffnen, den Fortschritt melden { #7-open-the-session-report-progress }

Die Wiedergabesitzung ist das, was der Server als „schaut gerade“ zählt: Sie
hält die Fortsetzungsposition, den Verlauf, die Stream-Grenzen des Kontos und
die Übersicht laufender Wiedergaben des Administrators.

```http
POST /api/v1/playback/start
Authorization: Bearer <accessToken>
Content-Type: application/json

{"mediaItemId": "...", "deviceName": "Living room TV", "clientName": "My Player"}
```

Die Antwort ist die Sitzung; behalten Sie ihre `id`. `deviceName` und
`clientName` sieht der Administrator; die Felder `playMethod` und `deviceId`
der Anfrage werden derzeit nicht gespeichert. Dann, während der Wiedergabe,
alle paar Sekunden sowie bei Pause, Fortsetzen und Springen:

```http
POST /api/v1/playback/progress
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-...", "positionMs": 754000, "isPaused": false}
```

Jede Meldung mit einer Position über 0 speichert sie innerhalb weniger
Sekunden (der Server bündelt die Schreibvorgänge):
`GET /api/v1/playback/{mediaItemId}/progress` liest sie zurück (`positionMs`,
`durationMs`, `percentComplete`, `played`). Beginnen Sie die nächste
Wiedergabe an dieser Position mit `startSec` und einem Sprung. Ein Eintrag
kürzer als 5 Minuten behält keine Fortsetzungsposition, und eine Position
jenseits von 90 % der Dauer markiert den Eintrag als gesehen (`played: true`).

`GET /api/v1/playback/resume` ist die Liste „Weiterschauen“:
`{"items": [...], "progress": [...]}`, die Medien und ihre Positionen. Ein
Eintrag erscheint dort, sobald seine gespeicherte Position 3 Minuten erreicht,
und verschwindet, wenn er gesehen ist; unter 3 Minuten wird die Position für
den Eintrag selbst behalten, aber die Liste bietet ihn nicht an.

`start` lehnt mit `RESOURCE_EXHAUSTED` (HTTP 429)
`errors.playback.max_streams_reached` oder `errors.playback.max_devices_reached`
ab, wenn das Konto oder das Profil seine Grenze erreicht hat. Eine Sitzung,
die nichts mehr meldet, beendet der Server nach einer Weile: Ein abgestürzter
Player belegt keinen Stream-Platz.

## 8. Beenden { #8-stop }

Senden Sie die letzte Position als Fortschrittsmeldung, dann beenden Sie die
Sitzung:

```http
POST /api/v1/playback/stop
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-..."}
```

`stop` beendet die Sitzung; es speichert keine Position. Das Feld
`positionMs` seiner Anfrage wird derzeit nicht gelesen: Die behaltene Position
ist die zuletzt gemeldete.

## Fehler { #errors }

| Status | Wann | Was tun |
| --- | --- | --- |
| 401 | Keine Zugangsdaten, ein abgelaufenes Sitzungstoken, ein unbekanntes oder abgelaufenes Stream-Token, ein Sitzungstoken in einer Wiedergabe-URL. | Die Sitzung erneuern oder ein neues Stream-Token ausstellen und erneut versuchen. |
| 403 `X-Evey-Error: profile_closed` | Ein Kinderprofil außerhalb seiner Zeiten. | `next_open` anzeigen; die Profilauswahl oder das Öffnen durch einen Elternteil anbieten. |
| 403 sonst | Ein Stream-Token für ein anderes Medium, ein Profil eines anderen Kontos. | Ein Token für dieses Medium ausstellen. |
| 404 | Kein solcher Eintrag oder einer, den dieses Profil nicht sehen darf (kein Zugriff auf die Bibliothek, Jugendschutz). Der Server antwortet absichtlich in allen drei Fällen gleich. | Nicht erneut versuchen. |
| 410 `X-Evey-Error: stale_rendition` | Eine transkodierte Rendition (`stream_N.m3u8` und ihre Segmente), deren Wiedergabe seit dem Lesen des Masters umgestaltet wurde: Eine Einstellung hat sich auf dem Server geändert, oder die Parameter der URL beschreiben nicht mehr dieselbe Wiedergabe. | `playback-info` und den Master erneut abfragen und den Player an der aktuellen Position neu laden. |
| 410 ohne `X-Evey-Error` | Eine Playlist oder ein Segment einer kopierten Rendition (`od_...`), deren Datei seit dem Lesen des Masters auf der Festplatte ersetzt wurde (ihr Parameter `src` benennt die Datei auf der Festplatte nicht mehr). | Dasselbe: Jedes 410 auf einer HLS- oder DASH-URL heißt, ab `playback-info` neu aufbauen. |
| 503 mit `X-Evey-Error` | Der Server kann gerade nicht liefern. `too_many_streams`, `calibrating`, `file_not_ready`, `cache_full`: nach `Retry-After` Sekunden erneut versuchen. `file_needs_remux`, `source_too_heavy`: Erneutes Versuchen hilft nicht (das erste verlangt, dass der Administrator die Datei neu muxt, das zweite ein Gerät, das die Quelle unverändert liest). | Die Meldung nach dem Code wählen; die `message` des Inhalts ist technisches Englisch. |
| 503 ohne `X-Evey-Error` | Die Ratenbegrenzung der Wiedergabeanfragen. | Nach `Retry-After` erneut versuchen. |

Auf den Wiedergaberouten sind Fehlerinhalte JSON (`{"message": "..."}`),
gesendet mit `Content-Type: text/plain`: Lesen Sie den Inhalt unabhängig vom
angegebenen Typ und richten Sie sich nach dem Status und `X-Evey-Error`. Die
Gateway-Routen (Anmeldung, Profile, Bibliothek, Wiedergabesitzung) antworten
mit Fehlern in der gRPC-Statusform,
`{"code": ..., "message": ..., "details": [...]}`, mit `message` übersetzt in
die Sprache des Profils.

## Ein vollständiges Beispiel { #a-complete-example }

Eine Shell-Sitzung mit `curl` und `jq`, von der Anmeldung bis zum Beenden. Sie
spielt den ersten Film der ersten Bibliothek auf einem Gerät ab, das H.264
und AAC dekodiert und MP4-Dateien öffnet.

```sh
SERVER=https://media.example.com

# 1. Anmelden
LOGIN=$(curl -s -X POST "$SERVER/api/v1/auth/login" \
  -H 'Content-Type: application/json' -H 'X-Persistent-Session: true' \
  -d '{"username":"alice","password":"secret"}')
ACCESS=$(echo "$LOGIN" | jq -r .accessToken)
REFRESH=$(echo "$LOGIN" | jq -r .refreshToken)
USER_ID=$(echo "$LOGIN" | jq -r .user.id)
AUTH="Authorization: Bearer $ACCESS"

# 2. Profile (das Standardprofil ist bereits aktiv)
curl -s "$SERVER/api/v1/users/$USER_ID/profiles" -H "$AUTH" | jq '.profiles[] | {id, name, isKids, hasPin}'

# 3. Ein Film
LIB=$(curl -s "$SERVER/api/v1/libraries" -H "$AUTH" | jq -r '.libraries[0].id')
MEDIA=$(curl -s "$SERVER/api/v1/media?libraryId=$LIB&type=MEDIA_ITEM_TYPE_MOVIE" -H "$AUTH" | jq -r '.items[0].id')

# 4. Die Entscheidung für dieses Gerät
CAPS='videoCodecs=h264&audioCodecs=aac&containers=mp4&maxAudioChannels=2'
INFO=$(curl -s "$SERVER/api/v1/media/$MEDIA/playback-info?$CAPS" -H "$AUTH")
METHOD=$(echo "$INFO" | jq -r .play_method)

# 5. Ein Stream-Token
TOKEN=$(curl -s -X POST "$SERVER/api/v1/media/$MEDIA/stream-token?purpose=native" -H "$AUTH" | jq -r .token)

# 6. Die URL für den Player
if [ "$METHOD" = direct_play ]; then
  URL="$SERVER/api/v1/media/$MEDIA/stream?token=$TOKEN"
else
  URL="$SERVER/api/v1/media/$MEDIA/hls/master.m3u8?token=$TOKEN&$CAPS"
fi
echo "$URL"

# 7. Sitzung und Fortschritt
SESSION=$(curl -s -X POST "$SERVER/api/v1/playback/start" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"mediaItemId\":\"$MEDIA\",\"deviceName\":\"Shell\",\"clientName\":\"example\"}" | jq -r .id)
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":60000,\"isPaused\":false}"

# 8. Letzte Position, dann beenden
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":90000,\"isPaused\":true}"
curl -s -X POST "$SERVER/api/v1/playback/stop" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\"}"

# Der Server hat die Position behalten (innerhalb weniger Sekunden geschrieben)
sleep 6
curl -s "$SERVER/api/v1/playback/$MEDIA/progress" -H "$AUTH" | jq '{positionMs, durationMs}'
```

## Was diese API noch nicht abdeckt { #what-this-api-does-not-cover-yet }

Eine Wiedergabe auf einem anderen Gerät zu steuern (den Fernseher vom Telefon
aus pausieren), läuft derzeit über Routen, die den offiziellen Apps
vorbehalten sind. Ein Drittanbieter-Client spielt auf dem Gerät ab, auf dem er
läuft.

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
play method vs track decisions: internal/app/transcoding/decision.go - applySiblingAudioUndecodable
410 on the packaged path: internal/adapters/driving/http/transcode_ondemand.go
spec conformance: internal/contractguard/streaming_spec_test.go
-->
