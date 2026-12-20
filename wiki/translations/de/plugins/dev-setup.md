---
source_sha: 1ba94e93b001bb986bbda6b0c6069f0e0f0665adfd526577dbdacba71a65053e
reviewed: true
---
# Ein Plugin schreiben { #writing-a-plugin }

Diese Seite führt einen Entwickler von einem Klon von Evey zu einem Plugin,
das auf einem lokalen Server läuft, und dann zu einem signierten Paket, das
andere Administratoren installieren können. Die Anleitung in
[Abschnitt 3](#3-your-first-plugin-step-by-step) ist der direkte Weg; der
Rest ist Nachschlagematerial, zu dem Sie zurückkehren werden. Die Aufrufe und
Felder selbst stehen in der [Plugin-API-Referenz](api-reference.md).

```mermaid
flowchart LR
  subgraph server["Evey-Server"]
    host["HostService<br/>prüft jeden Aufruf gegen<br/>die angegebenen Berechtigungen"]
    ui["Weboberfläche<br/>Plugin-Slots"]
  end
  subgraph plugin["Plugin, in seiner Sandbox"]
    backend["PluginService<br/>Ihr Backend-Prozess"]
    front["Frontend-Modul<br/>isolierter iframe"]
  end
  backend <-->|"gRPC über einen Unix-Socket"| host
  front <-->|"postMessage-Brücke"| ui
  host -->|"Fetch: nur angegebene Hosts"| net(("Internet"))
```

Ein Plugin ist ein ZIP mit einer `plugin.yaml` auf oberster Ebene und einem
Backend-Prozess, den der Server in einer Sandbox startet. Der Prozess bietet
einen kleinen gRPC-Dienst auf einem Unix-Socket an und ruft den Server über
einen anderen zurück. Es kann auch ein Oberflächenmodul mitbringen, das in
einem isolierten Frame der Seite dargestellt wird. Mit externen Diensten
kommuniziert es nur über den Server, und nur mit den Hosts, die es angegeben hat.

## 1. Voraussetzungen { #1-prerequisites }

| Werkzeug | Wozu |
|---|---|
| Go 1.27, Node.js 22 mit pnpm, Docker mit Compose | Die Entwicklungsumgebung (`make dev`) baut den Server und die Web-App. |
| `bubblewrap` (`bwrap`) | Nur für die Sandbox-Modi `bubblewrap` und `strict`. Der Standardmodus `auto` nutzt Landlock und braucht ab Kernel 5.13 nichts weiter. |
| [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) | Um Ihr Paket vor der Verteilung zu signieren ([Abschnitt 7](#7-sign-your-plugin)). Zum Entwickeln nicht nötig. |

Wählen Sie die Sprache Ihres Plugins. Der Einstiegspunkt nennt, was es startet: eine Laufzeit des Images (`node main.js`, `python3 main.py`, `java -jar plugin.jar`, `dotnet plugin.dll`) oder eine Binärdatei, die das Paket mitbringt (`go`, mit der Berechtigung `native-binary`). Das Standard-Image enthält Python, Node.js, PHP, Ruby und Lua. Das Image `-nodejs` behält Python und Node.js, das Image `-lean` nur Python. Jede andere Laufzeit wird dem Image hinzugefügt ([weiter unten](#a-runtime-the-image-does-not-carry)). Ein Plugin, dessen Einstiegspunkt einen Befehl nennt, der dem Image fehlt und den sein Paket nicht mitbringt, wird bei der Installation abgelehnt.

Was jedes Image einem Plugin bereitstellt, nach `language`:

| `language` | Images | Interpreter | gRPC aus dem Image | Was das Paket mitbringt |
|---|---|---|---|---|
| `python` | Standard, `-nodejs`, `-lean` | Python 3.13 | `grpcio`, `protobuf` | Seinen Code. Der Server kopiert die erzeugten Stubs neben den Einstiegspunkt. |
| `nodejs` | Standard, `-nodejs` | Node.js 24 ab 0.1.21, 20 bis 0.1.20 | `@grpc/grpc-js` 1.14.7, `@grpc/proto-loader` 0.8.1, ab 0.1.9 | Seinen Code. Bis 0.1.8 beide gRPC-Module in seinem `node_modules`. |
| `php` | Standard | PHP 8.4 | keines | Eine gRPC-Implementierung und die damit erzeugten Stubs. |
| `ruby` | Standard | Ruby 3.3 | keines | Eine gRPC-Implementierung und die damit erzeugten Stubs. |
| `lua` | Standard | Lua 5.4 | keines | Eine gRPC-Implementierung und die damit erzeugten Stubs. |
| `bash`, `sh` | alle drei | bash 5.2, dash | keines | Das, was den gRPC-Socket bedient. |
| `go` | alle drei | keiner, kompiliert | nicht nötig | Eine statische Binärdatei, mit der Berechtigung `native-binary`. |

Node.js ist das offizielle Binary der Langzeit-Support-Linie, die die Tabelle
nennt, und im Image-Build festgelegt. Die übrigen Interpreter und die
Python-Module sind die Pakete der Debian-Version, auf
der das Image gebaut wird; ihre Hauptversionen ändern sich nur mit ihr. Die
beiden Node.js-Module sind in `docker/plugin-runtime-node/package.json`
festgelegt. Der Image-Build schlägt fehl, wenn eines davon nicht geladen
werden kann: Ein Image erscheint nie ohne das, was diese Tabelle verspricht.

Die gRPC-Schnittstelle ist in einer einzigen Datei definiert, `proto/plugin/v1/plugin_api.proto`.
Nur
das Python-SDK liefert erzeugte Stubs; die anderen Sprachen unter
`sdk/<language>/` enthalten die `.proto`. Der Server kopiert die Dateien Ihrer
Sprache beim Start des Plugins neben Ihren Einstiegspunkt. Das Image stellt
Python-Plugins `grpcio` bereit, sie müssen also nichts mitliefern. Die Images
`nodejs` und `full` stellen Node.js-Plugins auf dieselbe Weise `@grpc/grpc-js`
und `@grpc/proto-loader` bereit. Die Images bis 0.1.8 tun das nicht: Ein
Node.js-Plugin, das auch darauf laufen soll, behält beide im `node_modules`
seines Pakets, und eines, das sich auf das Image verlässt, erklärt das mit
`min_evey_version`. Ein im Paket mitgeliefertes `node_modules` hat immer Vorrang
vor dem des Images. Für eine andere Sprache erzeugen Sie die Stubs mit `protoc` und legen sie ins
ZIP:

```bash
protoc --proto_path=proto \
       --<lang>_out=OUT_DIR --grpc_<lang>_out=OUT_DIR \
       proto/plugin/v1/plugin_api.proto
```

`make plugin-sdk` erzeugt die mitgelieferten Stubs neu. Jede
`sdk/<lang>/README.md` nennt das gRPC-Plugin, das ihre Sprache braucht.

### Eine Laufzeit, die das Image nicht mitbringt { #a-runtime-the-image-does-not-carry }

Installieren Sie die Laufzeit in einem Image, das auf dem von Evey aufbaut, und verwenden Sie dieses Image in Ihrer `compose.yaml`. Der Server startet jeden Befehl in seinem `PATH`, sonst ändert sich nichts. Zwei Beispiele, eine JRE für Plugins, die als `.jar` ausgeliefert werden, und die .NET-Laufzeit für Plugins, die als `.dll` ausgeliefert werden:

```dockerfile title="Dockerfile"
FROM eveyproject/evey:latest

# Java: plugins shipped as a .jar, started by "java -jar plugin.jar"
# (the JRE's install script links its manual page, a slim image has no man1)
RUN mkdir -p /usr/share/man/man1 \
    && apt-get update && apt-get install -y --no-install-recommends openjdk-21-jre-headless \
    && rm -rf /var/lib/apt/lists/*

# .NET: plugins shipped as a .dll, started by "dotnet plugin.dll"
RUN curl -fsSL https://packages.microsoft.com/config/debian/13/packages-microsoft-prod.deb -o /tmp/ms.deb \
    && dpkg -i /tmp/ms.deb && rm /tmp/ms.deb \
    && apt-get update && apt-get install -y --no-install-recommends dotnet-runtime-8.0 \
    && rm -rf /var/lib/apt/lists/*
```

Das Manifest des Plugins nennt die Laufzeit in seinem Einstiegspunkt. Eine `.jar` oder eine `.dll` kann die statische Analyse nicht lesen, deshalb deklariert das Paket `native-binary`, wie ein kompiliertes Go-Plugin:

```yaml title="plugin.yaml"
language: java                  # a label: no stubs are copied for it
entrypoint: java -jar plugin.jar
permissions:
  - native-binary
```

Das Paket bringt seine eigene gRPC-Implementierung mit (grpc-java in der `.jar`, Grpc.Net im Ordner der `.dll`). In der Sandbox sieht das Plugin über die üblichen Systemverzeichnisse hinaus das Installationsverzeichnis der Laufzeit, wenn es unter `/opt` liegt, und die Verzeichnisse unter `/etc`, auf die das Paket der Laufzeit verweist (`/etc/alternatives`, `/etc/java-21-openjdk`), sonst nichts. Eine Laufzeit, die anderswo außerhalb der Systemverzeichnisse oder in einem Verzeichnis installiert ist, das auch die Plugins oder den Server enthält, wird abgelehnt: Installieren Sie sie unter `/usr` oder in einem eigenen Verzeichnis unter `/opt`. Die JVM und der .NET-Garbage-Collector bemessen ihren Heap nach dem Speicherlimit des Plugins (**Max. Arbeitsspeicher (MiB)** unter **Ressourcenlimits**), nicht nach dem Speicher des Hosts; ein `-Xmx` am Einstiegspunkt hat bei Java weiterhin Vorrang.

## 2. Evey lokal starten { #2-bring-up-evey-locally }

```sh
git clone git@github.com:eveyproject/evey.git
cd evey
cp .env.dev.example .env.dev   # dann MEDIA_DIR, EVEY_DB_PASSWORD, MEILI_MASTER_KEY setzen
make setup                      # einmalig: trägt evey.test in /etc/hosts ein
make dev                        # postgres, meilisearch, der Server (Air), die Web-App (Vite)
```

Öffnen Sie `https://evey.test`. Der Einrichtungsassistent legt beim ersten
Start das Administratorkonto an, wie in
[Ersteinrichtung](../getting-started/first-setup.md) beschrieben.
In diesem Entwicklungsstack liegen Plugin-Dateien in `./plugins/<plugin-id>/`,
im Container als `/data/plugins` eingehängt.

## 3. Ihr erstes Plugin, Schritt für Schritt { #3-your-first-plugin-step-by-step }

Das Beispiel `examples/plugins/nodejs-example` ist das kleinste vollständige
Plugin: Es bedient `PluginService`, verbindet sich mit `HostService` und
schreibt eine Zeile in sein Protokoll, wenn der Server es startet. Wir
kopieren es, ändern eine Sache und installieren es.

1. **Kopieren Sie das Beispiel.**

    ```sh
    cp -r examples/plugins/nodejs-example ~/hello-plugin
    cd ~/hello-plugin
    ```

2. **Geben Sie ihm einen Namen.** Bearbeiten Sie `plugin.yaml`:

    ```yaml title="plugin.yaml"
    name: hello-plugin          # eindeutig, kebab-case
    kind: plugin
    version: 1.0.0              # semver: bei jedem Hochladen erhöhen
    description: Says hello in its log
    author: you
    language: nodejs            # die Laufzeit, die der Server haben muss
    entrypoint: node main.js    # die Befehlszeile, die der Server startet
    permissions:
      - api.library             # erlaubt dem Backend, Medien zu lesen
    ```

    `language` sagt dem Server, welche Stubs er kopieren soll. `entrypoint`
    ist das, was er startet, im Verzeichnis des Plugins, mit der Umgebung aus
    dem nächsten Schritt. Sein erstes Wort ist ein Befehl des Images (`node`)
    oder eine Datei des Pakets.

3. **Lesen Sie `main.js`.** Der Server übergibt dem Prozess drei Variablen:
   `EVEY_PLUGIN_ID`, `EVEY_PLUGIN_SOCK` (der Socket, auf dem *Ihr* Prozess
   lauschen und `PluginService` bedienen muss) und `EVEY_HOST_SOCK` (der
   Socket, mit dem Sie sich verbinden, um `HostService` aufzurufen). Das
   Beispiel lädt `plugin_api.proto` aus seinem eigenen Verzeichnis, wohin der
   Server die Datei kopiert hat, und setzt die fünf Methoden von
   `PluginService` um. Ändern Sie die Nachricht in `Initialize`:

    ```js title="main.js (excerpt)"
    Initialize(call, callback) {
      hostLog("LOG_LEVEL_INFO", `hello from ${process.env.EVEY_PLUGIN_ID}`);
      callback(null, { success: true });
    },
    ```

    Neuer Code liest den Inhalt eines Ereignisses aus `payload_json` und
    sein Datum aus `occurred_at` und antwortet in einem typisierten Feld
    oder in `result_json`; die `google.protobuf.Struct`-Felder sind
    veraltet, werden aber weiter gefüllt und gelesen. Ein Plugin, das
    eines sendet, erhält das Abzeichen **Veraltete API** auf seiner
    Karte ([Typen und veraltete
    Felder](api-reference.md#types-and-deprecated-fields)).

4. **Packen Sie es als ZIP.** Das Manifest muss auf oberster Ebene des
   Archivs liegen, nicht in einem Unterverzeichnis:

    ```sh
    zip -r ../hello-plugin.zip . -x ".*"
    ```

5. **Installieren Sie es.** Unter **Verwaltung → Plugins** wählen Sie
   **Plugin installieren**, dann das ZIP und **Vorschau & Installieren**: Die
   Vorschau listet `api.library` und das Ergebnis der statischen Analyse.
   Über die API sieht dasselbe Hochladen so aus:

    ```sh
    curl -F "plugin=@hello-plugin.zip" \
         -H "Authorization: Bearer $EVEY_TOKEN" \
         https://evey.test/api/v1/admin/plugins/upload
    ```

6. **Lesen Sie das Protokoll.** Auf der Karte des Plugins zeigt
   **Protokolle** die Zeile, die `Initialize` geschrieben hat.
   `docker compose logs evey` enthält die Serverseite desselben Starts, unter
   der ID des Plugins.

7. **Arbeiten Sie weiter.** Ändern Sie den Code, erhöhen Sie `version`,
   packen Sie neu und nutzen Sie **Aus Quelle aktualisieren …** auf der
   Karte. Ein Hochladen mit derselben oder einer niedrigeren Version wird
   abgelehnt. Eine neue Berechtigung im Manifest löst den
   Zustimmungsschritt aus, den der Administrator bestätigen muss.

Damit kennen Sie die gesamte Backend-Schnittstelle. Davon ausgehend lässt
sich ein Plugin in drei Richtungen erweitern: den Server aufrufen
(`HostService`, Abschnitt 4), eine Oberfläche darstellen (Abschnitt 5) und
externe Dienste erreichen (Abschnitt 6).

## 4. Den Server aus dem Backend aufrufen { #4-call-the-server-from-the-backend }

Jeder Aufruf an `HostService` trägt die Identität des Plugins: Der Server
prüft den Prozess am Socket über seine PID, und ein Interceptor lehnt jeden
Aufruf ab, dessen Berechtigung das Manifest nicht angibt. Drei Gruppen
brauchen gar keine Berechtigung:

- `Log` schreibt ins Protokoll des Plugins, das auf seiner Karte erscheint;
- `GetConfig` liest die Werte, die der Administrator unter **Konfiguration**
  gesetzt hat (angegeben in `config_schema`); mit `SetConfig` legt das Plugin
  dort eigene Schlüssel ab;
- `GetData` / `SetData` / `DeleteData` / `ListDataKeys` ist der private
  Schlüssel-Wert-Speicher des Plugins, der bei der Deinstallation gelöscht
  wird. Er liegt im Klartext: Zugangsdaten gehören in ein als geheim
  markiertes Konfigurationsfeld (`type: password` oder `secret: true`), das
  der Server verschlüsselt speichert.

`GetMediaItem` und `ListMediaItems` brauchen `api.library` oder
`media.read`; `Fetch` braucht `network`, `FetchLan` braucht `network.lan`
und `ImportWatchHistory` braucht `history.import`. Die vollständige Tabelle, mit den
Methoden, die in der Schnittstelle definiert sind, aber noch nicht bedient werden, steht in
der [Plugin-API-Referenz](api-reference.md#hostservice-what-the-plugin-can-call).

## 5. Eine Oberfläche hinzufügen { #5-add-an-interface }

Eine Oberfläche ist ein JavaScript-Modul, das die Seite in einem
isolierten Frame lädt, in einem der Slots, die der Server erlaubt. Geben
Sie an, wo die Dateien liegen und wohin das Modul kommt:

```yaml title="plugin.yaml"
web_root: dist               # das Verzeichnis, das als statische Dateien ausgeliefert wird
frontend:
  - slot: home.section       # siehe die Liste der Slots
    src: dist/index.js       # muss unter web_root liegen
```

Das Modul bekommt eine Brücke `window.evey`: `evey.onInit` übergibt ihm die
Konfiguration des Plugins, die Sprache, das Design und die Oberfläche, in
der es angezeigt wird. `evey.resize`, `evey.toast` und `evey.navigate` wirken
innerhalb fester Grenzen auf die Seite. Und wenn das Manifest `prefs` oder
`public` angibt, erreichen `evey.prefs.*` und `evey.media.*` den Server über
einen kurzlebigen Token, den der Host für den Frame verwaltet.
[evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) ist ein vollständiges Widget mit Build-Schritt;
`examples/plugins/data-demo` zeigt `prefs`, `public` und den Slot
`admin.nav`. Die Brücke und die Slots sind in der
[Plugin-API-Referenz](api-reference.md#frontend-api) beschrieben.

Ein Plugin, das nur Informationen und ein paar Schaltflächen zeigt, kann ganz
auf das Modul verzichten: Es deklariert den Slot unter `sdui`, beantwortet
eine Anfrage mit einem JSON-Dokument, und jede App zeichnet es mit ihren
eigenen Komponenten, der Fernseher eingeschlossen. Siehe
[Native Oberfläche](native-ui.md).

## 6. Externe Dienste erreichen { #6-reach-the-outside-world }

Ein Plugin-Prozess kann keinen Socket ins Internet öffnen, in allen
Modi, in denen der Launcher läuft (`basic` ohne den Launcher verbietet nur `execve`). Die einzige Verbindung nach außen ist der Aufruf `Fetch` von
`HostService`: Der Server prüft das Ziel gegen das Manifest und führt die
Anfrage dann selbst aus.

```yaml title="plugin.yaml"
permissions:
  - network
external_fetch:
  - api.open-meteo.com       # reine Hostnamen: kein Schema, kein Platzhalter, keine IP
```

`network` ohne `external_fetch` wird bei der Installation abgelehnt. Zur
Laufzeit nimmt der Vermittler `http` und `https`, `GET` und `HEAD` an,
liefert Antworten bis 8 MiB innerhalb von 20 Sekunden und lehnt private oder
reservierte Adressen ab, auch über eine Weiterleitung. Der Frame der
Oberfläche bekommt dieselbe Hostliste als `connect-src`. Ein Widget darf
diese Hosts also direkt über `https` aufrufen. Die Regeln stehen in
[Berechtigungen und Slots](security-model.md#external-fetch-rules).

!!! note "Die Hostliste ist eine verbindliche Zusage an den Administrator"
    Der Administrator sieht die Hostliste beim Update und im Sicherheits-Dashboard und muss
    jede Ergänzung beim Update bestätigen. Beschränken Sie sie auf das, was
    das Plugin braucht, und schreiben Sie in Ihre README, was jeder Host
    bekommt.

### Server aus dem Netzwerk des Administrators { #servers-of-the-administrators-network }

`Fetch` lehnt private Adressen ab, also gibt ein Plugin, das mit Servern
aus dem eigenen Netzwerk des Administrators spricht (einem Jellyfin, einem
Plex, einem NAS), stattdessen `network.lan` an. Das Manifest nennt keinen
Host: Welche Server es sind, entscheidet der Administrator nach der
Installation auf der Karte des Plugins. Jeder Server ist eine *Quelle*: ein
Label, eine Adresse, ein API-Schlüssel samt Art, wie er gesendet wird, und
optional die Art des Servers (`jellyfin`, `plex`, oder leer, wenn das Plugin
sie selbst herausfindet). Der Administrator kann mehrere freigeben.

```yaml title="plugin.yaml"
permissions:
  - network.lan
```

Das Plugin ruft dann `FetchLan` mit einem Pfad auf, nie mit einer URL, und
mit der `source_id` der Quelle, die gelesen werden soll; der Server ergänzt
Schema, Host, Port und Schlüssel. Die Ereignisse `history.users` und
`history.export` liefern die `source_id` (und den `server_kind`) in ihrer
Payload. Eine leere `source_id` funktioniert nur, wenn das Plugin genau eine
Quelle hat; bei mehreren antwortet der Aufruf mit `FAILED_PRECONDITION`
("several sources: say which one"):

```js title="main.js (Auszug)"
host.FetchLan({ source_id: payload.source_id, path: "/System/Info", method: "GET", headers: { Accept: "application/json" } }, (err, res) => {
  if (err && err.code === grpc.status.FAILED_PRECONDITION) {
    // noch kein Server freigegeben, oder seine Adresse hat sich geändert: dem Administrator mitteilen
  }
});
```

Das Plugin erfährt nie, wo ein Server steht oder wie sein Schlüssel lautet,
und kann beides also nicht anderswohin senden. Schreiben Sie in Ihre README,
welchen Server das Plugin erwartet, welchen Schlüssel es braucht (einen
API-Schlüssel, ein Token) und ob er in einem Header oder einem URL-Parameter
mitgeht, damit der Administrator das Formular richtig ausfüllt. Solange kein
Server freigegeben ist, antwortet jeder Aufruf mit `FAILED_PRECONDITION`:
Zeigen Sie diesen Zustand an, statt es in einer Schleife erneut zu versuchen.
Wird eine Quelle widerrufen, vergisst der Host ihre Import-Zuordnung und ihren
letzten Bericht. Die Regeln, die Grenzen und die Fehlercodes stehen in
[Berechtigungen und Slots](security-model.md#lan-destination-rules).

## 7. Ihr Plugin signieren { #7-sign-your-plugin }

!!! info "Was eine Signatur beweist"
    Eine Signatur belegt, dass das ZIP, das der Administrator installiert,
    Byte für Byte das ist, das **Sie** veröffentlicht haben. Ihr öffentlicher
    Schlüssel reist im Paket (`cosign.pub` im Wurzelverzeichnis des ZIP), und
    Evey hält seinen Fingerabdruck bei der Installation am Plugin fest: Ein
    Update, das mit einem anderen Schlüssel signiert oder nicht mehr signiert
    ist, wird abgelehnt, bis der Administrator die Änderung akzeptiert. Sie
    sagt nichts darüber aus, was das Plugin tut:
    Berechtigungen, Hosts und die Analyse in der Vorschau gelten weiter.
    Evey prüft sie offline und im eigenen Prozess (ECDSA P-256 über den
    SHA-256 des ZIP, das Format, das `cosign sign-blob --key` erzeugt): kein
    `cosign`-Programm auf dem Server, kein Netz, kein Transparenzprotokoll.

Sie brauchen [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) nur
auf Ihrem eigenen Rechner.

Verwenden Sie cosign 2: cosign 3 lehnt `--tlog-upload=false` ohne
Signaturkonfiguration ab, und gegen die folgenden Befehle wird das Format von
Evey geprüft.

1. **Einmalig: ein Schlüsselpaar erzeugen.**

    ```sh
    # eine echte Passphrase wählen; cosign.key bleibt privat, nie committen
    COSIGN_PASSWORD="your-passphrase" cosign generate-key-pair
    # -> cosign.key (privat) und cosign.pub (die Datei, die Sie weitergeben)
    ```

2. **Bei jeder Veröffentlichung: Ihren öffentlichen Schlüssel ins
   Wurzelverzeichnis des Plugins legen, packen, dann signieren**, und zwar
   genau die Datei, die Sie verteilen.

    ```sh
    cp cosign.pub hello-plugin/cosign.pub
    cd hello-plugin && zip -r ../hello-plugin.zip . && cd ..

    COSIGN_PASSWORD="your-passphrase" cosign sign-blob \
      --key cosign.key --tlog-upload=false --yes \
      --output-signature hello-plugin.zip.sig \
      hello-plugin.zip
    ```

3. **Vor der Auslieferung prüfen**, mit derselben Prüfung, die der Server
   macht:

    ```sh
    cosign verify-blob --key cosign.pub --signature hello-plugin.zip.sig \
      --insecure-ignore-tlog hello-plugin.zip      # -> Verified OK
    ```

4. **Die beiden Dateien zusammen veröffentlichen**: `hello-plugin.zip` (Ihr
   öffentlicher Schlüssel steckt darin) und `hello-plugin.zip.sig`, nebeneinander,
   damit eine Installation per URL die Signatur unter `<url>.sig` findet.
   Schreiben Sie den Fingerabdruck des Schlüssels (`sha256:...`, von Evey auf
   der Karte des Plugins angezeigt) in Ihre README und Versionshinweise, damit
   Administratoren ihn vergleichen können, bevor sie dem Schlüssel vertrauen.

Auf der Instanz, die das Plugin installiert, wählt der Administrator das ZIP
unter **Verwaltung → Plugins** und unter **Signaturdatei (.zip.sig,
optional)** dessen `.zip.sig`. Über die API ist die Signatur das Feld `sig`
beim Hochladen. Evey prüft das Paket gegen den Schlüssel, den es mitbringt,
und zeigt eines von:

- **Signiert von <Herausgeber>**: Der Schlüssel steht in der Liste der
  **Vertrauenswürdigen Herausgeber** der Instanz.
- **Signiert - unbekannter Schlüssel sha256:...**: Die Signatur ist gut, dem
  Schlüssel wird noch nicht vertraut. Ein Klick, **Diesem Schlüssel
  vertrauen**, nimmt ihn unter einem Namen in die Liste auf.
- **Nicht signiert** oder **Ungültige Signatur**.

Die Regel entscheidet, was geschieht: `EVEY_PLUGINS_COSIGN_POLICY=enforce`
(Standard) lässt nur vertraute Schlüssel zu, ein unsigniertes Paket wird also
nicht installiert; `warn` hält das Urteil fest und lässt jede Installation
durch. Der Administrator, der Ihr Plugin installiert, sieht Ihren Schlüssel in
der Installationsvorschau, vertraut ihm dort mit einem Klick und installiert
dann. Unabhängig von der Regel wird ein Update,
dessen Schlüssel von der installierten Version abweicht oder das die
Signatur weglässt, abgelehnt, bis der Administrator im Update-Dialog **Der
Herausgeber hat gewechselt, ich akzeptiere den neuen Schlüssel** ankreuzt.
`EVEY_PLUGINS_COSIGN_PUBLIC_KEY` ist optional: Sie nimmt beim Start einen
Schlüssel in die Vertrauensliste auf (als der des Serverbetreibers
gekennzeichnet).

Typische Fehlerquellen:

- **Jede Änderung am ZIP macht die Signatur ungültig**, sogar dieselben
  Dateien neu zu packen. Signieren Sie die Datei, die Sie verteilen, und
  signieren Sie jede Version neu.
- **Behalten Sie denselben Schlüssel** von einer Version zur nächsten. Ein
  neuer Schlüssel ist für jeden Administrator, der Sie installiert hat, ein
  neuer Herausgeber: Er wird gebeten, ihn zu akzeptieren. Wechseln Sie mit
  Absicht und sagen Sie es in Ihren Versionshinweisen.
- **Nur ECDSA-P-256-Schlüssel werden angenommen**, und genau die erzeugt
  `cosign generate-key-pair`. Schlüsselloses Signieren und Verweise auf ein
  KMS werden nicht geprüft.
- Eine `.sig` ohne `cosign.pub` im ZIP, oder umgekehrt, gilt als **Nicht
  signiert**.
- Ein falscher Schlüssel, ein manipuliertes ZIP und eine fehlende `.sig`
  gelten alle als fehlgeschlagene Signatur: Unter `enforce` wird die
  Installation oder das Update abgelehnt.

## 8. Was der Installer prüft, der Reihe nach { #8-what-the-installer-checks-in-order }

Jeder Schritt kann das Paket ablehnen. Der Administrator sieht den Grund,
das Serverprotokoll enthält die Einzelheiten.

1. **Manifest.** `plugin.yaml` wird direkt aus dem ZIP gelesen:
   Pflichtfelder, semver, bekannte Berechtigungen und Capabilities, Slots aus
   der erlaubten Liste, Einträge in `external_fetch`, die reine Hostnamen
   sind, `web_root` vorhanden, wenn `frontend` angegeben ist. Der
   Einstiegspunkt muss starten können: sein erstes Wort ist eine Datei des
   Pakets oder ein Befehl des Images, und ein Skript, das über seinen Shebang
   gestartet wird (`entrypoint: main.py`), braucht den Interpreter seiner
   `language` im Image.
2. **Version und Ausweitung.** Bei einem schon installierten Plugin muss die
   neue Version höher sein, und jede neue Berechtigung, Capability, jeder
   neue Slot oder Host hält die Installation hier an, bis der Administrator
   den Unterschied bestätigt (`accept_permission_changes=true` auf der
   Upload-Route).
3. **Signatur und Hash.** Die Signatur wird gegen den `cosign.pub` geprüft,
   den das Paket mitbringt, außer die Richtlinie ist `off`; ein Fehler
   blockiert nur unter `enforce`. Der Hash des ZIP wird festgehalten und erneut geprüft, wenn ein zuvor in der
   Vorschau gezeigtes Update angewendet wird.
4. **Entpacken** in ein Zwischenverzeichnis: höchstens 5.000 Einträge,
   100 MB pro Datei, 500 MB insgesamt, ein Kompressionsverhältnis von 100:1,
   kein symbolischer Link, kein Pfad, der das Archiv verlässt. Ein Update
   ändert die laufende Version erst, wenn alle folgenden Schritte
   bestanden sind.
5. **Nur Themes:** Das Stylesheet wird bereinigt und zurückgeschrieben, und
   eine `theme.js`, die ein verbotenes Muster enthält, führt zur
   Ablehnung des Pakets.
6. **Statische Analyse** jeder Textdatei: Ein kritischer Fund lehnt das
   Paket ab. Die Warnungen `deserialization` und `obfuscation` lehnen es
   ebenfalls ab, und `native_code`, kompilierte Binärdateien und eingebettete
   Archive lehnen es ab, außer das Manifest gibt `native-binary` an.
7. **Speichern und starten.** Das Zwischenverzeichnis ersetzt das bisherige
   Verzeichnis, der Datensatz wird geschrieben und der Prozess gestartet.

Wonach die Analyse sucht, steht in
[Plugin-Sandbox und Bedrohungsmodell](../SECURITY.md#static-analysis). Kommentare
werden vor der Analyse entfernt, eine auskommentierte Zeile wird also nicht gemeldet.

## 9. Unter welchen Bedingungen Ihr Prozess läuft { #9-what-your-process-runs-under }

Der Server startet den Prozess mit niedrigerer CPU-Priorität, einer
Obergrenze für den Arbeitsspeicher, einem Limit für Prozesse und Threads und
einer Größengrenze für sein Verzeichnis. Ein Wächter hält ein Plugin an, das
sie überschreitet. Die Standardwerte sind 256 MiB, 64 Prozesse und 100 MiB.
Der Administrator kann sie unter **Verwaltung → Plugins → Ressourcenlimits**
anpassen. Ohne die Berechtigung `subprocess` kann der Prozess keine
Kindprozesse starten, egal in welcher Sprache; Threads funktionieren.

In allen Modi, in denen der Launcher läuft, beschränkt die Sandbox das Dateisystem auf das Verzeichnis des Plugins und
blockiert jeden Netzwerk-Socket (`basic` ohne den Launcher verbietet nur `execve`). Welcher Modus gilt, hängt vom
Host ab, nicht vom Plugin:
[Plugin-Sandbox und Bedrohungsmodell](../SECURITY.md#sandbox-modes)
beschreibt die Modi, und [Plugin-Sandbox einrichten](sandbox-deployment.md)
sagt einem Administrator, welchen er wählen soll.

## 10. Ein Plugin verteilen { #10-distribute-a-plugin }

Es gibt keinen Katalog. Veröffentlichen Sie das Plugin als Releases seines
eigenen GitHub-Repositorys: Ein Administrator installiert es dann, indem er
den Repository-Link `https://github.com/<owner>/<repo>` einfügt, und das
Plugin folgt dem Repository für seine Updates
([Automatische Updates](../plugins.md#automatic-updates)). Ein ZIP, das von
anderswo hochgeladen oder verlinkt wird, lässt sich ebenfalls installieren,
folgt aber nichts.

- Nennen Sie das Repository `evey-plugin-<name>` oder `evey-theme-<name>`
  für ein Theme: Eine Suche nach diesen Präfixen findet alle Plugins.
- Taggen Sie jedes Release mit `v` + der `version` des Manifests und hängen Sie genau eine `.zip`-Datei, deren `.sig` (Abschnitt 7) und deren `.sha256` (die
  Ausgabe von `sha256sum`) an. Ohne `.sha256` wird der Digest verwendet, den
  GitHub für die Datei veröffentlicht.
- Behalten Sie den `name` des Manifests von Release zu Release bei: Über ihn
  wird ein Update seinem Plugin zugeordnet. `display_name` darf sich frei
  ändern.
- Signieren Sie jedes Release mit demselben Schlüssel. Ein Release
  installiert sich nur dann selbst, wenn es mit dem Schlüssel signiert ist,
  den Evey bei der Installation fest hinterlegt hat, und nichts Neues verlangt;
  ein unsigniertes Plugin wartet immer auf den Administrator.
- Ein Release, das eine neue Berechtigung, Fähigkeit, Anzeigefläche oder
  einen neuen Host verlangt, wartet auf die Freigabe des Administrators:
  Erklären Sie in den Release-Notizen, warum.
  Ebenso wartet ein Release, das den `kind` oder die `language` des Manifests
  ändert, und eine Vorabversion (`1.2.0-beta.1`) installiert sich nie von selbst.
- Das Repository umzubenennen oder zu übertragen ist kein Problem: Evey folgt
  ihm über seine dauerhafte GitHub-ID.
- Nennen Sie die Berechtigungen und die `external_fetch`-Hosts in Ihrer
  README: Der Administrator sieht die Berechtigungen bei der Installation und
  die Hosts beim Update und im Sicherheits-Dashboard und muss sie freigeben;
  eine Überraschung an dieser Stelle ist der häufigste Grund für eine
  abgelehnte Installation.

Die Plugins des Evey-Projekts werden so veröffentlicht, mit einem
Release-Workflow, den Sie kopieren können:
[evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather/blob/main/.github/workflows/release.yml)
baut ein reproduzierbares ZIP, signiert es mit einem Schlüssel aus den
Secrets des Repositorys und veröffentlicht ZIP, `.sig` und `.sha256`, sobald
ein Versions-Tag gepusht wird.

## 11. Fehlerbehebung { #11-troubleshooting }

| Symptom | Ursache | Lösung |
|---|---|---|
| `plugin (language "nodejs", entrypoint "node main.js") cannot run on this image: the entrypoint runs "node", which is neither installed in this image nor shipped by the plugin` | Dem Image fehlt die Laufzeit, die der Einstiegspunkt nennt. | Nutzen Sie das Standard-Image oder `-nodejs`, [fügen Sie die Laufzeit dem Image hinzu](#a-runtime-the-image-does-not-carry) oder schreiben Sie das Plugin in Python. |
| `manifest: external_fetch entry "*.tmdb.org" is a wildcard - use explicit hostnames` | Platzhalter werden bei der Installation abgelehnt, ohne Ausnahme. | Listen Sie jeden Hostnamen auf, den Sie brauchen (`api.tmdb.org`, `image.tmdb.org`). |
| `manifest: frontend slot "admin.section" not allowed` | Der Slot steht nicht in der erlaubten Liste. | Wählen Sie einen Slot aus der [Liste der Slots](api-reference.md#slots); `admin.nav` ist der einzige Slot im Verwaltungsbereich. |
| `manifest: network permission requires non-empty external_fetch` | `network` ohne Hosts angegeben. | Ergänzen Sie die Hosts oder streichen Sie die Berechtigung. |
| `FetchLan` antwortet `FAILED_PRECONDITION` | Dem Plugin ist kein Server freigegeben, die Freigabe wurde widerrufen (ein Update, das die Berechtigungen geändert hat, widerruft sie), oder der Name des Servers wird jetzt zu einer anderen Adresse aufgelöst. | Erteilen Sie auf der Karte des Plugins den Zugriff auf den Server oder bestätigen Sie seine neue Adresse. |
| „Version 1.0.0 ist bereits installiert“ (das Hochladen antwortet mit `409`, Code `plugin_version_installed`, oder `plugin_version_older` bei einem älteren ZIP) | Das ZIP trägt die installierte Version oder eine ältere. | Erhöhen Sie `version` über die installierte hinaus oder deinstallieren Sie zuerst. |
| `signature does not match the package and its signing key` | Die `.sig` wurde mit einem anderen Schlüssel erstellt, oder das ZIP hat sich nach dem Signieren geändert. | Signieren Sie genau dieses ZIP neu mit dem privaten Schlüssel, der zum `cosign.pub` darin passt. |
| `plugin blocked: theme.js contains forbidden pattern` | Der Scanner für Theme-Skripte hat eine verbotene API gefunden. | Ein Theme darf nur `evey.theme.*` aufrufen: siehe [Themes](../themes.md#what-the-scanner-refuses). |
| Das Protokoll endet mit `memory quota exceeded (... MB > ... MB)` | Der Wächter hat das Plugin über seinem Speicherlimit angehalten. | Senken Sie den Speicherverbrauch oder erhöhen Sie **Max. Arbeitsspeicher (MiB)** unter **Ressourcenlimits**. |
| `bwrap: ... permission denied` | Modus `bubblewrap` in Docker, blockiert vom seccomp- oder AppArmor-Profil des Containers. | Behalten Sie den Standardmodus `auto`. Sonst siehe [Plugin-Sandbox einrichten](sandbox-deployment.md). |
| Das Oberflächenmodul erscheint nicht | Das Plugin ist deaktiviert, der Slot falsch geschrieben, oder `src` liegt nicht unter `web_root`. | Prüfen Sie den Zustand der Karte, den Namen des Slots und die Anfragen an `/api/v1/plugins/<id>/assets/...` im Netzwerkbereich des Browsers. |

<!-- sources
runtimes, image variants: internal/adapters/driven/pluginrunner/runtime_availability.go - CheckEntrypoint, shebangInterpreters ; launcher_resolve.go - lookupLauncher, computeRuntimeReadPaths, runtimeRootExposable ; runner_start.go - resolveCommand, buildPluginEnv (JAVA_TOOL_OPTIONS, DOTNET_GCHeapHardLimit) ; runner_landlock.go - safeProcFiles ; internal/app/plugin/install.go - parseAndValidateManifest ; Dockerfile (RUNTIMES lean/nodejs/full) ; added runtimes measured by pluginrunner/runner_runtimes_test.go - TestRuntimeLaunchers (scripts/plugin-runtimes-itest.sh, testdata/runtimes/Dockerfile)
stubs copied at start, NODE_PATH: internal/adapters/driven/filesystem/plugin_fs.go - CopySDKStubs ; internal/adapters/driven/pluginrunner/runner_start.go ; sdk/python/README.md ; examples/plugins/nodejs-example/package.json
dev stack: DEV.md (Quick Start) ; Makefile - setup, dev ; docker-compose.yml (evey-data/plugins:/data/plugins)
example: examples/plugins/nodejs-example/main.js, plugin.yaml
env vars: internal/adapters/driven/pluginrunner/runner_start.go (EVEY_PLUGIN_ID, EVEY_PLUGIN_SOCK, EVEY_HOST_SOCK)
upload route, fields: internal/adapters/driving/http/plugin_asset_handler.go (plugin, sig, accept_permission_changes)
host RPC permissions: internal/adapters/driving/grpcapi/plugin_interceptor.go ; peer auth: internal/adapters/driving/pluginhost/peer_creds.go
host RPCs: internal/adapters/driving/pluginhost/host_server.go - Log, GetConfig, SetConfig, GetData ; fetch.go - Fetch (GET/HEAD, maxFetchBytes, fetchTimeout) ; fetch_lan.go - FetchLan
frame connect-src: frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc ; internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy
bridge: frontend/packages/client/src/plugins/bridgeScript.ts - EveyBridge
cosign: internal/adapters/driven/pluginrunner/cosign.go - NewCosignVerifier, readPackageKey, verifyBlobSignature ; cosign 3 vs --tlog-upload=false: release run of the project's plugin repositories (cosign-installer default) ; internal/config/config.go - CosignPolicy validation
distribution, repository links: internal/app/plugin/install_source.go - resolveInstallSource ; internal/adapters/driven/pluginrelease/github.go - Latest (one .zip, .sha256 or asset digest) ; internal/app/plugin/auto_update.go ;
install order: internal/app/plugin/install.go - installLocalZip, parseAndValidateManifest, resolveExistingPlugin, verifyPluginIntegrity, extractPluginToStaging, validateStagedPlugin, checkEscalatedWarnings, swapAndPersistPlugin ; update.go - ApplyUpdate ; zip limits: docs/SECURITY.md (ZIP extraction)
resource limits: internal/config/config.go - Plugins ; internal/adapters/driven/pluginrunner/runner_resmon.go ; i18n admin.plugins.resourceLimits.*
error texts: internal/adapters/driven/pluginrunner/manifest.go ; internal/domain/plugin/model.go ; internal/app/plugin/install.go ; cosign.go ; runner_resmon.go
-->
