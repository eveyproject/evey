---
source_sha: 4ba2c3fd1d7a2aac23fd6325052fe6333c50e02fb0ae20364169cd1d3ebcadf0
reviewed: true
---
# Escribir un cliente de reproducción { #writing-a-playback-client }

Esta página es para quien escribe una aplicación que reproduce medios de un
servidor Evey sin leer el código del servidor: una aplicación de móvil o de
televisión, un cliente que habla con varios servidores, un script. Recorre una
reproducción en el orden en que ocurren las llamadas, enumera los errores que
un cliente debe tratar y luego el resto de lo que llama un cliente completo.

Dos grupos de archivos OpenAPI describen las llamadas:

- los archivos de la [API pública](public/README.md), generados a partir de
  las definiciones gRPC del servidor: el inicio de sesión, los perfiles, la
  biblioteca y la sesión de reproducción (`/api/v1/playback/...`);
- [streaming.swagger.json](public/streaming.swagger.json), escrito a mano,
  para las rutas que un reproductor carga directamente: la decisión de
  reproducción, el archivo, los manifiestos HLS y DASH y sus segmentos, los
  subtítulos, el trickplay, las imágenes, los segmentos de introducción y los
  controles por los que pasa un perfil infantil.

Ambos siguen la misma regla de estabilidad: una ruta o un parámetro nunca se
elimina ni se renombra en el sitio; se marca como obsoleto y se mantiene al
menos dos versiones del servidor
([ADR-0004](https://github.com/eveyproject/evey/blob/master/docs/adr/0004-proto-deprecation-strategy.md),
[ADR-0032](https://github.com/eveyproject/evey/blob/master/docs/adr/0032-streaming-routes-are-public-api.md)). Una prueba del
repositorio falla en cuanto el archivo escrito a mano deja de coincidir con
las rutas y los parámetros que lee el servidor.

## El recorrido { #the-walkthrough }

1. Inicia sesión, obtén un token de sesión y un token de renovación.
2. Elige el perfil: lista los perfiles de la cuenta, cambia con una
   renovación.
3. Busca en la biblioteca el medio que vas a reproducir.
4. Pregunta a `playback-info` qué se servirá a este dispositivo, con sus
   capacidades.
5. Emite un token de streaming para ese medio.
6. Abre la URL a la que apunta la decisión: el archivo (`/stream`) o el master
   HLS (`/hls/master.m3u8`).
7. Abre una sesión de reproducción e informa de la posición mientras se
   reproduce.
8. Informa de la última posición y detén la sesión.

Cada petición de abajo va a la dirección del servidor, por ejemplo
`https://media.example.com`. Los nombres de campos JSON van en camelCase en
las peticiones y respuestas de las rutas de la pasarela (`accessToken`,
`mediaItemId`); la respuesta de `playback-info` va en snake_case
(`play_method`), como dice la especificación.

## 1. Iniciar sesión { #1-sign-in }

```http
POST /api/v1/auth/login
Content-Type: application/json
X-Persistent-Session: true

{"username": "alice", "password": "..."}
```

La respuesta lleva `accessToken` (el token de sesión), `refreshToken` y `user`
(con `user.id`). Envía el token de sesión en cada llamada como
`Authorization: Bearer <accessToken>`.

El token de sesión dura poco (15 minutos, salvo que el administrador haya
cambiado `EVEY_JWT_ACCESS_TTL`). Antes de que caduque, o ante un 401, pide un
par nuevo:

```http
POST /api/v1/auth/refresh
Content-Type: application/json
X-Persistent-Session: true

{"refreshToken": "..."}
```

El token de renovación rota: guarda el que devuelve cada respuesta y olvida el
anterior. `X-Persistent-Session: true` pide el token de renovación de larga
duración que conserva una aplicación de dispositivo (180 días, salvo que se
cambie `EVEY_JWT_REFRESH_LONG_TTL`); sin esa cabecera dura 7 días. Una
televisión sin teclado puede iniciar sesión con Quick Connect
(`/api/v1/auth/quick-connect/...` en `user.swagger.json`).

Un token de sesión es un JWT. Su contenido dice para qué perfil actúa
(`profile_id`) y cuándo caduca (`exp`); un cliente puede leerlos, pero nunca tiene por qué hacerlo.

## 2. Elegir el perfil { #2-pick-the-profile }

El inicio de sesión activa el perfil predeterminado de la cuenta. Lista los
perfiles para ofrecer una elección:

```http
GET /api/v1/users/{userId}/profiles
Authorization: Bearer <accessToken>
```

Cada perfil dice si es infantil (`isKids`) y si tiene PIN (`hasPin`). Para
cambiar, renueva con el id del perfil:

```http
POST /api/v1/auth/refresh
Content-Type: application/json

{"refreshToken": "...", "profileId": "prf-..."}
```

El nuevo token de sesión actúa para ese perfil: lo que lista la biblioteca, lo
que se puede reproducir y dónde se guarda el progreso dependen de él.

**Salir de un perfil restringido pide un PIN.** Pasar de un perfil infantil
(o de un perfil con control parental y PIN) a otro menos restringido se
rechaza con 403 y el mensaje *Parental PIN required to switch to this profile*
mientras la petición no lleve una prueba. Pide el PIN del perfil de destino y
luego:

```http
POST /api/v1/profiles/{targetProfileId}/parental/verify-pin
Authorization: Bearer <accessToken>
Content-Type: application/json

{"pin": "1234"}
```

La respuesta es `{"valid": false}`, o `{"valid": true, "pinToken": "..."}`.
Repite la renovación con `"pinToken": "..."` junto a `profileId`. La prueba
dura poco: úsala enseguida. Los PIN erróneos se limitan por perfil; pasado el
límite, la respuesta es 429 `errors.auth.too_many_attempts`. Pasar a un perfil
infantil no pide PIN.

Pasar a un perfil restringido también revoca los tokens de streaming emitidos
antes: una URL entregada a un reproductor con el perfil anterior deja de
funcionar. Emite otros nuevos (paso 5).

**Horarios.** Un perfil infantil puede tener horarios. Cambiar a él funciona a
cualquier hora; fuera de su horario, las llamadas hechas para él responden
entonces 403 con este cuerpo (`message` va traducido al idioma del perfil en
las rutas de la pasarela), y las rutas de reproducción añaden la cabecera
`X-Evey-Error: profile_closed`. Guíate por `reason: PROFILE_CLOSED`, presente
en ambos casos:

```json
{
  "code": 7,
  "message": "errors.profile.closed",
  "details": [{
    "@type": "type.googleapis.com/google.rpc.ErrorInfo",
    "reason": "PROFILE_CLOSED",
    "domain": "evey",
    "metadata": {"profile_id": "prf-...", "next_open": "2026-01-01T17:00:00Z"}
  }]
}
```

Algunas llamadas siguen respondiendo mientras el perfil está cerrado: la
renovación (para cambiar a otro perfil), el cierre de sesión, el usuario
actual (`GET /api/v1/users/me`) y la lista de perfiles, los avatares,
`verify-pin`, `GET /api/v1/profiles/{id}/schedule` (el horario,
`access.open`, `access.nextOpen`) y
`POST /api/v1/profiles/{id}/schedule/unlock` con `{"pin": "..."}` (cualquier
PIN de un perfil adulto de la cuenta lo abre hasta que empieza la siguiente
franja de su horario). Así un cliente puede mostrar cuándo vuelve a abrir el
perfil, dejar que un adulto lo abra o volver a la elección de perfil. Una
respuesta que se está escribiendo cuando termina el horario (una película
leída como un único rango largo) se corta en ese momento.

## 3. Encontrar el medio { #3-find-the-media-item }

Las llamadas de biblioteca están en `library.swagger.json`. Las que necesita
un reproductor:

- `GET /api/v1/libraries`: las bibliotecas (`libraries[].id`, `type`
  `LIBRARY_TYPE_MOVIES` o `LIBRARY_TYPE_SHOWS` para vídeo);
- `GET /api/v1/media?libraryId=...&type=MEDIA_ITEM_TYPE_MOVIE`: las películas
  de una biblioteca (`items[]`); `type=MEDIA_ITEM_TYPE_SERIES` para las series;
- `GET /api/v1/media?parentId=<id de la serie>`: sus temporadas
  (`MEDIA_ITEM_TYPE_SEASON`), y `parentId=<id de la temporada>`: sus episodios
  (`MEDIA_ITEM_TYPE_EPISODE`).

Sin `type` ni `parentId`, la lista mezcla toda clase de elementos. Un
elemento reproducible es una película o un episodio; su `id` es el id de medio
que usan los pasos siguientes.

`GET /api/v1/media/{id}` devuelve el elemento con sus `streams`. Un cliente
que ofrece elegir pista de audio o de subtítulos las numera **dentro de su
tipo**, en el orden en que el elemento las lista, desde 0: el primer flujo de
audio es la pista de audio 0, sea cual sea su `index` en el archivo. Es la
numeración de `audioTrack`, `subtitleTrack` y `/subtitle/{track}` más abajo.

## 4. Preguntar qué se servirá { #4-ask-what-will-be-served }

```http
GET /api/v1/media/{id}/playback-info?videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
Authorization: Bearer <accessToken>
```

Los parámetros describen el dispositivo. Si falta alguno, se usa lo que
reproduce un navegador corriente, que rara vez es lo que quiere una aplicación
nativa: decláralos.

| Parámetro | Significado |
| --- | --- |
| `videoCodecs` | Códecs de vídeo que acepta el decodificador: `h264`, `hevc`, `vp9`, `av1`. |
| `audioCodecs` | Códecs de audio que decodifica el dispositivo: `aac`, `mp3`, `opus`, `flac`, `ac3`, `eac3`, `dts`, `truehd`. |
| `containers` | Contenedores que el reproductor abre como archivo. Un archivo Matroska solo se entrega tal cual a un cliente que declara `mkv`. |
| `pixelFormats` | Formatos de píxel que aceptan los decodificadores (`yuv420p`, `yuv420p10`, `hevc:yuv420p10`). |
| `hdr` | `1` cuando la pantalla muestra HDR10 o HLG; si no, una fuente HDR se convierte a SDR. |
| `dv` | `1` cuando la pantalla también muestra Dolby Vision y el dispositivo reproduce un flujo de perfil 8. Solo se lee junto a `hdr`: una pista de perfil 7 de dos capas se sirve entonces convertida al perfil 8.1, en lugar de solo su capa base HDR10. |
| `maxAudioChannels` | Canales de la salida de audio (2 para una televisión estéreo). |
| `maxHeight`, `maxWidth` | Límite del decodificador, o la calidad que eligió el espectador. |
| `maxH264Level`, `maxH264Height` | Límites del decodificador H.264 cuando son más bajos que el resto. |
| `maxBitrate` | Un límite que se pone el propio cliente, en kbit/s. |
| `networkType` | `cellular` aplica el límite móvil del perfil. |
| `fmp4AudioPassthrough` | `mp3` cuando el reproductor acepta MP3 dentro de MP4 fragmentado. |
| `audioTrack` | La pista de audio que se reproduce. Si falta: la que eligen los idiomas del perfil. |
| `subtitleTrack` | La pista de subtítulos activada. Solo un subtítulo de imagen cambia la decisión: se incrusta en la imagen. |

La respuesta:

```json
{
  "play_method": "direct_stream",
  "video_decision": "copy",
  "audio_decision": "copy",
  "subtitle_decision": "external",
  "transcode_reasons": ["container_incompatible"]
}
```

`play_method` decide la URL del paso 6: `direct_play` significa que el
dispositivo lee el archivo tal cual, abre `/stream`; cualquier otro valor
(`direct_stream`, `transcode`) significa que el servidor construye el flujo,
abre el master HLS.

Lo que pasa con la imagen y el sonido está en `video_decision` y
`audio_decision`: `copy` (la pista se envía tal como está en el archivo,
reempaquetada en segmentos) o `transcode` (recodificada; `video_codec`,
`audio_codec`, `max_height`, `max_audio_channels` dicen a qué).
`play_method: transcode` puede venir con dos decisiones `copy`: el motivo es
entonces el archivo, no las pistas, por ejemplo `sibling_audio_undecodable`
(otra pista de audio del archivo es una que el dispositivo no decodifica, así
que el archivo no se entrega entero). `transcode_reasons` explica la elección,
para mostrarla o para los registros; pueden aparecer motivos nuevos. La
decisión es la que toma el master: con los mismos parámetros, el master sirve
lo que describe esta respuesta. Cómo llega a ella el servidor se explica en
[Cómo se decide la reproducción](../playback/how-playback-is-decided.md).

## 5. Emitir un token de streaming { #5-mint-a-stream-token }

Un reproductor carga él mismo las URL del medio, a menudo sin poder añadir una
cabecera. Dale un token de streaming en vez del token de sesión:

```http
POST /api/v1/media/{id}/stream-token?purpose=native
Authorization: Bearer <accessToken>
```

```json
{"token": "1dd3966e-...", "mediaId": "..."}
```

El token abre las rutas de reproducción de este medio, para este perfil, y
nada más. Su duración es deslizante: cada petición hecha con él la renueva.
`purpose=native` le da la duración más larga que necesita un reproductor
nativo para aguantar una pausa larga; sin ello, el token dura unos minutos
entre dos peticiones, lo que va bien a un reproductor que carga sin parar. Un
token de sesión en una URL (`?token=<JWT>`) se rechaza en las rutas de
reproducción: solo un token de streaming puede viajar en la URL.

El token de streaming funciona de tres maneras: `?token=` en la URL,
`Authorization: Bearer <token de streaming>`, o la cookie `evey_hls` que el
servidor pone en las respuestas HLS de ese medio.

## 6. Abrir el flujo { #6-open-the-stream }

**Reproducción directa:**

```
GET /api/v1/media/{id}/stream?token=<token de streaming>
```

El archivo tal como está en el disco, con rangos de bytes
(`Range: bytes=0-` responde 206). Ábrelo solo con `direct_play`: con cualquier
otro método, el dispositivo no puede leer este archivo.

**HLS** (`direct_stream` y `transcode`), con los mismos parámetros de
capacidades que en el paso 4:

```
GET /api/v1/media/{id}/hls/master.m3u8?token=<token de streaming>&videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
```

Entrega esta URL al reproductor (AVPlayer, ExoPlayer/Media3, hls.js). Todo lo
que referencia el master (listas de variantes, renditions de audio, renditions
de subtítulos, segmentos, claves) es una URI relativa que ya lleva lo que
necesita el servidor, token incluido: resuélvela respecto a la URL del master
y pídela tal cual, nunca la reconstruyas. Los segmentos son MP4 fragmentado
(CMAF). Cada pista de audio del medio es una rendition de audio del master
(`EXT-X-MEDIA TYPE=AUDIO`, con su idioma), cada subtítulo de texto una
rendition WebVTT (`TYPE=SUBTITLES`, `X-EVEY-TRACK` = su número de pista de
subtítulos): un reproductor las cambia sin un master nuevo. `audioTrack` solo
elige la predeterminada.

**DASH:** la misma ruta con `manifest.mpd` en lugar de `master.m3u8` devuelve
un MPD sobre los mismos segmentos. Las URI de subtítulos del MPD no llevan el
token: un reproductor DASH debe conservar la cookie `evey_hls` que pone la
respuesta del manifiesto, o enviar el token de streaming como
`Authorization: Bearer`.

Parámetros opcionales del master: `startSec` (dónde empezará la reproducción,
para que el servidor prepare primero esos segmentos; el manifiesto sigue
empezando en 0 y el reproductor salta), `screenHeight` (ninguna rendition más
alta que la pantalla), `audioOffsetMs` (un retraso del sonido pedido por el
espectador, positivo = más tarde), `gapless=1` en un episodio (un master que
encadena los episodios siguientes cuando el servidor puede). La
especificación lista los parámetros que el servidor escribe en las URI que
entrega (`fp`, `vd`, `src`, ...): un cliente nunca los pone.

**Subtítulos fuera de HLS.** Para la reproducción directa, obtén una pista de
texto en WebVTT:

```
GET /api/v1/media/{id}/subtitle/{track}?token=<token de streaming>
```

`{track}` es el número de pista de subtítulos. Una pista de imagen (PGS,
VobSub, DVB) responde en `application/vnd.evey.pgs`, imágenes decodificadas en
un contenedor propio de Evey cuyo formato no forma parte de esta API; en su
lugar, un cliente envía `subtitleTrack` a `playback-info` y al master, y
reproduce el flujo HLS en el que el servidor dibuja el subtítulo.

**Alrededor del reproductor**, todas con el mismo token:

| Ruta | Para qué |
| --- | --- |
| `GET /api/v1/media/{id}/segments` | Los tramos de introducción, resumen, créditos y avance (`startMs`, `endMs`) para un botón de saltar; `introAutoSkip` dice si el servidor pide a los clientes que salten por su cuenta. |
| `GET /api/v1/media/{id}/chapters` | Títulos y tiempos de los capítulos. |
| `GET /api/v1/media/{id}/trickplay` | Miniaturas de la barra de progreso: un índice WebVTT cuyas entradas apuntan a mosaicos de imágenes compuestas (`...#xywh=x,y,w,h`), URL listas para cargar. Vacío mientras no haya. |
| `GET /api/v1/media/{id}/artwork/{artType}` | `poster`, `backdrop`, `logo`, `thumb`, `still`. Público, sin token. `?w=` pide un ancho (WebP cuando la cabecera Accept lo nombra). |

## 7. Abrir la sesión, informar del progreso { #7-open-the-session-report-progress }

La sesión de reproducción es lo que el servidor cuenta como «viendo»: guarda
la posición para continuar, el historial, los límites de flujos de la cuenta y
el panel de reproducciones en curso del administrador.

```http
POST /api/v1/playback/start
Authorization: Bearer <accessToken>
Content-Type: application/json

{"mediaItemId": "...", "deviceName": "Living room TV", "clientName": "My Player"}
```

La respuesta es la sesión; guarda su `id`. `deviceName` y `clientName` son lo
que ve el administrador; los campos `playMethod` y `deviceId` de la petición
no se guardan hoy. Después, mientras se reproduce, cada pocos segundos y al
pausar, reanudar y saltar:

```http
POST /api/v1/playback/progress
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-...", "positionMs": 754000, "isPaused": false}
```

Cada informe con una posición mayor que 0 la guarda en pocos segundos (el
servidor agrupa las escrituras): `GET /api/v1/playback/{mediaItemId}/progress`
la vuelve a leer (`positionMs`, `durationMs`, `percentComplete`, `played`).
Empieza la siguiente reproducción en esa posición con `startSec` y un salto.
Un elemento de menos de 5 minutos no guarda posición para continuar, y una
posición más allá del 90 % de la duración marca el elemento como visto
(`played: true`).

`GET /api/v1/playback/resume` es la lista «Seguir viendo»:
`{"items": [...], "progress": [...]}`, los medios y sus posiciones. Un
elemento aparece en ella en cuanto su posición guardada llega a 3 minutos, y
sale cuando está visto; por debajo de 3 minutos, la posición se guarda para el
propio elemento, pero la lista no lo ofrece.

`start` rechaza con `RESOURCE_EXHAUSTED` (HTTP 429)
`errors.playback.max_streams_reached` o `errors.playback.max_devices_reached`
cuando la cuenta o el perfil ha llegado a su límite. Una sesión que deja de
informar la termina el servidor al cabo de un rato: un reproductor que se
colgó no ocupa un hueco de flujo.

## 8. Detener { #8-stop }

Envía la última posición como un informe de progreso y luego detén la sesión:

```http
POST /api/v1/playback/stop
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-..."}
```

`stop` termina la sesión; no guarda posición. El campo `positionMs` de su
petición no se lee hoy: la posición que se guarda es la última informada.

## Errores { #errors }

| Estado | Cuándo | Qué hacer |
| --- | --- | --- |
| 401 | Sin credencial, un token de sesión caducado, un token de streaming desconocido o caducado, un token de sesión en una URL de reproducción. | Renovar la sesión, o emitir un token de streaming nuevo, y volver a intentarlo. |
| 403 `X-Evey-Error: profile_closed` | Un perfil infantil fuera de su horario. | Mostrar `next_open`; ofrecer la elección de perfil o que un adulto lo abra. |
| 403 otro | Un token de streaming usado con otro medio, un perfil de otra cuenta. | Emitir un token para este medio. |
| 404 | No existe el elemento, o este perfil no puede verlo (sin acceso a la biblioteca, control parental). El servidor responde igual en los tres casos a propósito. | No reintentar. |
| 410 `X-Evey-Error: stale_rendition` | Una rendition transcodificada (`stream_N.m3u8` y sus segmentos) cuya reproducción se rehízo desde que se leyó el master: un ajuste cambió en el servidor, o los parámetros de la URL ya no describen la misma reproducción. | Volver a pedir `playback-info` y el master, y recargar el reproductor en la posición actual. |
| 410 sin `X-Evey-Error` | Una lista o un segmento de una rendition copiada (`od_...`) cuyo archivo se sustituyó en el disco desde que se leyó el master (su parámetro `src` ya no nombra el archivo del disco). | Lo mismo: cualquier 410 en una URL HLS o DASH significa reconstruir desde `playback-info`. |
| 503 con `X-Evey-Error` | El servidor no puede servir ahora. `too_many_streams`, `calibrating`, `file_not_ready`, `cache_full`: reintentar tras `Retry-After` segundos. `file_needs_remux`, `source_too_heavy`: reintentar no sirve (el primero necesita que el administrador remuxe el archivo, el segundo un dispositivo que lea la fuente tal cual). | Elegir el mensaje según el código; el `message` del cuerpo es inglés técnico. |
| 503 sin `X-Evey-Error` | El límite de peticiones de reproducción. | Reintentar tras `Retry-After`. |

En las rutas de reproducción, los cuerpos de error son JSON
(`{"message": "..."}`) enviados con `Content-Type: text/plain`: lee el cuerpo
diga lo que diga el tipo, y guíate por el estado y `X-Evey-Error`. Las rutas
de la pasarela (inicio de sesión, perfiles, biblioteca, sesión de
reproducción) devuelven los errores con la forma de un estado gRPC,
`{"code": ..., "message": ..., "details": [...]}`, con `message` traducido al
idioma del perfil.

## Un ejemplo completo { #a-complete-example }

Una sesión de shell con `curl` y `jq`, del inicio de sesión a la parada.
Reproduce la primera película de la primera biblioteca en un dispositivo que
decodifica H.264 y AAC y abre archivos MP4.

```sh
SERVER=https://media.example.com

# 1. Iniciar sesión
LOGIN=$(curl -s -X POST "$SERVER/api/v1/auth/login" \
  -H 'Content-Type: application/json' -H 'X-Persistent-Session: true' \
  -d '{"username":"alice","password":"secret"}')
ACCESS=$(echo "$LOGIN" | jq -r .accessToken)
REFRESH=$(echo "$LOGIN" | jq -r .refreshToken)
USER_ID=$(echo "$LOGIN" | jq -r .user.id)
AUTH="Authorization: Bearer $ACCESS"

# 2. Perfiles (el predeterminado ya está activo)
curl -s "$SERVER/api/v1/users/$USER_ID/profiles" -H "$AUTH" | jq '.profiles[] | {id, name, isKids, hasPin}'

# 3. Una película
LIB=$(curl -s "$SERVER/api/v1/libraries" -H "$AUTH" | jq -r '.libraries[0].id')
MEDIA=$(curl -s "$SERVER/api/v1/media?libraryId=$LIB&type=MEDIA_ITEM_TYPE_MOVIE" -H "$AUTH" | jq -r '.items[0].id')

# 4. La decisión para este dispositivo
CAPS='videoCodecs=h264&audioCodecs=aac&containers=mp4&maxAudioChannels=2'
INFO=$(curl -s "$SERVER/api/v1/media/$MEDIA/playback-info?$CAPS" -H "$AUTH")
METHOD=$(echo "$INFO" | jq -r .play_method)

# 5. Un token de streaming
TOKEN=$(curl -s -X POST "$SERVER/api/v1/media/$MEDIA/stream-token?purpose=native" -H "$AUTH" | jq -r .token)

# 6. La URL que se entrega al reproductor
if [ "$METHOD" = direct_play ]; then
  URL="$SERVER/api/v1/media/$MEDIA/stream?token=$TOKEN"
else
  URL="$SERVER/api/v1/media/$MEDIA/hls/master.m3u8?token=$TOKEN&$CAPS"
fi
echo "$URL"

# 7. Sesión y progreso
SESSION=$(curl -s -X POST "$SERVER/api/v1/playback/start" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"mediaItemId\":\"$MEDIA\",\"deviceName\":\"Shell\",\"clientName\":\"example\"}" | jq -r .id)
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":60000,\"isPaused\":false}"

# 8. Última posición y parada
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":90000,\"isPaused\":true}"
curl -s -X POST "$SERVER/api/v1/playback/stop" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\"}"

# El servidor guardó la posición (escrita en pocos segundos)
sleep 6
curl -s "$SERVER/api/v1/playback/$MEDIA/progress" -H "$AUTH" | jq '{positionMs, durationMs}'
```

## El resto de un cliente completo { #the-rest-of-a-complete-client }

El recorrido reproduce un título. Una aplicación de uso diario también inicia
sesión sin teclado, llena una pantalla de inicio, lleva el estado de
visionado, descarga para ver sin conexión, reproduce música y fotos, y habla
con los demás dispositivos de la cuenta. Las rutas generadas a partir de las
definiciones gRPC se describen en los archivos de la
[API pública](public/README.md); las escritas a mano se describen aquí, porque
ningún archivo OpenAPI las cubre.

### Iniciar sesión sin contraseña { #signing-in-without-a-password }

**Quick Connect** empareja una televisión con un dispositivo que ya tiene la
sesión iniciada:

1. La televisión llama a `POST /api/v1/auth/quick-connect/initiate?secretAware=true`
   (un parámetro de consulta, no un cuerpo; añadir `X-Persistent-Session: true`
   para una sesión larga). La respuesta trae `code`, `secret` y `expiresAt`,
   dos minutos después. Muestra los seis últimos caracteres de `code`, en
   mayúsculas.
2. En el dispositivo con sesión, el usuario los escribe:
   `POST /api/v1/auth/quick-connect/authorize` con `{"code": "K7Q2MX"}`. Un
   perfil infantil, o con control parental, se rechaza (403
   `errors.auth.profiles_need_non_kids`); un código desconocido o caducado
   responde 404 `errors.user.invalid_expired_code`.
3. La televisión recoge sus tokens enviando el secreto en la cabecera
   `X-Quick-Connect-Secret` (o `?secret=`): o bien consulta
   `GET /api/v1/auth/quick-connect/{code}`, que responde `{"authorized": false}`
   hasta la aprobación y luego una sola vez
   `{"authorized": true, "auth": {"accessToken": "...", "refreshToken": "..."}}`;
   o bien abre el flujo de eventos `GET /api/v1/auth/quick-connect/{code}/events`,
   que envía una línea `data:`, `{"event": "authorized", "accessToken": ...,
   "refreshToken": ...}`, `{"event": "expired"}` o `{"event": "error"}`.

La nueva sesión actúa con el perfil predeterminado de la cuenta. Cerrar sesión
es `POST /api/v1/auth/logout` con `{"refreshToken": "..."}`, que termina la
sesión de ese dispositivo; `GET /api/v1/users/me` devuelve el usuario
conectado.

### La pantalla de inicio { #the-home-screen }

`GET /api/v1/feeds/config` lista las filas que muestra el perfil, con
`feedType`, `enabled`, `displayOrder` y `maxItems` (los valores por defecto
del administrador combinados con las elecciones del perfil). Varias filas
tienen una ruta propia bajo `/api/v1/feeds/` (`recently-added`,
`recommended`, `similar/{mediaItemId}`, `resume-playback`, `next-episode`),
que responde `{"items": [...]}`; las demás (`most_popular`, `collections`,
`library:<id>`, `plugin:<id>`) no la tienen ahí. La fila «seguir viendo» de
las aplicaciones oficiales es `GET /api/v1/playback/resume`
([paso 7](#7-open-the-session-report-progress)), que también lleva el
siguiente episodio de una serie en curso; `GET /api/v1/playback/next-up` está
retirada y responde una lista vacía. El botón Reproducir de una serie pide
`GET /api/v1/playback/series/{seriesId}/play-target`: el último episodio
reproducido si no está terminado, si no el siguiente, si no el primero.

### Explorar y estado de visionado { #browsing-and-watch-state }

Todo está en los archivos OpenAPI: la búsqueda (`GET /api/v1/media/search`),
los filtros (`GET /api/v1/media/filter`, con `/libraries/{id}/filter-facets` y
`/libraries/{id}/genres` para los valores que contiene una biblioteca), una
serie con sus temporadas (`GET /api/v1/media/{id}/series-aggregate`), las
personas, las colecciones, los favoritos, el pulgar arriba o abajo
(`/media/{id}/rate`), las listas de reproducción y las peticiones de medios. El
estado de visionado: `POST /api/v1/playback/{mediaItemId}/watched` y
`/unwatched`, el historial en `GET /api/v1/playback/history`, y
`DELETE /api/v1/playback/history`, que borra todo el progreso del perfil.
`GET /api/v1/playback-settings` da la duración de los botones de salto que
eligió el administrador (`skipForwardSeconds`, `skipBackwardSeconds`).

### Subtítulos de un proveedor { #subtitles-from-a-provider }

Un espectador puede buscar un subtítulo en el proveedor de subtítulos del
servidor y añadirlo a un título, para todos los que lo vean:

- `GET /api/v1/media/{id}/subtitles/search?language=fr`:
  `{"results": [{"fileId", "fileName", "language", "format", "rating"}]}`;
- `POST /api/v1/media/{id}/subtitles/download` con
  `{"fileId": 123, "language": "fr", "format": "srt"}`: 201 con el subtítulo
  guardado;
- `GET /api/v1/media/{id}/subtitles`: los subtítulos añadidos así.

Quitar uno (`DELETE /api/v1/media/{id}/subtitles/{subtitleId}`) queda para el
administrador.

### Descargas sin conexión { #offline-downloads }

Cada ruta de abajo lleva el token de flujo del título (paso 5) y rechaza el
token de un invitado de visionado compartido.

- **El archivo tal cual:** `GET /api/v1/media/{id}/download?token=...`, con
  rangos de bytes.
- **Una copia cuyo audio el dispositivo puede reproducir** (vídeo y
  subtítulos copiados, audio recodificado a AAC estéreo):
  `POST /api/v1/media/{id}/compat-download?renderable=aac,mp3` la inicia y
  responde `{"status", "error", "permille"}`. `status` es `unnecessary` (el
  archivo ya tiene una pista de audio entre `renderable`), `preparing` (202),
  `ready`, `failed` o `absent`. Consultar
  `GET /api/v1/media/{id}/compat-download/status` y luego descargar
  `GET /api/v1/media/{id}/compat-download` (409 con el estado mientras no está
  lista).
- **Una copia 720p más ligera, en tramos:**
  `GET /api/v1/media/{id}/reduced-download/plan` dice, sin iniciar nada, si
  merece la pena una copia (`available`), si el servidor la recomienda
  (`offer`), sus `estimatedBytes` y su número de tramos `slices` de
  `sliceSec` segundos. `POST /api/v1/media/{id}/reduced-download` la inicia;
  el estado añade `slicesReady`, `slices` y `durationMs`, y `status` también
  puede ser `interrupted` (repetir el POST para reanudar). Pedir
  `GET .../reduced-download/slice/{n}` en orden: 409 significa aún no
  producido, 410 ya liberado, y pedir el tramo n libera los anteriores. Los
  tramos son archivos Matroska que se unen en orden en el dispositivo; la
  duración del archivo unido debe fijarse en `durationMs`.
  `DELETE .../reduced-download` libera el servidor al terminar.

Estas dos copias solo existen en un servidor capaz de producirlas; si no, las
rutas responden 404, que significa «no ofrecer». Las colecciones, listas,
pistas y álbumes se descargan con un token propio:
`POST /api/v1/download-token/{id}` devuelve `{"token": "..."}`, válido solo
para ese id, y luego `GET /api/v1/collections/{id}/download?token=...` (o
`/playlists/{id}/download`, `/music/tracks/{id}/download`,
`/music/albums/download?libraryId=...&albumId=...`, con el token emitido para
el `albumId`).

### Música y fotos { #music-and-photos }

Las listas están en `music.swagger.json` y `photo.swagger.json`. Una pista se
reproduce como archivo, con rangos de bytes:
`GET /api/v1/music/tracks/{id}/stream`. Como los reproductores de audio y las
vistas de imagen a menudo no pueden poner cabeceras, algunas rutas aceptan el
token de sesión como `?token=`, solo en GET: el flujo de la pista, la
carátula de la pista y del álbum, `GET /api/v1/photos/{id}/serve` (`?w=` para
un ancho, `?fmt=webp`), el avatar del perfil, las imágenes del título y
`GET /api/v1/media/{id}/snapshot`. Todas las demás rutas rechazan un token de
sesión en la URL.

`POST /api/v1/music/tracks/{id}/played` cuenta una escucha para el perfil.
Mientras suena una pista, `POST /api/v1/music/nowplaying` cada diez segundos
más o menos, con `{"sessionId", "trackId", "deviceName", "positionMs",
"isPaused"}` (y `"stopped": true` al final), la muestra en el panel «En
reproducción» del administrador; el `remoteCommand` de la respuesta (`pause`,
`stop`, ...) es una orden de ese panel.
`GET /api/v1/music/nowplaying/{sessionId}/command` espera una hasta 25
segundos.

### Perfiles { #profiles }

Los perfiles se crean, editan y borran con `user.swagger.json`. El avatar se
sube como `multipart/form-data`, campo `avatar`, una imagen de 5 MB como
máximo: `POST /api/v1/profiles/{profileId}/avatar`. Los ajustes parentales de
un perfil están en `GET` y `PUT /api/v1/profiles/{id}/parental`, sus horarios
en `PUT /api/v1/profiles/{id}/schedule`.

### Notificaciones { #notifications }

La lista de la aplicación, su número de no leídas y los ajustes por perfil
están en `notification.swagger.json`. El servidor no las emite en directo:
consultar `GET /api/v1/notifications/unread-count`. Para recibir avisos con la
aplicación cerrada, suscribir el dispositivo a [Web Push](web-push.md).

### Ver juntos { #watch-together }

Una sala se crea y se une con `syncplay.swagger.json`
(`POST /api/v1/syncplay/rooms`, `POST /api/v1/syncplay/join` con el código de
la sala). Alguien sin cuenta se une con `POST /api/v1/syncplay/join-code` y
`{"code": "..."}`, que responde `{"token", "roomId", "mediaId", "mediaType",
"code"}`: `token` es un token de flujo solo para ese título, solo para salas de
vídeo (409 para una sala de música), que no puede descargar.

La reproducción se mantiene sincronizada por un WebSocket,
`/api/v1/syncplay/rooms/{roomId}/ws`. El token va en `Authorization: Bearer`
o, donde un WebSocket no puede poner cabeceras, como subprotocolo
`Bearer.<token>`: el token de sesión de un miembro que se unió a la sala, o el
token del invitado. Los mensajes son JSON, de 8 KiB como máximo.

- El servidor envía primero `{"type": "state", "playing", "positionMs"}` (la
  posición en directo), luego `member_joined`, `member_left`, `host_changed`
  y los comandos de los demás.
- `play`, `pause` y `seek` (con `positionMs`) solo se obedecen si vienen del
  anfitrión. Cualquier miembro puede enviar `resync` con su posición, que pone
  ahí a toda la sala, reproduciendo, o `catch_up`, que responde `state` solo
  a quien lo pide. `next`, `prev` y `setIndex` (`trackIndex`) mueven la cola
  de una sala de música, desde el anfitrión.
- Enviar `{"type": "ping"}` con regularidad: un cliente que hace ping se corta
  tras 90 segundos de silencio, uno que nunca lo hace tras 5 minutos.

### Control remoto entre dispositivos { #remote-control-between-devices }

Cada aplicación de la cuenta puede mantener un WebSocket en
`/api/v1/devices/ws` (mismas reglas de token) para recibir comandos de los
demás dispositivos de la cuenta. Su primera trama, en los 10 primeros
segundos:

```json
{"type": "register", "deviceId": "a stable id per install", "name": "Living room TV", "deviceType": "tv"}
```

`deviceType` es `tv`, `mobile` o `web`; `"listenOnly": true` registra un
dispositivo que oye los cambios de ajustes pero nunca se ofrece como destino.
El dispositivo recibe después `{"type": "loadAndPlay", "mediaId",
"positionMs"}`, `play`, `pause`, `seek` (`positionMs`), y
`{"type": "settingsChanged", "scope": "profile" | "homeLayout", "profileId"}`
cuando un ajuste guardado en el servidor cambió en otro sitio. El servidor
cierra un socket callado durante 120 segundos; las aplicaciones oficiales
envían `{"type": "ping"}` cada 45 segundos más o menos. Una cuenta admite como
máximo 50 dispositivos.

Para controlar uno: `GET /api/v1/devices` lista los destinos conectados en ese
momento (`{"devices": [{"id", "name", "type", "connectedAt"}]}`), y
`POST /api/v1/devices/{id}/command` envía uno de los comandos de arriba (404
cuando ese dispositivo ya no está conectado).

`POST /api/v1/presence/heartbeat` mientras la aplicación está en primer plano
muestra al usuario como conectado en el panel del administrador.

## Lo que esta API aún no cubre { #what-this-api-does-not-cover-yet }

El inicio de sesión mediante el inicio de sesión único del servidor (OpenID
Connect) vuelve a la dirección propia de las aplicaciones oficiales
(`evey://oidc-callback`): una aplicación de terceros no puede completarlo, e
inicia sesión con contraseña o con Quick Connect. Las actualizaciones a
distancia bajo `/api/v1/client-updates/` solo sirven a las aplicaciones
oficiales.

<!-- sources
login, refresh, profile switch, PIN proof: internal/app/user/auth.go - RefreshToken ; internal/adapters/driving/http/auth_handler.go - verifyPIN, writePINResult ; proto/evey/v1/user.proto - RefreshTokenRequest
persistent session: cmd/evey/gateway.go - gatewayHeaderMatcher ; internal/adapters/driving/grpcapi/user_handler.go - refreshTTLOverride ; internal/config/config.go - EVEY_JWT_ACCESS_TTL, EVEY_JWT_REFRESH_TTL, EVEY_JWT_REFRESH_LONG_TTL
opening hours: internal/adapters/driving/http/profile_closed.go - allowedWhileClosed, gateProfile, WriteProfileClosed ; internal/adapters/driving/http/schedule_handler.go ; internal/domain/user/schedule.go - OverrideUntil
track numbering: internal/adapters/driving/http/transcode_vod_fingerprint.go - explicitAudioTrack ; internal/app/transcoding/source_facts.go - SourceSubtitleCodec ; internal/adapters/driving/http/subtitle_handler.go
capabilities: internal/adapters/driving/http/client_capabilities.go - parseClientCapabilities ; internal/domain/transcoding/playback_decision.go - DefaultWebProfile ; internal/app/transcoding/decision.go - checkContainer
playback-info: internal/adapters/driving/http/transcode_handler.go - playbackInfoDTO ; docs/adr/0030-one-plan-one-decision.md
stream token: internal/adapters/driving/http/stream_token_handler.go ; internal/app/media/stream_token_store.go ; internal/adapters/driving/http/helpers.go - tokenRedactMiddlewareFn, jwtQueryRoutes
HLS dispatch, stale rendition: internal/adapters/driving/http/transcode_handler_vod.go - serveHTTP, refuseStaleFP
shed codes: internal/adapters/driving/http/transcode_vod_admission.go - writeShed ; internal/pkg/ratelimit/limiter.go - RefuseStreaming
session: internal/adapters/driving/grpcapi/playback_handler.go - StartStream, StopStream ; internal/app/playback/command_service.go - StopStream, EndStaleSessions, reportProgress, MinAutoResumeDurationMs ; internal/domain/playback/model.go - MinResumeRailPosition ; internal/adapters/driven/postgres/watch_progress_repo.go - GetResumeItems ; internal/app/playback/watch_progress_buffer.go
closed profile on the gateway: internal/adapters/driving/grpcapi/interceptors/profile_hours.go
quick connect: internal/adapters/driving/grpcapi/user_handler_quickconnect.go ; internal/adapters/driving/http/quickconnect_sse.go ; internal/adapters/driven/postgres/quick_connect_repo.go - GetByShortCode
home rails: internal/adapters/driving/grpcapi/feed_handler.go ; internal/adapters/driving/grpcapi/playback_handler.go - GetNextUp ; proto/evey/v1/playback.proto - GetSeriesPlayTarget
provider subtitles: internal/adapters/driving/http/subtitle_handler.go
offline: internal/adapters/driving/http/compat_download_handler.go ; internal/adapters/driving/http/reduced_download_handler.go ; internal/adapters/driving/http/download_token.go ; internal/pkg/reduceddl/reduceddl.go
session token in the URL: internal/adapters/driving/http/helpers.go - jwtQueryRoutes
music: internal/adapters/driving/http/music_handler.go ; avatar: internal/adapters/driving/http/avatar_handler.go
watch together: internal/adapters/driving/http/syncplay_handler.go - syncplayJoinByCodeHandler, extractWSToken ; internal/app/syncplay/hub.go - HandleCommand, ConnectMember
remote control: internal/adapters/driving/http/devices_handler.go ; internal/app/syncplay/device_registry.go ; internal/domain/syncplay/device.go ; frontend/packages/client/src/lib/deviceRegistrationCore.ts - PING_INTERVAL_MS
sso app flow: internal/adapters/driving/http/oidc_app_flow.go - oidcAppRedirect
play method vs track decisions: internal/app/transcoding/decision.go - applySiblingAudioUndecodable
410 on the packaged path: internal/adapters/driving/http/transcode_ondemand.go
spec conformance: internal/contractguard/streaming_spec_test.go
-->
