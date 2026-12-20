---
source_sha: 4e7639fac4ca74f58b243bc6d7182e1ca72933a3c19d06d250107b8908a91154
reviewed: true
---
# Interfaz nativa (interfaz dirigida por el servidor) { #native-interface-server-driven-ui }

Un plugin puede mostrar una interfaz sin incluir una página web. Declara una
*superficie* en un slot y, cuando un cliente dibuja ese slot, el servidor le
pide al plugin un **documento**: un pequeño árbol de nodos (un panel, una
tabla, un botón...) escrito en JSON. Cada cliente dibuja el documento con
sus propios componentes: la aplicación web, el móvil, el televisor y los
clientes de terceros.

Es la manera de llegar a todas las pantallas con una sola respuesta:

| | Marco (`frontend`) | Superficie nativa (`sdui`) |
|---|---|---|
| Lo que incluye el plugin | Un módulo JavaScript, cargado en un marco con sandbox | Nada: responde a un evento con JSON |
| Aspecto | El del plugin | El de la aplicación: tema, fuentes, anillo de foco |
| Televisor | Un motor de página oculto por widget, pesado en los aparatos pequeños | Vistas nativas, manejadas con el mando como el resto de la aplicación |
| Clientes de terceros | Necesitan un navegador integrado | La dibujan con sus propios widgets |
| Libertad | Todo lo que puede hacer una página web | Los nodos de abajo, nada más |

Elige una superficie nativa para información, imágenes y unos pocos
controles, también en el televisor; elige un marco para lo que los nodos de
abajo no pueden dibujar. Un plugin puede declarar las dos cosas, en slots
distintos o [en el mismo](#both-in-one-slot).

Hay tres plugins completos en el repositorio y, entre los tres, usan todos
los nodos del esquema:

- [`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md): un panel de
  solo lectura (`panel`, `statBar`, `kv`, `table`, `text`, `link`);
- [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md): un panel
  interactivo (`button` y sus tres acciones, la identidad del espectador, una
  alternativa);
- [`sdui-weather`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-weather/README.md): imágenes y
  entrada de texto (`layers`, `video`, `overlay`, `image`, `input`, `options`), en la
  pantalla de inicio, en los ajustes de cada perfil y en la administración.

## Declarar una superficie { #declare-a-surface }

```yaml title="plugin.yaml"
min_evey_version: "0.1.22"   # el primer servidor que conoce `sdui`
permissions:
  - api.user                 # opcional: la petición nombra entonces al espectador
sdui:
  - slot: home.section
  - slot: media.detail.sidebar
```

- Una superficie nativa necesita un backend (`kind: plugin` con un
  `entrypoint`): el documento sale del proceso del plugin. Un tema no puede
  declarar ninguna.
- Los slots que puede llenar una superficie nativa son `home.section`,
  `home.hero`, `library.sidebar`, `media.detail.sidebar`, `sidebar.bottom`,
  `settings.user.appearance` (la página del plugin en los ajustes de cada
  perfil) y `admin.plugin.config` (el panel propio del plugin en la
  administración,
  [dibujado solo para administradores](#administration-surfaces)).
- Un slot aparece una sola vez bajo `sdui`. También puede aparecer bajo
  `frontend`: consulta [Las dos cosas en un mismo slot](#both-in-one-slot).
- Sin paso de compilación y sin `external_fetch` para la interfaz. Un
  `web_root` solo lo necesita un plugin cuyos documentos muestran
  [imágenes](#pictures): es la carpeta desde la que se sirven.

Una superficie es algo a lo que el administrador da su consentimiento, igual
que un marco: la pantalla de instalación la lista, y una superficie añadida
por una actualización espera a un administrador antes de que la actualización
se aplique.

## Las dos cosas en un mismo slot { #both-in-one-slot }

Un plugin puede llenar el mismo slot de las dos maneras: un módulo web bajo
`frontend` y una superficie nativa bajo `sdui`. Se dibuja una de las dos,
nunca ambas.

```yaml title="plugin.yaml"
min_evey_version: "0.1.24"   # el primer servidor que acepta un slot declarado de las dos maneras
web_root: dist
preferred_ui: native         # o webview, o auto
frontend:
  - slot: home.section
    src: dist/home.js
sdui:
  - slot: home.section
```

- `preferred_ui` es la elección del autor para esos slots: `native` (que
  también se aplica cuando falta), `webview` o `auto`. No cambia nada para un
  slot declarado de una sola manera.
- `auto` deja la elección a cada dispositivo. Un televisor dibuja la
  superficie nativa. En los demás, el módulo web se dibuja donde el
  dispositivo lo soporta, y la superficie nativa en un dispositivo con poca
  memoria, en un navegador sin WebGL o en un dispositivo que no siguió el
  ritmo del módulo: el host compara los fotogramas que pide la página del
  módulo con los que recibe mientras está a la vista, y una página que recibe
  menos de la mitad de lo que permite su presupuesto de fotogramas durante
  diez segundos, o que se congela por su tiempo de cálculo, hace que el
  dispositivo dibuje el plugin en nativo, durante un día la primera vez y
  durante dos semanas si vuelve a ocurrir. Lo que dibuja un dispositivo, y por
  qué, se escribe en el registro del plugin cuando cambia. Un cliente anterior
  a `auto` dibuja el módulo web.
- El administrador puede decidir otra cosa, plugin por plugin, en la tarjeta
  del plugin en la administración: la elección del autor, nativa, el módulo web
  o automática. Su elección se conserva cuando el plugin se actualiza.
- Un cliente que no puede dibujar el tipo elegido dibuja el otro. La
  aplicación web para navegadores de televisor muestra el módulo web incluso
  en modo nativo; un cliente de terceros sin navegador integrado muestra la
  superficie nativa incluso en modo webview.
- Son dos interfaces distintas del mismo backend. Los valores de un
  espectador se comparten cuando las dos los guardan en sus `prefs`: el módulo
  web con `evey.prefs`, el backend con la autorización
  [`viewer`](#answer-the-request) de la petición. Lo que el backend guarda en
  su propio almacén es solo suyo.
- Un servidor anterior rechaza un manifiesto así: indica la versión en
  `min_evey_version`.

## Responder a la petición { #answer-the-request }

El servidor envía al plugin una llamada `OnEvent` y espera la respuesta, como
hace con una petición de metadatos:

| `event_type` | Cuándo | Respuesta |
|---|---|---|
| `sdui.render` | Un cliente dibuja el slot, o lo recarga | El documento |
| `sdui.action` | El espectador ha pulsado un botón, ha elegido una opción o ha enviado un campo de texto cuya acción es `invoke` | El documento nuevo, dibujado en lugar del anterior |

`payload_json` es la petición:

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

| Campo | Significado |
|---|---|
| `slot` | El slot que se está dibujando. Un mismo plugin puede llenar varios. |
| `schema_version` | La versión del esquema que el servidor espera de vuelta: `1`. |
| `surface` | Quién dibuja: `web`, `mobile`, `tv` u `other` (un cliente de terceros que no lo ha dicho). Una pista sobre cuánto mostrar, nunca un motivo para cambiar de formato. |
| `locale` | El idioma del espectador. |
| `context.media_id` | El título en pantalla, en `media.detail.sidebar`; vacío en los demás. |
| `context.library_id` | La biblioteca en pantalla, en `library.sidebar`; vacío en los demás. |
| `user` | Los identificadores del usuario y del perfil que están viendo. Solo está presente cuando el plugin tiene el permiso `api.user`. |
| `viewer` | Una autorización sobre las `prefs` del espectador, presente solo cuando el plugin tiene el permiso `prefs`. Pasada como `viewer` a `GetData`, `SetData`, `DeleteData` o `ListDataKeys`, alcanza los valores que el módulo web del plugin guarda para ese espectador. No nombra a nadie y caduca en cuanto el plugin ha respondido. |
| `action` | Solo en `sdui.action`: el `name` y los `params` del control. Un [campo de texto](#input) añade a `params` lo que el espectador ha escrito, bajo su propio nombre. |

La respuesta es una respuesta de evento con `handled: true` y el documento en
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

Reglas del intercambio:

- **Cinco segundos.** Un slot se dibuja mientras se abre una pantalla.
  Pasados cinco segundos, al cliente se le dice que el plugin no ha
  respondido. Responde con lo que el plugin ya tiene y deja que un `refresh`
  traiga el resto. Un cliente que no ha recibido respuesta conserva el
  documento que tenía, lo dice en una línea corta y vuelve a preguntar dos
  segundos después, y luego cada vez con menos frecuencia: un plugin que Evey
  había puesto a dormir se despierta con la petición y responde a la
  siguiente.
- **Un espectador a la vez.** Un cliente conserva un documento para el perfil
  que lo pidió y para nadie más, envía una acción por pulsación, y dibuja la
  respuesta a una acción por encima de cualquier recarga que todavía estuviera
  en camino.
- **Nada que mostrar** es `handled: false`, o un documento sin nodos: el slot
  no ocupa espacio.
- **Una acción es una entrada.** Un cliente devuelve el `name` y los `params`
  que el documento le dio al botón, pero un cliente puede enviar cualquier
  cosa. Comprueba el nombre, comprueba cada parámetro y responde con el
  documento tal como queda.
- **El documento es por petición.** El servidor no guarda ninguno: cada
  dibujo vuelve a pedirlo, y nada se guarda en caché entre espectadores.
- La respuesta está limitada a 1 MiB.

### De quién son los permisos { #whose-permissions }

El contexto se comprueba antes de preguntar al plugin. Un `media_id` o un
`library_id` solo llega al plugin si el espectador puede abrirlo: el elemento
existe, su biblioteca es una de las suyas y el control parental de su perfil
lo deja pasar. Una petición que nombra otra cosa recibe un `404`, como una
superficie que no existe, y el plugin no se entera.

Esa comprobación cubre el contexto y nada más. **Cada llamada que el plugin
hace al host se ejecuta con los permisos del plugin, no con los del
espectador.** `GetMediaItem`, `ListMediaItems` o `SearchMedia` responden lo
que `api.library` concede al plugin: todas las bibliotecas, sean cuales sean
los accesos del espectador, y títulos que su control parental ocultaría. El
host no sabe para qué espectador se hace una llamada.

Así que un documento que muestra más que el contexto de la petición es
responsabilidad del plugin:

- Muestra libremente el `media_id` y el `library_id` de la petición: el
  espectador fue comprobado para ellos.
- Todo lo demás que se lea del host (una lista, una búsqueda, otra
  biblioteca, un elemento nombrado por los `params` de una acción) no debe
  poner títulos, imágenes ni cifras sobre elementos concretos en un
  documento, salvo que todos los espectadores del servidor puedan verlos.
  Los totales de una biblioteca entera dicen poco; una lista de títulos dice
  de qué se apartó a un perfil.
- Los `params` de una acción vienen del cliente. Un identificador en ellos
  **no** fue comprobado: no lo leas del host para mostrar el resultado.

Lo mismo vale para lo que un plugin **escribe**. `SetData` y `SetConfig` se
ejecutan como el plugin: el host no pregunta si el espectador puede cambiar
el valor. Guarda lo que pertenece a un espectador en sus `prefs`, con la
autorización `viewer` de la petición (o bajo una clave hecha con el `user` de
la petición), y escribe un valor de todo el servidor solo para una acción que
viene de una superficie de administración.

### Superficies de administración { #administration-surfaces }

Una superficie en un slot cuyo nombre empieza por `admin.` es para
administradores: el servidor la dibuja, y acepta sus acciones, solo para un
administrador. Cualquier otra persona recibe un `404`, como una superficie
que no existe, y el plugin no se entera. Así que en un slot así, y solo ahí,
el `slot` de la petición es la prueba de que quien actúa es un administrador.

Un plugin que llena a la vez `settings.user.appearance` y
`admin.plugin.config` lee por tanto `slot` antes de aplicar una acción:

```js
// La elección propia de un perfil, desde los ajustes del perfil.
if (request.slot === "settings.user.appearance") await setData(`place:${request.user.profile_id}`, value);
// El valor por defecto del servidor, solo desde la administración.
if (request.slot === "admin.plugin.config") await setConfig("city", value);
```

`SetConfig` escribe una clave del `config_schema` del plugin, validada como
el formulario de la propia administración; el formulario generado y la
superficie muestran entonces el mismo valor. A un plugin que llena
`admin.plugin.config` se le dibuja su superficie en lugar de ese formulario.

## El documento { #the-document }

```json
{
  "version": 1,
  "layout": "stack",
  "refresh": 60,
  "nodes": [ { "type": "text", "value": "Hello" } ]
}
```

| Campo | Valor | Por defecto |
|---|---|---|
| `version` | `1`. Un documento de otra versión no se dibuja. | `1` |
| `layout` | `stack`: los nodos uno debajo de otro. `grid`: uno al lado de otro donde hay sitio (la web, el televisor); el móvil los apila. Un recuadro `layers` ocupa siempre una fila propia. | `stack` |
| `refresh` | Segundos entre dos recargas automáticas mientras la superficie está en pantalla, de 10 a 3600. `0`: nunca. | `0` |
| `nodes` | Los nodos, de arriba abajo. | ninguno |

El servidor valida el documento antes de que lo vea un cliente, y corrige en
lugar de rechazar: un valor incorrecto toma su valor por defecto, uno
demasiado grande se recorta. Lo que se valida:

- todo valor visible es **texto plano**. El marcado se muestra tal como se
  escribió; en el esquema no hay HTML, ni Markdown, ni colores;
- una **imagen** es un archivo del plugin, nombrado por su ruta: nunca una
  dirección. Consulta [Imágenes](#pictures);
- un número donde se espera texto se escribe en dígitos decimales; cualquier
  otro valor queda vacío;
- un **tono** es uno de `default`, `accent`, `ok`, `warn`, `muted`. La
  aplicación elige el color;
- un **destino** (`to`) es una pantalla de la aplicación: una ruta bajo
  `/home`, `/library`, `/media`, `/player`, `/settings` o `/search`, hecha de
  letras, dígitos y `/ . _ ~ -`. Una URL, una cadena de consulta o `..` no es
  un destino: el control se dibuja entonces como texto, o desactivado.

## Nodos { #nodes }

### panel { #panel }

Una caja con título que contiene otros nodos.

```json
{ "type": "panel", "title": "Library", "subtitle": "All libraries", "children": [ ] }
```

| Campo | Valor |
|---|---|
| `title`, `subtitle` | Texto, opcional. |
| `children` | Nodos. Los paneles se anidan hasta seis niveles; los hijos más profundos se descartan. |

### text { #text }

Un párrafo.

```json
{ "type": "text", "value": "Nothing here yet.", "tone": "muted", "size": "md" }
```

`size` es `sm`, `md` (el valor por defecto), `lg` o `xl`: escalones de la
escala tipográfica de la propia aplicación, no una medida. `weight` es
`regular` (el valor por defecto) o `bold`.

### kv { #kv }

Valores con etiqueta, uno por línea.

```json
{ "type": "kv", "pairs": [ { "k": "Films", "v": "120", "tone": "accent" } ] }
```

### table { #table }

Filas de celdas bajo títulos de columna. Una fila con un `to` es un control:
un clic, un toque u OK en el mando abre el destino.

```json
{
  "type": "table",
  "columns": ["Kind", "Titles"],
  "rows": [ { "cells": ["Films", "120"], "tone": "default", "to": "/library/0196e9ab-55d0-7a3c-93f1-0b6d2a4c8e19" } ]
}
```

| Campo | Valor |
|---|---|
| `columns` | Hasta 12 títulos. |
| `rows[].cells` | Hasta 12 celdas. |
| `rows[].tone` | Opcional. |
| `rows[].to` | Destino opcional. |

### statBar { #statbar }

Barras con etiqueta, cada una rellena en proporción a su propio máximo.

```json
{ "type": "statBar", "items": [ { "label": "Films", "value": 120, "max": 200 } ] }
```

`value` y `max` son números; `max` vale al menos 1, y una barra nunca se
dibuja más allá de llena.

### link { #link }

Una línea que abre una pantalla de la aplicación.

```json
{ "type": "link", "label": "Open the library", "to": "/library/0196e9ab-55d0-7a3c-93f1-0b6d2a4c8e19", "tone": "accent" }
```

### button { #button }

Un control con una acción.

```json
{ "type": "button", "label": "I liked it", "tone": "accent", "action": { "type": "invoke", "name": "verdict", "params": { "value": "like" } } }
```

| Acción | Efecto |
|---|---|
| `{ "type": "invoke", "name": "...", "params": { } }` | El plugin recibe `sdui.action` y responde con el documento nuevo. `name` empieza por una letra, seguida de letras, dígitos, `.`, `_` o `-`, 64 caracteres como máximo. `params` es un mapa plano de textos, 16 entradas como máximo, con nombres de la misma forma. |
| `{ "type": "refresh" }` | El cliente vuelve a pedir el documento (`sdui.render`). |
| `{ "type": "navigate", "to": "/search" }` | El cliente abre una pantalla suya. El plugin no se entera. |

Un botón cuya acción falta o no se entiende se dibuja desactivado. Mientras
un `invoke` está en camino, los controles de la superficie quedan retenidos.

### image { #image }

Una imagen del plugin.

```json
{ "type": "image", "src": "moon/8.png", "alt": "Full moon", "fit": "contain", "size": "md", "rev": "" }
```

| Campo | Valor |
|---|---|
| `src` | El archivo, como ruta bajo el `web_root` del plugin. Consulta [Imágenes](#pictures). |
| `alt` | Lo que muestra la imagen, para un lector de pantalla. Vacío si es decoración. |
| `fit` | `contain` (el valor por defecto): la imagen entera. `cover`: llena su caja, recortada. |
| `size` | `auto` (el valor por defecto), `sm`, `md`, `lg`: escalones que elige la aplicación. `fill`: el ancho de su contenedor. |
| `rev` | Revisión opcional del archivo. Consulta [Imágenes](#pictures). |

### video { #video }

Un vídeo corto, sin sonido y en bucle: un fondo en movimiento, no una
película.

```json
{ "type": "video", "src": "sky/clear-day.mp4", "poster": "sky/clear-day.jpg", "alt": "Clear sky" }
```

| Campo | Valor |
|---|---|
| `src` | Un archivo MP4 bajo el `web_root` del plugin, codificado en H.264. |
| `poster` | Imagen opcional que se muestra hasta que el vídeo se reproduce, y en su lugar allí donde no se reproduce. |
| `alt`, `rev` | Como en una imagen. |

Se reproduce siempre sin sonido, en bucle, sin controles, y no toma el foco.
Un documento lleva **un** vídeo; un segundo se sustituye por su `fallback`.
Nombra el vídeo del estado en el que está el documento (el cielo de esta
hora), no uno por estado: un cliente descarga lo que el documento nombra y
nada más.

### overlay { #overlay }

Un vídeo corto, mudo y en bucle, dibujado en `screen` sobre las capas que lo preceden: su negro desaparece y su luz se suma a la imagen. Lluvia o nieve grabada sola sobre negro, puesta sobre un cielo.

```json
{ "type": "overlay", "src": "fx/rain.mp4", "blend": "screen" }
```

| Campo | Valor |
|---|---|
| `src` | Un archivo MP4 bajo el `web_root` del plugin, codificado en H.264, claro sobre negro. |
| `blend` | `screen`, la única mezcla; cualquier otro valor se lee como `screen`. |
| `rev` | Como para una imagen. |

Solo se dibuja como capa de un marco `layers`, sobre lo que viene antes, y se reproduce como un `video`: mudo, en bucle, sin póster. Un documento lleva **un** overlay; un segundo se sustituye por su `fallback`. Un cliente que no lo conoce lo omite: la imagen de debajo se ve tal cual. Separados del cielo, los mismos tres bucles de lluvia y nieve sirven a todos los cielos de un plugin, en lugar de que cada cielo lleve el suyo.

### layers { #layers }

Un recuadro cuyos hijos se dibujan unos encima de otros: un fondo, y lo que
se lee sobre él.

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

| Campo | Valor |
|---|---|
| `ratio` | La forma del recuadro: `16:9` (el valor por defecto), `21:9`, `32:9`, `4:3`, `3:1` o `1:1`. Su ancho es el de la superficie. En `home.section` el recuadro toma la altura que el inicio da a cada plugin, también a un módulo web, y la proporción no se aplica. |
| `layers` | Hasta 12 capas, la primera la más baja. |
| `layers[].anchor` | Dónde se coloca el hijo: `fill` (cubre el recuadro), `top-start`, `top`, `top-end`, `start`, `center` (el valor por defecto), `end`, `bottom-start`, `bottom`, `bottom-end`. `start` y `end` siguen el sentido de lectura. |
| `layers[].child` | Un nodo: `text`, `image`, `video`, `overlay`, `kv`, `statBar`, `link` o `button`. |

Las capas que comparten un ancla se colocan una debajo de otra, en su orden:
una temperatura con la ciudad debajo son dos capas `top-end`.

No hay coordenadas: un ancla nombra una esquina, un borde o el centro, y la
aplicación deja un margen. El texto sobre una imagen se dibuja claro y con
sombra, sea cual sea el tema, así que mantén la imagen de debajo lo bastante
oscura para que se lea.

### input { #input }

Un campo de texto cuyo valor se envía al plugin.

```json
{ "type": "input", "name": "q", "label": "Change city", "placeholder": "City name", "value": "", "submit": "Search", "action": { "type": "invoke", "name": "search" } }
```

| Campo | Valor |
|---|---|
| `name` | El nombre bajo el que se envía el valor escrito. La misma forma que el nombre de un parámetro de acción. |
| `label`, `placeholder` | Texto. |
| `value` | Lo que contiene el campo cuando se dibuja el documento, 100 caracteres como máximo. |
| `submit` | La etiqueta del botón que lo envía. Sin ella, lo envía la tecla del propio teclado. |
| `action` | Una acción `invoke`. No se acepta ninguna otra: un campo sin ella se dibuja desactivado. |

Cuando el espectador lo envía, el plugin recibe `sdui.action` con los
`params` de la acción y el texto escrito añadido bajo `name`: aquí,
`{ "name": "search", "params": { "q": "Springfield" } }`. El texto es del
espectador: 100 caracteres como máximo, y cualquier cosa dentro. Responde con
el documento nuevo, con el `value` del campo puesto a lo que se ha buscado y
los resultados debajo.

### options { #options }

Una lista en la que el espectador elige una línea.

```json
{
  "type": "options",
  "label": "Choose a city",
  "items": [
    { "label": "Springfield", "detail": "Illinois, United States", "selected": true, "action": { "type": "invoke", "name": "city", "params": { "lat": "39.80172", "lon": "-89.64371" } } }
  ]
}
```

| Campo | Valor |
|---|---|
| `label` | Texto, opcional: lo que se está eligiendo. |
| `items[].label` | La línea. |
| `items[].detail` | Segunda línea opcional: lo que distingue dos líneas con la misma etiqueta. |
| `items[].selected` | `true` en la línea vigente. |
| `items[].action` | Se ejecuta cuando se elige la línea. Una línea sin ella se dibuja desactivada. |

## Imágenes { #pictures }

Un `image` y un `video` nombran un **archivo del plugin**, por su ruta bajo
el `web_root` del plugin:

```yaml title="plugin.yaml"
web_root: assets          # assets/sky/clear-day.mp4 es "sky/clear-day.mp4"
```

- Una ruta está hecha de nombres de letras, dígitos y `. _ -`, separados por
  `/`. Una dirección (`https://...`, `//host/...`, `data:`), una `/` inicial,
  una cadena de consulta o `..` no es una ruta: el nodo se sustituye por su
  `fallback`, o se descarta. Un documento no puede hacer que un cliente
  descargue nada de otro host.
- Una imagen es un PNG, un JPEG o un WebP de **2 MiB** como máximo. Un vídeo
  es un MP4 cuya imagen es **H.264**, de **3 MiB** como máximo. El servidor
  abre el archivo antes de que salga el documento: uno que falta, que pesa
  demasiado o que es de otro tipo se sustituye por su `fallback`, o se
  descarta.
- Evey sirve el archivo al espectador que ha iniciado sesión. Los clientes
  conservan lo que han descargado: un documento que vuelve a nombrar el mismo
  archivo no cuesta nada.
- **Un archivo es el mismo para todos.** Cualquier espectador que ha iniciado
  sesión puede descargarlo, y un televisor o un móvil lo conserva para quien
  use el aparato después. Lo que es personal va en el documento, nunca en un
  archivo.
- **`rev`** les dice cuándo volver a descargarlo. Un archivo cuyo contenido
  cambia bajo el mismo nombre (una imagen que el plugin reescribe) lleva un
  `rev` que cambia con él: letras, dígitos y `. _ -`, 32 caracteres como
  máximo.

**Una imagen que crea el plugin.** La carpeta del plugin es suya: puede
escribir un archivo bajo su `web_root` mientras se ejecuta (un gráfico que ha
dibujado, una foto que ha leído a través del `Fetch` del host) y luego
nombrarlo como cualquier otro, con un `rev`. El servidor lo comprueba igual
que los archivos del paquete.

**Haz vídeos ligeros.** Un bucle de fondo son unos segundos de formas suaves
a un tamaño modesto (640 por 360 basta detrás de un texto), codificados para
la web: H.264, sin pista de audio, con el índice al principio del archivo
(`-movflags +faststart` con ffmpeg). La mayoría cabe en unos cientos de
kilobytes. Dibújalos de modo que el último fotograma enlace con el primero.

## Límites { #limits }

| Qué | Límite |
|---|---|
| Nodos en un documento | 250 |
| Anidamiento de paneles | 6 niveles |
| Texto | 500 caracteres por valor |
| Hijos, pares, filas, elementos | 100 por nodo |
| Columnas, celdas por fila | 12 |
| Parámetros de un `invoke` | 16 |
| Capas en un nodo `layers` | 12 |
| Vídeos en un documento | 1 |
| Un archivo de vídeo | 3 MiB, H.264 en MP4 |
| Un archivo de imagen | 2 MiB, PNG, JPEG o WebP |
| La ruta de una imagen | 200 caracteres |
| El valor de un `input` | 100 caracteres |
| `refresh` | de 10 a 3600 segundos |

Pasado un límite, el documento se recorta, no se rechaza.

## Versiones y clientes más antiguos { #versions-and-older-clients }

El esquema solo crece. Dentro de la versión 1, un servidor y unas
aplicaciones más recientes pueden conocer más tipos de nodo y más campos que
los de esta página, y todos los clientes siguen las mismas reglas con lo que
no conocen:

- un **campo desconocido** se ignora;
- un **valor desconocido** de `tone`, `layout`, `size`, `fit`, `ratio` o
  `anchor` toma el valor por defecto;
- una **acción desconocida** deja su control desactivado;
- un **tipo de nodo desconocido** se sustituye por su `fallback` cuando lleva
  uno, y se descarta si no.

`fallback` es la forma en que un plugin usa un nodo más reciente sin dejar un
hueco en los clientes más antiguos:

```json
{ "type": "gauge", "value": 2, "max": 2, "fallback": { "type": "text", "value": "Score: 2 / 2" } }
```

Un cliente que conoce `gauge` lo dibuja; cualquier otro dibuja el texto. Una
alternativa puede llevar su propia alternativa.

`image`, `video`, `overlay`, `layers`, `input`, `options`, el `size` y el `weight` de
un texto, y las capas apiladas en un ancla se incorporaron a la versión 1 después de su primera publicación. Una aplicación
anterior a ellos sigue las reglas de arriba: dale a cada uno de esos nodos un
`fallback` cuando la superficie tenga que seguir diciendo algo ahí (las
cifras de un recuadro `layers` como un `panel`, un `video` como su `image`
fija).

Un cambio al que los clientes más antiguos no pudieran sobrevivir sería una
versión 2. El `schema_version` de la petición dice qué versión espera el
servidor; responde con esa. Un documento que declara otra versión lo rechaza
el servidor y no lo dibuja ningún cliente.

## En cada pantalla { #on-each-screen }

- **Web**: una disposición `grid` pone los paneles uno al lado de otro, y un
  recuadro `layers` en una fila propia. Los
  enlaces y las filas son enlaces de verdad (se abren en una pestaña nueva si
  se pide). Un vídeo se descarga cuando su superficie entra en la vista al
  desplazarse y se pausa fuera de ella; un espectador que ha pedido menos
  movimiento a su sistema ve el póster.
- **Móvil**: los nodos se apilan, los controles son zonas táctiles, un lector
  de pantalla lee la etiqueta de cada control. Un vídeo se reproduce mientras
  su pantalla está en primer plano y su superficie está a la vista.
- **Televisor**: una disposición `grid` pone hasta tres nodos uno al lado de
  otro, y un recuadro `layers` en una fila propia; cualquier otro documento
  se apila. Cada enlace, cada fila navegable, cada botón, cada opción y cada
  campo de texto es una parada para el mando, en el orden del documento; un
  documento sin controles no toma ningún foco. La página se desplaza hasta el
  control que tiene el foco y hasta nada más: un recuadro sin ningún control
  dentro puede quedarse fuera de la pantalla, así que pon un control en lo
  que tiene que verse (el ejemplo del tiempo lleva su botón de recarga al
  cielo cuando `surface` es `tv`). OK
  sobre un campo de texto abre el teclado en pantalla, cuya tecla de búsqueda
  envía el texto. Pon pocos controles y etiquetas cortas. Un vídeo retiene el
  decodificador de vídeo del aparato solo mientras su pantalla está en primer
  plano: se devuelve antes de que empiece una película, y entretanto el
  póster ocupa su lugar. Los destinos bajo `/media`, `/library` y `/player`, además de `/home`,
  `/search` y `/settings`, abren la pantalla correspondiente; una ruta más
  profunda de los ajustes no lleva a ninguna parte en el televisor.
- La aplicación web para navegadores de televisor solo dibuja marcos: un
  plugin que solo declara superficies nativas no muestra nada ahí. Un slot
  declarado [de las dos maneras](#both-in-one-slot) muestra ahí su módulo web.

## Probarlo { #test-it }

`surface.js`, en los tres ejemplos, construye el documento a partir de datos
simples, sin dependencias, así que se ejecuta con cualquier herramienta de
pruebas y sin servidor. Para ver qué hace el servidor con un documento,
instala el plugin y lee lo que recibe un cliente:

```bash
curl -s "$SERVER/api/v1/plugins/$PLUGIN_ID/sdui/home.section" -H "Authorization: Bearer $TOKEN" | jq
```

Los [vectores de conformidad](../api/native-ui-client.md#conformance-vectors)
listan, caso por caso, lo que la validación hace con un documento.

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
