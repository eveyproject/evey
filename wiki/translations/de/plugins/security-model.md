---
source_sha: 5d567772fdacb82a9f45a4a00b4237ce5e76f99558e7cca5be7963566e9dc73b
reviewed: true
---
# Berechtigungen und Slots { #permissions-and-slots }

Für Plugin-Autoren: was ein Manifest angeben darf, was der Installer prüft
und welche Regeln für ein Plugin zur Laufzeit gelten. Der Katalog unten ist
die Liste, aus der Sie wählen. Wie der Server ein Plugin isoliert und was
diese Isolierung nicht verhindern kann, steht in
[Plugin-Sandbox und Bedrohungsmodell](../SECURITY.md).

## Was bei der Installation geprüft wird { #what-is-checked-at-install }

Ein Plugin wird bei der Installation abgelehnt, wenn:

- seine Quelle weder ein hochgeladenes ZIP noch ein `https://`-Link ist: Ein
  Pfad auf dem Server und ein einfacher `http://`-Link werden abgelehnt (siehe
  [Woher das Paket kommt](../SECURITY.md#where-the-package-comes-from));
- `kind` fehlt oder weder `plugin` noch `theme` ist;
- einem `kind: plugin` die Angabe `language` oder `entrypoint` fehlt, oder
  ein `kind: theme` sie angibt oder `permissions` oder `capabilities`
  angibt;
- eine Berechtigung oder eine Capability unbekannt ist;
- ein Frontend-Modul einen Slot außerhalb der [Liste der Slots](#slot-whitelist)
  anspricht;
- ein Eintrag in `external_fetch` gegen die
  [Regeln für Abrufe](#external-fetch-rules) verstößt oder `network` ohne
  jeden Eintrag angegeben ist;
- das ZIP gegen die [Grenzen beim Entpacken](../SECURITY.md#zip-extraction)
  verstößt;
- die statische Analyse ein kritisches Muster findet oder eine Warnung, die
  der Installer wie ein solches behandelt (unsichere Deserialisierung,
  Verschleierung). Kompilierte Binärdateien, eingebettete Archive und nativer
  Code werden abgelehnt, außer das Manifest gibt `native-binary` an.

Kommentare werden vor der Analyse entfernt, eine auskommentierte Zeile wird
also nicht gemeldet. Die Kategorien stehen in
[Plugin-Sandbox und Bedrohungsmodell](../SECURITY.md#static-analysis).

Vor der Installation sieht der Administrator die angegebenen
Berechtigungen und Fähigkeiten und was die Analyse gefunden hat; Slots, Hosts
und Signatur zeigen sich beim Update und im Sicherheits-Dashboard. Nichts, was
ein Plugin angibt, wird stillschweigend gewährt.

## Unter welchen Bedingungen das Plugin läuft { #what-the-plugin-runs-under }

Egal, was das Manifest angibt:

- das Plugin sieht sein eigenes Verzeichnis, nicht die Daten des Servers;
- es hat keinen direkten Netzzugang: Ein Plugin mit der Berechtigung
  `network` erreicht die Hosts seiner Liste `external_fetch` über den Aufruf
  `Fetch` des Hosts, und sonst nichts; mit `network.lan` erreicht es
  außerdem über `FetchLan` die Server aus dem Netzwerk des
  Administrators, für die der Administrator ihm Zugriff erteilt hat;
- ohne `subprocess` kann es keine Kindprozesse starten (Threads
  funktionieren);
- es läuft unter Ressourcenlimits, die der Administrator anpassen kann:
  standardmäßig 256 MiB Arbeitsspeicher, 64 Prozesse und Threads, 100 MiB
  Speicherplatz für sein Verzeichnis und eine niedrigere CPU-Priorität.

Signieren ist während der Entwicklung freiwillig. Wie Sie ein Plugin
signieren und welche Signaturregel ein Server durchsetzen kann:
[Ein Plugin schreiben](dev-setup.md#7-sign-your-plugin).

## Katalog der Berechtigungen { #permissions-catalog }

Eine Berechtigung wird unter `permissions` angegeben. Jeder andere Wert
führt zur Ablehnung der Installation. Webhooks empfangen (`webhook.receiver`)
und Metadaten liefern (`metadata.provider`) sind Capabilities und werden
unter `capabilities` angegeben: siehe
[Plugin-API-Referenz](api-reference.md#capabilities).

| Berechtigung | Was sie gewährt |
|---|---|
| `network` | Das Backend darf `Fetch` aufrufen. Nur zusammen mit einer nicht leeren Liste `external_fetch`; ohne sie wird die Installation abgelehnt. Der Prozess selbst hat weiterhin keinen Socket. |
| `network.lan` | Das Backend darf `FetchLan` aufrufen, zu den Servern aus dem Netzwerk des Administrators, die der Administrator nach der Installation freigibt, jeder eine Quelle mit eigener Adresse und eigenem Schlüssel. Das Manifest nennt keinen Host. Ohne Freigabe wird jeder Aufruf abgelehnt. Siehe [Regeln für LAN-Ziele](#lan-destination-rules). Das Manifest muss in `lan_routes` die Aufrufe auflisten, die das Plugin dort macht. |
| `history.import` | Das Backend darf `ImportWatchHistory` aufrufen und erhält die Ereignisse `history.users` und `history.export`, nur solange der Administrator für dieses Plugin einen Import vorbereitet oder ausführt. Siehe [Import des Wiedergabeverlaufs](api-reference.md#watch-history-import). |
| `subprocess` | Das Backend darf Kindprozesse starten. Ohne diese Berechtigung lehnt der Kernel-Filter des Launchers `fork`, `vfork` und `clone` ohne `CLONE_THREAD` ab, und die seccomp-Zwischenschicht lehnt `execve` für interpretierte Plugins ab. Threads funktionieren in beiden Fällen. Der Administrator sieht eine eigene Warnung. |
| `native-binary` | Das Paket darf `.so`, `.dll`, `.exe`, `.wasm`, `.jar`, eingebettete Archive oder nativen Code enthalten, den die Analyse nicht lesen kann. Der Administrator sieht Code, den die Analyse nicht prüfen kann, und muss ihn akzeptieren. Pflicht für ein `go`-Plugin. |
| `filesystem` | Angekündigte Absicht, das Dateisystem über das Verzeichnis des Plugins hinaus zu nutzen. Wird festgehalten und dem Administrator angezeigt; die Sandbox gewährt keinen Dateizugriff außerhalb des Plugin-Verzeichnisses, egal was angegeben ist. |
| `media.read` | `GetMediaItem` und `ListMediaItems` auf dem Host: der vollständige Datensatz des Mediums. |
| `media.write` | `UpdateMetadata` auf dem Host, für ein Plugin, das auch die Fähigkeit `metadata.provider` deklariert. |
| `api.library` | Dieselben Leseaufrufe für Medien wie `media.read`. |
| `api.user` | Setzt die Benutzer- und Profil-ID des Zuschauers in die Anfrage einer [nativen Oberfläche](native-ui.md#answer-the-request). Außerdem für `GetUserPreferences` reserviert, heute nicht bedient. |
| `api.metadata` | Derselbe Aufruf `UpdateMetadata` wie bei `media.write`, unter derselben Bedingung an die Fähigkeit. |
| `notification.sender` | Für `SendNotification` reserviert, heute nicht bedient. |
| `public` | Die Oberfläche darf eine sichere Projektion der Medien lesen (id, Titel, Typ, Jahr, Inhaltsangabe, Poster), nie Pfade oder Streams. Siehe [`evey.media.*`](api-reference.md#eveymedia-permission-public). |
| `media.files` | Fügt dem, was `public` liefert, Dateipfad und Größe jedes Mediums hinzu. Das Token trägt sie nur, wenn die ansehende Person Administrator ist; für alle anderen wird sie beim Ausstellen des Tokens entfernt. Ein Pfad nennt die Ordner des Servers, daher sieht der Administrator sie in der Installationszustimmung. |
| `media.gaps` | Die Oberfläche darf lesen, was den Bibliotheken fehlt (ausgestrahlte Episoden vorhandener Serien, erschienene Filme begonnener Reihen), von Evey aus dem berechnet, was es von TMDB gespeichert hat. Nie ein Aufruf von TMDB durch das Plugin. Das Token trägt sie nur, wenn die ansehende Person Administrator ist. Auf ihrer `admin.nav`-Seite darf die Oberfläche die Host-Seite außerdem um das Poster eines fehlenden Films bitten: siehe den Hinweis zu Postern weiter unten. |
| `media.trash` | Auf ihrer `admin.nav`-Seite darf die Oberfläche Evey bitten, Mediendateien in den Papierkorb der Bibliothek zu verschieben. Nie ein Token-Scope: Die Host-Seite zeigt Eveys eigene Bestätigung aus Eveys Datensätzen, und nur das Ja des Administrators dort ruft den Admin-Endpunkt auf, mit dessen Sitzung. Dateien werden nach `.evey-trash` verschoben, und ein Aufruf bittet um höchstens 200. Auf derselben Seite darf sie auflisten, was die Papierkorb-Ordner enthalten (Pfade, Größen, Namen der Bibliotheken: nur in der Sitzung eines Administrators), Dateien zurücklegen und Evey bitten, Dateien aus dem Papierkorb endgültig von der Festplatte zu löschen. Auch das Löschen ist nur eine Bitte: Evey liest den Papierkorb selbst, zeigt seine eigene Bestätigung aus dieser Liste (Anzahl der Dateien, frei werdender Platz, die Dateien, die ersten 500, wenn es mehr sind, mit einer Zählung, die immer alle umfasst, und dass es nicht rückgängig zu machen ist) und löscht nur, was der Administrator dort bestätigt hat, und nur innerhalb eines Bibliotheks-Papierkorbs. Das Plugin löscht nie eine Datei, bestimmt nie, was die Bestätigung sagt, und kann sie nicht beantworten. |
| `media.request` | Auf ihrer `admin.nav`-Seite darf die Oberfläche Evey bitten, Filme anzufragen, die den Bibliotheken fehlen. Sie bittet nur, und nur dort: nie ein Token-Scope, und in jedem anderen Slot abgelehnt. Das Plugin benennt Filme durch ihre TMDB-ID und sonst nichts; die Host-Seite zeigt Eveys eigene Bestätigung, gebaut aus Eveys Auflösung jeder ID (Titel, Jahr, Poster, die ausgelassenen Filme und warum), und nur das Ja des Administrators dort erstellt die Anfragen, in der Sitzung des Administrators, bereits in seinem Namen genehmigt. Die Automatisierungen für genehmigte Anfragen senden sie dann an die Tools des Administrators: Das Plugin erreicht diese Tools nie, bestimmt nie, was die Bestätigung sagt, und kann sie nicht beantworten. Nur Filme, 50 pro Aufruf. Siehe [`evey.media.request`](api-reference.md#eveymediarequestitems-permission-mediarequest-slot-adminnav-only). |
| `media.merge` | Auf ihrer `admin.nav`-Seite darf die Oberfläche Evey bitten, zwei Einträge derselben Serie zusammenzuführen: Die Episodendateien des einen werden in den Ordner des anderen verschoben, und der geleerte Eintrag verlässt die Bibliothek. Sie bittet nur, und nur dort: nie ein Token-Scope, und in jedem anderen Slot abgelehnt. Das Plugin benennt die beiden Einträge durch ihre ID und sonst nichts; die Host-Seite zeigt Eveys eigene Bestätigung, gebaut aus Eveys eigener Vorschau (beide Einträge mit Titel, Jahr und Ordner, jede Datei, die verschoben wird, und wohin, die Episoden, die bleiben, und warum), und nur das Ja des Administrators dort verschiebt die Dateien, in der Sitzung des Administrators. Die Dateien werden innerhalb einer Bibliothek verschoben, und keine wird gelöscht. Das Plugin verschiebt nie eine Datei, bestimmt nie, was die Bestätigung sagt, und kann sie nicht beantworten. Siehe [`evey.media.mergeSeries`](api-reference.md#eveymediamergeseriespair-permission-mediamerge-slot-adminnav-only). |
| `prefs` | Die Oberfläche darf die Einstellungen des aktuellen Benutzers im eigenen Namensraum des Plugins lesen und schreiben. Siehe [`evey.prefs.*`](api-reference.md#eveyprefs-permission-prefs). |
| `hardware.gpu` | Der Prozess bekommt den DRM-Render-Knoten des Hosts (den echten `renderD1xx`, nie einen Card-Knoten). Das ist eine Angriffsfläche auf den Kernel-Treiber und eine GPU-Speichergrenze, die er mit dem Transcoder teilt: Eine hängende GPU kann die Transkodierung blockieren. Ohne diese Berechtigung sind GPU-Knoten ganz aus der Landlock-Freigabeliste ausgeschlossen. Mit ihr fügt der Launcher eine `IOCTL_DEV`-Regel hinzu, die nur für diese eine Datei gilt (Landlock ABI 5 oder neuer; bei älteren Kerneln erlaubt schon der Lese- und Schreibzugriff, Befehle abzuschicken). Das Sicherheits-Dashboard zeigt eine kritische Warnung, sobald das Plugin installiert ist. Gewähren Sie sie nur Plugins, die Sie auch ohne Sandbox laufen lassen würden. |

**Bestätigungen, um die ein Plugin bittet.** `media.trash`, `media.request`
und `media.merge` enden in einem Dialog, den Evey selbst zeichnet. Er nennt das
Plugin, das bittet, mit dem Namen, unter dem Evey es führt, nie mit einer vom
Plugin gesendeten Zeichenfolge, und es ist immer nur einer offen. Zwei
Schutzmaßnahmen hindern ein Plugin daran, die Antwort zu lenken. Die
Bestätigungsschaltfläche bleibt nach dem Öffnen etwa eine Sekunde lang
deaktiviert, damit ein Klick, den das Plugin für etwas anderes abgepasst hat,
nicht auf ihr landen kann. Nach einem Nein kann dasselbe Plugin zwei Sekunden
lang keine weitere Bestätigung öffnen (der Aufruf wird abgelehnt): Es kann
nicht immer wieder fragen, bis der Administrator nachgibt. Das Verlassen der
Seite oder ihr Wechsel zu einem anderen Plugin schließt einen wartenden
Dialog als Nein; eine bereits bestätigte Aktion läuft zu Ende, und das Plugin
erhält ihr echtes Ergebnis.

**Poster, die der Host für ein Plugin abruft.** Ein Frame kann kein Bild von
einem anderen Host laden; zwei Aufrufe der Bridge lassen daher die Host-Seite
das Bild abrufen und als `data:`-URL übergeben. `evey.media.trashedPoster`
(Berechtigung `media.trash`) liest das Poster, das Evey von einer Datei im
Papierkorb aufbewahrt hat, von Eveys eigenem Server, in der Sitzung des
Administrators. `evey.media.catalogPoster` (Berechtigung `media.gaps`) ist
der einzige Aufruf, der den Browser des Administrators einen anderen Host
erreichen lässt; er akzeptiert deshalb eine einzige Form von URL und sonst
nichts: `https://image.tmdb.org/t/p/<size>/<file>`, ein einzelner Dateiname
mit einer Bild-Endung. Evey ruft nie die Zeichenkette ab, die das Plugin
geschickt hat: Es baut die URL aus dem Dateinamen neu, in einer Größe, die es
selbst wählt, sendet weder Cookie noch Referrer, folgt keiner Weiterleitung
und nimmt nur ein Bild begrenzter Größe an. Der Dateiname ist alles, was ein
Plugin bestimmt. Es kann den Host eine Posterdatei dieses einen Bild-Hosts
abrufen lassen; es kann ihn nicht Eveys eigene API in der Sitzung des
Administrators aufrufen, einen Rechner im lokalen Netz oder eine andere
Website erreichen lassen. Zurück bekommt es das Bild, oder dass es keines
gibt.

## Regeln für externe Abrufe { #external-fetch-rules }

Angegeben in `external_fetch: [...]` und bei der Installation geprüft
(`validateExternalFetch`). Alles oder nichts: Ein ungültiger Eintrag lehnt
die ganze Installation ab.

Ein Eintrag ist ein **Hostname**. Ein vorangestelltes Schema und ein
abschließender Pfad werden beim Einlesen verworfen; nur der Hostname bleibt.
Hosts müssen exakt passen und ein Platzhalter `*.example.com` wird bei der Installation abgelehnt.
Ein Eintrag ohne Port erlaubt nur die Ports 80 und 443; `host:port` erlaubt nur diesen Port.

| Eintrag | Gültig | Grund |
|---|---|---|
| `api.tmdb.org` | Ja | Genauer Hostname, die normale Form |
| `https://api.tmdb.org` | Ja | Schema und Pfad beim Einlesen verworfen, Hostname bleibt |
| `api.example.com:8443` | Ja | Dieser Host nur auf Port 8443 |
| `*.tmdb.org` | Nein | Platzhalter werden bei der Installation abgelehnt; jeden Host einzeln auflisten |
| `*` | Nein | Ein einzelner Platzhalter wird abgelehnt |
| `192.168.1.1`, `::1` | Nein | IP-Adressen werden abgelehnt, beide Familien |

Zur Laufzeit setzt der Vermittler des Hosts eigene Grenzen, die das
Manifest nicht erweitern kann: nur `http` und `https`, nur `GET` und `HEAD`,
der Zielhost wird ohne Beachtung von Groß- und Kleinschreibung mit Ihrer
Liste verglichen, der Zielport mit dem Eintrag (80 oder 443 ohne angegebenen
Port), private oder reservierte Adressen werden nach der DNS-Auflösung abgelehnt,
ein Inhalt ist auf 8 MiB begrenzt und eine Anfrage auf 20 Sekunden.
Weiterleitungen werden erneut gegen die Liste, die Portregel und die
Adressregel geprüft.

Dieselbe Hostliste ist das `connect-src` des Frames des Plugins, jeweils mit
`https://` davor: Ein Widget darf diese Hosts direkt aufrufen, nur über
`https`.

## Regeln für LAN-Ziele { #lan-destination-rules }

`network.lan` lässt ein Plugin Server aus dem Netzwerk des Administrators
erreichen, etwa ein Jellyfin oder ein Plex auf `192.168.1.10`. Jeder
freigegebene Server ist eine *Quelle* des Plugins, mit eigener ID,
Bezeichnung, Adresse, eigenem Schlüssel und Servertyp; ein Plugin hat höchstens
16. Das Manifest nennt keinen Host: Der Administrator gibt die Adresse jedes
Servers nach der Installation auf der Seite des Plugins ein,
sieht, wohin sie aufgelöst wird, und bei HTTPS den Fingerabdruck des
öffentlichen Schlüssels seines Zertifikats, und bestätigt beides
([Einem Plugin Zugriff auf einen Server Ihres Netzwerks geben](../plugins.md#give-a-plugin-access-to-a-server-of-your-network)).
Nur diese Bestätigung schreibt die Freigabe; das Plugin kann sie weder lesen
noch ändern. Das Plugin benennt die Quelle jeder Anfrage mit ihrer
`source_id`, die der Host ihm in den Ereignissen `history.users` und
`history.export` gibt; eine leere wird nur akzeptiert, wenn das Plugin genau
eine Quelle hat.

Was das Plugin dort aufrufen darf, legt sein Manifest fest. Der Schlüssel,
den der Server hinzufügt, öffnet meist das ganze Tool (in Radarr löscht er
auch einen Film samt Dateien): Das Manifest listet daher in `lan_routes`
jeden Aufruf des Plugins auf, eine Methode (`GET`, `HEAD` oder `POST`) und
ein Pfadpräfix: `POST /api/v3/movie`, `GET /api/v3/rootfolder`. Der
Administrator liest die Liste auf der Seite des Plugins, wenn er eine Quelle
freigibt, und ein Update, das eine Route hinzufügt, wartet auf einen
Administrator. Der Server lehnt jeden anderen Aufruf ab, bevor er
hinausgeht, auch bei einem Plugin, das nur liest (ein Import aus Jellyfin
oder Plex):

- die Methode muss die einer Route sein (eine `GET`-Route deckt auch `HEAD`
  ab), und der Pfad muss das Präfix der Route sein oder darunter liegen,
  Segment für Segment: `POST /api/v3/movie` deckt `/api/v3/movie/import` ab,
  nie `/api/v3/movies`;
- ein Pfad mit einem `.`- oder `..`-Segment (auch gefolgt von einem
  `;`-Parameter: `..;`, das Java-Server als `..` lesen), einem leeren
  Segment, einem prozentkodierten `/`, `\` oder `.` oder den überlangen
  UTF-8-Bytes `%c0` und `%c1` wird abgelehnt, egal welche Routen gelten: Ein
  Server könnte ihn als anderen Pfad lesen;
- die Header zum Methodenwechsel (`X-HTTP-Method-Override`, `X-HTTP-Method`,
  `X-Method-Override`) werden entfernt, und ein Query-Parameter `_method`
  wird abgelehnt: Ein deklarierter `POST` kann auf einem Server, der sie
  beachtet, nicht zum `DELETE` werden.

Was das Plugin angibt und was es nie sieht:

- Das Plugin gibt einen **Pfad** an, der mit `/` beginnt, mit seiner Query
  (`/Items?userId=...&limit=500`). Eine vollständige URL, ein Pfad, der mit
  `//` beginnt, ein Backslash oder ein Steuerzeichen wird abgelehnt. Der
  Server baut die URL aus dem freigegebenen Schema, Host, Port und
  Basispfad: genau diesen, ohne Platzhalter.
- Der **Basispfad** ist der Pfad, unter dem das Tool auf seinem Host
  antwortet, vom Administrator nach dem Port eingegeben
  (`http://192.168.1.20:8264/radarr`) und beim Speichern der Quelle geprüft,
  mit denselben Ablehnungen wie der Pfad eines Plugins (`.`- und
  `..`-Segmente, `..;`, ein leeres Segment, `/`, `\` und `.` in `%`
  kodiert, `%c0`, `%c1`), ohne Query, Fragment, Zugangsdaten oder `@`. Der
  Server setzt ihn vor den Pfad des Plugins und vergleicht `lan_routes` nur
  mit dem Pfad des Plugins, als begännen die Routen dahinter: Mit dem
  Basispfad `/radarr` erreicht `POST /api/v3/movie` `/radarr/api/v3/movie`
  und deckt `/radarr/api/v3/moviefile` weiterhin nie ab. Das Plugin liest
  ihn nie: Keine API gibt ihn heraus, eine Weiterleitung darunter kommt ohne
  ihn zurück (`/radarr/login` wird zu `/login`), und ein Pfad, der ihn
  verlassen würde (`/..`, `/%2e%2e`), wird abgelehnt. Was das Tool in seine
  eigenen Antwortinhalte schreibt, wird unverändert zurückgegeben. Den
  Basispfad zu ändern verlangt, wie die Adresse, den Schlüssel erneut.
- Das Plugin sieht nie den Host, die Adresse oder den Schlüssel. Der
  Administrator gibt den Schlüssel ein und wählt, wie der Server ihn
  hinzufügt: als Header oder als URL-Parameter, unter dem Namen, den er
  gewählt hat, als bloßer Schlüssel oder in einem Wert, den er darum schreibt
  (`MediaBrowser Token="{key}"`: `{key}` genau einmal, nur druckbare Zeichen,
  kein Zeilenumbruch, höchstens 256). Ein Header oder URL-Parameter
  desselben Namens, den das Plugin sendet, wird vorher entfernt.
  Fehlermeldungen an das Plugin enthalten keine URL, und der Schlüssel wie
  der ganze gesendete Wert werden aus den Antwort-Headern herausgeschnitten
  (ein `Location`, das die Query wiederholt) und, wenn sie 8 Zeichen oder
  länger sind, aus dem Inhalt.
- Der Schlüssel wird verschlüsselt in der Datenbank gespeichert (siehe
  [Geheimnisse verschlüsselt gespeichert](../backups.md#secrets-encrypted-at-rest))
  und nur für die Anfrage entschlüsselt, der er hinzugefügt wird. Er ist an sein Plugin und seine Quelle gebunden: Ein versiegelter Schlüssel, der auf eine andere Quelle kopiert wird, lässt sich nicht öffnen. Die Datei des
  Hauptschlüssels liegt im Ordner `keys` des Datenordners, den keine
  Plugin-Sandbox lesen kann.
- `X-Forwarded-*`, `Forwarded`, `X-Real-IP`, `Via` und der Header, aus dem
  der Server die Adresse des Clients liest, werden aus den Headern des Plugins
  entfernt, bei `FetchLan` wie bei `Fetch`.

Was der Server bei jeder Anfrage durchsetzt:

- Nur `GET`, `HEAD` und `POST`, und nur auf einer deklarierten Route; der Inhalt eines `POST` ist auf 1 MiB begrenzt, der Antwortinhalt auf 8 MiB (`truncated` zeigt
  es an), die Anfrage auf 20 Sekunden, die Header auf 8 KiB, und ein Plugin
  hat höchstens 4 Anfragen gleichzeitig offen, `Fetch` und `FetchLan`
  zusammen.
- Ein 3xx wird dem Plugin unverändert zurückgegeben und nie verfolgt.
- Der Server verbindet sich mit der Adresse, die der Administrator bestätigt
  hat, und mit nichts anderem. Ein Name wird vor dem Verbinden erneut
  aufgelöst: Zeigt er nicht mehr auf die bestätigte Adresse, wird die Anfrage
  abgelehnt, bis der Administrator die neue bestätigt. Der Name eines Containers aus
  den eigenen Docker-Netzwerken des Servers (etwa `jellyfin`) ist die
  Ausnahme: Docker beantwortet die Rückwärtsauflösung der Adresse dieses
  Containers mit seinem Namen, gefolgt vom Namen des Netzwerks, demselben, den
  es auch für die eigene Adresse des Servers nennt, daher erkennt der Server ihn bei jeder Anfrage erneut und verbindet
  sich nur mit dieser Adresse innerhalb dieser Netzwerke, der Port bleibt
  fest. Jeder andere einteilige Name, ein Netzwerk-Alias oder ein Name, den
  der vorgelagerte Resolver beantwortet, wird wie jeder Name bestätigt und
  festgelegt. Ein Fall bleibt offen: Ein Docker vorgelagerter Resolver, der
  die Rückwärtsauflösung einer freien Adresse dieser Netzwerke mit dem
  eingegebenen Namen und demselben Netzwerknamen beantwortet, wird für einen
  Container gehalten. Loopback-, Link-Local-, unspezifizierte und
  Multicast-Adressen, die eigenen Adressen des Servers, die Netzwerk- und
  Broadcast-Adressen der eigenen Netzwerke des Servers sowie die
  Metadatendienste der Clouds (`100.100.100.200`, `fd00:ec2::254`, die Namen
  `metadata.google.internal`, `metadata` und `instance-data`) werden in jedem
  Fall abgelehnt: bei der Prüfung, bei der Freigabe und bei jeder Verbindung,
  auch für eine früher bestätigte Adresse. Automatisierungen lehnen dieselbe
  Liste ab.
- Bei HTTPS muss das Zertifikat des Servers den öffentlichen Schlüssel
  tragen, dessen SHA-256-Fingerabdruck der Administrator bestätigt hat.
  Seine Kette und sein Name werden nicht geprüft: Ein Server in einem
  Heimnetz hat ein selbstsigniertes Zertifikat oder eines für einen anderen
  Namen (Plex: `*.plex.direct`), also ist der festgelegte Schlüssel die
  Prüfung. Sie lässt sich nicht abschalten.
- Einfaches HTTP wird angenommen: Der Administrator wird gewarnt, dass
  Schlüssel und Daten unverschlüsselt übertragen werden.

Das Widerrufen einer Quelle löscht sie mit ihrem Schlüssel, der Zuordnung
ihrer Benutzer für den Import und ihrem letzten Importbericht. Alle Quellen
des Plugins werden gelöscht, wenn ein Update eine Berechtigung des Plugins
hinzufügt oder entfernt, und der Administrator erteilt sie erneut. Auf einer
Demo-Instanz wird `FetchLan` immer abgelehnt.

| Fall | Code |
|---|---|
| Kein Ziel freigegeben, die Freigabe wurde widerrufen, oder `source_id` benennt keine der Quellen des Plugins | `FAILED_PRECONDITION` |
| `source_id` leer, obwohl das Plugin mehrere Quellen hat („several sources: say which one“) | `FAILED_PRECONDITION` |
| Der Name wird nicht mehr zu der Adresse aufgelöst, die der Administrator bestätigt hat | `FAILED_PRECONDITION` |
| Das Zertifikat des Servers trägt den festgelegten Schlüssel nicht mehr | `FAILED_PRECONDITION` |
| Das Plugin ist deaktiviert, die Instanz ist eine Demo, die Adresse gehört zu denen, die immer abgelehnt werden, oder keine Route aus `lan_routes` deckt den Aufruf ab | `PERMISSION_DENIED` |
| Ein Pfad, der kein Pfad ist, eine andere Methode als `GET`, `HEAD` oder `POST`, ein Inhalt bei `GET` oder `HEAD`, ein Inhalt über 1 MiB, Header über 8 KiB | `INVALID_ARGUMENT` |
| Bereits 4 Anfragen des Plugins offen | `RESOURCE_EXHAUSTED` |
| Die Anfrage dauerte länger als 20 Sekunden | `DEADLINE_EXCEEDED` |
| Der Server ist nicht erreichbar | `UNAVAILABLE` |

## Liste der erlaubten Slots { #slot-whitelist }

Plugins dürfen Oberfläche nur in ausdrücklich erlaubte Slots einfügen.
Kritische Bereiche fehlen absichtlich.

| Slot | Anmeldung nötig | Hinweise |
|---|---|---|
| `home.section` | Ja | Inhaltsbereich der Startseite |
| `home.hero` | Ja | Bereich des großen Banners |
| `library.sidebar` | Ja | Seitenleiste der Bibliotheksansicht |
| `media.detail.sidebar` | Ja | Seitenleiste der Detailseite eines Mediums |
| `player.overlay` | Ja | Überlagerung im Player |
| `settings.user.appearance` | Ja | Bereich Darstellung in den Benutzereinstellungen |
| `sidebar.bottom` | Ja | Unterer Bereich der Navigationsleiste |
| `admin.nav` | Ja | Ein Navigationseintrag im Verwaltungsbereich, der die eigene Sandbox-Seite des Plugins öffnet; er fügt nichts in bestehende Verwaltungsbildschirme ein |
| `admin.plugin.config` | Ja | Das eigene Konfigurationspanel des Plugins, anstelle des generierten Formulars in seiner eigenen Karte auf dem Verwaltungsbildschirm der Plugins |

**Nie erlaubt:** `admin.*` (außer `admin.nav` und `admin.plugin.config`), `login.*`, `setup.*`,
`profile.security.*`. Diese Bereiche sind für Anmeldung oder Rechte kritisch,
und ein Einfügen dort würde eine Rechteausweitung oder Phishing ermöglichen.

Inhalt in `admin.nav` ist isoliert wie in jedem anderen Slot: Er wird in
einem `<iframe sandbox="allow-scripts">` ohne `allow-same-origin`
dargestellt, in einer Seite mit der Richtlinie `default-src 'none'`. Er ist
also fremder Inhalt, der im Verwaltungsbereich angezeigt wird, keine
Verwaltungsfähigkeit, die dem Plugin gewährt wird. Dasselbe gilt für
`admin.plugin.config`, mit einem weiteren Brückenaufruf dort:
`evey.config.save` schreibt die eigene Konfiguration dieses Plugins und sonst
nichts, mit der Sitzung des Administrators und gegen das Schema geprüft wie
das generierte Formular. Der Host beantwortet ihn nur in diesem Slot.

Die Brücke begrenzt, was ein Frame von der Seite verlangen darf:
`evey.toast` höchstens 3 Nachrichten pro Sekunde, 200 Zeichen, kein HTML;
`evey.navigate` nur `/home`, `/library`, `/media`, `/player`, `/settings`
und `/search`; `evey.openExternal` nur https-Seiten von `themoviedb.org` und
`imdb.com`, in einem neuen Tab, nach einem Klick im Frame (nur im Web);
`evey.resize` auf 50 bis 800 px begrenzt. Der Frame erhält
keinen Token: Der Host stellt für die Aufrufe `public` und `prefs` einen
Token für fünf Minuten aus, begrenzt auf (Plugin, Benutzer), und der Server
lehnt standardmäßig jede Methode ab, die dieser Token nicht nennt.

## Ablauf eines Updates { #update-workflow }

1. Der Administrator lädt ein neues ZIP hoch. `PreviewPluginUpdate` führt
   die statische Analyse und die Signaturprüfung aus und liefert den
   Unterschied bei Berechtigungen, Capabilities, Slots, `external_fetch` und `lan_routes`
   gegenüber der installierten Version.
2. Ist der Unterschied nicht leer, muss der Administrator ihn bestätigen,
   bevor das Update angewendet wird (`requires_ack = true`; über die
   Upload-Route `accept_permission_changes=true`).
3. Der Hash des Pakets wird bei der Vorschau festgehalten und beim Anwenden
   geprüft: Das analysierte ZIP ist genau das ZIP, das installiert wird.
4. Fügt der Unterschied eine Berechtigung hinzu oder entfernt er eine, wird
   die [LAN-Ziele](#lan-destination-rules) des Plugins, falls vorhanden, beim
   Anwenden widerrufen: Der Administrator erteilt sie erneut.
5. Der Signaturschlüssel wird auf Kontinuität geprüft: Ein Update, das mit
   einem anderen Schlüssel als die installierte Version signiert oder nicht
   mehr signiert ist, wird abgelehnt, bis der Administrator den neuen
   Herausgeber akzeptiert. Mit `EVEY_PLUGINS_COSIGN_POLICY=enforce` blockiert
   eine nicht vertraute oder ungültige Signatur beim Anwenden das Update,
   auch wenn die Vorschau bestanden hat.

## Automatische Updates { #automatic-updates }

Ein Plugin kann dem Repository folgen, aus dem es installiert wurde
(`https://github.com/<owner>/<repo>`). Jede Stunde liest der Server das
neueste Release über die GitHub-API, lädt dessen ZIP einmal herunter,
beurteilt diese Bytes und installiert genau diese Bytes, über die gesamte
oben beschriebene Installationskette.

- **Abgelehnt**, wenn die statische Analyse den Code ablehnt: ein kritischer
  Befund oder eine Warnung, die schon die Installation blockiert
  (`deserialization`, `obfuscation`, `native_code` ohne `native-binary`). Die
  Administratoren werden benachrichtigt; nichts wird installiert.
- **Für einen Administrator zurückgehalten**, wenn das Release eine
  Berechtigung, Fähigkeit, Anzeigefläche oder einen `external_fetch`-Host
  verlangt, den die installierte Version nicht hat, eine Art von
  Analysewarnung trägt, die die installierte Version nicht hatte, den `kind` (Theme und Plugin) oder die `language` ändert, eine Vorabversion ist, mit einem
  anderen Schlüssel oder nicht mehr signiert ist, oder wenn die installierte
  Version gar nicht signiert ist, oder wenn der Administrator automatische
  Updates ausgeschaltet hat. Die Administratoren werden einmal pro Release
  benachrichtigt.
- **Angewendet** in allen anderen Fällen. Die Version muss höher sein, das
  ZIP muss zur SHA-256 passen, die das Release veröffentlicht, das Release
  muss dasselbe Plugin sein (derselbe `name`), und das ZIP muss aus den
  Release-Dateien des Repositorys selbst kommen.

Die Signatur macht das sicher: Die Analyse erkennt bekannte Muster, nicht
jeden bösartigen Code, deshalb muss ein Release, das sich selbst installiert,
mit dem Schlüssel signiert sein, der bei der Installation des Plugins fest hinterlegt wurde. Wer das Repository ohne diesen Schlüssel übernimmt,
bekommt ein zurückgehaltenes Release, kein installiertes.

Drei weitere Schutzmaßnahmen umgeben diese Regel:

- Das Repository wird über seine dauerhafte GitHub-ID verfolgt, nicht über
  seinen Namen: Ein nach einer Umbenennung oder Löschung übernommener Name
  erreicht nichts.
- Installiert wird nur, solange das Plugin noch so ist, wie es beurteilt wurde. Wenn
  ein Administrator es deinstalliert, aktualisiert, seinen Schlüssel, das
  verfolgte Repository oder seinen Schalter ändert, während ein Release
  beurteilt wird, wird nichts installiert.
- Eine Installation über einen Repository-Link ist an die Bytes gebunden, die
  die Vorschau gezeigt hat: Die Vorschau gibt den ZIP-Link des Releases mit
  seiner SHA-256 zurück, und genau diese beiden erhält die Installation.

<!-- sources
manifest validation: internal/adapters/driven/pluginrunner/manifest.go - validateManifest, validateExternalFetch ; internal/domain/plugin/model.go - Validate ; capabilities.go - KnownPermissions, KnownCapabilities
escalated warnings, native-binary: internal/app/plugin/install.go - checkEscalatedWarnings, validateStagedPlugin
comments stripped before analysis: docs/SECURITY.md (Static analysis) ; internal/adapters/driven/pluginrunner/analyzer_normalize.go
subprocess, deny-fork, deny-inet, render-dev: cmd/evey-plugin-launcher/main.go ; i18n admin.plugins.subprocessWarning
resource defaults: internal/config/config.go - Plugins
permission per RPC: internal/adapters/driving/grpcapi/plugin_interceptor.go ; served or not: internal/adapters/driving/pluginhost/host_server.go
broker: internal/adapters/driving/pluginhost/fetch.go - Fetch, hostAllowed, maxFetchBytes, fetchTimeout
LAN routes: internal/domain/plugin/lan_routes.go - ParseLanRoute, LanRouteAllowed, checkLanRoutePath ; lan_routes_test.go ; pluginhost/fetch_lan_test.go - TestFetchLan_UndeclaredRoutesRefused ; fetch_lan.go - methodOverrideHeaders, maxLanBodyBytes ; internal/app/plugin/update.go - checkPermissionEscalation (lan_route:)
min_evey_version first: internal/domain/plugin/min_version.go - CheckMinEveyVersion ; pluginrunner/manifest.go - checkVersionFirst ; internal/app/plugin/min_version_chain_test.go
LAN destination: internal/adapters/driving/pluginhost/fetch_lan.go - FetchLan ; key sealed at rest: internal/app/plugin/lan_destination.go - Set, ResolveForFetch ; internal/pkg/ssrf/lan.go ; internal/domain/plugin/lan_destination.go ; internal/adapters/driven/postgres/migrations/000205_plugin_lan_destination_history_import.up.sql
frame connect-src: frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc ; internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy
slots: internal/domain/plugin/slots.go - AllowedSlots
bridge limits: frontend/packages/client/src/plugins/hostProtocol.ts ; token: internal/app/plugin/token_service.go - PluginTokenTTL ; docs/adr/0012-plugin-token-deny-by-default.md
update workflow: internal/app/plugin/update.go - ApplyUpdate ; internal/app/plugin/install.go - resolveExistingPlugin ; proto/evey/v1/admin_plugin.proto - PreviewPluginUpdate, ApplyPluginUpdate
automatic updates: internal/app/plugin/auto_update.go - updateFromRelease, newWarningCategories, checkUpdateExpectation ; update.go - KindChange, LanguageChange ; preview.go - ResolvedSource ; install.go - blockingWarning ; internal/adapters/driven/pluginrelease/github.go - Latest (asset prefix check) ; internal/domain/plugin/update.go - NormalizeRepoURL
-->
