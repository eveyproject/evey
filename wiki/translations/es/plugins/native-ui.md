---
source_sha: 32a250afc2e596d1919a29567deccd731f0a54987d87c34a4d4e7e91a0db1c2b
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

Elige un marco para un widget rico y animado; elige una superficie nativa
para información y unos pocos controles. Un plugin puede declarar las dos
cosas, en slots distintos.

Hay dos plugins completos en el repositorio y, entre los dos, usan todos los
nodos del esquema:

- [`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md): un panel de
  solo lectura (`panel`, `statBar`, `kv`, `table`, `text`, `link`);
- [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md): un panel
  interactivo (`button` y sus tres acciones, la identidad del espectador, una
  alternativa).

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
  `home.hero`, `library.sidebar`, `media.detail.sidebar` y `sidebar.bottom`.
- Un slot aparece una sola vez, y no a la vez bajo `sdui` y bajo `frontend`.
- Sin `web_root`, sin paso de compilación, sin `external_fetch` para la
  interfaz.

Una superficie es algo a lo que el administrador da su consentimiento, igual
que un marco: la pantalla de instalación la lista, y una superficie añadida
por una actualización espera a un administrador antes de que la actualización
se aplique.

## Responder a la petición { #answer-the-request }

El servidor envía al plugin una llamada `OnEvent` y espera la respuesta, como
hace con una petición de metadatos:

| `event_type` | Cuándo | Respuesta |
|---|---|---|
| `sdui.render` | Un cliente dibuja el slot, o lo recarga | El documento |
| `sdui.action` | El espectador ha pulsado un botón cuya acción es `invoke` | El documento nuevo, dibujado en lugar del anterior |

`payload_json` es la petición:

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

| Campo | Significado |
|---|---|
| `slot` | El slot que se está dibujando. Un mismo plugin puede llenar varios. |
| `schema_version` | La versión del esquema que el servidor espera de vuelta: `1`. |
| `surface` | Quién dibuja: `web`, `mobile`, `tv` u `other` (un cliente de terceros que no lo ha dicho). Una pista sobre cuánto mostrar, nunca un motivo para cambiar de formato. |
| `locale` | El idioma del espectador. |
| `context.media_id` | El título en pantalla, en `media.detail.sidebar`; vacío en los demás. |
| `context.library_id` | La biblioteca en pantalla, en `library.sidebar`; vacío en los demás. |
| `user` | Los identificadores del usuario y del perfil que están viendo. Solo está presente cuando el plugin tiene el permiso `api.user`. |
| `action` | Solo en `sdui.action`: el `name` y los `params` del botón pulsado. |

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
  traiga el resto.
- **Nada que mostrar** es `handled: false`, o un documento sin nodos: el slot
  no ocupa espacio.
- **Una acción es una entrada.** Un cliente devuelve el `name` y los `params`
  que el documento le dio al botón, pero un cliente puede enviar cualquier
  cosa. Comprueba el nombre, comprueba cada parámetro y responde con el
  documento tal como queda.
- **El documento es por petición.** El servidor no guarda ninguno: cada
  dibujo vuelve a pedirlo, y nada se guarda en caché entre espectadores.
- La respuesta está limitada a 1 MiB.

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
| `layout` | `stack`: los nodos uno debajo de otro. `grid`: uno al lado de otro donde hay sitio (la web); el móvil y el televisor los apilan. | `stack` |
| `refresh` | Segundos entre dos recargas automáticas mientras la superficie está en pantalla, de 10 a 3600. `0`: nunca. | `0` |
| `nodes` | Los nodos, de arriba abajo. | ninguno |

El servidor valida el documento antes de que lo vea un cliente, y corrige en
lugar de rechazar: un valor incorrecto toma su valor por defecto, uno
demasiado grande se recorta. Lo que se valida:

- todo valor visible es **texto plano**. El marcado se muestra tal como se
  escribió; en el esquema no hay HTML, ni Markdown, ni imágenes, ni colores;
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
{ "type": "text", "value": "Nothing here yet.", "tone": "muted" }
```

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
un `invoke` está en camino, los botones de la superficie quedan retenidos.

## Límites { #limits }

| Qué | Límite |
|---|---|
| Nodos en un documento | 250 |
| Anidamiento de paneles | 6 niveles |
| Texto | 500 caracteres por valor |
| Hijos, pares, filas, elementos | 100 por nodo |
| Columnas, celdas por fila | 12 |
| Parámetros de un `invoke` | 16 |
| `refresh` | de 10 a 3600 segundos |

Pasado un límite, el documento se recorta, no se rechaza.

## Versiones y clientes más antiguos { #versions-and-older-clients }

El esquema solo crece. Dentro de la versión 1, un servidor y unas
aplicaciones más recientes pueden conocer más tipos de nodo y más campos que
los de esta página, y todos los clientes siguen las mismas reglas con lo que
no conocen:

- un **campo desconocido** se ignora;
- un **valor desconocido** de `tone` o de `layout` toma el valor por defecto;
- una **acción desconocida** deja su botón desactivado;
- un **tipo de nodo desconocido** se sustituye por su `fallback` cuando lleva
  uno, y se descarta si no.

`fallback` es la forma en que un plugin usa un nodo más reciente sin dejar un
hueco en los clientes más antiguos:

```json
{ "type": "gauge", "value": 2, "max": 2, "fallback": { "type": "text", "value": "Score: 2 / 2" } }
```

Un cliente que conoce `gauge` lo dibuja; cualquier otro dibuja el texto. Una
alternativa puede llevar su propia alternativa.

Un cambio al que los clientes más antiguos no pudieran sobrevivir sería una
versión 2. El `schema_version` de la petición dice qué versión espera el
servidor; responde con esa. Un documento que declara otra versión lo rechaza
el servidor y no lo dibuja ningún cliente.

## En cada pantalla { #on-each-screen }

- **Web**: una disposición `grid` pone los paneles uno al lado de otro. Los
  enlaces y las filas son enlaces de verdad (se abren en una pestaña nueva si
  se pide).
- **Móvil**: los nodos se apilan, los controles son zonas táctiles, un lector
  de pantalla lee la etiqueta de cada control.
- **Televisor**: los nodos se apilan. Cada enlace, cada fila navegable y cada
  botón es una parada para el mando, en el orden del documento; un documento
  sin controles no toma ningún foco. Pon pocos controles y etiquetas cortas.
  Los destinos bajo `/media`, `/library` y `/player`, además de `/home`,
  `/search` y `/settings`, abren la pantalla correspondiente; una ruta más
  profunda de los ajustes no lleva a ninguna parte en el televisor.
- La aplicación web para navegadores de televisor solo dibuja marcos: un
  plugin que solo declara superficies nativas no muestra nada ahí.

## Probarlo { #test-it }

`surface.js`, en los dos ejemplos, construye el documento a partir de datos
simples, sin dependencias, así que se ejecuta con cualquier herramienta de
pruebas y sin servidor. Para ver qué hace el servidor con un documento,
instala el plugin y lee lo que recibe un cliente:

```bash
curl -s "$SERVER/api/v1/plugins/$PLUGIN_ID/sdui/home.section" -H "Authorization: Bearer $TOKEN" | jq
```

Los [vectores de conformidad](../api/native-ui-client.md#conformance-vectors)
listan, caso por caso, lo que la validación hace con un documento.

<!-- sources
manifest: internal/domain/plugin/model.go - PluginManifest.Sdui, validateSdui, SlotNames ; internal/domain/plugin/slots.go - SduiSlots ; internal/domain/plugin/sdui_manifest_test.go
consent: internal/app/plugin/permissions.go - DiffSlots ; internal/app/plugin/sdui_escalation_internal_test.go
events, payload, timeout: internal/app/plugin/sdui_surface.go - SduiRenderEvent, SduiActionEvent, sduiPayload, sduiAskTimeout ; internal/app/plugin/sdui_surface_test.go
schema, limits, validation: internal/domain/sdui/sdui.go - Sanitize, SafePath, NodeTypes ; frontend/packages/client/src/sdui/schema.ts - sanitizeSduiDocument ; frontend/packages/client/src/sdui/conformance.json
renderers: frontend/apps/web/src/features/sdui/SduiRenderer.tsx ; frontend/packages/client/src/native/SduiView.tsx ; frontend/apps/tv/src/features/sdui/SduiSurface.tsx - tvSduiNavTarget ; frontend/apps/mobile/src/features/sdui/SduiSurface.tsx
examples: frontend/packages/client/src/sdui/examplePlugins.test.ts
decision: docs/adr/0021-plugins-on-tv.md
-->
