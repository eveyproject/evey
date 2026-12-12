---
source_sha: 5d567772fdacb82a9f45a4a00b4237ce5e76f99558e7cca5be7963566e9dc73b
reviewed: true
---
# Permisos y slots { #permissions-and-slots }

Para quien crea plugins: lo que puede declarar un manifiesto, lo que
comprueba el instalador y las reglas que se aplican a un plugin mientras
funciona. El catálogo de abajo es la lista entre la que elegir; cómo aísla
el servidor a un plugin, y lo que ese aislamiento no puede impedir, se explica en
[Sandbox de plugins y modelo de amenazas](../SECURITY.md).

## Lo que se comprueba al instalar { #what-is-checked-at-install }

Un plugin se rechaza al instalarlo cuando:

- su origen no es ni un ZIP subido ni un enlace `https://`: una ruta del
  servidor y un enlace `http://` simple se rechazan (consulta
  [De dónde viene el paquete](../SECURITY.md#where-the-package-comes-from));
- falta `kind`, o no es ni `plugin` ni `theme`;
- a un `kind: plugin` le falta `language` o `entrypoint`, o un `kind: theme`
  los declara, o declara `permissions` o `capabilities`;
- un permiso o una capacidad es desconocido;
- un módulo de interfaz apunta a un slot que no está en la
  [lista de slots](#slot-whitelist);
- una entrada de `external_fetch` incumple las
  [reglas de las peticiones externas](#external-fetch-rules), o se declara
  `network` sin ninguna entrada;
- el ZIP incumple los [límites de extracción](../SECURITY.md#zip-extraction);
- el análisis estático encuentra un patrón crítico, o un aviso que el
  instalador trata como tal (deserialización insegura, ofuscación). Los
  binarios compilados, los archivos comprimidos incrustados y el código nativo
  se rechazan salvo que el manifiesto declare `native-binary`.

Los comentarios se eliminan antes del análisis, así que una línea comentada no
se señala. Las categorías están en
[Sandbox de plugins y modelo de amenazas](../SECURITY.md#static-analysis).

Antes de instalar, el administrador ve los permisos y las capacidades
declarados, y lo que ha encontrado el análisis; los slots, los hosts y la
firma se muestran al actualizar y en el Panel de seguridad. Nada de lo que declara un
plugin se concede sin avisar.

## Las condiciones en las que funciona el plugin { #what-the-plugin-runs-under }

Declare lo que declare el manifiesto:

- el plugin ve su propia carpeta, no los datos del servidor;
- no tiene acceso directo a la red: un plugin con el permiso `network` llega
  a los hosts de su lista `external_fetch` a través de la llamada `Fetch` del
  servidor, y a nada más; con `network.lan`, llega además, a través de
  `FetchLan`, a los servidores de la red del administrador a los que el
  administrador le ha dado acceso;
- sin `subprocess`, no puede lanzar procesos hijos (los hilos sí funcionan);
- funciona con unos límites de recursos que el administrador puede ajustar:
  por defecto, 256 MiB de memoria, 64 procesos e hilos, 100 MiB de disco para
  su carpeta y una prioridad de CPU más baja.

Firmar es opcional mientras desarrollas. Cómo firmar un plugin, y la política
de firmas que puede imponer un servidor:
[Escribir un plugin](dev-setup.md#7-sign-your-plugin).

## Catálogo de permisos { #permissions-catalog }

Un permiso se declara en `permissions`; cualquier otro valor hace que se
rechace la instalación. Recibir webhooks (`webhook.receiver`) y aportar
metadatos (`metadata.provider`) son capacidades, que se declaran en
`capabilities`: consulta la
[Referencia de la API de plugins](api-reference.md#capabilities).

| Permiso | Lo que concede |
|---|---|
| `network` | El backend puede llamar a `Fetch`. Tiene que ir con una lista `external_fetch` no vacía; sin ella, se rechaza la instalación. El proceso en sí sigue sin tener ningún socket. |
| `network.lan` | El backend puede llamar a `FetchLan`, hacia los servidores de la red del administrador a los que el administrador da acceso después de la instalación, cada uno una fuente con su propia dirección y su propia clave. El manifiesto no nombra ningún host. Sin acceso concedido, se rechaza cada llamada. Ver [Reglas de destino LAN](#lan-destination-rules). El manifiesto debe listar en `lan_routes` las llamadas que el plugin hace allí. |
| `history.import` | El backend puede llamar a `ImportWatchHistory` y recibe los eventos `history.users` e `history.export`, solo mientras el administrador prepara o ejecuta una importación para este plugin. Ver [Importación del historial de visionado](api-reference.md#watch-history-import). |
| `subprocess` | El backend puede lanzar procesos hijos. Sin él, el filtro del núcleo del lanzador rechaza `fork`, `vfork` y `clone` sin `CLONE_THREAD`, y la capa seccomp rechaza `execve` en los plugins interpretados. Los hilos siguen funcionando en ambos casos. El administrador ve un aviso específico. |
| `native-binary` | El paquete puede incluir `.so`, `.dll`, `.exe`, `.wasm`, `.jar`, archivos comprimidos incrustados o código nativo que el análisis no puede leer. El administrador ve ese código opaco y tiene que aceptarlo. Obligatorio para un plugin `go`. |
| `filesystem` | Intención declarada de tocar el sistema de archivos fuera de la carpeta del plugin. Se registra y se muestra al administrador; el sandbox no da acceso a ningún archivo fuera de la carpeta del plugin, se declare lo que se declare. |
| `media.read` | `GetMediaItem` y `ListMediaItems` en el servidor: la ficha completa del medio. |
| `media.write` | `UpdateMetadata` en el servidor, para un plugin que también declara la capacidad `metadata.provider`. |
| `api.library` | Las mismas llamadas de lectura de medios que `media.read`. |
| `api.user` | Pone los identificadores del usuario y del perfil que están viendo en la petición de una [interfaz nativa](native-ui.md#answer-the-request). Reservado también para `GetUserPreferences`, que hoy no se sirve. |
| `api.metadata` | La misma llamada `UpdateMetadata` que `media.write`, con la misma condición de capacidad. |
| `notification.sender` | Reservado para `SendNotification`, que hoy no se sirve. |
| `public` | La interfaz puede leer una versión segura de los elementos multimedia (id, título, tipo, año, resumen, póster), nunca rutas ni flujos. Consulta [`evey.media.*`](api-reference.md#eveymedia-permission-public). |
| `media.files` | Añade la ruta y el tamaño del archivo de cada elemento a lo que devuelve `public`. El token solo lo lleva si quien mira es administrador; para cualquier otra persona se quita al emitir el token. Una ruta nombra las carpetas del servidor, así que el administrador lo ve en el consentimiento de instalación. |
| `media.gaps` | La interfaz puede leer lo que les falta a las bibliotecas (episodios emitidos de series presentes, películas estrenadas de sagas empezadas), calculado por Evey a partir de lo que guardó de TMDB. Nunca una llamada a TMDB por parte del plugin. El token solo lo lleva si quien mira es administrador. En su página `admin.nav`, la interfaz también puede pedir a la página anfitriona el póster de una película que falta: consulta la nota sobre los pósteres más abajo. |
| `media.trash` | En su página `admin.nav`, la interfaz puede pedir a Evey que mueva archivos a la papelera de la biblioteca. Nunca un alcance de token: la página anfitriona muestra la confirmación propia de Evey, con los registros de Evey, y solo el sí del administrador llama al endpoint de admin, con su sesión. Los archivos se mueven a `.evey-trash`, y una llamada pide 200 como máximo. En la misma página puede listar lo que contienen las carpetas papelera (rutas, tamaños, nombres de las bibliotecas: solo en la sesión de un administrador), devolver archivos a su sitio y pedir a Evey que borre definitivamente del disco archivos de la papelera. Borrar es otra vez solo una petición: Evey lee la papelera él mismo, muestra su propia confirmación a partir de esa lista (número de archivos, espacio liberado, los archivos, los 500 primeros cuando hay más, con un recuento que siempre los cubre todos, y que no se puede deshacer) y borra solo lo que el administrador confirmó allí, y solo dentro de una papelera de biblioteca. El plugin nunca borra un archivo, nunca elige lo que dice la confirmación y no puede responderla. |
| `media.request` | En su página `admin.nav`, la interfaz puede pedir a Evey que solicite películas que faltan en las bibliotecas. Solo pide, y solo ahí: nunca un alcance de token, y rechazado en cualquier otro slot. El plugin nombra las películas por su id de TMDB y nada más; la página anfitriona muestra la confirmación propia de Evey, construida a partir de la resolución de cada id por Evey (título, año, póster, las películas que dejará fuera y por qué), y solo el sí del administrador ahí crea las solicitudes, en la sesión del administrador, ya aprobadas en su nombre. Las automatizaciones de solicitudes aprobadas las envían después a las herramientas del administrador: el plugin nunca llega a esas herramientas, nunca elige lo que dice la confirmación y no puede responderla. Solo películas, 50 por llamada. Consulta [`evey.media.request`](api-reference.md#eveymediarequestitems-permission-mediarequest-slot-adminnav-only). |
| `media.merge` | En su página `admin.nav`, la interfaz puede pedir a Evey que fusione dos entradas de una misma serie: los archivos de episodios de una se mueven a la carpeta de la otra, y la entrada vaciada sale de la biblioteca. Solo pide, y solo ahí: nunca un alcance de token, y rechazado en cualquier otro slot. El plugin nombra las dos entradas por su id y nada más; la página anfitriona muestra la confirmación propia de Evey, construida a partir de la vista previa calculada por Evey (las dos entradas con su título, su año y su carpeta, cada archivo que se moverá y adónde, los episodios que se quedan y por qué), y solo el sí del administrador ahí mueve los archivos, en la sesión del administrador. Los archivos se mueven dentro de una sola biblioteca y no se elimina ninguno. El plugin nunca mueve un archivo, nunca elige lo que dice la confirmación y no puede responderla. Consulta [`evey.media.mergeSeries`](api-reference.md#eveymediamergeseriespair-permission-mediamerge-slot-adminnav-only). |
| `prefs` | La interfaz puede leer y escribir las preferencias del usuario actual en el espacio de nombres propio del plugin. Consulta [`evey.prefs.*`](api-reference.md#eveyprefs-permission-prefs). |
| `hardware.gpu` | El proceso recibe el nodo de renderizado DRM del servidor (el `renderD1xx` real, nunca un nodo card). Es una superficie de ataque del controlador del núcleo y una frontera de memoria de la GPU compartida con el transcodificador: una GPU bloqueada puede atascar la transcodificación. Sin él, los nodos de la GPU quedan totalmente fuera de la lista permitida de Landlock; con él, el lanzador añade una regla `IOCTL_DEV` limitada a ese único archivo (Landlock ABI 5 o posterior; en núcleos más antiguos, el acceso en lectura y escritura basta para enviar comandos). El Panel de seguridad muestra un aviso crítico una vez instalado el plugin. Concédelo solo a plugins que ejecutarías fuera de un sandbox. |

**Las confirmaciones que pide un plugin.** `media.trash`, `media.request` y
`media.merge` terminan en un diálogo que Evey dibuja por sí mismo. El diálogo nombra al
plugin que pide, con el nombre con el que Evey lo lista, nunca con una cadena
enviada por el plugin, y solo hay uno abierto a la vez. Dos protecciones
impiden que un plugin dirija la respuesta. El botón de confirmación permanece
desactivado cerca de un segundo tras abrirse el diálogo, para que un clic que
el plugin preparó para otra cosa no pueda caer sobre él. Tras un no, el
mismo plugin no puede abrir otra confirmación durante dos segundos (la
llamada se rechaza): no puede pedir una y otra vez hasta que el administrador
ceda. Salir de la página, o pasarla a otro plugin, cierra un diálogo
pendiente como un no; una acción ya confirmada llega hasta el final y el
plugin recibe su resultado real.

**Los pósteres que la página anfitriona descarga para un plugin.** Un marco no puede
cargar una imagen de otro host; por eso dos llamadas del puente hacen que la
página anfitriona la descargue y la entregue como URL `data:`.
`evey.media.trashedPoster` (permiso `media.trash`) lee el póster que Evey
conservó de un archivo de la papelera, desde el propio servidor de Evey, en
la sesión del administrador. `evey.media.catalogPoster` (permiso
`media.gaps`) es la única llamada que hace que el navegador del administrador
contacte con otro host; por eso acepta una sola forma de URL y nada más:
`https://image.tmdb.org/t/p/<size>/<file>`, un único nombre de archivo con
extensión de imagen. Evey nunca descarga la cadena que envió el plugin:
reconstruye la URL a partir del nombre de archivo, al tamaño que él elige, no
envía cookie ni referente, no sigue ninguna redirección y solo acepta una
imagen de tamaño acotado. El nombre de archivo es todo lo que elige un
plugin. Puede hacer que la página anfitriona descargue un archivo de póster de ese
único host de imágenes; no puede hacerle llamar a la API de Evey en la sesión
del administrador, contactar con una máquina de la red local ni con ningún
otro sitio. Lo que recibe a cambio es la imagen, o que no hay ninguna.

## Reglas de las peticiones externas { #external-fetch-rules }

Se declaran en `external_fetch: [...]` y se comprueban al instalar
(`validateExternalFetch`). Es todo o nada: una sola entrada no válida hace
que se rechace toda la instalación.

Una entrada es un **nombre de host**. Un prefijo de esquema y una ruta final se
descartan al analizar; solo se guarda el nombre de host. Los hosts coinciden
exactamente y un comodín `*.example.com` se rechaza en la instalación. Una entrada
sin puerto solo permite los puertos 80 y 443; `host:port` solo permite ese puerto.

| Entrada | Válida | Motivo |
|---|---|---|
| `api.tmdb.org` | Sí | Nombre de host exacto, la forma normal |
| `https://api.tmdb.org` | Sí | El esquema y la ruta se descartan al analizar, se guarda el nombre de host |
| `api.example.com:8443` | Sí | Ese host solo en el puerto 8443 |
| `*.tmdb.org` | No | Los comodines se rechazan en la instalación; lista cada host |
| `*` | No | Un comodín solo se rechaza |
| `192.168.1.1`, `::1` | No | Las direcciones IP literales se rechazan, en las dos familias |

Mientras funciona, el intermediario del servidor añade sus propios límites,
que el manifiesto no puede ampliar: solo `http` y `https`, solo `GET` y
`HEAD`, el host de destino se compara con tu lista sin distinguir mayúsculas
de minúsculas, el puerto de destino se compara con la entrada (80 o 443 si no
declara puerto), las direcciones
privadas o reservadas se rechazan después de la resolución DNS, el cuerpo se
limita a 8 MiB y la petición a 20 segundos. Las redirecciones se vuelven a
comprobar con la lista, con la regla de puertos y con la regla de direcciones.

La misma lista de hosts es el `connect-src` del marco del plugin, con el
prefijo `https://`: un widget puede llamar directamente a esos hosts, solo por
`https`.

## Reglas de destino LAN { #lan-destination-rules }

`network.lan` permite a un plugin llegar a servidores de la red del
administrador, como un Jellyfin o un Plex en `192.168.1.10`. Cada servidor
con acceso concedido es una *fuente* del plugin, con su propio id, etiqueta,
dirección, clave y tipo de servidor; un plugin tiene 16 como máximo. El
manifiesto no nombra ningún host: el administrador escribe la dirección de
cada servidor en la página del plugin después de la instalación, ve a qué se resuelve y, en
HTTPS, la huella de la clave pública de su certificado, y confirma ambas cosas
([Dar a un plugin acceso a un servidor de tu red](../plugins.md#give-a-plugin-access-to-a-server-of-your-network)).
Solo esa confirmación escribe el acceso concedido; el plugin no puede ni
leerlo ni cambiarlo. El plugin nombra la fuente de cada petición con su
`source_id`, que el servidor le da en los eventos `history.users` y
`history.export`; uno vacío solo se acepta cuando el plugin tiene exactamente
una fuente.

Lo que el plugin puede llamar allí lo fija su manifiesto. La clave que añade
el servidor suele abrir toda la herramienta (en Radarr también borra una
película con sus archivos): por eso el manifiesto lista en `lan_routes` cada
llamada que hace el plugin, un método (`GET`, `HEAD` o `POST`) y un prefijo
de ruta: `POST /api/v3/movie`, `GET /api/v3/rootfolder`. El administrador
lee la lista en la página del plugin al conceder una fuente, y una
actualización que añade una ruta espera a un administrador. El servidor
rechaza cualquier otra llamada antes de que salga, también para un plugin
que solo lee (una importación desde Jellyfin o Plex):

- el método debe ser el de una ruta (una ruta `GET` cubre también `HEAD`), y
  el camino debe ser el prefijo de la ruta o quedar por debajo, segmento a
  segmento: `POST /api/v3/movie` cubre `/api/v3/movie/import`, nunca
  `/api/v3/movies`;
- un camino con un segmento `.` o `..` (también seguido de un parámetro `;`:
  `..;`, que los servidores Java leen como `..`), un segmento vacío, un `/`,
  `\` o `.` codificado en porcentaje, o los bytes UTF-8 sobrelargos `%c0` y
  `%c1`, se rechaza sean cuales sean las rutas: un servidor podría leerlo
  como otro camino;
- se quitan las cabeceras de cambio de método (`X-HTTP-Method-Override`,
  `X-HTTP-Method`, `X-Method-Override`) y se rechaza un parámetro `_method`
  en la query: un `POST` declarado no puede convertirse en un `DELETE` en un
  servidor que las respete.

Lo que da el plugin, y lo que nunca ve:

- El plugin da una **ruta**, que empieza por `/`, con su consulta
  (`/Items?userId=...&limit=500`). Se rechaza una URL completa, una ruta que
  empieza por `//`, una barra invertida o un carácter de control. El servidor
  construye la URL a partir del esquema, el host, el puerto y el camino base
  concedidos: exactamente esos, sin comodín.
- El **camino base** es el camino bajo el que responde la herramienta en su
  host, escrito por el administrador después del puerto
  (`http://192.168.1.20:8264/radarr`) y comprobado al guardar la fuente, con
  los mismos rechazos que el camino de un plugin (segmentos `.` y `..`,
  `..;`, un segmento vacío, `/`, `\` y `.` codificados en `%`, `%c0`, `%c1`),
  sin query, fragmento, credenciales ni `@`. El servidor lo pone delante del
  camino del plugin y compara `lan_routes` solo con el camino del plugin,
  como si las rutas empezaran después: con el camino base `/radarr`,
  `POST /api/v3/movie` llega a `/radarr/api/v3/movie` y nunca
  cubre `/radarr/api/v3/moviefile`. El plugin nunca lo lee: ninguna API se lo
  da, una redirección bajo él le llega sin él (`/radarr/login` se lee
  `/login`), y un camino que saldría de él (`/..`, `/%2e%2e`) se rechaza.
  Lo que la herramienta escribe en el cuerpo de sus propias respuestas se
  devuelve tal cual. Cambiar el camino base, como la dirección, vuelve a pedir
  la clave.
- El plugin nunca ve el host, la dirección ni la clave. El administrador
  escribe la clave y elige cómo la añade el servidor: una cabecera o un
  parámetro de URL, con el nombre que haya elegido, con la clave sola o
  dentro de un valor que escribe alrededor (`MediaBrowser Token="{key}"`:
  `{key}` una sola vez, solo caracteres imprimibles, sin salto de línea, 256
  como máximo). Antes se descarta una cabecera o un parámetro de URL con el
  mismo nombre enviado por el plugin. Los mensajes de error devueltos al
  plugin no llevan ninguna URL, y tanto la clave como el valor completo
  enviado se recortan de las cabeceras de la respuesta (un `Location` que
  repite la consulta) y, cuando tienen 8 caracteres o más, del cuerpo.
- La clave se guarda cifrada en la base de datos (vea
  [Secretos cifrados en reposo](../backups.md#secrets-encrypted-at-rest)) y se
  descifra solo para la petición a la que se añade. Está ligada a su plugin y a
  su fuente: una clave sellada copiada a otra fuente no se abre. El archivo de la clave
  maestra está en la carpeta `keys` de la carpeta de datos, que ningún entorno
  aislado de plugin puede leer.
- `X-Forwarded-*`, `Forwarded`, `X-Real-IP`, `Via` y la cabecera de la que el
  servidor lee la dirección del cliente se descartan de las cabeceras del
  plugin, tanto en `FetchLan` como en `Fetch`.

Lo que el servidor impone en cada petición:

- Solo `GET`, `HEAD` y `POST`, y solo en una ruta declarada; el cuerpo de un `POST` se limita a 1 MiB y el de la respuesta a 8 MiB (`truncated` lo indica),
  la petición a 20 segundos, las cabeceras a 8 KiB, y un plugin tiene como
  máximo 4 peticiones en curso, `Fetch` y `FetchLan` juntas.
- Un 3xx se devuelve al plugin tal cual, nunca se sigue.
- El servidor se conecta a la dirección que confirmó el administrador y a
  nada más. Un nombre se vuelve a resolver antes de conectarse: cuando ya no
  apunta a la dirección confirmada, la petición se rechaza hasta que el
  administrador confirme la nueva. El nombre de un contenedor de las redes
  Docker del propio servidor (como `jellyfin`) es la excepción: Docker responde
  a la resolución inversa de la dirección de ese contenedor con su nombre
  seguido del nombre de la red, el mismo que da para la dirección del propio
  servidor, así que el servidor
  lo reconoce de nuevo en cada petición y se conecta solo a esa dirección,
  dentro de esas redes, y el puerto queda fijado. Cualquier otro nombre de una
  sola etiqueta, un alias de red o un nombre al que responde el resolvedor
  superior, se confirma y se fija como cualquier nombre. Queda un caso abierto: un
  resolvedor superior a Docker que responde a la resolución inversa de una
  dirección libre de esas redes con el nombre escrito seguido de ese mismo
  nombre de red se toma por un contenedor. Las
  direcciones de loopback, de enlace local, no especificadas y de
  multidifusión, las propias direcciones del servidor, las direcciones de red
  y de difusión de las redes del propio servidor, y los servicios de
  metadatos de las nubes (`100.100.100.200`, `fd00:ec2::254`, los nombres
  `metadata.google.internal`, `metadata` e `instance-data`) se rechazan en
  todos los casos: en la comprobación, en la autorización y en cada conexión,
  incluida una dirección confirmada antes. Las automatizaciones rechazan la
  misma lista.
- En HTTPS, el certificado del servidor tiene que llevar la clave pública
  cuya huella SHA-256 confirmó el administrador. No se comprueban ni su
  cadena ni su nombre: un servidor de una red doméstica tiene un certificado
  autofirmado, o uno para otro nombre (Plex: `*.plex.direct`), así que la
  clave fijada es la comprobación. No se puede desactivar.
- Se acepta HTTP sin cifrar: se avisa al administrador de que la clave y los
  datos viajan sin cifrar.

Revocar una fuente la borra con su clave, la asociación de importación de sus
usuarios y su último informe de importación. Todas las fuentes del plugin se
borran cuando una actualización añade o quita un permiso del plugin, y el
administrador vuelve a concederlas. En una instancia de demostración,
`FetchLan` siempre se rechaza.

| Caso | Código |
|---|---|
| No hay destino concedido, el acceso se ha revocado, o `source_id` no nombra ninguna de las fuentes del plugin | `FAILED_PRECONDITION` |
| `source_id` vacío mientras el plugin tiene varias fuentes («several sources: say which one») | `FAILED_PRECONDITION` |
| El nombre ya no se resuelve a la dirección que confirmó el administrador | `FAILED_PRECONDITION` |
| El certificado del servidor ya no lleva la clave fijada | `FAILED_PRECONDITION` |
| El plugin está desactivado, la instancia es de demostración, la dirección es de las que siempre se rechazan, o ninguna ruta de `lan_routes` cubre la llamada | `PERMISSION_DENIED` |
| Una ruta que no es una ruta, un método distinto de `GET`, `HEAD` o `POST`, un cuerpo en un `GET` o un `HEAD`, un cuerpo de más de 1 MiB, cabeceras de más de 8 KiB | `INVALID_ARGUMENT` |
| Ya hay 4 peticiones en curso para el plugin | `RESOURCE_EXHAUSTED` |
| La petición tardó más de 20 segundos | `DEADLINE_EXCEEDED` |
| El servidor no responde | `UNAVAILABLE` |

## Lista de slots permitidos { #slot-whitelist }

Los plugins solo pueden inyectar interfaz en los slots permitidos de forma
explícita. Las rutas críticas no están, a propósito.

| Slot | Requiere sesión | Notas |
|---|---|---|
| `home.section` | Sí | Zona de contenido de la página principal |
| `home.hero` | Sí | Zona del banner principal |
| `library.sidebar` | Sí | Barra lateral de la vista de biblioteca |
| `media.detail.sidebar` | Sí | Barra lateral del detalle de un medio |
| `player.overlay` | Sí | Capa sobre el reproductor |
| `settings.user.appearance` | Sí | Sección Apariencia de los ajustes del usuario |
| `sidebar.bottom` | Sí | Zona inferior del panel de navegación |
| `admin.nav` | Sí | Una entrada de navegación en el panel de administración que abre la página propia del plugin, en su sandbox; no inyecta nada en las pantallas de administración existentes |
| `admin.plugin.config` | Sí | El panel de configuración propio del plugin, en lugar del formulario generado, dentro de su propia tarjeta de la pantalla de plugins de administración |

**Nunca permitidos:** `admin.*` (salvo `admin.nav` y `admin.plugin.config`), `login.*`, `setup.*`,
`profile.security.*`. Son rutas críticas para la autenticación o los
privilegios, e inyectar algo ahí es una vía para escalar privilegios o hacer
phishing.

El contenido de `admin.nav` va en un sandbox como cualquier otro slot: se
muestra en un `<iframe sandbox="allow-scripts">` sin `allow-same-origin`, en
una página cuya política es `default-src 'none'`, así que es contenido de
terceros mostrado en la zona de administración, no una capacidad de
administración concedida al plugin. Lo mismo vale para
`admin.plugin.config`, con una llamada más del puente en ese slot:
`evey.config.save` escribe la configuración del propio plugin y nada más, con
la sesión del administrador y validada contra el esquema como el formulario
generado. El host solo la atiende en ese slot.

El puente limita lo que un marco puede pedir a la página: `evey.toast` como
mucho 3 mensajes por segundo, 200 caracteres, sin HTML; `evey.navigate` solo
`/home`, `/library`, `/media`, `/player`, `/settings` y `/search`;
`evey.openExternal` solo páginas https de `themoviedb.org` e `imdb.com`, en
una pestaña nueva, tras un clic en el marco (solo web); `evey.resize`
limitado a 50-800 px. El marco no tiene ningún token: la página
anfitriona emite un token de cinco minutos limitado a (plugin, usuario) para
las llamadas `public` y `prefs`, y el servidor rechaza por defecto cualquier
método que ese token no nombre.

## Proceso de actualización { #update-workflow }

1. El administrador sube un ZIP nuevo. `PreviewPluginUpdate` ejecuta el
   análisis estático y la comprobación de la firma, y devuelve la diferencia
   de permisos, capacidades, slots, `external_fetch` y `lan_routes` con la versión
   instalada.
2. Si la diferencia no está vacía, el administrador tiene que aceptarla antes
   de que se aplique la actualización (`requires_ack = true`; por la ruta de
   subida, `accept_permission_changes=true`).
3. El hash del paquete se toma en la vista previa y se comprueba al aplicar:
   el ZIP que se analizó es el ZIP que se instala.
4. Cuando la diferencia añade o quita un permiso, el
   [destinos LAN](#lan-destination-rules) del plugin, si los tiene, se
   revocan al aplicar: el administrador vuelve a concederlos.
5. Se comprueba la continuidad de la clave de firma: una actualización
   firmada con otra clave distinta de la de la versión instalada, o que ya
   no está firmada, se rechaza hasta que el administrador acepte al nuevo
   editor. Con `EVEY_PLUGINS_COSIGN_POLICY=enforce`, una firma no fiable o no
   válida en el paso de aplicar bloquea la actualización aunque la vista
   previa haya pasado.

## Actualizaciones automáticas { #automatic-updates }

Un plugin puede seguir el repositorio desde el que se instaló
(`https://github.com/<owner>/<repo>`). Cada hora, el servidor lee la última
release por la API de GitHub, descarga su zip una sola vez, juzga esos bytes e
instala esos mismos bytes, por toda la cadena de instalación descrita arriba.

- **Rechazada** cuando el análisis estático rechaza el código: un hallazgo
  crítico, o un aviso que la propia instalación bloquea (`deserialization`,
  `obfuscation`, `native_code` sin `native-binary`). Se notifica a los
  administradores; no se instala nada.
- **Retenida para un administrador** cuando la release pide un permiso, una
  capacidad, una zona de visualización o un host `external_fetch` que la
  versión instalada no tiene, trae un tipo de aviso del análisis que la
  versión instalada no tenía, cambia el `kind` (tema y plugin) o el `language`, es una pre-release, está firmada con otra clave o ya no lo está, o
  cuando la versión instalada no está firmada en absoluto, o cuando el
  administrador desactivó las actualizaciones automáticas. Se notifica a los
  administradores una vez por release.
- **Aplicada** en cualquier otro caso. La versión debe ser superior, el zip
  debe coincidir con el sha256 que publica la release, la release debe ser el
  mismo plugin (el mismo `name`), y el zip debe venir de los propios archivos
  de release del repositorio.

La firma es lo que lo hace seguro: el análisis detecta patrones conocidos, no
todo el código malicioso, así que una release que se instala sola debe estar
firmada con la clave fijada al instalar el plugin. Quien se haga con el
repositorio sin esa clave obtiene una release retenida, no una instalada.

Otras tres protecciones rodean esa regla:

- El repositorio se sigue por su identificador permanente de GitHub, no por
  su nombre: un nombre que otro registra tras un cambio de nombre o un borrado no lleva a nada.
- La instalación solo se hace sobre el plugin tal como se juzgó. Si un
  administrador lo desinstala, lo actualiza, cambia su clave, el repositorio
  que sigue o su interruptor mientras se juzga una release, no se instala
  nada.
- Una instalación desde un enlace de repositorio queda fijada a los bytes que
  mostró la vista previa: la vista previa devuelve el enlace del zip de la
  release con su sha256, y es lo que recibe la instalación.

<!-- sources
manifest validation: internal/adapters/driven/pluginrunner/manifest.go - validateManifest, validateExternalFetch ; internal/domain/plugin/model.go - Validate ; capabilities.go - KnownPermissions, KnownCapabilities
escalated warnings, native-binary: internal/app/plugin/install.go - checkEscalatedWarnings, validateStagedPlugin
comments stripped before analysis: docs/SECURITY.md (Static analysis) ; internal/adapters/driven/pluginrunner/analyzer_normalize.go
subprocess, deny-fork, deny-inet, render-dev: cmd/evey-plugin-launcher/main.go ; i18n admin.plugins.subprocessWarning
resource defaults: internal/config/config.go - Plugins
permission per RPC: internal/adapters/driving/grpcapi/plugin_interceptor.go ; served or not: internal/adapters/driving/pluginhost/host_server.go
broker: internal/adapters/driving/pluginhost/fetch.go - Fetch, hostAllowed, maxFetchBytes, fetchTimeout
LAN routes: internal/domain/plugin/lan_routes.go - ParseLanRoute, LanRouteAllowed, checkLanRoutePath ; lan_routes_test.go ; pluginhost/fetch_lan_test.go - TestFetchLan_UndeclaredRoutesRefused ; fetch_lan.go - methodOverrideHeaders, maxLanBodyBytes ; internal/app/plugin/update.go - checkPermissionEscalation (lan_route:)
min_evey_version first: internal/domain/plugin/min_version.go - CheckMinEveyVersion ; pluginrunner/manifest.go - checkVersionFirst ; internal/app/plugin/min_version_chain_test.go
LAN destination: internal/adapters/driving/pluginhost/fetch_lan.go - FetchLan ; key sealed at rest: internal/app/plugin/lan_destination.go - Set, ResolveForFetch ; internal/pkg/ssrf/lan.go ; internal/domain/plugin/lan_destination.go ; internal/adapters/driven/postgres/migrations/000205_plugin_lan_destination_history_import.up.sql
frame connect-src: frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc ; internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy
slots: internal/domain/plugin/slots.go - AllowedSlots
bridge limits: frontend/packages/client/src/plugins/hostProtocol.ts ; token: internal/app/plugin/token_service.go - PluginTokenTTL ; docs/adr/0012-plugin-token-deny-by-default.md
update workflow: internal/app/plugin/update.go - ApplyUpdate ; internal/app/plugin/install.go - resolveExistingPlugin ; proto/evey/v1/admin_plugin.proto - PreviewPluginUpdate, ApplyPluginUpdate
automatic updates: internal/app/plugin/auto_update.go - updateFromRelease, newWarningCategories, checkUpdateExpectation ; update.go - KindChange, LanguageChange ; preview.go - ResolvedSource ; install.go - blockingWarning ; internal/adapters/driven/pluginrelease/github.go - Latest (asset prefix check) ; internal/domain/plugin/update.go - NormalizeRepoURL
-->
