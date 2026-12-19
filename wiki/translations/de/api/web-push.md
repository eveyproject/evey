---
source_sha: 6946ae0a5f2762139bd9cd19346cf6f63103fd62877ac5b2068cebb0153cad26
reviewed: true
---
# Web Push

Evey sendet die Benachrichtigungen eines Profils an die Geräte, die sie
abonniert haben, über das Standardprotokoll Web Push: Ein Browser abonniert
über seine Push-API, eine native App über ein Relay
([Native Apps](#native-apps)). Einen anderen Push-Kanal hat der Server nicht:
Er enthält keinen eigenen APNs- oder FCM-Client.

Jeder Aufruf unten nimmt das Sitzungstoken (`Authorization: Bearer
<accessToken>`, siehe [Einen Wiedergabe-Client schreiben](playback-client.md#1-sign-in)).
Die Routen stehen in [push.swagger.json](public/push.swagger.json).

## Den Serverschlüssel holen

```http
GET /api/v1/push/vapid-key
Authorization: Bearer <accessToken>
```

```json
{"publicKey": "BNc..."}
```

`publicKey` ist der öffentliche VAPID-Schlüssel des Servers: ein
unkomprimierter P-256-Punkt, base64url ohne Auffüllung. Es ist der
`applicationServerKey`, den ein Browser an `pushManager.subscribe` übergibt,
und der Schlüssel, gegen den eine native App den `Authorization`-Header einer
Nachricht prüft. Der Server erzeugt das Schlüsselpaar beim ersten Start und
hält es in seiner Datenbank, die private Hälfte verschlüsselt; die
Umgebungsvariablen `VAPID_PUBLIC_KEY` und `VAPID_PRIVATE_KEY` ersetzen sie
(beide oder keine). Ein leerer `publicKey` heißt, dass der Server keinen
Schlüssel hat: Es wird nichts zugestellt. Ein Demo-Server lehnt die
Registrierung ab und sendet nichts.

## Abonnieren

```http
POST /api/v1/push/web/register
Authorization: Bearer <accessToken>
Content-Type: application/json

{
  "endpoint": "https://push.example.net/send/abc123",
  "keys": {"p256dh": "BOr...", "auth": "k3X..."},
  "consent": true
}
```

Die Antwort ist `{"ok": true}`.

- `endpoint` ist die URL, an die der Server sendet; `keys.p256dh` ist der
  öffentliche P-256-Schlüssel des Geräts und `keys.auth` sein
  16-Byte-Authentifizierungsgeheimnis, beide in Base64 (Standard- oder
  URL-Alphabet, mit oder ohne Auffüllung). Ein fehlendes Feld ergibt 400
  `errors.push.endpoint_and_keys_required`, ein nicht dekodierbarer Schlüssel
  400 `errors.push.invalid_key_encoding`.
- `consent` wird angenommen, aber nicht gelesen: Die Registrierung ist die
  Zustimmung.
- **Ein Abonnement gehört zu einem Profil.** Es wird für das Konto und das
  Profil des Sitzungstokens gespeichert, das es registriert hat, und erhält nur
  die Benachrichtigungen dieses Profils.
- **Der Endpoint ist der Schlüssel.** Wird ein Endpoint registriert, den der
  Server schon kennt, ersetzt er die frühere Zeile: neue Schlüssel, dazu Konto
  und Profil des neuen Aufrufs. Ein Gerät, das das Profil wechselt,
  registriert sich neu und erhält von da an die Benachrichtigungen des neuen
  Profils.
- Ein Konto darf 10 Abonnements pro Minute registrieren; darüber hinaus lautet
  die Antwort 429 `errors.push.too_many_registrations`.

## Auflisten und entfernen

| Route | Wirkung |
| --- | --- |
| `GET /api/v1/push/subscriptions` | Die Abonnements des Kontos, alle Profile eingeschlossen: `{"subscriptions": [{"endpoint": "...", "createdAt": "..."}]}`. |
| `DELETE /api/v1/push/web/unregister?endpoint=...` | Entfernt diesen Endpoint aus dem Konto. |
| `DELETE /api/v1/push/subscriptions?endpoint=...` | Dasselbe unter anderem Namen. |
| `GET /api/v1/push/consent` | `{"pushConsent": true}`, wenn das Konto mindestens ein Abonnement hat. |
| `PUT /api/v1/push/consent` | `{"consent": false}` entfernt alle Abonnements des Kontos; `{"consent": true}` ändert nichts. |
| `GET /api/v1/push/devices` | Veraltet, immer eine leere Liste. |

Ein fehlender `endpoint` ergibt 400 `errors.push.endpoint_required`.

## Was der Server sendet

**Wann.** Jede Benachrichtigung, die der Server für ein Profil speichert (die,
die `GET /api/v1/notifications` auflistet), geht sofort an jedes Abonnement
dieses Profils, eine Anfrage pro Endpoint. Es gibt keinen erneuten Versuch:
Eine fehlgeschlagene Zustellung wird protokolliert, und die Benachrichtigung
bleibt in der Liste der App.

**Wie.** Der Inhalt wird für das Abonnement verschlüsselt, wie RFC 8291 es
beschreibt, mit der Inhaltskodierung `aes128gcm` aus RFC 8188: Salt und der
einmalige öffentliche Schlüssel des Servers stehen im Body, nicht in Headern.
Jede Nachricht wird auf einen Datensatz von 4096 Byte aufgefüllt, egal wie
lang sie ist. Die Anfrage trägt einen VAPID-`Authorization`-Header (RFC 8292),
signiert mit dem Serverschlüssel; sein Subjekt ist `VAPID_SUBJECT`
(`mailto:admin@localhost`, sofern der Administrator nichts anderes setzt).
Der Server sendet `TTL: 0` und weder `Urgency` noch `Topic`: Ein Push-Dienst
darf eine Nachricht für ein Gerät verwerfen, das er gerade nicht erreicht.

**Der Inhalt.** Entschlüsselt ist er ein JSON-Objekt:

```json
{"title": "New Movie: Spring", "body": "..."}
```

`title` steht in der Sprache des Profils (hier der englische Titel eines neuen
Films); `body` ist die Nachricht der Benachrichtigung, der Text, den die
Liste der App zeigt. Der Absender kennt auch ein optionales Feld `data` (ein
Objekt aus Zeichenketten), aber keine Benachrichtigung setzt es heute, es
fehlt also: Ein Client darf sich nicht darauf verlassen und öffnet seine
Benachrichtigungsliste, wenn der Nutzer eine antippt.

**Was danach passiert.** Ein Endpoint, der mit 410 Gone antwortet, wird sofort
gelöscht und nie wieder versucht. Jeder andere Fehler (404, 413, 429, ein 5xx,
eine Zeitüberschreitung nach 30 Sekunden) wird protokolliert, und das
Abonnement bleibt.

**Nur öffentliche Endpoints.** Den Endpoint liefert der Client, deshalb löst
der Server seinen Host auf und verweigert die Verbindung zu einer privaten,
Loopback-, Link-Local-, gemeinsam genutzten (CGNAT), Multicast- oder
reservierten Adresse. Einen solchen Endpoint zu registrieren gelingt, aber es
wird ihm nie etwas zugestellt. Ein in `HTTPS_PROXY` / `HTTP_PROXY` gesetzter
Proxy wird verwendet, wenn der Administrator einen eingerichtet hat.

## Native Apps

Eine native App nimmt an Web Push teil wie ein Browser:

1. Nach der Anmeldung erzeugt sie für diese Installation ein P-256-Schlüsselpaar
   und ein 16-Byte-Authentifizierungsgeheimnis und behält den privaten
   Schlüssel auf dem Gerät.
2. Sie registriert ein Abonnement für das Gerät, mit dem öffentlichen
   Schlüssel als `p256dh` und dem Geheimnis als `auth`, und registriert sich
   nach einem Profilwechsel neu (das Abonnement folgt dem Profil, mit dem es
   zuletzt registriert wurde).
3. Bei der Abmeldung entfernt sie es (`DELETE /api/v1/push/web/unregister`).
4. Sie entschlüsselt jede Nachricht mit ihrem privaten Schlüssel und dem
   Geheimnis (RFC 8291, `aes128gcm`) und zeigt `title` und `body` an.

iOS und Android geben einer nativen App keinen eigenen Web-Push-Endpoint: Ihre
Push-Dienste sind APNs und FCM. Ein Relay verbindet beides. Der Endpoint, den
die App registriert, ist eine URL des Relays, die das Gerätetoken nennt; das
Relay empfängt die verschlüsselte Anfrage von Evey und leitet den Body
unverändert an APNs oder FCM weiter. Es hat nie den privaten Schlüssel des
Geräts und sieht daher nur Chiffretext und die Header. Weil Evey sich nur mit
öffentlichen Adressen verbindet, muss das Relay unter einer solchen erreichbar
sein.

Mastodon veröffentlicht zwei solche Relays:
[webpush-apn-relay](https://github.com/mastodon/webpush-apn-relay) für APNs und
[webpush-fcm-relay](https://github.com/mastodon/webpush-fcm-relay) für FCM. So
wie veröffentlicht erwarten beide die ältere Kodierung `aesgcm` mit ihren
Headern `Crypto-Key` und `Encryption`; Evey sendet `aes128gcm`, das keinen
davon hat. Laut README des APNs-Relays ist die Annahme von `aes128gcm` eine
Änderung von einer Zeile; das FCM-Relay verlangt die beiden Header. Ein Relay
für Evey muss `aes128gcm` annehmen, und die App muss es entschlüsseln. Jede
Nachricht ist aufgefüllt etwa 4 KB groß: Prüfen Sie, ob sie in die
Nutzlastgrenze des Dienstes passt, an den das Relay weiterleitet. Mit
`TTL: 0` verlangt ein Relay, das die TTL in ein Ablaufdatum umsetzt, von APNs
oder FCM: jetzt zustellen oder nie.

<!-- sources
routes and checks: proto/evey/v1/push.proto ; internal/adapters/driving/grpcapi/push_handler.go - RegisterWebPush, isBase64, UpdatePushConsent, GetPushConsent
register limit: cmd/evey/grpc.go - PushRegisterRL
keys: cmd/evey/wire_helpers.go - resolveVAPIDKeys ; cmd/evey/wire_services.go ; internal/config/config.go - VAPIDConfig
per profile, upsert on endpoint: internal/adapters/driven/postgres/push_subscription_repo.go - Upsert
fan-out, 410 prune: internal/app/notification/push.go - persistAndDispatch, sendPush
payload, encryption, public addresses: internal/adapters/driven/webpush/sender.go - Send ; internal/pkg/ssrf/dialer.go - SafeHTTPClient
web client: frontend/apps/web/src/lib/webpush.ts ; frontend/apps/web/public/sw.js
-->
