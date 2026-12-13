---
source_sha: ae10be70d35a004c4138d919095cb5e1972cdd30f49df336fcb9ac0d65134658
reviewed: true
---
# Webhooks y claves de API { #webhooks-and-api-keys }

Dos maneras de conectar Evey con otras herramientas sin escribir un plugin:
un webhook envía los eventos del servidor a una URL tuya, y una clave de API
permite que un script llame al servidor en tu nombre. Los dos los crea un
administrador en el panel de administración; esta página es para quien los
configura y para quien escribe el receptor o el script.

## Enviar eventos a una URL { #send-events-to-a-url }

**Administración → Webhooks → Crear webhook**: un **Nombre**, una **URL**,
los **Eventos** que se envían y un **Secreto** opcional para firmar.
**Probar** envía un ping y muestra la respuesta.

<figure class="evey-shot" markdown="span">
  ![Un webhook en Administración → Webhooks](images/admin-webhooks.webp){ loading=lazy }
  <figcaption>Un webhook que envía el inicio y el final de cada reproducción (interfaz en inglés).</figcaption>
</figure>

**Eventos.** Un webhook se suscribe a **Todos los eventos** o a una lista
elegida. El formulario ofrece todos los eventos que publica el servidor;
entre ellos:

| Área | Eventos |
| --- | --- |
| Biblioteca | `library.scan.started`, `library.scan.completed`, `library.prune.suspended` (una raíz perdió demasiados archivos de golpe, borrados retenidos hasta que un administrador confirme), `media.item.added`, `media.item.updated`, `media.item.removed`, `metadata.refreshed` |
| Reproducción | `playback.started`, `playback.stopped`, `media.marked.watched`, `transcode.started`, `transcode.failed` |
| Cuentas | `user.created`, `user.login.succeeded`, `user.login.failed`, `user.profile.created`, `user.apikey.created` |
| Solicitudes | `media.request.created`, `media.request.answered`, `media.request.available` |
| Servidor | `backup.created`, `backup.failed`, `plugin.installed`, `plugin.error`, `server.config.changed`, `transcoding.derived_cache_full` (el almacén de subtítulos ha bajado de su margen de espacio libre) |

Un evento de solicitud lleva el `MediaType` de la solicitud (`movie`, `tv` o
`music`), y `Provider` y `ProviderID`: la fuente de la que se eligió el título
(`tmdb`, `imdb` o `musicbrainz`) y su id en ella, el id de MusicBrainz del
álbum para la música. Ambos están vacíos en una solicitud escrita a mano, y en una solicitud
guardada antes con una referencia que no encaja con su tipo, como el id de una
película en un álbum. En
`media.request.available`, `MediaItemID` es el elemento de la biblioteca; un
álbum no tiene, y está vacío.

Un plugin que llama a `EmitEvent` publica `plugin.event.<type>`, que también
recibe un webhook suscrito a **Todos los eventos**.

`playback.stopped` se emite por cada sesión que termina, con un `Reason`:
`client` cuando el reproductor pidió parar, `stale` cuando el servidor cerró una
sesión cuyo latido se apagó (una pestaña cerrada, un televisor apagado).

**Envío.** Cada evento es un `POST` en JSON, con estas cabeceras:

- `X-Evey-Delivery`: un identificador que no cambia entre los reintentos de
  un mismo envío, para que tu receptor pueda ignorar un duplicado;
- `X-Evey-Signature`: `sha256=` seguido del HMAC-SHA256 del cuerpo,
  calculado con el secreto del webhook. Compruébalo con el mismo secreto para
  saber que la petición viene de tu servidor. Sin secreto, la firma no
  demuestra nada. Solo cubre el cuerpo, así que no impide que una petición
  interceptada se vuelva a enviar: prefiere las dos cabeceras siguientes;
- `X-Evey-Timestamp`: la hora del intento, en segundos Unix. Cada reintento
  lleva una nueva;
- `X-Evey-Signature-V2`: `sha256=` seguido del HMAC-SHA256, calculado con el
  secreto del webhook, del texto `<timestamp>.<delivery id>.<body>` (el valor
  de `X-Evey-Timestamp`, un punto, el valor de `X-Evey-Delivery`, un punto y
  después el cuerpo sin procesar).

Para comprobar un envío, recalcula la firma V2 a partir del cuerpo sin
procesar y compárala en tiempo constante; luego rechaza la petición si la marca
de tiempo se aleja más de 5 minutos de tu reloj (en cualquier sentido). Si tu
receptor además recuerda los identificadores de envío vistos durante esa
ventana, una petición interceptada no se puede reproducir.

Cada intento espera una respuesta durante 30 segundos como máximo. Un envío
que falla se reintenta después de 1, 5 y 30 segundos. Cada intento queda
registrado; el historial se consulta por la API (`ListWebhookDeliveries` en
la [API de plugins](api/plugins/README.md)), no en el panel.

!!! warning "Solo direcciones públicas"
    La URL de un webhook debe ser `http` o `https` y apuntar a una dirección
    pública. `localhost`, las direcciones privadas y de enlace local
    (`192.168.x.x`, `10.x.x.x`, `172.16.x.x`...), y un nombre que resuelva a
    una de ellas, se rechazan al guardar el webhook y otra vez cuando el
    servidor se conecta. Así nadie puede usar el servidor para llegar a tu
    red interna; un receptor en tu red local necesita una dirección pública
    o un relé.

## Llamar al servidor desde un script { #call-the-server-from-a-script }

Una clave de API permite que un script llame a la API del servidor sin
contraseña. Las claves las crea un administrador en
**Administración → Claves API → Nueva clave API**, y pertenecen a ese
administrador.

- **La clave se muestra una sola vez**, al crearla. Guárdala en ese momento;
  no se puede volver a mostrar, solo revocar con **Revocar**.
- **Actúa como su dueño**, con derechos de administrador, dentro de sus
  alcances.
- Los **Alcances** de la clave limitan lo que puede hacer:

| Alcance | Permite |
| --- | --- |
| `media:read` | Leer los metadatos de los medios |
| `media:write` | Modificar los medios y lanzar escaneos |
| `playback:read` | Leer el estado y el historial de reproducción |
| `playback:write` | Controlar la reproducción y el progreso |
| `users:read` | Leer los usuarios |
| `users:write` | Modificar los usuarios |
| `admin:read` | Leer la actividad y las estadísticas de administración |
| `admin:write` | Modificar los ajustes de administración |
| `qoe:read` | Leer la calidad de reproducción sesión por sesión (`/api/v1/admin/qoe/sessions`), para una herramienta de supervisión; nada más de la administración |

Una clave `qoe:read` da el historial de visionado con nombres: quién vio qué, cuándo y en qué dispositivo, durante todo el tiempo que se conservan las sesiones de reproducción. La pantalla que crea la clave lo avisa al marcar el alcance; dásela solo a una herramienta de confianza.

Una clave creada sin ningún alcance (**Todos (heredado)**) tiene acceso
completo a los métodos que no son de administración, como su dueño, pero los
métodos de administración siempre exigen su alcance: una clave heredada no
puede llegar a ellos. Elige los alcances que necesita el script.

La clave va en la cabecera `Authorization`, con o sin `Bearer`:

```bash
curl -H "Authorization: Bearer evey_..." https://media.example.com/api/v1/...
```

Una clave deja de funcionar en el acto cuando se revoca, o cuando se
desactiva a su dueño. Los endpoints en sí están en la
[API del servidor](api/README.md), junto con las otras formas de
autenticarse.

<!-- sources
form labels: i18n admin.webhooks.form.* (name, url, secret, events, allEvents), admin.webhooks.createWebhook, common.test, admin.webhooks.testPingSent
event list: frontend/packages/client/src/lib/webhookEvents.ts - WEBHOOK_EVENT_TYPES ; EventName() in internal/domain ; plugin events: internal/adapters/driving/pluginhost/host_server.go - pluginEmittedEvent.EventName
delivery, headers, timeout, retries, signature: internal/app/webhook/service.go - handleAny, attemptDeliver, sign, defaultRetryDelays, deliveryTimeout ; internal/domain/webhook/model.go - MatchesEvent ; history: proto/evey/v1/webhook.proto - ListWebhookDeliveries
public addresses only: internal/pkg/urlvalidator/validator.go - ValidateWebhookURL, isPrivateIP ; internal/pkg/ssrf/dialer.go
api keys: internal/adapters/driving/grpcapi/interceptors/auth.go - authenticateAPIKey (Bearer optional, evey_ prefix), authorize (admin methods always enforce the scope) ; internal/pkg/auth/rbac.go (scopes) ; rbac.go - CreateAPIKey RoleAdmin ; i18n auth.apiKeys.* (newKeyTitle, scopesAll, saveWarning, revoke)
-->
