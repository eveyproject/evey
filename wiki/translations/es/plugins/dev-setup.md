---
source_sha: 348cedd76f2222d6a6f0948061dd9023e684d2d01be9be145e828b535ca73a3c
reviewed: true
---
# Escribir un plugin { #writing-a-plugin }

Esta página lleva a un desarrollador desde un clon de Evey hasta un plugin
que funciona en un servidor local, y después hasta un paquete firmado que
otros administradores pueden instalar. El tutorial de la
[sección 3](#3-your-first-plugin-step-by-step) es el camino directo; el resto
es referencia a la que volverás. Las llamadas y los campos en sí están en la
[Referencia de la API de plugins](api-reference.md).

```mermaid
flowchart LR
  subgraph server["Servidor Evey"]
    host["HostService<br/>comprueba cada llamada con<br/>los permisos declarados"]
    ui["Interfaz web<br/>slots de plugins"]
  end
  subgraph plugin["Plugin, en su sandbox"]
    backend["PluginService<br/>tu proceso backend"]
    front["Módulo de interfaz<br/>iframe aislado"]
  end
  backend <-->|"gRPC por un socket Unix"| host
  front <-->|"puente postMessage"| ui
  host -->|"Fetch: solo los hosts declarados"| net(("Internet"))
```

Un plugin es un ZIP con un `plugin.yaml` en su raíz y un proceso backend que
el servidor arranca en un sandbox. El proceso sirve un pequeño servicio gRPC
en un socket Unix y llama al servidor por otro. También puede incluir un
módulo de interfaz, que se dibuja en un marco con sandbox dentro de la
página, y solo se comunica con el exterior a través del servidor, con los hosts que
declaró.

## 1. Requisitos previos { #1-prerequisites }

| Herramienta | Para qué |
|---|---|
| Go 1.27, Node.js 22 con pnpm, Docker con Compose | El entorno de desarrollo (`make dev`) compila el servidor y la aplicación web. |
| `bubblewrap` (`bwrap`) | Solo para los modos de sandbox `bubblewrap` y `strict`. El modo por defecto, `auto`, usa Landlock y no necesita nada en un núcleo 5.13 o posterior. |
| [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) | Para firmar tu paquete antes de distribuirlo ([sección 7](#7-sign-your-plugin)). No hace falta para desarrollar. |

Elige el lenguaje de tu plugin. El entrypoint nombra lo que lo ejecuta: un runtime de la imagen (`node main.js`, `python3 main.py`, `java -jar plugin.jar`, `dotnet plugin.dll`) o un binario que incluye el paquete (`go`, con el permiso `native-binary`). La imagen por defecto lleva Python, Node.js, PHP, Ruby y Lua; la imagen `-nodejs` conserva Python y Node.js y la imagen `-lean` solo Python. Cualquier otro runtime se añade a la imagen ([más abajo](#a-runtime-the-image-does-not-carry)). Un plugin cuyo entrypoint nombra un comando que la imagen no tiene, y que su paquete no incluye, se rechaza al instalar.

Lo que cada imagen da a un plugin, según `language`:

| `language` | Imágenes | Intérprete | gRPC aportado por la imagen | Lo que trae el paquete |
|---|---|---|---|---|
| `python` | por defecto, `-nodejs`, `-lean` | Python 3.13 | `grpcio`, `protobuf` | Su código. El servidor copia los stubs generados junto al entrypoint. |
| `nodejs` | por defecto, `-nodejs` | Node.js 24 desde la 0.1.24, 20 hasta la 0.1.23 | `@grpc/grpc-js` 1.14.7, `@grpc/proto-loader` 0.8.1, desde la 0.1.9 | Su código. Hasta la 0.1.8, los dos módulos gRPC en su `node_modules`. |
| `php` | por defecto | PHP 8.4 | ninguno | Una implementación gRPC y los stubs que generó. |
| `ruby` | por defecto | Ruby 3.3 | ninguno | Una implementación gRPC y los stubs que generó. |
| `lua` | por defecto | Lua 5.4 | ninguno | Una implementación gRPC y los stubs que generó. |
| `bash`, `sh` | las tres | bash 5.2, dash | ninguno | Lo que atiende el socket gRPC. |
| `go` | las tres | ninguno, compilado | no hace falta | Un binario estático, con el permiso `native-binary`. |

Node.js es el binario oficial de la línea con soporte a largo plazo que
indica la tabla, fijado en la construcción de la imagen. Los demás
intérpretes y los módulos de Python son los paquetes de la versión de
Debian sobre la que se construye la imagen, así que sus versiones mayores solo
cambian con ella. Los dos módulos de Node.js están fijados en
`docker/plugin-runtime-node/package.json`. La construcción de la imagen falla
si alguno no se puede cargar: una imagen nunca sale sin lo que esta tabla
promete.

El contrato gRPC es un solo archivo, `proto/plugin/v1/plugin_api.proto`. Solo
el SDK de Python incluye stubs generados; los demás lenguajes en
`sdk/<language>/` contienen el `.proto`. El servidor copia los archivos de tu
lenguaje junto a tu entrypoint cuando arranca el plugin. La imagen aporta
`grpcio` a los plugins de Python, que no tienen que incluir nada. Las imágenes
`nodejs` y `full` aportan del mismo modo `@grpc/grpc-js` y `@grpc/proto-loader`
a los plugins Node.js. Las imágenes hasta la 0.1.8 no lo hacen: un plugin
Node.js que también deba funcionar en ellas conserva ambos en el `node_modules`
de su paquete, y el que cuenta con la imagen lo declara con `min_evey_version`.
Un `node_modules` incluido en el paquete siempre tiene prioridad sobre el de la
imagen. Para otro lenguaje, genera los stubs con `protoc` e inclúyelos en el ZIP:

```bash
protoc --proto_path=proto \
       --<lang>_out=OUT_DIR --grpc_<lang>_out=OUT_DIR \
       proto/plugin/v1/plugin_api.proto
```

`make plugin-sdk` regenera los stubs incluidos; cada `sdk/<lang>/README.md`
indica el plugin gRPC que necesita su lenguaje.

### Un runtime que la imagen no incluye { #a-runtime-the-image-does-not-carry }

Instala el runtime en una imagen construida sobre la de Evey y usa esa imagen en tu `compose.yaml`. El servidor arranca cualquier comando de su `PATH`, así que nada más cambia. Dos ejemplos, un JRE para los plugins distribuidos como `.jar` y el runtime de .NET para los distribuidos como `.dll`:

```dockerfile title="Dockerfile"
FROM eveyproject/evey:latest

# Java: plugins shipped as a .jar, started by "java -jar plugin.jar"
# (the JRE's install script links its manual page, a slim image has no man1)
RUN mkdir -p /usr/share/man/man1 \
    && apt-get update && apt-get install -y --no-install-recommends openjdk-21-jre-headless \
    && rm -rf /var/lib/apt/lists/*

# .NET: plugins shipped as a .dll, started by "dotnet plugin.dll"
RUN curl -fsSL https://packages.microsoft.com/config/debian/13/packages-microsoft-prod.deb -o /tmp/ms.deb \
    && dpkg -i /tmp/ms.deb && rm /tmp/ms.deb \
    && apt-get update && apt-get install -y --no-install-recommends dotnet-runtime-8.0 \
    && rm -rf /var/lib/apt/lists/*
```

El manifiesto del plugin nombra el runtime en su entrypoint. El análisis estático no puede leer un `.jar` ni un `.dll`, así que el paquete declara `native-binary`, como un plugin de Go compilado:

```yaml title="plugin.yaml"
language: java                  # a label: no stubs are copied for it
entrypoint: java -jar plugin.jar
permissions:
  - native-binary
```

El paquete trae su propia implementación de gRPC (grpc-java dentro del `.jar`, Grpc.Net dentro de la carpeta del `.dll`). En el sandbox, el plugin ve, además de los directorios habituales del sistema, el directorio de instalación del runtime cuando está bajo `/opt` y los directorios de `/etc` a los que enlaza el paquete del runtime (`/etc/alternatives`, `/etc/java-21-openjdk`), nada más. Un runtime instalado en cualquier otro lugar fuera de los directorios del sistema, o en un directorio que también contiene los plugins o el servidor, se rechaza: instálelo bajo `/usr` o en un directorio propio bajo `/opt`. La JVM y el recolector de basura de .NET dimensionan su heap a partir del límite de memoria del plugin (**Memoria máx. (MiB)** en **Límites de recursos**), no de la memoria del host; un `-Xmx` en el entrypoint sigue teniendo prioridad en Java.

## 2. Arrancar Evey en local { #2-bring-up-evey-locally }

```sh
git clone git@github.com:eveyproject/evey.git
cd evey
cp .env.dev.example .env.dev   # después rellena MEDIA_DIR, EVEY_DB_PASSWORD, MEILI_MASTER_KEY
make setup                      # una vez: añade evey.test a /etc/hosts
make dev                        # postgres, meilisearch, el servidor (Air), la aplicación web (Vite)
```

Abre `https://evey.test`. El asistente de configuración crea la cuenta de
administrador en el primer arranque, como se explica en
[Primera configuración](../getting-started/first-setup.md). En esta pila de
desarrollo, los archivos de los plugins van a `./plugins/<plugin-id>/`, montado como
`/data/plugins` en el contenedor.

## 3. Tu primer plugin, paso a paso { #3-your-first-plugin-step-by-step }

El ejemplo `examples/plugins/nodejs-example` es el plugin completo más
pequeño: sirve `PluginService`, se conecta a `HostService` y escribe una
línea en su registro cuando el servidor lo arranca. Lo copiamos, cambiamos
una cosa y lo instalamos.

1. **Copia el ejemplo.**

    ```sh
    cp -r examples/plugins/nodejs-example ~/hello-plugin
    cd ~/hello-plugin
    ```

2. **Ponle un nombre.** Edita `plugin.yaml`:

    ```yaml title="plugin.yaml"
    name: hello-plugin          # único, en kebab-case
    kind: plugin
    version: 1.0.0              # semver: súbela en cada subida
    description: Says hello in its log
    author: you
    language: nodejs            # el runtime que tiene que tener el servidor
    entrypoint: node main.js    # la línea de comandos que ejecuta el servidor
    permissions:
      - api.library             # permite al backend leer los elementos multimedia
    ```

    `language` le dice al servidor qué stubs copiar; `entrypoint` es lo que
    ejecuta, en la carpeta del plugin, con el entorno del paso siguiente. Su
    primera palabra es un comando de la imagen (`node`) o un archivo del
    paquete.

3. **Lee `main.js`.** El servidor pasa tres variables al proceso:
   `EVEY_PLUGIN_ID`, `EVEY_PLUGIN_SOCK` (el socket en el que *tu* proceso
   tiene que escuchar, sirviendo `PluginService`) y `EVEY_HOST_SOCK` (el
   socket al que te conectas para llamar a `HostService`). El ejemplo carga
   `plugin_api.proto` desde su propia carpeta, donde lo copió el servidor, e
   implementa los cinco métodos de `PluginService`. Cambia el mensaje de
   `Initialize`:

    ```js title="main.js (extracto)"
    Initialize(call, callback) {
      hostLog("LOG_LEVEL_INFO", `hello from ${process.env.EVEY_PLUGIN_ID}`);
      callback(null, { success: true });
    },
    ```

    El código nuevo lee el contenido de un evento en `payload_json` y su
    fecha en `occurred_at`, y responde en un campo tipado o en
    `result_json`; los campos `google.protobuf.Struct` están obsoletos,
    pero se siguen rellenando y leyendo. Un plugin que envía uno recibe
    la insignia **API obsoleta** en su tarjeta ([tipos y campos
    obsoletos](api-reference.md#types-and-deprecated-fields)).

4. **Comprímelo en un ZIP.** El manifiesto tiene que estar en la raíz del
   archivo, no en una subcarpeta:

    ```sh
    zip -r ../hello-plugin.zip . -x ".*"
    ```

5. **Instálalo.** En **Administración → Plugins**, **Instalar plugin**, elige
   el ZIP y **Vista previa e instalar**: la vista previa muestra
   `api.library` y el resultado del análisis estático. Por la API, la misma
   subida es:

    ```sh
    curl -F "plugin=@hello-plugin.zip" \
         -H "Authorization: Bearer $EVEY_TOKEN" \
         https://evey.test/api/v1/admin/plugins/upload
    ```

6. **Lee el registro.** En la tarjeta del plugin, **Registros** muestra la línea
   escrita por `Initialize`. `docker compose logs evey` muestra el lado del
   servidor de ese mismo arranque, con el id del plugin.

7. **Repite.** Cambia el código, sube `version`, vuelve a comprimir y usa
   **Actualizar desde origen…** en la tarjeta. Una subida con la misma
   versión o una menor se rechaza; un permiso nuevo en el manifiesto lanza
   el paso de consentimiento que el administrador tiene que aprobar.

Lo que tienes es todo el contrato del backend. A partir de aquí, un plugin
se puede ampliar de tres formas: llamar al servidor (`HostService`, sección 4),
dibujar una interfaz (sección 5) y llegar al exterior (sección 6).

## 4. Llamar al servidor desde el backend { #4-call-the-server-from-the-backend }

Cada llamada a `HostService` lleva la identidad del plugin: el servidor
comprueba el proceso del socket por su PID, y un interceptor rechaza
cualquier llamada cuyo permiso no declare el manifiesto. Tres grupos no
necesitan ningún permiso:

- `Log` escribe en el registro del plugin, que se ve en su tarjeta;
- `GetConfig` lee los valores que el administrador fijó en **Configuración**
  (declarados en `config_schema`), y `SetConfig` permite al plugin guardar
  ahí sus propias claves;
- `GetData` / `SetData` / `DeleteData` / `ListDataKeys` es el almacén
  clave/valor privado del plugin, que se borra al desinstalarlo. Se guarda en
  claro: una credencial va en un campo de configuración marcado como secreto
  (`type: password` o `secret: true`), que el servidor cifra en reposo.

`GetMediaItem` y `ListMediaItems` necesitan `api.library` o `media.read`;
`Fetch` necesita `network`, `FetchLan` necesita `network.lan` y
`ImportWatchHistory` necesita `history.import`. La tabla completa, con los métodos declarados en
el contrato pero que todavía no se sirven, está en la
[Referencia de la API de plugins](api-reference.md#hostservice-what-the-plugin-can-call).

## 5. Añadir una interfaz { #5-add-an-interface }

Una interfaz es un módulo JavaScript que la página carga en un marco con
sandbox, en uno de los slots que permite el servidor. Declara dónde están los
archivos y dónde va el módulo:

```yaml title="plugin.yaml"
web_root: dist               # la carpeta que se sirve como archivos estáticos
frontend:
  - slot: home.section       # consulta la lista de slots
    src: dist/index.js       # tiene que estar dentro de web_root
```

El módulo recibe un puente `window.evey`: `evey.onInit` le entrega la
configuración del plugin, el idioma, el tema y la superficie en la que se
muestra; `evey.resize`, `evey.toast` y `evey.navigate` actúan sobre la página
dentro de unos límites fijos; y, cuando el manifiesto declara `prefs` o
`public`, `evey.prefs.*` y `evey.media.*` llegan al servidor con un token de
corta duración que la página anfitriona guarda para el marco.
[evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) es un widget completo con un paso de compilación;
`examples/plugins/data-demo` muestra `prefs`, `public` y el slot `admin.nav`.
El puente y los slots se describen en la
[Referencia de la API de plugins](api-reference.md#frontend-api).

Un plugin que solo muestra información y unos pocos botones puede prescindir
del módulo por completo: declara el slot bajo `sdui`, responde a una petición
con un documento JSON, y cada aplicación lo dibuja con sus propios
componentes, el televisor incluido. Consulta
[Interfaz nativa](native-ui.md).

## 6. Llegar al exterior { #6-reach-the-outside-world }

Un proceso de plugin no puede abrir ningún socket hacia internet, en todos
los modos en los que el launcher se ejecuta (`basic` sin el launcher solo prohíbe `execve`). La única salida es la llamada `Fetch` de `HostService`: el
servidor comprueba el destino con el manifiesto y después hace la petición él
mismo.

```yaml title="plugin.yaml"
permissions:
  - network
external_fetch:
  - api.open-meteo.com       # nombres de host a secas: sin esquema, sin comodín, sin IP
```

`network` sin `external_fetch` se rechaza al instalar. Mientras funciona, el
intermediario acepta `http` y `https`, `GET` y `HEAD`, respuestas de hasta
8 MiB en 20 segundos, y rechaza las direcciones privadas o reservadas,
incluso a través de una redirección. El marco de la interfaz recibe la misma
lista de hosts como su `connect-src`, así que un widget puede llamar
directamente a esos hosts por `https`. Las reglas están en
[Permisos y slots](security-model.md#external-fetch-rules).

!!! note "Los hosts son un contrato con el administrador"
    El administrador ve la lista de hosts al actualizar y en el Panel de seguridad, y tiene que aprobar
    cualquier añadido al actualizar. Limítala a lo que necesita el plugin, y
    explica en tu README lo que recibe cada host.

### Servidores de la red del administrador { #servers-of-the-administrators-network }

`Fetch` rechaza las direcciones privadas, así que un plugin que habla con
servidores de la propia red del administrador (un Jellyfin, un Plex, un NAS)
declara en su lugar `network.lan`. El manifiesto no nombra ningún host: qué
servidores son lo elige el administrador, en la tarjeta del plugin después de
la instalación. Cada servidor es una *fuente*: una etiqueta, una dirección,
una clave de API y la forma de enviarla, y opcionalmente su tipo (`jellyfin`,
`plex`, o vacío si el plugin lo averigua por sí mismo). El administrador puede
conceder varias.

```yaml title="plugin.yaml"
permissions:
  - network.lan
```

El plugin llama entonces a `FetchLan` con una ruta, nunca con una URL, y con
el `source_id` de la fuente que debe leer; el servidor añade el esquema, el
host, el puerto y la clave. Los eventos `history.users` y `history.export`
dan el `source_id` (y el `server_kind`) en su payload. Un `source_id` vacío
solo vale cuando el plugin tiene exactamente una fuente; con varias, la
llamada responde `FAILED_PRECONDITION` ("several sources: say which one"):

```js title="main.js (extracto)"
host.FetchLan({ source_id: payload.source_id, path: "/System/Info", method: "GET", headers: { Accept: "application/json" } }, (err, res) => {
  if (err && err.code === grpc.status.FAILED_PRECONDITION) {
    // todavía no hay servidor concedido, o su dirección ha cambiado: avisa al administrador
  }
});
```

El plugin nunca sabe dónde está un servidor ni cuál es su clave, así que no
puede enviarlos a otro sitio. Indica en tu README qué servidor espera el
plugin, qué clave necesita (una clave de API, un token) y si va en una
cabecera o en un parámetro de URL, para que el administrador rellene bien el
formulario. Mientras no se conceda un servidor, cada llamada responde
`FAILED_PRECONDITION`: muestra ese estado en lugar de reintentar en bucle. Al
revocar una fuente, el host olvida su correspondencia de importación y su
último informe. Las reglas, los límites y los códigos de error están en
[Permisos y slots](security-model.md#lan-destination-rules).

## 7. Firma tu plugin { #7-sign-your-plugin }

!!! info "Lo que demuestra una firma"
    Una firma dice que el ZIP que instala el administrador es, byte a byte, el
    que **tú** publicaste. Tu clave pública viaja dentro del paquete
    (`cosign.pub` en la raíz del ZIP), y Evey fija su huella en el plugin al
    instalarlo: una actualización firmada con otra clave, o que ya no está
    firmada, se rechaza hasta que el administrador acepte el cambio. No dice
    nada de lo que hace el plugin: los permisos, los hosts y el análisis de la
    vista previa se siguen aplicando. Evey la comprueba sin conexión y dentro
    de su propio proceso (ECDSA P-256 sobre el SHA-256 del ZIP, el formato
    que produce `cosign sign-blob --key`): sin binario `cosign` en el
    servidor, sin red, sin registro de transparencia.

Solo necesitas [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) en tu
máquina.

Usa cosign 2: cosign 3 rechaza `--tlog-upload=false` sin una configuración
de firma, y el formato de Evey se comprueba precisamente con los comandos de abajo.

1. **Una vez: genera un par de claves.**

    ```sh
    # elige una frase de contraseña de verdad; cosign.key es privada, nunca la subas al repositorio
    COSIGN_PASSWORD="your-passphrase" cosign generate-key-pair
    # -> cosign.key (privada) y cosign.pub (el archivo que repartes)
    ```

2. **En cada versión: pon tu clave pública en la raíz del plugin, comprime
   y después firma** exactamente el archivo que vas a distribuir.

    ```sh
    cp cosign.pub hello-plugin/cosign.pub
    cd hello-plugin && zip -r ../hello-plugin.zip . && cd ..

    COSIGN_PASSWORD="your-passphrase" cosign sign-blob \
      --key cosign.key --tlog-upload=false --yes \
      --output-signature hello-plugin.zip.sig \
      hello-plugin.zip
    ```

3. **Compruébala antes de publicar**, con la misma verificación que hace el
   servidor:

    ```sh
    cosign verify-blob --key cosign.pub --signature hello-plugin.zip.sig \
      --insecure-ignore-tlog hello-plugin.zip      # -> Verified OK
    ```

4. **Publica los dos archivos juntos**: `hello-plugin.zip` (tu clave pública
   va dentro) y `hello-plugin.zip.sig`, uno junto al otro, para que una
   instalación por URL encuentre la firma en `<url>.sig`. Pon la huella de la
   clave (`sha256:...`, que Evey muestra en la tarjeta del plugin) en tu README
   y en las notas de la versión, para que los administradores puedan
   compararla antes de confiar en la clave.

En la instancia que lo instala, el administrador elige el ZIP en
**Administración → Plugins** y, en **Archivo de firma (.zip.sig, opcional)**,
su `.zip.sig`; por la API, la firma es el campo `sig` de la subida. Evey
verifica el paquete con la clave que lleva y muestra una de estas opciones:

- **Firmado por <editor>**: la clave está en la lista de **Editores de
  confianza** de la instancia.
- **Firmado - clave desconocida sha256:...**: la firma es buena, pero todavía
  no se confía en la clave. Un clic, **Confiar en esta clave**, la añade a la
  lista con un nombre.
- **Sin firma**, o **Firma no válida**.

La política decide qué ocurre: `EVEY_PLUGINS_COSIGN_POLICY=enforce` (por
defecto) solo admite claves de confianza, así que un paquete sin firma no se
instala; `warn` registra el veredicto y deja pasar toda instalación. El
administrador que instala tu plugin ve tu clave en la vista previa de
instalación, la aprueba ahí con un clic y luego instala. Sea cual sea la política, una actualización cuya
clave difiere de la versión instalada, o que abandona la firma, se rechaza
hasta que el administrador marque **El editor cambió, acepto la nueva clave**
en el diálogo de actualización. `EVEY_PLUGINS_COSIGN_PUBLIC_KEY` es
opcional: añade una clave a la lista de confianza al arrancar (marcada como
la del operador del servidor).

Errores habituales:

- **Cualquier cambio en el ZIP invalida la firma**, incluso volver a comprimir
  los mismos archivos. Firma el archivo que distribuyes, y vuelve a firmar en
  cada versión.
- **Conserva la misma clave** de una versión a la siguiente. Una clave nueva
  es un editor nuevo para cada administrador que te instaló: se le pedirá que
  la acepte. Cambia de clave a propósito, y dilo en las notas de la versión.
- **Solo se aceptan claves ECDSA P-256**, que es lo que crea `cosign
  generate-key-pair`. Las firmas sin clave (keyless) y las referencias KMS no
  se verifican.
- Un `.sig` sin `cosign.pub` en el ZIP, o al revés, cuenta como **Sin
  firma**.
- Una clave equivocada, un ZIP manipulado y un `.sig` que falta se leen
  todos como una firma fallida: con `enforce`, se rechaza la instalación o la
  actualización.

## 8. Lo que comprueba el instalador, en orden { #8-what-the-installer-checks-in-order }

Cada paso puede rechazar el paquete; el administrador ve el motivo, y el
registro del servidor tiene el detalle.

1. **Manifiesto.** `plugin.yaml` se lee directamente del ZIP: campos
   obligatorios, semver, permisos y capacidades conocidos, slots de la lista
   permitida, entradas de `external_fetch` que son nombres de host a secas,
   `web_root` presente cuando se declara `frontend`. El entrypoint tiene que
   poder arrancar: su primera palabra es un archivo del paquete o un comando
   de la imagen, y un script lanzado por su shebang (`entrypoint: main.py`)
   necesita en la imagen el intérprete de su `language`.
2. **Versión y ampliación de permisos.** Para un plugin ya instalado, la
   versión nueva tiene que ser mayor, y cualquier permiso, capacidad, slot o
   host nuevo detiene la instalación aquí hasta que el administrador aprueba
   la diferencia (`accept_permission_changes=true` en la ruta de subida).
3. **Firma y hash.** La firma se verifica con el `cosign.pub` que lleva el
   paquete, salvo si la política es `off`; un fallo solo bloquea con
   `enforce`. El hash del ZIP se
   guarda, y se vuelve a comprobar cuando se aplica una actualización
   revisada antes en la vista previa.
4. **Extracción** a una carpeta temporal: como mucho 5.000 entradas, 100 MB
   por archivo, 500 MB en total, una relación de compresión de 100:1, ningún
   enlace simbólico, ninguna ruta que salga del archivo. Una actualización
   nunca toca la versión en marcha hasta que pasan todos los pasos
   siguientes.
5. **Solo temas:** la hoja de estilos se sanea y se guarda, y un `theme.js`
   que coincide con un patrón prohibido hace que se rechace el paquete.
6. **Análisis estático** de cada archivo de texto: un hallazgo crítico
   rechaza el paquete; los avisos `deserialization` y `obfuscation` también,
   y `native_code`, los binarios compilados y los archivos comprimidos
   incrustados lo rechazan salvo que el manifiesto declare `native-binary`.
7. **Guardar y arrancar.** La carpeta temporal se pone en su sitio, se
   escribe la fila en la base de datos y se arranca el proceso.

Lo que busca el análisis está en
[Sandbox de plugins y modelo de amenazas](../SECURITY.md#static-analysis).
Los comentarios se eliminan antes del análisis, así que una línea comentada
no se señala.

## 9. Las condiciones en las que funciona tu proceso { #9-what-your-process-runs-under }

El servidor arranca el proceso con una prioridad de CPU más baja, un techo de
memoria, un límite de procesos e hilos y un límite de tamaño para su carpeta;
un vigilante detiene un plugin que los supera. Los valores por defecto son
256 MiB, 64 procesos y 100 MiB, y el administrador puede ajustarlos en
**Administración → Plugins → Límites de recursos**. Sin el permiso
`subprocess`, el proceso no puede lanzar procesos hijos, sea cual sea el
lenguaje; los hilos sí funcionan.

En todos los modos en los que el launcher se ejecuta, el sandbox limita el sistema de archivos a la carpeta del plugin y corta
todos los sockets de red (`basic` sin el launcher solo prohíbe `execve`). El modo que se aplica depende del
servidor, no del plugin:
[Sandbox de plugins y modelo de amenazas](../SECURITY.md#sandbox-modes) los
describe, y [Configurar el sandbox de plugins](sandbox-deployment.md) le dice
a un administrador cuál elegir.

## 10. Distribuir un plugin { #10-distribute-a-plugin }

No hay catálogo. Publica el plugin como releases de su propio repositorio de
GitHub: un administrador lo instala entonces pegando el enlace del
repositorio, `https://github.com/<owner>/<repo>`, y el plugin sigue ese
repositorio para sus actualizaciones
([Actualizaciones automáticas](../plugins.md#automatic-updates)). Un ZIP subido
o enlazado desde otro sitio también se instala, pero no sigue nada.

- Llama al repositorio `evey-plugin-<name>`, o `evey-theme-<name>` para un
  tema: una búsqueda con esos prefijos encuentra todos los plugins.
- Etiqueta cada release con `v` + la `version` del manifiesto y adjunta
  exactamente un `.zip`, su `.sig` (sección 7) y su `.sha256` (la salida de
  `sha256sum`). Si no hay `.sha256`, se usa el resumen que GitHub publica para
  el archivo.
- Conserva el `name` del manifiesto de una release a otra: es lo que vincula
  una actualización con su plugin. `display_name` puede cambiar libremente.
- Firma cada release con la misma clave. Una release solo se instala automáticamente si
  está firmada con la clave que Evey fijó al instalar y no pide nada nuevo; un
  plugin sin firmar siempre espera al administrador.
- Una release que pide un permiso, una capacidad, una zona de visualización o
  un host nuevos espera la aprobación del administrador: explica por qué en
  sus notas.
  Lo mismo ocurre con una release que cambia el `kind` o el `language` del
  manifiesto, y una pre-release (`1.2.0-beta.1`) nunca se instala sola.
- Cambiar el nombre del repositorio o transferirlo no es un problema: Evey lo
  sigue por su identificador permanente de GitHub.
- Indica los permisos y los hosts `external_fetch` en tu README: el
  administrador ve los permisos al instalar y los hosts al actualizar y en el
  Panel de seguridad, y tiene que aprobarlos; una sorpresa ahí es el primer
  motivo por el que se rechaza una instalación.

Los plugins del proyecto Evey se publican así, con un workflow de release que
puedes copiar: [evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather/blob/main/.github/workflows/release.yml)
construye un ZIP reproducible, lo firma con una clave guardada en los secretos
del repositorio y publica el ZIP, el `.sig` y el `.sha256` cuando se sube una
etiqueta de versión.

## 11. Solución de problemas { #11-troubleshooting }

| Síntoma | Causa | Solución |
|---|---|---|
| `plugin (language "nodejs", entrypoint "node main.js") cannot run on this image: the entrypoint runs "node", which is neither installed in this image nor shipped by the plugin` | A la imagen le falta el runtime que nombra el entrypoint. | Usa la imagen por defecto o `-nodejs`, [añade el runtime a la imagen](#a-runtime-the-image-does-not-carry), o escribe el plugin en Python. |
| `manifest: external_fetch entry "*.tmdb.org" is a wildcard - use explicit hostnames` | Los comodines se rechazan al instalar, sin excepciones. | Enumera cada nombre de host que necesites (`api.tmdb.org`, `image.tmdb.org`). |
| `manifest: frontend slot "admin.section" not allowed` | El slot no está en la lista permitida. | Elige un slot de la [lista de slots](api-reference.md#slots); `admin.nav` es el único slot de la zona de administración. |
| `manifest: network permission requires non-empty external_fetch` | Se ha declarado `network` sin hosts. | Añade los hosts, o quita el permiso. |
| `FetchLan` responde `FAILED_PRECONDITION` | No se ha concedido ningún servidor al plugin, el acceso se ha revocado (una actualización que cambió los permisos lo revoca), o el nombre del servidor se resuelve ahora a otra dirección. | En la tarjeta del plugin, concede el servidor, o confirma su nueva dirección. |
| «La versión 1.0.0 ya está instalada» (la subida responde `409`, código `plugin_version_installed`, o `plugin_version_older` para un ZIP más antiguo) | El ZIP lleva la versión ya instalada, o una más antigua. | Sube `version` por encima de la instalada, o desinstala primero. |
| `signature does not match the package and its signing key` | El `.sig` se hizo con otra clave, o el ZIP cambió después de firmarlo. | Vuelve a firmar exactamente ese ZIP con la clave privada que corresponde al `cosign.pub` que contiene. |
| `plugin blocked: theme.js contains forbidden pattern` | El analizador de scripts de temas ha encontrado una API prohibida. | Un tema solo puede llamar a `evey.theme.*`: consulta [Temas](../themes.md#what-the-scanner-refuses). |
| El registro termina con `memory quota exceeded (... MB > ... MB)` | El vigilante detuvo el plugin al pasar su límite de memoria. | Reduce el uso de memoria, o sube **Memoria máx. (MiB)** en **Límites de recursos**. |
| `bwrap: ... permission denied` | Modo `bubblewrap` dentro de Docker, bloqueado por el perfil seccomp o AppArmor del contenedor. | Quédate con el modo por defecto, `auto`. Si no, consulta [Configurar el sandbox de plugins](sandbox-deployment.md). |
| El módulo de interfaz no aparece | El plugin está desactivado, el nombre del slot está mal escrito o `src` no está dentro de `web_root`. | Comprueba el estado de la tarjeta, el nombre del slot y las peticiones `/api/v1/plugins/<id>/assets/...` en el panel de red del navegador. |

<!-- sources
runtimes, image variants: internal/adapters/driven/pluginrunner/runtime_availability.go - CheckEntrypoint, shebangInterpreters ; launcher_resolve.go - lookupLauncher, computeRuntimeReadPaths, runtimeRootExposable ; runner_start.go - resolveCommand, buildPluginEnv (JAVA_TOOL_OPTIONS, DOTNET_GCHeapHardLimit) ; runner_landlock.go - safeProcFiles ; internal/app/plugin/install.go - parseAndValidateManifest ; Dockerfile (RUNTIMES lean/nodejs/full) ; added runtimes measured by pluginrunner/runner_runtimes_test.go - TestRuntimeLaunchers (scripts/plugin-runtimes-itest.sh, testdata/runtimes/Dockerfile)
stubs copied at start, NODE_PATH: internal/adapters/driven/filesystem/plugin_fs.go - CopySDKStubs ; internal/adapters/driven/pluginrunner/runner_start.go ; sdk/python/README.md ; examples/plugins/nodejs-example/package.json
dev stack: DEV.md (Quick Start) ; Makefile - setup, dev ; docker-compose.yml (evey-data/plugins:/data/plugins)
example: examples/plugins/nodejs-example/main.js, plugin.yaml
env vars: internal/adapters/driven/pluginrunner/runner_start.go (EVEY_PLUGIN_ID, EVEY_PLUGIN_SOCK, EVEY_HOST_SOCK)
upload route, fields: internal/adapters/driving/http/plugin_asset_handler.go (plugin, sig, accept_permission_changes)
host RPC permissions: internal/adapters/driving/grpcapi/plugin_interceptor.go ; peer auth: internal/adapters/driving/pluginhost/peer_creds.go
host RPCs: internal/adapters/driving/pluginhost/host_server.go - Log, GetConfig, SetConfig, GetData ; fetch.go - Fetch (GET/HEAD, maxFetchBytes, fetchTimeout) ; fetch_lan.go - FetchLan
frame connect-src: frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc ; internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy
bridge: frontend/packages/client/src/plugins/bridgeScript.ts - EveyBridge
cosign: internal/adapters/driven/pluginrunner/cosign.go - NewCosignVerifier, readPackageKey, verifyBlobSignature ; cosign 3 vs --tlog-upload=false: release run of the project's plugin repositories (cosign-installer default) ; internal/config/config.go - CosignPolicy validation
distribution, repository links: internal/app/plugin/install_source.go - resolveInstallSource ; internal/adapters/driven/pluginrelease/github.go - Latest (one .zip, .sha256 or asset digest) ; internal/app/plugin/auto_update.go ;
install order: internal/app/plugin/install.go - installLocalZip, parseAndValidateManifest, resolveExistingPlugin, verifyPluginIntegrity, extractPluginToStaging, validateStagedPlugin, checkEscalatedWarnings, swapAndPersistPlugin ; update.go - ApplyUpdate ; zip limits: docs/SECURITY.md (ZIP extraction)
resource limits: internal/config/config.go - Plugins ; internal/adapters/driven/pluginrunner/runner_resmon.go ; i18n admin.plugins.resourceLimits.*
error texts: internal/adapters/driven/pluginrunner/manifest.go ; internal/domain/plugin/model.go ; internal/app/plugin/install.go ; cosign.go ; runner_resmon.go
-->
