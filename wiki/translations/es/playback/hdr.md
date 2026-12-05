---
source_sha: cc6049a270c153b2e8f7a5a159bcd50a7e5bae488b5abc5f913c699e36b841cb
reviewed: true
---
# HDR y Dolby Vision { #hdr-and-dolby-vision }

**En resumen:**

- El **HDR** es una imagen con zonas brillantes más intensas y colores más
  ricos que la imagen habitual (llamada **SDR**). Dolby Vision es un tipo de
  HDR. El HDR necesita una pantalla capaz de mostrarlo.
- En una pantalla HDR con la app de Android o de Android TV (y un dispositivo
  que descodifique HEVC), recibes la imagen HDR original, siempre que nada
  más obligue a convertirla.
- En cualquier pantalla que no sea HDR, el servidor convierte la imagen a SDR.
  Es a propósito: el HDR mostrado en una pantalla SDR se ve gris y apagado. Un
  navegador web con una pantalla SDR recibe SDR; uno que informa de una
  pantalla HDR y descodifica HEVC conserva HDR10 y HLG.
- Dolby Vision llega a una pantalla que lo declara, a través de la app de
  Android TV o de Android para teléfono. Cualquier otra pantalla HDR recibe la imagen HDR10 que el título
  lleva debajo, cuando lleva una. Consulta [Dolby Vision](#dolby-vision).
- Convertir HDR a SDR es el trabajo más pesado que puede hacer el
  procesador. Una tarjeta gráfica ayuda: consulta
  [Aceleración por hardware](../administration/hardware-acceleration.md).

El resto de esta página explica cada caso: la imagen original, una nueva
codificación que conserva el HDR, o una conversión a SDR. Las reglas
generales de la reproducción están en
[Cómo elige Evey el modo de reproducción](how-playback-is-decided.md).

## Lo que verás, según el dispositivo { #what-you-will-see-by-device }

| Tu pantalla | Lo que llega |
| --- | --- |
| Una pantalla HDR con Android TV o un teléfono Android, con descodificador HEVC | El original HDR10 o HLG, intacto, salvo que otra cosa (bitrate, resolución, un subtítulo incrustado) obligue a volver a codificar. |
| Un navegador | Una conversión a SDR en una pantalla SDR. Cuando el navegador informa de una pantalla HDR (`dynamic-range: high`) y descodifica HEVC, se conservan HDR10 y HLG. Para un título Dolby Vision, consulta [Dolby Vision](#dolby-vision). |
| Un receptor de envío | Lo que el receptor ha indicado sobre su propia pantalla: consulta [Enviar a Chromecast](casting.md). |
| Una pantalla SDR, en cualquier sitio | Una conversión a SDR. |

Mostrar HDR en una pantalla SDR sin convertirlo da colores grises y
apagados, así que el servidor nunca lo envía. Las apps de Android comprueban
la pantalla cada vez que empieza una reproducción, no una sola vez al
instalarse: si conectas una tele HDR a un reproductor multimedia, el cambio
se nota en el siguiente título, cambio de pista o cambio de calidad.

## Cuándo se conserva el original { #when-the-original-is-kept }

El vídeo HDR10 o HLG se envía tal cual cuando el reproductor indica que su
pantalla muestra HDR y que descodifica el códec, y ningún otro motivo
(bitrate, resolución, contenedor) obliga a volver a codificar.

## Cuándo hay que volver a codificar el vídeo de todos modos { #when-the-video-must-be-re-encoded-anyway }

Un límite de bitrate, un límite de resolución o un subtítulo que hay que
incrustar pueden obligar a volver a codificar una fuente HDR. Entonces el HDR
se conserva si se cumple todo esto:

- el reproductor indica una pantalla HDR y descodifica HEVC;
- el servidor tiene una tarjeta gráfica que ha demostrado, durante su
  medición, que codifica HEVC de 10 bits con HDR;
- esa tarjeta está disponible para este flujo.

El resultado es HEVC de 10 bits con la señalización HDR de la fuente (color
BT.2020, transferencia PQ o HLG). Los metadatos dinámicos de HDR10+ no se
conservan: un título HDR10+ se reproduce como HDR10 por este camino.

Cuando falla una de las condiciones, el procesador o la tarjeta convierten la
imagen a SDR (tone-mapping) antes de codificarla. Información del flujo
muestra entonces **HDR convertido a SDR (tone-mapping)**.

Si se podría haber enviado el original pero el servidor todavía no puede
servirlo como copia (por ejemplo, porque su índice de posicionamiento aún se está
construyendo), el vídeo se vuelve a codificar conservando el HDR en una
tarjeta así, e Información del flujo muestra **Copia no disponible, HDR
conservado en la recodificación**.

## Cuando la pantalla es SDR { #when-the-screen-is-sdr }

Un reproductor que no indica una pantalla HDR recibe una imagen convertida a
SDR. La conversión se hace en la tarjeta gráfica cuando ha demostrado que
puede (VAAPI con OpenCL, por ejemplo), y si no en el procesador: con un
filtro optimizado SIMD (AVX2) cuando la versión de ffmpeg lo incluye, y con
una cadena de filtros portátil si no.

!!! note "Nota"
    En el procesador, convertir HDR a SDR es la transcodificación más cara
    que existe. El servidor mide un techo de resolución aparte para el HDR,
    normalmente más bajo, así que un título HDR puede convertirse a una
    resolución más baja que uno SDR en la misma máquina. Consulta
    [Transcodificación](transcoding.md#the-server-measures-itself).

## Dolby Vision { #dolby-vision }

Un reproductor dice dos cosas distintas sobre su pantalla: si muestra HDR y
si muestra Dolby Vision. Evey nunca deduce la segunda de la primera: enviar
Dolby Vision a una pantalla que solo maneja HDR10 da colores equivocados. Hoy
las apps de Android TV y de Android para teléfono declaran Dolby Vision,
según lo que indica la pantalla; un navegador y un receptor de envío declaran
solo HDR.

Lo que se sirve depende del perfil de la pista:

| Perfil Dolby Vision | Pantalla que declara Dolby Vision | Otra pantalla HDR | Pantalla SDR |
| --- | --- | --- | --- |
| **8.1** (capa base compatible con HDR10) | Se conserva tal cual y se anuncia como Dolby Vision. | Se trata como HDR10: se aplican las reglas de arriba, el original puede conservarse. | Convertido a SDR. |
| **7** (Blu-ray UHD, dos capas) | Se copia como perfil 8.1: se retira la capa de mejora y se conservan los metadatos Dolby Vision de cada imagen. Información del flujo: **Convertido al perfil 8.1, sin recodificar**. | Se copia solo su capa base HDR10. Información del flujo: **Capa base HDR10 servida sola, sin recodificar**. | Convertido a SDR. |
| **5** (sin capa base HDR10) | Convertido a SDR. | Convertido a SDR. | Convertido a SDR. |

Una pista de perfil 7 se copia desde un archivo Matroska cuyo índice de
búsqueda se conoce. Desde un archivo MP4, o mientras el índice aún se está
construyendo, se vuelve a codificar su capa base: en HEVC de 10 bits
conservando el HDR cuando el servidor tiene un codificador así (Información
del flujo: **Capa base Dolby Vision recodificada (HDR conservado)**), o
convertida a SDR si no.

Los metadatos HDR10+, cuando el título los lleva, están en la capa base y
pasan intactos por cada una de estas copias.

Si el dispositivo no consigue descodificar el flujo de perfil 8.1, la app
vuelve a pedir el título una vez, sin declarar Dolby Vision, y reproduce la
capa base HDR10.

## Comprobar lo que ha pasado { #checking-what-happened }

**Información del flujo** muestra la decisión sobre el vídeo y, entre los
motivos, la conversión a SDR o el HDR conservado. Todos los caminos que
convierten a SDR lo indican ahí, con una excepción: cuando la tarjeta
gráfica está llena justo cuando empieza un flujo, el flujo pasa al
procesador después de calcularse la Información del flujo.
**Administración → Reproduciendo ahora** muestra el motor que se usa de
verdad.

<!-- sources
decision: internal/app/transcoding/decision.go - evaluateVideo (hdr_tonemapping_needed, dovi_profile81_copy, dovi_base_layer_copy, dovi_base_layer, DoViBaseLayerServable, doViBaseLayerIsHDR10)
profile 7 copy and its fallback: internal/app/transcoding/playback_plan_resolver.go - settleDoViBaseLayer, matroskaSource ; internal/adapters/driven/mkvgo/ondemand.go - buildPlan (DolbyVisionToProfile81, DolbyVisionToBaseLayer) ; internal/adapters/driving/http/transcode_ondemand.go - planDolbyVision, stampOfPlan ; tests: internal/app/transcoding/playback_plan_resolver_dovi_test.go
dolby vision announced: internal/app/transcoding/manifest_generator.go (CopySupplementalCodecs) ; internal/adapters/driving/http/transcode_ondemand.go - buildHybridMaster
who declares Dolby Vision: frontend/packages/media-caps/src/displayHdr.ts - displaySupportsDolbyVision ; frontend/packages/client/src/native/displayHdr.ts - probeDisplayDolbyVision ; frontend/apps/tv/src/hooks/usePlaySession.ts, frontend/apps/mobile/src/hooks/usePlaySession.ts (probeDolbyVision) ; frontend/packages/client/src/native/deviceCodecs.ts - getDeviceDolbyVisionSupport ; internal/adapters/driving/http/client_capabilities.go - dvQuerySupported
retry without Dolby Vision: frontend/packages/client/src/native/playSession.ts - refuseDolbyVision ; frontend/packages/client/src/native/playerErrorDiag.ts - videoDecoderFailure ; frontend/apps/tv/app/(auth)/player/[id].tsx, frontend/apps/mobile/app/(auth)/player/[id].tsx (native_dolby_vision_refused)
re-encode with HDR kept, copy unavailable: internal/app/transcoding/playback_plan_resolver.go - Decide (hdr_copy_unavailable) ; internal/app/transcoding/resolver_route.go - naturalRoute, passthroughWanted, hwTonemapWanted
hdr signalling carried: internal/adapters/driven/ffmpeg/hls_args_hw.go - hwHDRPassthroughArgs (no HDR10+ metadata)
dovi copy rule: internal/app/transcoding/copy_eligibility.go (dovi_profile, DoViBLCompat)
who declares an HDR screen: frontend/packages/client/src/native/displayHdr.ts - probeDisplayHdr ; frontend/packages/client/src/native/playSession.ts (supportsHdr) ; frontend/apps/web/src/cast-receiver/receiverLogic.ts (hdr=1) ; frontend/packages/client/src/web/codec.ts - canDisplayHdr (dynamic-range: high)
tonemapx, software HDR ceiling: internal/adapters/driven/ffmpeg/tonemapx.go ; internal/pkg/hdr/hdr.go ; docs/adr/0017-software-hdr-tonemap-delivery-resolution.md
tests: internal/app/transcoding/route_golden_test.go ; internal/app/transcoding/route_tonemap_report_test.go
labels: i18n player.streamInfo.reason.* ; player.streamInfo.doviProfile81Copy, doviBaseLayerCopy ; admin.nowPlaying
plain opening: rules below ; tone mapping cost: internal/app/transcoding/calibration_service.go (separate HDR ceiling)
-->
