---
source_sha: 457d3ed5509f6fcb6982616f657bc0a9b1efc33483d2e9123b67796e78104317
reviewed: true
---
# API del servidor { #server-api }

La API HTTP del servidor, descrita en archivos OpenAPI (Swagger 2.0), uno por
servicio. Este índice te dice qué carpeta contiene qué y cómo se autentica
una llamada; los archivos en sí son la referencia.

| Sección | Contenido |
|---------|-------------|
| [Escribir un cliente de reproducción](playback-client.md) | Las llamadas de una reproducción, en orden, para una aplicación que reproduce medios del servidor. |
| [Web Push](web-push.md) | Suscribir un navegador o una aplicación nativa a las notificaciones de un perfil, lo que envía el servidor y el relé que necesita una aplicación nativa. |
| [Mostrar las interfaces de los plugins](native-ui-client.md) | Las llamadas y las reglas de dibujo para una aplicación que dibuja las interfaces que los plugins describen como datos. |
| [API pública](public/README.md) | Lo que puede hacer un usuario conectado: explorar, reproducir, coleccionar, pedir. |
| [API de administración](admin/README.md) | La administración del servidor: configuración, transcodificación, copias de seguridad, metadatos, usuarios. |
| [API de plugins](plugins/README.md) | La gestión de plugins, los webhooks y las preferencias que la interfaz de un plugin guarda para cada usuario. |

Cada archivo `.swagger.json` se puede importar en cualquier herramienta
OpenAPI (Swagger UI, Postman, Insomnia). Las rutas HTTP se generan a partir
de las definiciones gRPC de `proto/evey/v1/`, así que el nombre de un método
en un archivo es el método gRPC que hay detrás. Un archivo es la excepción:
`public/streaming.swagger.json` describe las rutas que un reproductor carga
directamente (el archivo, HLS y DASH, los subtítulos, las imágenes), que no
son métodos gRPC. Está escrito a mano, y una prueba falla en cuanto deja de
coincidir con las rutas y los parámetros del código
([ADR-0032](https://github.com/eveyproject/evey/blob/master/docs/adr/0032-streaming-routes-are-public-api.md)).

## Autenticación { #authentication }

Cuatro tipos de credencial llegan a la API, todos aceptados en la cabecera
`Authorization`:

| Credencial | Quién | Cómo |
|---|---|---|
| Token de sesión | Una persona conectada desde una aplicación | `Bearer <token>`, se obtiene al iniciar sesión y la aplicación lo renueva. |
| Clave de API | Un script, en nombre del administrador que la creó | `Bearer evey_...` (el prefijo `Bearer` es opcional). Con alcances y revocable: [Webhooks y claves de API](../webhooks-api-keys.md). |
| Token de streaming | Un reproductor, para un solo medio | Se emite con `POST /api/v1/media/{id}/stream-token` y solo lo aceptan las rutas de reproducción de ese medio. Un reproductor que no puede enviar cabeceras lo pone en la URL (`?token=`); un token de sesión en una URL de reproducción se rechaza. |
| Token de plugin | La interfaz de un plugin, a través de la página anfitriona | Se emite por cinco minutos para un plugin y un usuario, y puede llevar otros alcances concedidos al plugin, pero solo lo aceptan los métodos asociados a `public` y `prefs`; todos los demás métodos lo rechazan. El marco nunca lo tiene: la página anfitriona hace de intermediaria en las llamadas. |

Un token de plugin nunca puede llegar a un método de administración, tenga
los alcances que tenga
([ADR-0003](https://github.com/eveyproject/evey/blob/master/docs/adr/0003-plugin-scoped-tokens.md),
[ADR-0012](https://github.com/eveyproject/evey/blob/master/docs/adr/0012-plugin-token-deny-by-default.md)).

## Regeneración { #regeneration }

Para quien contribuye: los archivos generados se regeneran a partir de las
definiciones protobuf. `sync.py` no toca `public/streaming.swagger.json`; se
edita a mano junto con las rutas que describe.

```bash
buf generate --template buf.gen.local.yaml
python3 docs/api/sync.py
```

<!-- sources
session token, api key, plugin token: internal/adapters/driving/grpcapi/interceptors/auth.go - authenticate, authenticateAPIKey, authorizePluginToken
plugin token: internal/app/plugin/token_service.go - PluginTokenTTL ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes ; docs/adr/0003-plugin-scoped-tokens.md ; docs/adr/0012-plugin-token-deny-by-default.md
stream token: internal/adapters/driving/http/stream_token_handler.go ; internal/adapters/driving/http/helpers.go - tokenRedactMiddlewareFn, jwtQueryAllowed
generation: docs/api/sync.py ; buf.gen.local.yaml ; streaming spec: internal/contractguard/streaming_spec_test.go
-->
