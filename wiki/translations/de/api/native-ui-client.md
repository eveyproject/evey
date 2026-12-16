---
source_sha: be54388cf2e9c3521e5121bb0517534de8fd019074cb36d6fc5217798f3c25f3
reviewed: true
---
# Plugin-Oberflächen in einem Client darstellen { #rendering-plugin-interfaces-in-a-client }

Diese Seite richtet sich an alle, die einen Client für einen Evey-Server
schreiben (eine Handy- oder TV-App in einem anderen Toolkit, einen
Desktop-Client) und möchten, dass Plugins darin erscheinen. Ein Plugin kann
seine Oberfläche als Daten beschreiben, als **Dokument** aus Knoten, statt
eine Webseite mitzuliefern. Ein Client holt das Dokument über HTTP und
zeichnet es mit seinen eigenen Widgets: kein eingebetteter Browser, kein
JavaScript, das ausgeführt werden muss.

Die offiziellen Apps tun genau das, was diese Seite beschreibt. Was ein
Plugin-Autor von demselben Vertrag sieht, steht in
[Native Oberfläche](../plugins/native-ui.md); dort steht auch die Referenz
jedes Knotens.

## Die Aufrufe { #the-calls }

Alle Aufrufe nehmen das Sitzungstoken eines angemeldeten Benutzers,
`Authorization: Bearer <accessToken>`, bezogen wie in
[Einen Wiedergabe-Client schreiben](playback-client.md#1-sign-in). Ein
API-Schlüssel wird auf diesen Routen nicht akzeptiert.

### 1. Die Flächen finden { #1-find-the-surfaces }

```http
GET /api/v1/plugins
```

```json
{
  "plugins": [
    {
      "id": "0196f1d3-8a44-7f0e-b6a1-3c5d7e9f1b20",
      "name": "sdui-library-stats",
      "version": "1.0.0",
      "kind": "plugin",
      "webRoot": "",
      "frontend": [],
      "externalFetch": [],
      "hostPermissions": [],
      "sdui": [ { "slot": "home.section" }, { "slot": "library.sidebar" } ],
      "held": { "frontend": [], "sdui": [] }
    }
  ]
}
```

Die Liste enthält die aktivierten Plugins. `sdui` nennt die Slots, die ein
Plugin mit einer nativen Fläche füllt; es ist immer ein Array. `frontend`
führt Web-Module für einen isolierten Frame auf: Ein Client ohne
eingebetteten Browser ignoriert es.

Ein Plugin kann denselben Slot sowohl als Web-Modul als auch als native
Fläche anbieten. Die Liste nennt diesen Slot dann nur einmal, unter der Art,
die gezeichnet werden soll: in `sdui`, wenn die native Fläche gewählt ist
(vom Autor des Plugins oder vom Administrator), in `frontend`, wenn es das
Web-Modul ist. Die ausgelassene Hälfte steht unter `held`, mit denselben zwei
Arrays. Ein Client, der nur native Flächen zeichnet, liest `sdui` und
`held.sdui`: Er zeigt dann die Fläche des Plugins auch dort, wo das Web-Modul
gewählt wurde. Ein Client, der beide Arten zeichnet, liest `sdui` und
`frontend` und ignoriert `held`.

Ein Slot ist ein Ort in der App:

| Slot | Wo er gezeichnet wird | Mitzusendender Kontext |
|---|---|---|
| `home.section` | Ein Abschnitt des Startbildschirms | keiner |
| `home.hero` | Der obere Bereich des Startbildschirms | keiner |
| `library.sidebar` | Neben oder unter dem Inhalt einer Bibliothek | `libraryId` |
| `media.detail.sidebar` | Auf der Seite eines Films, einer Serie oder einer Folge | `mediaId` |
| `sidebar.bottom` | Der Fuß der Hauptnavigation | keiner |
| `settings.user.appearance` | Die eigene Seite des Plugins in den Einstellungen des angemeldeten Profils | keiner |
| `admin.plugin.config` | Das eigene Panel des Plugins in der Administration, anstelle des generierten Einstellungsformulars. Nur für Administratoren: Jeder andere erhält `404`. | keiner |

Zeichnen Sie die Slots, für die Ihre App einen Platz hat, und überspringen
Sie die anderen. Holen Sie die Liste erneut, wenn die App in den Vordergrund
zurückkehrt: Plugins werden installiert, aktualisiert und deaktiviert,
während sie läuft.

### 2. Das Dokument einer Fläche holen { #2-fetch-a-surfaces-document }

```http
GET /api/v1/plugins/{id}/sdui/{slot}?surface=tv&version=1&mediaId={mediaId}
```

| Query | Wert |
|---|---|
| `surface` | `web`, `mobile`, `tv` oder `other` (der Standard). Wird dem Plugin als Hinweis übergeben. |
| `version` | Die Schemaversion, die der Client zeichnet: `1`. Senden Sie sie mit. |
| `mediaId` | Das Element auf dem Bildschirm, für `media.detail.sidebar`. |
| `libraryId` | Die Bibliothek auf dem Bildschirm, für `library.sidebar`. |

```json
{
  "version": 1,
  "layout": "grid",
  "refresh": 300,
  "nodes": [
    {
      "type": "panel",
      "title": "Library at a glance",
      "subtitle": "All libraries",
      "children": [
        { "type": "kv", "pairs": [ { "k": "Titles in all", "v": "100", "tone": "accent" } ] },
        { "type": "statBar", "items": [ { "label": "Films", "value": 30, "max": 100 } ] },
        { "type": "text", "value": "Counted when this panel was drawn.", "tone": "muted" }
      ]
    },
    {
      "type": "panel",
      "title": "Share of the titles",
      "subtitle": "",
      "children": [
        { "type": "table", "columns": ["Kind", "Titles", "%"], "rows": [ { "cells": ["Films", "30", "30 %"], "tone": "default", "to": "" } ] },
        { "type": "link", "label": "Search the library", "to": "/search", "tone": "accent" }
      ]
    }
  ]
}
```

Der Server hat das Dokument bereits validiert: Jedes Feld jedes Knotens ist
mit seinem Typ vorhanden, die Standardwerte sind eingesetzt. Ein Dokument
ohne Knoten bedeutet, dass das Plugin nichts zu zeigen hat: Geben Sie dem
Slot keinen Platz.

### 3. Eine Aktion senden { #3-send-an-action }

Für eine Schaltfläche, eine Option oder ein Eingabefeld, deren Aktion
`invoke` ist:

```http
POST /api/v1/plugins/{id}/sdui/{slot}/actions?surface=tv&version=1&mediaId={mediaId}
Content-Type: application/json

{ "name": "verdict", "params": { "value": "like" } }
```

Senden Sie `name` und `params` der Aktion des Bedienelements unverändert,
mit derselben Query wie beim Holen. Ein `input` fügt einen Parameter hinzu:
den Text, den der Zuschauer getippt hat, unter dem `name` des Eingabefelds.
Er ersetzt nie einen Parameter, den die Aktion schon trägt, und die
Zuordnung bleibt bei höchstens 16 Einträgen.

```json
{ "name": "search", "params": { "q": "Springfield" } }
```

Die Antwort ist das neue Dokument der Fläche im selben Format: Zeichnen Sie
es anstelle des alten. Der Body ist auf 16 KiB begrenzt.

### 4. Ein Bild holen { #4-fetch-a-picture }

Ein `image` und ein `video` nennen eine Datei des Plugins durch einen Pfad,
`src`:

```http
GET /api/v1/plugins/{id}/assets/{src}?v={rev}
Authorization: Bearer <accessToken>
```

Bilden Sie die Adresse aus der ID des Plugins und dem `src` des Knotens,
jedes Pfadsegment prozentkodiert; fügen Sie `?v={rev}` hinzu, wenn das `rev`
des Knotens nicht leer ist. `src` ist nie eine Adresse: Es gibt nichts
anderes, von dem ein Bild zu holen wäre, und ein Client folgt nie einer
Adresse, die er in einem Dokument findet.

- Die Datei braucht das Sitzungstoken, im Header. Ein Player oder eine
  Bildansicht, die keinen Header senden kann, darf es als `?token=`
  übergeben; ziehen Sie den Header vor, eine Adresse landet in Logs.
- Die Antwort trägt ein `ETag` und unterstützt `Range`. **Behalten Sie, was
  Sie herunterladen**, mit der Adresse als Schlüssel (`rev` inbegriffen):
  Ein Dokument, das dieselbe Datei erneut nennt, bei einem Neuladen oder
  nach einer Aktion, darf sie nicht noch einmal herunterladen. Ein neues
  `rev` ist eine neue Datei.
- Ein Bild ist ein PNG, ein JPEG oder ein WebP von höchstens 2 MiB; ein
  Video ist ein H.264-MP4 von höchstens 3 MiB. Der Server hat beides
  geprüft, bevor er das Dokument ausgeliefert hat.
- `404`: Die Datei ist weg (das Plugin wurde aktualisiert). Zeichnen Sie den
  Knoten leer und holen Sie das Dokument erneut.

### Statuscodes { #statuses }

| Status | Bedeutung | Was zu tun ist |
|---|---|---|
| `200` | Das Dokument. | Zeichnen. |
| `400` | Eine fehlerhafte Anfrage. Mit `{"message": "unsupported schema version", "supported": [1]}`: Der Server spricht die gesendete `version` nicht. | Nicht wiederholen. Nichts zeichnen. |
| `401` | Das Sitzungstoken fehlt oder ist abgelaufen. | Token erneuern, einmal wiederholen. |
| `404` | Keine solche Fläche: Das Plugin ist weg, deaktiviert, gestoppt oder füllt diesen Slot nicht mehr. Dieselbe Antwort kommt, wenn der angemeldete Benutzer die `mediaId` oder die `libraryId` der Anfrage nicht öffnen darf, und wenn ein Benutzer, der kein Administrator ist, einen Slot verlangt, dessen Name mit `admin.` beginnt; diese Fälle lassen sich also nicht unterscheiden. | Die Fläche entfernen; die Plugin-Liste erneut holen. |
| `429` | Zu viele Anfragen. | Vor dem nächsten Holen warten. |
| `502` | Das Plugin hat mit einem Dokument geantwortet, das der Server nicht ausliefern kann. | Eine kurze Zeile „Laden nicht möglich“ zeigen; später wiederholen. |
| `504` | Das Plugin hat nicht innerhalb von fünf Sekunden geantwortet. | Ebenso. |

Antworten sind nie cachebar (`Cache-Control: no-store`): Ein Dokument hängt
vom Zuschauer ab. Legen Sie ein Dokument und jedes Bild, das Sie speichern,
unter dem Konto und dem Profil ab, als die es geholt wurde, und verwerfen
Sie die Antwort auf eine Anfrage, die als ein Zuschauer gesendet wurde, der
inzwischen gegangen ist: Was einem Profil gezeigt wurde, ist nie das, was
das nächste vorfindet.

## Das Dokument { #the-document }

```json
{ "version": 1, "layout": "stack", "refresh": 0, "nodes": [] }
```

| Feld | Wert |
|---|---|
| `version` | `1`. |
| `layout` | `stack` (ein Knoten unter dem anderen) oder `grid` (nebeneinander, wo der Bildschirm breit ist; Stapeln ist immer eine korrekte Darstellung). |
| `refresh` | Sekunden zwischen automatischen Neuladungen, solange die Fläche sichtbar ist, `0` für keine oder `10` bis `3600`. |
| `nodes` | Die zu zeichnenden Knoten, in Reihenfolge. |

Version 1 hat zwölf Knotentypen. Ihre Felder sind in der
[Knotenreferenz](../plugins/native-ui.md#nodes) beschrieben; so, wie sie
ausgeliefert werden, sind es:

| `type` | Felder |
|---|---|
| `panel` | `title`, `subtitle`: Text. `children`: Knoten. |
| `text` | `value`: Text. `tone`. `size`: `sm`, `md`, `lg` oder `xl`. `weight`: `regular` oder `bold`. |
| `kv` | `pairs`: Liste von `{k, v, tone}`. |
| `table` | `columns`: Liste von Texten. `rows`: Liste von `{cells, tone, to}`. |
| `statBar` | `items`: Liste von `{label, value, max}`; Zahlen, `max` mindestens 1. |
| `link` | `label`: Text. `to`: Ziel. `tone`. |
| `button` | `label`: Text. `tone`. `action`: eine Aktion oder `null`. |
| `image` | `src`: der Pfad eines Bildes. `alt`: Text. `fit`: `contain` oder `cover`. `size`: `auto`, `sm`, `md`, `lg` oder `fill`. `rev`. |
| `video` | `src`: der Pfad eines Bildes, ein MP4. `poster`: der Pfad eines Bildes oder leer. `alt`: Text. `rev`. |
| `overlay` | `src`: der Pfad eines Bildes, ein MP4. `blend`: `screen`. `rev`. |
| `layers` | `ratio`: `16:9`, `21:9`, `32:9`, `4:3`, `3:1` oder `1:1`. `layers`: Liste von `{anchor, child}`, `child` ein Knoten. Ebenen mit demselben Anker stehen untereinander, in ihrer Reihenfolge. |
| `input` | `name`, `label`, `placeholder`, `value`, `submit`: Text. `action`: eine `invoke`-Aktion oder `null`. |
| `options` | `label`: Text. `items`: Liste von `{label, detail, selected, action}`. |

- **Text** ist reiner Text von höchstens 500 Zeichen. Interpretieren Sie ihn
  nie als Markup.
- **`tone`** ist `default`, `accent`, `ok`, `warn` oder `muted`. Ordnen Sie
  jedem eine Farbe Ihres Themes zu. Das Schema trägt keine Farbe.
- **Ein Ziel** (`to`) ist entweder leer oder ein Pfad der App: `/home`,
  `/search`, `/settings` und was darunter liegt, `/library/{id}`,
  `/media/{id}`, `/player/{id}`. Ordnen Sie es Ihrem eigenen Bildschirm für
  diese Sache zu. Es ist nie eine URL.
- **Der Pfad eines Bildes** (`src`, `poster`) ist ein relativer Pfad aus
  Namen aus Buchstaben, Ziffern und `. _ -`, der auf `.png`, `.jpg`,
  `.jpeg`, `.webp` oder, bei einem Video, `.mp4` endet. Er ist nie eine URL.
  **`rev`** ist leer oder ein kurzes Token aus denselben Zeichen.
- **Ein Anker** ist `fill`, `top-start`, `top`, `top-end`, `start`,
  `center`, `end`, `bottom-start`, `bottom` oder `bottom-end`.
- **Eine Aktion** ist `{"type": "navigate", "to": "..."}`,
  `{"type": "refresh"}` oder `{"type": "invoke", "name": "...", "params": {...}}`,
  wobei `params` Text auf Text abbildet.

## Darstellungsregeln { #rendering-rules }

1. **Zeichnen Sie die Knoten in Reihenfolge**, mit Ihren eigenen Widgets und
   Ihrem eigenen Theme. Ein Panel ist eine Gruppe mit Titel; ein Eintrag von
   `statBar` ist ein Balken, gefüllt bis `value / max`, begrenzt zwischen
   leer und voll.
2. **Bedienelemente.** Ein `link` mit Ziel, eine Tabellenzeile mit Ziel und
   ein `button` mit Aktion sind Bedienelemente: fokussierbar, ausgelöst durch
   ein Tippen, einen Klick oder OK auf einer Fernbedienung. Ein `link` oder
   eine Zeile mit leerem `to` ist einfacher Text, und ein `button`, dessen
   `action` `null` ist, wird deaktiviert gezeichnet. Machen Sie auf einem
   Fernseher jedes Bedienelement zu einem Fokushalt, in der Reihenfolge des
   Dokuments, und geben Sie einem Dokument ohne Bedienelemente keinen
   Fokushalt. Eine Fernseher-Seite scrollt in der Regel nur zum fokussierten
   Bedienelement: Wenn ein Bedienelement in einem `layers`-Rahmen den Fokus
   erhält, bringen Sie den ganzen Rahmen auf den Bildschirm, sofern er
   hineinpasst.
3. **Navigation.** Öffnen Sie bei einem `link`, einer Zeile oder einer
   `navigate`-Aktion Ihren Bildschirm für das Ziel. Hat Ihre App keinen
   Bildschirm dafür, tun Sie nichts.
4. **Aktion `refresh`.** Holen Sie das Dokument erneut.
5. **Aktion `invoke`.** Senden Sie sie, sperren Sie die Bedienelemente der
   Fläche, bis die Antwort eintrifft, und zeichnen Sie das geantwortete
   Dokument. Ein Druck sendet eine Aktion: Ignorieren Sie einen zweiten
   Druck, bis der erste beantwortet ist. Die Antwort ist das neueste
   Dokument: Ein Neuladen, das bei ihrem Eintreffen noch unterwegs ist, vor
   der Aktion oder während ihres Laufs angefragt, trägt ein älteres;
   verwerfen Sie also dessen Antwort. Geben Sie eine Aktion auf, die nach
   etwa fünfzehn Sekunden nicht beantwortet ist, und geben Sie die
   Bedienelemente wieder frei. Behalten Sie bei einem Fehler das Dokument,
   das auf dem Bildschirm ist, und sagen Sie dem Zuschauer in einer kurzen
   Zeile, dass sie nicht durchgegangen ist.
6. **Automatisches Neuladen.** Solange die Fläche sichtbar ist und `refresh`
   nicht `0` ist, holen Sie alle `refresh` Sekunden erneut. Hören Sie auf,
   wenn sie den Bildschirm verlässt. Lassen Sie das aktuelle Dokument auf dem
   Bildschirm, während das nächste lädt, und lassen Sie den Fokus, wo er ist,
   wenn das Bedienelement, auf dem er sitzt, noch existiert.
7. **Fehlschlag.** Eine Fläche, die nicht lädt, nimmt eine kurze Zeile ein
   oder nichts; sie blockiert nie den Bildschirm, in dem sie sitzt. Wenn
   ein Neuladen fehlschlägt, lassen Sie das letzte Dokument auf dem
   Bildschirm und sagen Sie in einer kurzen Zeile, dass es nicht aktuell
   ist. Fragen Sie nach einem `429`, einem `502`, einem `504` oder einer
   ausgebliebenen Antwort nach 2, 5 und 15 Sekunden erneut, danach nicht
   öfter als alle 30 Sekunden: Ein schlafen gelegtes Plugin wird durch die
   Anfrage geweckt und antwortet ein paar Sekunden später. Zeichnen Sie nach
   einem `400`, einem `403` oder einem `404` nichts, sagen Sie nichts und
   fragen Sie nicht nach einem Timer erneut: Fragen Sie erneut, wenn sich
   die Liste der Flächen ändert oder der Bildschirm wieder geöffnet wird.
8. **Größen von `text`.** `sm`, `md`, `lg`, `xl` sind vier Stufen Ihrer
   eigenen Schriftskala, `md` ist Ihr Fließtext.
9. **`image`.** Zeichnen Sie die Datei für `sm`, `md`, `lg` in einer Größe
   Ihrer Wahl; `fill` nimmt die Breite des Containers; `auto` ist die eigene
   Größe des Bildes innerhalb des Containers. `alt` ist der zugängliche
   Name; ein leeres `alt` ist Dekoration, vor einem Screenreader verborgen.
10. **`layers`.** Ein Rahmen so breit wie die Fläche, im angegebenen
    `ratio`: In einem `grid` nimmt er eine eigene Zeile ein, die Knoten
    davor und danach teilen sich die anderen Zeilen. Zeichnen Sie die Ebenen in Reihenfolge, die erste zuunterst.
    `fill` bedeckt den Rahmen; jeder andere Anker setzt das Kind an diese
    Ecke, diese Kante oder in die Mitte, innerhalb eines Randes Ihrer Wahl,
    wobei `start` und `end` der Leserichtung folgen. Text in einer Ebene
    wird über einem Bild gelesen: Zeichnen Sie ihn hell mit einem Schatten
    oder einer Abdunklung, unabhängig von Ihrem Theme; behalten Sie einen
    Ton bei, den das Dokument verlangt hat. Beschneiden Sie den Inhalt des
    Rahmens auf seine Form.
11. **`video`.** Ein Hintergrund, nie ein Player:
    - spielen Sie es **stumm**, in **Schleife**, **ohne Bedienelemente**
      ab, so skaliert, dass es seinen Kasten bedeckt; es ist kein Fokushalt
      und geht nie in den Vollbild- oder Bild-in-Bild-Modus;
    - ein Dokument enthält höchstens eines. **Laden Sie es nur herunter,
      wenn seine Fläche sichtbar ist** (auf dem Bildschirm, auf dem
      Bildschirm im Vordergrund), und laden Sie nichts herunter, was das
      Dokument nicht nennt: kein Vorausladen der Videos anderer Zustände;
    - **behalten Sie die Datei** (Regel aus
      [dem Holen eines Bildes](#4-fetch-a-picture)): Ein Neuladen, das
      dasselbe Video nennt, muss sie wiederverwenden;
    - zeigen Sie `poster` bis zum ersten Bild, und an der Stelle des Videos,
      wann immer es nicht läuft;
    - stoppen Sie es und **geben Sie seinen Decoder frei**, wenn die Fläche
      den Bildschirm verlässt oder ein anderer Bildschirm in den Vordergrund
      kommt;
    - geben Sie ihn auf einem Gerät mit einem einzigen
      Hardware-Videodecoder (die meisten Fernseher) frei, **bevor** Ihr
      Player einen Film öffnet, und starten Sie kein Hintergrundvideo,
      während einer läuft. Die offizielle Fernseher-App hält jedes
      Hintergrundvideo an, von dem Moment, in dem sich ihr Player-Bildschirm
      öffnet, bis er sich schließt;
    - ein Client, der kein Video abspielt, zeichnet `poster` als Bild oder
      nichts.
    - ein **`overlay`** ist eine zweite Schleife, die mit der Mischung `screen` über die Ebenen davor gezeichnet wird (Schwarz verschwindet, Licht kommt hinzu), auf den Rahmen beschnitten und ohne etwas außerhalb davon zu mischen. Spielen und freigeben wie das `video`, ohne Vorschaubild; außerhalb eines `layers`-Rahmens oder in einem Client, der nicht mischen kann, nichts zeichnen. Ein Dokument enthält höchstens eines.
12. **`input`.** Ein einzeiliges Textfeld mit seinem `label`, seinem
    `placeholder` und seinem anfänglichen `value`, auf 100 Zeichen begrenzt,
    und eine Schaltfläche mit der Beschriftung `submit`, wenn diese nicht
    leer ist. Das Abschicken (die Schaltfläche oder die eigene Taste der
    Tastatur) sendet die `action`, wobei der getippte Text ihren `params`
    unter `name` hinzugefügt wird. Eine `action` von `null` zeichnet das
    Feld deaktiviert. Wenn ein neues Dokument mit einem anderen `value`
    eintrifft, zeigen Sie diesen. Auf einem Fernseher ist das Feld ein
    Fokushalt: OK öffnet die Bildschirmtastatur, und die Schaltfläche zum
    Abschicken ist der nächste Halt.
13. **`options`.** Eine Liste, in der eine Zeile gewählt wird: Zeichnen Sie
    `label` als ihren Titel, jeden Eintrag als Zeile mit seinem `detail`
    darunter oder daneben, und markieren Sie die Einträge, deren `selected`
    wahr ist. Jeder Eintrag mit einer Aktion ist ein Bedienelement (ein
    Fokushalt auf einem Fernseher); ihn zu wählen führt die Aktion aus.
    Machen Sie sie einem Screenreader als Gruppe mit Einfachauswahl
    zugänglich.

## Unbekannte Typen, Felder und Versionen { #unknown-types-fields-and-versions }

Das Schema wächst, ohne einen Client zu brechen, der diesen Regeln folgt.
Sie sind für jeden Client dieselben, und der Server wendet sie ebenfalls an,
sodass ein Client normalerweise nichts erhält, was er nicht kennt. Er muss
sie trotzdem anwenden: Ein Client kann älter sein als der Server, mit dem er
spricht.

| Worauf der Client trifft | Was er tut |
|---|---|
| Ein Feld, das er nicht kennt | Ignoriert es. |
| Ein `tone` oder `layout`, das er nicht kennt | Verwendet `default`, `stack`. |
| Ein `size`, `fit`, `ratio` oder `anchor`, das er nicht kennt | Verwendet den Standard: `md` (Text) oder `auto` (Bild), `contain`, `16:9`, `center`. |
| Ein Aktions-`type`, den er nicht kennt | Zeichnet das Bedienelement deaktiviert. |
| Ein Knoten-`type`, den er nicht kennt, mit einem Feld `fallback` | Zeichnet stattdessen den `fallback`-Knoten (der selbst unbekannt sein und einen Fallback tragen kann). |
| Ein Knoten-`type`, den er nicht kennt, ohne `fallback` | Überspringt den Knoten. Seine Nachbarn werden gezeichnet. |
| Ein Dokument, dessen `version` keine ist, die er zeichnet | Zeichnet nichts für diese Fläche. |
| Ein `400`, das die `supported`-Versionen aufführt | Zeichnet nichts für diese Fläche, auf diesem Server. |

Ein Server liefert immer nur die Version aus, die in `version` verlangt
wird. Ein neuerer Server, der mehrere Versionen spricht, antwortet einem
Client, der `version=1` verlangt, weiterhin damit.

Version 1 ist auf diese Weise schon einmal gewachsen: `image`, `video`,
`overlay`,
`layers`, `input`, `options` und die `size` eines Textes kamen nach ihrer
ersten Veröffentlichung hinzu. Ein Client, der für die sieben ersten
Knotentypen geschrieben wurde, zeichnet deren `fallback` oder überspringt
sie und bleibt korrekt.

## Konformitätsvektoren { #conformance-vectors }

[`conformance.json`](https://github.com/eveyproject/evey/blob/master/frontend/packages/client/src/sdui/conformance.json) enthält die
Regeln dieser Seite als Daten: eine Liste von `{name, input, output}`, wobei
`output` genau das ist, was die Validierung von `input` ergeben muss. Der
Server und die offiziellen Apps spielen sie in ihren Tests durch, und das
hält sie in Übereinstimmung.

Ein Client, der Dokumente selbst validiert (empfohlen: Das macht einen
älteren Client gegenüber einem neueren Server sicher), kann dieselbe Datei
durchspielen. Ein Client, der der Validierung des Servers vertraut, kann
jedes `output` als Darstellungs-Fixture verwenden: Zusammen enthalten sie
jeden Knotentyp, jede Aktion und jeden Standardwert.

Drei Referenz-Plugins erzeugen echte Dokumente, gegen die sich entwickeln
lässt, und nutzen zusammen jeden Knotentyp:
[`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md) (nur lesen),
[`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md) (Schaltflächen, ein
Fallback) und
[`sdui-weather`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-weather/README.md) (ein Video
hinter Ebenen, Bilder, ein Textfeld und Optionslisten).

## Ein vollständiges Beispiel { #a-complete-example }

```bash
SERVER=https://evey.example.com
AUTH="Authorization: Bearer $TOKEN"

# Die Flächen des Startbildschirms.
curl -s "$SERVER/api/v1/plugins" -H "$AUTH" \
  | jq -r '.plugins[] | select(any(.sdui[]; .slot == "home.section")) | .id'

# Das Dokument einer Fläche, als Fernseher.
curl -s "$SERVER/api/v1/plugins/$PLUGIN/sdui/home.section?surface=tv&version=1" -H "$AUTH" | jq

# Eine gedrückte Schaltfläche auf der Seite eines Titels.
curl -s -X POST "$SERVER/api/v1/plugins/$PLUGIN/sdui/media.detail.sidebar/actions?surface=tv&version=1&mediaId=$MEDIA" \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"name": "verdict", "params": {"value": "like"}}' | jq

# Was in ein Eingabefeld namens "q" getippt wurde, in den Einstellungen eines Profils.
curl -s -X POST "$SERVER/api/v1/plugins/$PLUGIN/sdui/settings.user.appearance/actions?surface=tv&version=1" \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"name": "search", "params": {"q": "Springfield"}}' | jq

# Das Video, das ein Dokument nennt, auf der Festplatte behalten.
curl -s "$SERVER/api/v1/plugins/$PLUGIN/assets/sky/clear-day.mp4" -H "$AUTH" -o clear-day.mp4
```

<!-- sources
routes, query, statuses: internal/adapters/driving/http/plugin_sdui_handler.go - registerPluginSduiRoutes, pluginSduiRequest, writePluginSdui ; internal/adapters/driving/http/plugin_sdui_handler_test.go
admin slots: internal/domain/plugin/slots.go - IsAdminSlot ; internal/adapters/driving/http/plugin_sdui_handler_test.go - TestPluginSdui_AdminSlot
pictures: internal/adapters/driving/http/plugin_asset_handler.go - handlePluginAsset ; internal/domain/sdui/sdui.go - SafeAsset ; internal/app/plugin/sdui_assets.go ; frontend/packages/client/src/sdui/schema.ts - sduiAssetPath
video on first-party clients: frontend/apps/web/src/features/sdui/sduiAssets.ts ; frontend/apps/tv/src/features/sdui/SduiVideo.tsx ; frontend/apps/mobile/src/features/sdui/SduiVideo.tsx ; frontend/packages/client/src/sdui/videoGate.ts ; frontend/apps/tv/app/(auth)/player/[id].tsx - holdSduiVideos
typed values: frontend/packages/client/src/sdui/useSduiSurface.ts - withTypedValues
plugin list: internal/adapters/driving/http/plugin_public_handler.go - publicPlugin
service: internal/app/plugin/sdui_surface.go - Render, Invoke, ErrSduiNotFound, ErrSduiNoAnswer, ErrSduiBadAnswer
schema and rules: internal/domain/sdui/sdui.go - Sanitize, SupportedVersion ; frontend/packages/client/src/sdui/schema.ts ; frontend/packages/client/src/sdui/conformance.json
first-party client behaviour: frontend/packages/client/src/sdui/useSduiSurface.ts - useSduiSurface, sduiViewer, sduiRetryDelay, SDUI_ERROR_BACKOFF_MS, SDUI_ERROR_RETRY_MS, SDUI_REQUEST_TIMEOUT_MS ; frontend/apps/web/src/features/sdui/sduiAssets.ts - useSduiAsset ; frontend/packages/client/src/native/SduiView.tsx
rate limit: cmd/evey/http.go - pluginSduiRL
-->
