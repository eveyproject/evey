---
source_sha: 04cd7d2456c20c24af05a0fee7d01a8c706679b1c8ab975c90f2ec2b6844453e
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
      "sdui": [ { "slot": "home.section" }, { "slot": "library.sidebar" } ]
    }
  ]
}
```

La lista contiene los plugins activados. `sdui` nombra los slots que un
plugin llena con una superficie nativa; siempre es un array. `frontend`
lista módulos web para un marco con sandbox: un cliente sin navegador
integrado lo ignora.

Un slot es un lugar de la aplicación:

| Slot | Dónde dibujarlo | Contexto que hay que enviar |
|---|---|---|
| `home.section` | Una sección de la pantalla de inicio | ninguno |
| `home.hero` | La parte superior de la pantalla de inicio | ninguno |
| `library.sidebar` | Al lado o debajo del contenido de una biblioteca | `libraryId` |
| `media.detail.sidebar` | En la página de una película, una serie o un episodio | `mediaId` |
| `sidebar.bottom` | El pie de la navegación principal | ninguno |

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

### 3. Enviar un botón pulsado { #3-send-a-pressed-button }

Solo para un botón cuya acción es `invoke`:

```http
POST /api/v1/plugins/{id}/sdui/{slot}/actions?surface=tv&version=1&mediaId={mediaId}
Content-Type: application/json

{ "name": "verdict", "params": { "value": "like" } }
```

Envía el `name` y los `params` de la acción del botón, sin cambios, con los
mismos parámetros de consulta que en la obtención. La respuesta es el
documento nuevo de la superficie, en el mismo formato: dibújalo en lugar del
anterior. El cuerpo está limitado a 16 KiB.

### Estados { #statuses }

| Estado | Significado | Qué hacer |
|---|---|---|
| `200` | El documento. | Dibujarlo. |
| `400` | Una petición mal formada. Con `{"message": "unsupported schema version", "supported": [1]}`: el servidor no habla la `version` enviada. | No reintentar. No dibujar nada. |
| `401` | El token de sesión falta o ha caducado. | Renovar el token, reintentar una vez. |
| `404` | No existe esa superficie: el plugin ya no está, está desactivado, parado, o ya no llena ese slot. | Quitar la superficie; volver a pedir la lista de plugins. |
| `429` | Demasiadas peticiones. | Esperar antes de la siguiente obtención. |
| `502` | El plugin ha respondido con un documento que el servidor no puede servir. | Mostrar una línea corta de «no se ha podido cargar»; reintentar más tarde. |
| `504` | El plugin no ha respondido en cinco segundos. | Lo mismo. |

Las respuestas nunca se pueden guardar en caché (`Cache-Control: no-store`):
un documento depende del espectador.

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

La versión 1 tiene siete tipos de nodo. Sus campos se describen en la
[referencia de nodos](../plugins/native-ui.md#nodes); tal como se sirven,
son:

| `type` | Campos |
|---|---|
| `panel` | `title`, `subtitle`: texto. `children`: nodos. |
| `text` | `value`: texto. `tone`. |
| `kv` | `pairs`: lista de `{k, v, tone}`. |
| `table` | `columns`: lista de textos. `rows`: lista de `{cells, tone, to}`. |
| `statBar` | `items`: lista de `{label, value, max}`; números, `max` al menos 1. |
| `link` | `label`: texto. `to`: destino. `tone`. |
| `button` | `label`: texto. `tone`. `action`: una acción o `null`. |

- **El texto** es texto plano de 500 caracteres como máximo. No lo
  interpretes nunca como marcado.
- **`tone`** es `default`, `accent`, `ok`, `warn` o `muted`. Asigna cada uno
  a un color de tu tema. El esquema no lleva ningún color.
- **Un destino** (`to`) está vacío o es una ruta de la aplicación: `/home`,
  `/search`, `/settings` y lo que hay debajo, `/library/{id}`, `/media/{id}`,
  `/player/{id}`. Asígnalo a tu propia pantalla para esa cosa. Nunca es una
  URL.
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
   controles.
3. **Navegación.** En un `link`, una fila o una acción `navigate`, abre tu
   pantalla para el destino. Si tu aplicación no tiene pantalla para él, no
   hagas nada.
4. **Acción `refresh`.** Vuelve a obtener el documento.
5. **Acción `invoke`.** Envíala, retén los botones de la superficie hasta que
   llegue la respuesta y dibuja el documento respondido. Si hay un error,
   conserva el documento que está en pantalla.
6. **Recarga automática.** Mientras la superficie esté visible y `refresh` no
   sea `0`, vuelve a obtenerlo cada `refresh` segundos. Para cuando salga de
   la pantalla. Mantén el documento actual en pantalla mientras carga el
   siguiente, y mantén el foco donde está cuando el control sobre el que se
   encuentra sigue existiendo.
7. **Fallo.** Una superficie que no carga ocupa una línea corta, o nada;
   nunca bloquea la pantalla en la que está. No reintentes más a menudo que
   cada 30 segundos.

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
| Un `type` de acción que no conoce | Dibuja el botón desactivado. |
| Un `type` de nodo que no conoce, con un campo `fallback` | Dibuja el nodo `fallback` en su lugar (que a su vez puede ser desconocido y llevar una alternativa). |
| Un `type` de nodo que no conoce, sin `fallback` | Se salta el nodo. Sus vecinos se dibujan. |
| Un documento cuya `version` no es una de las que dibuja | No dibuja nada para esa superficie. |
| Un `400` que lista las versiones `supported` | No dibuja nada para esa superficie, en ese servidor. |

Un servidor solo sirve la versión pedida en `version`. Un servidor más
reciente que hable varias versiones sigue respondiendo `version=1` a un
cliente que la pide.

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

Dos plugins de referencia producen documentos reales con los que desarrollar
y, entre los dos, usan todos los tipos de nodo:
[`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md) (solo lectura) y
[`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md) (botones, una
alternativa).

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
```

<!-- sources
routes, query, statuses: internal/adapters/driving/http/plugin_sdui_handler.go - registerPluginSduiRoutes, pluginSduiRequest, writePluginSdui ; internal/adapters/driving/http/plugin_sdui_handler_test.go
plugin list: internal/adapters/driving/http/plugin_public_handler.go - publicPlugin
service: internal/app/plugin/sdui_surface.go - Render, Invoke, ErrSduiNotFound, ErrSduiNoAnswer, ErrSduiBadAnswer
schema and rules: internal/domain/sdui/sdui.go - Sanitize, SupportedVersion ; frontend/packages/client/src/sdui/schema.ts ; frontend/packages/client/src/sdui/conformance.json
first-party client behaviour: frontend/packages/client/src/sdui/useSduiSurface.ts - useSduiSurface, SDUI_ERROR_RETRY_MS ; frontend/packages/client/src/native/SduiView.tsx
rate limit: cmd/evey/http.go - pluginSduiRL
-->
