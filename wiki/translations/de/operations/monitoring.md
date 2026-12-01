---
source_sha: d57fbec5deb6a085e883037a1ba2450f54fe55a5608fea644dd0288d682b3c54
reviewed: true
---
# Überwachung und Protokolle { #monitoring-and-logs }

Wo Sie sehen, was der Server tut, für den Administrator, der den Zustand
prüfen will, statt etwas zu reparieren: von dem, was gerade läuft, bis zur
Statistik des Monats, mit den Protokollen dazwischen. Wenn Sie einem
bestimmten Fehler nachgehen, beginnen Sie mit der
[Fehlerbehebung](troubleshooting.md).

## Was gerade läuft { #what-is-playing-now }

**Verwaltung → Aktuelle Wiedergabe** listet jeden laufenden Stream auf: wer,
was, auf welchem Gerät und wie, Spur für Spur (kopiert, transkodiert, und mit
welchem Backend umgewandelt). Ein Administrator kann eine Sitzung mit
**Stoppen** beenden oder dem Zuschauer mit **Nachricht senden** schreiben.

Die Karte **Wer ist online** im Dashboard listet auf, wer gerade verbunden
ist, nach Profil, und wie lange es her ist, dass sich jede App zuletzt
gemeldet hat. Ein Chromecast, dessen Fernseher Eveys Empfänger geladen hält,
bleibt in der Liste, auch wenn seine Wiedergabe beendet ist und aus
**Aktuelle Wiedergabe** verschwunden ist; **Diesen Chromecast stoppen**
schickt ihm einen Stopp-Befehl, den der Fernseher in etwa 30 Sekunden
ausführt.

**Verwaltung → Systemzustand** zeigt Prozessor, Arbeitsspeicher, Bandbreite
und Speicherplatz und wie viel der Kapazität für die Transkodierung belegt
ist. Außerdem listet die Seite die Datenträger der Maschine auf, jeden mit der
mittleren Wartezeit einer Anfrage in der letzten Minute, seiner Auslastung und
seinen Lese- und Schreibraten. Die Wartezeit ist die Zahl, auf die es ankommt:
ein Datenträger kann zu 100 % ausgelastet sein und trotzdem mithalten, während
einer, der jede Anfrage um ein Mehrfaches länger warten lässt als im
Ruhezustand, die Wiedergabe ins Puffern treibt, selbst wenn der Prozessor
untätig wirkt. Ein Datenträger gilt als **Gesättigt**, wenn seine Wartezeit
mindestens 20 ms und mindestens das 2,5-Fache seiner Wartezeit im Ruhezustand
erreicht und entweder der Datenträger ausgelastet ist oder der Prozessor auf
ihn wartet. Die CPU-Karte nennt den Anteil der Prozessorzeit, der mit Warten
auf Datenträger verging.

**Trends** unter den Live-Karten zeichnet die letzten 24 Stunden, 7 Tage oder
30 Tage aus den Proben, die der Server jede Minute speichert: Prozessor und
Datenträger-Wartezeit, Arbeitsspeicher, die Datenträger-Wartezeit mit ihrer
Ruhe- und Sättigungslinie, Auslastung und Durchsatz der Datenträger,
eingehendes und ausgehendes Netzwerk neben dem tatsächlich ausgelieferten
Streaming, Streams und Transkodierungen sowie den Füllstand der
Bibliotheksdatenträger. Prozessor, Datenträger und Netzwerk betreffen die
gesamte Maschine: ein Kopiervorgang oder ein benachbarter Dienst, der dieselben
Datenträger liest, erscheint dort ebenfalls. Das Dashboard trägt eine Kachel
**Datenträger** mit dem Datenträger, der am längsten wartet.

<figure class="evey-shot" markdown="span">
  ![Verwaltung → Systemzustand auf dem Demo-Server](../images/admin-system-health.webp){ loading=lazy }
  <figcaption><strong>Verwaltung → Systemzustand</strong>, mit den Hintergrundarbeiten darunter (Oberfläche auf Englisch).</figcaption>
</figure>

## Protokolle { #logs }

**Verwaltung → Protokolle & Debug** durchsucht das Protokoll des Servers und
folgt ihm live (**Live**), mit **Bereich** eingegrenzt auf einen Teil (Player
und Transkodierung, Seek-Index, Untertitel, Intro-Erkennung,
Chromecast, Anmeldung, Infrastruktur...). Hier sehen Sie zuerst nach, wenn
ein Benutzer ein Problem meldet.

Dasselbe Protokoll liegt auf der Festplatte, eine JSON-Datei pro Tag in
`./evey-data/logs/` (`/data/logs/evey-YYYY-MM-DD.log` im Container),
dazu eine Datei mit Stundensuffix (`evey-YYYY-MM-DD-HH.log`), sobald eine Datei
50 MB überschreitet (`EVEY_LOG_MAX_SIZE_MB`), standardmäßig 90 Tage aufbewahrt. `docker compose logs evey` zeigt nur, was
der Container beim Start ausgibt. Das lesen Sie, wenn der Server nicht
startet. Siehe [Fehlerbehebung](troubleshooting.md#the-logs).

## Wie die Wiedergabe wirklich lief { #how-playback-actually-went }

**Verwaltung → Streaming-Qualität** beruht auf dem, was die Player während der
Wiedergabe melden (Pufferstand, erneutes Puffern, Durchsatz, im Format CMCD):
wie oft Zuschauer gewartet haben, welche Titel am häufigsten hängen und bei welchen
Gerätearten Probleme auftreten, über den letzten Tag oder die letzte Woche.

Der Server reagiert auch darauf. Lässt eine bestimmte Art von Quelle die
Zuschauer immer wieder warten, senkt er für eine Weile die höchste Qualität
für diese Art von Quelle, zusätzlich zur kalibrierten Obergrenze, und hebt die
Grenze danach von selbst wieder auf. Die aktiven Grenzen stehen unter
**Automatische Qualitätsgrenzen**, mit Grund und Ablaufzeit; **Zurücksetzen**
hebt eine sofort auf.

### Eine Wiedergabe nach der anderen, aus einem anderen Werkzeug { #one-playback-at-a-time-from-another-tool }

Um aus Ihrem eigenen Dashboard heraus zu beantworten, warum eine Wiedergabe
gepuffert hat, listet der Server seine letzten Wiedergabesitzungen mit ihrer
Qualität auf und liefert jede einzelne im Detail, an einen Administrator oder
an einen API-Schlüssel mit dem Bereich `qoe:read`:

```bash
curl -H "Authorization: Bearer evey_..." \
  "https://media.example.com/api/v1/admin/qoe/sessions?limit=20"
curl -H "Authorization: Bearer evey_..." \
  "https://media.example.com/api/v1/admin/qoe/sessions/<session id>"
```

Jede Sitzung sagt, wer abgespielt hat (Konto und Profil), auf welchem Gerät,
welchen Titel, was der Server entschieden (Kopie oder Transkodierung für jede
Spur, mit den Begründungscodes) und ausgeliefert hat, die vorübergehende
Qualitätsgrenze, falls er eine angewendet hat, und wie es lief: die Zeit bis
zum ersten Bild, Anzahl und Dauer der Hänger, den vom Player gemeldeten
Puffer, die Qualitätsstufen, zwischen denen er gewechselt hat, die Bitrate
dessen, was er geladen hat, und ob der Player aufgegeben hat. Das Detail fügt
den zeitlichen Ablauf hinzu: jeden Hänger mit seiner Position, den Abbruch mit
Position und Fehlercode, jeden Stufenwechsel und die Meldungen des Players
Anfrage für Anfrage.

Woher die Zahlen kommen:

| Zahl | Quelle |
| --- | --- |
| Puffer, Bitrate, Durchsatz, Stufenwechsel | Die CMCD-Schlüssel, die jeder Web-Player und jede native App an ihre Anfragen hängt (`bl`, `br`, `mtp`, `tb`, `bs`), abgelegt unter der Wiedergabesitzung (`sid`). |
| Hinweis zum Puffer | Ein Player meldet `bl`, wenn er das nächste Segment anfordert, direkt nachdem er das vorherige angehängt hat: Das Minimum ist nie ein leerer Puffer. Wann er leergelaufen ist, zeigen die Hänger. |
| Zeit bis zum ersten Bild, Hänger | Die eigene Meldung des Players, gleich im Web, auf dem Telefon und in den Fernseh-Apps: vom Beginn des Ladens des Streams bis zum ersten Bild, und jedes Warten auf Daten nach dem Start der Wiedergabe, außerhalb von Sprüngen und Pausen, ab 100 ms. Der Player der Apps kennt kein Sprung-Ereignis: Ein Warten, bei dem die Wiedergabeposition gesprungen ist, gilt als Sprung. |
| Abbruch | Die eigene Meldung des Players, wenn er aufgibt (der Fehlerbildschirm): die Position, ein kurzer Fehlercode (`hls:fragLoadError`, `hls:http_404`, `ERROR_CODE_...`, nie eine Meldung im Klartext) und wie lange er schon auf Daten gewartet hat. Ein in diesem Moment offener Hänger wird damit abgeschlossen. Die Liste zählt sie pro Sitzung (`fatals`, mit dem letzten `fatalCode`): Ein Wert über null ist eine gescheiterte Wiedergabe. |
| Entscheidung, Gründe, Qualitätsgrenze | Vom Server festgehalten, wenn er die Master-Playlist ausliefert. Eine Direktwiedergabe hat keine (keine Master-Playlist). |

Die Route liefert den Kontonamen und den Gerätenamen, den der Player gewählt
hat, nie eine IP-Adresse oder einen User-Agent. Ein Schlüssel mit `qoe:read`
gibt also den Wiedergabeverlauf mit Namen heraus: wer was wann auf welchem
Gerät angesehen hat, so lange, wie Wiedergabesitzungen aufbewahrt werden;
geben Sie ihn nur einem Werkzeug, dem Sie vertrauen. Nichts wird irgendwohin
gesendet: Ein Werkzeug muss den Server fragen. Die CMCD-Daten werden so lange
aufbewahrt wie die QoE-Daten (`EVEY_QOE_RETENTION_DAYS`, standardmäßig 30
Tage), die Marken für Start, Hänger und Abbruch so lange wie ihre
Wiedergabesitzung (höchstens 500 Marken pro Sitzung).

## Verlauf und Statistik { #history-and-statistics }

- **Verwaltung → Analysen**: Wiedergaben heute und in dieser Woche, aktive
  Benutzer, die meistgesehenen Titel der letzten 30 Tage.
- **Verwaltung → Aktivität**: der Verlauf der Wiedergaben und der
  Verwaltungsaktionen sowie die laufenden Hintergrundarbeiten.

Wie lange jede Art von Verlauf aufbewahrt wird, legen Sie unter **Verwaltung
→ Serverkonfiguration → Daten & Aufbewahrung** fest (Wiedergabesitzungen,
Audit-Protokoll, Servermesswerte, Streaming-Qualität). Eine Änderung gilt ab
der nächsten täglichen Bereinigung.

## Prometheus-Metriken { #prometheus-metrics }

`GET /metrics` liefert die Zähler des Servers im Textformat von Prometheus,
alle mit Namen `evey_...`. Es antwortet einem festen Token, das in
`EVEY_METRICS_SCRAPE_TOKEN` gesetzt und als `Authorization: Bearer <token>`
gesendet wird, damit Prometheus oder Grafana die Werte von überall abrufen
können, ohne sich anzumelden; eine Administratorsitzung wird nur vom eigenen
Loopback des Containers akzeptiert
([Sicherungen, Protokolle und Überwachung](../environment/logs-monitoring.md)).
Die Gruppen, die sich für ein erstes Diagramm lohnen:

| Metrik | Was sie zeigt |
| --- | --- |
| `evey_transcodes_active`, `evey_transcode_queue_depth` | Transkodierungsaufträge im Hintergrund (außerhalb der laufenden Wiedergabe), die laufen und die auf einen freien Platz warten. |
| `evey_hlsvod_sessions_active`, `evey_hlsvod_sessions_rejected_total` | FFmpeg-Prozesse, die Segmente für die Wiedergabe erzeugen, und Starts, die abgelehnt wurden, weil der Server an seiner Grenze war. |
| `evey_hlsvod_cache_size_bytes`, `evey_hlsvod_cache_evicted_bytes_total` | Größe des Segment-Caches auf der Festplatte und was die Bereinigung freigegeben hat. |
| `evey_hls_first_segment_seconds` | Wie lange eine Wiedergabe von ihrer Playlist bis zu ihrem ersten Segment gewartet hat, nach Auslieferungsweg (`transcode`, `ffmpeg-copy`). Die Wartezeit, die Zuschauer beim Start spüren. |
| `evey_mkvgo_walks_in_flight`, `evey_mkvgo_plan_stats` | Der eingebaute Packager: Abschnitte, die gerade gelesen werden, Lesevorgänge in der Warteschlange (`stat="slot_waits"`), siehe [MKVGo in Evey](../playback/mkvgo.md#load-replaced-files-and-updates). |
| `evey_http_requests_total`, `evey_http_request_duration_seconds` | Anfragen und Antwortzeit nach Methode und Pfad. |
| `evey_watcher_alive`, `evey_scan_queue_depth` | Ob die Ordnerüberwachung jeder Bibliothek auf ihre letzte Prüfung geantwortet hat (1 oder 0), und Dateien, die auf den Scan warten. |

[`alerts.example.yml`](https://github.com/eveyproject/evey/blob/master/docs/operations/alerts.example.yml) enthält Beispiel-Alarmregeln auf Basis dieser Metriken, zum Kopieren in Ihre eigenen Prometheus-Regeldateien.

## Kommandozeile { #command-line }

`evey admin doctor` prüft den ganzen Server in einem Bericht; die anderen
Befehle zur Diagnose stehen unter [Kommandozeile](../runbooks/cli.md).

<!-- sources
who's online: frontend/apps/web/src/features/admin/DashboardOnline.tsx (presence heartbeat, profile names, idle, SendCastReceiverCommand) ; i18n admin.online.*
logs: internal/pkg/logger/logger.go - New (file only outside DevMode), rotatingWriter ; config EVEY_LOG_RETENTION_DAYS ; docker-compose.yml ./evey-data:/data
labels: i18n admin.sessions.*, admin.systemHealth.*, admin.logs.where.*, admin.logs.live, admin.qoe.*, admin.analytics.*, admin.activity.*, admin.serverSettings.*RetentionDays, retentionSweepHint
automatic limits: i18n admin.qoe.overrides.*
per-session quality: proto/evey/v1/qoe_session.proto ; internal/adapters/driven/postgres/play_session_qoe_repo.go ; internal/adapters/driving/http/transcode_vod_qoe_decision.go ; frontend/packages/client/src/lib/qoeMarks.ts (MIN_STALL_MS, shared tracker) ; frontend/packages/client/src/native/useQoEMarks.ts (apps) ; scope internal/pkg/auth/rbac.go ScopeQoERead
metrics: internal/pkg/metrics/metrics.go (names), HLSFirstSegmentSeconds fed by internal/adapters/driving/http/transcode_first_segment.go ; internal/adapters/driving/http/auth_middleware.go - httpScrapeOrAdminMiddleware (Bearer scrape token or admin JWT) ; docs/adr/0018-cmcd-qoe-pipeline.md
-->
