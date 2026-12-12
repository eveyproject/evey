---
source_sha: 04cd7d2456c20c24af05a0fee7d01a8c706679b1c8ab975c90f2ec2b6844453e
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
      "sdui": [ { "slot": "home.section" }, { "slot": "library.sidebar" } ]
    }
  ]
}
```

Die Liste enthält die aktivierten Plugins. `sdui` nennt die Slots, die ein
Plugin mit einer nativen Fläche füllt; es ist immer ein Array. `frontend`
führt Web-Module für einen isolierten Frame auf: Ein Client ohne
eingebetteten Browser ignoriert es.

Ein Slot ist ein Ort in der App:

| Slot | Wo er gezeichnet wird | Mitzusendender Kontext |
|---|---|---|
| `home.section` | Ein Abschnitt des Startbildschirms | keiner |
| `home.hero` | Der obere Bereich des Startbildschirms | keiner |
| `library.sidebar` | Neben oder unter dem Inhalt einer Bibliothek | `libraryId` |
| `media.detail.sidebar` | Auf der Seite eines Films, einer Serie oder einer Folge | `mediaId` |
| `sidebar.bottom` | Der Fuß der Hauptnavigation | keiner |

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

### 3. Eine gedrückte Schaltfläche senden { #3-send-a-pressed-button }

Nur für eine Schaltfläche, deren Aktion `invoke` ist:

```http
POST /api/v1/plugins/{id}/sdui/{slot}/actions?surface=tv&version=1&mediaId={mediaId}
Content-Type: application/json

{ "name": "verdict", "params": { "value": "like" } }
```

Senden Sie `name` und `params` der Aktion der Schaltfläche unverändert, mit
derselben Query wie beim Holen. Die Antwort ist das neue Dokument der Fläche
im selben Format: Zeichnen Sie es anstelle des alten. Der Body ist auf 16 KiB
begrenzt.

### Statuscodes { #statuses }

| Status | Bedeutung | Was zu tun ist |
|---|---|---|
| `200` | Das Dokument. | Zeichnen. |
| `400` | Eine fehlerhafte Anfrage. Mit `{"message": "unsupported schema version", "supported": [1]}`: Der Server spricht die gesendete `version` nicht. | Nicht wiederholen. Nichts zeichnen. |
| `401` | Das Sitzungstoken fehlt oder ist abgelaufen. | Token erneuern, einmal wiederholen. |
| `404` | Keine solche Fläche: Das Plugin ist weg, deaktiviert, gestoppt oder füllt diesen Slot nicht mehr. | Die Fläche entfernen; die Plugin-Liste erneut holen. |
| `429` | Zu viele Anfragen. | Vor dem nächsten Holen warten. |
| `502` | Das Plugin hat mit einem Dokument geantwortet, das der Server nicht ausliefern kann. | Eine kurze Zeile „Laden nicht möglich“ zeigen; später wiederholen. |
| `504` | Das Plugin hat nicht innerhalb von fünf Sekunden geantwortet. | Ebenso. |

Antworten sind nie cachebar (`Cache-Control: no-store`): Ein Dokument hängt
vom Zuschauer ab.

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

Version 1 hat sieben Knotentypen. Ihre Felder sind in der
[Knotenreferenz](../plugins/native-ui.md#nodes) beschrieben; so, wie sie
ausgeliefert werden, sind es:

| `type` | Felder |
|---|---|
| `panel` | `title`, `subtitle`: Text. `children`: Knoten. |
| `text` | `value`: Text. `tone`. |
| `kv` | `pairs`: Liste von `{k, v, tone}`. |
| `table` | `columns`: Liste von Texten. `rows`: Liste von `{cells, tone, to}`. |
| `statBar` | `items`: Liste von `{label, value, max}`; Zahlen, `max` mindestens 1. |
| `link` | `label`: Text. `to`: Ziel. `tone`. |
| `button` | `label`: Text. `tone`. `action`: eine Aktion oder `null`. |

- **Text** ist reiner Text von höchstens 500 Zeichen. Interpretieren Sie ihn
  nie als Markup.
- **`tone`** ist `default`, `accent`, `ok`, `warn` oder `muted`. Ordnen Sie
  jedem eine Farbe Ihres Themes zu. Das Schema trägt keine Farbe.
- **Ein Ziel** (`to`) ist entweder leer oder ein Pfad der App: `/home`,
  `/search`, `/settings` und was darunter liegt, `/library/{id}`,
  `/media/{id}`, `/player/{id}`. Ordnen Sie es Ihrem eigenen Bildschirm für
  diese Sache zu. Es ist nie eine URL.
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
   Fokushalt.
3. **Navigation.** Öffnen Sie bei einem `link`, einer Zeile oder einer
   `navigate`-Aktion Ihren Bildschirm für das Ziel. Hat Ihre App keinen
   Bildschirm dafür, tun Sie nichts.
4. **Aktion `refresh`.** Holen Sie das Dokument erneut.
5. **Aktion `invoke`.** Senden Sie sie, sperren Sie die Schaltflächen der
   Fläche, bis die Antwort eintrifft, und zeichnen Sie das geantwortete
   Dokument. Behalten Sie bei einem Fehler das Dokument, das auf dem
   Bildschirm ist.
6. **Automatisches Neuladen.** Solange die Fläche sichtbar ist und `refresh`
   nicht `0` ist, holen Sie alle `refresh` Sekunden erneut. Hören Sie auf,
   wenn sie den Bildschirm verlässt. Lassen Sie das aktuelle Dokument auf dem
   Bildschirm, während das nächste lädt, und lassen Sie den Fokus, wo er ist,
   wenn das Bedienelement, auf dem er sitzt, noch existiert.
7. **Fehlschlag.** Eine Fläche, die nicht lädt, nimmt eine kurze Zeile ein
   oder nichts; sie blockiert nie den Bildschirm, in dem sie sitzt.
   Wiederholen Sie nicht öfter als alle 30 Sekunden.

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
| Ein Aktions-`type`, den er nicht kennt | Zeichnet die Schaltfläche deaktiviert. |
| Ein Knoten-`type`, den er nicht kennt, mit einem Feld `fallback` | Zeichnet stattdessen den `fallback`-Knoten (der selbst unbekannt sein und einen Fallback tragen kann). |
| Ein Knoten-`type`, den er nicht kennt, ohne `fallback` | Überspringt den Knoten. Seine Nachbarn werden gezeichnet. |
| Ein Dokument, dessen `version` keine ist, die er zeichnet | Zeichnet nichts für diese Fläche. |
| Ein `400`, das die `supported`-Versionen aufführt | Zeichnet nichts für diese Fläche, auf diesem Server. |

Ein Server liefert immer nur die Version aus, die in `version` verlangt
wird. Ein neuerer Server, der mehrere Versionen spricht, antwortet einem
Client, der `version=1` verlangt, weiterhin damit.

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

Zwei Referenz-Plugins erzeugen echte Dokumente, gegen die sich entwickeln
lässt, und nutzen zusammen jeden Knotentyp:
[`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md) (nur lesen) und
[`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md) (Schaltflächen, ein
Fallback).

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
```

<!-- sources
routes, query, statuses: internal/adapters/driving/http/plugin_sdui_handler.go - registerPluginSduiRoutes, pluginSduiRequest, writePluginSdui ; internal/adapters/driving/http/plugin_sdui_handler_test.go
plugin list: internal/adapters/driving/http/plugin_public_handler.go - publicPlugin
service: internal/app/plugin/sdui_surface.go - Render, Invoke, ErrSduiNotFound, ErrSduiNoAnswer, ErrSduiBadAnswer
schema and rules: internal/domain/sdui/sdui.go - Sanitize, SupportedVersion ; frontend/packages/client/src/sdui/schema.ts ; frontend/packages/client/src/sdui/conformance.json
first-party client behaviour: frontend/packages/client/src/sdui/useSduiSurface.ts - useSduiSurface, SDUI_ERROR_RETRY_MS ; frontend/packages/client/src/native/SduiView.tsx
rate limit: cmd/evey/http.go - pluginSduiRL
-->
