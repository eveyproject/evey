---
source_sha: 4e7639fac4ca74f58b243bc6d7182e1ca72933a3c19d06d250107b8908a91154
reviewed: true
---
# Native Oberfläche (servergesteuerte UI) { #native-interface-server-driven-ui }

Ein Plugin kann eine Oberfläche zeigen, ohne eine Webseite mitzuliefern. Es
deklariert eine *Fläche* in einem Slot, und wenn ein Client diesen Slot
zeichnet, fragt der Server das Plugin nach einem **Dokument**: einem kleinen
Baum aus Knoten (ein Panel, eine Tabelle, eine Schaltfläche...), geschrieben
als JSON. Jeder Client zeichnet das Dokument mit seinen eigenen Komponenten:
die Web-App, das Handy, der Fernseher und Clients von Dritten.

So erreicht eine einzige Antwort jeden Bildschirm:

| | Frame (`frontend`) | Native Fläche (`sdui`) |
|---|---|---|
| Was das Plugin mitliefert | Ein JavaScript-Modul, in einem isolierten Frame geladen | Nichts: Es beantwortet ein Ereignis mit JSON |
| Aussehen | Das des Plugins | Das der App: Theme, Schriften, Fokusring |
| Fernseher | Eine versteckte Seiten-Engine pro Widget, schwer für kleine Boxen | Native Ansichten, mit der Fernbedienung bedient wie der Rest der App |
| Clients von Dritten | Brauchen einen eingebetteten Browser | Zeichnen sie mit ihren eigenen Widgets |
| Freiheit | Alles, was eine Webseite kann | Die Knoten unten, sonst nichts |

Wählen Sie eine native Fläche für Informationen, Bilder und ein paar
Bedienelemente, auch auf dem Fernseher; wählen Sie einen Frame für das, was
die Knoten unten nicht zeichnen können. Ein Plugin kann beides deklarieren,
in verschiedenen Slots oder
[im selben](#both-in-one-slot).

Drei vollständige Plugins liegen im Repository und nutzen zusammen jeden
Knoten des Schemas:

- [`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md): ein Panel nur
  zum Lesen (`panel`, `statBar`, `kv`, `table`, `text`, `link`);
- [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md): ein interaktives
  Panel (`button` und seine drei Aktionen, die Identität des Zuschauers, ein
  Fallback);
- [`sdui-weather`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-weather/README.md): Bilder und
  Eingabe (`layers`, `video`, `overlay`, `image`, `input`, `options`), auf dem
  Startbildschirm, in den Einstellungen jedes Profils und in der
  Administration.

## Eine Fläche deklarieren { #declare-a-surface }

```yaml title="plugin.yaml"
min_evey_version: "0.1.22"   # der erste Server, der `sdui` kennt
permissions:
  - api.user                 # optional: die Anfrage nennt dann den Zuschauer
sdui:
  - slot: home.section
  - slot: media.detail.sidebar
```

- Eine native Fläche braucht ein Backend (`kind: plugin` mit einem
  `entrypoint`): Das Dokument kommt aus dem Prozess des Plugins. Ein Theme
  kann keine deklarieren.
- Die Slots, die eine native Fläche füllen darf, sind `home.section`,
  `home.hero`, `library.sidebar`, `media.detail.sidebar`, `sidebar.bottom`,
  `settings.user.appearance` (die Seite des Plugins in den Einstellungen
  jedes Profils) und `admin.plugin.config` (das eigene Panel des Plugins in
  der Administration,
  [nur für Administratoren gezeichnet](#administration-surfaces)).
- Ein Slot wird unter `sdui` nur einmal aufgeführt. Er darf zusätzlich unter
  `frontend` stehen: siehe [Beides in einem Slot](#both-in-one-slot).
- Kein Build-Schritt und kein `external_fetch` für die Oberfläche. Ein
  `web_root` braucht nur ein Plugin, dessen Dokumente [Bilder](#pictures)
  zeigen: Es ist der Ordner, aus dem sie ausgeliefert werden.

Einer Fläche stimmt der Administrator zu, wie einem Frame: Der
Installationsbildschirm führt sie auf, und eine Fläche, die ein Update
hinzufügt, wartet auf einen Administrator, bevor das Update angewendet wird.

## Beides in einem Slot { #both-in-one-slot }

Ein Plugin kann denselben Slot auf beide Arten füllen: mit einem Web-Modul
unter `frontend` und einer nativen Fläche unter `sdui`. Gezeichnet wird eines
von beiden, nie beide.

```yaml title="plugin.yaml"
min_evey_version: "0.1.24"   # der erste Server, der einen doppelt deklarierten Slot annimmt
web_root: dist
preferred_ui: native         # oder webview, oder auto
frontend:
  - slot: home.section
    src: dist/home.js
sdui:
  - slot: home.section
```

- `preferred_ui` ist die Wahl des Autors für diese Slots: `native` (gilt
  auch, wenn die Angabe fehlt), `webview` oder `auto`. Für einen Slot, der
  nur auf eine Art deklariert ist, ändert es nichts.
- `auto` überlässt die Wahl jedem Gerät. Ein Fernseher zeichnet die native
  Fläche. Sonst wird das Web-Modul dort gezeichnet, wo das Gerät es bewältigt,
  und die native Fläche auf einem Gerät mit wenig Speicher, in einem Browser
  ohne WebGL oder auf einem Gerät, das mit dem Modul nicht mitkam: Der Host
  vergleicht die Bilder, die die Seite des Moduls anfordert, mit denen, die
  sie erhält, solange sie sichtbar ist, und eine Seite, die zehn Sekunden lang
  weniger als die Hälfte dessen erhält, was ihr Bildbudget erlaubt, oder die
  wegen ihrer Rechenzeit eingefroren wird, lässt das Gerät das Plugin nativ
  zeichnen, beim ersten Mal einen Tag lang und zwei Wochen lang, wenn es
  wieder geschieht. Was ein Gerät zeichnet und warum, wird ins Protokoll des
  Plugins geschrieben, wenn es sich ändert. Ein Client, der älter ist als
  `auto`, zeichnet das Web-Modul.
- Der Administrator kann es für jedes Plugin anders festlegen, auf der Karte
  des Plugins in der Verwaltung: Wahl des Autors, nativ, Web-Modul oder
  automatisch. Seine Wahl bleibt erhalten, wenn das Plugin aktualisiert wird.
- Ein Client, der die gewählte Art nicht zeichnen kann, zeichnet die andere.
  Die Web-App für Fernseher-Browser zeigt das Web-Modul auch im nativen
  Modus; ein Drittanbieter-Client ohne eingebetteten Browser zeigt die native
  Fläche auch im Webview-Modus.
- Es sind zwei getrennte Oberflächen desselben Backends. Die Werte eines
  Zuschauers werden geteilt, wenn beide sie in seinen `prefs` speichern: das
  Web-Modul über `evey.prefs`, das Backend über die Berechtigung
  [`viewer`](#answer-the-request) der Anfrage. Was das Backend in seinem
  eigenen Speicher ablegt, gehört ihm allein.
- Ein älterer Server lehnt ein solches Manifest ab: Geben Sie die Version in
  `min_evey_version` an.

## Die Anfrage beantworten { #answer-the-request }

Der Server schickt dem Plugin einen `OnEvent`-Aufruf und wartet auf die
Antwort, wie bei einer Metadaten-Anfrage:

| `event_type` | Wann | Antwort |
|---|---|---|
| `sdui.render` | Ein Client zeichnet den Slot oder lädt ihn neu | Das Dokument |
| `sdui.action` | Der Zuschauer hat eine Schaltfläche gedrückt, eine Option gewählt oder ein Eingabefeld abgeschickt, deren Aktion `invoke` ist | Das neue Dokument, anstelle des alten gezeichnet |

`payload_json` ist die Anfrage:

```json
{
  "slot": "media.detail.sidebar",
  "schema_version": 1,
  "surface": "tv",
  "locale": "fr",
  "context": { "media_id": "0196f0c2-7d3e-7c55-9a41-2f7f6f1f8a10", "library_id": "" },
  "user": { "id": "0196e9aa-10b2-7e0f-8e0b-51c1c1a6f3d2", "profile_id": "0196e9aa-2c44-7b1a-b0d3-9c2f0e1d4a77" },
  "viewer": "q3J0Yk1uV2s4dE5aR2hMc1pvQ2VjVzNyX2x0bUNkR0E",
  "action": { "name": "verdict", "params": { "value": "like" } }
}
```

| Feld | Bedeutung |
|---|---|
| `slot` | Der Slot, der gezeichnet wird. Ein Plugin kann mehrere füllen. |
| `schema_version` | Die Schemaversion, die der Server zurückerwartet: `1`. |
| `surface` | Wer zeichnet: `web`, `mobile`, `tv` oder `other` (ein Client von Dritten, der es nicht gesagt hat). Ein Hinweis darauf, wie viel zu zeigen ist, nie ein Grund, das Format zu ändern. |
| `locale` | Die Sprache des Zuschauers. |
| `context.media_id` | Der Titel auf dem Bildschirm, in `media.detail.sidebar`; sonst leer. |
| `context.library_id` | Die Bibliothek auf dem Bildschirm, in `library.sidebar`; sonst leer. |
| `user` | Die Benutzer- und Profil-ID des Zuschauers. Nur vorhanden, wenn das Plugin die Berechtigung `api.user` hält. |
| `viewer` | Eine Berechtigung auf die `prefs` des Zuschauers, nur vorhanden, wenn das Plugin die Berechtigung `prefs` hat. Als `viewer` an `GetData`, `SetData`, `DeleteData` oder `ListDataKeys` übergeben, erreicht sie die Werte, die das Web-Modul des Plugins für diesen Zuschauer speichert. Sie nennt niemanden und verfällt, sobald das Plugin geantwortet hat. |
| `action` | Nur in `sdui.action`: `name` und `params` des Bedienelements. Ein [Eingabefeld](#input) fügt `params` unter seinem eigenen Namen hinzu, was der Zuschauer getippt hat. |

Die Antwort ist eine Ereignisantwort mit `handled: true` und dem Dokument in
`result_json`:

```js
OnEvent(call, callback) {
  if (call.request.event_type !== "sdui.render") return callback(null, { handled: false });
  const request = JSON.parse(call.request.payload_json || "{}");
  const doc = {
    version: 1,
    nodes: [{ type: "panel", title: "Hello", children: [{ type: "text", value: `Drawn on ${request.surface}` }] }],
  };
  callback(null, { handled: true, result_json: JSON.stringify(doc) });
}
```

Regeln des Austauschs:

- **Fünf Sekunden.** Ein Slot wird gezeichnet, während sich ein Bildschirm
  öffnet. Nach fünf Sekunden erfährt der Client, dass das Plugin nicht
  geantwortet hat. Antworten Sie mit dem, was das Plugin schon hat, und
  lassen Sie ein `refresh` den Rest bringen. Ein Client, der keine Antwort
  bekommen hat, behält das Dokument, das er hatte, sagt das in einer kurzen
  Zeile und fragt zwei Sekunden später erneut, danach immer seltener: Ein
  Plugin, das Evey schlafen gelegt hatte, wird durch die Anfrage geweckt und
  beantwortet die nächste.
- **Ein Zuschauer zur Zeit.** Ein Client behält ein Dokument für das Profil,
  das danach gefragt hat, und für niemanden sonst, schickt eine Aktion pro
  Druck und zeichnet die Antwort auf eine Aktion über jedes Neuladen, das
  noch unterwegs war.
- **Nichts zu zeigen** heißt `handled: false` oder ein Dokument ohne Knoten:
  Der Slot nimmt keinen Platz ein.
- **Eine Aktion ist eine Eingabe.** Ein Client schickt `name` und `params`
  zurück, die das Dokument der Schaltfläche gegeben hat, aber ein Client kann
  alles schicken. Prüfen Sie den Namen, prüfen Sie jeden Parameter, und
  antworten Sie mit dem Dokument, wie es jetzt steht.
- **Das Dokument gilt pro Anfrage.** Der Server behält keines: Jedes Zeichnen
  fragt neu, und nichts wird zwischen Zuschauern zwischengespeichert.
- Die Antwort ist auf 1 MiB begrenzt.

### Wessen Berechtigungen { #whose-permissions }

Der Kontext wird geprüft, bevor das Plugin gefragt wird. Eine `media_id` oder
eine `library_id` erreicht das Plugin nur, wenn der Zuschauer sie öffnen
darf: Das Element existiert, seine Bibliothek gehört zu seinen, und die
Jugendschutzeinstellungen seines Profils lassen es durch. Eine Anfrage, die
etwas anderes nennt, wird mit `404` beantwortet, wie eine Fläche, die es
nicht gibt, und das Plugin erfährt nichts davon.

Diese Prüfung gilt dem Kontext und sonst nichts. **Jeder Aufruf, den das
Plugin an den Host richtet, läuft mit den Berechtigungen des Plugins, nicht
mit denen des Zuschauers.** `GetMediaItem`, `ListMediaItems` oder
`SearchMedia` antworten, was `api.library` dem Plugin gewährt: jede
Bibliothek, unabhängig von den Freigaben des Zuschauers, und Titel, die sein
Jugendschutz verbergen würde. Der Host weiß nicht, für welchen Zuschauer ein
Aufruf geschieht.

Ein Dokument, das mehr zeigt als den Kontext der Anfrage, liegt also in der
Verantwortung des Plugins:

- Zeigen Sie die `media_id` und die `library_id` der Anfrage frei: Der
  Zuschauer wurde für sie geprüft.
- Alles andere, was vom Host gelesen wird (eine Liste, eine Suche, eine
  andere Bibliothek, ein Element aus den `params` einer Aktion), darf keine
  Titel, Bilder oder Zahlen zu einzelnen Elementen in ein Dokument bringen,
  es sei denn, jeder Zuschauer des Servers darf sie sehen. Summen über eine
  ganze Bibliothek sagen wenig; eine Titelliste sagt, wovon ein Profil
  ferngehalten wurde.
- Die `params` einer Aktion kommen vom Client. Eine Kennung darin wurde
  **nicht** geprüft: Lesen Sie sie nicht vom Host, um das Ergebnis zu zeigen.

Dasselbe gilt für das, was ein Plugin **schreibt**. `SetData` und `SetConfig`
laufen als das Plugin: Der Host fragt nicht, ob der Zuschauer den Wert ändern
darf. Legen Sie, was einem Zuschauer gehört, in seinen `prefs` ab, über die
Berechtigung `viewer` der Anfrage (oder unter einem Schlüssel, der aus dem
`user` der Anfrage gebildet ist), und schreiben Sie einen serverweiten Wert
nur für eine Aktion, die von einer Administrationsfläche kommt.

### Administrationsflächen { #administration-surfaces }

Eine Fläche in einem Slot, dessen Name mit `admin.` beginnt, ist für
Administratoren: Der Server zeichnet sie und nimmt ihre Aktionen nur für
einen Administrator an. Jeder andere erhält `404`, wie bei einer Fläche, die
es nicht gibt, und das Plugin erfährt nichts davon. In einem solchen Slot,
und nur dort, ist der `slot` der Anfrage also der Beweis, dass ein
Administrator handelt.

Ein Plugin, das sowohl `settings.user.appearance` als auch
`admin.plugin.config` füllt, liest daher `slot`, bevor es eine Aktion
anwendet:

```js
// Die eigene Wahl eines Profils, aus den Einstellungen des Profils.
if (request.slot === "settings.user.appearance") await setData(`place:${request.user.profile_id}`, value);
// Der Standard des Servers, nur aus der Administration.
if (request.slot === "admin.plugin.config") await setConfig("city", value);
```

`SetConfig` schreibt einen Schlüssel des `config_schema` des Plugins,
validiert wie das Formular der Administration selbst; das generierte
Formular und die Fläche zeigen dann denselben Wert. Bei einem Plugin, das
`admin.plugin.config` füllt, wird seine Fläche anstelle dieses Formulars
gezeichnet.

## Das Dokument { #the-document }

```json
{
  "version": 1,
  "layout": "stack",
  "refresh": 60,
  "nodes": [ { "type": "text", "value": "Hello" } ]
}
```

| Feld | Wert | Standard |
|---|---|---|
| `version` | `1`. Ein Dokument einer anderen Version wird nicht gezeichnet. | `1` |
| `layout` | `stack`: Knoten untereinander. `grid`: nebeneinander, wo Platz ist (das Web, der Fernseher); das Handy stapelt sie. Ein `layers`-Rahmen nimmt immer eine eigene Zeile ein. | `stack` |
| `refresh` | Sekunden zwischen zwei automatischen Neuladungen, solange die Fläche auf dem Bildschirm ist, von 10 bis 3600. `0`: nie. | `0` |
| `nodes` | Die Knoten, von oben nach unten. | keine |

Der Server validiert das Dokument, bevor ein Client es sieht, und korrigiert,
statt abzulehnen: Ein falscher Wert nimmt seinen Standard, ein zu großer wird
gekürzt. Was validiert wird:

- Jeder sichtbare Wert ist **reiner Text**. Markup wird so gezeigt, wie es
  getippt wurde; das Schema kennt kein HTML, kein Markdown und keine Farbe;
- ein **Bild** ist eine Datei des Plugins, benannt durch ihren Pfad: nie
  eine Adresse. Siehe [Bilder](#pictures);
- eine Zahl, wo Text erwartet wird, wird in Dezimalziffern geschrieben; jeder
  andere Wert wird leer;
- ein **Ton** ist einer von `default`, `accent`, `ok`, `warn`, `muted`. Die
  App wählt die Farbe;
- ein **Ziel** (`to`) ist ein Bildschirm der App: ein Pfad unter `/home`,
  `/library`, `/media`, `/player`, `/settings` oder `/search`, aus Buchstaben,
  Ziffern und `/ . _ ~ -`. Eine URL, ein Query-String oder `..` ist kein
  Ziel: Das Bedienelement wird dann als Text gezeichnet oder deaktiviert.

## Knoten { #nodes }

### panel { #panel }

Ein Kasten mit Titel, der andere Knoten enthält.

```json
{ "type": "panel", "title": "Library", "subtitle": "All libraries", "children": [ ] }
```

| Feld | Wert |
|---|---|
| `title`, `subtitle` | Text, optional. |
| `children` | Knoten. Panels lassen sich sechs Ebenen tief schachteln; tiefere Kinder werden verworfen. |

### text { #text }

Ein Absatz.

```json
{ "type": "text", "value": "Nothing here yet.", "tone": "muted", "size": "md" }
```

`size` ist `sm`, `md` (der Standard), `lg` oder `xl`: Stufen der eigenen
Schriftskala der App, kein Maß. `weight` ist `regular` (der Standard)
oder `bold`.

### kv { #kv }

Beschriftete Werte, einer pro Zeile.

```json
{ "type": "kv", "pairs": [ { "k": "Films", "v": "120", "tone": "accent" } ] }
```

### table { #table }

Zeilen aus Zellen unter Spaltentiteln. Eine Zeile mit einem `to` ist ein
Bedienelement: Ein Klick, ein Tippen oder OK auf der Fernbedienung öffnet das
Ziel.

```json
{
  "type": "table",
  "columns": ["Kind", "Titles"],
  "rows": [ { "cells": ["Films", "120"], "tone": "default", "to": "/library/0196e9ab-55d0-7a3c-93f1-0b6d2a4c8e19" } ]
}
```

| Feld | Wert |
|---|---|
| `columns` | Bis zu 12 Titel. |
| `rows[].cells` | Bis zu 12 Zellen. |
| `rows[].tone` | Optional. |
| `rows[].to` | Optionales Ziel. |

### statBar { #statbar }

Beschriftete Balken, jeder im Verhältnis zu seinem eigenen Maximum gefüllt.

```json
{ "type": "statBar", "items": [ { "label": "Films", "value": 120, "max": 200 } ] }
```

`value` und `max` sind Zahlen; `max` ist mindestens 1, und ein Balken wird nie
über voll hinaus gezeichnet.

### link { #link }

Eine Zeile, die einen Bildschirm der App öffnet.

```json
{ "type": "link", "label": "Open the library", "to": "/library/0196e9ab-55d0-7a3c-93f1-0b6d2a4c8e19", "tone": "accent" }
```

### button { #button }

Ein Bedienelement mit einer Aktion.

```json
{ "type": "button", "label": "I liked it", "tone": "accent", "action": { "type": "invoke", "name": "verdict", "params": { "value": "like" } } }
```

| Aktion | Wirkung |
|---|---|
| `{ "type": "invoke", "name": "...", "params": { } }` | Das Plugin erhält `sdui.action` und antwortet mit dem neuen Dokument. `name` beginnt mit einem Buchstaben, danach Buchstaben, Ziffern, `.`, `_` oder `-`, höchstens 64 Zeichen. `params` ist eine flache Zuordnung von Texten, höchstens 16 Einträge, mit Namen derselben Form. |
| `{ "type": "refresh" }` | Der Client fragt das Dokument erneut an (`sdui.render`). |
| `{ "type": "navigate", "to": "/search" }` | Der Client öffnet einen eigenen Bildschirm. Das Plugin erfährt nichts davon. |

Eine Schaltfläche, deren Aktion fehlt oder nicht verstanden wird, wird
deaktiviert gezeichnet. Solange ein `invoke` unterwegs ist, sind die
Bedienelemente der Fläche gesperrt.

### image { #image }

Ein Bild des Plugins.

```json
{ "type": "image", "src": "moon/8.png", "alt": "Full moon", "fit": "contain", "size": "md", "rev": "" }
```

| Feld | Wert |
|---|---|
| `src` | Die Datei, als Pfad unter dem `web_root` des Plugins. Siehe [Bilder](#pictures). |
| `alt` | Was das Bild zeigt, für einen Screenreader. Leer bei Dekoration. |
| `fit` | `contain` (der Standard): das ganze Bild. `cover`: füllt seinen Kasten, beschnitten. |
| `size` | `auto` (der Standard), `sm`, `md`, `lg`: Stufen, die die App wählt. `fill`: die Breite seines Containers. |
| `rev` | Optionale Revision der Datei. Siehe [Bilder](#pictures). |

### video { #video }

Ein kurzes, stummes Video in Schleife: ein bewegter Hintergrund, kein Film.

```json
{ "type": "video", "src": "sky/clear-day.mp4", "poster": "sky/clear-day.jpg", "alt": "Clear sky" }
```

| Feld | Wert |
|---|---|
| `src` | Eine MP4-Datei unter dem `web_root` des Plugins, in H.264 kodiert. |
| `poster` | Optionales Bild, das gezeigt wird, bis das Video läuft, und an seiner Stelle überall dort, wo es nicht läuft. |
| `alt`, `rev` | Wie bei einem Bild. |

Es läuft immer stumm, in Schleife, ohne Bedienelemente, und nimmt keinen
Fokus. Ein Dokument trägt **ein** Video; ein zweites wird durch seinen
`fallback` ersetzt. Nennen Sie das Video des Zustands, in dem das Dokument
ist (den Himmel dieser Stunde), nicht eines pro Zustand: Ein Client lädt
herunter, was das Dokument nennt, und sonst nichts.

### overlay { #overlay }

Ein kurzes, stummes Video in Schleife, im Modus `screen` über die Ebenen davor gezeichnet: sein Schwarz verschwindet, sein Licht kommt zum Bild hinzu. Regen oder Schnee, allein auf Schwarz aufgenommen, über einen Himmel gelegt.

```json
{ "type": "overlay", "src": "fx/rain.mp4", "blend": "screen" }
```

| Feld | Wert |
|---|---|
| `src` | Eine MP4-Datei unter dem `web_root` des Plugins, in H.264 kodiert, hell auf Schwarz. |
| `blend` | `screen`, die einzige Mischung; jeder andere Wert gilt als `screen`. |
| `rev` | Wie bei einem Bild. |

Es wird nur als Ebene eines `layers`-Rahmens gezeichnet, über dem, was davor kommt, und läuft wie ein `video`: stumm, in Schleife, ohne Vorschaubild. Ein Dokument trägt **ein** Overlay; ein zweites wird durch seinen `fallback` ersetzt. Ein Client, der es nicht kennt, überspringt es: das Bild darunter erscheint, wie es ist. Vom Himmel getrennt dienen dieselben drei Schleifen aus Regen und Schnee jedem Himmel eines Plugins, statt dass jeder Himmel seine eigene trägt.

### layers { #layers }

Ein Rahmen, dessen Kinder übereinander gezeichnet werden: ein Hintergrund
und das, was darüber gelesen wird.

```json
{
  "type": "layers",
  "ratio": "3:1",
  "layers": [
    { "anchor": "fill", "child": { "type": "video", "src": "sky/clear-day.mp4", "poster": "sky/clear-day.jpg" } },
    { "anchor": "top-end", "child": { "type": "image", "src": "sun.png", "alt": "Sun", "size": "lg" } },
    { "anchor": "start", "child": { "type": "text", "value": "7 °C", "size": "xl" } }
  ]
}
```

| Feld | Wert |
|---|---|
| `ratio` | Die Form des Rahmens: `16:9` (der Standard), `21:9`, `32:9`, `4:3`, `3:1` oder `1:1`. Seine Breite ist die der Fläche. In `home.section` nimmt der Rahmen die Höhe, die die Startseite jedem Plugin dort gibt, auch einem Webmodul, und das Seitenverhältnis gilt nicht. |
| `layers` | Bis zu 12 Ebenen, die erste zuunterst. |
| `layers[].anchor` | Wo das Kind sitzt: `fill` (bedeckt den Rahmen), `top-start`, `top`, `top-end`, `start`, `center` (der Standard), `end`, `bottom-start`, `bottom`, `bottom-end`. `start` und `end` folgen der Leserichtung. |
| `layers[].child` | Ein Knoten: `text`, `image`, `video`, `overlay`, `kv`, `statBar`, `link` oder `button`. |

Ebenen mit demselben Anker stehen untereinander, in ihrer Reihenfolge: eine
Temperatur mit der Stadt darunter sind zwei `top-end`-Ebenen.

Es gibt keine Koordinaten: Ein Anker nennt eine Ecke, eine Kante oder die
Mitte, und die App hält einen Rand ein. Text über einem Bild wird hell mit
einem Schatten gezeichnet, unabhängig vom Theme; halten Sie das Bild darunter
also dunkel genug, damit er lesbar bleibt.

### input { #input }

Ein Textfeld, dessen Wert an das Plugin geschickt wird.

```json
{ "type": "input", "name": "q", "label": "Change city", "placeholder": "City name", "value": "", "submit": "Search", "action": { "type": "invoke", "name": "search" } }
```

| Feld | Wert |
|---|---|
| `name` | Der Name, unter dem der getippte Wert geschickt wird. Dieselbe Form wie der Name eines Parameters einer Aktion. |
| `label`, `placeholder` | Text. |
| `value` | Was das Feld enthält, wenn das Dokument gezeichnet wird, höchstens 100 Zeichen. |
| `submit` | Die Beschriftung der Schaltfläche, die ihn abschickt. Ohne sie schickt ihn die eigene Taste der Tastatur ab. |
| `action` | Eine `invoke`-Aktion. Nichts anderes wird akzeptiert: Ein Eingabefeld ohne sie wird deaktiviert gezeichnet. |

Wenn der Zuschauer abschickt, erhält das Plugin `sdui.action` mit den
`params` der Aktion und dem getippten Text, unter `name` hinzugefügt: hier
`{ "name": "search", "params": { "q": "Springfield" } }`. Der Text stammt vom
Zuschauer: höchstens 100 Zeichen, mit beliebigem Inhalt. Antworten Sie mit
dem neuen Dokument, in dem der `value` des Feldes auf das Gesuchte gesetzt
ist, und den Ergebnissen darunter.

### options { #options }

Eine Liste, in der der Zuschauer eine Zeile auswählt.

```json
{
  "type": "options",
  "label": "Choose a city",
  "items": [
    { "label": "Springfield", "detail": "Illinois, United States", "selected": true, "action": { "type": "invoke", "name": "city", "params": { "lat": "39.80172", "lon": "-89.64371" } } }
  ]
}
```

| Feld | Wert |
|---|---|
| `label` | Text, optional: was gewählt wird. |
| `items[].label` | Die Zeile. |
| `items[].detail` | Optionale zweite Zeile: was zwei Zeilen mit derselben Beschriftung unterscheidet. |
| `items[].selected` | `true` auf der Zeile, die gilt. |
| `items[].action` | Wird ausgeführt, wenn die Zeile gewählt wird. Eine Zeile ohne sie wird deaktiviert gezeichnet. |

## Bilder { #pictures }

Ein `image` und ein `video` nennen eine **Datei des Plugins**, durch ihren
Pfad unter dem `web_root` des Plugins:

```yaml title="plugin.yaml"
web_root: assets          # assets/sky/clear-day.mp4 ist "sky/clear-day.mp4"
```

- Ein Pfad besteht aus Namen aus Buchstaben, Ziffern und `. _ -`, getrennt
  durch `/`. Eine Adresse (`https://...`, `//host/...`, `data:`), ein
  führendes `/`, ein Query-String oder `..` ist kein Pfad: Der Knoten wird
  durch seinen `fallback` ersetzt oder verworfen. Ein Dokument kann einen
  Client nicht dazu bringen, etwas von einem anderen Host zu holen.
- Ein Bild ist ein PNG, ein JPEG oder ein WebP von höchstens **2 MiB**. Ein
  Video ist ein MP4, dessen Bild **H.264** ist, von höchstens **3 MiB**. Der
  Server öffnet die Datei, bevor das Dokument hinausgeht: Eine, die fehlt,
  zu schwer oder von anderer Art ist, wird durch ihren `fallback` ersetzt
  oder verworfen.
- Evey liefert die Datei an den angemeldeten Zuschauer aus. Clients
  behalten, was sie heruntergeladen haben: Ein Dokument, das dieselbe Datei
  erneut nennt, kostet nichts.
- **Eine Datei ist für alle dieselbe.** Jeder angemeldete Zuschauer darf sie
  holen, und ein Fernseher oder ein Handy behält sie für den, der das Gerät
  als Nächster benutzt. Was persönlich ist, gehört in das Dokument, nie in
  eine Datei.
- **`rev`** sagt ihnen, wann sie sie erneut holen sollen. Eine Datei, deren
  Inhalt sich unter demselben Namen ändert (ein Bild, das das Plugin neu
  schreibt), trägt ein `rev`, das sich mit ihm ändert: Buchstaben, Ziffern
  und `. _ -`, höchstens 32 Zeichen.

**Ein Bild, das das Plugin erzeugt.** Der Ordner des Plugins gehört ihm: Es
kann eine Datei unter seinem `web_root` schreiben, während es läuft (ein
Diagramm, das es gezeichnet hat, ein Foto, das es über das `Fetch` des Hosts
gelesen hat), und sie dann wie jede andere nennen, mit einem `rev`. Der
Server prüft sie wie die Dateien des Pakets.

**Halten Sie Videos leicht.** Eine Hintergrundschleife besteht aus ein paar
Sekunden weicher Formen in bescheidener Größe (640 mal 360 genügt hinter
Text), für das Web kodiert: H.264, keine Tonspur, der Index am Anfang der
Datei (`-movflags +faststart` mit ffmpeg). Die meisten passen in ein paar
hundert Kilobyte. Gestalten Sie sie so, dass das letzte Bild in das erste
übergeht.

## Grenzen { #limits }

| Was | Grenze |
|---|---|
| Knoten in einem Dokument | 250 |
| Schachtelung von Panels | 6 Ebenen |
| Text | 500 Zeichen pro Wert |
| Kinder, Paare, Zeilen, Einträge | 100 pro Knoten |
| Spalten, Zellen pro Zeile | 12 |
| Parameter eines `invoke` | 16 |
| Ebenen in einem `layers`-Knoten | 12 |
| Videos in einem Dokument | 1 |
| Eine Videodatei | 3 MiB, H.264 in MP4 |
| Eine Bilddatei | 2 MiB, PNG, JPEG oder WebP |
| Der Pfad eines Bildes | 200 Zeichen |
| Der Wert eines `input` | 100 Zeichen |
| `refresh` | 10 bis 3600 Sekunden |

Jenseits einer Grenze wird das Dokument gekürzt, nicht abgelehnt.

## Versionen und ältere Clients { #versions-and-older-clients }

Das Schema wächst nur. Innerhalb von Version 1 können ein neuerer Server und
neuere Apps mehr Knotentypen und mehr Felder kennen als die auf dieser Seite,
und jeder Client folgt denselben Regeln für das, was er nicht kennt:

- ein **unbekanntes Feld** wird ignoriert;
- ein **unbekannter Wert** von `tone`, `layout`, `size`, `fit`, `ratio` oder
  `anchor` nimmt den Standard;
- eine **unbekannte Aktion** lässt ihr Bedienelement deaktiviert;
- ein **unbekannter Knotentyp** wird durch seinen `fallback` ersetzt, wenn er
  einen trägt, und sonst verworfen.

Mit `fallback` nutzt ein Plugin einen neueren Knoten, ohne älteren Clients
eine Lücke zu hinterlassen:

```json
{ "type": "gauge", "value": 2, "max": 2, "fallback": { "type": "text", "value": "Score: 2 / 2" } }
```

Ein Client, der `gauge` kennt, zeichnet ihn; jeder andere zeichnet den Text.
Ein Fallback kann selbst einen Fallback tragen.

`image`, `video`, `overlay`, `layers`, `input`, `options`, `size` und `weight` eines
Textes sowie auf einem Anker gestapelte Ebenen sind nach der ersten Veröffentlichung zu Version 1 hinzugekommen. Eine App
aus der Zeit davor folgt den Regeln oben: Geben Sie jedem dieser Knoten einen
`fallback`, wenn die Fläche an dieser Stelle trotzdem etwas sagen muss (die
Zahlen eines `layers`-Rahmens als `panel`, ein `video` als sein Standbild
`image`).

Eine Änderung, die ältere Clients nicht überstehen könnten, wäre eine
Version 2. Das `schema_version` der Anfrage sagt, welche Version der Server
erwartet; antworten Sie mit dieser. Ein Dokument, das eine andere Version
angibt, wird vom Server abgelehnt und von keinem Client gezeichnet.

## Auf jedem Bildschirm { #on-each-screen }

- **Web**: Ein `grid`-Layout stellt Panels nebeneinander, einen
  `layers`-Rahmen in eine eigene Zeile. Links und Zeilen
  sind echte Links (sie öffnen sich auf Wunsch in einem neuen Tab). Ein
  Video wird geholt, wenn seine Fläche in den sichtbaren Bereich scrollt,
  und pausiert außerhalb davon; ein Zuschauer, der sein System um weniger
  Bewegung gebeten hat, sieht das Poster.
- **Handy**: Knoten werden gestapelt, Bedienelemente sind Touch-Ziele, ein
  Screenreader liest die Beschriftung jedes Bedienelements vor. Ein Video
  läuft, solange sein Bildschirm im Vordergrund und seine Fläche im
  sichtbaren Bereich ist.
- **Fernseher**: Ein `grid`-Layout stellt bis zu drei Knoten nebeneinander,
  einen `layers`-Rahmen in eine eigene Zeile; jedes andere Dokument wird
  gestapelt. Jeder Link, jede navigierbare
  Zeile, jede Schaltfläche, jede Option und jedes Eingabefeld ist ein Halt
  für die Fernbedienung, in der Reihenfolge des Dokuments; ein Dokument ohne
  Bedienelement nimmt gar keinen Fokus. Die Seite scrollt zu dem
  Bedienelement, das den Fokus hält, und zu nichts anderem: Ein Rahmen ohne
  Bedienelement darin kann außerhalb des Bildschirms bleiben; setzen Sie
  also ein Bedienelement in das, was gesehen werden muss (das Wetter-Beispiel
  verlegt seine Schaltfläche zum Neuladen in den Himmel, wenn `surface`
  `tv` ist). OK auf einem Eingabefeld öffnet die
  Bildschirmtastatur, deren Suchtaste den Text abschickt. Verwenden Sie
  wenige Bedienelemente und kurze Beschriftungen. Ein Video hält den
  Videodecoder des Geräts nur, solange sein Bildschirm im Vordergrund ist:
  Er wird zurückgegeben, bevor ein Film startet, und das Poster steht
  derweil an seiner Stelle. Ziele unter `/media`, `/library` und `/player` sowie `/home`, `/search`
  und `/settings` öffnen den passenden Bildschirm; ein tieferer Pfad der
  Einstellungen führt auf dem Fernseher nirgendwohin.
- Die Web-App für Fernseher-Browser zeichnet nur Frames: Ein Plugin, das nur
  native Flächen deklariert, zeigt dort nichts. Ein
  [doppelt deklarierter](#both-in-one-slot) Slot zeigt dort sein Web-Modul.

## Testen { #test-it }

`surface.js` baut in den drei Beispielen das Dokument aus einfachen Daten, ohne
Abhängigkeit, und läuft daher unter jedem Test-Runner ohne Server. Um zu
sehen, was der Server aus einem Dokument macht, installieren Sie das Plugin
und lesen Sie, was ein Client erhält:

```bash
curl -s "$SERVER/api/v1/plugins/$PLUGIN_ID/sdui/home.section" -H "Authorization: Bearer $TOKEN" | jq
```

Die [Konformitätsvektoren](../api/native-ui-client.md#conformance-vectors)
führen Fall für Fall auf, was die Validierung mit einem Dokument macht.

<!-- sources
manifest: internal/domain/plugin/model.go - PluginManifest.Sdui, validateSdui, validateWebRoot, SlotNames ; internal/domain/plugin/slots.go - SduiSlots, IsAdminSlot ; internal/domain/plugin/sdui_manifest_test.go
admin slots: internal/adapters/driving/http/plugin_sdui_handler.go - pluginSduiRequest ; internal/adapters/driving/http/plugin_sdui_handler_test.go - TestPluginSdui_AdminSlot
pictures: internal/domain/sdui/sdui.go - SafeAsset, MaxVideoBytes, MaxImageBytes, MaxVideos ; internal/app/plugin/sdui_assets.go - SduiAssetDir.Check, isH264MP4 ; internal/app/plugin/sdui_assets_test.go ; internal/adapters/driving/http/plugin_asset_handler.go
input, options: frontend/packages/client/src/sdui/useSduiSurface.ts - withTypedValues
video on each client: frontend/apps/web/src/features/sdui/sduiAssets.ts ; frontend/apps/tv/src/features/sdui/SduiVideo.tsx ; frontend/packages/client/src/sdui/videoGate.ts ; frontend/apps/tv/app/(auth)/player/[id].tsx - holdSduiVideos
consent: internal/app/plugin/permissions.go - DiffSlots ; internal/app/plugin/sdui_escalation_internal_test.go
events, payload, timeout: internal/app/plugin/sdui_surface.go - SduiRenderEvent, SduiActionEvent, sduiPayload, sduiAskTimeout ; internal/app/plugin/sdui_surface_test.go
schema, limits, validation: internal/domain/sdui/sdui.go - Sanitize, SafePath, NodeTypes ; frontend/packages/client/src/sdui/schema.ts - sanitizeSduiDocument ; frontend/packages/client/src/sdui/conformance.json
renderers: frontend/apps/web/src/features/sdui/SduiRenderer.tsx ; frontend/packages/client/src/native/SduiView.tsx ; frontend/apps/tv/src/features/sdui/SduiSurface.tsx - tvSduiNavTarget ; frontend/apps/mobile/src/features/sdui/SduiSurface.tsx
examples: frontend/packages/client/src/sdui/examplePlugins.test.ts ; frontend/packages/client/src/sdui/weatherExample.test.ts
decision: docs/adr/0021-plugins-on-tv.md
-->
