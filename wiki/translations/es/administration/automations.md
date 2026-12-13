---
source_sha: 737c0a1bc6704919d98acec035c7912dc77345ada3f3e314876b2b0d17072b9a
reviewed: true
---
# Automatizaciones { #automations }

Una automatización envía una petición a una de tus herramientas cuando algo
ocurre en Evey: una solicitud de medio aprobada va a la herramienta que
consigue películas o series, un análisis terminado llega al panel de tu casa.
La herramienta puede estar en internet o en tu red local.

**Administración → Automatizaciones → Nueva automatización**:

- **Cuando**: el evento que la dispara. Se ofrecen todos los eventos de los
  webhooks, más `media.request.approved` (una solicitud recibió la respuesta
  «aprobada»). El menú muestra cada evento con un nombre traducido, y su nombre
  técnico queda escrito debajo.
- **Solo para** (opcional): un tipo de medio, una biblioteca, un usuario. Un
  evento que no lleva el campo nunca coincide con un filtro puesto sobre él.
- **Acción**: una **Petición HTTP** que escribes tú (método, URL, cabeceras,
  cuerpo con variables), o un **Webhook de Evey** (el contenido del webhook,
  firmado exactamente como los webhooks de
  [Webhooks y claves de API](../webhooks-api-keys.md)).
- **Comprobar dirección** antes de guardar: Evey resuelve la dirección y se
  conecta.

**Simular**, en el formulario, muestra la petición tal como saldría para ese
mismo evento ficticio: el método, la URL, las cabeceras y el cuerpo con las
variables ya rellenadas. No se envía nada, la dirección no se resuelve y la
clave se sustituye por `hidden-key`. Bajo el cuerpo, **Insertar un ejemplo**
escribe un JSON de partida, y un clic en una variable la inserta en la posición
del cursor.

**Probar** envía una vez un evento ficticio (valores falsos: `tmdb_id` 0,
título `Evey test`) y muestra solo el código de estado HTTP, nunca el cuerpo de
la respuesta. **Historial** lista cada envío con su código de estado o el
motivo de su fallo: en verde cuando se entregó, en rojo cuando falló, y marcado
**Incierto** cuando puede haber llegado a la herramienta (ver
[Enviar una sola vez](#sending-once)).

## Variables { #variables }

Las variables se escriben `{{name}}`, en el cuerpo, la ruta y los parámetros.
Nunca se permiten en el host. En un cuerpo JSON (el `Content-Type` por
defecto), una variable escrita en el lugar de un valor es el valor completo: un
texto llega con sus comillas (`"title": {{title}}` envía `"title": "Dune"`), un
número sigue siendo un número y un valor JSON se inserta tal cual. Dentro de
una cadena (`"note": "Solicitud de {{title}}"`), la misma variable es solo su
texto, escapado, de modo que un título con comillas no puede salirse de la
cadena en la que está. Un cuerpo que deja de ser JSON válido una vez rellenado
no se envía.

| Variable | La rellenan | Valor |
| --- | --- | --- |
| `tmdb_id` | los eventos de solicitud | id de TMDB del título solicitado |
| `tvdb_id` | los eventos de solicitud | id de TVDB, de los ids externos de TMDB |
| `imdb_id` | los eventos de solicitud | id de IMDb, de los ids externos de TMDB |
| `musicbrainz_id` | los eventos de solicitud de música | id de MusicBrainz del álbum solicitado (su release group) |
| `title`, `year`, `media_type` | los eventos de solicitud | tal como se solicitó (`movie`, `tv`, `music`) |
| `seasons` | los eventos de solicitud | lista JSON de los números de temporada que conoce TMDB, `[]` para una película |
| `requested_by` | los eventos de solicitud | nombre de usuario de quien hizo la solicitud |
| `request_id` | los eventos de solicitud | id de Evey de la solicitud |
| `event`, `occurred_at` | todos los eventos | nombre del evento, hora RFC 3339 |
| `payload` | todos los eventos | el evento en JSON (insertado tal cual) |

Un número (`tmdb_id`, `tvdb_id`, `year`) escrito como valor
(`"tmdbId": {{tmdb_id}}`) vuelve inválido el cuerpo cuando falta el valor: el
envío falla entonces con ese motivo en lugar de llegar a la herramienta con un
id vacío.

## La clave { #the-key }

**Enviar la clave** pone una clave en una cabecera o en un parámetro de la URL,
con una plantilla de valor (`{key}` representa la clave, por ejemplo
`Bearer {key}`). La clave se guarda cifrada, nunca se vuelve a mostrar, nunca
se escribe en el registro de auditoría y se oculta en los mensajes de error.
Déjala vacía al editar para conservarla; solo se conserva mientras el esquema,
el host, el puerto y la dirección sigan siendo los mismos.

## Red local { #local-network }

Una dirección de tu red (privada, NAT del operador, local única) es un destino
de **Red local**:

- la dirección que resolvió Evey se muestra y debe confirmarse; solo se
  contacta esa dirección, en ese puerto. Cuando más tarde el nombre resuelve a
  otro sitio, no se envía nada hasta que la dirección se compruebe y se
  confirme de nuevo;
- un nombre de una sola palabra (un nombre de contenedor) que se resuelve
  dentro de una de las redes Docker del propio servidor se resuelve en cambio
  en cada envío, y cada respuesta debe quedarse dentro de esas redes; Evey solo
  lo toma por un contenedor cuando Docker responde a la resolución inversa de
  su dirección con ese nombre seguido del nombre de la red, el mismo que da
  también a la dirección de Evey. Cualquier otro nombre se fija como una
  dirección, porque el DNS de Docker pasa al siguiente resolvedor los nombres y
  las resoluciones inversas que no conoce. Queda un caso abierto: un
  resolvedor situado antes de Docker que respondiera con el nombre escrito y
  ese mismo nombre de red, para una dirección libre de esas redes, se tomaría
  por un contenedor;
- el loopback, las direcciones de enlace local, el multicast, los servicios de
  metadatos y las propias direcciones del servidor se rechazan escribas lo que
  escribas, igual que las direcciones de red y de broadcast de las redes del
  servidor;
- la puerta de enlace Docker de la red del servidor (`172.17.0.1`,
  `172.18.0.1`...) se acepta: es el host en el que corre Evey, y una
  herramienta publicada en el host o que corre en la red del host
  (`network_mode: host`, habitual en Home Assistant) se alcanza ahí. Se
  confirma y se fija como cualquier dirección;
- por HTTPS se muestra y se fija la clave del certificado (los certificados
  autofirmados funcionan); el HTTP simple se permite, con un aviso;
- las redirecciones nunca se siguen; el código de estado de la respuesta se
  registra tal cual.

Una dirección pública se alcanza como los webhooks: se resuelve en cada
conexión y se rechaza si resulta ser privada. Las automatizaciones están
bloqueadas en la instancia de demostración.

## Enviar una sola vez { #sending-once }

Cada envío recibe un id de entrega, que las dos acciones mandan en la cabecera
`X-Evey-Delivery`. Es el mismo en cada intento y en un reenvío manual, así que
una herramienta que guarda los ids que ya vio puede descartar un envío que ya
procesó.

Un envío solo se reintenta por sí solo (tras 5 s, 30 s, 2 min y 10 min) cuando
no puede haberse procesado dos veces:

- nada llegó a la herramienta: el nombre no se resolvió, la conexión se
  rechazó o agotó el tiempo de espera antes de abrirse, el saludo TLS falló. No se escribió ni un
  byte de la petición, así que se vuelve a enviar sea cual sea su método;
- o la petición es idempotente: un `GET`, `PUT` o `DELETE` que escribiste se
  reintenta también cuando la conexión se cortó después de escribirla o la
  herramienta respondió `5xx` o `429`.

Un `POST` o un `PATCH`, y todo Webhook de Evey, que puede haber llegado a la
herramienta nunca se vuelve a enviar por sí solo. Cuando la conexión se corta
después de escribir la petición, o no llega respuesta a tiempo, el envío es
**Incierto**: la herramienta puede haber creado la película y perdido solo su respuesta.
Una respuesta `5xx` a un `POST` es un fallo, que tampoco se reintenta: la
herramienta puede haber actuado antes de fallar. Ambos quedan en el historial con
**Reenviar**, que envía la misma petición una vez más, con el mismo id de
entrega; comprueba antes la herramienta. Se conservan 7 días.

### La cola sobrevive a un reinicio { #the-queue-survives-a-restart }

Los envíos esperan en una cola guardada en la base de datos, no en memoria.
Antes de escribir la petición, Evey anota que hay una conexión abierta con la
herramienta. Al arrancar:

- un envío que esperaba, o cuya conexión nunca llegó a abrirse, se envía una
  vez;
- un envío cuya petición puede haberse escrito cuando el servidor se detuvo es
  **Incierto** (para un `POST`, un `PATCH` o un webhook) y espera a
  **Reenviar**, o se vuelve a enviar (para un `GET`, `PUT` o `DELETE`).

Una parada normal espera hasta 15 segundos a que terminen los envíos en curso.
La cola admite como mucho 10.000 envíos; un evento por encima de eso se
descarta, y el descarte queda escrito en el historial. Un envío que sigue
esperando un día después de su evento (el servidor estaba apagado) se descarta
de la misma forma.

Un envío se conserva desde el momento en que está en la cola. Entre el evento y
la cola solo existe en memoria: una parada normal sigue poniendo en cola los
eventos que retiene, un servidor matado o cortado en ese instante los pierde, y
también se pierde un evento que llega cuando el servidor está demasiado ocupado
para atenderlo. De esos no queda nada escrito en el historial.

## Seguimiento de una solicitud de medio { #follow-up-of-a-media-request }

Cuando una automatización `media.request.approved` envía una petición, la
página de la solicitud muestra a qué automatización fue y el código de estado.
En cada análisis, una solicitud abierta cuyo id de TMDB coincide con una
película o serie nueva de la biblioteca, o cuyo álbum está completo en una
biblioteca de música ([cómo se reconoce un álbum](users.md#requests)), pasa a
**Disponible** (evento `media.request.available`).

## Solicitudes hechas desde la página de un plugin { #requests-made-from-a-plugin-page }

Un plugin con el permiso `media.request` puede ofrecer, en su página de
administración, solicitar las películas que les faltan a tus sagas. Evey te
muestra su propia confirmación y, si aceptas, crea las solicitudes en tu nombre,
**ya aprobadas**: no esperan en **Administración → Solicitudes de contenido**,
no se envía ninguna notificación por ellas, y cada automatización
`media.request.approved` activa que acepta películas las recibe al momento,
exactamente como si las hubieras aprobado a mano. Para ellas solo se publica
`media.request.answered`, no `media.request.created`. Cuando no existe ninguna
automatización de ese tipo, la confirmación lo dice: las solicitudes quedan
aprobadas, pero nada las transmite hasta que crees una.

## Ejemplos { #examples }

Los cuerpos siguientes se comprobaron con la API actual de las herramientas
(v3). Sustituye el perfil de calidad y la carpeta raíz por los tuyos
(`GET /api/v3/qualityprofile`, `GET /api/v3/rootfolder`).

### Radarr: solicitudes de películas aprobadas { #radarr-approved-movie-requests }

- Cuando: `media.request.approved`, solo para: Película
- `POST http://192.168.1.20:7878/api/v3/movie`
- Enviar la clave: en una cabecera, `X-Api-Key`, valor `{key}`, clave: la clave
  de API de Radarr

```json
{
  "title": {{title}},
  "tmdbId": {{tmdb_id}},
  "year": {{year}},
  "qualityProfileId": 1,
  "rootFolderPath": "/movies",
  "monitored": true,
  "minimumAvailability": "released",
  "addOptions": { "searchForMovie": true, "monitor": "movieOnly" }
}
```

### Sonarr: solicitudes de series aprobadas { #sonarr-approved-series-requests }

- Cuando: `media.request.approved`, solo para: Serie
- `POST http://192.168.1.20:8989/api/v3/series`
- Enviar la clave: en una cabecera, `X-Api-Key`, valor `{key}`, clave: la clave
  de API de Sonarr

```json
{
  "title": {{title}},
  "tvdbId": {{tvdb_id}},
  "qualityProfileId": 1,
  "rootFolderPath": "/tv",
  "monitored": true,
  "seasonFolder": true,
  "seriesType": "standard",
  "addOptions": { "monitor": "all", "searchForMissingEpisodes": true }
}
```

Sonarr encuentra una serie por su id de TVDB, que Evey lee en TMDB.

### Home Assistant: una automatización por webhook { #home-assistant-a-webhook-automation }

En Home Assistant, una automatización con un disparador **Webhook**
(`webhook_id` `evey_events`, solo local) recibe lo que envía Evey.

- Cuando: `media.request.available` (o cualquier evento)
- `POST http://192.168.1.30:8123/api/webhook/evey_events`
- Acción: Petición HTTP, sin clave (el id del webhook es el secreto: elígelo
  largo)

```json
{ "event": {{event}}, "title": {{title}}, "requested_by": {{requested_by}}, "at": {{occurred_at}} }
```

Para comprobar el origen con una firma en su lugar, elige la acción
**Webhook de Evey** y verifica `X-Evey-Signature-V2` en el lado receptor, como
se describe en [Webhooks y claves de API](../webhooks-api-keys.md).
