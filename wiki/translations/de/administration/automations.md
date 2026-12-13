---
source_sha: 737c0a1bc6704919d98acec035c7912dc77345ada3f3e314876b2b0d17072b9a
reviewed: true
---
# Automatisierungen { #automations }

Eine Automatisierung sendet eine Anfrage an eines Ihrer Tools, wenn in Evey
etwas passiert: Eine genehmigte Medienanfrage geht an das Tool, das Filme oder
Serien besorgt, ein abgeschlossener Scan landet auf dem Dashboard Ihres
Zuhauses. Das Tool kann im Internet oder in Ihrem lokalen Netzwerk liegen.

**Verwaltung → Automatisierungen → Neue Automatisierung**:

- **Wenn**: das Ereignis, das sie auslöst. Angeboten werden alle
  Webhook-Ereignisse und zusätzlich `media.request.approved` (eine Anfrage
  wurde mit „genehmigt“ beantwortet). Das Menü zeigt jedes Ereignis unter einem
  übersetzten Namen, sein technischer Name steht darunter.
- **Nur für** (optional): ein Medientyp, eine Bibliothek, ein Benutzer. Ein
  Ereignis, das das Feld nicht enthält, passt nie zu einem Filter darauf.
- **Aktion**: eine **HTTP-Anfrage**, die Sie selbst schreiben (Methode, URL,
  Header, Body mit Variablen), oder ein **Evey-Webhook** (der Inhalt des
  Webhooks, genau so signiert wie die Webhooks aus
  [Webhooks und API-Schlüssel](../webhooks-api-keys.md)).
- **Adresse prüfen** vor dem Speichern: Evey löst die Adresse auf und verbindet
  sich.

**Simulieren** zeigt im Formular die Anfrage so, wie sie für dasselbe fiktive
Ereignis abgehen würde: Methode, URL, Header und Body mit ausgefüllten
Variablen. Es wird nichts gesendet, die Adresse wird nicht aufgelöst, und der
Schlüssel wird durch `hidden-key` ersetzt. Unter dem Body schreibt **Beispiel
einfügen** ein JSON als Ausgangspunkt, und ein Klick auf eine Variable fügt sie
an der Cursorposition ein.

**Testen** sendet einmal ein fiktives Ereignis (Platzhalterwerte: `tmdb_id` 0,
Titel `Evey test`) und zeigt nur den HTTP-Statuscode, nie den Body der Antwort.
**Verlauf** listet jede Sendung mit ihrem Statuscode oder dem Grund ihres
Scheiterns: grün, wenn sie zugestellt wurde, rot, wenn sie fehlgeschlagen ist,
und als **Ungewiss** markiert, wenn sie das Tool erreicht haben könnte (siehe
[Nur einmal senden](#sending-once)).

## Variablen { #variables }

Variablen werden `{{name}}` geschrieben, im Body, im Pfad und in den
Parametern. Im Host sind sie nie erlaubt. In einem JSON-Body (der
Standard-`Content-Type`) ist eine Variable, die an der Stelle eines Werts
steht, der ganze Wert: Ein Text bekommt seine Anführungszeichen
(`"title": {{title}}` sendet `"title": "Dune"`), eine Zahl bleibt eine Zahl,
und ein JSON-Wert wird unverändert eingefügt. Innerhalb eines Strings
(`"note": "Anfrage für {{title}}"`) ist dieselbe Variable nur ihr Text,
maskiert, sodass ein Titel mit einem Anführungszeichen nicht aus seinem String
ausbrechen kann. Ein Body, der nach dem Ausfüllen kein gültiges JSON mehr ist,
wird nicht gesendet.

| Variable | Gefüllt von | Wert |
| --- | --- | --- |
| `tmdb_id` | Anfrage-Ereignissen | TMDB-ID des angefragten Titels |
| `tvdb_id` | Anfrage-Ereignissen | TVDB-ID, aus den externen IDs von TMDB |
| `imdb_id` | Anfrage-Ereignissen | IMDb-ID, aus den externen IDs von TMDB |
| `musicbrainz_id` | Musikanfrage-Ereignissen | MusicBrainz-ID des angefragten Albums (seiner Release Group) |
| `title`, `year`, `media_type` | Anfrage-Ereignissen | wie angefragt (`movie`, `tv`, `music`) |
| `seasons` | Anfrage-Ereignissen | JSON-Liste der Staffelnummern, die TMDB kennt, `[]` bei einem Film |
| `requested_by` | Anfrage-Ereignissen | Benutzername der anfragenden Person |
| `request_id` | Anfrage-Ereignissen | Eveys ID der Anfrage |
| `event`, `occurred_at` | allen Ereignissen | Name des Ereignisses, Zeit nach RFC 3339 |
| `payload` | allen Ereignissen | das Ereignis als JSON (unverändert eingefügt) |

Eine Zahl (`tmdb_id`, `tvdb_id`, `year`), die als Wert geschrieben ist
(`"tmdbId": {{tmdb_id}}`), macht den Body ungültig, wenn der Wert fehlt: Die
Sendung schlägt dann mit diesem Grund fehl, statt das Tool mit einer leeren ID
zu erreichen.

## Der Schlüssel { #the-key }

**Schlüssel senden** setzt einen Schlüssel in einen Header oder einen
URL-Parameter, mit einer Wertvorlage (`{key}` steht für den Schlüssel, zum
Beispiel `Bearer {key}`). Der Schlüssel wird verschlüsselt gespeichert, nie
wieder angezeigt, nie ins Audit-Log geschrieben und in Fehlermeldungen
geschwärzt. Lassen Sie das Feld beim Bearbeiten leer, um ihn zu behalten; er
bleibt nur erhalten, solange Schema, Host, Port und Adresse gleich bleiben.

## Lokales Netzwerk { #local-network }

Eine Adresse Ihres Netzwerks (privat, Carrier-Grade-NAT, Unique Local) ist ein
Ziel vom Typ **Lokales Netzwerk**:

- die von Evey aufgelöste Adresse wird angezeigt und muss bestätigt werden; nur
  diese Adresse auf diesem Port wird je kontaktiert. Löst der Name später
  anders auf, wird nichts gesendet, bis die Adresse erneut geprüft und
  bestätigt ist;
- ein einteiliger Name (ein Containername), der sich in einem der eigenen
  Docker-Netzwerke des Servers auflöst, wird stattdessen bei jeder Sendung
  aufgelöst, und jede Antwort muss in diesen Netzwerken bleiben; Evey hält ihn
  nur dann für einen Container, wenn Docker die Rückwärtsauflösung seiner
  Adresse mit diesem Namen gefolgt vom Netzwerknamen beantwortet, demselben,
  den es auch Eveys eigener Adresse gibt. Jeder andere Name wird wie eine
  Adresse festgelegt, da Dockers DNS Namen und Rückwärtsauflösungen, die es
  nicht kennt, an den nächsten Resolver weitergibt. Ein Fall bleibt offen: Ein
  Resolver vor Docker, der für eine freie Adresse dieser Netzwerke mit dem
  eingegebenen Namen und demselben Netzwerknamen antwortet, wird für einen
  Container gehalten;
- Loopback, Link-Local, Multicast, die Metadatendienste und die eigenen
  Adressen des Servers werden abgelehnt, egal was Sie eingeben, ebenso die
  Netzwerk- und Broadcast-Adressen der eigenen Netzwerke des Servers;
- das Docker-Gateway des Servernetzwerks (`172.17.0.1`, `172.18.0.1`...) wird
  akzeptiert: Es ist der Host, auf dem Evey läuft, und ein Tool, das auf dem
  Host veröffentlicht ist oder im Netzwerk des Hosts läuft
  (`network_mode: host`, üblich bei Home Assistant), wird dort erreicht. Es
  wird wie jede Adresse bestätigt und festgelegt;
- über HTTPS wird der Schlüssel des Zertifikats angezeigt und festgelegt
  (selbstsignierte Zertifikate funktionieren); reines HTTP ist erlaubt, mit
  einer Warnung;
- Weiterleitungen werden nie verfolgt; der Statuscode der Antwort wird so
  gespeichert, wie er ist.

Eine öffentliche Adresse wird wie bei Webhooks erreicht: bei jeder Verbindung
aufgelöst und abgelehnt, wenn sie sich als privat herausstellt. Auf der
Demo-Instanz sind Automatisierungen gesperrt.

## Nur einmal senden { #sending-once }

Jede Sendung bekommt eine Zustell-ID, die beide Aktionen im Header
`X-Evey-Delivery` mitschicken. Sie bleibt bei jedem Versuch und bei einem
manuellen erneuten Senden gleich, sodass ein Tool, das sich die gesehenen IDs
merkt, eine bereits verarbeitete Sendung verwerfen kann.

Eine Sendung wird nur dann von selbst wiederholt (nach 5 s, 30 s, 2 min und
10 min), wenn sie nicht zweimal verarbeitet worden sein kann:

- nichts hat das Tool erreicht: Der Name ließ sich nicht auflösen, die
  Verbindung wurde abgelehnt oder lief ab, bevor sie stand, der TLS-Handshake
  schlug fehl. Kein Byte der Anfrage wurde geschrieben, also wird sie
  unabhängig von ihrer Methode erneut gesendet;
- oder die Anfrage ist idempotent: ein `GET`, `PUT` oder `DELETE`, das Sie
  geschrieben haben, wird auch wiederholt, wenn die Verbindung nach dem
  Schreiben abbrach oder das Tool mit `5xx` oder `429` antwortete.

Ein `POST` oder `PATCH` und jeder Evey-Webhook, der das Tool erreicht haben
könnte, wird nie von selbst erneut gesendet. Bricht die Verbindung ab, nachdem
die Anfrage geschrieben wurde, oder kommt keine Antwort rechtzeitig, ist die
Sendung **Ungewiss**: Das Tool hat den Film vielleicht angelegt und nur seine
Antwort verloren. Eine `5xx`-Antwort auf ein `POST` ist ein Fehlschlag und wird
ebenfalls nicht wiederholt: Das Tool hat vielleicht gehandelt, bevor es
scheiterte. Beide bleiben im Verlauf mit **Erneut senden**, das dieselbe
Anfrage noch einmal sendet, mit derselben Zustell-ID; prüfen Sie zuerst das
Tool. Sie werden 7 Tage aufbewahrt.

### Die Warteschlange übersteht einen Neustart { #the-queue-survives-a-restart }

Sendungen warten in einer Warteschlange, die in der Datenbank gespeichert ist,
nicht im Arbeitsspeicher. Bevor die Anfrage geschrieben wird, vermerkt Evey,
dass eine Verbindung zum Tool offen ist. Beim Start:

- eine Sendung, die wartete oder deren Verbindung nie zustande kam, wird einmal
  gesendet;
- eine Sendung, deren Anfrage beim Anhalten des Servers geschrieben worden sein
  kann, ist **Ungewiss** (bei einem `POST`, einem `PATCH` oder einem Webhook)
  und wartet auf **Erneut senden**, oder sie wird erneut gesendet (bei einem
  `GET`, `PUT` oder `DELETE`).

Ein normales Anhalten wartet bis zu 15 Sekunden, bis laufende Sendungen fertig
sind. Die Warteschlange fasst höchstens 10.000 Sendungen; ein Ereignis darüber
hinaus wird verworfen, und das Verwerfen wird im Verlauf vermerkt. Eine
Sendung, die einen Tag nach ihrem Ereignis noch wartet (der Server war aus),
wird auf dieselbe Weise verworfen.

Eine Sendung ist gesichert, sobald sie in der Warteschlange steht. Zwischen dem
Ereignis und der Warteschlange existiert sie nur im Arbeitsspeicher: Ein
normales Anhalten reiht die Ereignisse, die es noch hält, trotzdem ein; ein
Server, der in diesem Augenblick abgeschossen oder vom Strom getrennt wird,
verliert sie, ebenso ein Ereignis, das eintrifft, während der Server zu
ausgelastet ist, um es anzunehmen. Für diese steht nichts im Verlauf.

## Nachverfolgung einer Medienanfrage { #follow-up-of-a-media-request }

Wenn eine `media.request.approved`-Automatisierung eine Anfrage sendet, zeigt
die Seite der Anfrage, an welche Automatisierung sie ging, und den Statuscode.
Bei jedem Scan wird eine offene Anfrage, deren TMDB-ID zu einem neuen Film oder
einer neuen Serie der Bibliothek passt oder deren Album in einer
Musikbibliothek vollständig ist ([wie ein Album erkannt wird](users.md#requests)),
**Verfügbar** (Ereignis `media.request.available`).

## Anfragen von der Seite eines Plugins { #requests-made-from-a-plugin-page }

Ein Plugin mit der Berechtigung `media.request` kann auf seiner Verwaltungsseite
anbieten, die Filme anzufragen, die Ihren Filmreihen fehlen. Evey zeigt Ihnen
seine eigene Bestätigung und legt bei Zustimmung die Anfragen in Ihrem Namen an,
**bereits genehmigt**: Sie warten nicht unter **Verwaltung → Medienanfragen**,
für sie wird keine Benachrichtigung gesendet, und jede aktive
`media.request.approved`-Automatisierung, die Filme annimmt, erhält sie sofort,
genau so, als hätten Sie sie von Hand genehmigt. Für sie wird nur
`media.request.answered` veröffentlicht, nicht `media.request.created`. Gibt es
keine solche Automatisierung, sagt die Bestätigung das: Die Anfragen sind
genehmigt, aber nichts leitet sie weiter, bis Sie eine anlegen.

## Beispiele { #examples }

Die folgenden Bodys wurden gegen die aktuelle API der Tools (v3) geprüft.
Ersetzen Sie Qualitätsprofil und Stammordner durch Ihre eigenen
(`GET /api/v3/qualityprofile`, `GET /api/v3/rootfolder`).

### Radarr: genehmigte Filmanfragen { #radarr-approved-movie-requests }

- Wenn: `media.request.approved`, nur für: Film
- `POST http://192.168.1.20:7878/api/v3/movie`
- Schlüssel senden: in einem Header, `X-Api-Key`, Wert `{key}`, Schlüssel: der
  API-Schlüssel von Radarr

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

### Sonarr: genehmigte Serienanfragen { #sonarr-approved-series-requests }

- Wenn: `media.request.approved`, nur für: Serie
- `POST http://192.168.1.20:8989/api/v3/series`
- Schlüssel senden: in einem Header, `X-Api-Key`, Wert `{key}`, Schlüssel: der
  API-Schlüssel von Sonarr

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

Sonarr findet eine Serie über ihre TVDB-ID, die Evey bei TMDB liest.

### Home Assistant: eine Webhook-Automatisierung { #home-assistant-a-webhook-automation }

In Home Assistant empfängt eine Automatisierung mit einem **Webhook**-Auslöser
(`webhook_id` `evey_events`, nur lokal), was Evey sendet.

- Wenn: `media.request.available` (oder ein beliebiges Ereignis)
- `POST http://192.168.1.30:8123/api/webhook/evey_events`
- Aktion: HTTP-Anfrage, ohne Schlüssel (die Webhook-ID ist das Geheimnis:
  wählen Sie sie lang)

```json
{ "event": {{event}}, "title": {{title}}, "requested_by": {{requested_by}}, "at": {{occurred_at}} }
```

Um die Herkunft stattdessen über eine Signatur zu prüfen, wählen Sie die Aktion
**Evey-Webhook** und prüfen auf der Empfängerseite `X-Evey-Signature-V2`, wie in
[Webhooks und API-Schlüssel](../webhooks-api-keys.md) beschrieben.
