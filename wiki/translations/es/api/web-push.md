---
source_sha: 616d6311b5c8d1efda021d8505cd119747aef4318999b9b3e951cca2b7468bdf
reviewed: true
---
# Web Push

Evey envía las notificaciones de un perfil a los dispositivos suscritos a
ellas, con el protocolo estándar Web Push: un navegador se suscribe con su API
Push, una aplicación nativa a través de un relé
([Aplicaciones nativas](#native-apps)). El servidor no tiene otro canal de
envío: no incluye ningún cliente APNs ni FCM propio.

Cada llamada de abajo lleva el token de sesión (`Authorization: Bearer
<accessToken>`, ver [Escribir un cliente de reproducción](playback-client.md#1-sign-in)).
Las rutas están en [push.swagger.json](public/push.swagger.json).

## Obtener la clave del servidor

```http
GET /api/v1/push/vapid-key
Authorization: Bearer <accessToken>
```

```json
{"publicKey": "BNc..."}
```

`publicKey` es la clave pública VAPID del servidor: un punto P-256 sin
comprimir, en base64url sin relleno. Es la `applicationServerKey` que un
navegador pasa a `pushManager.subscribe`, y la clave con la que una
aplicación nativa comprueba la cabecera `Authorization` de un mensaje. El
servidor genera el par de claves en su primer arranque y lo guarda en su base
de datos, con la mitad privada cifrada; las variables de entorno
`VAPID_PUBLIC_KEY` y `VAPID_PRIVATE_KEY` las sustituyen (las dos o ninguna).
Una `publicKey` vacía significa que el servidor no tiene clave: no se
entregará nada. Un servidor de demostración rechaza la suscripción y no envía
nada.

## Suscribirse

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

La respuesta es `{"ok": true}`.

- `endpoint` es la URL a la que el servidor enviará; `keys.p256dh` es la
  clave pública P-256 del dispositivo y `keys.auth` su secreto de
  autenticación de 16 bytes, ambos en base64 (alfabeto estándar o URL, con o
  sin relleno). Un campo ausente responde 400
  `errors.push.endpoint_and_keys_required`, una clave que no se decodifica
  400 `errors.push.invalid_key_encoding`.
- `consent` se acepta pero no se lee: suscribirse es el consentimiento.
- `platform` indica dónde termina el endpoint cuando no es un navegador:
  `"apns"` para un relé hacia el servicio push de Apple
  ([Aplicaciones nativas](#native-apps)); vacío o `"web"` en otro caso.
  Cualquier otro valor responde 400 `errors.push.invalid_platform`. Registrar
  de nuevo el endpoint lo sustituye.
- **Una suscripción pertenece a un perfil.** Se guarda para la cuenta y el
  perfil del token de sesión que la registró, y solo recibe las notificaciones
  de ese perfil.
- **El endpoint es la clave.** Registrar un endpoint que el servidor ya conoce
  sustituye la fila anterior: claves nuevas, y la cuenta y el perfil de la
  nueva llamada. Un dispositivo que cambia de perfil se registra de nuevo y
  desde entonces recibe las notificaciones del nuevo perfil.
- Una cuenta puede registrar 10 suscripciones por minuto; por encima, la
  respuesta es 429 `errors.push.too_many_registrations`.

## Listar y eliminar

| Ruta | Qué hace |
| --- | --- |
| `GET /api/v1/push/subscriptions` | Las suscripciones de la cuenta, todos los perfiles incluidos: `{"subscriptions": [{"endpoint": "...", "createdAt": "..."}]}`. |
| `DELETE /api/v1/push/web/unregister?endpoint=...` | Quita ese endpoint de la cuenta. |
| `DELETE /api/v1/push/subscriptions?endpoint=...` | Lo mismo, con otro nombre. |
| `GET /api/v1/push/consent` | `{"pushConsent": true}` cuando la cuenta tiene al menos una suscripción. |
| `PUT /api/v1/push/consent` | `{"consent": false}` elimina todas las suscripciones de la cuenta; `{"consent": true}` no cambia nada. |
| `GET /api/v1/push/devices` | Obsoleta, siempre una lista vacía. |

Un `endpoint` ausente responde 400 `errors.push.endpoint_required`.

## Lo que envía el servidor

**Cuándo.** Cada notificación que el servidor registra para un perfil (las
que lista `GET /api/v1/notifications`) se envía enseguida a cada suscripción
de ese perfil, una petición por endpoint. No hay reintento: un envío que falla
queda en el registro y la notificación sigue en la lista de la aplicación.

**Cómo.** El contenido se cifra para la suscripción como describe la RFC 8291,
con la codificación `aes128gcm` de la RFC 8188: la sal y la clave pública de
un solo uso del servidor viajan en el cuerpo, no en cabeceras. Cada mensaje se
rellena hasta un registro, sea cual sea su longitud: 4096 bytes, o 2048 para
una suscripción registrada con `"platform": "apns"`; un texto demasiado
largo para el registro ve su `body` acortado. La petición
lleva una cabecera `Authorization` VAPID (RFC 8292) firmada con la clave del
servidor; su sujeto es `VAPID_SUBJECT` (`mailto:admin@localhost` salvo que
el administrador lo cambie). El servidor envía `TTL: 0` y ni `Urgency` ni
`Topic`: un servicio push puede descartar un mensaje para un dispositivo que
no alcanza en ese momento.

**El contenido.** Descifrado, es un objeto JSON:

```json
{"title": "New Movie: Spring", "body": "..."}
```

`title` está escrito en el idioma del perfil (aquí el título en inglés de una
película nueva); `body` es el mensaje de la notificación, el texto que
muestra la lista de la aplicación. El emisor conoce también un campo opcional
`data` (un objeto de cadenas), pero hoy ninguna notificación lo rellena, así
que no aparece: un cliente no debe depender de él, y abre su lista de
notificaciones cuando el usuario toca una.

**Después.** Un endpoint que responde 410 Gone se borra en el acto y no se
vuelve a intentar. Cualquier otro fallo (404, 413, 429, un 5xx, un tiempo
agotado a los 30 segundos) queda en el registro y la suscripción se conserva.

**Solo endpoints públicos.** El endpoint lo da el cliente, así que el servidor
resuelve su host y se niega a conectarse a una dirección privada, de bucle
local, de enlace local, compartida (CGNAT), multicast o reservada. Registrar
un endpoint así funciona, pero nunca se le entrega nada. Se usa un proxy
definido en `HTTPS_PROXY` / `HTTP_PROXY` cuando el administrador ha
configurado uno.

## Aplicaciones nativas

Una aplicación nativa participa en Web Push como un navegador:

1. Tras iniciar sesión, genera un par de claves P-256 y un secreto de
   autenticación de 16 bytes para esta instalación, y guarda la clave privada
   en el dispositivo.
2. Registra una suscripción para el dispositivo, con la clave pública como
   `p256dh` y el secreto como `auth`, y vuelve a registrarla tras un cambio
   de perfil (la suscripción sigue al último perfil con el que se registró).
3. Al cerrar sesión, la quita (`DELETE /api/v1/push/web/unregister`).
4. Descifra cada mensaje con su clave privada y el secreto (RFC 8291,
   `aes128gcm`) y muestra `title` y `body`.

Lo que cambia entre las dos plataformas es de dónde sale el endpoint.

**Android.** [UnifiedPush](https://unifiedpush.org/developers/intro/) da a una
aplicación un endpoint Web Push estándar: la aplicación se registra en un
distribuidor (una aplicación push que instala el usuario, o uno integrado en la
aplicación que pasa por FCM) y recibe una URL de endpoint, que registra tal
cual en Evey, sin `platform`. UnifiedPush exige la codificación `aes128gcm`
que envía Evey. Algunos distribuidores piden la clave VAPID del servidor al
registrarse: deles la `publicKey` de `GET /api/v1/push/vapid-key`.

**iOS.** Apple no da a una aplicación ningún endpoint Web Push, solo APNs, así
que un relé hace de puente: el endpoint que registra la aplicación es una URL
del relé que nombra el token del dispositivo, y el relé reenvía el cuerpo
cifrado a APNs dentro de una notificación que descifra una extensión de
servicio de notificaciones de la aplicación. El relé nunca tiene la clave
privada del dispositivo, así que solo ve texto cifrado y las cabeceras, y debe
ser accesible en una dirección pública. Registre ese endpoint con
`"platform": "apns"`: una carga APNs está limitada a 4 KB y el relé recodifica
el cuerpo para que quepa, así que el servidor rellena estos mensajes hasta un
registro de 2048 bytes en lugar de 4096. Un mensaje cuyo texto no cabría ve su
`body` acortado, terminado en «…». Un relé abierto de este tipo que acepta
`aes128gcm` es el
[fork de toot-relay en Codeberg](https://codeberg.org/juandjara/toot-relay):
sus endpoints se escriben `/relay-to/<environment>/<device-token>`, pone el
cuerpo, codificado en base85, en la clave `p` de la carga APNs, y convierte la
cabecera `TTL` en la caducidad de APNs, así que con `TTL: 0` APNs lo intenta
una vez y no guarda el mensaje para más tarde.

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
