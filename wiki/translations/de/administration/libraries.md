---
source_sha: fb8b412a6009568c69470d1bbcbab5eb3e1f41d193400b42bfaa706c97c66aaf
reviewed: true
---
# Bibliotheken und Metadaten { #libraries-and-metadata }

Eine **Bibliothek** ist eine Art von Medien (Filme, Serien, Musik oder Fotos)
in einem oder mehreren Ordnern. Evey liest die Ordner, erkennt jede Datei an
ihrem Namen und holt ihre Angaben aus dem Internet: Titel, Inhaltsangabe,
Poster, Besetzung, Bewertungen. Diese Angaben heißen **Metadaten**. Für Filme
und Serien kommen sie von The Movie Database (TMDB), einer kostenlosen
Online-Filmdatenbank.

Die drei Dinge, die Sie zuerst tun, stehen auf dieser Seite auch zuerst: eine
Bibliothek hinzufügen, Ihre Dateien benennen, eine falsche Zuordnung
korrigieren. Danach folgen: wie Scans funktionieren, Musik und Fotos,
Sammlungen und die Quellen der Metadaten.

<figure class="evey-shot" markdown="span">
  ![Verwaltung → Bibliotheken auf dem Demo-Server](../images/admin-libraries.webp){ loading=lazy }
  <figcaption><strong>Verwaltung → Bibliotheken</strong>: eine Zeile pro Bibliothek, mit ihren Ordnern, der Zahl ihrer Einträge und ihrem letzten Scan (Oberfläche auf Englisch).</figcaption>
</figure>

## Eine Bibliothek hinzufügen { #add-a-library }

1. **Verwaltung → Bibliotheken → Bibliothek hinzufügen**.
2. Geben Sie ihr einen **Name** und einen **Typ**. Halten Sie Filme und
   Serien in getrennten Bibliotheken: Der Typ sagt dem Scanner, wonach er
   suchen soll.
3. Wählen Sie unter **Pfade** einen Ordner aus der Liste, oder wählen Sie
   **Benutzerdefinierten Pfad eingeben...**, um einen einzutippen. Mit
   **+ Pfad hinzufügen** fügen Sie derselben Bibliothek einen zweiten Ordner
   hinzu.
4. Drücken Sie auf **Bibliothek erstellen**. Evey liest die Ordner innerhalb
   von ein paar Minuten. Drücken Sie in der Zeile der Bibliothek auf
   **Scannen**, um sofort zu beginnen. Poster und Inhaltsangaben kommen im
   Hintergrund. Eine große Bibliothek füllt sich also über einige Minuten.

| Typ | Erkannt als | Metadaten von |
| --- | --- | --- |
| **Filme** | Ein Film pro Datei (oder pro Ordner) | TMDB, ergänzt durch OMDb, wenn ein Schlüssel eingetragen ist |
| **TV-Serien** | Serien, Staffeln, Folgen | TMDB |
| **Musik** | Künstler, Alben, Titel | Die Tags der Dateien; Cover aus den Dateien, dem Albumordner, Cover Art Archive (MusicBrainz), dann iTunes |
| **Fotos** | Alben, Bilder mit ihren Aufnahmedaten | Die Dateien |

!!! note "Ordner heißen so, wie Evey sie sieht"
    Die Ordnerliste zeigt die Ordner so, wie Evey sie in seinem Container
    sieht. Mit der Compose-Datei aus der [Installation](../installation.md)
    ist Ihr Medienordner `/media`. Ein Ordner `/srv/media/films` auf Ihrem
    Computer ist also `/media/films` in Evey. Ein zweiter Medienordner
    (`/media2`) funktioniert genauso.

## Dateien so benennen, dass sie erkannt werden { #name-files-so-they-are-recognised }

Der Scanner erkennt Namen wie diese:

```text
/media/films/The Mirror (1999)/The Mirror (1999) 1080p.mkv
/media/films/Lantern.2010.1080p.BluRay.x264.mkv
/media/series/The Outpost/Season 01/The.Outpost.S01E05.720p.mkv
/media/series/Quiet Storm/Quiet.Storm.03x10.mkv
```

- **Bei einem Film** zählt vor allem das Jahr: `The Mirror (1999)`.
- **Bei einer Folge** zählen die Staffel- und die Folgennummer: `S01E05`
  oder `1x05`.
- Zusätzliche Wörter im Namen werden ignoriert: Auflösung, Quelle, Codec,
  Audio, Sprachkennungen wie `VOSTFR` oder `MULTI`, Fassungen wie
  „Director's Cut“.

Enthalten Ihre Dateien ein Wort, das Evey noch nicht ignoriert, fügen Sie es
unter **Verwaltung → Serverkonfiguration → Parser-Tokens** hinzu: unter
**Zusätzliche Qualitäts-Tokens** für einzelne Wörter (`HDRIP`), unter
**Zusätzliche Editions-Suffixe** für Wortgruppen. Das gilt ab dem nächsten
Scan.

## Einen falschen oder fehlenden Titel korrigieren { #fix-a-wrong-or-missing-title }

Ein Film zeigt das Poster eines anderen Films mit demselben Namen? So geht es
am schnellsten:

1. Öffnen Sie den Titel und wählen Sie **Metadaten bearbeiten**.
2. Drücken Sie auf **Auf TMDB identifizieren** und suchen Sie den richtigen
   Titel.
3. Drücken Sie auf **Diese Zuordnung verwenden**.

Weitere Möglichkeiten in **Metadaten bearbeiten**:

- **Ein Feld von Hand ändern.** Ein Wert, den Sie ändern, bleibt erhalten:
  Spätere Aktualisierungen überschreiben ihn nicht. Wenn Sie die **TMDB-ID**
  oder die **IMDB-ID** ändern, werden beim Speichern die Angaben zu dieser ID
  geholt.
- **Metadaten aktualisieren** holt die Angaben zur aktuellen Zuordnung neu.
- **Metadaten zurücksetzen** und **Metadaten neu zuordnen** fangen wieder beim
  Dateinamen an und verwerfen Ihre Änderungen. Zurücksetzen entfernt außerdem
  die Bilder und die Besetzung, bei einer Serie auch die Staffeln und Folgen.

Für eine ganze Bibliothek bietet die Zeile unter **Verwaltung → Bibliotheken**:

- **Nur nicht erkannte Dateien abgleichen** versucht es noch einmal mit den Dateien, die nie
  erkannt wurden. Das geht schnell.
- **Alle erneut mit TMDB abgleichen** sucht jeden Titel neu. Das dauert. Nutzen
  Sie es, nachdem Sie viele Dateien umbenannt haben.
  Von Hand zugeordnete Titel behalten ihre Zuordnung.
- **Reihen reparieren** ordnet Filme, die zu keiner Sammlung gehören, wieder
  ihrer Filmreihe zu, wenn die anderen Filme der Reihe schon in der Bibliothek
  sind.

## Wie neue Dateien gefunden werden { #how-new-files-are-picked-up }

Sie müssen nichts tun: Eine neue, umbenannte oder gelöschte Datei erscheint
innerhalb weniger Minuten in Evey.

Um das zu erzwingen oder einen regelmäßigen vollständigen Scan einzurichten,
nutzen Sie die Zeile der Bibliothek:

| Aktion | Was sie tut |
| --- | --- |
| **Scannen** | Liest die Ordner sofort. Die Zeile zeigt **Wird gescannt...**, dann das Ergebnis. Ein Ordner, der nicht gelesen werden konnte, wird genannt. |
| **Zeitplan** | Ein vollständiger Scan **Alle 6 Stunden**, **Alle 12 Stunden**, **Täglich (3 Uhr)**, **Wöchentlich (Sonntag 3 Uhr)** oder nach einem **Cron-Ausdruck**. |

Eine Datei, die noch kopiert wird, bleibt unberührt, bis eine Minute lang
nichts mehr in sie geschrieben wurde. Eine leere Datei wird ignoriert: Sie
erhält keinen Eintrag, und der Eintrag einer Datei, die leer geworden ist,
wird entfernt.

??? info "Wie der Server die Ordner prüft"

    - Der Server liest jede Bibliothek bei jedem Start, danach alle 2 Minuten
      (**Verwaltung → Serverkonfiguration → Bibliotheken → Intervall
      für periodischen Scan**, wirksam nach einem Neustart). Solange etwas
      abgespielt wird, wartet er 15 Minuten zwischen zwei Durchgängen, damit
      er die Wiedergabe nicht bremst.
    - Das System kann ihm auch melden, wenn sich eine Datei ändert
      (**Verwaltung → Serverkonfiguration → Bibliotheken →
      Bibliotheks-Dateiüberwachung**), und zwar für die Bibliotheken, bei
      denen die Echtzeitüberwachung eingeschaltet ist. Um zu prüfen, dass das
      noch funktioniert, schreibt er für ein paar Sekunden eine kleine
      Testdatei in den Ordner. Eine Bibliothek, bei der das nachweislich
      funktioniert, wird nur noch einmal pro Stunde gelesen statt alle
      2 Minuten.
    - Die Bibliotheksformulare im Web und in der Handy-App haben beide einen
      Schalter **Echtzeit-Überwachung**, der bei einer neuen Bibliothek
      eingeschaltet ist; ist er aus, finden die Durchgänge alle 2 Minuten die
      Dateien.

!!! note "Netzwerkfreigaben"
    Auf einer NFS- oder SMB-Freigabe schickt eine Datei, die ein anderer
    Rechner geschrieben hat, kein Signal an den Server. Die regelmäßigen
    Durchgänge finden sie.

## Der Papierkorb-Ordner { #the-trash-folder }

Eine Plugin-Seite mit der Berechtigung `media.trash` (der Librarian, für
Duplikate) kann anbieten, Dateien in den Papierkorb zu verschieben. Evey
fragt zuerst, in einem eigenen Fenster, das jede Datei mit Pfad, Größe und
Qualität nennt. Bei Ja wandert die Datei, mit ihren Untertiteln und der
`.nfo`, nach `.evey-trash` im Stammverzeichnis ihrer Bibliothek, unter
denselben Ordnern, und der Titel verschwindet aus Evey.

Das Verschieben in den Papierkorb löscht nichts von der Festplatte. Um eine
Datei zurückzuholen, nutzen Sie gleich danach **Undo** auf der Plugin-Seite,
oder verschieben Sie sie an ihren Platz und scannen die Bibliothek. Evey
scannt diesen Ordner nie: Was im Papierkorb liegt, ist nicht in der
Bibliothek. Eine schreibgeschützt eingebundene Bibliothek kann den Papierkorb
nicht nutzen: das Verschieben wird abgelehnt und der Titel bleibt.

Dieselbe Plugin-Seite kann auflisten, was der Papierkorb über alle
Bibliotheken hinweg enthält (wo jede Datei lag, ihre Größe, seit wann sie
dort ist), Dateien zurücklegen und anbieten, den Papierkorb zu leeren, ganz
oder Datei für Datei. Das Leeren ist der einzige Schritt, der löscht: Evey
fragt zuerst, in einem eigenen Fenster, das die Anzahl der Dateien, den frei
werdenden Platz und den Pfad jeder Datei nennt. Bei Ja wird jede Datei mit
ihren Untertiteln und der `.nfo` von der Festplatte gelöscht, und nichts
bringt sie zurück. Nur Dateien in `.evey-trash` lassen sich so löschen. Sie
können `.evey-trash` auch von Hand leeren.

Evey hält zu jeder Datei, die es in den Papierkorb verschiebt, einen Datensatz
fest, damit die Liste sagen kann, was die Datei war: ihr Titel (bei einer
Episode Serie, Staffel und Episode), ihr Poster, wer sie verschoben hat, wann
und warum. Der Grund ist der, den das Plugin angegeben hat: ein Duplikat
eines Films, dessen andere Kopie behalten wurde, eine Episode, die der andere
Eintrag ihrer Serie bereits hat, oder ein Verschieben von Hand; bei den
ersten beiden nennt die Liste die Datei, die stattdessen behalten wurde. Der
Datensatz verschwindet, wenn die Datei zurückgelegt oder gelöscht wird. Eine
Datei, die in den Papierkorb kam, bevor es diese Datensätze gab, oder die von
Hand in `.evey-trash` gelegt wurde, wird nur mit Pfad und Größe aufgeführt.

Eine Auswahl wird in einer einzigen Anfrage verschoben oder zurückgelegt,
egal wie groß sie ist (höchstens 200 Dateien pro Aufruf), und das
Audit-Protokoll behält einen Eintrag für den Aufruf, mit der Zahl der Dateien
und den ersten fünfzig.

Bei zusammengefassten Platten (mergerfs, unRAID) kann der Papierkorb auf einer
anderen Platte liegen als die Datei. Die Datei kommt dann so dorthin, wie `mv`
es macht: kopiert, geprüft und danach an ihrem alten Platz entfernt. Bei einem
großen Film dauert das so lange wie eine Kopie, auf drehenden Platten einige
Minuten; das Original bleibt unangetastet, bis die Kopie vollständig ist.
Diese Kopie läuft im Hintergrund: Die Bestätigung schließt sofort, die
Plugin-Seite zeigt den Vorgang als laufend, und eine Evey-Benachrichtigung
sagt den Administratoren, wann er fertig ist oder warum die Datei blieb.

## Zwei Einträge derselben Serie zusammenführen { #merge-two-entries-of-one-series }

Evey ordnet eine Episode nach dem Serientitel in ihrem Dateinamen ein. Eine
Serie, deren Dateien sie auf zwei Arten benennen (`Quiet Storm S02E01.mkv` in
einem Ordner, `Quiet Storm the long way S02E02.mkv` in einem anderen),
erscheint deshalb zweimal. Ein Administrator kann einen Eintrag, die Quelle,
in den anderen, das Ziel, zusammenführen. Beide müssen in derselben
Bibliothek liegen und dieselbe Serie sein: dieselbe TMDB-ID, sonst dieselbe
IMDb-ID, sonst derselbe Titel und dasselbe Jahr. Solange das nicht so ist,
wird das Zusammenführen abgelehnt: Ein Eintrag, den Evey nie identifiziert
hat, muss zuerst identifiziert werden (siehe
[Einen falschen oder fehlenden Titel korrigieren](#fix-a-wrong-or-missing-title)).

Für jede Episode der Quelle wandert die Datei in den Ordner des Ziels, in
einen gleichnamigen Staffelordner, mit ihren Untertiteln und ihrer `.nfo`.
Eine Datei, deren Name den Titel der Quelle nennt, erhält an dessen Stelle
den des Ziels, der Rest des Namens bleibt: Unverändert würde der nächste Scan
sie wieder unter einem zweiten Eintrag einordnen. Die Episode kommt in die
Staffel des Ziels mit derselben Nummer und behält ihren Wiedergabeverlauf,
ihre Fortsetzungsposition und ihre Spuren.

Eine Episode bleibt, wo sie ist, wenn das Ziel diese Staffel und Episode
bereits hat, wenn am Zielort eine Datei im Weg ist (nichts wird jemals
überschrieben), wenn ihr Eintrag eine Datei nennt, die nicht mehr auf dem Datenträger liegt
(scannen Sie die Bibliothek und führen Sie dann erneut zusammen), wenn sie
außerhalb der Ordner der
Bibliothek oder hinter einem symbolischen Link liegt, oder wenn kein Name
einen Scan dazu brächte, sie unter dem Ziel einzuordnen. Sobald die Quelle
nichts mehr enthält, verlässt sie die Bibliothek, und die Ordner, die das
Zusammenführen geleert hat, werden entfernt. Was am Quelleintrag selbst hing,
wird nicht übernommen: seine Favoriten-Markierung, seine Bewertung, seine
Gesehen-Markierung und seine eigenen Bilder.

Zwei Admin-Endpunkte erledigen das.
`POST /api/v1/admin/media/series/merge/preview` mit
`{"sourceId": "...", "targetId": "..."}` sagt, was geschehen würde, Episode
für Episode, und ändert nichts. `POST /api/v1/admin/media/series/merge` mit
demselben Inhalt führt es aus und meldet, was verschoben wurde, was blieb und
warum; das Audit-Protokoll behält einen Eintrag für das Zusammenführen. Ein
Zusammenführen wartet auf das Ende eines laufenden Scans der Bibliothek und
wird abgelehnt, wenn er nicht endet: Versuchen Sie es erneut. Zwischen zwei
Ordnern einer Bibliothek oder auf zusammengefassten Datenträgern wird eine
Datei kopiert, geprüft und dann an ihrem alten Platz entfernt, und die
Antwort kommt, sobald jede Datei erledigt ist.

## Musikbibliotheken { #music-libraries }

Der Scanner liest MP3-, FLAC-, M4A-, OGG-, Opus-, WAV- und AAC-Dateien und
entnimmt jeden Titel seinen Tags: Titel (der Dateiname, wenn er fehlt),
Künstler, Albumkünstler, Album, Jahr, Titel- und CD-Nummer, Genre. Künstler
werden nach Albumkünstler gruppiert, oder nach Künstler, wenn dieses Tag leer
ist.

**Ein Album ist ein Ordner.** Legen Sie jedes Album in einen eigenen Ordner.
Evey gruppiert Titel nach dem Ordner, in dem sie liegen, nicht nach ihrem
Album-Tag. Zwei Ordner mit demselben Album-Tag ergeben also zwei Alben, und
ein Album, das auf die Unterordner `CD1` und `CD2` verteilt ist, erscheint als
zwei Alben. In einem Album sind die Titel nach CD-Nummer sortiert, dann nach
Titelnummer, und das Album trägt den Namen, den die meisten seiner Titel
tragen.

Das Cover ist das Bild, das in den Dateien steckt. Sonst ist es ein Bild im
Albumordner (`cover.jpg`, `folder.jpg` oder `front.jpg`), sonst kommt es von
Cover Art Archive (gefunden über MusicBrainz), sonst von iTunes.

## Fotobibliotheken { #photo-libraries }

Der Scanner liest JPEG-, PNG-, HEIC-, WebP-, GIF-, TIFF- und BMP-Dateien. Das
Album eines Fotos ist sein Ordner, gesehen vom Ordner der Bibliothek aus. Ein
Foto direkt im Bibliotheksordner hat kein Album. Wenn Sie eine Datei in einen
anderen Ordner verschieben, erscheint sie beim nächsten Scan in diesem Album.
Aufnahmedatum und Kameramodell kommen aus den EXIF-Daten von JPEG-Dateien; die
anderen Formate werden ohne diese Angaben aufgeführt. Vorschaubilder werden auf
dem Server verkleinert und im Transkodierungs-Cache aufbewahrt.

## Sammlungen { #collections }

**Sammlungen** fasst Titel unter einem Namen zusammen, für alle Konten. Es gibt
drei Arten:

- **TMDB-Sammlungen**: die Filmreihen. Sie füllen sich von selbst, wenn TMDB
  einen Film einer Reihe zuordnet. **Reihen reparieren** (siehe oben) ordnet
  Filme nachträglich zu, die ihrer Reihe nicht zugeordnet wurden.
- **Neue Sammlung**: eine Liste, die ein Administrator von Hand füllt, mit
  **Zu Sammlung hinzufügen** auf einem Titel oder einer Auswahl, und die er
  ordnet.
- **Neue Smart-Sammlung**: Regeln zu **Genre**, **Jahr**, **Typ**,
  **Bewertung ≥** und **Bibliothek**, die ein Titel alle erfüllen muss. Ihr
  Inhalt wird bei jedem Öffnen neu ermittelt. Neue Titel erscheinen also, ohne
  dass Sie etwas tun.

Nur Administratoren legen Sammlungen an und bearbeiten sie. Alle können sie
durchsehen. **Sammlung herunterladen** im Web lädt die Originaldateien als eine
ZIP-Datei herunter (bis zu 1000 Titel). Was der Bibliothekszugriff oder die
Altersgrenze des Kontos verbirgt, wird nicht aufgenommen.

## Metadaten-Schlüssel { #metadata-keys }

Evey bringt einen TMDB-Schlüssel mit, Metadaten funktionieren also ohne
Einrichtung. Andere Quellen sind freiwillig. Um sie zu nutzen, holen Sie sich
bei diesem Dienst einen Schlüssel (eine Art Passwort) und fügen ihn unter
**Verwaltung → Serverkonfiguration → API-Schlüssel** ein. Ein dort
eingetragener Schlüssel hat Vorrang vor demselben Schlüssel aus der Umgebung
(siehe [Umgebung: Bibliotheken und Metadaten](../environment/libraries.md)).

| Schlüssel | Bringt |
| --- | --- |
| TMDB (Ihr eigener) | Ein eigenes Kontingent an Anfragen statt des geteilten. |
| OMDb | Eine zweite Quelle für Filme, über die TMDB wenig weiß. |
| OpenSubtitles | Suchen und Herunterladen von Untertiteln, die eine Datei nicht mitbringt, über die API des Servers (die Apps bieten das noch nicht an). Siehe [Untertitel](../playback/subtitles.md). |
| TheIntroDB | Zeitmarken für Intro, Rückblick und Abspann aus einer Community-Datenbank: 500 Abfragen pro Tag mit Schlüssel statt 100 ohne. |

## Intro, Rückblick und Abspann { #intro-recap-and-credits }

Evey findet Intro, Rückblick und Abspann von Folgen und Filmen, damit die
Player anbieten können, sie zu überspringen. Die Zeitmarken kommen aus
Community-Datenbanken (TheIntroDB, dann IntroDB), wenn diese den Titel kennen.
Sonst ermittelt der Server sie, indem er die Dateien analysiert. Ein
Administrator kann sie für einen Titel von Hand anpassen oder die Erkennung neu
starten.

Die eigene Erkennung des Servers liest der Reihe nach:

- die Kapitel der Datei, wenn eines das Intro benennt. Ein **Intro**-Kapitel
  am Anfang der Datei gilt als Rückblick, wenn der Ton der Staffel das Intro
  danach einordnet;
- den Ton, den die Folgen einer Staffel gemeinsam haben: Die Musik eines
  Intros kehrt von Folge zu Folge wieder;
- die Titelkarte, die die Folgen einer Staffel gemeinsam haben, für eine
  Folge, die der Ton nicht einordnen konnte. Eine Karte, die auch andere
  Serien zeigen, etwa die eines Senders, zählt nicht.

Die Player zeigen standardmäßig die Schaltflächen **Intro überspringen**,
**Rückblick überspringen** und **Abspann überspringen**. **Intros automatisch
überspringen** (**Verwaltung → Serverkonfiguration → Bibliotheken**,
standardmäßig aus) lässt jeden Player sie von selbst überspringen.

<!-- sources
add library: frontend/apps/web/src/features/admin/LibraryForm.tsx (name, type, paths, realtime monitoring on by default) ; i18n admin.libraries.addLibrary, tvShows, paths, enterCustomPath, addPath, createLibrary ; internal/domain/library/model.go NewLibrary (RealtimeMonitoring false by default) ; grpcapi/library_handler.go CreateLibrary (no scan trigger ; only watcher + feed subscribe library.created)
types: i18n admin.libraries.types.* ; internal/adapters/driven/metadata/musicbrainz_provider.go ; internal/app/music/album_art_chain.go
parser: internal/adapters/driven/filesystem/parser.go (reEditionSuffix, knownQualities, SetExtraParserTokens) ; internal/app/library/parser_config.go ApplyParserConfig ; i18n admin.serverConfig.parserTokens*
fix a title: frontend/apps/web/src/features/library/MediaDetailEdit.tsx (save, refresh, reset, rematch, identify) ; IdentifyMetadataModal.tsx ; http/admin_handler_media.go (identify search) ; internal/app/metadata/command_service_overrides.go SetOverride, ResetItemMetadata (overrides, artwork, persons, Catalog=nil, children) ; command_service_refresh.go RefreshItemMetadata ; i18n media.detail.editMetadata, identify.*, tmdbId, imdbId, idChangedWarning, refreshMetadata, resetMetadata, rematchMetadata, rematchConfirm
per library: i18n admin.libraries.matchOrphans, refreshMetadata, relinkCollections (+Tooltip) ; internal/app/metadata/relink_collections.go
scans: internal/app/library/command_service.go StartPeriodicScan (startup pass, ticker, runScanPass) ; scan_service.go playbackScanBackoff 15m, watchedScanInterval 1h, shouldScanNow ; cmd/evey/wire_events.go (library.periodic_scan_interval, all libraries) ; internal/config/config.go EVEY_LIBRARY_PERIODIC_SCAN_INTERVAL 2m ; i18n admin.serverSettings.periodicScanInterval, restartHint, libraryWatcher ; admin.libraries.scan, scanning, scanPartial, schedule, presets.* ; routes/_auth/admin/libraries.lazy.tsx PRESET_SCHEDULES ; internal/app/library/scheduler.go
watcher: internal/app/library/watcher.go Start (RealtimeMonitoring && Enabled) ; watcher_probe.go probeOnce, UnhealthyLibraries (network share blind spot) ; cmd/evey/wire_helpers.go (WatcherEnabled) ; command_service.go WithWatchHealth
music: internal/adapters/driven/filesystem/music_scanner.go (audioExts) ; internal/app/music/command_service.go - parseTrack (AlbumFolder = parent dir, title fallback) ; postgres/music_track_repo.go - GetAlbums GROUP BY album_folder, mode() display_album, ORDER BY disk_number, track_number ; GetArtists COALESCE(album_artist, artist)
album art order: internal/app/music/album_art_folder.go (folderCoverNames, embedded wins) ; cmd/evey/wire_services.go (musicbrainz then itunes)
photos: internal/adapters/driven/filesystem/photo_scanner.go (imageExts) ; internal/app/photo/command_service.go - albumOf, processOnePhoto (EXIF JPEG only) ; http/photo_handler.go - serveTranscoded (cache photos/)
collections: internal/domain/library/model.go Collection (TmdbID, Rules), MaxCollectionItems 1000 ; internal/adapters/driven/postgres/collection_repo.go (genre, type, year, library_id, rating_gte, AND) ; internal/app/collection/query_service.go GetItems ; interceptors/rbac.go CollectionService ; http/collection_handler.go (library access + parental filter) ; i18n media.collections.*, media.library.addToCollection, media.playlist.field*
keys: i18n admin.serverConfig.apiKeys.* ; admin.serverConfig.introProvidersTidbAuthed ; cmd/evey/wire_infra.go resolveAPIKeyWithBuiltin
opensubtitles: internal/app/subtitle/service.go
intro providers: docs/adr/0011-intro-detection-providers.md ; i18n admin.serverSettings.introAutoSkip
labels: i18n admin.libraries.scan, createLibrary, addPath ; media.detail refreshMetadata, resetMetadata, rematchMetadata ; media identify openButton, useThis
-->
