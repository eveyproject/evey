---
source_sha: d1f18db41f6941dd9f26c328e9633edc572c69dc96f84fa9831c313b86c0ae1e
reviewed: true
---
# Plugins { #plugins }

Esta página es para el administrador: cómo instalar un plugin o un tema, qué
aceptas al hacerlo y qué le deja tocar el servidor en tu equipo. Todo pasa en
**Administración → Plugins**; las páginas para quienes escriben plugins están
listadas [al final](#writing-a-plugin).

Un plugin añade a Evey lo que no hace por sí mismo: una sección en la página
de inicio, una capa encima del reproductor, una fuente de metadatos, un tema.
Cada plugin es un proceso aparte que se comunica con el servidor a través de
un socket local, aislado en un sandbox y limitado a los permisos que declara su
manifiesto. Su interfaz, si tiene una, funciona en un marco aislado de la
página.

<div class="evey-shot-pair" markdown>

<figure class="evey-shot" markdown="span">
  ![La página de inicio sin plugins](images/home-no-plugin.webp){ loading=lazy }
  <figcaption>Sin plugins.</figcaption>
</figure>

<figure class="evey-shot" markdown="span">
  ![La página de inicio con el plugin del tiempo](images/home.webp){ loading=lazy }
  <figcaption>Con el plugin de ejemplo del tiempo: una sección arriba, dibujada en su propio marco.</figcaption>
</figure>

</div>

## Plugins oficiales { #official-plugins }

El proyecto Evey publica los plugins y temas de abajo, cada uno en su propio
repositorio. Para instalar uno, pega el enlace de su repositorio en la pestaña
**Desde URL** de **Instalar plugin**: el servidor toma la última release, y el
paquete sigue después ese repositorio para sus actualizaciones. Sus releases
están firmadas con la clave del proyecto, que es de confianza desde el
principio.

| Nombre | Tipo | Qué hace | Repositorio |
| --- | --- | --- | --- |
| Tiempo | Plugin | El tiempo local en la página de inicio, sobre un cielo que le corresponde. | [evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) |
| Marquee | Plugin | Un muro de carteles hecho con tu biblioteca, con una ruleta para elegir qué ver esta noche. | [evey-plugin-marquee](https://github.com/eveyproject/evey-plugin-marquee) |
| Librarian | Plugin | Lista los duplicados probables y las películas que faltan en una saga numerada. Lee la biblioteca y nunca toca un archivo. | [evey-plugin-librarian](https://github.com/eveyproject/evey-plugin-librarian) |
| Switcher | Plugin | Trae lo que han visto los usuarios de un servidor Jellyfin o Plex, y el resto que elijas, desde un servidor o desde varios ([más abajo](#import-watch-history-from-jellyfin-or-plex)). | [evey-plugin-switcher](https://github.com/eveyproject/evey-plugin-switcher) |
| CShell | Tema | Un aspecto de terminal: negro puro, ámbar, fuente monoespaciada. | [evey-theme-cshell](https://github.com/eveyproject/evey-theme-cshell) |
| Azul oscuro | Tema | Un tema de color azul oscuro. | [evey-theme-dark-blue](https://github.com/eveyproject/evey-theme-dark-blue) |

Para escribir el tuyo, [evey-plugin-template](https://github.com/eveyproject/evey-plugin-template) es un repositorio del que partir:
un plugin mínimo, sus pruebas y el workflow que firma sus releases.

## Instalar un plugin { #install-a-plugin }

1. En **Administración → Plugins**, abre **Instalar plugin** y elige el
   **Archivo de plugin (.zip)**. Si el autor proporciona una firma, añádela en
   **Archivo de firma (.zip.sig, opcional)**. La pestaña **Desde URL** instala
   a partir de un enlace `https://`; un enlace `http://` simple o una ruta del
   servidor se rechaza (consulta
   [De dónde viene el paquete](SECURITY.md#where-the-package-comes-from)).
   Añade `#sha256:<hash>` al enlace para que se compruebe la descarga.
   Un enlace de repositorio, `https://github.com/<owner>/<repo>`, instala el
   zip de su última release, comprobado contra el sha256 que la release
   publica, y el plugin sigue después ese repositorio para sus
   actualizaciones (consulta [Actualizaciones automáticas](#automatic-updates)).
2. **Vista previa e instalar** analiza el paquete sin instalarlo. La vista
   previa muestra los **Permisos** y las **Capacidades** que pide el plugin,
   el resultado del **Análisis estático** y, cuando se dio una firma, el
   veredicto de **Firma** con el editor. Los huecos (slots) y los servidores
   se muestran en la actualización y en el **Panel de seguridad**.
3. Lee esa lista como un contrato: es lo único que el plugin podrá hacer.
   Confirma y el plugin arranca.

<figure class="evey-shot" markdown="span">
  ![Administración → Plugins en el servidor de demostración](images/admin-plugins.webp){ loading=lazy }
  <figcaption><strong>Administración → Plugins</strong>: los entornos de ejecución disponibles, los límites de recursos y una tarjeta por plugin (interfaz en inglés).</figcaption>
</figure>

Un paquete cuyo análisis encuentra un patrón crítico se rechaza, respondas lo
que respondas. Los avisos se muestran y la decisión es tuya. El entorno de
ejecución que arranca el plugin tiene que estar en la imagen del servidor: la
imagen por defecto trae Python, Node.js, PHP, Ruby y Lua, la imagen
`-nodejs` conserva Python y Node.js, la imagen `-lean` solo Python, y
[cualquier otro se añade a la imagen](plugins/dev-setup.md#a-runtime-the-image-does-not-carry).
Los **Entornos de ejecución disponibles** listan los que el servidor ha
encontrado y aquel con el que arranca cada plugin instalado.

!!! tip "Plugins firmados"
    El autor de un plugin puede firmar el ZIP con [cosign](https://docs.sigstore.dev/cosign/system_config/installation/);
    su clave pública viaja dentro del paquete. Evey comprueba la firma por sí
    mismo (sin binario `cosign`) y muestra **Firmado por <editor>** cuando la
    clave está en tu lista de **Editores de confianza**, **Firmado, clave
    desconocida** con su huella en caso contrario (un clic confía en ella),
    **Sin firma** o **No válida**. Una actualización que cambia de clave, o que
    abandona la firma, espera tu aceptación explícita. La política decide el
    resto:

    ```sh
    EVEY_PLUGINS_COSIGN_POLICY=enforce   # off | warn | enforce (por defecto)
    ```

    Con `enforce`, solo se instalan los editores de confianza: la clave del
    proyecto Evey es de confianza desde el principio, y la de otro editor se
    aprueba desde la vista previa de instalación. Con `warn`, el veredicto se
    muestra y no se bloquea nada. Para los autores: consulta
    [Firma tu plugin](plugins/dev-setup.md#7-sign-your-plugin).

## Actualizar un plugin { #update-a-plugin }

En la tarjeta del plugin, **Actualizar desde origen…** acepta el enlace
`https://` del nuevo ZIP y muestra la misma vista previa. Una actualización tiene
que llevar una versión más alta que la instalada. Cuando pide nuevos
permisos, capacidades, slots o servidores, la vista previa dice **Esta
actualización solicita nuevos permisos** y muestra la diferencia: no se
aplica nada hasta que eliges **Aprobar e instalar**. El paquete analizado es
el paquete instalado: su hash se vuelve a comprobar cuando se aplica la
actualización.

La fuente también puede ser el enlace del repositorio del plugin: la vista
previa muestra entonces su última release.

### Actualizaciones automáticas { #automatic-updates }

Un plugin instalado desde el enlace de su repositorio, o desde un enlace de
release de ese repositorio, sigue el repositorio. La sección
**Actualizaciones** de su tarjeta muestra el repositorio (**Cambiar** indica
otro, o ninguno), el interruptor **Actualizaciones automáticas**, activado por
defecto, y lo que encontró la última comprobación. Evey consulta la última
release unos minutos después de arrancar y luego cada hora; **Comprobar
ahora** lo hace al momento.

Una release más reciente se juzga antes de que nada se ejecute:

| Lo que contiene la release | Lo que pasa |
|---|---|
| Nada nuevo: ningún permiso, capacidad, zona de visualización ni host nuevo, ningún tipo nuevo de aviso del análisis, la misma clave de firma | Se instala sola: **Versión … instalada automáticamente**. |
| Algo nuevo (un permiso, un host, un cambio entre tema y plugin, otro lenguaje), una pre-release, una versión instalada sin firmar o el interruptor desactivado | **Versión … pendiente de tu aprobación**, y los administradores reciben una notificación. **Revisar** abre la vista previa de actualización habitual, donde apruebas la diferencia. |
| Código que el análisis estático rechaza | **Versión … rechazada**, con el motivo, y los administradores reciben una notificación. No se instala, ni automáticamente ni a mano. |

Un plugin sin firmar nunca se actualiza solo: quien se haya hecho con su repositorio podría publicar código que el análisis no detecta, y solo lo detiene una clave de firma que no tiene. La notificación se envía una vez por
release, no cada hora. La comprobación consulta la API de GitHub y solo
descarga de los archivos de release del repositorio, de ningún otro sitio.

El repositorio se sigue por el número permanente que GitHub le asigna, no por
su nombre: un repositorio renombrado o transferido se sigue igual, y quien
registra un nombre abandonado no consigue que se siga nada. Instalar desde el enlace del
repositorio instala la release que mostró la vista previa, aunque se publique
una más reciente entretanto. Una release ya juzgada no se vuelve a descargar
mientras no cambie nada en ninguna de las dos partes. Evey consulta GitHub sin
token, lo que permite 60 solicitudes por hora y por dirección: una por plugin
seguido y por hora; cuando se agota la cuota, la comprobación se detiene
hasta su siguiente ejecución.

## Gestionar los plugins instalados { #manage-the-installed-plugins }

Cada tarjeta muestra el estado del plugin (**Activado** o **Desactivado**) y
ofrece las acciones siguientes. Una insignia **API obsoleta** aparece cuando el plugin en ejecución ha enviado un campo obsoleto de la API de plugins desde su inicio: funciona como antes, y su descripción emergente nombra el campo y su sustituto. Actualiza el plugin, o pide a su autor que use los campos actuales.

| Acción | Qué hace |
| --- | --- |
| **Activado** / **Desactivado** | Arranca o detiene el proceso del plugin. Un plugin desactivado conserva sus archivos y su configuración. |
| **Configuración** | Los ajustes que declara el plugin (una clave de API, una ciudad, una unidad...). Los campos secretos se muestran ocultos y nunca se devuelven al navegador. |
| **Registros** | Las últimas líneas que el plugin escribió a través del servidor. |
| **Metadatos** | Solo en un plugin de metadatos: los campos que sustituye y la obtención de la biblioteca existente ([más abajo](#metadata-plugins)). |
| **Desinstalar** | Elimina el proceso, los archivos y los datos guardados del plugin. |

**Límites de recursos**, arriba de la página, pone un tope a cada proceso de
plugin. Los valores del panel son los valores por defecto; la variable de
entorno los define mientras el panel no se haya guardado nunca.

| Campo | Por defecto | Variable de entorno |
| --- | --- | --- |
| **Memoria máx. (MiB)** | 256 | `EVEY_PLUGINS_MEMORY_MB` |
| **Procesos máx.** | 64 | `EVEY_PLUGINS_PIDS_MAX` |
| **Disco máx. (MiB)** | 100 | `EVEY_PLUGINS_DISK_MAX_MB` |
| **Nice de CPU (0-19)** | 10 | `EVEY_PLUGINS_CPU_NICE` |
| **Modo de sandbox** | `auto` | `EVEY_PLUGINS_SANDBOX_MODE` |

La memoria, los procesos y el disco se aplican en la siguiente revisión del
monitor, que detiene un plugin que los supere; la prioridad de CPU se aplica
a los plugins que arranquen después, y un cambio del modo de sandbox reinicia
en el acto los plugins en marcha. `0` restablece el
valor por defecto para la memoria y los procesos; solo el límite de disco trata `0` como desactivado.

El **Panel de seguridad** guarda, para cada plugin, lo que encontró el
análisis, el resultado de la firma y el último error. Su línea **Sandbox del
host** muestra el modo de sandbox realmente activo en esta máquina: si dice
`basic`, el equipo no ofrece aislamiento del sistema de archivos por rutas, y
[Configurar el sandbox de plugins](plugins/sandbox-deployment.md) explica qué
cambiar.

Los plugins están activados por defecto. `EVEY_PLUGINS_ENABLED=false`
desactiva todo el sistema de plugins.

## Plugins de metadatos { #metadata-plugins }

Un plugin de metadatos (capacidad `metadata.provider`) aporta su propio texto
para tus películas y series, desde otra fuente que no es TMDB. No sustituye a
TMDB: TMDB sigue identificando cada título y aportando su reparto, sus
imágenes, sus valoraciones, sus colecciones y sus traducciones. El texto del
plugin se guarda junto al de TMDB y se muestra en su lugar campo por campo.

Lo que lee un espectador, del más débil al más fuerte:

1. el texto de TMDB, en el idioma del espectador cuando TMDB lo tiene;
2. el texto del plugin en ese idioma, para los campos que el plugin puede
   sustituir;
3. tu propia corrección del título (**Editar metadatos** en su página), que
   siempre gana.

**Metadatos**, en la tarjeta del plugin, elige los campos que sustituye entre
**Título**, **Sinopsis** y **Eslogan**. Mientras no elijas nada, un plugin
sustituye la sinopsis y el eslogan, nunca el título. Un cambio se aplica al
momento a lo que el plugin ya aportó; no se vuelve a obtener nada.

Al plugin se le consulta por cada película y cada serie cuando se identifica o
se actualiza. **Obtener para toda la biblioteca**, en el mismo panel, le
consulta por los títulos que ya estaban, uno tras otro, muestra por dónde va
y, al final, cuántos encontró y cuántos se quedaron sin respuesta. Una
actualización del título desde TMDB nunca sobrescribe el texto del plugin;
desactivar el plugin oculta ese texto, desinstalarlo lo borra.

Las temporadas y los episodios conservan el texto de TMDB, y la búsqueda sigue
encontrando los títulos de TMDB.

## Dar a un plugin acceso a un servidor de tu red { #give-a-plugin-access-to-a-server-of-your-network }

Un plugin con el permiso `network.lan` puede hablar con los servidores de tu
propia red a los que le des acceso: un Jellyfin, un Plex, un NAS, uno o
varios. Su manifiesto no nombra ningún servidor: eres tú quien añade cada uno
en **Servidor de tu red**, en la página del plugin, después de la
instalación, y mientras no lo hagas, el plugin no llega a nada. El plugin
nunca conoce la dirección de un servidor ni su clave; pide al servidor de Evey
una ruta en uno de sus servidores, y Evey añade el resto.

Cada servidor es una tarjeta propia, con su nombre, su tipo y su dirección:
**Añadir un servidor** abre el formulario de abajo, con dos campos más.
**Etiqueta** es tu nombre para él («Jellyfin del salón»), obligatoria y única
para el plugin. **Tipo de servidor** (*Detectar automáticamente*, *Jellyfin*,
*Plex*) indica al plugin con qué habla; elegir un tipo también preselecciona
la forma de enviar su clave. Si lo dejas en *Detectar automáticamente*, el
plugin lo averigua por sí mismo.

1. **Escribe la dirección del servidor** en **Dirección del servidor**:
   esquema, host y puerto: `http://192.168.1.10:8096`,
   `https://192.168.1.10:8920`, o el nombre de un contenedor de la misma red
   Docker, `http://jellyfin:8096`. Cuando la herramienta responde bajo un
   camino de su host en lugar de en su raíz (un Radarr con una **URL Base**
   `/radarr`, un Radarr detrás de un proxy inverso en `/radarr`, un mismo
   host que sirve varias herramientas bajo `/radarr` y `/sonarr`), añade ese
   camino después del puerto: `http://192.168.1.20:8264/radarr`. Evey lo pone
   delante de cada camino que pide el plugin, y el plugin nunca lo ve: un
   plugin que llama a `/api/v3/movie` llega a `/radarr/api/v3/movie`. El camino
   se rechaza cuando un servidor podría leerlo como otro (`..`, `..;`, `/`,
   `\` o `.` escritos en `%`, `%c0`, `%c1`), igual que una query, un
   fragmento, y un nombre y una contraseña en la dirección. **Comprobar** se
   conecta y muestra lo que Evey encontró.
2. **Confirma la dirección** (**Esta dirección es mi servidor**). La
   comprobación muestra la dirección IP a la que se resuelve el nombre. Evey
   se conecta a esa dirección y a ninguna otra: si el nombre apunta más tarde
   a otro sitio (una nueva concesión DHCP, una entrada DNS cambiada), las
   peticiones del plugin se rechazan y la tarjeta indica que la dirección ha
   cambiado, hasta que confirmes la nueva. El nombre de un contenedor de una
   red Docker en la que está Evey (el nombre propio del contenedor, no un
   alias de red) es la excepción: la dirección del contenedor cambia en cada
   reinicio, así que Evey reconoce de nuevo ese contenedor en cada petición y
   se conecta solo a él; no hay dirección que confirmar. Cualquier otro nombre
   sin punto se confirma como los demás.
3. **En HTTPS, confirma el certificado.** La comprobación muestra la huella
   SHA-256 de la clave pública del certificado, con su titular y su fecha de
   caducidad. Compárala con el certificado de tu servidor. Una vez que la
   confirmas, Evey acepta esa clave y ninguna otra. Esto es lo que hace
   funcionar un certificado autofirmado, o el certificado de Plex para
   `*.plex.direct`: ninguno de los dos puede verificarse como el certificado
   de un sitio público, así que la clave que confirmaste es la comprobación.
   Un servidor que recibe una clave nueva (una reinstalación, un certificado
   renovado con una clave nueva) se rechaza hasta que confirmes la nueva
   huella. HTTP sin cifrar está permitido, con una advertencia: la clave y los
   datos cruzan entonces tu red sin cifrar.
4. **Da la clave e indica cómo se envía.** En **Tipo de servidor**, elige tu
   servidor, pega la clave en **Clave** y después **Conceder acceso**. Para
   otro servidor, elige **Personalizado**: toma **En una cabecera** o **En un
   parámetro de URL** en **Cómo se envía la clave**, escribe su nombre en
   **Nombre de la cabecera o del parámetro** y, cuando el servidor espera algo
   más que la clave sola, escribe el valor completo en **Valor enviado**, con
   `{key}` una vez donde va la clave. El README del plugin indica lo que
   necesita; para los dos servidores más habituales:

    | Tipo de servidor | Se envía como | Clave |
    | --- | --- | --- |
    | Jellyfin (cabecera Authorization) | la cabecera `Authorization: MediaBrowser Token="<clave>"` | Una clave de API de **Dashboard > API Keys** de Jellyfin. |
    | Jellyfin (parámetro ApiKey en la consulta, alternativa) | el parámetro de URL `ApiKey` | La misma clave de API de Jellyfin. Solo cuando la cabecera no llega a Jellyfin (más abajo). |
    | Plex (X-Plex-Token) | el parámetro de URL `X-Plex-Token` | El token del propietario del servidor. |

    La clave se guarda en el servidor de Evey, no se vuelve a mostrar nunca y
    solo se envía a ese servidor: la clave de un servidor nunca abre otro.
    **Cambiar** modifica el acceso concedido; cambiar la dirección borra la
    clave: vuelve a escribirla.

**Lo que el plugin puede llamar** lista, encima del formulario, cada llamada
que su manifiesto declara hacia ese servidor, un método y una ruta
(`POST /api/v3/movie`, `GET /api/v3/rootfolder`). La clave suele abrir todo
el servidor, borrado incluido; Evey rechaza toda llamada que no esté en esta
lista antes de que salga. Un plugin que solo lee lista solo llamadas `GET`.
Una actualización que añade una llamada te espera, como un permiso nuevo.

Lo que recibe el plugin es lo que responde ese servidor, y el plugin puede
mostrarlo, en sus widgets, a personas que no son administradores. Da acceso a
un servidor solo a un plugin al que confiarías lo que esa clave puede leer.

**Revocar** elimina ese servidor a la vez, con su clave guardada, la
asociación de sus usuarios y el informe de su última importación; los demás
servidores del plugin se quedan como están. Una actualización del plugin que
añade o quita un permiso elimina todos sus servidores, y vuelves a
concederlos después de leer los nuevos permisos. Cada concesión,
cambio y revocación se anota en el registro de auditoría, sin la clave.

## Entregar las solicitudes aprobadas a un plugin { #hand-approved-requests-to-a-plugin }

Un plugin con la capacidad `request.fulfiller` puede tomar las solicitudes
de contenido que apruebas y pasarlas a una herramienta de tu red, como
Radarr para películas, Sonarr para series o Lidarr para música. Lo eliges, y sigues cada
solicitud que toma, en **Administración → Solicitudes de contenido**
([Solicitudes](administration/users.md#requests)). Solo un plugin las toma a
la vez.

El plugin recibe cada solicitud de película, de serie o de música que apruebas, y solo
esas: una solicitud pendiente, rechazada o pospuesta nunca le llega, y un
plugin instalado pero no elegido no recibe nada. Recibe el título, el año,
el tipo, los ids (TMDB, TVDB, IMDb, o MusicBrainz para la música) y las temporadas de la solicitud, y una
referencia opaca a quien pidió, la misma para todas las solicitudes de una
misma persona a este plugin y distinta para cualquier otro plugin; ni su
nombre ni nada más de tus usuarios, de sus otras
solicitudes ni de tus notas. Llega a la herramienta por el servidor que le
concedes en **Servidores de tu red**
([más arriba](#give-a-plugin-access-to-a-server-of-your-network)), solo con
las llamadas que lista su manifiesto, e informa solo de las solicitudes que
se le entregaron, hasta que cada una termina. Un informe sobre otra
solicitud, o después de que hayas elegido otro plugin, se rechaza y queda en
el registro de auditoría.

Las automatizaciones siguen siendo la otra vía: un webhook en **Solicitud:
aprobada**, sin plugin ([Automatizaciones](administration/automations.md)).

## Importar el historial de visionado desde Jellyfin o Plex { #import-watch-history-from-jellyfin-or-plex }

El plugin Switcher lee lo que ha visto cada usuario de un servidor Jellyfin o
Plex, y Evey marca las mismas películas y episodios en los perfiles que
elijas: visto o no, dónde se detuvo la reproducción, cuántas veces y cuándo.
Puede tener varios servidores a la vez, un Jellyfin y un Plex por ejemplo:
cada uno tiene su propia asociación, su propia simulación y su propio informe,
en su tarjeta de la página del plugin.

**Lo que copia la importación.** El historial de visionado, siempre. Y, solo
cuando los marcas para un usuario: los idiomas de audio y de subtítulos, los
favoritos, los «me gusta» y «no me gusta», las listas de reproducción, la
foto, los límites parentales y el acceso a las bibliotecas.

**Lo que nunca toca.** Los títulos de Evey y su identificación, todo lo que
ya está visto (una importación nunca desmarca nada), las contraseñas y el
servidor de origen, que solo se lee.

1. **Instala Switcher** desde
   [Plugins oficiales](#official-plugins). Pide `network.lan` e
   `history.import`.
2. **Dale acceso a tus servidores**, como se explica
   [más arriba](#give-a-plugin-access-to-a-server-of-your-network), una
   tarjeta por servidor.
3. **Asocia los usuarios.** Abre la página del plugin en la administración,
   desde el enlace de su tarjeta, y la tarjeta del servidor desde el que
   importar. **Cargar usuarios** lista los usuarios de ese servidor. Elige, para cada uno, el **Usuario de Evey** y el **Perfil** al
   que va su historial, y guarda la asociación. Un usuario de origen que se
   deja en **No importar** se omite: no se escribe nada suyo.
   La lista muestra también la foto y los ajustes de idioma de cada uno cuando el origen los tiene. Cuando un usuario de origen tiene el nombre de un único usuario de Evey, se sugiere ese usuario, con su perfil del mismo nombre, si no su perfil predeterminado: no se guarda nada hasta que guardas.
4. **Simula.** El plugin lee el historial de cada usuario asociado, en segundo
   plano, uno tras otro, y Evey calcula lo que cambiaría la importación, sin
   escribir nada todavía. Solo se ejecuta una simulación a la vez por plugin:
   la del servidor siguiente espera a que termine. Las vistas previas de dos
   servidores pueden entonces esperar lado a lado, cada una aplicada por
   separado.
5. **Revisa la vista previa.** Por usuario: los contenidos marcados como vistos
   por primera vez, las posiciones de reanudación añadidas, las posiciones de
   Evey que la importación reemplazaría (mostradas aparte: una posición más
   reciente del origen gana a una más antigua en Evey), las posiciones de Evey
   conservadas por ser más recientes, los números de reproducciones
   aumentados en títulos que Evey ya tenía como vistos, las fechas de última
   reproducción actualizadas y los contenidos no encontrados. Excluye a un
   usuario para dejarlo fuera de esta importación. Debajo vienen las
   categorías que puedes añadir, cada una con una casilla desmarcada, que
   solo se muestra cuando hay algo que hacer:
   - **Idiomas**, cuando el idioma de audio o de subtítulos del origen
     difiere del del perfil.
   - **Favoritos**: los nuevos; un favorito nunca se quita.
   - **«Me gusta»**: solo se ponen donde el perfil no tiene opinión; otra
     opinión en Evey se conserva.
   - **Listas de reproducción**, por nombre en el perfil: se crea una nueva
     con los contenidos encontrados, en el orden del origen; una que existe
     se completa con los contenidos que le faltan. Una lista inteligente con
     ese nombre se deja tal cual.
   - **Foto**: la del origen sustituye a la del perfil.
   - **Límites parentales**: el límite de edad y las etiquetas bloqueadas del
     origen sustituyen a los del perfil, con el control parental activado. El
     PIN y la marca de perfil infantil nunca se cambian: en un perfil que no
     es infantil, el límite solo surte efecto cuando tiene un PIN.
   - **Acceso a las bibliotecas**: para el usuario de Evey, es decir, para
     cada uno de sus perfiles. Las bibliotecas del origen se asocian a las
     tuyas por nombre, si no por el nombre de su carpeta; una sin equivalente
     se indica. Cuando dos usuarios de origen asociados al mismo usuario de
     Evey ven bibliotecas distintas, no se ofrece.
6. **Aplica.** Evey escribe exactamente lo que mostró la vista previa, para los
   usuarios no excluidos, y las categorías que marcaste: los idiomas en los
   ajustes del perfil y en lo que Evey usa para elegir las pistas de audio y
   de subtítulos, el resto como se describe arriba. Una vista previa se puede
   aplicar durante una hora. Se rechaza cuando un perfil ha reproducido uno
   de sus contenidos desde la simulación, cuando ha cambiado un perfil, un
   usuario o una lista de reproducción en los que escribe la aplicación, o
   cuando ha cambiado la asociación de un usuario incluido: vuelve a simular,
   la nueva vista previa parte del estado actual. Un favorito o un «me gusta»
   que pusiste entretanto simplemente se conserva. **Descartar** elimina una
   vista previa sin escribir nada.
7. **Lee el informe** de la importación aplicada: cuándo y quién la aplicó,
   luego una frase por usuario incluido que dice lo que recibió (títulos que
   pasaron a vistos, puntos de reanudación añadidos o reemplazados,
   contadores de reproducción aumentados, y las categorías opcionales
   escritas, como los favoritos añadidos o las listas creadas), el
   recordatorio de que no se desmarcó nada, y los registros recibidos
   repartidos entre escritos, ya al día y no encontrados en Evey. Debajo se
   listan los contenidos no encontrados (los primeros, con su título y su
   año), los usuarios no asociados y los errores que encontró un usuario de
   origen.

Volver a ejecutarla no tiene riesgo: una importación nunca desmarca un
elemento visto, nunca reduce un número de reproducciones y nunca sustituye una
fecha más reciente, así que una segunda ejecución no cambia nada de lo que ya
hizo la primera, y añade lo que se ha visto desde entonces.

**Cómo se encuentran los contenidos.** Primero por su archivo: la ruta del
archivo dentro de su biblioteca, y después su nombre y su tamaño. Un archivo
encontrado así decide, aunque los identificadores del origen apunten a otro
título, y la identificación del título en Evey nunca cambia. Sin archivo, por
sus identificadores (TMDB, IMDb, TVDB), tal como los conoce el servidor de
origen, y después por título y año (una película cuyo año no conoce el origen
solo se encuentra por sus identificadores). Un episodio se encuentra por su
archivo, si no a través de su serie, y después por su temporada y su número. Un contenido que está en dos de tus bibliotecas se
marca en ambas. Un contenido que Evey no encuentra aparece en el informe y no
se escribe nada para él: comprueba su identificación en Evey y vuelve a lanzar
la importación.

**Lo que puede dar cada origen.** Ninguno de los dos servidores da una dirección de correo, así que la sugerencia se hace solo por el nombre. Los idiomas llegan con el código de dos letras que guarda Evey; un idioma que el origen deja sin definir, o que Evey no conoce, no se muestra.

- **Plex.** El plugin habla solo con tu servidor, nunca con plex.tv, con el
  token del propietario. Para el propietario del servidor, lee el estado
  completo: vistos, posiciones de reanudación, número de reproducciones y
  fechas. Para las demás cuentas (usuarios gestionados, amigos que han
  reproducido en el servidor), Plex solo guarda en su historial las
  reproducciones que llegaron al final: llegan como vistas, con su número y su
  fecha, pero sin posición de reanudación, y un elemento marcado como visto a
  mano sin haberlo reproducido se pierde. Si **Secure connections** de Plex
  está en **Required**, usa la dirección `https`: `http` sin cifrar se
  rechaza.
  Indica el token incluso en un servidor no vinculado a ninguna cuenta de
  Plex: un servidor así solo responde sin token a las redes que considera
  locales, y en Docker es únicamente la subred de su primera red, de modo que
  una petición desde otra red de Docker recibe un *401*.
  Una foto guardada en plex.tv, el caso habitual de una cuenta vinculada a Plex, no se muestra: el plugin no accede a internet.
  Un servidor no guarda favoritos propios, así que no llega ninguno; las
  listas de reproducción son las del propietario, una valoración de 8 o más
  es un «me gusta» y una de hasta 2 un «no me gusta»; los límites parentales
  y el acceso a las bibliotecas de una cuenta están en plex.tv, así que no se
  ofrece nada de eso.
- **Jellyfin.** El estado completo de cada usuario, con su foto, sus ajustes
  de idioma, sus favoritos, sus «me gusta» (una puntuación sin «me gusta» ni
  «no me gusta» no cuenta como tal), sus listas de reproducción, sus límites
  parentales y su acceso a las bibliotecas. Usa el tipo de servidor
  **Jellyfin (cabecera Authorization)**. `X-Emby-Token` y `api_key` se
  rechazan por defecto a partir de Jellyfin 12. El tipo de servidor
  **Jellyfin (parámetro ApiKey en la consulta, alternativa)** también
  funciona, pero pone la clave en la URL, donde los registros de un proxy
  pueden guardarla: elígelo solo cuando la cabecera no llega a Jellyfin,
  detrás de un proxy inverso que quita o reemplaza `Authorization`. Evey nunca
  cambia a él por su cuenta: un *401* sigue siendo un *401* hasta que cambies
  el tipo de servidor.

!!! tip "Jellyfin responde con un 503 vacío"
    Cuando **LAN networks** de Jellyfin está rellenado y las conexiones
    remotas están desactivadas, Jellyfin rechaza a cualquier cliente fuera de
    esas redes con un `503` vacío, y Evey, en su red Docker, está fuera de
    ellas. Añade la subred Docker de Evey a **LAN networks**, o permite las
    conexiones remotas, en **Dashboard > Networking** de Jellyfin. La subred
    la muestra
    `docker network inspect <network> --format '{{(index .IPAM.Config 0).Subnet}}'`.

## Lo que un plugin puede hacer en tu equipo { #what-a-plugin-can-do-on-your-host }

Diga lo que diga su manifiesto, un plugin:

- ve su propia carpeta, no los datos del servidor ni los archivos de medios;
- no tiene acceso directo a la red: un plugin con el permiso `network` solo
  llega a los servidores que declaró, a través del servidor de Evey, con `GET`
  y `HEAD`; un plugin con `network.lan` llega a los servidores de tu red a
  los que le diste acceso, y a nada más;
- no puede lanzar procesos hijos salvo que declare `subprocess`;
- funciona con los límites de recursos de arriba y, si el equipo lo permite,
  con un usuario aparte.

Su interfaz queda limitada a los slots que declara el manifiesto: una
sección o la zona destacada de la página de inicio, un panel lateral en una
biblioteca o en una página de detalle, una capa encima del reproductor, los
ajustes de apariencia, la parte de abajo de la barra lateral de navegación, o
una entrada en el menú de administración que abre la página propia del
plugin. Un plugin nunca puede dibujar en las pantallas de inicio de sesión,
de configuración inicial, de seguridad ni en las pantallas de administración
existentes. En su marco, no tiene acceso a la página, ni a tus cookies, ni a
tu sesión: lo que lee del servidor pasa por un token de corta duración,
limitado a los dos permisos que puede pedir (`public` para una vista segura
de los títulos y carteles de los medios, `prefs` para las preferencias del
usuario actual en su propio espacio de nombres).

Los permisos que puede pedir un plugin están listados en
[Permisos y slots](plugins/security-model.md). Cómo funciona el sandbox, y lo
que todavía no puede impedir, está en
[Sandbox de plugins y modelo de amenazas](SECURITY.md).

!!! warning "El servidor controla con quién se comunica un plugin, no lo que envía"
    En cuanto un servidor está en la lista de un plugin, Evey no puede
    inspeccionar lo que el plugin le envía. Revisa un plugin de terceros
    antes de instalarlo, como harías con cualquier programa, y considera su
    lista de servidores como la lista de quienes pueden recibir los títulos
    de tu biblioteca.

## Temas { #themes }

Un tema es un paquete de tipo `kind: theme` sin proceso: una hoja de estilos
y, opcionalmente, un script aislado en un marco oculto. Se instala desde el
mismo cuadro **Instalar plugin**; la hoja de estilos se sanea al instalarla.
Después, cada usuario lo elige en **Ajustes → Apariencia → Tema**. Lo que
puede contener un tema se describe en [Temas](themes.md).

Los temas del proyecto aparecen en
[Plugins oficiales](#official-plugins).

## Escribir un plugin { #writing-a-plugin }

| Página | Contenido |
| --- | --- |
| [Escribir un plugin](plugins/dev-setup.md) | Un primer plugin paso a paso, el ciclo de instalación, la firma y la distribución. Empieza por aquí. |
| [Referencia de la API de plugins](plugins/api-reference.md) | El manifiesto, las llamadas del backend y el almacén de datos, el puente `evey.*` de la interfaz. |
| [Permisos y slots](plugins/security-model.md) | Lo que puede declarar un manifiesto, lo que se comprueba al instalar, las reglas de las peticiones externas, los slots. |
| [Temas](themes.md) | Cambiar el estilo de la interfaz con CSS y un script en un sandbox. |
| [Webhooks y claves de API](webhooks-api-keys.md) | Integrar Evey con otras herramientas sin escribir un plugin. |

<!-- sources
official plugins, install by repository link whatever the kind, project key trusted: github.com/eveyproject (evey-plugin-weather, evey-plugin-marquee, evey-plugin-librarian, evey-theme-cshell, evey-theme-dark-blue, evey-plugin-template - plugin.yaml) ; internal/app/plugin/install_source.go - resolveInstallSource, followRepository ; migration 000196
install dialog, from URL with #sha256: i18n admin.plugins.installPlugin, pluginFileZip, sigFileOptional, fromUrl, installFromUrlHint, previewInstall, staticAnalysis ; internal/app/plugin/install.go - downloadIfURL, CheckRequestedSource ; internal/adapters/driving/grpcapi/admin_plugin.go - InstallPlugin, PreviewPluginUpdate, ApplyPluginUpdate ; i18n admin.plugin.updateSourceLabel
critical findings refuse, warnings: internal/app/plugin/install.go - validateStagedPlugin, checkEscalatedWarnings ; i18n admin.plugins.blockedByAnalysis, installAnyway
runtimes: internal/adapters/driven/pluginrunner/runtime_availability.go - runtimeBinaries ; i18n admin.plugins.availableRuntimes
cosign policy: internal/config/config.go - CosignPolicy, CosignPublicKey ; internal/adapters/driven/pluginrunner/cosign.go
update, version higher, escalation, hash re-checked: internal/app/plugin/install.go - resolveExistingPlugin ; internal/app/plugin/update.go - ApplyUpdate ; internal/app/plugin/permissions.go - DiffPermissions ; i18n admin.plugin.update, admin.plugins.permissionEscalation.*
card actions: i18n admin.plugin.enabled, disabled, config, logs, uninstall, metadata.title ;
deprecated API badge: frontend/apps/web/src/features/admin/PluginCard.tsx ; i18n admin.plugin.deprecatedApi, deprecatedApiHint ; internal/domain/plugin/api_usage.go
metadata plugins: internal/app/metadata/enricher.go - enrichPluginTexts, takesPluginTexts ; internal/app/library/query_service.go - GetMediaItemTranslations, pluginTextsFor ; internal/domain/library/plugin_text.go - OverlayPluginTexts ; internal/adapters/driving/grpcapi/media_item_overlay.go - overlayItems (admin edits after) ; internal/domain/plugin/metadata_fields.go - DefaultMetadataFields ; internal/adapters/driven/postgres/plugin_text_repo.go - DisplayedForLocale (enabled plugins only) ; migration 000182 (ON DELETE CASCADE) ; internal/app/metadata/plugin_text_refresh.go ; i18n admin.plugin.metadata.* ; search: internal/app/library/search_reindex.go (TMDB translations only)
 secrets masked: internal/domain/plugin/model.go - IsSecretConfigField ; internal/adapters/driving/grpcapi/admin_plugin.go
resource limits defaults and env: internal/config/config.go - Plugins (MemoryMB, PIDsMax, DiskMaxMB, CPUNice, SandboxMode) ; i18n admin.plugins.resourceLimits.*
security dashboard, host sandbox: i18n admin.plugins.security.* ; internal/app/plugin/security_dashboard_service.go
plugins enabled flag: internal/config/config.go - PluginsEnabled
fetch broker GET/HEAD: internal/adapters/driving/pluginhost/fetch.go - Fetch
subprocess: docs/plugins/security-model.md (Permissions catalog)
slots: internal/domain/plugin/slots.go - AllowedSlots
scoped token, public/prefs: docs/adr/0012-plugin-token-deny-by-default.md ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes
theme selection: frontend/apps/web/src/features/user/ThemeSettings.tsx ; i18n common.appearance, common.theme
LAN destination: proto/evey/v1/admin_plugin.proto - ListPluginLanDestinations, GetPluginLanDestination, ProbePluginLanDestination, SetPluginLanDestination ; internal/app/plugin/lan_destination.go - MaxLanSources, checkLabelAndKind, pickSource ; internal/domain/plugin/lan_destination.go - NormalizeLanLabel, NormalizeLanServerKind ; migration 000205 ; internal/adapters/driving/pluginhost/fetch_lan.go - FetchLan ; internal/pkg/ssrf/lan.go ; frontend/apps/web/src/features/admin/PluginLanDestination.tsx ; i18n admin.plugin.lan.*
history import: internal/app/historyimport/ (resolve.go - Resolve, tally, preview.go - ApplyChoices, sourceinfo.go - AvatarDataURL, NormalizeLanguage, EffectiveLanguages, extras.go - previewExtras, resolveSourceLibraries, gatherExtras, writeExtras, libraryConflicts) ; internal/adapters/driven/postgres/history_import_extras.go ; internal/pkg/avatarfile ; proto/evey/v1/admin_plugin.proto - StartHistoryImportPreview, GetHistoryImportPreview, ApplyHistoryImport, DiscardHistoryImportPreview, GetHistoryImportStatus ; frontend/apps/web/src/features/admin/PluginHistoryImport.tsx ; i18n admin.plugin.historyImport.*
automatic updates: internal/app/plugin/auto_update.go - AutoUpdater, updateFromRelease ; install_source.go - resolveInstallSource, followRepository, settleUpdateState ; internal/adapters/driven/pluginrelease/github.go ; frontend/apps/web/src/features/admin/PluginAutoUpdate.tsx ; i18n admin.plugin.autoUpdate.*, common.notifications.pluginUpdateHeld, pluginUpdateRefused
-->
