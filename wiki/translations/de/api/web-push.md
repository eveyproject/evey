---
source_sha: 616d6311b5c8d1efda021d8505cd119747aef4318999b9b3e951cca2b7468bdf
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
- `platform` sagt, wo der Endpoint endet, wenn es kein Browser ist:
  `"apns"` für ein Relay zum Push-Dienst von Apple
  ([Native Apps](#native-apps)); sonst leer oder `"web"`. Jeder andere Wert
  ergibt 400 `errors.push.invalid_platform`. Eine erneute Registrierung des
  Endpoints ersetzt ihn.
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
Jede Nachricht wird auf einen Datensatz aufgefüllt, egal wie lang sie ist:
4096 Byte, oder 2048 für ein mit `"platform": "apns"` registriertes
Abonnement; bei einem Text, der zu lang für den Datensatz ist, wird `body`
gekürzt. Die Anfrage trägt einen VAPID-`Authorization`-Header (RFC 8292),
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

Was sich zwischen den beiden Plattformen unterscheidet, ist die Herkunft des
Endpoints.

**Android.** [UnifiedPush](https://unifiedpush.org/developers/intro/) gibt einer
App einen Standard-Web-Push-Endpoint: Die App meldet sich bei einem Distributor
an (einer Push-App, die der Nutzer installiert, oder einem in die App
eingebauten, der über FCM läuft) und erhält eine Endpoint-URL, die sie
unverändert bei Evey registriert, ohne `platform`. UnifiedPush verlangt die
Kodierung `aes128gcm`, die Evey sendet. Manche Distributoren verlangen bei der
Anmeldung den VAPID-Schlüssel des Servers: Geben Sie ihnen den `publicKey` aus
`GET /api/v1/push/vapid-key`.

**iOS.** Apple gibt einer App keinen Web-Push-Endpoint, nur APNs, daher
verbindet ein Relay beides: Der Endpoint, den die App registriert, ist eine URL
des Relays, die das Gerätetoken nennt, und das Relay leitet den verschlüsselten
Body in einer Benachrichtigung an APNs weiter, die eine Notification Service
Extension der App entschlüsselt. Das Relay hat nie den privaten Schlüssel des
Geräts, sieht also nur Chiffretext und die Header, und es muss unter einer
öffentlichen Adresse erreichbar sein. Registrieren Sie einen solchen Endpoint
mit `"platform": "apns"`: Eine APNs-Nutzlast ist auf 4 KB begrenzt, und das
Relay kodiert den Body neu, um ihn hineinzubringen, deshalb füllt der Server
diese Nachrichten auf einen Datensatz von 2048 statt 4096 Byte auf. Bei einer
Nachricht, deren Text nicht hineinpassen würde, wird `body` gekürzt und endet
mit „…". Ein offenes Relay dieser Art, das `aes128gcm` annimmt, ist der
[toot-relay-Fork auf Codeberg](https://codeberg.org/juandjara/toot-relay):
Seine Endpoints lauten `/relay-to/<environment>/<device-token>`, es legt den
Body base85-kodiert in den Schlüssel `p` der APNs-Nutzlast und setzt den
`TTL`-Header in das APNs-Ablaufdatum um, sodass APNs bei `TTL: 0` einmal
zustellt und die Nachricht nicht für später aufhebt.

<!-- sources
routes and checks: proto/evey/v1/push.proto ; internal/adapters/driving/grpcapi/push_handler.go - RegisterWebPush, isBase64, UpdatePushConsent, GetPushConsent
register limit: cmd/evey/grpc.go - PushRegisterRL
keys: cmd/evey/wire_helpers.go - resolveVAPIDKeys ; cmd/evey/wire_services.go ; internal/config/config.go - VAPIDConfig
per profile, upsert on endpoint: internal/adapters/driven/postgres/push_subscription_repo.go - Upsert
fan-out, 410 prune: internal/app/notification/push.go - persistAndDispatch, sendPush
payload, encryption, public addresses: internal/adapters/driven/webpush/sender.go - Send ; internal/pkg/ssrf/dialer.go - SafeHTTPClient
platform and record size: internal/domain/notification/model.go - ParsePushPlatform ; internal/adapters/driven/webpush/sender.go - recordSizeFor, fitPayload
web client: frontend/apps/web/src/lib/webpush.ts ; frontend/apps/web/public/sw.js
-->
