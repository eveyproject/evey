---
source_sha: d57fbec5deb6a085e883037a1ba2450f54fe55a5608fea644dd0288d682b3c54
reviewed: true
---
# Supervisión y registros { #monitoring-and-logs }

Dónde ver lo que está haciendo el servidor, para el administrador que quiere
comprobar su estado más que arreglar algo: desde lo que se reproduce ahora
mismo hasta las estadísticas del mes, con los registros por medio. Si tienes
un síntoma que investigar, empieza por
[Solución de problemas](troubleshooting.md).

## Lo que se reproduce ahora { #what-is-playing-now }

**Administración → Reproduciendo ahora** muestra todos los flujos en curso:
quién, qué, en qué dispositivo, y cómo, pista por pista (copiada,
transcodificada, y el backend que la codifica). Un administrador puede
**Detener** una sesión o **Enviar mensaje** al espectador.

La tarjeta **Quién está en línea** del panel principal muestra quién está
conectado ahora mismo, por perfil, con el tiempo que ha pasado desde la
última señal de cada app. Un Chromecast cuya televisión mantiene cargado el
receptor de Evey sigue en la lista después de que su reproducción haya
terminado y haya salido de **Reproduciendo ahora**; **Detener este
Chromecast** le envía una orden de parada, que la televisión aplica en unos 30
segundos.

**Administración → Estado del sistema** muestra el procesador, la memoria,
el ancho de banda y el almacenamiento, y qué parte de la capacidad de
transcodificación está en uso. También lista los discos de la máquina, cada
uno con el tiempo medio que esperó una petición durante el último minuto, su
ocupación y sus caudales de lectura y escritura. La espera es la cifra que hay
que vigilar: un disco puede estar ocupado al 100 % y seguir el ritmo, mientras
que uno que hace esperar a cada petición varias veces más que en reposo
convierte la reproducción en almacenamiento en búfer, aunque el procesador
parezca libre. Un disco se marca como **Saturado** cuando su espera alcanza al
menos 20 ms y al menos 2,5 veces su espera en reposo, con el disco ocupado o el
procesador esperándolo. La tarjeta de CPU indica qué parte del tiempo del
procesador se pasó esperando a los discos.

**Tendencias**, bajo las tarjetas en directo, dibuja las últimas 24 horas,
7 días o 30 días a partir de las muestras que el servidor registra cada minuto:
procesador y espera de disco, memoria, la espera de disco con sus líneas de
reposo y de saturación, ocupación y caudal de los discos, red entrante y
saliente junto al streaming realmente servido, flujos y transcodificaciones, y
el llenado de los discos de las bibliotecas. Procesador, discos y red son de
toda la máquina: una copia u otro servicio que lea los mismos discos aparece
ahí también. El panel lleva una tarjeta **Discos** con el disco que más espera.

<figure class="evey-shot" markdown="span">
  ![Administración → Estado del sistema en el servidor de demostración](../images/admin-system-health.webp){ loading=lazy }
  <figcaption><strong>Administración → Estado del sistema</strong>, con el trabajo en segundo plano que se ejecuta debajo (interfaz en inglés).</figcaption>
</figure>

## Registros { #logs }

**Administración → Registros y depuración** busca en el registro del servidor y
lo sigue en directo (**En vivo**), filtrado con **Zona** a una sola parte
(reproductor y transcodificación, índice de posicionamiento, subtítulos,
detección de intros, Chromecast, autenticación, infraestructura...). Es el
primer sitio donde mirar cuando un usuario informa de un problema.

El mismo registro está en el disco, un archivo JSON por día en
`./evey-data/logs/` (`/data/logs/evey-YYYY-MM-DD.log` en el contenedor), más
un archivo con sufijo de hora (`evey-YYYY-MM-DD-HH.log`) cuando un archivo pasa de
50 MB (`EVEY_LOG_MAX_SIZE_MB`), y se guarda 90 días por defecto. `docker compose logs evey` solo muestra lo
que el contenedor escribe mientras arranca, que es lo que hay que leer
cuando el servidor no llega a arrancar. Ver
[Solución de problemas](troubleshooting.md#the-logs).

## Cómo ha ido de verdad la reproducción { #how-playback-actually-went }

**Administración → Calidad de streaming** se construye con lo que informan
los reproductores mientras reproducen (nivel del búfer, rebuffering,
velocidad, en formato CMCD): cada cuánto han tenido que esperar los
espectadores, los títulos que más se detienen y los tipos de dispositivo que
tienen problemas, en el último día o la última semana.

El servidor también actúa en consecuencia. Cuando un tipo de fuente hace
esperar a los espectadores una y otra vez, baja durante un tiempo la
calidad máxima para ese tipo de fuente, además del techo calibrado, y
después quita el límite por sí solo. Los límites activos aparecen en
**Límites de calidad automáticos**, con el motivo y la fecha de caducidad;
**Restablecer** quita uno en el momento.

### Una reproducción cada vez, desde otra herramienta { #one-playback-at-a-time-from-another-tool }

Para responder a "¿por qué se ha quedado cargando esta reproducción?" desde tu
propio panel, el servidor lista sus sesiones de reproducción recientes con su
calidad, y da el detalle de cada una, a un administrador o a una clave de API
con el alcance `qoe:read`:

```bash
curl -H "Authorization: Bearer evey_..." \
  "https://media.example.com/api/v1/admin/qoe/sessions?limit=20"
curl -H "Authorization: Bearer evey_..." \
  "https://media.example.com/api/v1/admin/qoe/sessions/<session id>"
```

Cada sesión dice quién reprodujo (cuenta y perfil), en qué dispositivo, qué
título, qué decidió el servidor (copia o transcodificación para cada pista,
con los códigos de motivo) y qué sirvió, el límite de calidad temporal que
aplicó si lo hubo, y cómo fue: el tiempo hasta la primera imagen, el número y
la duración de las paradas, el búfer que informó el reproductor, los
escalones entre los que se movió y el bitrate de lo que descargó, y si el
reproductor se rindió. El detalle añade la cronología: cada parada con su
posición, el fallo con su posición y su código de error, cada cambio de
escalón y los registros del reproductor petición por petición.

De dónde salen las cifras:

| Cifra | Origen |
| --- | --- |
| Búfer, bitrate, velocidad, cambios de escalón | Las claves CMCD que cada reproductor web y cada aplicación nativa añade a sus peticiones (`bl`, `br`, `mtp`, `tb`, `bs`), guardadas bajo la sesión de reproducción (`sid`). |
| Nota sobre el búfer | Un reproductor informa `bl` cuando pide el siguiente segmento, justo después de añadir el anterior: el mínimo nunca es un búfer vacío. Las paradas dicen cuándo se quedó sin datos. |
| Tiempo hasta la primera imagen, paradas | El propio informe del reproductor, igual en la web, el móvil y las aplicaciones de televisión: desde que empieza a cargar el flujo hasta la primera imagen, y cada espera de datos después de empezar la reproducción, fuera de un salto y de una pausa, de 100 ms o más. El reproductor de las aplicaciones no tiene evento de salto: una espera en la que la posición de reproducción ha saltado se toma por un salto. |
| Fallo | El propio informe del reproductor cuando se rinde (la pantalla de error): la posición, un código de error corto (`hls:fragLoadError`, `hls:http_404`, `ERROR_CODE_...`, nunca un mensaje) y cuánto tiempo llevaba esperando datos. Una parada abierta en ese momento se cierra con él. La lista los cuenta por sesión (`fatals`, con el último `fatalCode`): un recuento distinto de cero es una reproducción fallida. |
| Decisión, motivos, límite de calidad | Los registra el servidor cuando sirve la playlist maestra. Una reproducción directa no los tiene (no hay playlist maestra). |

La ruta da el nombre de la cuenta y el nombre de dispositivo que eligió el
reproductor, nunca una dirección IP ni un user agent. Por eso una clave
`qoe:read` da el historial de visionado con nombres: quién vio qué, cuándo y
en qué dispositivo, durante todo el tiempo que se conservan las sesiones de
reproducción; dásela solo a una herramienta de confianza. No se envía nada a
ningún sitio: una herramienta tiene que preguntar al servidor. Los registros
CMCD se conservan durante la retención de QoE (`EVEY_QOE_RETENTION_DAYS`, 30
días por defecto), y las marcas de arranque, parada y fallo tanto como su
sesión de reproducción (500 marcas por sesión como máximo).

## Historial y estadísticas { #history-and-statistics }

- **Administración → Analítica**: reproducciones de hoy y de esta semana,
  usuarios activos, los títulos más vistos de los últimos 30 días.
- **Administración → Actividad**: el historial de reproducciones y de
  acciones de administración, y el trabajo en segundo plano en curso.

El tiempo que se guarda cada tipo de historial se fija en **Administración
→ Configuración del servidor → Datos y conservación** (sesiones de
reproducción, registro de auditoría, métricas del servidor, calidad de
streaming). Un cambio se aplica en la siguiente limpieza diaria.

## Métricas de Prometheus { #prometheus-metrics }

`GET /metrics` sirve los contadores del servidor en el formato de texto de
Prometheus, todos con nombres `evey_...`. Responde a un token fijo puesto
en `EVEY_METRICS_SCRAPE_TOKEN` y enviado como `Authorization: Bearer <token>`,
para que Prometheus o Grafana puedan recogerlas desde cualquier sitio sin iniciar
sesión; una sesión de administrador solo se acepta desde el propio loopback del
contenedor
([Copias de seguridad, registros y supervisión](../environment/logs-monitoring.md)).
Las familias con las que conviene empezar los gráficos:

| Métrica | Qué indica |
| --- | --- |
| `evey_transcodes_active`, `evey_transcode_queue_depth` | Las tareas de transcodificación en segundo plano (fuera de la reproducción en directo) en marcha, y las que esperan un hueco. |
| `evey_hlsvod_sessions_active`, `evey_hlsvod_sessions_rejected_total` | Los procesos FFmpeg que producen segmentos de reproducción, y los arranques rechazados porque el servidor estaba en su límite. |
| `evey_hlsvod_cache_size_bytes`, `evey_hlsvod_cache_evicted_bytes_total` | El tamaño de la caché de segmentos en disco, y lo que ha liberado la limpieza. |
| `evey_hls_first_segment_seconds` | Cuánto esperó una reproducción desde su playlist hasta su primer segmento, por vía de servicio (`transcode`, `ffmpeg-copy`). La espera que notan los espectadores al arrancar. |
| `evey_mkvgo_walks_in_flight`, `evey_mkvgo_plan_stats` | El empaquetador integrado en el proceso: ventanas en lectura, lecturas en cola (`stat="slot_waits"`), ver [MKVGo en Evey](../playback/mkvgo.md#load-replaced-files-and-updates). |
| `evey_http_requests_total`, `evey_http_request_duration_seconds` | Peticiones y latencia por método y por ruta. |
| `evey_watcher_alive`, `evey_scan_queue_depth` | Si el monitor de archivos de cada biblioteca respondió a su última comprobación (1 o 0), y los archivos que esperan a ser escaneados. |

[`alerts.example.yml`](https://github.com/eveyproject/evey/blob/master/docs/operations/alerts.example.yml) contiene reglas de alerta de ejemplo construidas sobre estas métricas, para copiar en sus propios archivos de reglas de Prometheus.

## Línea de comandos { #command-line }

`evey admin doctor` revisa todo el servidor en un solo informe; los demás
comandos de diagnóstico están en [Línea de comandos](../runbooks/cli.md).

<!-- sources
who's online: frontend/apps/web/src/features/admin/DashboardOnline.tsx (presence heartbeat, profile names, idle, SendCastReceiverCommand) ; i18n admin.online.*
logs: internal/pkg/logger/logger.go - New (file only outside DevMode), rotatingWriter ; config EVEY_LOG_RETENTION_DAYS ; docker-compose.yml ./evey-data:/data
labels: i18n admin.sessions.*, admin.systemHealth.*, admin.logs.where.*, admin.logs.live, admin.qoe.*, admin.analytics.*, admin.activity.*, admin.serverSettings.*RetentionDays, retentionSweepHint
automatic limits: i18n admin.qoe.overrides.*
per-session quality: proto/evey/v1/qoe_session.proto ; internal/adapters/driven/postgres/play_session_qoe_repo.go ; internal/adapters/driving/http/transcode_vod_qoe_decision.go ; frontend/packages/client/src/lib/qoeMarks.ts (MIN_STALL_MS, shared tracker) ; frontend/packages/client/src/native/useQoEMarks.ts (apps) ; scope internal/pkg/auth/rbac.go ScopeQoERead
metrics: internal/pkg/metrics/metrics.go (names), HLSFirstSegmentSeconds fed by internal/adapters/driving/http/transcode_first_segment.go ; internal/adapters/driving/http/auth_middleware.go - httpScrapeOrAdminMiddleware (Bearer scrape token or admin JWT) ; docs/adr/0018-cmcd-qoe-pipeline.md
-->
