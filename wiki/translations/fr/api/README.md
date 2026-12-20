---
source_sha: 457d3ed5509f6fcb6982616f657bc0a9b1efc33483d2e9123b67796e78104317
reviewed: true
---
# API du serveur { #server-api }

L'API HTTP du serveur, décrite en fichiers OpenAPI (Swagger 2.0), un par
service. Cet index dit quel dossier contient quoi et comment un appel
s'authentifie ; les fichiers eux-mêmes sont la référence.

| Partie | Contenu |
|---------|-------------|
| [Écrire un client de lecture](playback-client.md) | Les appels d'une lecture, dans l'ordre, pour une application qui lit des médias du serveur. |
| [Web Push](web-push.md) | Abonner un navigateur ou une application native aux notifications d'un profil, ce que le serveur envoie, et le relais dont une application native a besoin. |
| [Afficher les interfaces des plugins](native-ui-client.md) | Les appels et les règles de rendu pour une application qui dessine les interfaces que les plugins décrivent sous forme de données. |
| [API publique](public/README.md) | Ce qu'un utilisateur connecté peut faire : parcourir, lire, collectionner, demander. |
| [API d'administration](admin/README.md) | L'administration du serveur : configuration, transcodage, sauvegardes, métadonnées, utilisateurs. |
| [API des plugins](plugins/README.md) | La gestion des plugins, les webhooks, et les préférences que l'interface d'un plugin garde par utilisateur. |

Chaque fichier `.swagger.json` s'importe dans n'importe quel outil OpenAPI
(Swagger UI, Postman, Insomnia). Les routes HTTP sont générées à partir des
définitions gRPC de `proto/evey/v1/` : un nom de méthode dans un fichier est
la méthode gRPC qui se trouve derrière. Un fichier fait exception :
`public/streaming.swagger.json` décrit les routes qu'un lecteur charge
directement (le fichier, HLS et DASH, les sous-titres, les visuels), qui ne
sont pas des méthodes gRPC. Il est écrit à la main, et un test échoue dès
qu'il ne correspond plus aux routes et aux paramètres du code
([ADR-0032](https://github.com/eveyproject/evey/blob/master/docs/adr/0032-streaming-routes-are-public-api.md)).

## Authentification { #authentication }

Quatre sortes d'identifiants atteignent l'API, toutes acceptées dans l'en-tête
`Authorization` :

| Identifiant | Qui | Comment |
|---|---|---|
| Jeton de session | Une personne connectée par une application | `Bearer <jeton>`, obtenu à la connexion et renouvelé par l'application. |
| Clé d'API | Un script, au nom de l'administrateur qui l'a créée | `Bearer evey_...` (le préfixe `Bearer` est facultatif). À permissions limitées, révocable : [Webhooks et clés d'API](../webhooks-api-keys.md). |
| Jeton de flux | Un lecteur, pour un seul média | Émis par `POST /api/v1/media/{id}/stream-token`, accepté seulement par les routes de lecture de ce média. Un lecteur qui ne peut pas envoyer d'en-tête le met dans l'URL (`?token=`) ; un jeton de session dans une URL de lecture est refusé. |
| Jeton de plugin | L'interface d'un plugin, par la page hôte | Émis pour cinq minutes, pour un plugin et un utilisateur, il peut porter d'autres portées accordées au plugin, mais seules les méthodes rattachées à `public` et `prefs` l'acceptent ; toute autre méthode le refuse. Le cadre ne le détient jamais : la page hôte relaie les appels. |

Un jeton de plugin ne peut jamais atteindre une méthode d'administration,
quelles que soient ses portées
([ADR-0003](https://github.com/eveyproject/evey/blob/master/docs/adr/0003-plugin-scoped-tokens.md),
[ADR-0012](https://github.com/eveyproject/evey/blob/master/docs/adr/0012-plugin-token-deny-by-default.md)).

## Régénération { #regeneration }

Pour les contributeurs : les fichiers générés sont régénérés à partir des
définitions protobuf. `sync.py` ne touche pas à
`public/streaming.swagger.json` ; il se modifie à la main, en même temps que les routes qu'il décrit.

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
