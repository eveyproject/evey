---
source_sha: d1f18db41f6941dd9f26c328e9633edc572c69dc96f84fa9831c313b86c0ae1e
reviewed: true
---
# Plugins { #plugins }

Diese Seite richtet sich an Administratoren: wie Sie ein Plugin oder ein Theme
installieren, was Sie dabei akzeptieren und was der Server ihm auf Ihrem Host
erlaubt. Alles geschieht unter **Verwaltung → Plugins**. Die Seiten für
Plugin-Autoren sind [am Ende](#writing-a-plugin) aufgeführt.

Ein Plugin ergänzt Evey um etwas, das es selbst nicht kann: einen Abschnitt
auf der Startseite, eine Einblendung im Player, eine Metadatenquelle, ein
Theme. Jedes Plugin ist ein eigener Prozess, der über einen lokalen Socket mit
dem Server kommuniziert, durch eine Sandbox isoliert und auf die Berechtigungen
beschränkt, die sein Manifest angibt. Seine Oberfläche, falls es eine hat,
läuft in einem isolierten Rahmen der Seite.

<div class="evey-shot-pair" markdown>

<figure class="evey-shot" markdown="span">
  ![Die Startseite ohne Plugins](images/home-no-plugin.webp){ loading=lazy }
  <figcaption>Ohne Plugins.</figcaption>
</figure>

<figure class="evey-shot" markdown="span">
  ![Die Startseite mit dem Wetter-Plugin](images/home.webp){ loading=lazy }
  <figcaption>Mit dem Beispiel-Plugin für das Wetter: ein Abschnitt ganz oben, in seinem eigenen Rahmen dargestellt.</figcaption>
</figure>

</div>

## Offizielle Plugins { #official-plugins }

Das Evey-Projekt veröffentlicht die folgenden Plugins und Themes, jedes in
seinem eigenen Repository. Um eines zu installieren, fügen Sie den Link seines
Repositorys im Reiter **Von URL** von **Plugin installieren** ein: Der Server
nimmt das neueste Release, und das Paket folgt danach diesem Repository für
seine Updates. Ihre Releases sind mit dem Schlüssel des Projekts signiert, dem
von Anfang an vertraut wird.

| Name | Art | Was es tut | Repository |
| --- | --- | --- | --- |
| Wetter | Plugin | Das lokale Wetter auf der Startseite, vor einem dazu passenden Himmel. | [evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) |
| Marquee | Plugin | Eine Plakatwand aus Ihrer Bibliothek, mit einem Roulette für die Wahl des Films am Abend. | [evey-plugin-marquee](https://github.com/eveyproject/evey-plugin-marquee) |
| Librarian | Plugin | Listet wahrscheinliche Duplikate und die Filme auf, die in einer nummerierten Filmreihe fehlen. Es liest die Bibliothek und rührt nie eine Datei an. | [evey-plugin-librarian](https://github.com/eveyproject/evey-plugin-librarian) |
| Switcher | Plugin | Holt, was die Benutzer eines Jellyfin- oder Plex-Servers gesehen haben, und den Rest, den Sie wählen, von einem oder mehreren Servern ([siehe unten](#import-watch-history-from-jellyfin-or-plex)). | [evey-plugin-switcher](https://github.com/eveyproject/evey-plugin-switcher) |
| CShell | Theme | Ein Terminal-Look: reines Schwarz, Bernstein, Festbreitenschrift. | [evey-theme-cshell](https://github.com/eveyproject/evey-theme-cshell) |
| Dark Blue | Theme | Ein dunkelblaues Farbthema. | [evey-theme-dark-blue](https://github.com/eveyproject/evey-theme-dark-blue) |

Für ein eigenes Plugin ist [evey-plugin-template](https://github.com/eveyproject/evey-plugin-template) ein Repository als
Ausgangspunkt: ein minimales Plugin, seine Tests und der Workflow, der seine
Releases signiert.

## Ein Plugin installieren { #install-a-plugin }

1. Öffnen Sie unter **Verwaltung → Plugins** den Punkt **Plugin
   installieren** und wählen Sie die **Plugin-Datei (.zip)**. Liefert der
   Autor eine Signatur mit, fügen Sie sie unter **Signaturdatei (.zip.sig,
   optional)** hinzu. Der Reiter **Von URL** installiert stattdessen über
   einen `https://`-Link; ein einfacher `http://`-Link oder ein Pfad auf dem
   Server wird abgelehnt (siehe
   [Woher das Paket kommt](SECURITY.md#where-the-package-comes-from)). Hängen
   Sie `#sha256:<hash>` an den Link an, damit der Download geprüft wird.
   Ein Repository-Link, `https://github.com/<owner>/<repo>`, installiert das
   ZIP seines neuesten Releases, geprüft gegen die SHA-256, die das Release
   veröffentlicht, und das Plugin folgt danach diesem Repository für seine
   Updates (siehe [Automatische Updates](#automatic-updates)).
2. **Vorschau & Installieren** analysiert das Paket, ohne es zu installieren.
   Die Vorschau zeigt die **Berechtigungen** und **Fähigkeiten**, die das
   Plugin anfordert, das Ergebnis der **Statischen Analyse** und, wenn eine
   Signatur mitgegeben wurde, das **Signatur**-Urteil mit dem Herausgeber. Die
   Slots und die Hosts werden beim Update und im **Sicherheits-Dashboard**
   angezeigt.
3. Diese Liste ist verbindlich: Das ist alles, was das Plugin tun
   können wird. Bestätigen Sie, und das Plugin startet.

<figure class="evey-shot" markdown="span">
  ![Verwaltung → Plugins auf dem Demo-Server](images/admin-plugins.webp){ loading=lazy }
  <figcaption><strong>Verwaltung → Plugins</strong>: die verfügbaren Laufzeiten, die Ressourcenlimits und eine Karte pro Plugin (Oberfläche auf Englisch).</figcaption>
</figure>

Ein Paket, in dem die Analyse ein kritisches Muster findet, wird abgelehnt,
egal was Sie antworten. Warnungen werden angezeigt, die Entscheidung liegt bei
Ihnen. Die Laufzeit, die das Plugin startet, muss im Image des Servers
enthalten sein: Das Standard-Image bringt Python, Node.js, PHP, Ruby und Lua mit, das Image
`-nodejs` behält Python und Node.js, das Image `-lean` nur Python, und
[jede andere wird dem Image hinzugefügt](plugins/dev-setup.md#a-runtime-the-image-does-not-carry).
Die **Verfügbaren Laufzeiten** listen die Laufzeiten auf, die der Server
gefunden hat, und diejenige, über die jedes installierte Plugin startet.

!!! tip "Signierte Plugins"
    Ein Plugin-Autor kann das ZIP mit [cosign](https://docs.sigstore.dev/cosign/system_config/installation/)
    signieren; sein öffentlicher Schlüssel reist im Paket. Evey prüft die
    Signatur selbst (kein `cosign`-Programm) und zeigt **Signiert von
    <Herausgeber>**, wenn der Schlüssel in Ihrer Liste der **Vertrauenswürdigen
    Herausgeber** steht, sonst **Signiert, unbekannter Schlüssel** mit seinem
    Fingerabdruck (ein Klick vertraut ihm), **Nicht signiert** oder
    **Ungültig**. Ein Update, das den Schlüssel wechselt oder die Signatur
    weglässt, wartet auf Ihre ausdrückliche Zustimmung. Die Regel entscheidet
    den Rest:

    ```sh
    EVEY_PLUGINS_COSIGN_POLICY=enforce   # off | warn | enforce (Standard)
    ```

    Mit `enforce` werden nur vertrauenswürdige Herausgeber installiert: Dem
    Schlüssel des Evey-Projekts wird von Anfang an vertraut, den eines anderen
    Herausgebers markiert man in der Installationsvorschau als vertrauenswürdig.
    Mit `warn` wird das Urteil angezeigt und nichts blockiert. Für Autoren: siehe
    [Ihr Plugin signieren](plugins/dev-setup.md#7-sign-your-plugin).

## Ein Plugin aktualisieren { #update-a-plugin }

Auf der Karte des Plugins nimmt **Aus Quelle aktualisieren …** den
`https://`-Link des neuen ZIP entgegen und zeigt dieselbe Vorschau. Ein Update
muss eine höhere Version haben als die installierte. Verlangt es neue
Berechtigungen, Fähigkeiten, Slots oder Hosts, zeigt die Vorschau **Diese
Aktualisierung beantragt neue Berechtigungen** und listet den Unterschied
auf: Nichts wird übernommen, bevor Sie **Genehmigen und installieren**
wählen. Das analysierte Paket ist das installierte Paket: Sein Hashwert wird
beim Übernehmen des Updates noch einmal geprüft.

Die Quelle kann auch der Repository-Link des Plugins sein: Die Vorschau
zeigt dann dessen neuestes Release.

### Automatische Updates { #automatic-updates }

Ein Plugin, das über den Link seines Repositorys oder über einen Release-Link
dieses Repositorys installiert wurde, folgt dem Repository. Der Abschnitt
**Updates** seiner Karte zeigt das Repository (**Ändern** legt ein anderes
oder keines fest), den Schalter **Automatische Updates**, standardmäßig
eingeschaltet, und was die letzte Prüfung gefunden hat. Evey sieht sich das
neueste Release einige Minuten nach dem Start an, danach jede Stunde; **Jetzt
prüfen** tut es sofort.

Ein neueres Release wird beurteilt, bevor irgendetwas läuft:

| Was das Release enthält | Was passiert |
|---|---|
| Nichts Neues: keine neue Berechtigung, Fähigkeit, Anzeigefläche oder Host, keine neue Art von Analysewarnung, derselbe Signaturschlüssel | Wird von selbst installiert: **Version … automatisch installiert**. |
| Etwas Neues (eine Berechtigung, ein Host, ein Wechsel zwischen Theme und Plugin, eine andere Sprache), eine Vorabversion, eine nicht signierte installierte Version oder der Schalter aus | **Version … wartet auf Ihre Freigabe**, und die Administratoren erhalten eine Benachrichtigung. **Prüfen** öffnet die übliche Update-Vorschau, in der Sie den Unterschied freigeben. |
| Code, den die statische Analyse ablehnt | **Version … abgelehnt**, mit dem Grund, und die Administratoren erhalten eine Benachrichtigung. Es wird weder automatisch noch von Hand installiert. |

Ein unsigniertes Plugin aktualisiert sich nie selbst: Wer sein Repository
übernommen hat, könnte Code veröffentlichen, den die Analyse nicht erkennt,
und nur ein Signaturschlüssel, den er nicht besitzt, hält ihn auf. Eine
Benachrichtigung geht einmal pro Release hinaus, nicht jede Stunde. Die
Prüfung fragt die GitHub-API ab und lädt nur aus den Release-Dateien des
Repositorys herunter, von nirgendwo sonst.

Das Repository wird über die dauerhafte Nummer verfolgt, die GitHub ihm gibt,
nicht über seinen Namen: Ein umbenanntes oder übertragenes Repository wird
weiter verfolgt, und wer einen aufgegebenen Namen neu registriert, lässt damit nichts verfolgen. Die Installation über den Repository-Link installiert das Release, das
die Vorschau gezeigt hat, auch wenn zwischendurch ein neueres erscheint. Ein
bereits beurteiltes Release wird nicht erneut heruntergeladen, solange sich
auf keiner Seite etwas ändert. Evey fragt GitHub ohne Token ab, was 60
Anfragen pro Stunde und Adresse erlaubt: eine pro verfolgtem Plugin und
Stunde; ist das Kontingent aufgebraucht, hält die Prüfung bis zum nächsten
Durchlauf an.

## Die installierten Plugins verwalten { #manage-the-installed-plugins }

Jede Karte zeigt den Zustand des Plugins (**Aktiviert** oder
**Deaktiviert**) und bietet die folgenden Aktionen. Ein Abzeichen **Veraltete API** erscheint, wenn das laufende Plugin seit seinem Start ein veraltetes Feld der Plugin-API gesendet hat: Es funktioniert wie zuvor, und sein Tooltip nennt das Feld und seinen Ersatz. Aktualisieren Sie das Plugin, oder bitten Sie seinen Autor, die aktuellen Felder zu verwenden.

| Aktion | Was sie tut |
| --- | --- |
| **Aktiviert** / **Deaktiviert** | Startet oder stoppt den Prozess des Plugins. Ein deaktiviertes Plugin behält seine Dateien und seine Konfiguration. |
| **Konfiguration** | Die Einstellungen, die das Plugin angibt (ein API-Schlüssel, eine Stadt, eine Einheit...). Geheime Felder werden maskiert angezeigt und nie an den Browser zurückgeschickt. |
| **Protokolle** | Die letzten Zeilen, die das Plugin über den Host geschrieben hat. |
| **Metadaten** | Nur bei einem Metadaten-Plugin: die Felder, die es ersetzt, und der Abruf der vorhandenen Bibliothek ([weiter unten](#metadata-plugins)). |
| **Deinstallieren** | Entfernt den Prozess, die Dateien und die gespeicherten Daten des Plugins. |

**Ressourcenlimits** oben auf der Seite begrenzt jeden Plugin-Prozess. Die
Werte im Verwaltungsbereich sind die Standardwerte. Die Umgebungsvariable
legt sie fest, solange im Verwaltungsbereich noch nie gespeichert wurde.

| Feld | Standard | Umgebungsvariable |
| --- | --- | --- |
| **Max. Arbeitsspeicher (MiB)** | 256 | `EVEY_PLUGINS_MEMORY_MB` |
| **Max. Prozesse** | 64 | `EVEY_PLUGINS_PIDS_MAX` |
| **Max. Festplatte (MiB)** | 100 | `EVEY_PLUGINS_DISK_MAX_MB` |
| **CPU-Nice (0-19)** | 10 | `EVEY_PLUGINS_CPU_NICE` |
| **Sandbox-Modus** | `auto` | `EVEY_PLUGINS_SANDBOX_MODE` |

Arbeitsspeicher, Prozesse und Festplatte gelten beim nächsten Durchlauf der
Überwachung, die ein Plugin stoppt, das sie überschreitet. Die CPU-Priorität
gilt für danach gestartete Plugins, und eine Änderung des Sandbox-Modus startet
die laufenden Plugins sofort neu. `0` stellt für
Arbeitsspeicher und Prozesse den Standardwert wieder her; nur die Festplattengrenze behandelt `0` als „aus“.

Das **Sicherheits-Dashboard** hält pro Plugin die Befunde der Analyse, das
Ergebnis der Signaturprüfung und den letzten Fehler fest. Seine Zeile
**Host-Sandbox** zeigt den Sandbox-Modus, der auf dieser Maschine wirklich
gilt: Steht dort `basic`, bietet der Host keine Beschränkung des Dateisystems
pro Pfad, und [Plugin-Sandbox einrichten](plugins/sandbox-deployment.md)
erklärt, was zu ändern ist.

Plugins sind standardmäßig eingeschaltet. `EVEY_PLUGINS_ENABLED=false`
schaltet das gesamte Plugin-System ab.

## Metadaten-Plugins { #metadata-plugins }

Ein Metadaten-Plugin (Fähigkeit `metadata.provider`) liefert eigenen Text für
Ihre Filme und Serien, aus einer anderen Quelle als TMDB. Es ersetzt TMDB
nicht: TMDB erkennt weiterhin jeden Titel und liefert Besetzung, Bilder,
Bewertungen, Sammlungen und Übersetzungen. Der Text des Plugins wird neben dem
von TMDB gespeichert und Feld für Feld an seiner Stelle angezeigt.

Was ein Zuschauer liest, vom schwächsten zum stärksten:

1. der Text von TMDB, in der Sprache des Zuschauers, wenn TMDB ihn hat;
2. der Text des Plugins in dieser Sprache, für die Felder, die das Plugin
   ersetzen darf;
3. Ihre eigene Korrektur des Titels (**Metadaten bearbeiten** auf seiner
   Seite), die immer Vorrang hat.

**Metadaten** auf der Karte des Plugins wählt die Felder, die es ersetzt,
unter **Titel**, **Beschreibung** und **Slogan**. Solange Sie nichts gewählt
haben, ersetzt ein Plugin die Beschreibung und den Slogan, nie den Titel. Eine
Änderung gilt sofort für das, was das Plugin bereits geliefert hat; nichts wird
erneut abgerufen.

Das Plugin wird zu jedem Film und jeder Serie befragt, wenn sie zugeordnet
oder aktualisiert werden. **Für die ganze Bibliothek abrufen** im selben Bereich
befragt es zu den bereits vorhandenen Titeln, einem nach dem anderen, zeigt
den Fortschritt und am Ende, wie viele es gefunden hat und wie viele ohne
Antwort blieben. Eine Aktualisierung des Titels von TMDB überschreibt den Text
des Plugins nie; das Plugin zu deaktivieren blendet diesen Text aus, es zu
deinstallieren löscht ihn.

Staffeln und Episoden behalten den Text von TMDB, und die Suche findet weiterhin
die Titel von TMDB.

## Einem Plugin Zugriff auf einen Server Ihres Netzwerks geben { #give-a-plugin-access-to-a-server-of-your-network }

Ein Plugin mit der Berechtigung `network.lan` darf mit den Servern Ihres
eigenen Netzwerks sprechen, die Sie ihm erlauben: einem Jellyfin, einem Plex,
einem NAS, einem oder mehreren. Sein Manifest nennt keinen Server: Jeden
fügen Sie nach der Installation unter **Server in deinem Netzwerk** auf der
Seite des Plugins hinzu, und solange Sie das nicht getan haben, erreicht das
Plugin nichts. Das Plugin erfährt weder die Adresse eines Servers noch seinen
Schlüssel; es fragt beim Evey-Server einen Pfad auf einem seiner Server an,
und Evey ergänzt den Rest.

Jeder Server hat eine eigene Karte, mit seinem Namen, seinem Typ und seiner
Adresse: **Server hinzufügen** öffnet das Formular unten, mit zwei weiteren
Feldern. **Bezeichnung** ist Ihr Name für ihn („Jellyfin im Wohnzimmer“),
Pflicht und für das Plugin eindeutig. **Servertyp** (*Automatisch erkennen*,
*Jellyfin*, *Plex*) sagt dem Plugin, womit es spricht; die Wahl eines Typs
wählt auch gleich die Art vor, wie sein Schlüssel gesendet wird. Bleibt er
auf *Automatisch erkennen*, findet das Plugin es selbst heraus.

1. **Geben Sie die Adresse des Servers ein**, in **Serveradresse**: Schema,
   Host und Port: `http://192.168.1.10:8096`, `https://192.168.1.10:8920`
   oder der Name eines Containers im selben Docker-Netzwerk,
   `http://jellyfin:8096`. Antwortet das Tool unter einem Pfad seines Hosts
   statt an dessen Wurzel (ein Radarr mit der **URL Base** `/radarr`, ein
   Radarr hinter einem Reverse Proxy auf `/radarr`, ein Host, der mehrere
   Tools unter `/radarr` und `/sonarr` bereitstellt), hängen Sie diesen Pfad
   nach dem Port an: `http://192.168.1.20:8264/radarr`. Evey setzt ihn vor
   jeden Pfad, den das Plugin anfragt, und das Plugin sieht ihn nie: Ein
   Plugin, das `/api/v3/movie` aufruft, erreicht `/radarr/api/v3/movie`. Der
   Pfad wird abgelehnt, wenn ein Server ihn als einen anderen lesen könnte
   (`..`, `..;`, `/`, `\` oder `.` in `%` geschrieben, `%c0`, `%c1`), ebenso
   eine Query, ein Fragment sowie Name und Passwort in der Adresse.
   **Prüfen** verbindet sich damit und zeigt, was Evey gefunden hat.
2. **Bestätigen Sie die Adresse** (**Diese Adresse ist mein Server**). Die
   Prüfung zeigt die IP-Adresse, zu der der Name aufgelöst wird. Evey
   verbindet sich mit dieser Adresse und keiner anderen: Zeigt der Name später
   woanders hin (eine neue DHCP-Zuweisung, ein geänderter DNS-Eintrag), werden
   die Anfragen des Plugins abgelehnt, und die Karte meldet, dass sich die
   Adresse geändert hat, bis Sie die neue bestätigen. Der Name eines Containers in
   einem Docker-Netzwerk, in dem Evey liegt (der eigene Name des Containers,
   kein Netzwerk-Alias), ist die Ausnahme: Die Adresse des Containers ändert
   sich bei jedem Neustart, daher erkennt Evey diesen Container bei jeder
   Anfrage erneut und verbindet sich nur mit ihm; es gibt keine Adresse zu
   bestätigen. Jeder andere Name ohne Punkt wird wie die übrigen bestätigt.
3. **Bestätigen Sie bei HTTPS das Zertifikat.** Die Prüfung zeigt den
   SHA-256-Fingerabdruck des öffentlichen Schlüssels des Zertifikats, mit
   seinem Inhaber und Ablaufdatum. Vergleichen Sie ihn mit dem Zertifikat
   Ihres Servers. Sobald Sie ihn bestätigen, akzeptiert Evey diesen Schlüssel
   und keinen anderen. Dadurch funktioniert ein selbstsigniertes Zertifikat
   oder das Zertifikat von Plex für `*.plex.direct`: Keines von beiden lässt
   sich so prüfen wie das Zertifikat einer öffentlichen Website, also ist der
   von Ihnen bestätigte Schlüssel die Prüfung. Ein Server mit einem neuen
   Schlüssel (eine Neuinstallation, ein mit neuem Schlüssel erneuertes
   Zertifikat) wird abgelehnt, bis Sie den neuen Fingerabdruck bestätigen.
   Einfaches HTTP ist erlaubt, mit einer Warnung: Schlüssel und Daten gehen
   dann unverschlüsselt durch Ihr Netzwerk.
4. **Geben Sie den Schlüssel an und wie er gesendet wird.** Wählen Sie unter
   **Servertyp** Ihren Server, fügen Sie den Schlüssel unter **Schlüssel**
   ein, dann **Zugriff erteilen**. Für einen anderen Server wählen Sie
   **Benutzerdefiniert**: Nehmen Sie unter **Wie der Schlüssel gesendet wird**
   **In einem Header** oder **In einem URL-Parameter**, geben Sie seinen Namen
   unter **Name des Headers oder Parameters** ein und schreiben Sie, wenn der
   Server mehr als den bloßen Schlüssel erwartet, den ganzen Wert unter
   **Gesendeter Wert**, mit `{key}` genau einmal an der Stelle des Schlüssels.
   Die README des Plugins sagt, was es braucht; für die zwei gängigen Server:

    | Servertyp | Gesendet als | Schlüssel |
    | --- | --- | --- |
    | Jellyfin (Authorization-Header) | der Header `Authorization: MediaBrowser Token="<Schlüssel>"` | Ein API-Schlüssel aus **Dashboard > API Keys** von Jellyfin. |
    | Jellyfin (ApiKey-Abfrageparameter, Ausweichlösung) | der URL-Parameter `ApiKey` | Derselbe Jellyfin-API-Schlüssel. Nur wenn der Header Jellyfin nicht erreicht (siehe unten). |
    | Plex (X-Plex-Token) | der URL-Parameter `X-Plex-Token` | Das Token des Server-Eigentümers. |

    Der Schlüssel wird auf dem Evey-Server gespeichert, nie wieder angezeigt
    und nur an diesen Server gesendet: Der Schlüssel eines Servers öffnet nie
    einen anderen. **Ändern** bearbeitet den Zugriff; eine Änderung der
    Adresse verwirft den Schlüssel: Geben Sie ihn erneut ein.

**Was das Plugin aufrufen darf** listet über dem Formular jeden Aufruf auf,
den sein Manifest für diesen Server deklariert, eine Methode und einen Pfad
(`POST /api/v3/movie`, `GET /api/v3/rootfolder`). Der Schlüssel öffnet meist
den ganzen Server, Löschen inklusive; Evey lehnt jeden Aufruf, der nicht in
dieser Liste steht, ab, bevor er hinausgeht. Ein Plugin, das nur liest,
listet nur `GET`-Aufrufe. Ein Update, das einen Aufruf hinzufügt, wartet auf
Sie, wie eine neue Berechtigung.

Was das Plugin erhält, ist das, was dieser Server antwortet, und das Plugin
kann es in seinen Widgets Personen zeigen, die keine Administratoren sind.
Geben Sie einen Server nur einem Plugin frei, dem Sie anvertrauen, was dieser
Schlüssel lesen kann.

**Widerrufen** entfernt diesen Server sofort, mit seinem gespeicherten
Schlüssel, der Zuordnung seiner Benutzer und dem Bericht seines letzten
Imports; die anderen Server des Plugins bleiben, wie sie sind. Ein Update des
Plugins, das eine Berechtigung hinzufügt oder entfernt, entfernt alle seine
Server, und Sie erteilen sie erneut, nachdem Sie die neuen Berechtigungen
gelesen haben. Jedes Erteilen, Ändern und Widerrufen wird ins Audit-Protokoll
geschrieben, ohne den Schlüssel.

## Genehmigte Anfragen an ein Plugin übergeben { #hand-approved-requests-to-a-plugin }

Ein Plugin mit der Capability `request.fulfiller` kann die Medienanfragen,
die Sie genehmigen, übernehmen und an ein Tool in Ihrem Netzwerk
weiterreichen, etwa Radarr für Filme, Sonarr für Serien oder Lidarr für Musik. Sie wählen es
aus und verfolgen jede Anfrage, die es übernimmt, unter **Verwaltung →
Medienanfragen** ([Anfragen](administration/users.md#requests)). Es
übernimmt immer nur ein Plugin.

Das Plugin erhält jede Anfrage für einen Film, eine Serie oder Musik, die Sie genehmigen, und nur
diese: Eine ausstehende, abgelehnte oder verschobene Anfrage erreicht es
nie, und ein installiertes, aber nicht gewähltes Plugin erhält nichts. Es
erhält Titel, Jahr, Typ, IDs (TMDB, TVDB, IMDb, oder MusicBrainz für Musik) und Staffeln der Anfrage und
eine opake Referenz auf den Anfragenden, gleich für alle Anfragen
einer Person an dieses Plugin und anders für jedes andere Plugin; nicht den
Namen und sonst nichts über Ihre Benutzer, ihre
anderen Anfragen oder Ihre Notizen. Es erreicht das Tool über den Server,
den Sie ihm unter **Server in deinem Netzwerk** freigeben
([oben](#give-a-plugin-access-to-a-server-of-your-network)), nur mit den
Aufrufen, die sein Manifest auflistet, und meldet nur zu den Anfragen, die
ihm übergeben wurden, bis jede abgeschlossen ist. Eine Meldung zu einer
anderen Anfrage, oder nachdem Sie ein anderes Plugin gewählt haben, wird
abgelehnt und im Audit-Log festgehalten.

Automatisierungen bleiben der andere Weg: ein Webhook auf **Anfrage:
genehmigt**, ohne Plugin ([Automatisierungen](administration/automations.md)).

## Den Wiedergabeverlauf aus Jellyfin oder Plex importieren { #import-watch-history-from-jellyfin-or-plex }

Das Plugin Switcher liest, was jeder Benutzer eines Jellyfin- oder
Plex-Servers gesehen hat, und Evey markiert dieselben Filme und Episoden in
den Profilen, die Sie wählen: gesehen oder nicht, wo die Wiedergabe
aufgehört hat, wie oft und wann. Es kann mehrere Server nebeneinander
halten, zum Beispiel einen Jellyfin und einen Plex: Jeder hat seine eigene
Zuordnung, seine eigene Simulation und seinen eigenen Bericht, in seiner
Karte auf der Seite des Plugins.

**Was der Import übernimmt.** Den Wiedergabeverlauf, immer. Und nur, wenn Sie
sie für einen Benutzer anhaken: die Audio- und Untertitelsprachen, die
Favoriten, die Likes und Dislikes, die Playlists, das Bild, die
Altersbeschränkungen und den Bibliothekszugriff.

**Was er nie anrührt.** Eveys Titel und ihre Identifizierung, alles bereits
Gesehene (ein Import setzt nie etwas auf ungesehen zurück), die Passwörter und
den Quellserver, der nur gelesen wird.

1. **Installieren Sie Switcher** aus
   [Offizielle Plugins](#official-plugins). Es verlangt `network.lan` und
   `history.import`.
2. **Geben Sie ihm Zugriff auf Ihre Server**, wie
   [oben](#give-a-plugin-access-to-a-server-of-your-network) beschrieben,
   eine Karte pro Server.
3. **Ordnen Sie die Benutzer zu.** Öffnen Sie die Seite des Plugins in der
   Administration, über den Link auf seiner Karte, und die Karte des Servers,
   aus dem importiert werden soll. **Nutzer laden** listet die Benutzer dieses
   Servers auf. Wählen Sie für jeden den **Evey-Nutzer** und
   das **Profil**, in das sein Verlauf geht, und speichern Sie die Zuordnung.
   Ein Quellbenutzer, der auf **Nicht importieren** bleibt, wird übersprungen:
   Von ihm wird nichts geschrieben.
   Die Liste zeigt auch das Bild und die Spracheinstellungen jedes Benutzers, wenn die Quelle sie hat. Trägt ein Quellbenutzer den Namen genau eines Evey-Nutzers, wird dieser vorgeschlagen, mit seinem gleichnamigen Profil, sonst seinem Standardprofil: Nichts wird behalten, bevor Sie speichern.
4. **Simulieren Sie.** Das Plugin liest den Verlauf jedes zugeordneten
   Benutzers im Hintergrund, einen nach dem anderen, und Evey berechnet, was
   der Import ändern würde, ohne schon etwas zu schreiben. Pro Plugin läuft
   immer nur eine Simulation: Die des nächsten Servers wartet, bis die erste
   endet. Die Vorschauen zweier Server können dann nebeneinander warten, jede
   für sich angewendet.
5. **Prüfen Sie die Vorschau.** Pro Benutzer: die neu als gesehen markierten
   Medien, die hinzugefügten Fortsetzungspositionen, die Evey-Positionen, die
   der Import ersetzen würde (gesondert gezeigt: Eine neuere Position der
   Quelle gewinnt gegen eine ältere in Evey), die behaltenen Evey-Positionen,
   weil sie neuer sind, die erhöhten Wiedergabeanzahlen bei Titeln, die Evey
   schon als gesehen hatte, die aktualisierten Daten der letzten Wiedergabe
   und die nicht gefundenen Medien. Schließen Sie einen Benutzer aus, um ihn
   aus diesem Import herauszuhalten. Darunter folgen die Kategorien, die Sie
   hinzufügen können, jede mit einem nicht angehakten Kästchen, nur gezeigt,
   wenn es etwas zu tun gibt:
   - **Sprachen**, wenn die Audio- oder Untertitelsprache der Quelle von der
     des Profils abweicht.
   - **Favoriten**: die neuen; ein Favorit wird nie entfernt.
   - **Likes**: nur gesetzt, wo das Profil keine Meinung hat; eine andere
     Meinung in Evey bleibt.
   - **Playlists**, nach Namen im Profil: Eine neue wird mit den gefundenen
     Medien angelegt, in der Reihenfolge der Quelle; eine vorhandene wird um
     die Medien ergänzt, die ihr fehlen. Eine intelligente Playlist dieses
     Namens bleibt unberührt.
   - **Bild**: das der Quelle ersetzt das des Profils.
   - **Altersbeschränkungen**: Die Altersgrenze und die gesperrten Tags der
     Quelle ersetzen die des Profils, mit eingeschalteter Kindersicherung.
     Die PIN und die Kinderprofil-Kennzeichnung werden nie geändert: Bei
     einem Profil, das kein Kinderprofil ist, greift die Grenze erst, sobald
     es eine PIN hat.
   - **Bibliothekszugriff**: für den Evey-Nutzer, also für jedes seiner
     Profile. Die Bibliotheken der Quelle werden Ihren nach Namen zugeordnet,
     sonst nach dem Namen ihres Ordners; eine ohne Gegenstück wird angezeigt.
     Sehen zwei Quellbenutzer, die demselben Evey-Nutzer zugeordnet sind,
     unterschiedliche Bibliotheken, wird er nicht angeboten.
6. **Wenden Sie ihn an.** Evey schreibt genau das, was die Vorschau gezeigt
   hat, für die nicht ausgeschlossenen Benutzer, und die Kategorien, die Sie
   angehakt haben: die Sprachen in den Profileinstellungen und in dem, womit
   Evey die Audio- und Untertitelspuren wählt, den Rest wie oben beschrieben.
   Eine Vorschau kann eine Stunde lang angewendet werden. Sie wird abgelehnt,
   wenn ein Profil seit der Simulation eines ihrer Medien abgespielt hat, wenn
   sich ein Profil, ein Benutzer oder eine Playlist geändert hat, in die das
   Anwenden schreibt, oder wenn sich die Zuordnung eines enthaltenen Benutzers
   geändert hat: Simulieren Sie erneut, die neue Vorschau geht vom aktuellen
   Stand aus. Ein Favorit oder ein Like, den Sie inzwischen gesetzt haben,
   bleibt einfach erhalten. **Verwerfen** löscht eine Vorschau, ohne etwas zu
   schreiben.
7. **Lesen Sie den Bericht** des angewendeten Imports: wann und von wem er
   angewendet wurde, dann ein Satz pro einbezogenem Benutzer, der sagt, was
   er bekommen hat (Titel, die gesehen wurden, hinzugefügte oder ersetzte
   Fortsetzungspunkte, erhöhte Wiedergabezähler und die geschriebenen
   optionalen Kategorien, etwa hinzugefügte Favoriten oder erstellte
   Playlists), der Hinweis, dass nichts zurückgesetzt wurde, und die
   empfangenen Einträge, aufgeteilt in geschrieben, bereits aktuell und nicht
   in Evey gefunden. Darunter stehen die nicht gefundenen Medien (die ersten,
   mit Titel und Jahr), die nicht zugeordneten Benutzer und die Fehler, auf
   die ein Quellbenutzer gestoßen ist.

Ein erneuter Durchlauf ist unbedenklich: Ein Import setzt nie ein gesehenes
Element zurück, senkt nie einen Wiedergabezähler und ersetzt nie ein neueres
Datum, also ändert ein zweiter Durchlauf nichts von dem, was der erste schon
getan hat, und fügt hinzu, was seitdem gesehen wurde.

**Wie die Medien gefunden werden.** Zuerst über ihre Datei: den Pfad der
Datei innerhalb ihrer Bibliothek, dann ihren Namen und ihre Größe. Eine so
gefundene Datei entscheidet, auch wenn die IDs der Quelle auf einen anderen
Titel zeigen, und Eveys eigene Zuordnung des Titels wird nie geändert. Ohne
Datei über ihre IDs (TMDB, IMDb, TVDB), so wie der Quellserver sie kennt,
dann über Titel und Jahr (ein Film, dessen Jahr die Quelle nicht kennt, wird
nur über seine IDs gefunden). Eine Episode wird über ihre Datei gefunden,
sonst über ihre Serie, dann über ihre Staffel und Nummer. Ein Medium,
das in zwei Ihrer Bibliotheken liegt, wird in beiden markiert. Ein Medium, das
Evey nicht finden kann, wird im Bericht aufgeführt, und für es wird nichts
geschrieben: Prüfen Sie seine Zuordnung in Evey und starten Sie den Import
dann erneut.

**Was jede Quelle liefern kann.** Keiner der beiden Server liefert eine E-Mail-Adresse, daher richtet sich der Vorschlag nur nach dem Namen. Die Sprachen kommen als der zweibuchstabige Code an, den Evey speichert; eine Sprache, die die Quelle nicht setzt oder die Evey nicht kennt, wird nicht angezeigt.

- **Plex.** Das Plugin spricht nur mit Ihrem Server, nie mit plex.tv, mit dem
  Token des Eigentümers. Für den Server-Eigentümer liest es den vollständigen
  Zustand: gesehen, Fortsetzungspositionen, Wiedergabezähler und Daten. Für
  die anderen Konten (verwaltete Benutzer, Freunde, die auf dem Server
  abgespielt haben) behält Plex in seinem Verlauf nur die Wiedergaben, die bis
  zum Ende liefen: Sie kommen als gesehen an, mit ihrer Anzahl und ihrem
  Datum, aber ohne Fortsetzungsposition, und ein Element, das von Hand als
  gesehen markiert wurde, ohne abgespielt zu werden, fehlt. Steht
  **Secure connections** von Plex auf **Required**, verwenden Sie die
  `https`-Adresse: Einfaches `http` wird abgelehnt.
  Geben Sie das Token auch bei einem Server an, der mit keinem Plex-Konto
  verknüpft ist: Ein solcher Server antwortet ohne Token nur den Netzen, die
  er als lokal betrachtet, und in Docker ist das allein das Subnetz seines
  ersten Netzwerks, sodass eine Anfrage aus einem anderen Docker-Netzwerk eine
  *401* erhält.
  Ein Bild, das auf plex.tv liegt, der übliche Fall bei einem mit Plex verknüpften Konto, wird nicht angezeigt: Das Plugin greift nicht auf das Internet zu.
  Ein Server führt keine eigenen Favoriten, also kommen keine mit; die
  Playlists sind die des Besitzers, eine Bewertung ab 8 ist ein Like und eine
  bis 2 ein Dislike; die Altersbeschränkungen und der Bibliothekszugriff
  eines Kontos liegen auf plex.tv, also wird davon nichts angeboten.
- **Jellyfin.** Der vollständige Zustand jedes Benutzers, mit Bild,
  Spracheinstellungen, Favoriten, Likes (eine Wertung ohne Like oder Dislike
  zählt nicht als solches), Playlists, Altersbeschränkungen und
  Bibliothekszugriff. Verwenden Sie den
  Servertyp **Jellyfin (Authorization-Header)**. `X-Emby-Token` und `api_key`
  werden ab Jellyfin 12 standardmäßig abgelehnt. Der Servertyp **Jellyfin
  (ApiKey-Abfrageparameter, Ausweichlösung)** funktioniert auch, legt den
  Schlüssel aber in die URL, wo die Logs eines Proxys ihn behalten können:
  Wählen Sie ihn nur, wenn der Header Jellyfin nicht erreicht, hinter einem
  Reverse Proxy, der `Authorization` entfernt oder ersetzt. Evey wechselt nie
  von selbst dorthin: Ein *401* bleibt ein *401*, bis Sie den Servertyp
  ändern.

!!! tip "Jellyfin antwortet mit einem leeren 503"
    Ist in Jellyfin **LAN networks** ausgefüllt und sind Fernverbindungen
    ausgeschaltet, lehnt Jellyfin jeden Client außerhalb dieser Netzwerke mit
    einem leeren `503` ab, und Evey liegt in seinem Docker-Netzwerk außerhalb
    davon. Fügen Sie das Docker-Subnetz von Evey zu **LAN networks** hinzu oder
    erlauben Sie Fernverbindungen, unter **Dashboard > Networking** von
    Jellyfin. Das Subnetz zeigt
    `docker network inspect <network> --format '{{(index .IPAM.Config 0).Subnet}}'`.

## Was ein Plugin auf Ihrem Host tun kann { #what-a-plugin-can-do-on-your-host }

Egal, was sein Manifest angibt, ein Plugin:

- sieht sein eigenes Verzeichnis, weder die Daten des Servers noch die
  Mediendateien;
- hat keinen direkten Netzwerkzugang: Ein Plugin mit der Berechtigung
  `network` erreicht nur die Hosts, die es angegeben hat, über den Server, mit
  `GET` und `HEAD`; ein Plugin mit `network.lan` erreicht die Server
  Ihres Netzwerks, für die Sie ihm Zugriff erteilt haben, und sonst nichts;
- kann keine Kindprozesse starten, es sei denn, es gibt `subprocess` an;
- läuft unter den Ressourcenlimits oben und, wenn der Host es erlaubt, unter
  einem eigenen Benutzer.

Seine Oberfläche ist auf die Slots beschränkt, die das Manifest angibt: einen
Abschnitt oder den großen Bereich oben auf der Startseite, eine Seitenleiste
in einer Bibliothek oder auf einer Detailseite, eine Einblendung im Player,
die Darstellungseinstellungen, den unteren Teil der Navigationsleiste oder
einen Eintrag im Verwaltungsmenü, der die eigene Seite des Plugins öffnet.
Ein Plugin kann nie etwas in den Bildschirmen für Anmeldung, Einrichtung und
Sicherheit oder in den vorhandenen Verwaltungsbildschirmen anzeigen. In seinem
Rahmen hat es keinen Zugriff auf die Seite, Ihre Cookies oder Ihre Sitzung:
Was es vom Server liest, läuft über ein kurzlebiges Token, das auf die zwei
Berechtigungen beschränkt ist, die es verlangen darf (`public` für eine
sichere Auswahl aus Medientiteln und Postern, `prefs` für die Einstellungen
des aktuellen Benutzers in seinem eigenen Namensraum).

Die Berechtigungen, die ein Plugin verlangen kann, stehen unter
[Berechtigungen und Slots](plugins/security-model.md). Wie die Sandbox
funktioniert und was sie trotzdem nicht verhindern kann, steht unter
[Plugin-Sandbox und Bedrohungsmodell](SECURITY.md).

!!! warning "Der Server prüft, welche Hosts ein Plugin kontaktiert, nicht welche Daten es sendet"
    Steht ein Host einmal auf der Liste eines Plugins, kann der Server nicht
    prüfen, was das Plugin an ihn schickt. Prüfen Sie ein Plugin eines
    Drittanbieters vor der Installation, wie jede andere Software, und
    betrachten Sie seine Host-Liste als Liste derer, die die Titel Ihrer
    Bibliothek erhalten können.

## Themes { #themes }

Ein Theme ist ein Paket mit `kind: theme` ohne Prozess: ein Stylesheet und
optional ein Skript, das isoliert in einem versteckten Rahmen läuft. Es wird
über denselben Dialog **Plugin installieren** installiert; das Stylesheet wird
bei der Installation bereinigt. Jeder Benutzer wählt es dann unter
**Einstellungen → Darstellung → Design**. Was ein Theme enthalten darf, steht
unter [Themes](themes.md).

Die Themes des Projekts stehen unter
[Offizielle Plugins](#official-plugins).

## Ein Plugin schreiben { #writing-a-plugin }

| Seite | Inhalt |
| --- | --- |
| [Ein Plugin schreiben](plugins/dev-setup.md) | Ein erstes Plugin Schritt für Schritt, der Installationsablauf, Signieren, Verteilung. Fangen Sie hier an. |
| [Plugin-API-Referenz](plugins/api-reference.md) | Das Manifest, die Backend-Aufrufe und der Datenspeicher, die `evey.*`-Brücke der Oberfläche. |
| [Berechtigungen und Slots](plugins/security-model.md) | Was ein Manifest angeben darf, was bei der Installation geprüft wird, die Regeln für externe Abrufe, die Slots. |
| [Themes](themes.md) | Die Oberfläche mit CSS und einem Skript in einer Sandbox umgestalten. |
| [Webhooks und API-Schlüssel](webhooks-api-keys.md) | Evey mit anderen Werkzeugen verbinden, ohne ein Plugin zu schreiben. |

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
