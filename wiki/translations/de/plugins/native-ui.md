---
source_sha: 32a250afc2e596d1919a29567deccd731f0a54987d87c34a4d4e7e91a0db1c2b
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

Wählen Sie einen Frame für ein reichhaltiges, animiertes Widget; wählen Sie
eine native Fläche für Informationen und ein paar Bedienelemente. Ein Plugin
kann beides deklarieren, in verschiedenen Slots.

Zwei vollständige Plugins liegen im Repository und nutzen zusammen jeden
Knoten des Schemas:

- [`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md): ein Panel nur
  zum Lesen (`panel`, `statBar`, `kv`, `table`, `text`, `link`);
- [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md): ein interaktives
  Panel (`button` und seine drei Aktionen, die Identität des Zuschauers, ein
  Fallback).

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
  `home.hero`, `library.sidebar`, `media.detail.sidebar` und `sidebar.bottom`.
- Ein Slot wird nur einmal aufgeführt, und nicht zugleich unter `sdui` und
  `frontend`.
- Kein `web_root`, kein Build-Schritt, kein `external_fetch` für die
  Oberfläche.

Einer Fläche stimmt der Administrator zu, wie einem Frame: Der
Installationsbildschirm führt sie auf, und eine Fläche, die ein Update
hinzufügt, wartet auf einen Administrator, bevor das Update angewendet wird.

## Die Anfrage beantworten { #answer-the-request }

Der Server schickt dem Plugin einen `OnEvent`-Aufruf und wartet auf die
Antwort, wie bei einer Metadaten-Anfrage:

| `event_type` | Wann | Antwort |
|---|---|---|
| `sdui.render` | Ein Client zeichnet den Slot oder lädt ihn neu | Das Dokument |
| `sdui.action` | Der Zuschauer hat eine Schaltfläche gedrückt, deren Aktion `invoke` ist | Das neue Dokument, anstelle des alten gezeichnet |

`payload_json` ist die Anfrage:

```json
{
  "slot": "media.detail.sidebar",
  "schema_version": 1,
  "surface": "tv",
  "locale": "fr",
  "context": { "media_id": "0196f0c2-7d3e-7c55-9a41-2f7f6f1f8a10", "library_id": "" },
  "user": { "id": "0196e9aa-10b2-7e0f-8e0b-51c1c1a6f3d2", "profile_id": "0196e9aa-2c44-7b1a-b0d3-9c2f0e1d4a77" },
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
| `action` | Nur in `sdui.action`: `name` und `params` der gedrückten Schaltfläche. |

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
  lassen Sie ein `refresh` den Rest bringen.
- **Nichts zu zeigen** heißt `handled: false` oder ein Dokument ohne Knoten:
  Der Slot nimmt keinen Platz ein.
- **Eine Aktion ist eine Eingabe.** Ein Client schickt `name` und `params`
  zurück, die das Dokument der Schaltfläche gegeben hat, aber ein Client kann
  alles schicken. Prüfen Sie den Namen, prüfen Sie jeden Parameter, und
  antworten Sie mit dem Dokument, wie es jetzt steht.
- **Das Dokument gilt pro Anfrage.** Der Server behält keines: Jedes Zeichnen
  fragt neu, und nichts wird zwischen Zuschauern zwischengespeichert.
- Die Antwort ist auf 1 MiB begrenzt.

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
| `layout` | `stack`: Knoten untereinander. `grid`: nebeneinander, wo Platz ist (das Web); Handy und Fernseher stapeln sie. | `stack` |
| `refresh` | Sekunden zwischen zwei automatischen Neuladungen, solange die Fläche auf dem Bildschirm ist, von 10 bis 3600. `0`: nie. | `0` |
| `nodes` | Die Knoten, von oben nach unten. | keine |

Der Server validiert das Dokument, bevor ein Client es sieht, und korrigiert,
statt abzulehnen: Ein falscher Wert nimmt seinen Standard, ein zu großer wird
gekürzt. Was validiert wird:

- Jeder sichtbare Wert ist **reiner Text**. Markup wird so gezeigt, wie es
  getippt wurde; das Schema kennt kein HTML, kein Markdown, kein Bild und
  keine Farbe;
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
{ "type": "text", "value": "Nothing here yet.", "tone": "muted" }
```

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
Schaltflächen der Fläche gesperrt.

## Grenzen { #limits }

| Was | Grenze |
|---|---|
| Knoten in einem Dokument | 250 |
| Schachtelung von Panels | 6 Ebenen |
| Text | 500 Zeichen pro Wert |
| Kinder, Paare, Zeilen, Einträge | 100 pro Knoten |
| Spalten, Zellen pro Zeile | 12 |
| Parameter eines `invoke` | 16 |
| `refresh` | 10 bis 3600 Sekunden |

Jenseits einer Grenze wird das Dokument gekürzt, nicht abgelehnt.

## Versionen und ältere Clients { #versions-and-older-clients }

Das Schema wächst nur. Innerhalb von Version 1 können ein neuerer Server und
neuere Apps mehr Knotentypen und mehr Felder kennen als die auf dieser Seite,
und jeder Client folgt denselben Regeln für das, was er nicht kennt:

- ein **unbekanntes Feld** wird ignoriert;
- ein **unbekannter Wert** von `tone` oder `layout` nimmt den Standard;
- eine **unbekannte Aktion** lässt ihre Schaltfläche deaktiviert;
- ein **unbekannter Knotentyp** wird durch seinen `fallback` ersetzt, wenn er
  einen trägt, und sonst verworfen.

Mit `fallback` nutzt ein Plugin einen neueren Knoten, ohne älteren Clients
eine Lücke zu hinterlassen:

```json
{ "type": "gauge", "value": 2, "max": 2, "fallback": { "type": "text", "value": "Score: 2 / 2" } }
```

Ein Client, der `gauge` kennt, zeichnet ihn; jeder andere zeichnet den Text.
Ein Fallback kann selbst einen Fallback tragen.

Eine Änderung, die ältere Clients nicht überstehen könnten, wäre eine
Version 2. Das `schema_version` der Anfrage sagt, welche Version der Server
erwartet; antworten Sie mit dieser. Ein Dokument, das eine andere Version
angibt, wird vom Server abgelehnt und von keinem Client gezeichnet.

## Auf jedem Bildschirm { #on-each-screen }

- **Web**: Ein `grid`-Layout stellt Panels nebeneinander. Links und Zeilen
  sind echte Links (sie öffnen sich auf Wunsch in einem neuen Tab).
- **Handy**: Knoten werden gestapelt, Bedienelemente sind Touch-Ziele, ein
  Screenreader liest die Beschriftung jedes Bedienelements vor.
- **Fernseher**: Knoten werden gestapelt. Jeder Link, jede navigierbare Zeile
  und jede Schaltfläche ist ein Halt für die Fernbedienung, in der
  Reihenfolge des Dokuments; ein Dokument ohne Bedienelement nimmt gar keinen
  Fokus. Verwenden Sie wenige Bedienelemente und kurze Beschriftungen.
  Ziele unter `/media`, `/library` und `/player` sowie `/home`, `/search`
  und `/settings` öffnen den passenden Bildschirm; ein tieferer Pfad der
  Einstellungen führt auf dem Fernseher nirgendwohin.
- Die Web-App für Fernseher-Browser zeichnet nur Frames: Ein Plugin, das nur
  native Flächen deklariert, zeigt dort nichts.

## Testen { #test-it }

`surface.js` baut in beiden Beispielen das Dokument aus einfachen Daten, ohne
Abhängigkeit, und läuft daher unter jedem Test-Runner ohne Server. Um zu
sehen, was der Server aus einem Dokument macht, installieren Sie das Plugin
und lesen Sie, was ein Client erhält:

```bash
curl -s "$SERVER/api/v1/plugins/$PLUGIN_ID/sdui/home.section" -H "Authorization: Bearer $TOKEN" | jq
```

Die [Konformitätsvektoren](../api/native-ui-client.md#conformance-vectors)
führen Fall für Fall auf, was die Validierung mit einem Dokument macht.

<!-- sources
manifest: internal/domain/plugin/model.go - PluginManifest.Sdui, validateSdui, SlotNames ; internal/domain/plugin/slots.go - SduiSlots ; internal/domain/plugin/sdui_manifest_test.go
consent: internal/app/plugin/permissions.go - DiffSlots ; internal/app/plugin/sdui_escalation_internal_test.go
events, payload, timeout: internal/app/plugin/sdui_surface.go - SduiRenderEvent, SduiActionEvent, sduiPayload, sduiAskTimeout ; internal/app/plugin/sdui_surface_test.go
schema, limits, validation: internal/domain/sdui/sdui.go - Sanitize, SafePath, NodeTypes ; frontend/packages/client/src/sdui/schema.ts - sanitizeSduiDocument ; frontend/packages/client/src/sdui/conformance.json
renderers: frontend/apps/web/src/features/sdui/SduiRenderer.tsx ; frontend/packages/client/src/native/SduiView.tsx ; frontend/apps/tv/src/features/sdui/SduiSurface.tsx - tvSduiNavTarget ; frontend/apps/mobile/src/features/sdui/SduiSurface.tsx
examples: frontend/packages/client/src/sdui/examplePlugins.test.ts
decision: docs/adr/0021-plugins-on-tv.md
-->
