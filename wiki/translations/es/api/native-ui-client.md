---
source_sha: be54388cf2e9c3521e5121bb0517534de8fd019074cb36d6fc5217798f3c25f3
reviewed: true
---
# Mostrar las interfaces de los plugins en un cliente { #rendering-plugin-interfaces-in-a-client }

Esta página es para quien escribe un cliente de un servidor Evey (una
aplicación de móvil o de televisor con otra tecnología, un cliente de
escritorio) y quiere que los plugins aparezcan en él. Un plugin puede
describir su interfaz como datos, un **documento** de nodos, en lugar de
incluir una página web. Un cliente obtiene el documento por HTTP y lo dibuja
con sus propios widgets: sin navegador integrado, sin JavaScript que ejecutar.

Las aplicaciones oficiales hacen exactamente lo que describe esta página. Lo
que ve de ese mismo contrato quien escribe un plugin está en
[Interfaz nativa](../plugins/native-ui.md), donde también está la referencia
de cada nodo.

## Las llamadas { #the-calls }

Todas las llamadas llevan el token de sesión de un usuario que ha iniciado
sesión, `Authorization: Bearer <accessToken>`, obtenido como en
[Escribir un cliente de reproducción](playback-client.md#1-sign-in). Una
clave de API no se acepta en estas rutas.

### 1. Encontrar las superficies { #1-find-the-surfaces }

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

La lista contiene los plugins activados. `sdui` nombra los slots que un
plugin llena con una superficie nativa; siempre es un array. `frontend`
lista módulos web para un marco con sandbox: un cliente sin navegador
integrado lo ignora.

Un plugin puede ofrecer el mismo slot a la vez como módulo web y como
superficie nativa. La lista nombra entonces ese slot una sola vez, bajo el
tipo que hay que dibujar: en `sdui` cuando se elige la superficie nativa (el
autor del plugin o el administrador), en `frontend` cuando se elige el módulo
web. La mitad que queda fuera está bajo `held`, con los mismos dos arrays. Un
cliente que solo dibuja superficies nativas lee `sdui` y `held.sdui`: muestra
así la superficie del plugin incluso donde se eligió el módulo web. Un
cliente que dibuja los dos tipos lee `sdui` y `frontend`, e ignora `held`.

Un slot es un lugar de la aplicación:

| Slot | Dónde dibujarlo | Contexto que hay que enviar |
|---|---|---|
| `home.section` | Una sección de la pantalla de inicio | ninguno |
| `home.hero` | La parte superior de la pantalla de inicio | ninguno |
| `library.sidebar` | Al lado o debajo del contenido de una biblioteca | `libraryId` |
| `media.detail.sidebar` | En la página de una película, una serie o un episodio | `mediaId` |
| `sidebar.bottom` | El pie de la navegación principal | ninguno |
| `settings.user.appearance` | La página propia del plugin en los ajustes del perfil que ha iniciado sesión | ninguno |
| `admin.plugin.config` | El panel propio del plugin en la administración, en lugar del formulario de ajustes generado. Solo para administradores: cualquier otra persona recibe un `404`. | ninguno |

Dibuja los slots para los que tu aplicación tiene sitio y sáltate los demás.
Vuelve a pedir la lista cuando la aplicación regrese al primer plano: los
plugins se instalan, se actualizan y se desactivan mientras está en marcha.

### 2. Obtener el documento de una superficie { #2-fetch-a-surfaces-document }

```http
GET /api/v1/plugins/{id}/sdui/{slot}?surface=tv&version=1&mediaId={mediaId}
```

| Parámetro | Valor |
|---|---|
| `surface` | `web`, `mobile`, `tv` u `other` (el valor por defecto). Se le pasa al plugin como pista. |
| `version` | La versión del esquema que dibuja el cliente: `1`. Envíala. |
| `mediaId` | El elemento en pantalla, para `media.detail.sidebar`. |
| `libraryId` | La biblioteca en pantalla, para `library.sidebar`. |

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

El servidor ya ha validado el documento: cada campo de cada nodo está
presente con su tipo, con los valores por defecto puestos. Un documento sin
nodos significa que el plugin no tiene nada que mostrar: no le des espacio al
slot.

### 3. Enviar una acción { #3-send-an-action }

Para un botón, una opción o un campo de texto cuya acción es `invoke`:

```http
POST /api/v1/plugins/{id}/sdui/{slot}/actions?surface=tv&version=1&mediaId={mediaId}
Content-Type: application/json

{ "name": "verdict", "params": { "value": "like" } }
```

Envía el `name` y los `params` de la acción del control, sin cambios, con
los mismos parámetros de consulta que en la obtención. Un `input` añade un
parámetro: el texto que ha escrito el espectador, bajo el `name` del campo.
Nunca sustituye a un parámetro que la acción ya lleva, y el mapa se mantiene
dentro de las 16 entradas.

```json
{ "name": "search", "params": { "q": "Springfield" } }
```

La respuesta es el documento nuevo de la superficie, en el mismo formato:
dibújalo en lugar del anterior. El cuerpo está limitado a 16 KiB.

### 4. Obtener una imagen { #4-fetch-a-picture }

Un `image` y un `video` nombran un archivo del plugin mediante una ruta,
`src`:

```http
GET /api/v1/plugins/{id}/assets/{src}?v={rev}
Authorization: Bearer <accessToken>
```

Construye la dirección con el id del plugin y el `src` del nodo, con cada
segmento de la ruta codificado con porcentajes; añade `?v={rev}` cuando el
`rev` del nodo no está vacío. `src` nunca es una dirección: no hay ningún
otro sitio del que obtener una imagen, y un cliente nunca sigue una dirección
encontrada en un documento.

- El archivo necesita el token de sesión, en la cabecera. Un reproductor o
  una vista de imagen que no puede enviar una cabecera puede pasarlo como
  `?token=`; prefiere la cabecera, porque una dirección acaba en los
  registros.
- La respuesta lleva un `ETag` y admite `Range`. **Conserva lo que
  descargas**, indexado por la dirección (`rev` incluido): un documento que
  vuelve a nombrar el mismo archivo, en una recarga o después de una acción,
  no debe descargarlo otra vez. Un `rev` nuevo es un archivo nuevo.
- Una imagen es un PNG, un JPEG o un WebP de 2 MiB como máximo; un vídeo es
  un MP4 en H.264 de 3 MiB como máximo. El servidor ha comprobado ambos antes
  de servir el documento.
- `404`: el archivo ya no está (el plugin se ha actualizado). Dibuja el nodo
  vacío y vuelve a obtener el documento.

### Estados { #statuses }

| Estado | Significado | Qué hacer |
|---|---|---|
| `200` | El documento. | Dibujarlo. |
| `400` | Una petición mal formada. Con `{"message": "unsupported schema version", "supported": [1]}`: el servidor no habla la `version` enviada. | No reintentar. No dibujar nada. |
| `401` | El token de sesión falta o ha caducado. | Renovar el token, reintentar una vez. |
| `404` | No existe esa superficie: el plugin ya no está, está desactivado, parado, o ya no llena ese slot. Se da la misma respuesta cuando el usuario conectado no puede abrir el `mediaId` o el `libraryId` de la petición, y cuando un usuario que no es administrador pide un slot cuyo nombre empieza por `admin.`, de modo que estos casos no se distinguen. | Quitar la superficie; volver a pedir la lista de plugins. |
| `429` | Demasiadas peticiones. | Esperar antes de la siguiente obtención. |
| `502` | El plugin ha respondido con un documento que el servidor no puede servir. | Mostrar una línea corta de «no se ha podido cargar»; reintentar más tarde. |
| `504` | El plugin no ha respondido en cinco segundos. | Lo mismo. |

Las respuestas nunca se pueden guardar en caché (`Cache-Control: no-store`):
un documento depende del espectador. Conserva un documento, y cualquier
imagen que guardes, bajo la cuenta y el perfil con los que se obtuvo, y
descarta la respuesta a una petición enviada como un espectador que ya se ha
ido: lo que se le mostró a un perfil nunca es lo que encuentra el siguiente.

## El documento { #the-document }

```json
{ "version": 1, "layout": "stack", "refresh": 0, "nodes": [] }
```

| Campo | Valor |
|---|---|
| `version` | `1`. |
| `layout` | `stack` (un nodo debajo de otro) o `grid` (uno al lado de otro donde la pantalla es ancha; apilar siempre es un dibujo correcto). |
| `refresh` | Segundos entre recargas automáticas mientras la superficie está visible, `0` para ninguna o de `10` a `3600`. |
| `nodes` | Los nodos que hay que dibujar, en orden. |

La versión 1 tiene doce tipos de nodo. Sus campos se describen en la
[referencia de nodos](../plugins/native-ui.md#nodes); tal como se sirven,
son:

| `type` | Campos |
|---|---|
| `panel` | `title`, `subtitle`: texto. `children`: nodos. |
| `text` | `value`: texto. `tone`. `size`: `sm`, `md`, `lg` o `xl`. `weight`: `regular` o `bold`. |
| `kv` | `pairs`: lista de `{k, v, tone}`. |
| `table` | `columns`: lista de textos. `rows`: lista de `{cells, tone, to}`. |
| `statBar` | `items`: lista de `{label, value, max}`; números, `max` al menos 1. |
| `link` | `label`: texto. `to`: destino. `tone`. |
| `button` | `label`: texto. `tone`. `action`: una acción o `null`. |
| `image` | `src`: la ruta de una imagen. `alt`: texto. `fit`: `contain` o `cover`. `size`: `auto`, `sm`, `md`, `lg` o `fill`. `rev`. |
| `video` | `src`: la ruta de una imagen, un MP4. `poster`: la ruta de una imagen o vacío. `alt`: texto. `rev`. |
| `overlay` | `src`: la ruta de una imagen, un MP4. `blend`: `screen`. `rev`. |
| `layers` | `ratio`: `16:9`, `21:9`, `32:9`, `4:3`, `3:1` o `1:1`. `layers`: lista de `{anchor, child}`, `child` un nodo. Las capas que comparten un ancla se colocan una debajo de otra, en su orden. |
| `input` | `name`, `label`, `placeholder`, `value`, `submit`: texto. `action`: una acción `invoke` o `null`. |
| `options` | `label`: texto. `items`: lista de `{label, detail, selected, action}`. |

- **El texto** es texto plano de 500 caracteres como máximo. No lo
  interpretes nunca como marcado.
- **`tone`** es `default`, `accent`, `ok`, `warn` o `muted`. Asigna cada uno
  a un color de tu tema. El esquema no lleva ningún color.
- **Un destino** (`to`) está vacío o es una ruta de la aplicación: `/home`,
  `/search`, `/settings` y lo que hay debajo, `/library/{id}`, `/media/{id}`,
  `/player/{id}`. Asígnalo a tu propia pantalla para esa cosa. Nunca es una
  URL.
- **La ruta de una imagen** (`src`, `poster`) es una ruta relativa de nombres
  hechos de letras, dígitos y `. _ -`, que termina en `.png`, `.jpg`,
  `.jpeg`, `.webp` o, para un vídeo, `.mp4`. Nunca es una URL. **`rev`** está
  vacío o es un token corto con los mismos caracteres.
- **Un ancla** es `fill`, `top-start`, `top`, `top-end`, `start`, `center`,
  `end`, `bottom-start`, `bottom` o `bottom-end`.
- **Una acción** es `{"type": "navigate", "to": "..."}`,
  `{"type": "refresh"}` o `{"type": "invoke", "name": "...", "params": {...}}`,
  donde `params` asocia texto con texto.

## Reglas de dibujo { #rendering-rules }

1. **Dibuja los nodos en orden**, con tus propios widgets y tu propio tema.
   Un panel es un grupo con título; un elemento de `statBar` es una barra
   rellena hasta `value / max`, acotada entre vacía y llena.
2. **Controles.** Un `link` con destino, una fila de tabla con destino y un
   `button` con acción son controles: enfocables, activados con un toque, un
   clic u OK en un mando. Un `link` o una fila cuyo `to` está vacío es texto
   simple, y un `button` cuya `action` es `null` se dibuja desactivado. En un
   televisor, haz de cada control una parada del foco, en el orden del
   documento, y no le des ninguna parada del foco a un documento sin
   controles. Una página de televisor normalmente solo se desplaza hasta el
   control enfocado: cuando un control dentro de un recuadro `layers` toma el
   foco, trae el recuadro entero a la pantalla si cabe.
3. **Navegación.** En un `link`, una fila o una acción `navigate`, abre tu
   pantalla para el destino. Si tu aplicación no tiene pantalla para él, no
   hagas nada.
4. **Acción `refresh`.** Vuelve a obtener el documento.
5. **Acción `invoke`.** Envíala, retén los controles de la superficie hasta
   que llegue la respuesta y dibuja el documento respondido. Una pulsación
   envía una acción: ignora una segunda pulsación hasta que la primera tenga
   respuesta. La respuesta es el documento más reciente: una recarga que
   sigue en camino cuando llega, pedida antes de la acción o mientras se
   ejecutaba, trae uno más antiguo, así que descarta su respuesta. Abandona
   una acción que no recibe respuesta pasados unos quince segundos y devuelve
   los controles. Si hay un error, conserva el documento que está en pantalla
   y dile al espectador, en una línea corta, que la acción no se ha aplicado.
6. **Recarga automática.** Mientras la superficie esté visible y `refresh` no
   sea `0`, vuelve a obtenerlo cada `refresh` segundos. Para cuando salga de
   la pantalla. Mantén el documento actual en pantalla mientras carga el
   siguiente, y mantén el foco donde está cuando el control sobre el que se
   encuentra sigue existiendo.
7. **Fallo.** Una superficie que no carga ocupa una línea corta, o nada;
   nunca bloquea la pantalla en la que está. Cuando falla una recarga,
   conserva el último documento en pantalla y di, en una línea corta, que no
   está al día. Después de un `429`, un `502`, un `504` o ninguna respuesta,
   vuelve a preguntar al cabo de 2, 5 y 15 segundos, y luego no más a menudo
   que cada 30 segundos: un plugin puesto a dormir se despierta con la
   petición y responde unos segundos después. Después de un `400`, un `403` o
   un `404`, no dibujes nada, no digas nada y no vuelvas a preguntar con un
   temporizador: vuelve a preguntar cuando cambie la lista de superficies o
   cuando la pantalla se abra de nuevo.
8. **Tamaños de `text`.** `sm`, `md`, `lg` y `xl` son cuatro escalones de tu
   propia escala tipográfica, y `md` es tu texto de cuerpo.
9. **`image`.** Dibuja el archivo al tamaño que elijas para `sm`, `md` y
   `lg`; `fill` toma el ancho del contenedor; `auto` es el tamaño propio de
   la imagen dentro del contenedor. `alt` es el nombre accesible; un `alt`
   vacío es decoración, oculta para un lector de pantalla.
10. **`layers`.** Un recuadro tan ancho como la superficie, con el `ratio`
    indicado: en un `grid` ocupa una fila propia, y los nodos de antes y de
    después se reparten las demás filas. Dibuja las capas en orden, la primera la más baja. `fill` cubre
    el recuadro; cualquier otra ancla coloca al hijo en esa esquina, ese
    borde o el centro, dentro de un margen que tú eliges, y `start` y `end`
    siguen el sentido de lectura. El texto de una capa se lee sobre una
    imagen: dibújalo claro, con una sombra o un velo, sea cual sea tu tema;
    conserva el tono que haya pedido el documento. Recorta el contenido del
    recuadro a su forma.
11. **`video`.** Un fondo, nunca un reproductor:
    - reprodúcelo **sin sonido**, en **bucle**, **sin controles**, escalado
      para cubrir su caja; no es una parada del foco y nunca pasa a pantalla
      completa ni a imagen en imagen;
    - un documento contiene uno como máximo. **Descárgalo solo cuando su
      superficie esté visible** (en pantalla, en la pantalla que está en
      primer plano), y no descargues nada que el documento no nombre: sin
      precarga de los vídeos de otros estados;
    - **conserva el archivo** (regla de
      [la obtención de imágenes](#4-fetch-a-picture)): una recarga que nombra
      el mismo vídeo tiene que reutilizarlo;
    - muestra `poster` hasta el primer fotograma, y en el lugar del vídeo
      siempre que no se reproduzca;
    - páralo, y **libera su decodificador**, cuando la superficie salga de la
      pantalla o cuando otra pantalla pase a primer plano;
    - en un aparato con un solo decodificador de vídeo por hardware (la
      mayoría de los televisores), libéralo **antes** de que tu reproductor
      abra una película, y no inicies un vídeo de fondo mientras se reproduce
      una. La aplicación oficial de televisor retiene todos los vídeos de
      fondo desde que se abre su pantalla de reproducción hasta que se
      cierra;
    - un cliente que no reproduce vídeo dibuja `poster` como una imagen, o
      nada.
    - un **`overlay`** es un segundo bucle dibujado sobre las capas que lo preceden con la mezcla `screen` (el negro desaparece, la luz se suma), recortado al marco y sin mezclar nada fuera de él. Reprodúzcalo y libérelo como el `video`, sin póster; fuera de un marco `layers`, o en un cliente que no sabe mezclar, no dibuje nada. Un documento lleva como mucho uno.
12. **`input`.** Un campo de texto de una sola línea con su `label`, su
    `placeholder` y su `value` inicial, limitado a 100 caracteres, y un botón
    con la etiqueta `submit` cuando esta no está vacía. Enviarlo (con el
    botón, o con la tecla del propio teclado) manda la `action` con el texto
    escrito añadido a sus `params` bajo `name`. Una `action` de `null` dibuja
    el campo desactivado. Cuando llega un documento nuevo con otro `value`,
    muestra ese. En un televisor el campo es una parada del foco: OK abre el
    teclado en pantalla, y el botón de envío es la parada siguiente.
13. **`options`.** Una lista en la que se elige una línea: dibuja `label`
    como su título, cada elemento como una línea con su `detail` debajo o al
    lado, y marca los elementos cuyo `selected` es verdadero. Cada elemento
    con una acción es un control (una parada del foco en un televisor);
    elegirlo ejecuta la acción. Preséntalo a un lector de pantalla como un
    grupo de elección única.

## Tipos, campos y versiones desconocidos { #unknown-types-fields-and-versions }

El esquema crece sin romper a un cliente que siga estas reglas. Son las
mismas para todos los clientes, y el servidor también las aplica, así que un
cliente normalmente no recibe nada que no conozca. Aun así tiene que
aplicarlas: un cliente puede ser más antiguo que el servidor con el que
habla.

| Lo que se encuentra el cliente | Lo que hace |
|---|---|
| Un campo que no conoce | Lo ignora. |
| Un `tone` o un `layout` que no conoce | Usa `default`, `stack`. |
| Un `size`, un `fit`, un `ratio` o un `anchor` que no conoce | Usa el valor por defecto: `md` (texto) o `auto` (imagen), `contain`, `16:9`, `center`. |
| Un `type` de acción que no conoce | Dibuja el control desactivado. |
| Un `type` de nodo que no conoce, con un campo `fallback` | Dibuja el nodo `fallback` en su lugar (que a su vez puede ser desconocido y llevar una alternativa). |
| Un `type` de nodo que no conoce, sin `fallback` | Se salta el nodo. Sus vecinos se dibujan. |
| Un documento cuya `version` no es una de las que dibuja | No dibuja nada para esa superficie. |
| Un `400` que lista las versiones `supported` | No dibuja nada para esa superficie, en ese servidor. |

Un servidor solo sirve la versión pedida en `version`. Un servidor más
reciente que hable varias versiones sigue respondiendo `version=1` a un
cliente que la pide.

La versión 1 ya creció así una vez: `image`, `video`, `overlay`, `layers`, `input`,
`options` y el `size` de un texto se añadieron después de su primera
publicación. Un cliente escrito para los siete primeros tipos de nodo dibuja
su `fallback`, o se los salta, y sigue siendo correcto.

## Vectores de conformidad { #conformance-vectors }

[`conformance.json`](https://github.com/eveyproject/evey/blob/master/frontend/packages/client/src/sdui/conformance.json) contiene
las reglas de esta página como datos: una lista de `{name, input, output}`
donde `output` es exactamente lo que tiene que dar la validación de `input`.
El servidor y las aplicaciones oficiales lo reproducen en sus pruebas, y eso
es lo que los mantiene de acuerdo.

Un cliente que valida los documentos por su cuenta (recomendado: es lo que
hace seguro a un cliente más antiguo frente a un servidor más reciente)
puede reproducir el mismo archivo. Un cliente que se fía de la validación
del servidor puede usar cada `output` como caso de prueba de dibujo: entre
todos contienen cada tipo de nodo, cada acción y cada valor por defecto.

Tres plugins de referencia producen documentos reales con los que
desarrollar y, entre los tres, usan todos los tipos de nodo:
[`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md) (solo lectura),
[`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md) (botones, una
alternativa) y
[`sdui-weather`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-weather/README.md) (un vídeo
detrás de capas, imágenes, un campo de texto y listas de opciones).

## Un ejemplo completo { #a-complete-example }

```bash
SERVER=https://evey.example.com
AUTH="Authorization: Bearer $TOKEN"

# Las superficies de la pantalla de inicio.
curl -s "$SERVER/api/v1/plugins" -H "$AUTH" \
  | jq -r '.plugins[] | select(any(.sdui[]; .slot == "home.section")) | .id'

# El documento de una superficie, como televisor.
curl -s "$SERVER/api/v1/plugins/$PLUGIN/sdui/home.section?surface=tv&version=1" -H "$AUTH" | jq

# Un botón pulsado en la página de un título.
curl -s -X POST "$SERVER/api/v1/plugins/$PLUGIN/sdui/media.detail.sidebar/actions?surface=tv&version=1&mediaId=$MEDIA" \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"name": "verdict", "params": {"value": "like"}}' | jq

# Lo que se ha escrito en un campo de texto llamado "q", en los ajustes de un perfil.
curl -s -X POST "$SERVER/api/v1/plugins/$PLUGIN/sdui/settings.user.appearance/actions?surface=tv&version=1" \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"name": "search", "params": {"q": "Springfield"}}' | jq

# El vídeo que nombra un documento, guardado en disco.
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
