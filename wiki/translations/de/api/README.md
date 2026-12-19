---
source_sha: 457d3ed5509f6fcb6982616f657bc0a9b1efc33483d2e9123b67796e78104317
reviewed: true
---
# Server-API { #server-api }

Die HTTP-API des Servers, beschrieben in OpenAPI-Dateien (Swagger 2.0), eine
pro Dienst. Dieser Überblick sagt Ihnen, welcher Ordner was enthält und wie
ein Aufruf sich ausweist. Die Dateien selbst sind die Referenz.

| Bereich | Inhalt |
|---------|-------------|
| [Einen Wiedergabe-Client schreiben](playback-client.md) | Die Aufrufe einer Wiedergabe der Reihe nach, für eine App, die Medien vom Server abspielt. |
| [Web Push](web-push.md) | Einen Browser oder eine native App für die Benachrichtigungen eines Profils anmelden, was der Server sendet, und das Relay, das eine native App braucht. |
| [Plugin-Oberflächen darstellen](native-ui-client.md) | Die Aufrufe und die Darstellungsregeln für eine App, die die Oberflächen zeichnet, die Plugins als Daten beschreiben. |
| [Öffentliche API](public/README.md) | Was ein angemeldeter Benutzer tun kann: stöbern, abspielen, sammeln, anfragen. |
| [Admin-API](admin/README.md) | Serververwaltung: Konfiguration, Transkodierung, Sicherungen, Metadaten, Benutzer. |
| [Plugin-API](plugins/README.md) | Plugin-Verwaltung, Webhooks und die Einstellungen, die die Oberfläche eines Plugins pro Benutzer speichert. |

Jede `.swagger.json`-Datei lässt sich in jedes OpenAPI-Werkzeug importieren
(Swagger UI, Postman, Insomnia). Die HTTP-Routen werden aus den
gRPC-Definitionen in `proto/evey/v1/` erzeugt. Ein Methodenname in einer
Datei ist also die gRPC-Methode dahinter. Eine Datei ist die Ausnahme:
`public/streaming.swagger.json` beschreibt die Routen, die ein Player direkt
lädt (die Datei, HLS und DASH, Untertitel, Bilder) und die keine
gRPC-Methoden sind. Sie ist von Hand geschrieben, und ein Test schlägt fehl,
sobald sie nicht mehr zu den Routen und Parametern des Codes passt
([ADR-0032](https://github.com/eveyproject/evey/blob/master/docs/adr/0032-streaming-routes-are-public-api.md)).

## Authentifizierung { #authentication }

Vier Arten von Zugangsdaten erreichen die API, alle im Header
`Authorization` angenommen:

| Zugangsdaten | Wer | Wie |
|---|---|---|
| Sitzungstoken | Eine Person, die über eine App angemeldet ist | `Bearer <token>`, erhalten bei der Anmeldung und von der App erneuert. |
| API-Schlüssel | Ein Skript, im Namen des Administrators, der ihn erstellt hat | `Bearer evey_...` (das Präfix `Bearer` ist optional). Mit Bereichen, widerrufbar: [Webhooks und API-Schlüssel](../webhooks-api-keys.md). |
| Stream-Token | Ein Player, für ein einzelnes Medium | Ausgestellt mit `POST /api/v1/media/{id}/stream-token`, nur von den Wiedergaberouten dieses Mediums angenommen. Ein Player, der keinen Header senden kann, setzt es in die URL (`?token=`); ein Sitzungstoken in einer Wiedergabe-URL wird abgelehnt. |
| Plugin-Token | Die Oberfläche eines Plugins, über die Hostseite | Für fünf Minuten ausgestellt, für ein Plugin und einen Benutzer. Er kann weitere Bereiche tragen, die dem Plugin gewährt wurden, aber nur die Methoden, die `public` und `prefs` zugeordnet sind, nehmen ihn an; jede andere Methode lehnt ihn ab. Der Frame erhält ihn nie: Die Hostseite leitet die Aufrufe weiter. |

Ein Plugin-Token erreicht nie eine Verwaltungsmethode, egal welche Bereiche er
hat ([ADR-0003](https://github.com/eveyproject/evey/blob/master/docs/adr/0003-plugin-scoped-tokens.md),
[ADR-0012](https://github.com/eveyproject/evey/blob/master/docs/adr/0012-plugin-token-deny-by-default.md)).

## Neu erzeugen { #regeneration }

Für Mitwirkende: Die erzeugten Dateien werden aus den Protobuf-Definitionen
neu erzeugt. `sync.py` lässt `public/streaming.swagger.json` unverändert; sie
wird von Hand zusammen mit den Routen geändert, die sie beschreibt.

```bash
buf generate --template buf.gen.local.yaml
python3 docs/api/sync.py
```

<!-- sources
session token, api key, plugin token: internal/adapters/driving/grpcapi/interceptors/auth.go - authenticate, authenticateAPIKey, authorizePluginToken
plugin token: internal/app/plugin/token_service.go - PluginTokenTTL ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes ; docs/adr/0003-plugin-scoped-tokens.md ; docs/adr/0012-plugin-token-deny-by-default.md
stream token: internal/adapters/driving/http/stream_token_handler.go ; internal/adapters/driving/http/helpers.go - tokenRedactMiddlewareFn, jwtQueryAllowed
generation: docs/api/sync.py ; buf.gen.local.yaml ; streaming spec: internal/contractguard/streaming_spec_test.go
-->
