---
source_sha: 93db4f6bc1fc188522f6abf4c4f92e4481c12a9f3bd411a192e924f9e132e28d
reviewed: true
---
# Referencia de la API de plugins { #plugin-api-reference }

El contrato con el que se escribe un plugin: los campos de `plugin.yaml`, los
dos servicios gRPC que intercambian el backend y el servidor, y el puente
`window.evey` que recibe un módulo de interfaz en su marco. La guía paso a
paso que los usa es [Escribir un plugin](dev-setup.md); lo que permite cada
permiso y lo que rechaza el instalador está en
[Permisos y slots](security-model.md).

## Manifiesto { #manifest }

Cada ZIP lleva un `plugin.yaml` (o `plugin.yml`) en su raíz, de 1 MB como
máximo.

```yaml title="plugin.yaml"
name: my-plugin              # obligatorio; único, en kebab-case
version: 1.2.3               # obligatorio; semver, X.Y.Z o X.Y.Z-label
kind: plugin                 # obligatorio; "plugin" o "theme"
language: nodejs             # obligatorio para un plugin; elige los stubs que se copian
entrypoint: node index.js    # obligatorio para un plugin; la línea de comandos que ejecuta el servidor

display_name: My Plugin      # opcional; una cadena, o un mapa {en: ..., fr: ...}
description: "..."           # opcional
author: "..."                # opcional
min_evey_version: "1.0.0"    # opcional; instalación/actualización rechazada si es superior a la versión del servidor

permissions:                 # lo que pueden llamar el backend y la interfaz
  - network
  - media.read
external_fetch:              # obligatorio con "network"; solo nombres de host a secas
  - api.themoviedb.org
capabilities:                # los papeles que el plugin dice cumplir
  - metadata.provider

web_root: public/            # obligatorio si se declara frontend; se sirve como archivos estáticos
frontend:
  - slot: home.section       # uno de los slots permitidos
    src: public/front.js     # tiene que estar dentro de web_root

config_schema:               # los campos del panel Config de la tarjeta del plugin
  api_key:
    type: password           # nunca se devuelve a ningún cliente
    label: API key           # no se muestra: el panel rotula los campos con su clave
    required: true
  city:
    type: string
    default: Paris
    description: Resolved through geocoding
```

| Campo | Regla |
|---|---|
| `name`, `version`, `kind` | Obligatorios. `version` tiene que seguir `X.Y.Z` o `X.Y.Z-label`; una actualización tiene que llevar una versión mayor que la instalada. |
| `display_name` | El nombre que ve la gente; `name` sigue siendo el identificador con el que se asocia una actualización. Una sola cadena cuenta como inglés y vale para todos los idiomas; un mapa va indexado por código de idioma (`en`, `fr`, `pt-BR`). Cada valor tiene de 1 a 40 caracteres, sin espacios alrededor ni caracteres de control. Hoy lo muestra el selector de temas. |
| `language` | Obligatorio para `kind: plugin`, con cualquier valor. Elige los stubs que se copian junto al entrypoint (los de `sdk/<language>/`). Para un script lanzado por su shebang (`entrypoint: main.py`), `python`, `nodejs`, `php`, `ruby`, `lua`, `bash` y `sh` exigen además ese intérprete en la imagen. No lanza nada. |
| `entrypoint` | Obligatorio para `kind: plugin`. La primera palabra es un archivo del paquete (un binario, con `native-binary`, o un script) o bien un comando de la imagen que se encuentra en su `PATH` (`node`, `python3`, `java`, `dotnet`), y el resto son sus argumentos; un comando que falta rechaza la instalación. El proceso se ejecuta en la carpeta del plugin. |
| `permissions` | Cada valor tiene que estar en el [catálogo de permisos](security-model.md#permissions-catalog). `network` exige un `external_fetch` no vacío. `network.lan` no nombra ningún host: el administrador concede el destino después de la instalación ([reglas de destino LAN](security-model.md#lan-destination-rules)). |
| `external_fetch` | Nombres de host. Un esquema y una ruta final se descartan al analizar; los hosts coinciden exactamente, un comodín `*.example.com` se rechaza en la instalación; una entrada sin puerto solo permite los puertos 80 y 443, `host:port` solo ese puerto; una IP literal hace que se rechace la instalación ([reglas](security-model.md#external-fetch-rules)). |
| `capabilities` | `metadata.provider`, `media.read`, `media.write`, `webhook.receiver` o `notification.sender`; todo lo demás se rechaza. Un tema no puede declarar ninguna. |
| `web_root` | Obligatorio si `frontend` no está vacío; relativo, sin `..` ni barra invertida. `.` sirve toda la carpeta del plugin y solo anota un aviso. |
| `frontend[]` | `slot` tiene que estar en la [lista de slots](#slots); `src` tiene que estar dentro de `web_root`. |
| `config_schema` | Un mapa de nombre de campo a `{type, label, description, required, default, min, max, options}`; `label` no se muestra, el panel rotula los campos con su clave. Tipos: `string`, `text`, `password`, `boolean`, `integer`, `number`, `select` (con `options: [{value, label}]`). |

Un tema (`kind: theme`) no debe declarar `language`, `entrypoint`,
`permissions` ni `capabilities`; su formato está en [Temas](../themes.md).

**Secretos.** Un campo de `type: password`, o con `secret: true`, se guarda y
se entrega al backend como cualquier otro, pero vuelve enmascarado en todas
las rutas de lectura, incluido el panel **Configuración** de administración. Guardar
el panel con la máscara sin tocar conserva el valor guardado, así que editar
otro campo nunca borra un secreto. El servidor lo cifra en reposo y solo lo
descifra para el backend. Un campo que una nueva versión del plugin marca
como secreto lo cifra la propia actualización; sin la clave maestra del
servidor, esa actualización se rechaza.

## Backend: los dos servicios { #backend-the-two-services }

El proceso del backend y el servidor se comunican por gRPC mediante dos sockets Unix cuyas
rutas llegan en el entorno:

```
EVEY_PLUGIN_ID=<plugin id>
EVEY_PLUGIN_SOCK=<path>   # tu proceso escucha aquí y sirve PluginService
EVEY_HOST_SOCK=<path>     # tu proceso se conecta aquí para llamar a HostService
```

El servidor autentica el proceso en su socket por el PID que informa el
núcleo (`SO_PEERCRED`); al proceso no se le entrega ningún token. Las
llamadas se limitan a 600 por minuto por plugin.
`proto/plugin/v1/plugin_api.proto` es el contrato; los stubs para los
lenguajes incluidos se copian junto al entrypoint cuando arranca el plugin
([requisitos previos](dev-setup.md#1-prerequisites)).

### Tipos y campos obsoletos { #types-and-deprecated-fields }

Los campos nuevos de la API de plugins solo usan tipos que todos los lenguajes
leen igual: `string`, `int32`, `double`, `bool`, mensajes, `repeated` y
`map<string, string>`. No tienen `google.protobuf.Struct`, `Value`, `Any` ni
`Timestamp`, ni enteros de 64 bits. Los ids son cadenas, las fechas son
cadenas RFC 3339 en UTC, y un contenido libre es un objeto JSON en un campo de
texto cuyo nombre termina en `_json`.

Seis campos anteriores a esta regla están obsoletos (`[deprecated = true]` en
el proto). Siguen funcionando, y cada uno tiene un sustituto que conviene
preferir:

| Campo obsoleto | Sustituto |
|---|---|
| `EventNotification.payload` (Struct) | `payload_json`, un objeto JSON (`{}` cuando está vacío) |
| `EventNotification.timestamp` (Timestamp) | `occurred_at`, RFC 3339 |
| `EventResponse.result` (Struct) | la respuesta tipada del evento (`metadata`, `history_users`, `history_export`), si no `result_json` |
| `EmitEventRequest.payload` (Struct) | `payload_json` |
| `MediaItem.extra_fields` (Struct) | `extra_fields_json` |
| `MediaStream.bitrate` (int64) | `bitrate_bps` (int32, bits por segundo) |

Tres campos de `WatchRecord` cambiaron de tipo en su sitio, sin conservar la
forma antigua: `last_played_at` es una cadena RFC 3339 (vacía cuando se
desconoce), y `position_ms` y `duration_ms` son `int32`.

**Lo que lee el servidor.** En una respuesta, primero va el campo tipado que
corresponde al evento que preguntó, después `result_json`, después el `result`
obsoleto. `result_json` y `payload_json` deben contener un objeto JSON (se
admiten espacios alrededor; una cadena vacía cuenta como ausente). Cualquier
otra cosa se rechaza, nunca se adivina: una respuesta cuyo `result_json` no es
un objeto hace fallar esa petición con un error que nombra el plugin y el
campo, y un `EmitEvent` cuyo `payload_json` no lo es responde
`INVALID_ARGUMENT`. Ambos se limitan a 1 MiB.

**Lo que envía el servidor.** Siempre las dos formas, a todos los plugins: el
`payload` y el `timestamp` Struct de un evento junto a `payload_json` y
`occurred_at`, `MediaItem.extra_fields` junto a `extra_fields_json`, y
`MediaStream.bitrate` junto a `bitrate_bps`. Un plugin puede migrar campo a
campo, y ningún plugin declara ni negocia nada.

**Aviso de obsolescencia.** Cuando un plugin envía un campo obsoleto
(`EventResponse.result` o `EmitEventRequest.payload`), el servidor registra
una advertencia con el plugin, el campo y su sustituto, una vez por campo y
por arranque del plugin, y la tarjeta del plugin en **Admin > Plugins**
muestra una insignia **API obsoleta** mientras ese plugin se ejecuta. La
insignia refleja lo que el plugin en ejecución envió de verdad, nunca una
versión declarada: un plugin que recibe las dos formas pero solo envía campos
actuales no la tiene. Un valor Struct sin tipo definido (un `Value` vacío, que
algunas bibliotecas escriben para un null) se registra como advertencia con el
plugin y la ruta del campo.

### PluginService: lo que llama el servidor { #pluginservice-what-the-server-calls }

| Método | Cuándo |
|---|---|
| `Initialize(plugin_id, config, host_version)` | En cuanto el proceso ha abierto su socket. `config` lleva los valores de `config_schema` que fijó el administrador. Responde `success: false` con un `error` para negarte a arrancar. |
| `HealthCheck()` | De vez en cuando, para distinguir un proceso vivo de uno bloqueado. Responde `healthy: true` mientras puedas dar servicio. |
| `Shutdown(reason)` | Cuando el plugin se desactiva, se actualiza, se desinstala o el servidor se para. Termina poco después de responder. |
| `OnEvent(event_type, payload_json, occurred_at, source)` | `metadata.request`, a un plugin con la capacidad `metadata.provider` ([peticiones de metadatos](#metadata-requests) más abajo); `history.users` y `history.export`, a un plugin con el permiso `history.import` mientras el administrador prepara o ejecuta una importación ([importación del historial de visionado](#watch-history-import) más abajo). Responde `handled: false` a cualquier otro evento. |
| `GetCapabilities()` | Definido en el contrato; hoy el servidor no lo llama. |

### HostService: lo que puede llamar el plugin { #hostservice-what-the-plugin-can-call }

Una llamada cuyo permiso no declara el manifiesto se rechaza con
`PermissionDenied`. Los métodos marcados como *no servido* responden
`Unimplemented`; forman parte del contrato para una versión futura y se
enumeran para que un stub no te confunda.

| Método | Permiso | Notas |
|---|---|---|
| `Log(level, message, fields)` | ninguno | Se escribe en el registro del plugin, que se ve en **Registros** en su tarjeta. |
| `GetConfig(key)` / `SetConfig(key, value)` | ninguno | La configuración del plugin: los valores del panel **Configuración**, más las claves que el plugin escribe por su cuenta. Como mucho 256 claves, claves de 256 bytes, valores de 16 KiB. |
| `GetData`, `SetData`, `DeleteData`, `ListDataKeys` | ninguno | El [almacén de datos](#data-store) de abajo. |
| `EmitEvent(event_type, payload_json)` | ninguno | Se publica en el bus de eventos del servidor como `plugin.event.<event_type>`, al que se pueden suscribir los webhooks. `payload_json` es un objeto JSON; cualquier otra cosa responde `INVALID_ARGUMENT`. |
| `GetMediaItem(id)`, `ListMediaItems(library_id, type, parent_id, limit, offset)` | `api.library` o `media.read` | La ficha completa del medio, con `file_path`, `provider_ids` y `genres`. |
| `Fetch(url, method, headers)` | `network` | La única salida del sandbox: `http` o `https`, `GET` o `HEAD`, un host de `external_fetch`, las direcciones privadas rechazadas después de la resolución y a través de las redirecciones. El cuerpo se limita a 8 MiB (`truncated` lo indica) y la petición entera a 20 segundos. El servidor no añade ninguna credencial propia. |
| `FetchLan(path, method, headers, source_id)` | `network.lan` | Un servidor de la red del administrador al que el administrador ha dado acceso a este plugin, una *fuente*. Un plugin puede tener varias; `source_id` nombra una, tal como la dan los payloads de `history.users` y `history.export`. Un `source_id` vacío solo funciona cuando el plugin tiene exactamente una fuente; con ninguna, o con varias, la llamada responde `FAILED_PRECONDITION` («several sources: say which one»), igual que para un `source_id` desconocido. El plugin da una ruta con su consulta (`/Users?limit=50`); el servidor construye la URL a partir del acceso concedido de esa fuente y añade su clave de API, que el plugin nunca ve. `GET` o `HEAD`; un 3xx se devuelve tal cual, nunca se sigue. Los mismos límites que `Fetch` ([reglas de destino LAN](security-model.md#lan-destination-rules)). |
| `ImportWatchHistory(records, playlists, source_id)` | `history.import` | Entrega al servidor hasta 500 registros de visionado y 50 listas de reproducción leídos de otro servidor multimedia, solo mientras se ejecuta para este plugin, y para la fuente que nombra `source_id`, una importación que el administrador ha iniciado ([importación del historial de visionado](#watch-history-import) más abajo). |
| `GetMediaStreams(id)` | `api.library` o `media.read` | Los flujos de vídeo, audio y subtítulos de un medio tal como se sondearon (sin adjuntos), con todos los campos de `MediaStream` rellenos y `bitrate_bps` y el antiguo `bitrate` ambos informados. Misma regla de acceso que `GetMediaItem`; un id desconocido responde `NOT_FOUND`. |
| `SearchMedia`, `GetChapters`, `GetSubtitles` | `api.library` o `media.read` | *No servido.* |
| `UpdateMetadata(media_item_id, fields, provider_ids)` | `api.metadata` o `media.write`, y la capacidad `metadata.provider` | Aporta tu texto para una película o una serie sin que te lo pidan, como lo haría una [respuesta de metadatos](#metadata-requests). `fields` lleva `locale` (obligatorio) y cualquiera de `title`, `overview`, `tagline`; el texto sustituye lo que aportaste para ese idioma, y un `fields` que solo lleva `locale` lo quita. `provider_ids` se rechaza: TMDB identifica el elemento. Lo que un plugin guarda tiene un límite: 16 idiomas por elemento, 200 000 textos y 128 MiB en total. Por encima, la llamada responde `RESOURCE_EXHAUSTED`; sustituir o quitar un texto que ya aportaste sigue siendo posible. |
| `GetUserPreferences` | `api.user` | *No servido.* |
| `SendNotification` | `notification.sender` | *No servido.* |

### Peticiones de metadatos { #metadata-requests }

Cada vez que el servidor identifica o actualiza una película o una serie desde
TMDB, envía a cada plugin `metadata.provider` activado un `OnEvent` con
`event_type` `metadata.request`, un plugin tras otro, y espera hasta 15
segundos a cada uno. `payload_json` contiene:

| Campo | Contenido |
|---|---|
| `media_item_id` | El id del elemento, para un `UpdateMetadata` posterior. |
| `type` | `movie` o `series`. |
| `title`, `original_title` | El título de TMDB en el idioma del servidor, y el original. |
| `year` | Ausente cuando se desconoce. |
| `provider_ids` | `tmdb`, `imdb` y los demás ids conocidos del elemento. |
| `language` | El idioma del texto de TMDB, por ejemplo `fr`. |
| `locales` | Todos los idiomas que muestra el servidor. |

Responde `handled: true` con `metadata`, un `MetadataResult` cuyos `texts`
contienen un `MetadataText` por idioma:

```js
{ handled: true, metadata: { texts: [
  { locale: "fr", title: "...", overview: "...", tagline: "..." },
  { locale: "de", overview: "..." },
] } }
```

Un texto sin `locale` está en el `language` de la petición. Deja vacío un
campo que no cubras. Un plugin sin el campo tipado puede seguir respondiendo
lo mismo como objeto JSON en `result_json`: `{"locale": "fr", "title": "...",
"overview": "...", "tagline": "...", "translations": {"de": {"overview":
"..."}}}`. Las etiquetas de idioma se reducen a su idioma (`fr-FR`
se lee `fr`), y un campo de más de 8 KiB se ignora. Una respuesta sustituye
todo lo que aportaste antes para el elemento; `handled: false`, o una
respuesta sin texto, indica que no conoces el elemento y borra lo que aportaste. Si hay un
error o se agota el tiempo, se conserva lo que aportaste.

El administrador elige cuáles de `title`, `overview` y `tagline` sustituye tu
texto, y puede consultarte por toda la biblioteca de una vez
([Plugins de metadatos](../plugins.md#metadata-plugins)). Las temporadas y los
episodios no se envían.

### Importación del historial de visionado { #watch-history-import }

Un plugin con el permiso `history.import` lee lo que han visto los usuarios de
otro servidor multimedia y se lo entrega a Evey, que encuentra por sí mismo los
contenidos y los perfiles. En la práctica lee ese servidor a través de
[`FetchLan`](security-model.md#lan-destination-rules), así que declara también
`network.lan`. El plugin puede tener varias fuentes (servidores con acceso
concedido, cada uno con su dirección, su clave, su etiqueta y su tipo de
servidor), y todo en la importación es por fuente: la asociación, la
simulación, la aplicación y el informe. El administrador dirige la
importación de cada fuente: asocia cada uno de sus usuarios a un usuario y un
perfil de Evey, simula la importación, revisa lo que cambiaría y después la
aplica
([Importar el historial de visionado](../plugins.md#import-watch-history-from-jellyfin-or-plex)).
El plugin solo participa en la simulación; la aplicación escribe lo que la
simulación mostró, sin volver a preguntar al plugin.
El plugin recibe dos `OnEvent`. Ambos payloads llevan `source_id`, la fuente
que hay que leer, que se pasa a cada llamada a `FetchLan` y a
`ImportWatchHistory`, y `server_kind`, lo que el administrador ha dicho que es
el servidor (`jellyfin`, `plex`), vacío cuando dejó que el plugin lo
averiguara:

| Evento | `payload_json` | Respuesta (`handled: true`) |
|---|---|---|
| `history.users` | `{"source_id": "...", "server_kind": "..."}` | `history_users`: `users`, una lista de `HistoryUser` (abajo), los usuarios del servidor de origen, en 60 segundos como máximo. Si falla, `error` con una frase que lee el administrador. |
| `history.export` | `{"source_id": "...", "server_kind": "...", "source_user_id": "...", "source_user_name": "..."}` | Se envía una vez por cada usuario de origen asociado, uno tras otro; el servidor espera hasta 30 minutos cada respuesta. Lee el historial de ese usuario en el origen, página a página, y llama a `ImportWatchHistory` por cada lote; después responde `history_export` con `sent`, el número de registros entregados, y `error` cuando la exportación se detuvo antes de tiempo. |

Un `HistoryUser` lleva lo que el administrador necesita para asociar al usuario:

| Campo | Contenido |
|---|---|
| `id`, `name` | El identificador y el nombre del usuario en el servidor de origen. |
| `avatar_base64` | La foto del usuario, en base64, pequeña (pide al servidor unos 96 px). El servidor solo la conserva si ocupa como mucho 32 KiB una vez decodificada y sus bytes son una imagen PNG, JPEG, GIF o WebP; cualquier otra cosa se descarta, y el usuario aparece sin foto. Vacío cuando el usuario no tiene. |
| `audio_language`, `subtitle_language` | Los ajustes de idioma del usuario, tal como los guarda el origen (`fre`, `en`, `pt-BR`); vacíos cuando no están definidos. El servidor los lleva al código ISO 639-1 de dos letras que guarda Evey (`fre` y `fra` a `fr`, `pt-BR` a `pt`) y descarta un valor que no nombra ningún idioma (`und`, el `C.` de Plex). |
| `subtitle_mode` | La palabra propia del origen para su modo de subtítulos (`Always`, `OnlyForced` o el número de Plex), que se muestra tal cual al administrador, 32 caracteres como máximo. |
| `has_parental_limit`, `parental_max_age` | El límite de edad del usuario en el origen: `parental_max_age` es la clasificación por edad más alta que el usuario puede ver (`0` solo para todos los públicos), leída solo cuando `has_parental_limit` está activado. El servidor conserva una edad entre 0 y 99. |
| `blocked_tags` | Las etiquetas bloqueadas para el usuario en el origen, 100 como máximo, cada una sin espacios sobrantes y conservada una sola vez. |
| `all_libraries`, `libraries` | El usuario ve todas las bibliotecas (`all_libraries`), o solo `libraries`, cada una un `SourceLibrary` con su `name` y las rutas raíz (`paths`) de sus carpetas tal como las ve el origen. El servidor asocia cada una a la biblioteca de Evey con el mismo nombre (sin distinguir mayúsculas), si no a aquella cuya carpeta termina con el mismo nombre de carpeta; una que no puede asociar se indica como tal. No enviar ninguno de los dos no dice nada: el servidor no ofrece entonces ningún cambio de acceso a las bibliotecas, nunca "ninguna biblioteca". |

El servidor también lee `history.users` una vez al comienzo de cada
simulación, para los idiomas, la foto, los límites parentales y las
bibliotecas que muestra en la vista previa; un fallo en ese momento solo los
deja fuera.

`ImportWatchHistory` solo se acepta entre el inicio de una simulación y su
final, que es el tiempo durante el que el servidor espera las respuestas a
`history.export`, y solo con el `source_id` de esa simulación. Solo se
ejecuta una simulación a la vez por plugin, sea cual sea su fuente; las vistas
previas de dos fuentes de un mismo plugin pueden esperar lado a lado al
administrador. No escribe nada: los registros forman la vista previa de la
simulación. Fuera de esa ventana, o para otra fuente, responde
`FAILED_PRECONDITION`, y a un lote
de más de 500 registros, de más de 50 listas de reproducción o a una lista de
más de 2000 elementos, `INVALID_ARGUMENT`. Su respuesta hace el recuento de
los registros del lote:

| Campo | Registros |
|---|---|
| `imported` | Asociados a un contenido: en la vista previa, escritos si el administrador la aplica. |
| `unmatched` | Cuyo contenido no está en las bibliotecas; se listan en el informe del administrador. |
| `skipped_user` | De un usuario de origen que el administrador no ha asociado; no se escribe nada. |
| `ignored` | Sin nada que merezca conservarse: no reproducidos, con menos de un minuto visto, y que no son ni favorito ni valoración. |

Una página del origen que falla no es el final de la biblioteca: detente y
responde con el `error`, en lugar de responder como si se hubiera enviado todo.

#### WatchRecord { #watchrecord }

Un registro es lo que un usuario de origen hizo con una película o con un
episodio.

| Campo | Contenido |
|---|---|
| `source_user_id` | El id del usuario en el servidor de origen, tal como lo listó `history.users`. |
| `kind` | `movie` o `episode`. |
| `ids` | Los ids **propios** del elemento, claves `tmdb`, `imdb`, `tvdb`: los de la película, o los del episodio. Nunca pongas aquí los ids de una serie para un episodio. |
| `show_ids` | Solo episodio: los ids de la **serie**, con las mismas claves. |
| `title`, `original_title` | El título de la película, o el título de la **serie** para un episodio, nunca el del episodio. |
| `year` | El año de la película, o el primer año de la serie; `0` si se desconoce. |
| `season`, `episode` | Solo episodio. La temporada `0` son los especiales. |
| `episode_end` | Solo episodio: el último episodio de un archivo que contiene varios (`episode` 1, `episode_end` 2); `0` en caso contrario. Un intervalo se recorta a 10 episodios. |
| `played` | El origen lo cuenta como visto. |
| `position_ms`, `duration_ms` | La posición de reanudación y la duración, en milisegundos `int32` (unos 24 días como máximo); `0` cuando no la hay o se desconoce. |
| `play_count` | Cuántas veces se ha visto. |
| `last_played_at` | Cuándo se vio por última vez, en RFC 3339 (`2023-11-14T22:13:20Z`). Déjalo vacío cuando el origen no lo sabe: nunca pongas ahí la hora de la exportación. |
| `source_item_id` | El id del elemento en el origen, para el informe. |
| `files` | Los archivos del elemento tal como los ve el origen, un `SourceFile` por versión: `path` (absoluto, en el origen), `library_relative_path` (relativo a la raíz de su biblioteca de origen, separado por `/`; vacío cuando se desconoce) y `size_bytes` (un `double`, exacto hasta 2^53; `0` cuando se desconoce). |
| `favorite` | El usuario marcó el elemento como favorito en el origen. |
| `rating` | La opinión propia del usuario, llevada a la de Evey: `1` le gusta, `-1` no le gusta, `0` ninguna. Traduce solo una opinión explícita: un origen que guarda una puntuación la convierte con una regla documentada (los plugins oficiales: solo un «me gusta» o «no me gusta» de Jellyfin; en Plex, `8` o más le gusta, por encima de `0` hasta `2` no le gusta, el resto ninguna). El servidor conserva el signo. |

Un registro puede llevar solo `favorite` o `rating`, sin reproducción: envía
así los favoritos y las opiniones del usuario, incluso para un elemento nunca
visto.

#### SourcePlaylist { #sourceplaylist }

`playlists` lleva las listas de reproducción de películas y episodios del
usuario, 50 como máximo por llamada. Un `SourcePlaylist` tiene el
`source_user_id`, su `id` en el origen, su `name` y sus `items` en orden, 2000
como máximo: cada uno un `WatchRecord` que designa el contenido como
cualquier registro (`kind`, ids, títulos, números, `files`), cuyos campos de
visionado no se leen. Una lista enviada en varias llamadas con el mismo `id`
es una sola, con sus elementos añadidos al final. El servidor asocia los
elementos como los registros, conserva el orden y cuenta los elementos que no
encuentra; las listas de un usuario de origen tienen un límite de 200.

Omite un id que el origen no tiene de verdad (`0`, `none`, una cadena vacía),
y escribe un id de IMDb en su forma `tt...`.

Lo que hace el servidor con un registro:

- **Encontrar el contenido.** Primero va el archivo: un `library_relative_path`
  igual a la ruta de un archivo de Evey relativa a la raíz de su biblioteca
  (exacta primero, después sin distinguir mayúsculas cuando solo coincide un
  archivo), si no el mismo nombre de archivo con el mismo tamaño. Un archivo
  encontrado así decide el elemento, aunque los ids del registro apunten a
  otro sitio; la vista previa cuenta esos ids divergentes a título
  informativo, y un episodio encontrado por su archivo no necesita temporada
  ni número. Sin coincidencia de archivo, una película se busca por sus ids,
  después por su título (o título original) y su año; una película sin año
  solo se encuentra por sus ids. Un episodio se busca a través de su serie
  (por `show_ids`, después por el título y el año de la serie), después por su
  temporada y su número, y por último por sus propios `ids`. Se escribe cada
  copia del contenido encontrada, en cada biblioteca. La importación nunca
  cambia los metadatos ni la identificación de Evey.
- **Conservar lo que cuenta.** Un registro no reproducido y con menos de un
  minuto visto se ignora. Una posición al 90 % o más de una duración conocida
  cuenta como reproducido. Un registro reproducido marca el elemento como
  visto, con un número de reproducciones de al menos uno, y solo conserva su
  posición cuando ha pasado el primer minuto (un nuevo visionado en curso).
- **No retroceder nunca.** Un registro nunca desmarca un elemento visto, nunca
  reduce un número de reproducciones y nunca sustituye una fecha más reciente:
  ejecutar dos veces la misma importación no cambia nada la segunda vez. Un
  registro sin `last_played_at` nunca sustituye una fecha que Evey ya tiene.
- **Frente al estado de Evey.** Por perfil y contenido, visto sigue visto si
  cualquiera de los dos lados lo dice; la posición de reanudación es la de la
  importación solo cuando su fecha es estrictamente más reciente que la de
  Evey, si no se queda la de Evey; el número de reproducciones es el mayor de
  los dos, y uno más que el de Evey cuando es la importación la que marca el
  contenido como visto; la fecha de última reproducción es la más tardía. Un
  contenido cuyo resultado es el estado de Evey tal cual no se escribe.
- **Opcional, por usuario.** Además del historial, el administrador elige
  por usuario de origen qué más escribe la aplicación, cada cosa desmarcada
  por defecto: favoritos (añadidos, nunca quitados), «me gusta» (solo donde
  el perfil no tiene opinión; otra opinión en Evey se conserva), listas de
  reproducción (por nombre en el perfil: creada como lista manual con los
  elementos encontrados en orden, o completada con los elementos encontrados
  que le faltan; una lista inteligente con ese nombre se deja tal cual; el
  límite de 500 elementos de Evey se mantiene), la foto (sustituye a la del
  perfil), los límites parentales (la edad y las etiquetas bloqueadas del
  origen sustituyen a las del perfil, control parental activado; el PIN y la
  marca de perfil infantil nunca se tocan, así que en un perfil sin PIN que
  no es infantil el límite solo surte efecto cuando se define un PIN) y el
  acceso a las bibliotecas (del usuario de Evey, cada uno de sus perfiles:
  restringido a las bibliotecas asociadas, o abierto a todas; no se ofrece
  cuando dos usuarios de origen asociados a un mismo usuario de Evey no
  coinciden).
- **Exactamente lo que se mostró.** La aplicación escribe los valores de la
  vista previa, y rechaza toda la importación (`FAILED_PRECONDITION`) cuando
  la vista previa tiene más de una hora, cuando cambió la asociación de un
  usuario que incluye, cuando un estado de visionado que cubre cambió en Evey
  desde que se calculó, o cuando cambió un perfil, un usuario o una lista de
  reproducción en los que escribe. Un favorito o un «me gusta» puesto en Evey
  entretanto simplemente se conserva. Una categoría pedida para un usuario
  excluido, desconocido o sin nada que hacer se rechaza (`INVALID_ARGUMENT`).

### Almacén de datos { #data-store }

Cada plugin tiene un almacén clave/valor persistente, sin ningún permiso que
declarar: cursores, cachés, la hora de la última sincronización, cualquier
cosa que haya que recordar entre reinicios. Los valores son cadenas opacas;
codifica tú el JSON. El id del plugin sale del socket autenticado, así que un
plugin solo lee y escribe en su propio espacio de nombres, y todo el almacén
se borra con el plugin.

| Método | Para qué |
|---|---|
| `SetData(key, value)` | Crear o sustituir un valor. |
| `GetData(key)` | Devuelve `value` y `found`. |
| `DeleteData(key)` | Quitar una clave. |
| `ListDataKeys()` | Las claves del plugin. |

**Nunca guarde un secreto aquí.** El almacén de datos se guarda en claro en
la base de datos. Una clave de API, una contraseña o un token van en un
campo de `config_schema` marcado como secreto (`type: password`, o
`secret: true`): el servidor los cifra en reposo.

Este almacén es global para el plugin. Los datos **por usuario** (una
preferencia de la persona que mira el widget) se guardan del lado de la interfaz,
con el permiso `prefs` que se explica más abajo.

## API de la interfaz { #frontend-api }

Un módulo de interfaz se ejecuta en un marco con un origen opaco, bajo una
política `default-src 'none'`: sin acceso a la página anfitriona, a sus
cookies ni a su almacenamiento, sin formularios, sin ventanas emergentes, y
con un `connect-src` limitado a los hosts de `external_fetch` por `https`.
Todo lo demás pasa por `window.evey`, inyectado antes de que el módulo se
ejecute. El mismo módulo funciona sin cambios en la aplicación web y en las
aplicaciones móvil y de televisión.

### `evey.onInit(callback)` { #eveyoninitcallback }

Se llama una vez con el contexto que envía la página anfitriona; un callback
registrado después de que llegue el contexto se llama en el acto.

```js
evey.onInit(function (data) {
  // data.config          - los valores de configuración del plugin (config_schema)
  // data.context         - el contexto del host
  // data.locale          - el idioma activo, p. ej. "en-US"
  // data.theme           - "dark" o "light"
  // data.surface         - "web", "mobile" o "tv"
  // data.suggestedHeight - solo home.section: la altura (px) que recomienda la página anfitriona
  // data.viewportHeight  - solo tv: la altura del panel en dp
});
```

### `evey.navigate(path)` { #eveynavigatepath }

Lleva la aplicación anfitriona a `path`. Solo se siguen los prefijos
`/home`, `/library`, `/media`, `/player`, `/settings` y `/search`; todo lo
demás (la zona de administración, el inicio de sesión, una URL absoluta) se
descarta sin avisar.

### `evey.openExternal(url)` { #eveyopenexternalurl }

Abre una página pública de catálogo en una pestaña nueva del navegador: una
dirección `https` de `themoviedb.org` o `imdb.com`, nada más (cualquier otra
dirección se descarta sin avisar). La pestaña solo se abre tras un clic en el
marco del plugin, así que un plugin no puede abrir páginas por su cuenta. Solo
en la web: las apps de teléfono y TV la ignoran. Un Evey anterior no tiene
esta llamada; compruebe `typeof evey.openExternal === "function"` antes de
mostrar un enlace.

### `evey.toast(level, message)` { #eveytoastlevel-message }

Muestra un aviso emergente en la interfaz anfitriona. `level` es
`"success"`, `"error"` o `"info"`; `message` es texto plano, cortado a 200
caracteres; se muestran como mucho 3 avisos por segundo.

### `evey.resize(height)` { #eveyresizeheight }

Pide que el slot mida `height` píxeles de alto, limitado entre 50 y 800. `0`
pliega el slot: un widget sin nada que mostrar no ocupa sitio. Un widget
`home.section` se abre a `data.suggestedHeight` sin hacer nada: la página
anfitriona conoce la superficie en la que ha colocado tu widget y recomienda la altura
que tiene ahí un widget del inicio, así que todos los widgets salen del mismo
tamaño. Cambia el tamaño solo si tienes un motivo concreto.

### `evey.prefs.*` (permiso `prefs`) { #eveyprefs-permission-prefs }

Las preferencias del usuario actual en el espacio de nombres propio del
plugin, ligadas a (este plugin, este usuario) por el token que la página
anfitriona guarda para el marco. Cada llamada devuelve una promesa; si falta
el permiso, se rechaza. Las preferencias se guardan en claro, como el almacén
de datos: nunca ponga un secreto en ellas.

```js
await evey.prefs.set("units", "celsius");
const { value, found } = await evey.prefs.get("units");
const all = await evey.prefs.list();        // [{ key, value }]
await evey.prefs.delete("units");
```

### `evey.media.*` (permiso `public`) { #eveymedia-permission-public }

Una versión segura de los elementos multimedia: id, título, tipo, año,
resumen, URL del póster y los ids públicos de catálogo de una película o una
serie (`tmdbId`, `0` si se desconoce, e `imdbId`, vacío si se desconoce), para
que un plugin pueda enlazar a su página de TMDB o IMDb. Nunca un flujo, y ni
ruta ni tamaño de archivo salvo que el plugin tenga también `media.files`
(abajo).

```js
const item  = await evey.media.get(id);
const page  = await evey.media.list({ libraryId });  // { items, total }
const data  = await evey.media.poster(id);  // el póster como URL data:
```

`list` devuelve una página de 500 elementos como máximo, todos los tipos
mezclados (series, temporadas, episodios...) salvo que `type` la limite. Un
plugin que necesita toda la biblioteca pide un tipo y recorre las páginas
hasta tener `total` elementos:

```js
const page = await evey.media.list({ type: "MEDIA_ITEM_TYPE_MOVIE", page: 2, pageSize: 500 });
```

Con el permiso `media.files`, y solo cuando quien mira es administrador, cada
elemento lleva también `filePath`, `fileSize` (una cadena, como todo número
de 64 bits de la API) y `quality`: `width`, `height`, `videoCodec`, `hdrType`
(vacío en SDR), `bitDepth`, `bitrate` (bits por segundo), `durationMs`,
`container`, `audioCodec` y `audioChannels`, de la primera pista de vídeo y
de la pista de audio por defecto. Para cualquier otra persona el token se emite sin ese
permiso y esos campos quedan vacíos: un módulo que ve todo el mundo no
debe contar con ellos, su sitio es el slot `admin.nav`.

`poster` devuelve una URL `data:` porque la política del marco prohíbe cargar
una imagen directamente desde el servidor; úsala como fuente de un `<img>` o
como textura.

### `evey.media.gaps()` (permiso `media.gaps`) { #eveymediagaps-permission-mediagaps }

Lo que les falta a las bibliotecas, calculado por Evey: los episodios ya
emitidos de las series presentes que no están, y las películas ya estrenadas
de las sagas empezadas. Evey averigua lo que contiene una serie o una saga en
TMDB por su cuenta, a su ritmo (una respuesta guardada se renueva al cabo de
una semana); un plugin nunca llama a TMDB, lee el resultado.

```js
const { series, sagas } = await evey.media.gaps();
// series: [{ seriesId, title, year, tmdbId, imdbId, fromCatalog, seasons: [{ season,
//   whole, episodes: [{ episode, title, airDate }] }] }]
// sagas: [{ collectionId, name, tmdbId, owned,
//   missing: [{ title, releaseDate, posterUrl, tmdbId }] }]
```

Solo cuenta lo que ya ha salido: un episodio o una película sin fecha, o con
fecha posterior a hoy, todavía no falta, y los especiales (temporada 0) quedan
fuera. Una serie que TMDB no conoce se lista según los huecos de su propia
numeración (`fromCatalog` falso): episodios que faltan por debajo del más alto
presente, temporadas que faltan por debajo de la más alta presente (`whole`,
sin lista de episodios). Solo en la sesión de un administrador, como
`media.files`.

`tmdbId` (una serie, una saga, cada película que falta) e `imdbId` (una serie)
son los ids públicos de catálogo, `0` o vacío si se desconocen, para que un
hallazgo pueda enlazar a su página de TMDB o IMDb.

### `evey.media.trash(ids)` (permiso `media.trash`, solo en el slot `admin.nav`) { #eveymediatrashids }

Pide a Evey que mueva archivos a la papelera de su biblioteca. El plugin solo
pide: Evey muestra su propia confirmación, hecha con su propio registro de
cada elemento (título, año, ruta, tamaño, calidad), nunca con lo que envió el
plugin, y nada se mueve hasta que el administrador dice que sí ahí.

```js
const res = await evey.media.trash([id1, id2]);
// { trashed: [{ id, trashedPath, pending }], failed: [{ id, message }] }
```

Si dice que sí, cada archivo va, con sus subtítulos y su `.nfo`, a
`.evey-trash` en la raíz de su biblioteca, bajo la misma ruta relativa, y el
elemento sale de Evey. No se borra nada del disco: el administrador vacía esa
carpeta, y un archivo devuelto a su sitio vuelve con el siguiente escaneo.
Solo películas y episodios: una serie es una carpeta. La promesa se rechaza
con `cancelled` cuando el administrador dice que no, y con `method not
permitted` en cualquier sitio que no sea una página `admin.nav` de un plugin
con `media.trash` en el navegador (las apps de teléfono y TV aún no lo
ofrecen). Un rechazo por archivo (montaje de solo lectura, archivo ya
desaparecido) vuelve en `failed`. `pending` es verdadero cuando el archivo
se copia en segundo plano a una papelera en otro disco: el elemento sigue en
`evey.media.list` hasta que la copia está completa, y los administradores
reciben una notificación en cualquier caso.

`evey.media.restore(paths)` lo deshace, con la misma regla: a partir de los
valores `trashedPath`, Evey devuelve cada archivo y sus subtítulos a su sitio
y escanea la biblioteca, así que el título vuelve, como una entrada nueva
reconocida otra vez por su nombre (el estado de reproducción de la entrada
anterior no se recupera). Devuelve `{ restored: [{ trashedPath, restoredPath
}], failed: [...] }`; Evey rechaza cualquier ruta fuera de una papelera de
biblioteca, y un sitio ocupado de nuevo. Sin confirmación: no destruye nada.

### `evey.assets.read(path)` { #eveyassetsreadpath }

Lee uno de los archivos de `web_root` del propio plugin, por ruta relativa,
como URL `data:`: un archivo que el backend escribió mientras funcionaba se
puede usar en el marco sin problemas de origen cruzado. Solo se puede llegar
a los archivos del propio plugin.

### `evey.config.save(values)` (solo en el slot `admin.plugin.config`) { #eveyconfigsavevalues }

Escribe la configuración de servidor del plugin, los valores que un
administrador fija según `config_schema`. Las claves dadas se fusionan con la
configuración guardada, las demás claves se quedan como están, y el servidor
valida el resultado contra el esquema exactamente igual que con el formulario
generado. Los valores son cadenas, como en el formulario. La promesa se
resuelve con `{ values }`, la configuración tal como queda guardada (campos
secretos enmascarados), y se rechaza con el mensaje del servidor cuando se
rechaza un valor. En cualquier sitio que no sea `admin.plugin.config`, la
llamada se rechaza.

```js
await evey.config.save({ city: "Brest", lat: "48.39", lon: "-4.49" });
```

Los valores actuales llegan a `onInit` como `config`, como en todos los slots.

### En un televisor { #on-a-television }

La aplicación de televisión ejecuta el módulo en un WebView, y algunas cosas
que son ciertas en un navegador dejan de serlo ahí:

- **No calcules el tamaño a partir de tu propia ventana.** Dentro del
  WebView, `window.innerHeight` es el slot que la página anfitriona acaba de
  darte. Calcula el tamaño a partir de `data.viewportHeight` o
  `data.suggestedHeight`.
- **Ni foco ni puntero.** El widget nunca recibe el foco de la cruceta y no
  hay efecto al pasar por encima; todo lo interactivo corresponde a las
  superficies web y móvil.
- **Aleja el texto de los bordes.** Los televisores recortan los bordes de la
  imagen (overscan): deja libre alrededor de un 5 % de la anchura y de la
  altura por cada lado.
- **Prueba WebGL en un aparato real.** Un shader se ejecuta en la GPU y el
  controlador del aparato, no en los de tu ordenador; mantén acotadas las
  coordenadas del ruido. [eveyproject/evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) es el widget de
  referencia para todo lo anterior.

## Slots { #slots }

| Slot | Dónde aparece |
|---|---|
| `home.section` | Una sección de contenido en la página de inicio |
| `home.hero` | La zona del banner principal de la página de inicio |
| `library.sidebar` | Un panel lateral en las vistas de biblioteca |
| `media.detail.sidebar` | Un panel lateral en la página de detalle de un medio |
| `player.overlay` | Una capa sobre el reproductor de vídeo |
| `settings.user.appearance` | La sección de apariencia de los ajustes del usuario |
| `sidebar.bottom` | La parte de abajo de la barra lateral de navegación principal |
| `admin.nav` | Una entrada en el menú de administración que abre la página propia del plugin |
| `admin.plugin.config` | El panel de configuración propio del plugin, en su tarjeta de la pantalla de plugins de administración |

`admin.nav` y `admin.plugin.config` son los únicos slots de la zona de
administración. Ninguno inyecta nada en las pantallas de administración
existentes: `admin.nav` añade una entrada de menú que abre la página del
plugin en el mismo marco con sandbox, en una ruta reservada a los
administradores; `admin.plugin.config` ocupa el lugar del formulario generado
a partir de `config_schema`, dentro de la tarjeta del propio plugin, para un
valor que un campo simple no sabe elegir bien (una ciudad entre homónimas, por
ejemplo). Pedir cualquiera de los dos aparece en la diferencia que se muestra
para dar el consentimiento. Cualquier otro slot `admin.*`, `login.*`,
`setup.*` y `profile.security.*` se rechaza al instalar.

## Capacidades { #capabilities }

Una capacidad declara el papel que el plugin dice cumplir:
`metadata.provider`, `media.read`, `media.write`, `webhook.receiver` o
`notification.sender`. El instalador comprueba el nombre, el administrador ve
la lista en la vista previa y cualquier añadido al actualizar, y el Panel de
seguridad la registra. El servidor encamina según una de ellas:
un `metadata.provider` recibe las [peticiones de metadatos](#metadata-requests)
y puede llamar a `UpdateMetadata`. Las demás no encaminan nada hoy; un
`webhook.receiver` no recibe ninguna petición entrante. Lo que un plugin
puede hacer de verdad lo deciden sus **permisos**.

## Permisos de la interfaz { #permissions-of-the-interface }

`public` y `prefs` se declaran en `permissions` como los demás. No conceden
nada al proceso del backend; desbloquean `evey.media.*` y `evey.prefs.*` en
el marco. El marco nunca tiene un token: la página anfitriona emite un token
de cinco minutos limitado a (plugin, usuario) y hace de intermediaria en las
llamadas, y el servidor rechaza por defecto cualquier método que no nombren
los alcances del token
([ADR-0012](https://github.com/eveyproject/evey/blob/master/docs/adr/0012-plugin-token-deny-by-default.md)).

!!! note "Lo que un plugin nunca puede pedir"
    `admin.*`, `auth.*`, `system.*`, `user.write` y `library.write` están
    bloqueados sin excepción: un manifiesto que los nombra se rechaza, un
    token nunca puede llevarlos y los métodos de administración rechazan un
    token de plugin, tenga los alcances que tenga.

## Ejemplos { #examples }

`examples/plugins/` contiene plugins que funcionan con el formato actual del
manifiesto: plantillas de inicio en Node.js y Python (`nodejs-example`,
`python-example`), un proveedor de metadatos (`metadata-example`), un
receptor de webhooks (`webhook-receiver`), el almacén de datos con los
permisos `public` y `prefs` y el slot `admin.nav` (`data-demo`) y un recorrido
por todos los tipos de campo de `config_schema`, con una página `admin.nav`
(`config-demo`). `make plugin-zips` los empaqueta todos. Los plugins y temas
del proyecto - el widget del tiempo, CShell, Dark Blue y los demás - viven cada
uno en su propio repositorio bajo [eveyproject](https://github.com/eveyproject).

<!-- sources
manifest fields, validation: internal/domain/plugin/model.go - PluginManifest, Validate, validateWebRoot, validateSrcUnderWebRoot, IsSecretConfigField ; internal/adapters/driven/pluginrunner/manifest.go - Parse, validateManifest, validateExternalFetch ; capabilities.go - KnownCapabilities, KnownPermissions
runtimes: internal/adapters/driven/pluginrunner/runtime_availability.go - CheckEntrypoint ; launchers: runner_start.go - resolveCommand ; launcher_resolve.go - lookupLauncher
config field types: frontend/apps/web/src/features/admin/PluginCard.tsx ; examples/plugins/config-demo/plugin.yaml
secrets masked: internal/adapters/driving/grpcapi/admin_plugin.go (SecretMask)
env vars, Initialize call: internal/adapters/driven/pluginrunner/runner_start.go ; ipc_client.go - Initialize, Shutdown, HealthCheck, OnEvent ; runner_control.go - SendEvent (no caller)
api version: internal/adapters/driving/pluginhost/compat/compat.go - Notification, Answer, EmitPayload, MediaItem, MediaStream ; json.go - DecodeObject, MaxBytes ; proto/plugin/v1/plugin_api.proto - EventNotification, EventResponse, MetadataResult, HistoryUsersResult, HistoryExportResult ; internal/domain/plugin/api_usage.go ; internal/adapters/driving/grpcapi/admin_plugin.go (deprecated_api) ; frontend/apps/web/src/features/admin/PluginCard.tsx (Deprecated API badge)
import matching: internal/app/historyimport
import extras, playlists, parental, libraries: internal/app/historyimport/extras.go - previewExtras, resolveSourceLibraries, gatherExtras, lockExtras, writeExtras, maxPlaylistItems ; ingest.go - IngestBatch, ingestPlaylists, foldRating, maxPlaylistsPerUser ; internal/adapters/driving/pluginhost/import.go - MaxPlaylistsPerCall, MaxPlaylistItems ; compat/compat.go - maxHistoryUserTags ; internal/adapters/driven/postgres/history_import_extras.go
peer auth, rate limit: internal/adapters/driving/pluginhost/host_server.go - makePluginAuthInterceptor, pluginRPCRatePerMin ; peer_creds.go
host RPCs and permissions: internal/adapters/driving/grpcapi/plugin_interceptor.go ; fetch_lan.go - FetchLan ; import.go - ImportWatchHistory ; pluginhost/host_server.go - Log, GetConfig, SetConfig (maxConfigKeys, maxConfigKeyLen, maxConfigValueLen), EmitEvent (pluginEmittedEvent.EventName), GetMediaItem, GetMediaStreams, ListMediaItems, mediaItemToProto, UpdateMetadata (maxPluginTextField, normalizePluginLocale, library.CheckPluginTextQuota: MaxPluginTextLocalesPerItem, MaxPluginTextRows, MaxPluginTextBytes), GetUserPreferences (Unimplemented), UnimplementedHostServiceServer ; fetch.go - Fetch, maxFetchBytes, fetchTimeout
proto: proto/plugin/v1/plugin_api.proto - PluginService, HostService, InitRequest, FetchRequest, FetchResponse, MediaItem
frame policy: internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy ; frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc, ALLOWED_NAV_PREFIXES, SLOT_MAX_HEIGHT, clampSlotHeight, TOAST_MAX, TOAST_WINDOW_MS, TOAST_MAX_LENGTH ; frontend/packages/client/src/web/PluginIframe.tsx - MIN_SLOT_HEIGHT, suggestedSlotHeight ; frontend/packages/client/src/native/PluginWebView.tsx (surface)
bridge: frontend/packages/client/src/plugins/bridgeScript.ts - EveyBridge ; pluginRpc.ts - pluginRequestFor
slots: internal/domain/plugin/slots.go - AllowedSlots
token, deny by default: internal/app/plugin/token_service.go - PluginTokenTTL ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes, forbiddenPrefix ; docs/adr/0003-plugin-scoped-tokens.md ; docs/adr/0012-plugin-token-deny-by-default.md
examples: examples/plugins/* ; Makefile - plugin-zips
-->
