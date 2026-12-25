---
source_sha: a02c190493b2734604d42678e84b47efd66f022d54a29c1251ee233baa580278
reviewed: true
---
# Actualizaciones de las apps servidas por la instancia { #app-updates-served-by-the-instance }

Las apps para teléfono y para TV cargan su JavaScript desde la instancia de
Evey a la que están conectadas. Una corrección del JavaScript de la app llega
así a un dispositivo sin una publicación en la tienda, en cuanto se actualiza
su servidor. Los cambios nativos siguen necesitando una.

Una app solo avanza: toma una versión más reciente que la que ejecuta y
conserva su propio código frente a un servidor más antiguo.

## Cómo encajan las piezas { #how-it-fits-together }

- **La imagen lleva los bundles.** `make client-updates` construye un bundle
  firmado por app, plataforma (el teléfono para Android e iOS, la TV para
  Android) y runtime nativo en `client-updates/`, y la imagen copia ese directorio a
  `/app/client-updates` (`EVEY_CLIENT_UPDATES_DIR`). Una imagen construida sin
  ese paso no sirve ninguna actualización, y las apps conservan el código con
  el que se construyeron.
- **El servidor solo entrega bytes.**
  `GET /api/v1/client-updates/{app}/manifest` y
  `.../assets/{platform}/{runtime}/{name}` hablan el protocolo Expo Updates
  (`internal/adapters/driving/http/client_update_handler.go`). La instancia no
  guarda ninguna clave, no construye ningún manifiesto y solo abre archivos
  dentro de ese directorio.
- **Las apps verifican.** Cada bundle está firmado por el proyecto y se envía
  con el certificado de la clave que lo firmó; las apps comprueban ese
  certificado contra la raíz compilada en ellas,
  `frontend/client-updates/certificate.pem`. Una instancia solo puede
  distribuir código publicado; todo lo demás se rechaza en el dispositivo.
- **Las apps nunca retroceden.** Consulta «Suelo de versión» más abajo.
- **Las apps siguen al servidor activo.** Una vez elegido un servidor, la app
  apunta expo-updates hacia él y descarga su bundle en segundo plano
  (`frontend/packages/client/src/native/clientUpdates.ts`). El bundle arranca
  en el siguiente inicio. El teléfono ofrece un reinicio cuando es una versión
  de la app distinta de la que está en marcha, nunca encima del reproductor; la
  TV nunca, porque recargar en caliente es demasiado pesado para un aparato pequeño. Sin
  servidor elegido, la app no pregunta a nadie.

## Versión del runtime nativo { #native-runtime-version }

Un bundle solo funciona en la compilación nativa para la que se hizo. Cada app
declara una `runtimeVersion` en su `app.json` (`mobile-3`, `tv-3`), y un
bundle se almacena y se solicita con ese nombre.

**Sube `runtimeVersion` en el mismo cambio que cualquier cosa nativa**: un
módulo nativo nuevo o actualizado, una actualización del SDK de Expo o de
React Native, un plugin de configuración, el manifiesto de Android o el código
Go enlazado en `offline-audio`. La app para teléfono mantiene su proyecto
Android en git, así que el valor también vive en
`frontend/apps/mobile/android/app/src/main/res/values/strings.xml`.

Una instancia no tiene ningún bundle para un runtime con el que no se
construyó: una compilación de la tienda más antigua o más reciente
sencillamente conserva su propio código.

## El runtime nativo anterior { #the-previous-native-runtime }

Una tienda tarda días en publicar una compilación, y los dispositivos tardan
aún más en instalarla. Para que mientras tanto sigan recibiendo el código de la
app, una versión lleva también bundles para el runtime anterior al declarado:
el mismo commit, construido con las dependencias con las que se hicieron esas
compilaciones de la tienda.

`frontend/previous-runtime/` contiene lo que difiere, y nada más:

- `runtime.json`: el runtime anterior de cada app, sus plataformas y las
  dependencias fijadas a sus versiones anteriores;
- `previous-pnpm-lock.yaml` y `patches/`: el lockfile y los parches correspondientes.

`frontend/scripts/previous-runtime-tree.mjs` prepara una copia del frontend con
esas dependencias, fuera del repositorio, y
`build-client-update.mjs --previous-runtime` construye a partir de ella. La CI
hace ambas cosas en cada pull request y comprueba allí los tipos de las apps:
un código que necesita algo que falta en la compilación nativa anterior falla
antes de fusionarse. Por eso una función nativa se busca en tiempo de
ejecución, nunca se da por supuesta.

- Tras un cambio de dependencias en las apps, ejecuta
  `make previous-runtime-lock` y haz commit de `previous-pnpm-lock.yaml`. Su nombre lo deja
  fuera del alcance de Dependabot: audítalo con el script de preparación y
  `pnpm audit`.
- Cuando suba `runtimeVersion`, sustituye el contenido de la carpeta por las
  versiones, el lockfile y los parches del runtime que se deja atrás. Solo se
  sirve un runtime anterior: un dispositivo con dos runtimes de retraso conserva
  su propio código.
- Cuando los dispositivos se hayan actualizado, borra la carpeta. No cambia nada
  más.

## Suelo de versión { #release-floor }

Una firma dice quién publicó una versión, no que sea reciente. Sin nada más,
cualquier servidor, o cualquiera en el camino de una conexión HTTP sin cifrar,
podría entregar a una app una versión firmada antigua y traer de vuelta un
fallo corregido desde entonces.

- Una versión está fechada por el commit desde el que se construyó
  (`createdAt` en el manifiesto firmado, fecha del committer).
- Cada dispositivo mantiene un suelo: la más reciente entre la fecha del
  commit desde el que se hizo su compilación de la tienda (registrada por
  la compilación) y la de la versión servida más reciente que se ha mostrado en él. El
  suelo solo sube.
- La app no descarga nada por debajo del suelo y arranca la versión más
  reciente que tiene a esa altura o por encima, venga del servidor que venga.
  Un servidor que no sirve nada, o algo más antiguo, deja a la app con lo que
  tiene.
- El código integrado en la app siempre puede ejecutarse. Es el que arranca
  cuando nada de lo almacenado sirve. También está fechado por su commit, no
  por el momento en que se compiló la app, de modo que la versión del mismo
  commit, y de cualquier commit posterior, se toma en su lugar.
- El JavaScript mantiene el mismo suelo por su parte y se niega a ejecutarse
  por debajo.

Lo que se deduce de ello:

- Frente a un servidor más antiguo, una app ejecuta un JavaScript más reciente
  que el que ese servidor traía, como hace una compilación de la tienda. La
  API del servidor tiene que seguir siendo compatible con clientes más
  recientes.
- Cuando el guardián descarta una versión que ya se había mostrado, la
  anterior suele estar por debajo del suelo: la app ejecuta su código
  integrado hasta que la instancia publica una versión más reciente.
- Una compilación se fecha por el commit que Gradle registra
  (`evey_client_update_floor`, referenciado desde el manifiesto de Android
  para que la reducción de recursos de la compilación de release lo
  conserve). Una compilación que ha perdido ese registro se fecha por su
  manifiesto integrado, unos minutos después del commit. Nada que no sea una
  firma puede hacer que una compilación rechace todas las actualizaciones:
  una compilación de la tienda no se puede reparar con una actualización que
  rechaza. `scripts/check-expo-updates-patch.mjs` garantiza ambas cosas.
  La compilación de iOS registra el mismo commit en `Expo.plist`
  (`EveyClientUpdateFloor`): el plugin de configuración
  `withClientUpdatesIos` lo escribe en el prebuild y una fase de compilación
  lo refresca en cada compilación de Xcode.
- Dos compilaciones de un mismo commit son dos versiones con casi la misma
  fecha. Las apps almacenan una versión por fecha: si las dos fechas
  coinciden, la segunda no se almacena y la app conserva lo que ejecuta.
  Construye una sola vez por versión.

Nada sin firmar dirige todo esto: las apps ignoran los filtros de manifiesto,
las cabeceras definidas por el servidor, la parte de extensiones y las
directivas, y no envían a los servidores ni un identificador de instalación ni
el texto de un cierre inesperado anterior.

## Cuando una actualización se comporta mal { #when-an-update-misbehaves }

- Un bundle que falla antes de mostrarse por primera vez lo descarta
  expo-updates, que vuelve al anterior o al código integrado en la app.
- Un bundle que se muestra y luego muere en cada inicio lo atrapa el guardián
  de la propia app (`clientUpdateBootGuard`): tras tres inicios seguidos que
  terminaron sin estabilizarse, el siguiente pide la misma vuelta atrás.
- Un bundle descartado no se vuelve a probar. La instancia tiene que publicar
  otro.
- Cuando el bundle descartado no deja nada que arrancar (el anterior está por
  debajo del suelo), la app se reinicia sola con su código integrado. En iOS,
  que no puede reiniciarse a sí mismo, el código integrado se carga en el
  sitio.

## El parche de expo-updates { #the-expo-updates-patch }

`frontend/patches/expo-updates@*.patch` lleva lo que el diseño necesita y para
lo que expo-updates no tiene ningún ajuste:

- las direcciones de los assets de un manifiesto pueden ser relativas,
  resueltas contra la dirección del manifiesto, de modo que un mismo
  manifiesto firmado es válido en todas las instancias;
- la petición de vuelta atrás del guardián descarta una actualización incluso
  cuando ya ha arrancado con éxito antes;
- cuando eso no deja nada que arrancar, la app se reinicia con su código
  integrado (Android) o lo carga en el sitio (iOS) en lugar de fallar;
- el suelo de versión, y el arranque por versión en lugar de por dirección de
  servidor;
- el código integrado en la app está fechado por su commit;
- una versión ya almacenada se adopta, no se descarga de nuevo, cuando otra
  dirección la sirve (la misma instancia desde la red local y desde fuera);
- cada asset debe llevar su hash en el manifiesto firmado;
- los certificados se comprueban en el más tardío entre el reloj del
  dispositivo y el suelo, y una versión no puede estar fechada después de la
  caducidad de su certificado de firma;
- las entradas sin firmar y las cabeceras identificativas citadas arriba se
  eliminan.

El parche lleva cada regla dos veces, en las fuentes Kotlin y en las fuentes
Swift del paquete. iOS ya resuelve por sí solo las direcciones relativas de
los assets.

Vuelve a crear el parche cuando se actualice expo-updates; la dependencia está
fijada a la versión exacta parcheada.

## Lo que una compilación debe tener { #what-a-build-must-have }

`frontend/scripts/check-expo-updates-patch.mjs` comprueba, para las dos apps:
que el parche está en las fuentes que compilan Android e iOS, que el certificado y
sus metadatos están configurados (sin certificado, expo-updates no verifica
nada), que el certificado es una raíz y las apps verifican a través de ella,
que la compilación registra su suelo de versión, que ningún ajuste amplía lo
que las apps aceptan, y que la versión del runtime nativo coincide con
`app.json`. El proyecto iOS del teléfono lo genera el prebuild, así que sus
ajustes se comprueban en el plugin de configuración que los escribe. Se
ejecuta antes de cada compilación Gradle de las apps, y en el
gate en cualquier rama que toque las dependencias, sus parches, el certificado
o el lado nativo de una app.

## Claves { #keys }

Dos claves, creadas por `frontend/scripts/client-update-certificate.sh`:

- **La raíz** (`root <dir>`), una sola vez. Su certificado es
  `frontend/client-updates/certificate.pem`, compilado en cada compilación de
  la tienda; su clave está cifrada con una frase de contraseña y permanece
  fuera de línea, con una copia de seguridad. Nunca va a una máquina de
  compilación. Perderla, o tener que sustituirla, implica una nueva
  compilación de la tienda de las dos apps antes de poder servir de nuevo una
  actualización.
- **El certificado de firma** (`leaf <dir> [days]`), un año por defecto,
  emitido por la raíz. Su clave es la que usa una compilación de publicación.

Su certificado es público (cada manifiesto firmado lo lleva), y hay una copia
en el repositorio, `frontend/client-updates/signing-certificate.pem`. La CI lo
comprueba en cada ejecución: un aviso desde 60 días antes de que caduque, un
fallo desde 30 (`make client-update-cert-check`). El job de firma exige además
que la clave que tiene sea la de ese certificado.

Renuévalo con `make client-update-cert-renew`, en la máquina que guarda la
clave raíz: el par actual pasa a `retired/`, se emite uno nuevo para un año,
se actualiza la copia pública y los dos secretos del entorno
`client-update-signing` se reemplazan mediante `gh` (los comandos se muestran
cuando `gh` no tiene sesión iniciada). Haz commit de la nueva copia pública.
Nada cambia en las apps: solo conocen la raíz. El comando se niega mientras al
certificado actual le queden más de 60 días
(`EVEY_CLIENT_UPDATE_RENEW_FORCE=1` lo fuerza).

Renueva el certificado de firma antes de que caduque: la herramienta de
publicación rechaza uno al que le quedan menos de 30 días, y los dispositivos
rechazan una versión en cuanto su certificado ha caducado, de modo que una
imagen deja de entregar su bundle un año después de la emisión de su
certificado (los dispositivos conservan lo que ya tienen). No hay revocación:
una clave de firma filtrada vale hasta que caduca su certificado, y solo para
versiones fechadas antes. Sustituir la raíz es el único corte más temprano.

## Publicar una versión { #releasing }

1. `EVEY_CLIENT_UPDATE_KEY_FILE=<signing key> EVEY_CLIENT_UPDATE_CERT_FILE=<signing certificate> make client-updates`
   una vez, en el commit de la versión con el árbol limpio, antes de construir
   la imagen. El bytecode de Hermes no es reproducible: dos ejecuciones dan
   dos actualizaciones distintas, así que todas las arquitecturas de una
   versión deben llevar la misma salida. La herramienta se niega a publicar
   por encima de una versión más reciente.
2. Construye la imagen. La construcción falla con un bundle sin firmar,
   construido desde otro commit, o destinado a un runtime que no es
   ni el que las apps declaran ni el anterior.

La CI lo hace solo para las etiquetas de versión (`v*.*.*`), en dos jobs
(`.github/workflows/ci.yml`):

- uno construye los bundles sin firmar, con todas las dependencias de las apps
  y sin ninguna clave;
- otro los firma, con la clave y nada más que un checkout:
  `frontend/scripts/sign-client-update.mjs` no carga ninguna dependencia, y
  rechaza un bundle que no sea el del commit etiquetado, para los runtimes que
  las apps declaran en ese commit y para los anteriores, fechado por ese commit, con archivos que
  son lo que dice el manifiesto.

La construcción de la imagen de cada arquitectura toma después esa misma
salida firmada. Una etiqueta cuyos bundles no se pueden firmar falla, no sale
sin ellos.

Lo que la firma no cubre: el job de construcción ejecuta las dependencias de
las apps, y una de ellas podría alterar el JavaScript antes de que se firme.
El job de firma comprueba la forma, el commit y la fecha de un bundle, no lo
que hace su bytecode. La defensa es el lockfile congelado y la revisión de
cada subida de dependencia.

Las imágenes construidas desde una rama o a mano no llevan ningún bundle. Un
bundle firmado para una rama sería aceptado por todas las apps publicadas,
desde cualquier servidor, y subiría su suelo por encima de las versiones.

El job de firma se ejecuta en el entorno de GitHub `client-update-signing`,
que guarda los dos secretos `EVEY_CLIENT_UPDATE_SIGNING_KEY` y
`EVEY_CLIENT_UPDATE_SIGNING_CERT` (dos archivos PEM, enteros) y solo deja
entrar las etiquetas `v*.*.*`: una rama que modifica el workflow no puede
leerlos. Sustituye los dos cuando se renueve el certificado de firma.

Ninguna clave privada entra nunca en el repositorio ni en una imagen, y las
claves solo se pasan como rutas de archivo.

<!-- sources
routes and what the server serves: internal/adapters/driving/http/client_update_handler.go ; internal/adapters/driving/http/client_update_handler_test.go ; internal/config/config.go - EVEY_CLIENT_UPDATES_DIR
following the active server, restart prompt, launch guard: frontend/packages/client/src/native/clientUpdates.ts - followClientUpdateSource, clientUpdateBootGuard, clientUpdateMarkSettled ; frontend/packages/client/src/native/clientUpdates.test.ts ; i18n common.clientUpdate.*
floor, launch by release, certificates, dropped inputs: frontend/patches - the expo-updates patch
build checks: frontend/scripts/check-expo-updates-patch.mjs ; Dockerfile
keys and publication: frontend/scripts/client-update-certificate.sh ; frontend/scripts/build-client-update.mjs ; frontend/scripts/previous-runtime-tree.mjs ; frontend/previous-runtime/runtime.json ; frontend/scripts/sign-client-update.mjs ; .github/workflows/ci.yml (client-updates-build, client-updates-sign)
-->
