---
source_sha: 22e91622186c8b53d74dd246c9af8771e898caa1896aa44dfd29517748bae909
reviewed: true
---
# Plugin-API-Referenz { #plugin-api-reference }

Die Schnittstelle, für die ein Plugin geschrieben wird: die Felder von
`plugin.yaml`, die zwei gRPC-Dienste, die Backend und Server austauschen,
und die Brücke `window.evey`, die ein Oberflächenmodul in seinem Frame
bekommt. Die Schritt-für-Schritt-Anleitung, die sie benutzt, ist
[Ein Plugin schreiben](dev-setup.md). Was jede Berechtigung erlaubt und was
der Installer ablehnt, steht in [Berechtigungen und Slots](security-model.md).

## Manifest { #manifest }

Jedes ZIP enthält auf oberster Ebene eine `plugin.yaml` (oder `plugin.yml`),
höchstens 1 MB groß.

```yaml title="plugin.yaml"
name: my-plugin              # Pflicht; eindeutig, kebab-case
version: 1.2.3               # Pflicht; semver, X.Y.Z oder X.Y.Z-label
kind: plugin                 # Pflicht; "plugin" oder "theme"
language: nodejs             # Pflicht für ein Plugin; wählt die kopierten Stubs
entrypoint: node index.js    # Pflicht für ein Plugin; die Befehlszeile, die der Server startet

display_name: My Plugin      # optional; eine Zeichenkette oder eine Map {en: ..., fr: ...}
description: "..."           # optional
author: "..."                # optional
min_evey_version: "1.0.0"    # optional; zuerst gelesen: ein älterer Server lehnt das Plugin wegen seiner Version ab

permissions:                 # was Backend und Oberfläche aufrufen dürfen
  - network
  - media.read
external_fetch:              # Pflicht mit "network"; nur reine Hostnamen
  - api.themoviedb.org
capabilities:                # die Rollen, die das Plugin zu erfüllen angibt
  - metadata.provider

web_root: public/            # Pflicht, wenn frontend angegeben ist; als statische Dateien ausgeliefert
frontend:
  - slot: home.section       # einer der erlaubten Slots
    src: public/front.js     # muss unter web_root liegen

config_schema:               # die Felder des Bereichs Konfiguration auf der Karte des Plugins
  api_key:
    type: password           # wird nie an einen Client zurückgeschickt
    label: API key           # nicht angezeigt: das Panel beschriftet Felder mit dem Schlüssel
    required: true
  city:
    type: string
    default: Paris
    description: Resolved through geocoding
```

| Feld | Regel |
|---|---|
| `name`, `version`, `kind` | Pflicht. `version` muss `X.Y.Z` oder `X.Y.Z-label` entsprechen; ein Update muss eine höhere Version tragen als die installierte. |
| `min_evey_version` | Optional. Wird vor dem Rest des Manifests gelesen: Auf einem älteren Server werden die Installation, ein Update, die Update-Prüfung und der Start eines installierten Plugins mit „needs Evey X or later" abgelehnt, egal was das Manifest sonst nennt. Server bis 0.1.17 prüfen zuerst die Berechtigungen und antworten stattdessen „unknown permission". |
| `display_name` | Der Name, den die Leute sehen; `name` bleibt die Kennung, über die ein Update zugeordnet wird. Eine einzelne Zeichenkette zählt als Englisch und gilt für alle Sprachen; eine Map ist nach Sprachcode geschlüsselt (`en`, `fr`, `pt-BR`). Jeder Wert hat 1 bis 40 Zeichen, ohne umgebende Leerzeichen oder Steuerzeichen. Derzeit zeigt ihn die Theme-Auswahl an. |
| `language` | Pflicht für `kind: plugin`, beliebiger Wert. Es bestimmt die Stubs, die neben den Einstiegspunkt kopiert werden (die aus `sdk/<language>/`). Bei einem Skript, das über seinen Shebang gestartet wird (`entrypoint: main.py`), verlangen `python`, `nodejs`, `php`, `ruby`, `lua`, `bash` und `sh` zusätzlich diesen Interpreter im Image. Es startet selbst nichts. |
| `entrypoint` | Pflicht für `kind: plugin`. Das erste Wort ist eine Datei des Pakets (eine Binärdatei, mit `native-binary`, oder ein Skript) oder sonst ein Befehl des Images, der in seinem `PATH` gefunden wird (`node`, `python3`, `java`, `dotnet`), der Rest sind seine Argumente; ein fehlender Befehl lehnt die Installation ab. Der Prozess läuft im Verzeichnis des Plugins. |
| `permissions` | Jeder Wert muss im [Katalog der Berechtigungen](security-model.md#permissions-catalog) stehen. `network` verlangt ein nicht leeres `external_fetch`. `network.lan` nennt keinen Host: Der Administrator erteilt das Ziel nach der Installation ([Regeln für LAN-Ziele](security-model.md#lan-destination-rules)). `network.lan` verlangt außerdem ein nicht leeres `lan_routes`. |
| `lan_routes` | Die Aufrufe, die das Plugin an sein LAN-Ziel richtet, je einer als `"METHOD /path"`: `GET`, `HEAD` oder `POST` und ein Pfadpräfix ohne Query, ohne `.`- oder `..`-Segment, ohne leeres Segment und ohne prozentkodiertes `/`, `\` oder `.` (höchstens 64). `FetchLan` lehnt jeden anderen Aufruf ab. Eine Route deckt ihren Pfad und alles darunter ab, Segment für Segment (`POST /api/v3/movie` deckt `/api/v3/movie/import` ab, nie `/api/v3/movies`); eine `GET`-Route deckt auch `HEAD` ab. Pflicht mit `network.lan`, ohne diese Berechtigung abgelehnt. Der Administrator sieht die Liste, wenn er das Ziel freigibt, und eine Route, die ein Update hinzufügt, wartet wie eine neue Berechtigung auf einen Administrator. Die Routen beginnen nach dem Basispfad des Ziels, den der Administrator nach dem Port eingeben kann (`/radarr`): Das Plugin deklariert `/api/v3/movie`, egal welches Präfix gilt. |
| `external_fetch` | Hostnamen. Ein Schema und ein abschließender Pfad werden beim Einlesen entfernt; Hosts müssen exakt passen, ein Platzhalter `*.example.com` wird bei der Installation abgelehnt; ein Eintrag ohne Port erlaubt nur die Ports 80 und 443, `host:port` nur diesen Port; eine IP-Adresse lässt die Installation scheitern ([Regeln](security-model.md#external-fetch-rules)). |
| `capabilities` | `metadata.provider`, `request.fulfiller`, `media.read`, `media.write`, `webhook.receiver` oder `notification.sender`; alles andere wird abgelehnt. Ein Theme darf keine angeben. |
| `web_root` | Pflicht, wenn `frontend` nicht leer ist; relativ, kein `..`, kein Backslash. `.` liefert das ganze Plugin-Verzeichnis aus und schreibt nur eine Warnung ins Protokoll. |
| `frontend[]` | `slot` muss in der [Liste der Slots](#slots) stehen; `src` muss unter `web_root` liegen. |
| `sdui[]` | Nur `slot`: ein Slot, den das Plugin mit einer [nativen Oberfläche](native-ui.md) statt mit einem Frame füllt. Einer von `home.section`, `home.hero`, `library.sidebar`, `media.detail.sidebar`, `sidebar.bottom`; nur einmal aufgeführt. Ein Slot darf zusätzlich unter `frontend` stehen: [gezeichnet wird eines von beiden](native-ui.md#both-in-one-slot). Braucht einen `entrypoint`: Ein Theme kann keinen deklarieren. |
| `preferred_ui` | `native` oder `webview`: welches von beiden in einem Slot gezeichnet wird, der unter `frontend` und unter `sdui` steht. Ohne Angabe: `native`. Der Administrator kann es für jedes Plugin anders festlegen. |
| `config_schema` | Eine Zuordnung von Feldname zu `{type, label, description, required, default, min, max, options}`; `label` wird nicht angezeigt, das Panel beschriftet Felder mit dem Schlüssel. Typen: `string`, `text`, `password`, `boolean`, `integer`, `number`, `select` (mit `options: [{value, label}]`). |

Ein Theme (`kind: theme`) darf `language`, `entrypoint`, `permissions` oder
`capabilities` nicht angeben. Sein Format steht unter [Themes](../themes.md).

**Geheimnisse.** Ein Feld mit `type: password` oder mit `secret: true` wird
wie üblich gespeichert und an das Backend übergeben, kommt aber aus jeder
Leseroute maskiert zurück, auch im Bereich **Konfiguration** der Verwaltung.
Wer den Bereich mit unveränderter Maske speichert, behält den gespeicherten
Wert. Das Ändern eines anderen Feldes löscht also nie ein Geheimnis. Der
Server speichert es verschlüsselt und entschlüsselt es nur für das Backend.
Ein Feld, das eine neue Version des Plugins als geheim markiert, wird vom
Update selbst verschlüsselt; ohne den Hauptschlüssel des Servers wird dieses
Update abgelehnt.

## Backend: die zwei Dienste { #backend-the-two-services }

Der Backend-Prozess und der Server kommunizieren per gRPC über zwei Unix-Sockets,
deren Pfade in der Umgebung ankommen:

```
EVEY_PLUGIN_ID=<plugin id>
EVEY_PLUGIN_SOCK=<path>   # Ihr Prozess lauscht hier und bedient PluginService
EVEY_HOST_SOCK=<path>     # Ihr Prozess verbindet sich hierhin, um HostService aufzurufen
```

Der Server erkennt den Prozess an seinem Socket über die PID, die der Kernel
meldet (`SO_PEERCRED`); der Prozess bekommt keinen Token. Die Aufrufe sind
auf 600 pro Minute und Plugin begrenzt. `proto/plugin/v1/plugin_api.proto`
ist die Schnittstellendefinition. Stubs für die mitgelieferten Sprachen werden beim Start des
Plugins neben den Einstiegspunkt kopiert
([Voraussetzungen](dev-setup.md#1-prerequisites)).

### Typen und veraltete Felder { #types-and-deprecated-fields }

Neue Felder der Plugin-API verwenden nur Typen, die jede Sprache gleich liest:
`string`, `int32`, `double`, `bool`, Nachrichten, `repeated` und `map<string,
string>`. Sie enthalten kein `google.protobuf.Struct`, `Value`, `Any` oder
`Timestamp` und keine 64-Bit-Ganzzahl. IDs sind Zeichenketten, Daten sind
RFC-3339-Zeichenketten in UTC, und eine freie Nutzlast ist ein JSON-Objekt in
einem Textfeld, dessen Name auf `_json` endet.

Sechs Felder, die vor dieser Regel entstanden sind, sind veraltet
(`[deprecated = true]` im Proto). Sie funktionieren weiter, und jedes hat
einen Ersatz, der vorzuziehen ist:

| Veraltetes Feld | Ersatz |
|---|---|
| `EventNotification.payload` (Struct) | `payload_json`, ein JSON-Objekt (`{}`, wenn leer) |
| `EventNotification.timestamp` (Timestamp) | `occurred_at`, RFC 3339 |
| `EventResponse.result` (Struct) | die typisierte Antwort des Ereignisses (`metadata`, `history_users`, `history_export`), sonst `result_json` |
| `EmitEventRequest.payload` (Struct) | `payload_json` |
| `MediaItem.extra_fields` (Struct) | `extra_fields_json` |
| `MediaStream.bitrate` (int64) | `bitrate_bps` (int32, Bit pro Sekunde) |

Drei Felder von `WatchRecord` haben ihren Typ an Ort und Stelle geändert, ohne
dass die alte Form erhalten bleibt: `last_played_at` ist eine RFC-3339-Zeichenkette
(leer, wenn unbekannt), und `position_ms` und `duration_ms` sind `int32`.

**Was der Server liest.** Bei einer Antwort kommt zuerst das typisierte Feld,
das zum angefragten Ereignis passt, dann `result_json`, dann das veraltete
`result`. `result_json` und `payload_json` müssen ein JSON-Objekt enthalten
(Leerzeichen darum herum sind erlaubt; eine leere Zeichenkette gilt als
fehlend). Alles andere wird abgelehnt, nie erraten: Eine Antwort, deren
`result_json` kein Objekt ist, lässt diese Anfrage mit einem Fehler scheitern,
der das Plugin und das Feld nennt, und ein `EmitEvent`, dessen `payload_json`
keines ist, antwortet `INVALID_ARGUMENT`. Beide sind auf 1 MiB begrenzt.

**Was der Server sendet.** Immer beide Formen, an jedes Plugin: das
Struct-`payload` und `timestamp` eines Ereignisses neben `payload_json` und
`occurred_at`, `MediaItem.extra_fields` neben `extra_fields_json` und
`MediaStream.bitrate` neben `bitrate_bps`. Ein Plugin kann Feld für Feld
umstellen, und kein Plugin gibt etwas an oder handelt etwas aus.

**Hinweis auf Veraltung.** Sendet ein Plugin ein veraltetes Feld
(`EventResponse.result` oder `EmitEventRequest.payload`), protokolliert der
Server eine Warnung mit Plugin, Feld und Ersatz, einmal pro Feld und pro Start
des Plugins, und die Karte des Plugins unter **Admin > Plugins** zeigt ein
Abzeichen **Veraltete API**, solange dieses Plugin läuft. Das Abzeichen
spiegelt wider, was das laufende Plugin tatsächlich gesendet hat, nie eine
angegebene Version: Ein Plugin, das beide Formen empfängt, aber nur aktuelle
Felder sendet, hat keines. Ein Struct-Wert ohne gesetzte Art (ein leeres
`Value`, das manche Bibliotheken für null schreiben) wird als Warnung mit
Plugin und Feldpfad protokolliert.

### PluginService: was der Server aufruft { #pluginservice-what-the-server-calls }

| Methode | Wann |
|---|---|
| `Initialize(plugin_id, config, host_version)` | Sobald der Prozess seinen Socket gebunden hat. `config` enthält die Werte aus `config_schema`, die der Administrator gesetzt hat. Antworten Sie `success: false` mit einem `error`, um den Start abzulehnen. |
| `HealthCheck()` | Regelmäßig, um einen lebenden Prozess von einem hängenden zu unterscheiden. Antworten Sie `healthy: true`, solange Sie arbeiten können. |
| `Shutdown(reason)` | Wenn das Plugin deaktiviert, aktualisiert oder deinstalliert wird oder der Server stoppt. Beenden Sie sich kurz nach der Antwort. |
| `OnEvent(event_type, payload_json, occurred_at, source)` | `metadata.request`, an ein Plugin mit der Capability `metadata.provider` ([Metadatenanfragen](#metadata-requests) weiter unten); `history.users` und `history.export`, an ein Plugin mit der Berechtigung `history.import`, während der Administrator einen Import vorbereitet oder ausführt ([Import des Wiedergabeverlaufs](#watch-history-import) weiter unten). `request.fulfill` geht an das Plugin mit der Capability `request.fulfiller`, das der Administrator bestimmt hat, für jede genehmigte Medienanfrage ([Medienanfragen](#media-requests) unten). Antworten Sie auf jedes andere Ereignis `handled: false`. |
| `GetCapabilities()` | Im Vertrag definiert; der Server ruft es heute nicht auf. |

### HostService: was das Plugin aufrufen kann { #hostservice-what-the-plugin-can-call }

Ein Aufruf, dessen Berechtigung das Manifest nicht angibt, wird mit
`PermissionDenied` abgelehnt. Methoden mit dem Vermerk *nicht bedient*
antworten `Unimplemented`. Sie gehören zur Schnittstelle für eine spätere Version
und stehen hier, damit ein Stub Sie nicht in die Irre führt.

| Methode | Berechtigung | Hinweise |
|---|---|---|
| `Log(level, message, fields)` | keine | Ins Protokoll des Plugins geschrieben, sichtbar unter **Protokolle** auf seiner Karte. |
| `GetConfig(key)` / `SetConfig(key, value)` | keine | Die Konfiguration des Plugins: die Werte aus dem Bereich **Konfiguration** plus Schlüssel, die das Plugin selbst schreibt. Höchstens 256 Schlüssel, Schlüssel bis 256 Byte, Werte bis 16 KiB. |
| `GetData`, `SetData`, `DeleteData`, `ListDataKeys` | keine | Der [Datenspeicher](#data-store) unten. |
| `EmitEvent(event_type, payload_json)` | keine | Auf dem Ereignisbus des Servers als `plugin.event.<event_type>` veröffentlicht, wo Webhooks es abonnieren können. `payload_json` ist ein JSON-Objekt; alles andere antwortet `INVALID_ARGUMENT`. |
| `GetMediaItem(id)`, `ListMediaItems(library_id, type, parent_id, limit, offset)` | `api.library` oder `media.read` | Der vollständige Datensatz des Mediums, mit `file_path`, `provider_ids` und `genres`. |
| `Fetch(url, method, headers)` | `network` | Die einzige Verbindung aus der Sandbox nach außen: `http` oder `https`, `GET` oder `HEAD`, ein Host aus `external_fetch`, private Adressen nach der Auflösung und bei Weiterleitungen abgelehnt. Der Inhalt ist auf 8 MiB begrenzt (`truncated` zeigt es an), die ganze Anfrage auf 20 Sekunden. Der Server hängt keine eigenen Zugangsdaten an. |
| `FetchLan(path, method, headers, source_id)` | `network.lan` | Ein Server aus dem Netzwerk des Administrators, für den der Administrator diesem Plugin Zugriff erteilt hat, eine *Quelle*. Ein Plugin kann mehrere haben; `source_id` benennt eine, so wie die Payloads von `history.users` und `history.export` sie angeben. Eine leere `source_id` funktioniert nur, wenn das Plugin genau eine Quelle hat; bei keiner oder mehreren antwortet der Aufruf mit `FAILED_PRECONDITION` („several sources: say which one“), ebenso bei einer unbekannten `source_id`. Das Plugin gibt einen Pfad mit seiner Query an (`/Users?limit=50`); der Server baut die URL aus der Freigabe dieser Quelle und fügt ihren API-Schlüssel hinzu, den das Plugin nie sieht. `GET`, `HEAD` oder `POST` (mit `body`, höchstens 1 MiB, und seinem `Content-Type` in `headers`), und nur auf einer Route, die das Manifest in `lan_routes` deklariert: Jeder andere Aufruf antwortet `PERMISSION_DENIED` und verlässt den Server nie. Ein 3xx wird unverändert zurückgegeben und nie verfolgt. Dieselben Grenzen wie bei `Fetch` ([Regeln für LAN-Ziele](security-model.md#lan-destination-rules)). |
| `UpdateRequestStatus(request_id, status, progress, message)` | keine, und die Capability `request.fulfiller` | Meldet, wie es mit einer Anfrage, die der Server diesem Plugin übergeben hat, in seinem Tool vorangeht ([Medienanfragen](#media-requests) unten). Eine Anfrage, die nicht die des Plugins ist oder abgeschlossen ist, oder ein nicht mehr bestimmtes Plugin wird abgelehnt und im Audit-Log festgehalten. |
| `ImportWatchHistory(records, playlists, source_id)` | `history.import` | Übergibt dem Server bis zu 500 Verlaufseinträge und 50 Playlists, die von einem anderen Medienserver gelesen wurden, nur solange ein vom Administrator gestarteter Import für dieses Plugin und für die Quelle läuft, die `source_id` benennt ([Import des Wiedergabeverlaufs](#watch-history-import) weiter unten). |
| `GetMediaStreams(id)` | `api.library` oder `media.read` | Die Video-, Audio- und Untertitelströme eines Mediums wie geprüft (ohne Anhänge), jedes Feld von `MediaStream` gefüllt, `bitrate_bps` und das veraltete `bitrate` beide gesetzt. Gleiche Zugriffsregel wie `GetMediaItem`; eine unbekannte ID antwortet `NOT_FOUND`. |
| `SearchMedia`, `GetChapters`, `GetSubtitles` | `api.library` oder `media.read` | *Nicht bedient.* |
| `UpdateMetadata(media_item_id, fields, provider_ids)` | `api.metadata` oder `media.write`, und die Capability `metadata.provider` | Liefert Ihren Text für einen Film oder eine Serie unaufgefordert, so wie es eine [Metadatenantwort](#metadata-requests) täte. `fields` enthält `locale` (Pflicht) und beliebige von `title`, `overview`, `tagline`; der Text ersetzt, was Sie für diese Sprache geliefert haben, und ein `fields` nur mit `locale` entfernt ihn. `provider_ids` wird abgelehnt: TMDB identifiziert das Element. Was ein Plugin speichert, ist begrenzt: 16 Sprachen pro Element, 200 000 Texte und 128 MiB insgesamt. Darüber hinaus antwortet der Aufruf mit `RESOURCE_EXHAUSTED`; einen bereits gelieferten Text zu ersetzen oder zu entfernen, bleibt möglich. |
| `GetUserPreferences` | `api.user` | *Nicht bedient.* |
| `SendNotification` | `notification.sender` | *Nicht bedient.* |

### Metadatenanfragen { #metadata-requests }

Jedes Mal, wenn der Server einen Film oder eine Serie über TMDB zuordnet oder
aktualisiert, sendet er jedem aktivierten `metadata.provider`-Plugin ein
`OnEvent` mit dem `event_type` `metadata.request`, einem Plugin nach dem
anderen, und wartet jeweils bis zu 15 Sekunden. `payload_json` enthält:

| Feld | Inhalt |
|---|---|
| `media_item_id` | Die ID des Elements, für ein späteres `UpdateMetadata`. |
| `type` | `movie` oder `series`. |
| `title`, `original_title` | Der TMDB-Titel in der Sprache des Servers und der Originaltitel. |
| `year` | Fehlt, wenn unbekannt. |
| `provider_ids` | `tmdb`, `imdb` und die anderen bekannten IDs des Elements. |
| `language` | Die Sprache des TMDB-Textes, zum Beispiel `fr`. |
| `locales` | Alle Sprachen, die der Server anzeigt. |

Antworten Sie `handled: true` mit `metadata`, einem `MetadataResult`, dessen
`texts` ein `MetadataText` pro Sprache enthalten:

```js
{ handled: true, metadata: { texts: [
  { locale: "fr", title: "...", overview: "...", tagline: "..." },
  { locale: "de", overview: "..." },
] } }
```

Ein Text ohne `locale` ist in der `language` der Anfrage. Lassen Sie ein Feld
leer, das Sie nicht abdecken. Ein Plugin ohne das typisierte Feld kann
dasselbe weiterhin als JSON-Objekt in `result_json` beantworten: `{"locale":
"fr", "title": "...", "overview": "...", "tagline": "...", "translations":
{"de": {"overview": "..."}}}`. Sprach-Tags werden auf ihre
Sprache gekürzt (`fr-FR` gilt als `fr`), und ein Feld über 8 KiB wird
ignoriert. Eine Antwort ersetzt alles, was Sie zuvor für das Element geliefert
haben; `handled: false` oder eine Antwort ohne Text bedeutet, dass Sie das
Element nicht kennen, und löscht Ihren Text dazu. Bei einem Fehler oder einer
Zeitüberschreitung bleibt erhalten, was Sie geliefert haben.

Der Administrator wählt, welche von `title`, `overview` und `tagline` Ihr Text
ersetzt, und kann Sie zur ganzen Bibliothek auf einmal befragen
([Metadaten-Plugins](../plugins.md#metadata-plugins)). Staffeln und Episoden
werden nicht gesendet.

### Medienanfragen { #media-requests }

Der Administrator bestimmt ein Plugin mit der Capability `request.fulfiller`
(**Verwaltung → Medienanfragen**, Reiter **Plugin**). Jedes Mal, wenn eine
Anfrage für einen Film, eine Serie oder Musik genehmigt wird, schickt der Server diesem Plugin
ein `OnEvent` mit dem `event_type` `request.fulfill` und wartet bis zu
30 Sekunden. Das Plugin wird nur für eine genehmigte Anfrage aufgerufen und
nur, solange es das bestimmte Plugin ist: Beides wird unmittelbar vor dem
Aufruf erneut geprüft. Es erhält nie eine ausstehende, abgelehnte oder
verschobene Anfrage, weder die Anfragen anderer Benutzer noch die Notiz des
Administrators. `payload_json` enthält diese Felder und keine anderen:

| Feld | Inhalt |
|---|---|
| `request_id` | Diese Übergabe der Anfrage, `<request id>.<n>`, für `UpdateRequestStatus`. Sendet der Administrator die Anfrage erneut, erhält die neue Übergabe das nächste `n`, und Meldungen zur früheren werden abgelehnt. |
| `media_type` | `movie`, `series` oder `music`. |
| `provider_ids` | Die bekannten IDs unter `tmdb`, `tvdb` und `imdb`; für Musik `musicbrainz`, die MusicBrainz-ID des Albums (seiner Release Group). |
| `title` | Der Titel, den der Anfragende gewählt hat. |
| `year` | Fehlt, wenn unbekannt. |
| `seasons` | Bei einer Serie die Nummern ihrer Staffeln, wenn bekannt (`[1, 2, 3]`); sonst fehlt das Feld. |
| `requested_by` | Eine opake Referenz auf den Anfragenden, `usr-` und 32 Hexadezimalzeichen: gleich für alle Anfragen eines Benutzers an dieses Plugin, für jedes Plugin anders, damit zwei Plugins ihre Referenzen nicht abgleichen können. Weder der Name des Benutzers noch seine ID verlassen den Server. |

Antworten Sie `handled: true` mit `request_fulfill`, einem `RequestFulfillResult`:

```js
{ handled: true, request_fulfill: { accepted: true, external_ref: "603", message: "Added to Radarr" } }
```

`accepted: false` ist eine Ablehnung, die der Administrator mit ihrer
`message` liest; `external_ref` (höchstens 200 Zeichen) ist die ID der
Anfrage in Ihrem Tool und wird dem Administrator angezeigt. Beide Texte
werden als reiner Text in einer Zeile gespeichert, `message` auf
500 Zeichen gekürzt. Ein Plugin ohne das typisierte Feld kann dasselbe
Objekt in `result_json` antworten. `handled: false` zählt als Ablehnung.

Der Server ruft eine Anfrage, deren Aufruf das Plugin erreicht haben könnte,
nie von sich aus erneut auf: Eine Zeitüberschreitung, ein Fehler, nachdem
der Aufruf abgeschickt war, oder ein während des Wartens gestoppter Server
lassen die Anfrage *ungewiss*, und der Administrator entscheidet (erneut
senden oder festhalten, dass sie im Tool angekommen ist). Nur ein Aufruf,
der den Server nie verlassen hat (das Plugin lief nicht), wird erneut
versucht, einen Tag lang. Antworten Sie schnell und erledigen Sie die lange
Arbeit danach.

Melden Sie danach mit `UpdateRequestStatus`: `status` ist `queued`,
`searching`, `downloading`, `imported` oder `failed`, `progress` ein
Prozentwert von 0 bis 100 (0, wenn unbekannt), `message` reiner Text, auf
500 Zeichen gekürzt. Der Server nimmt die Meldung nur an, solange all das
gilt, und lehnt sie sonst ab, wobei er die Ablehnung und ihren Grund im
Audit-Log festhält:

| Fall | Code | Grund im Audit-Log |
|---|---|---|
| Die `request_id` wurde diesem Plugin nie übergeben, gehört einem anderen Plugin, oder die Anfrage wurde gelöscht | `PERMISSION_DENIED` | `not_entrusted` |
| Das Plugin ist nicht mehr das bestimmte | `PERMISSION_DENIED` | `not_designated` |
| Die `request_id` nennt eine Übergabe, die der Administrator durch erneutes Senden der Anfrage ersetzt hat | `FAILED_PRECONDITION` | `superseded` |
| Die Anfrage ist abgeschlossen: Sie haben bereits `imported` oder `failed` gemeldet, sie ist nicht mehr genehmigt (abgelehnt, verschoben, angekommen), oder ihre Übergabe wurde abgebrochen | `FAILED_PRECONDITION` | `closed` |

`imported` und `failed` sind endgültig: Danach folgt keine Meldung mehr.
Der Administrator kann eine Anfrage, die Sie als fehlgeschlagen gemeldet
haben, erneut senden: Sie erhalten dann ein neues `request.fulfill` mit einer
neuen `request_id`. Das
Audit-Log schreibt die erste Ablehnung eines Plugins sofort und zählt die
der folgenden Minute in einem einzigen Eintrag: Ein Plugin, das IDs in einer
Schleife durchprobiert, fällt auf, ohne das Log zu fluten. Der Server bleibt
Herr der Anfrage: die Status, die Benutzer sehen, ihre Benachrichtigungen
und *verfügbar*, das nur ein Bibliotheksscan setzt, wenn der Titel ankommt.
`imported` sagt, dass Ihr Tool die Datei abgelegt hat; die Anfrage wird
beim nächsten Scan verfügbar.

Die Aufrufe an das Tool selbst laufen über
[`FetchLan`](#hostservice-what-the-plugin-can-call) an das Ziel, das der
Administrator freigegeben hat, beschränkt auf die `lan_routes` des
Manifests. Deklarieren Sie die Routen ab der Wurzel der API des Tools, nie
mit einem Präfix: Antwortet das Tool unter einem Pfad seines Hosts (ein
Radarr mit der URL Base `/radarr` oder ein Host, der seine Radarr-API unter
`/radarr` bereitstellt), gibt der Administrator ihn nach dem Port ein
(`http://192.168.1.20:8264/radarr`), der Server setzt ihn vor jeden Pfad,
den Sie angeben, und vergleicht die Routen mit dem Pfad dahinter: `POST /api/v3/movie`
erreicht `/radarr/api/v3/movie`, und dasselbe Plugin funktioniert mit oder
ohne Präfix. Sie sehen das Präfix nie: Eine Weiterleitung kommt ohne es
zurück. Für Radarr und Sonarr:

```yaml
capabilities: [request.fulfiller]
permissions: [network.lan]
lan_routes:
  - POST /api/v3/movie
  - POST /api/v3/series
  - GET /api/v3/qualityprofile
  - GET /api/v3/rootfolder
```

Größen, alle vom Server durchgesetzt:

| Was | Grenze |
|---|---|
| Inhalt eines `POST` über `FetchLan` | 1 MiB; darüber antwortet der Aufruf `INVALID_ARGUMENT` und nichts geht hinaus |
| Antwortinhalt, den `FetchLan` zurückgibt | 8 MiB, der Rest abgeschnitten (`truncated`) |
| `message` von `UpdateRequestStatus` und von `request_fulfill` | 500 Zeichen, gekürzt, in einer Zeile, Steuerzeichen entfernt |
| `external_ref` von `request_fulfill` | 200 Zeichen, ebenso gekürzt |
| `lan_routes` | 64 Einträge, jeder Pfad höchstens 256 Zeichen |

Auf einer Demo-Instanz sind die Bestimmung, die Aufrufe und die Meldungen
gesperrt.

### Import des Wiedergabeverlaufs { #watch-history-import }

Ein Plugin mit der Berechtigung `history.import` liest, was die Benutzer eines
anderen Medienservers gesehen haben, und übergibt es Evey, das die Medien und
die Profile selbst findet. In der Praxis liest es diesen Server über
[`FetchLan`](security-model.md#lan-destination-rules), also gibt es auch
`network.lan` an. Das Plugin kann mehrere Quellen haben (freigegebene Server,
jeder mit eigener Adresse, eigenem Schlüssel, eigener Bezeichnung und eigenem
Servertyp), und alles am Import gilt pro Quelle: die Zuordnung, die
Simulation, das Anwenden und der Bericht. Der Administrator steuert den Import
jeder Quelle: Er ordnet jeden ihrer Benutzer einem Evey-Benutzer und -Profil
zu, simuliert den Import, prüft,
was er ändern würde, und wendet ihn dann an
([Wiedergabeverlauf importieren](../plugins.md#import-watch-history-from-jellyfin-or-plex)).
Das Plugin wirkt nur an der Simulation mit; das Anwenden schreibt, was die
Simulation gezeigt hat, ohne das Plugin erneut zu fragen.
Das Plugin erhält zwei `OnEvent`. Beide Payloads tragen `source_id`, die zu
lesende Quelle, die an jeden Aufruf von `FetchLan` und `ImportWatchHistory`
weiterzugeben ist, und `server_kind`, was der Administrator über den Server
gesagt hat (`jellyfin`, `plex`), leer, wenn er es dem Plugin überlassen hat,
es herauszufinden:

| Ereignis | `payload_json` | Antwort (`handled: true`) |
|---|---|---|
| `history.users` | `{"source_id": "...", "server_kind": "..."}` | `history_users`: `users`, eine Liste von `HistoryUser` (siehe unten), die Benutzer des Quellservers, innerhalb von 60 Sekunden. Bei einem Fehler `error` mit einem Satz, den der Administrator liest. |
| `history.export` | `{"source_id": "...", "server_kind": "...", "source_user_id": "...", "source_user_name": "..."}` | Einmal pro zugeordnetem Quellbenutzer gesendet, einer nach dem anderen; der Server wartet bis zu 30 Minuten auf jede Antwort. Lesen Sie den Verlauf dieses Benutzers Seite für Seite aus der Quelle und rufen Sie für jeden Stapel `ImportWatchHistory` auf; antworten Sie dann `history_export` mit `sent`, der Zahl der übergebenen Einträge, und `error`, wenn der Export vorzeitig abgebrochen ist. |

Ein `HistoryUser` enthält, was der Administrator braucht, um den Benutzer zuzuordnen:

| Feld | Inhalt |
|---|---|
| `id`, `name` | ID und Name des Benutzers auf dem Quellserver. |
| `avatar_base64` | Das Bild des Benutzers, base64, klein (fragen Sie den Server nach etwa 96 px). Der Server behält es nur, wenn es dekodiert höchstens 32 KiB groß ist und seine Bytes ein PNG-, JPEG-, GIF- oder WebP-Bild sind; alles andere wird verworfen, und der Benutzer wird ohne Bild aufgeführt. Leer, wenn der Benutzer keines hat. |
| `audio_language`, `subtitle_language` | Die Spracheinstellungen des Benutzers, wie die Quelle sie speichert (`fre`, `en`, `pt-BR`); leer, wenn nicht gesetzt. Der Server bringt sie auf den zweibuchstabigen ISO-639-1-Code, den Evey speichert (`fre` und `fra` zu `fr`, `pt-BR` zu `pt`), und verwirft einen Wert, der keine Sprache bezeichnet (`und`, das `C.` von Plex). |
| `subtitle_mode` | Das eigene Wort der Quelle für ihren Untertitelmodus (`Always`, `OnlyForced` oder die Zahl von Plex), dem Administrator unverändert angezeigt, höchstens 32 Zeichen. |
| `has_parental_limit`, `parental_max_age` | Die Altersgrenze des Benutzers in der Quelle: `parental_max_age` ist die höchste Altersfreigabe, die der Benutzer sehen darf (`0` nur für alle Altersstufen), nur gelesen, wenn `has_parental_limit` gesetzt ist. Der Server behält ein Alter zwischen 0 und 99. |
| `blocked_tags` | Die für den Benutzer in der Quelle gesperrten Tags, höchstens 100, jeder um Leerraum bereinigt und nur einmal behalten. |
| `all_libraries`, `libraries` | Der Benutzer sieht alle Bibliotheken (`all_libraries`) oder nur `libraries`, jede ein `SourceLibrary` mit ihrem `name` und den Wurzelpfaden (`paths`) ihrer Ordner, so wie die Quelle sie sieht. Der Server ordnet jede der Evey-Bibliothek gleichen Namens zu (ohne Rücksicht auf Groß- und Kleinschreibung), sonst der, deren Ordner auf denselben Ordnernamen endet; eine, die er nicht zuordnen kann, wird als solche angezeigt. Keines von beiden zu senden sagt nichts: Der Server bietet dann keine Änderung des Bibliothekszugriffs an, nie "keine Bibliothek". |

Der Server liest `history.users` außerdem einmal zu Beginn jeder Simulation,
für die Sprachen, das Bild, die Altersbeschränkungen und die Bibliotheken, die
er in der Vorschau zeigt; ein Fehler dabei lässt sie nur weg.

`ImportWatchHistory` wird nur zwischen dem Start einer Simulation und ihrem
Ende angenommen, also in der Zeit, in der der Server auf die Antworten zu
`history.export` wartet, und nur mit der `source_id` dieser Simulation. Pro
Plugin läuft immer nur eine Simulation, gleich welche Quelle; die Vorschauen
zweier Quellen eines Plugins können nebeneinander auf den Administrator
warten. Es schreibt nichts: Die Einträge ergeben die Vorschau
der Simulation. Außerhalb dieses Fensters oder für eine andere Quelle antwortet er mit
`FAILED_PRECONDITION`, und auf einen Stapel von mehr als 500 Einträgen, mehr
als 50 Playlists oder eine Playlist mit mehr als 2000 Elementen mit
`INVALID_ARGUMENT`. Seine Antwort zählt die Einträge des Stapels:

| Feld | Einträge |
|---|---|
| `imported` | Einem Medium zugeordnet: in der Vorschau, geschrieben, wenn der Administrator sie anwendet. |
| `unmatched` | Deren Medium nicht in den Bibliotheken ist; im Bericht des Administrators aufgeführt. |
| `skipped_user` | Eines Quellbenutzers, den der Administrator nicht zugeordnet hat; nichts wird geschrieben. |
| `ignored` | Ohne etwas, das sich zu behalten lohnt: nicht abgespielt, weniger als eine Minute weit und weder Favorit noch Bewertung. |

Eine Seite der Quelle, die fehlschlägt, ist nicht das Ende der Bibliothek:
Brechen Sie ab und antworten Sie mit dem `error`, statt so zu antworten, als
wäre alles gesendet worden.

#### WatchRecord { #watchrecord }

Ein Eintrag ist das, was ein Quellbenutzer mit einem Film oder einer Episode
getan hat.

| Feld | Inhalt |
|---|---|
| `source_user_id` | Die ID des Benutzers auf dem Quellserver, so wie `history.users` sie aufgeführt hat. |
| `kind` | `movie` oder `episode`. |
| `ids` | Die **eigenen** IDs des Elements, Schlüssel `tmdb`, `imdb`, `tvdb`: die des Films oder die der Episode. Tragen Sie hier bei einer Episode nie die IDs der Serie ein. |
| `show_ids` | Nur Episode: die IDs der **Serie**, mit denselben Schlüsseln. |
| `title`, `original_title` | Der Titel des Films oder bei einer Episode der Titel der **Serie**, nie der der Episode. |
| `year` | Das Jahr des Films oder das erste Jahr der Serie; `0`, wenn unbekannt. |
| `season`, `episode` | Nur Episode. Staffel `0` sind die Specials. |
| `episode_end` | Nur Episode: die letzte Episode einer Datei, die mehrere enthält (`episode` 1, `episode_end` 2); sonst `0`. Ein Bereich wird auf 10 Episoden gekürzt. |
| `played` | Die Quelle zählt es als gesehen. |
| `position_ms`, `duration_ms` | Die Fortsetzungsposition und die Dauer, `int32`-Millisekunden (höchstens etwa 24 Tage); `0`, wenn es keine gibt oder sie unbekannt ist. |
| `play_count` | Wie oft es gesehen wurde. |
| `last_played_at` | Wann es zuletzt gesehen wurde, RFC 3339 (`2023-11-14T22:13:20Z`). Lassen Sie es leer, wenn die Quelle es nicht weiß: Tragen Sie dort nie den Zeitpunkt des Exports ein. |
| `source_item_id` | Die ID des Elements in der Quelle, für den Bericht. |
| `files` | Die Dateien des Elements, so wie die Quelle sie sieht, ein `SourceFile` pro Version: `path` (absolut, in der Quelle), `library_relative_path` (relativ zur Wurzel ihrer Quellbibliothek, mit `/` getrennt; leer, wenn unbekannt) und `size_bytes` (ein `double`, exakt bis 2^53; `0`, wenn unbekannt). |
| `favorite` | Der Benutzer hat das Element in der Quelle als Favorit markiert. |
| `rating` | Die eigene Meinung des Benutzers, auf die von Evey abgebildet: `1` gefällt, `-1` gefällt nicht, `0` keine. Bilden Sie nur eine ausdrückliche Meinung ab: Eine Quelle, die eine Wertung führt, bildet sie mit einer dokumentierten Regel ab (die offiziellen Plugins: nur ein Like oder Dislike von Jellyfin; bei Plex gefällt `8` und mehr, über `0` bis `2` gefällt nicht, der Rest keine). Der Server behält das Vorzeichen. |

Ein Eintrag kann nur `favorite` oder `rating` tragen, ohne Wiedergabe:
Senden Sie so die Favoriten und Meinungen des Benutzers, auch für ein nie
gesehenes Element.

#### SourcePlaylist { #sourceplaylist }

`playlists` trägt die Playlists des Benutzers mit Filmen und Episoden,
höchstens 50 pro Aufruf. Ein `SourcePlaylist` hat die `source_user_id`, ihre
`id` in der Quelle, ihren `name` und ihre `items` in Reihenfolge, höchstens
2000: jedes ein `WatchRecord`, der das Medium wie jeder Eintrag benennt
(`kind`, IDs, Titel, Nummern, `files`), dessen Wiedergabefelder nicht gelesen
werden. Eine Playlist, die über mehrere Aufrufe mit derselben `id` gesendet
wird, ist eine einzige, ihre Elemente werden angehängt. Der Server ordnet die
Elemente wie Einträge zu, behält die Reihenfolge und zählt die Elemente, die
er nicht findet; die Playlists eines Quellbenutzers sind auf 200 begrenzt.

Lassen Sie eine ID weg, die die Quelle nicht wirklich hat (`0`, `none`, eine
leere Zeichenkette), und schreiben Sie eine IMDb-ID in ihrer Form `tt...`.

Was der Server mit einem Eintrag tut:

- **Das Medium finden.** Die Datei kommt zuerst: ein `library_relative_path`,
  der dem Pfad einer Evey-Datei relativ zu ihrer Bibliothekswurzel entspricht
  (zuerst exakt, dann ohne Beachtung der Groß- und Kleinschreibung, wenn nur
  eine Datei passt), sonst derselbe Dateiname mit derselben Größe. Eine so
  gefundene Datei entscheidet über das Element, auch wenn die IDs des
  Eintrags woandershin zeigen; die Vorschau zählt solche abweichenden IDs zur
  Information, und eine über ihre Datei gefundene Episode braucht weder
  Staffel noch Nummer. Ohne Dateitreffer wird ein Film über seine IDs
  gesucht, dann über seinen Titel (oder Originaltitel) und sein Jahr; ein Film
  ohne Jahr wird nur über seine IDs gefunden. Eine Episode wird über ihre
  Serie gesucht (über `show_ids`, dann über Titel und Jahr der Serie), dann
  über ihre Staffel und Nummer und zuletzt über ihre eigenen `ids`. Jede
  gefundene Kopie des Mediums wird geschrieben, in jeder Bibliothek. Der
  Import ändert nie Eveys Metadaten oder Identifizierung.
- **Behalten, was zählt.** Ein Eintrag, der nicht abgespielt wurde und weniger
  als eine Minute weit ist, wird ignoriert. Eine Position bei 90 % oder mehr
  einer bekannten Dauer gilt als abgespielt. Ein abgespielter Eintrag markiert
  das Element als gesehen, mit einem Wiedergabezähler von mindestens eins, und
  behält seine Position nur, wenn sie hinter der ersten Minute liegt (ein
  erneutes Ansehen, das gerade läuft).
- **Nie zurückgehen.** Ein Eintrag setzt nie ein gesehenes Element zurück,
  senkt nie einen Wiedergabezähler und ersetzt nie ein neueres Datum: Denselben
  Import zweimal auszuführen ändert beim zweiten Mal nichts. Ein Eintrag ohne
  `last_played_at` überschreibt nie ein Datum, das Evey bereits hat.
- **Gegen Eveys eigenen Stand.** Pro Profil und Medium bleibt gesehen
  gesehen, wenn eine der beiden Seiten es sagt; die Fortsetzungsposition ist
  die des Imports nur, wenn sein Datum echt neuer ist als das von Evey, sonst
  bleibt die von Evey; die Wiedergabeanzahl ist die höhere der beiden, und
  eins mehr als die von Evey, wenn erst der Import das Medium als gesehen
  markiert; das Datum der letzten Wiedergabe ist das spätere. Ein Medium,
  dessen Ergebnis Eveys Stand ist, wie er ist, wird nicht geschrieben.
- **Auf Wunsch, pro Benutzer.** Neben dem Verlauf wählt der Administrator pro
  Quellbenutzer, was das Anwenden sonst noch schreibt, jedes standardmäßig
  nicht angehakt: Favoriten (hinzugefügt, nie entfernt), Likes (nur gesetzt,
  wo das Profil keine Meinung hat; eine andere Meinung in Evey bleibt),
  Playlists (nach Namen im Profil: als manuelle Playlist mit den gefundenen
  Elementen in Reihenfolge angelegt oder um die gefundenen Elemente ergänzt,
  die ihr fehlen; eine intelligente Playlist dieses Namens bleibt unberührt;
  Eveys Obergrenze von 500 Elementen gilt), das Bild (es ersetzt das des
  Profils), die Altersbeschränkungen (Alter und gesperrte Tags der Quelle
  ersetzen die des Profils, Kindersicherung eingeschaltet; die PIN und die
  Kinderprofil-Kennzeichnung werden nie angerührt, sodass bei einem Profil
  ohne PIN, das kein Kinderprofil ist, die Grenze erst greift, sobald eine
  PIN gesetzt ist) und der Bibliothekszugriff (des Evey-Nutzers, für jedes
  seiner Profile: auf die zugeordneten Bibliotheken beschränkt oder für alle
  aufgehoben; nicht angeboten, wenn zwei Quellbenutzer, die einem Evey-Nutzer
  zugeordnet sind, sich unterscheiden).
- **Genau das Gezeigte.** Das Anwenden schreibt die Werte der Vorschau und
  lehnt den ganzen Import ab (`FAILED_PRECONDITION`), wenn die Vorschau älter
  als eine Stunde ist, wenn sich die Zuordnung eines enthaltenen Benutzers
  geändert hat, wenn sich ein Wiedergabestand, den sie abdeckt, seit ihrer
  Berechnung in Evey geändert hat, oder wenn sich ein Profil, ein Benutzer
  oder eine Playlist geändert hat, in die es schreibt. Ein Favorit oder ein
  Like, der inzwischen in Evey gesetzt wurde, bleibt einfach erhalten. Eine
  Kategorie, die für einen Benutzer verlangt wird, der ausgeschlossen oder
  unbekannt ist oder bei dem nichts zu tun ist, wird abgelehnt
  (`INVALID_ARGUMENT`).

### Datenspeicher { #data-store }

Jedes Plugin hat einen dauerhaften Schlüssel-Wert-Speicher, ohne dass es eine
Berechtigung angeben muss: Cursor, Caches, der Zeitpunkt der letzten
Synchronisierung, alles, was einen Neustart überdauern soll. Werte sind
opake Zeichenketten; JSON kodieren Sie selbst. Die ID des Plugins
kommt vom authentifizierten Socket. Ein Plugin liest und schreibt also nur
seinen eigenen Namensraum, und der ganze Speicher wird mit dem Plugin
gelöscht.

| Methode | Zweck |
|---|---|
| `SetData(key, value, viewer)` | Einen Wert anlegen oder ersetzen. |
| `GetData(key, viewer)` | Liefert `value` und `found`. |
| `DeleteData(key, viewer)` | Einen Schlüssel entfernen. |
| `ListDataKeys(viewer)` | Die Schlüssel des Plugins. |

**Niemals ein Geheimnis hier speichern.** Der Datenspeicher liegt im
Klartext in der Datenbank. Ein API-Schlüssel, ein Passwort oder ein Token
gehört in ein Feld von `config_schema`, das als geheim markiert ist
(`type: password` oder `secret: true`): Diese verschlüsselt der Server.

Dieser Speicher gilt für das ganze Plugin. Daten **pro Benutzer** (eine
Einstellung der Person, die das Widget ansieht) liegen auf der Seite der
Oberfläche, über die Berechtigung `prefs` unten. Ein Backend erreicht sie,
während es eine [native Fläche](native-ui.md#answer-the-request) beantwortet:
Die Berechtigung `viewer` der Anfrage, als `viewer` an diese vier Aufrufe
übergeben, beschränkt sie auf die `prefs` dieses Zuschauers, dieselben Werte,
die `evey.prefs` liest. Lassen Sie `viewer` für den globalen Speicher leer;
eine unbekannte, abgelaufene oder fremde Berechtigung wird abgelehnt
(`PERMISSION_DENIED`).

## Frontend-API { #frontend-api }

Ein Oberflächenmodul läuft in einem Frame mit opakem Ursprung (opaque origin),
unter der Richtlinie `default-src 'none'`: kein Zugriff auf die Hostseite,
ihre Cookies oder ihren Speicher, kein Formular, kein Popup, und ein
`connect-src`, das auf die Hosts aus `external_fetch` über `https` begrenzt
ist. Alles andere läuft über `window.evey`, das vor dem Modul eingefügt
wird. Dasselbe Modul läuft unverändert in der Web-App und in den Apps für
Handy und Fernseher.

### `evey.onInit(callback)` { #eveyoninitcallback }

Wird einmal mit dem Kontext aufgerufen, den der Host schickt. Ein Callback,
der nach dem Eintreffen des Kontexts registriert wird, wird sofort
aufgerufen.

```js
evey.onInit(function (data) {
  // data.config          - die Konfigurationswerte des Plugins (config_schema)
  // data.context         - der Host-Kontext
  // data.locale          - die aktive Sprache, z. B. "en-US"
  // data.theme           - "dark" oder "light"
  // data.surface         - "web", "mobile" oder "tv"
  // data.suggestedHeight - nur home.section: die Höhe (px), die der Host empfiehlt
  // data.viewportHeight  - nur tv: die Höhe des Bereichs in dp
});
```

### `evey.navigate(path)` { #eveynavigatepath }

Führt die Host-Anwendung zu `path`. Nur die Präfixe `/home`, `/library`,
`/media`, `/player`, `/settings` und `/search` werden befolgt. Alles andere
(der Verwaltungsbereich, die Anmeldung, eine absolute URL) wird
stillschweigend verworfen.

### `evey.openExternal(url)` { #eveyopenexternalurl }

Öffnet eine öffentliche Katalogseite in einem neuen Browser-Tab: eine
`https`-Adresse auf `themoviedb.org` oder `imdb.com`, sonst nichts (jede
andere Adresse wird stillschweigend verworfen). Der Tab öffnet sich nur nach
einem Klick im Rahmen des Plugins, ein Plugin kann also keine Seiten von sich
aus öffnen. Nur im Web: die Telefon- und TV-Apps ignorieren den Aufruf. Ein
älteres Evey kennt ihn nicht; prüfen Sie
`typeof evey.openExternal === "function"`, bevor Sie einen Link anzeigen.

### `evey.toast(level, message)` { #eveytoastlevel-message }

Zeigt eine kurze Meldung (Toast) in der Oberfläche des Hosts. `level` ist
`"success"`, `"error"` oder `"info"`; `message` ist reiner Text, nach 200
Zeichen abgeschnitten; höchstens 3 Meldungen pro Sekunde werden angezeigt.

### `evey.resize(height)` { #eveyresizeheight }

Verlangt, dass der Slot `height` Pixel hoch ist, begrenzt auf 50 bis 800.
`0` klappt den Slot zu: Ein Widget, das nichts zu zeigen hat, nimmt keinen
Platz ein. Ein Widget in `home.section` öffnet sich ohne Zutun mit
`data.suggestedHeight`: Der Host kennt die Oberfläche, in der Ihr Widget
angezeigt wird, und empfiehlt die Höhe, die ein Startseiten-Widget dort hat.
So erhalten alle Widgets dieselbe Größe. Ändern Sie die Größe nur, wenn
Sie einen guten Grund dafür haben.

Eine `admin.nav`-Seite ignoriert `evey.resize`: Ihr Frame füllt das Fenster
von seiner Oberkante an und scrollt seinen eigenen Inhalt.

### `evey.prefs.*` (Berechtigung `prefs`) { #eveyprefs-permission-prefs }

Die Einstellungen des aktuellen Benutzers im eigenen Namensraum des
Plugins, an (dieses Plugin, diesen Benutzer) gebunden durch den Token, den
der Host für den Frame verwaltet. Jeder Aufruf gibt ein Promise zurück; fehlt die
Berechtigung, wird es abgelehnt. Einstellungen liegen wie der Datenspeicher
im Klartext: Legen Sie nie ein Geheimnis darin ab.

```js
await evey.prefs.set("units", "celsius");
const { value, found } = await evey.prefs.get("units");
const all = await evey.prefs.list();        // [{ key, value }]
await evey.prefs.delete("units");
```

### `evey.media.*` (Berechtigung `public`) { #eveymedia-permission-public }

Eine sichere Projektion der Medien: ID, Titel, Typ, Jahr, Inhaltsangabe,
URL des Posters und die öffentlichen Katalog-IDs eines Films oder einer Serie
(`tmdbId`, `0` wenn unbekannt, und `imdbId`, leer wenn unbekannt), damit ein
Plugin auf die TMDB- oder IMDb-Seite verlinken kann. Nie ein Stream, und weder
Dateipfad noch Größe, außer das Plugin hat auch `media.files` (siehe unten).

```js
const item  = await evey.media.get(id);
const page  = await evey.media.list({ libraryId });  // { items, total }
const data  = await evey.media.poster(id);  // das Poster als data:-URL
```

`list` liefert eine Seite mit höchstens 500 Einträgen, alle Typen gemischt
(Serien, Staffeln, Episoden...), außer `type` schränkt sie ein. Ein Plugin,
das die ganze Bibliothek braucht, fragt nach einem Typ und geht die Seiten
durch, bis es `total` Einträge hat:

```js
const page = await evey.media.list({ type: "MEDIA_ITEM_TYPE_MOVIE", page: 2, pageSize: 500 });
```

Mit der Berechtigung `media.files`, und nur wenn die ansehende Person
Administrator ist, trägt jeder Eintrag zusätzlich `filePath`, `fileSize`
(ein String, wie jede 64-Bit-Zahl der API) und `quality`: `width`, `height`,
`videoCodec`, `hdrType` (leer bei SDR), `bitDepth`, `bitrate` (Bit pro
Sekunde), `durationMs`, `container`, `audioCodec` und `audioChannels`, aus der
ersten Videospur und der Standard-Audiospur. Für alle anderen wird das Token
ohne diese Berechtigung ausgestellt und diese Felder bleiben leer: Ein Modul,
das allen gezeigt wird, darf sich nicht darauf verlassen, ihr Platz ist der
Slot `admin.nav`.

Unter derselben Regel trägt eine Serie, die selbst keine Datei besitzt,
`series`: `folder`, den tiefsten Ordner, der alle ihre Episodendateien
enthält, `seasons` und `episodes`, die nur zählen, was eine Datei hat, und
`size`, die Bytes all dieser Dateien (ein String). Bei einer Serie ohne
Episodendatei fehlt das Feld. Zwei Einträge derselben Serie, die in zwei Ordnern
liegen, lassen sich so unterscheiden.


`poster` liefert eine `data:`-URL, weil die Richtlinie des Frames verbietet,
ein Bild direkt vom Server zu laden. Nutzen Sie sie als Quelle eines `<img>`
oder als Textur.

### `evey.media.gaps()` (Berechtigung `media.gaps`) { #eveymediagaps-permission-mediagaps }

Was den Bibliotheken fehlt, von Evey berechnet: die bereits ausgestrahlten
Episoden der vorhandenen Serien, die nicht da sind, und die erschienenen Filme
der begonnenen Reihen. Was eine Serie oder Reihe enthält, erfährt Evey selbst
bei TMDB, in seinem eigenen Tempo (eine gespeicherte Antwort wird nach einer
Woche erneuert); ein Plugin ruft TMDB nie auf, es liest das Ergebnis.

```js
const { series, sagas } = await evey.media.gaps();
// series: [{ seriesId, title, year, tmdbId, imdbId, fromCatalog, seasons: [{ season,
//   whole, episodes: [{ episode, title, airDate }] }] }]
// sagas: [{ collectionId, name, tmdbId, owned,
//   missing: [{ title, releaseDate, posterUrl, tmdbId, requestStatus }] }]
```

Nur Erschienenes zählt: Eine Episode oder ein Film ohne Datum oder mit einem
Datum nach heute fehlt noch nicht, und Specials (Staffel 0) bleiben außen vor.
Eine Serie, die TMDB nicht kennt, wird nach den Lücken ihrer eigenen
Nummerierung gelistet (`fromCatalog` falsch): fehlende Episoden unter der
höchsten vorhandenen, fehlende Staffeln unter der höchsten vorhandenen
(`whole`, ohne Episodenliste). Nur in der Sitzung eines Administrators, wie
`media.files`.

`tmdbId` (eine Serie, eine Saga, jeder fehlende Film) und `imdbId` (eine Serie)
sind die öffentlichen Katalog-IDs, `0` oder leer wenn unbekannt, damit ein
Befund auf seine TMDB- oder IMDb-Seite verlinken kann.

`requestStatus`, an jedem fehlenden Film, sagt, ob eine offene Medienanfrage
ihn verlangt: `none`, `pending` (wartet auf die Antwort des Administrators
oder wurde zurückgestellt) oder `approved`. Nur der Status wird genannt, nie
wer angefragt hat.

### `evey.media.catalogPoster(url)` (Berechtigung `media.gaps`, nur Slot `admin.nav`) { #eveymediacatalogposterurl-permission-mediagaps-slot-adminnav-only }

Das Poster eines Films, der nicht in der Bibliothek ist, als `data:`-URL. Ein
fehlender Film aus `evey.media.gaps()` trägt eine `posterUrl` auf dem
Bild-Host des Katalogs, die der Frame laut seiner Richtlinie nicht laden
darf; die Host-Seite holt sie stattdessen.

```js
const src = await evey.media.catalogPoster(film.posterUrl);
```

Nur eine Form von URL wird akzeptiert:
`https://image.tmdb.org/t/p/<size>/<file>`, wobei die Größe `original` oder
`w` gefolgt von Ziffern ist und die Datei ein einzelner Name aus Buchstaben,
Ziffern, `_` und `-`, der auf `.jpg`, `.jpeg`, `.png` oder `.webp` endet.
Kein anderer Host, kein Port, keine Zugangsdaten, keine Query, kein Fragment,
kein längerer Pfad. Evey ruft nicht die erhaltene Zeichenkette ab: Es baut
die URL aus dem Dateinamen neu, immer in der Größe 342 px, und ruft sie ohne
Cookie und ohne Referrer ab, ohne einer Weiterleitung zu folgen. Die Antwort
muss ein Bild von höchstens 2 MB sein.

Das Promise wird mit `no poster` abgelehnt, wenn der Bild-Host keines hat,
mit einem Verwendungsfehler für jede andere URL, und mit
`method not permitted` überall außer auf einer `admin.nav`-Seite eines
Plugins, dem `media.gaps` gewährt wurde, im Browser.

### `evey.media.trash(ids)` (Berechtigung `media.trash`, nur Slot `admin.nav`) { #eveymediatrashids }

Bittet Evey, Mediendateien in den Papierkorb ihrer Bibliothek zu verschieben.
Das Plugin bittet nur: Evey zeigt eine eigene Bestätigung, gebaut aus seinem
eigenen Datensatz jedes Eintrags (Titel, Jahr, Pfad, Größe, Qualität), nie aus
dem, was das Plugin geschickt hat, und nichts bewegt sich, bevor der
Administrator dort Ja sagt.

```js
const res = await evey.media.trash([id1, id2]);
// { trashed: [{ id, trashedPath, pending }], failed: [{ id, message }] }
```

Bei Ja wandert jede Datei, mit Untertiteln und `.nfo`, nach `.evey-trash` im
Stammverzeichnis ihrer Bibliothek, unter demselben relativen Pfad, und der
Eintrag verschwindet aus Evey. Nichts wird von der Festplatte gelöscht: Der
Administrator leert den Ordner, und eine zurückgelegte Datei kommt beim
nächsten Scan wieder. Nur Filme und Episoden: Eine Serie ist ein Ordner. Das
Promise wird mit `cancelled` abgelehnt, wenn der Administrator Nein sagt, und
mit `method not permitted` überall außer auf einer `admin.nav`-Seite eines
Plugins mit `media.trash` im Browser (die Handy- und TV-Apps bieten es noch
nicht an). Eine Ablehnung pro Datei (schreibgeschütztes Laufwerk, Datei schon
weg) kommt in `failed` zurück. `pending` ist wahr, wenn die Datei im
Hintergrund in einen Papierkorb auf einer anderen Platte kopiert wird: Der
Eintrag bleibt in `evey.media.list`, bis die Kopie vollständig ist, und die
Administratoren werden in jedem Fall benachrichtigt.

Ein zweites Argument sagt, warum, für die Liste des Papierkorbs:

```js
await evey.media.trash([id1, id2], {
  reason: "duplicate",       // "duplicate" | "duplicate_episode" | "manual"
  kept: { [id1]: keptId },   // id1 goes, keptId is the copy that stays
});
```

`reason` und `kept` werden mit jeder Datei im Papierkorb festgehalten und
kommen aus `evey.media.trashed()` als `reason` und `keptPath` zurück. Sie
ändern nichts an dem, was die Bestätigung zeigt: Das bleibt Eveys eigener
Datensatz. `reason` ist einer der drei Werte; jeder Schlüssel von `kept` ist
eine ID des Aufrufs, und sein Wert die ID eines anderen Mediums, der Kopie,
die behalten wurde. Alles andere wird vor der Bestätigung abgelehnt.
`trash(ids)` allein funktioniert wie bisher.

`evey.media.restore(paths)` macht das rückgängig, unter derselben Regel: Aus
den `trashedPath`-Werten legt Evey jede Datei samt Untertiteln an ihren Platz
zurück und scannt die Bibliothek, sodass der Titel wiederkommt, als neuer
Eintrag, erneut anhand des Namens erkannt (der Wiedergabestand des alten
Eintrags wird nicht wiederhergestellt). Das Ergebnis ist `{ restored: [{
trashedPath, restoredPath }], failed: [...] }`; Evey lehnt jeden Pfad außerhalb
eines Bibliotheks-Papierkorbs ab, ebenso einen inzwischen belegten Platz.
Keine Bestätigung: Es wird nichts zerstört.

Ein Aufruf nimmt 1 bis 200 IDs für `trash` und 1 bis 200 Pfade für
`restore`; eine längere Liste wird als Ganzes abgelehnt, ein Plugin schickt
sie also in mehreren Aufrufen. Es ist immer nur eine Bestätigung offen: Ein
Aufruf, während eine offen ist, wird abgelehnt.

Eine Liste kostet zwei Anfragen, egal wie lang sie ist: Evey liest alle
Einträge in einem Aufruf (`POST /api/v1/admin/media/trash/preview`) und
verschiebt sie bei Ja in einem weiteren (`POST /api/v1/admin/media/trash`),
auf dem Server eine Datei nach der anderen. Auch eine Wiederherstellung ist
ein Aufruf (`POST /api/v1/admin/media/trash/restore-batch`), gefolgt von
einem Scan pro Bibliothek, die eine Datei zurückbekommen hat. Ein Eintrag,
der nicht in den Papierkorb kann (er ist nicht mehr in der Bibliothek, er ist
ein Ordner, seine Datei liegt außerhalb der Ordner ihrer Bibliothek), wird
ausgegraut mit dem Grund gezeigt und kommt in `failed` zurück; kann keiner
dorthin, wird das Promise ohne Bestätigung abgelehnt.

Jede Bestätigung nennt das Plugin, das bittet, so wie Evey es führt. Ihre
Bestätigungsschaltfläche wird etwa eine Sekunde nach dem Öffnen aktiv, und
nach einem `cancelled` kann dasselbe Plugin zwei Sekunden lang keine
Bestätigung öffnen: Ein Aufruf in dieser Zeit wird mit
`a confirmation was just refused` abgelehnt. Verlässt der Administrator die
Seite, während eine bestätigte Aktion läuft, läuft die Aktion zu Ende und das Promise
wird trotzdem mit ihrem echten Ergebnis erfüllt.

### `evey.media.trashed()` (Berechtigung `media.trash`, nur Slot `admin.nav`) { #eveymediatrashed-permission-mediatrash-slot-adminnav-only }

Listet, was die Papierkorb-Ordner aller Bibliotheken jetzt enthalten, die
größten zuerst. Ein Lesezugriff, ohne Bestätigung, unter derselben Regel wie
`evey.media.trash`.

```js
const { items, totalSize } = await evey.media.trashed();
// items: [{ trashedPath, originalPath, libraryId, libraryName,
//           size, companions, companionsSize, trashedAt,
//           title, year, itemType, seriesTitle, season, episode,
//           reason, keptPath, trashedBy, pluginId, hasPoster,
//           tmdbId, imdbId }]
```

`trashedPath` ist das, was `restore` und `purge` nehmen, `originalPath` der
Ort, an dem die Datei lag. `size` ist die Datei allein, in Bytes;
`companions` zählt die Untertitel und die `.nfo`, die ihr folgen, und
`companionsSize` deren Bytes; `totalSize` summiert alles Gelistete.
`trashedAt` ist der Zeitpunkt, zu dem die Datei in den Papierkorb kam
(RFC 3339), soweit die Platte es verrät. Eine Datei, die noch in einen
Papierkorb-Ordner auf einer anderen Platte kopiert wird, erscheint erst,
wenn die Kopie vollständig ist.

Jeder Eintrag trägt außerdem, was Evey festgehalten hat, als die Datei in den
Papierkorb kam: `title` und `year`; `itemType`, `movie` oder `episode`; bei
einer Episode `seriesTitle`, `season` und `episode`; `reason`, wie der
Aufruf ihn angegeben hat; `keptPath`, wo die stattdessen behaltene Kopie
liegt; `trashedBy`, wer sie in den Papierkorb gelegt hat, und `pluginId`,
das Plugin, das darum gebeten hat; `tmdbId` und `imdbId`; und `hasPoster`,
ob `evey.media.trashedPoster` ein Bild dafür hat. Ein Feld, das Evey nicht
festgehalten hat, ist leer oder `0`: Eine von Hand in den Ordner gelegte
Datei hat keines davon.

### `evey.media.trashedPoster(trashedPath)` (Berechtigung `media.trash`, nur Slot `admin.nav`) { #eveymediatrashedpostertrashedpath-permission-mediatrash-slot-adminnav-only }

Das Poster einer Datei im Papierkorb, als `data:`-URL, für einen Eintrag,
dessen `hasPoster` wahr ist: Der Eintrag hat die Bibliothek verlassen, also
kennt `evey.media.poster` ihn nicht mehr.

```js
const src = await evey.media.trashedPoster(item.trashedPath);
```

Ein Lesezugriff, ohne Bestätigung, unter derselben Regel wie
`evey.media.trash`. Das Promise wird mit `no poster` abgelehnt, wenn Evey
keines aufbewahrt hat.

### `evey.media.purge(paths)` (Berechtigung `media.trash`, nur Slot `admin.nav`) { #eveymediapurgepaths-permission-mediatrash-slot-adminnav-only }

Bittet Evey, Dateien aus dem Papierkorb endgültig von der Festplatte zu
löschen: 1 bis 500 `trashedPath`-Werte, oder `{ all: true }` für alles, was
der Papierkorb enthält.

```js
const res = await evey.media.purge([trashedPath1, trashedPath2]);
const all = await evey.media.purge({ all: true });
// { purged: [trashedPath], freedBytes, failed: [{ trashedPath, message }] }
```

Das Plugin bittet nur. Evey liest den Papierkorb in diesem Moment erneut und
zeigt seine eigene Bestätigung aus dieser Liste, nie aus dem, was das Plugin
geschickt hat: wie viele Dateien, der frei werdende Platz, ursprünglicher
Pfad, Größe und Bibliothek jeder Datei, und dass das Löschen nicht rückgängig
zu machen ist. Ein Pfad, den Evey nicht mehr im Papierkorb findet, wird vor
der Frage aussortiert; bleibt keiner übrig, oder ist der Papierkorb leer,
wird das Promise ohne Bestätigung abgelehnt. Bei Ja löscht Evey genau die
Dateien, die es gezählt hat, jede mit ihren Untertiteln und ihrer `.nfo`:
Eine Datei, die in den Papierkorb kam, während die Bestätigung offen war,
bleibt. Das Promise wird bei Nein mit `cancelled` abgelehnt, und mit
`method not permitted` unter derselben Regel wie `evey.media.trash`. Eine
Datei, die nicht gelöscht werden konnte, kommt in `failed` zurück.

Die Bestätigung listet die Dateien, die ersten 500, wenn es mehr sind, und
zählt immer alle: Titel, Summe und Schaltfläche nennen die volle Zahl, und
ein Ja löscht jede gezählte Datei, ob gelistet oder nicht.

### `evey.media.mergeSeries(pair)` (Berechtigung `media.merge`, nur Slot `admin.nav`) { #eveymediamergeseriespair-permission-mediamerge-slot-adminnav-only }

Bittet Evey, zwei Einträge derselben Serie zusammenzuführen, die in derselben
Bibliothek liegen. `pair` ist `{ from, into }`: Die Episodendateien von
`from` werden in den Ordner von `into` verschoben, und `from` verlässt die
Bibliothek, sobald es leer ist. Beide sind Serien-IDs, wie
`evey.media.list()` sie liefert.

```js
const res = await evey.media.mergeSeries({ from: duplicateId, into: keptId });
// { moved:   [{ episodeId, season, episode, fromPath, toPath }],
//   skipped: [{ episodeId, season, episode, fromPath, state }],
//   failed:  [{ episodeId, fromPath, message }],
//   sourceRemoved, rescan? }
```

Das Plugin bittet nur und nennt nichts außer den beiden IDs. Evey ermittelt
die Zusammenführung selbst und zeigt seine eigene Bestätigung daraus, nie aus
dem, was das Plugin geschickt hat: den Eintrag, der geleert wird, und den,
der aufnimmt, jeweils mit Titel, Jahr und Ordner; jede Datei, die verschoben
wird, mit ihrem Ziel, ihrer Größe und der Zahl der Untertitel und `.nfo`, die
mitgehen; die Episoden, die bleiben, wo sie sind, jede mit dem Grund; und
dass die Dateien auf der Festplatte verschoben werden und der geleerte
Eintrag die Bibliothek verlässt. Bei Ja verschiebt Evey die Dateien, und jede
verschobene Episode gehört danach mit ihrem Wiedergabeverlauf zu `into`. Es
wird keine Datei gelöscht.

`moved` listet die Episoden, deren Datei verschoben wurde. `skipped` listet
die, die im Ordner von `from` geblieben sind, mit dem `state`, der sie dort
gehalten hat: `conflict_episode` (`into` hat diese Staffel und Episode
bereits), `conflict_path` (am Ziel liegt eine Datei im Weg), `no_file` (die
Episode hat keine Datei) oder `outside_library` (ihre Datei liegt außerhalb
der Ordner der Bibliothek). `failed` listet die Dateien, die Evey nicht
verschieben konnte. `sourceRemoved` ist wahr, wenn `from` nichts mehr
enthielt und die Bibliothek verlassen hat; der Eintrag bleibt, wenn eine
Episode ausgelassen wurde oder fehlgeschlagen ist.

Zwei weitere Zustände können eine Episode an ihrem Platz halten:
`unreadable_name` (Evey kann den Dateinamen nicht so umschreiben, dass er zu
`into` passt) und `missing_file` (Eveys Katalog führt eine Datei, die nicht
mehr auf der Festplatte liegt). Wenn eine Episode `missing_file` trägt, sagt
die Bestätigung, dass der Katalog für diese Dateien nicht mehr aktuell ist,
und bietet dem Administrator neben ihren anderen Schaltflächen einen Scan der
Bibliothek an. Startet der Administrator den Scan, wird nichts
zusammengeführt, und das Promise wird mit `rescan: true` erfüllt, mit nichts
in `moved` und den Episoden, die geblieben wären, in `skipped`: Fragen Sie
erneut, sobald der Scan aufgeholt hat. `rescan` fehlt in jeder anderen
Antwort. Wenn jede Episode bleibt, weil `into` sie bereits hat, sagt die
Bestätigung dem Administrator, dass er die nicht gewünschte Kopie auf der
Seite, die gefragt hat, in den Papierkorb legen kann.

Manche Paare lassen sich gar nicht zusammenführen. Die Bestätigung sagt dann
nur, warum, bietet nichts zu bestätigen, und sobald der Administrator sie
schließt, wird das Promise mit `media.mergeSeries refused: <state>`
abgelehnt, wobei der Zustand `not_found` (ein Eintrag ist nicht mehr in der
Bibliothek), `not_series`, `same_entry`, `different_library`,
`different_series` oder `no_folder` (Evey hat keinen Serienordner auf der
Festplatte gefunden) ist. Wenn das Paar zusammengeführt werden kann, aber
jede Episode bleiben würde, listet die Bestätigung die Gründe, und das
Schließen erfüllt das Promise mit allem in `skipped`, ohne dass etwas verschoben wird.

Das Promise wird bei Nein mit `cancelled` abgelehnt, und mit
`method not permitted` überall außer auf einer `admin.nav`-Seite eines
Plugins, dem `media.merge` gewährt wurde, im Browser. `from` und `into`
müssen zwei verschiedene, nicht leere IDs sein, sonst wird der Aufruf
abgelehnt, bevor irgendetwas gefragt wird. Wenn Evey die Zusammenführung
nicht ermitteln kann, wird das Promise mit der Meldung des Servers abgelehnt;
wenn die Zusammenführung selbst als Ganzes fehlschlägt, sagt die Bestätigung
es dem Administrator, und das Promise wird danach mit derselben Meldung
abgelehnt. Sie teilt sich die einzige Bestätigung von `evey.media.trash`: Ein
Aufruf, während eine offen ist, wird abgelehnt.

### `evey.media.request(items)` (Berechtigung `media.request`, nur Slot `admin.nav`) { #eveymediarequestitems-permission-mediarequest-slot-adminnav-only }

Bittet Evey, Filme anzufragen, die den Bibliotheken fehlen, damit die
[Automatisierungen](../administration/automations.md) des Administrators sie
an das Tool senden, das Filme beschafft. Nur Filme, jeder benannt durch seine
TMDB-ID, wie `evey.media.gaps()` sie liefert:

```js
const res = await evey.media.request([
  { type: "movie", tmdbId: 603 },
  { type: "movie", tmdbId: 604 },
]);
// { requested: [{ type, tmdbId, requestId }],
//   skipped:   [{ type, tmdbId, reason }],
//   failed:    [{ type, tmdbId, message }],
//   automations }
```

Das Plugin bittet nur. Evey löst jede ID selbst auf (Titel, Jahr, Poster, aus
dem, was es von der Saga gespeichert hat, sonst von TMDB) und zeigt daraus
seine eigene Bestätigung, nie aus dem, was das Plugin gesendet hat: die Filme,
die es anfragen wird, und ausgegraut die, die es auslässt, mit dem Grund. Bei
Ja erstellt Evey pro Film eine Medienanfrage, bereits genehmigt, im Namen des
Administrators, und jede Automatisierung auf `media.request.approved`, die
auf Filme passt, erhält sie. Evey selbst lädt nichts herunter.

`skipped` listet die ausgelassenen Filme und warum: `already_requested` (eine
offene Anfrage existiert, egal von wem), `in_library` (die Bibliotheken haben
den Film) oder `unknown` (Evey konnte die ID nicht auflösen). `failed` listet
die Filme, deren Anfrage nicht gespeichert werden konnte. `automations` ist
die Zahl der aktiven Automatisierungen, die eine genehmigte Filmanfrage
erhalten: Bei `0` warnt die Bestätigung, dass die Anfragen genehmigt werden,
aber nichts sie weiterleitet, und der Administrator kann trotzdem Ja sagen.

Ein Aufruf nimmt 1 bis 50 Einträge; eine längere Liste wird ganz abgelehnt,
und ein doppelt genannter Film zählt einmal. Eine Serie (`type: "tv"`) wird
mit `series are not supported yet` abgelehnt: Eine Anfrage nennt keine
Staffeln. Das Promise wird bei Nein mit `cancelled` abgelehnt, und mit
`method not permitted` überall außer auf einer `admin.nav`-Seite eines
Plugins mit `media.request` im Browser. Kann kein Film des Aufrufs angefragt
werden, listet die Bestätigung nur die Gründe, und ihr Schließen erfüllt das
Promise mit allem in `skipped`. Sie teilt die einzige Bestätigung von
`evey.media.trash`: Ein Aufruf, während eine offen ist, wird abgelehnt.

Ein Film trägt `lookup_failed`, in der Bestätigung und in `skipped`, wenn
Evey ihn nicht in seinem gespeicherten Katalog hat und TMDB nicht geantwortet
hat: Anders als bei `unknown` kann eine spätere Anfrage gelingen. In
`requested` kann `requestId` die ID einer früheren Anfrage des Administrators
sein, die Evey wieder geöffnet hat, für einen Film, der ankam und die
Bibliothek dann wieder verließ.

### `evey.assets.read(path)` { #eveyassetsreadpath }

Liest eine der eigenen Dateien des Plugins aus `web_root`, über den
relativen Pfad, als `data:`-URL: Eine Datei, die das Backend zur Laufzeit
geschrieben hat, wird im Frame nutzbar, ohne Probleme mit fremden Ursprüngen.
Nur die eigenen Dateien des Plugins sind erreichbar.

### `evey.config.save(values)` (nur Slot `admin.plugin.config`) { #eveyconfigsavevalues }

Schreibt die Server-Konfiguration des Plugins, also die Werte, die ein
Administrator zu `config_schema` setzt. Die übergebenen Schlüssel werden in die
gespeicherte Konfiguration eingemischt, die übrigen Schlüssel bleiben, wie sie
sind, und der Server prüft das Ergebnis genau wie beim generierten Formular
gegen das Schema. Die Werte sind Strings, wie im Formular. Das Promise wird mit
`{ values }` erfüllt, der gespeicherten Konfiguration (geheime Felder
maskiert), und mit der Meldung des Servers abgelehnt, wenn ein Wert
zurückgewiesen wird. Überall außer in `admin.plugin.config` wird der Aufruf
abgelehnt.

```js
await evey.config.save({ city: "Brest", lat: "48.39", lon: "-4.49" });
```

Die aktuellen Werte kommen in `onInit` als `config` an, wie in jedem Slot.

### Auf einem Fernseher { #on-a-television }

Die TV-App führt das Modul in einer WebView aus, und einiges, das im Browser
gilt, gilt dort nicht mehr:

- **Richten Sie die Größe nicht nach Ihrem eigenen Viewport.** In der
  WebView ist `window.innerHeight` der Slot, den der Host Ihnen gerade
  zugeteilt hat. Richten Sie sich nach `data.viewportHeight` oder
  `data.suggestedHeight`.
- **Kein Fokus, kein Zeiger.** Das Widget bekommt nie den Fokus des
  Steuerkreuzes, und es gibt kein Hover. Alles Interaktive gehört auf die
  Web- und Handy-Oberflächen.
- **Halten Sie Text von den Rändern fern.** Fernseher schneiden den Rand ab
  (Overscan): Lassen Sie an jeder Seite etwa 5 % der Breite und Höhe frei.
- **Testen Sie WebGL auf einer echten Box.** Ein Shader läuft auf der GPU
  und dem Treiber der Box, nicht auf denen Ihres Rechners; halten Sie
  Rauschkoordinaten begrenzt. [eveyproject/evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) ist das
  Referenz-Widget für all das.

## Slots { #slots }

| Slot | Wo er erscheint |
|---|---|
| `home.section` | Ein Inhaltsbereich auf der Startseite |
| `home.hero` | Der Bereich des großen Banners auf der Startseite |
| `library.sidebar` | Ein Seitenleistenbereich in den Bibliotheksansichten |
| `media.detail.sidebar` | Ein Seitenleistenbereich auf der Detailseite eines Mediums |
| `player.overlay` | Eine Ebene über dem Videoplayer |
| `settings.user.appearance` | Der Bereich Darstellung in den Benutzereinstellungen |
| `sidebar.bottom` | Der untere Teil der Hauptnavigation |
| `admin.nav` | Ein Eintrag im Verwaltungsmenü, der die eigene Seite des Plugins öffnet |
| `admin.plugin.config` | Das eigene Konfigurationspanel des Plugins, in seiner Karte auf dem Verwaltungsbildschirm der Plugins |

`admin.nav` und `admin.plugin.config` sind die einzigen Slots im
Verwaltungsbereich. Keiner von beiden fügt etwas in bestehende
Verwaltungsbildschirme ein: `admin.nav` ergänzt einen Menüeintrag, der die
Seite des Plugins im selben Sandbox-Frame öffnet, auf einer Route nur für
Administratoren; `admin.plugin.config` ersetzt das aus `config_schema`
generierte Formular innerhalb der eigenen Karte des Plugins, für einen Wert,
den ein einfaches Feld schlecht auswählen kann (etwa eine Stadt unter
gleichnamigen). Die Anforderung eines der beiden erscheint in der Übersicht der
Änderungen, die bestätigt werden müssen. Jeder andere Slot `admin.*`,
`login.*`, `setup.*` und `profile.security.*` wird bei der Installation
abgelehnt.

## Capabilities { #capabilities }

Eine Capability gibt die Rolle an, die das Plugin nach eigener Angabe erfüllt:
`metadata.provider`, `request.fulfiller`, `media.read`, `media.write`,
`webhook.receiver` oder `notification.sender`. Der Installer prüft den
Namen, der Administrator sieht die Liste in der Vorschau und jede Ergänzung
beim Update, und das Sicherheits-Dashboard hält sie fest. Der Server leitet
anhand von zweien davon weiter: Ein `metadata.provider` erhält die
[Metadatenanfragen](#metadata-requests) und darf `UpdateMetadata` aufrufen;
ein vom Administrator bestimmter `request.fulfiller` erhält die genehmigten
[Medienanfragen](#media-requests) und darf `UpdateRequestStatus` aufrufen.
Die anderen leiten heute nichts weiter; ein `webhook.receiver` erhält keine
eingehende Anfrage. Was ein Plugin wirklich tun kann, entscheiden seine
**Berechtigungen**.

## Berechtigungen der Oberfläche { #permissions-of-the-interface }

`public` und `prefs` werden wie die anderen unter `permissions` angegeben.
Sie gewähren dem Backend-Prozess nichts; sie schalten `evey.media.*` und
`evey.prefs.*` im Frame frei. Der Frame erhält nie einen Token: Der Host stellt
einen Token für fünf Minuten aus, begrenzt auf (Plugin, Benutzer), und
leitet die Aufrufe weiter. Der Server lehnt standardmäßig jede Methode ab,
die die Bereiche des Tokens nicht nennen
([ADR-0012](https://github.com/eveyproject/evey/blob/master/docs/adr/0012-plugin-token-deny-by-default.md)).

!!! note "Was ein Plugin nie verlangen kann"
    `admin.*`, `auth.*`, `system.*`, `user.write` und `library.write` sind
    fest gesperrt: Ein Manifest, das sie nennt, wird abgelehnt, ein Token
    kann sie nie tragen, und Verwaltungsmethoden lehnen einen Plugin-Token
    ab, egal welche Bereiche er hat.

## Beispiele { #examples }

`examples/plugins/` enthält funktionierende Plugins im aktuellen
Manifestformat: Vorlagen in Node.js und Python (`nodejs-example`,
`python-example`), einen Metadatenanbieter (`metadata-example`), einen
Webhook-Empfänger (`webhook-receiver`), den Datenspeicher mit den
Berechtigungen `public` und `prefs` und dem Slot `admin.nav` (`data-demo`) und
einen Rundgang durch alle Feldtypen von `config_schema`, mit einer
`admin.nav`-Seite (`config-demo`). `make plugin-zips` packt sie alle. Die
Plugins und Themes des Projekts - das Wetter-Widget, CShell, Dark Blue und die
anderen - liegen jeweils in einem eigenen Repository unter [eveyproject](https://github.com/eveyproject).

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
host RPCs and permissions: internal/adapters/driving/grpcapi/plugin_interceptor.go ; fetch_lan.go - FetchLan (maxLanBodyBytes, methodOverrideHeaders) ; domain/plugin/lan_routes.go - lan_routes (ParseLanRoute, LanRouteAllowed) ; request_status.go - UpdateRequestStatus ; app/mediarequest/fulfiller.go - request.fulfill (FulfillEvent, fulfillAskTimeout, fulfillGiveUp, PlainText) ; import.go - ImportWatchHistory ; pluginhost/host_server.go - Log, GetConfig, SetConfig (maxConfigKeys, maxConfigKeyLen, maxConfigValueLen), EmitEvent (pluginEmittedEvent.EventName), GetMediaItem, GetMediaStreams, ListMediaItems, mediaItemToProto, UpdateMetadata (maxPluginTextField, normalizePluginLocale, library.CheckPluginTextQuota: MaxPluginTextLocalesPerItem, MaxPluginTextRows, MaxPluginTextBytes), GetUserPreferences (Unimplemented), UnimplementedHostServiceServer ; fetch.go - Fetch, maxFetchBytes, fetchTimeout
proto: proto/plugin/v1/plugin_api.proto - PluginService, HostService, InitRequest, FetchRequest, FetchResponse, MediaItem
frame policy: internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy ; frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc, ALLOWED_NAV_PREFIXES, SLOT_MAX_HEIGHT, clampSlotHeight, TOAST_MAX, TOAST_WINDOW_MS, TOAST_MAX_LENGTH ; frontend/packages/client/src/web/PluginIframe.tsx - MIN_SLOT_HEIGHT, suggestedSlotHeight ; frontend/packages/client/src/native/PluginWebView.tsx (surface)
bridge: frontend/packages/client/src/plugins/bridgeScript.ts - EveyBridge ; pluginRpc.ts - pluginRequestFor
slots: internal/domain/plugin/slots.go - AllowedSlots
token, deny by default: internal/app/plugin/token_service.go - PluginTokenTTL ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes, forbiddenPrefix ; docs/adr/0003-plugin-scoped-tokens.md ; docs/adr/0012-plugin-token-deny-by-default.md
examples: examples/plugins/* ; Makefile - plugin-zips
-->
