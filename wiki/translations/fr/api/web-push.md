---
source_sha: 616d6311b5c8d1efda021d8505cd119747aef4318999b9b3e951cca2b7468bdf
reviewed: true
---
# Web Push

Evey envoie les notifications d'un profil aux appareils qui s'y sont abonnés,
avec le protocole standard Web Push : un navigateur s'abonne par son API Push,
une application native par un relais ([Applications natives](#native-apps)).
Le serveur n'a pas d'autre canal : il ne contient aucun client APNs ou FCM.

Chaque appel ci-dessous prend le jeton de session (`Authorization: Bearer
<accessToken>`, voir [Écrire un client de lecture](playback-client.md#1-sign-in)).
Les routes sont dans [push.swagger.json](public/push.swagger.json).

## Obtenir la clé du serveur

```http
GET /api/v1/push/vapid-key
Authorization: Bearer <accessToken>
```

```json
{"publicKey": "BNc..."}
```

`publicKey` est la clé publique VAPID du serveur : un point P-256 non
compressé, en base64url sans remplissage. C'est l'`applicationServerKey` qu'un
navigateur passe à `pushManager.subscribe`, et la clé avec laquelle une
application native vérifie l'en-tête `Authorization` d'un message. Le serveur
génère la paire de clés à son premier démarrage et la garde dans sa base, la
moitié privée chiffrée ; les variables d'environnement `VAPID_PUBLIC_KEY` et
`VAPID_PRIVATE_KEY` les remplacent (les deux ou aucune). Une `publicKey` vide
veut dire que le serveur n'a pas de clé : rien ne sera livré. Un serveur de
démo refuse l'abonnement et n'envoie rien.

## S'abonner

```http
POST /api/v1/push/web/register
Authorization: Bearer <accessToken>
Content-Type: application/json

{
  "endpoint": "https://push.example.net/send/abc123",
  "keys": {"p256dh": "BOr...", "auth": "k3X..."},
  "consent": true
}
```

La réponse est `{"ok": true}`.

- `endpoint` est l'URL à laquelle le serveur postera ; `keys.p256dh` est la clé
  publique P-256 de l'appareil et `keys.auth` son secret d'authentification de
  16 octets, tous deux en base64 (alphabet standard ou URL, avec ou sans
  remplissage). Un champ manquant répond 400
  `errors.push.endpoint_and_keys_required`, une clé qui ne se décode pas 400
  `errors.push.invalid_key_encoding`.
- `consent` est accepté mais pas lu : s'abonner vaut consentement.
- `platform` dit où aboutit l'endpoint quand ce n'est pas un navigateur :
  `"apns"` pour un relais vers le service push d'Apple
  ([Applications natives](#native-apps)) ; vide ou `"web"` sinon. Toute autre
  valeur répond 400 `errors.push.invalid_platform`. Réabonner l'endpoint le
  remplace.
- **Un abonnement appartient à un profil.** Il est enregistré pour le compte et
  le profil du jeton de session qui l'a créé, et ne reçoit que les
  notifications de ce profil.
- **L'endpoint sert de clé.** Abonner un endpoint que le serveur connaît déjà
  remplace la ligne précédente : nouvelles clés, et le compte et le profil du
  nouvel appel. Un appareil qui change de profil s'abonne à nouveau et reçoit
  dès lors les notifications du nouveau profil.
- Un compte peut créer 10 abonnements par minute ; au-delà, la réponse est
  429 `errors.push.too_many_registrations`.

## Lister et supprimer

| Route | Effet |
| --- | --- |
| `GET /api/v1/push/subscriptions` | Les abonnements du compte, tous profils compris : `{"subscriptions": [{"endpoint": "...", "createdAt": "..."}]}`. |
| `DELETE /api/v1/push/web/unregister?endpoint=...` | Retire cet endpoint du compte. |
| `DELETE /api/v1/push/subscriptions?endpoint=...` | La même chose, sous un autre nom. |
| `GET /api/v1/push/consent` | `{"pushConsent": true}` quand le compte a au moins un abonnement. |
| `PUT /api/v1/push/consent` | `{"consent": false}` supprime tous les abonnements du compte ; `{"consent": true}` ne change rien. |
| `GET /api/v1/push/devices` | Obsolète, toujours une liste vide. |

Un `endpoint` manquant répond 400 `errors.push.endpoint_required`.

## Ce que le serveur envoie

**Quand.** Chaque notification que le serveur enregistre pour un profil
(celles que liste `GET /api/v1/notifications`) part aussitôt vers chaque
abonnement de ce profil, une requête par endpoint. Il n'y a pas de nouvel
essai : un envoi qui échoue est journalisé et la notification reste dans la
liste de l'application.

**Comment.** Le contenu est chiffré pour l'abonnement comme le décrit la
RFC 8291, avec le codage `aes128gcm` de la RFC 8188 : le sel et la clé
publique à usage unique du serveur voyagent dans le corps, pas dans des
en-têtes. Chaque message est complété jusqu'à un enregistrement, quelle que soit sa
longueur : 4096 octets, ou 2048 pour un abonnement enregistré avec
`"platform": "apns"` ; un texte trop long pour l'enregistrement voit son
`body` raccourci. La requête porte un en-tête `Authorization` VAPID
(RFC 8292) signé avec la clé du serveur ; son sujet est `VAPID_SUBJECT`
(`mailto:admin@localhost` si l'administrateur ne le règle pas). Le serveur
envoie `TTL: 0` et ni `Urgency` ni `Topic` : un service push peut jeter un
message destiné à un appareil qu'il ne joint pas à cet instant.

**Le contenu.** Déchiffré, c'est un objet JSON :

```json
{"title": "New Movie: Spring", "body": "..."}
```

`title` est écrit dans la langue du profil (ici le titre anglais d'un nouveau
film) ; `body` est le message de la notification, le texte qu'affiche la liste
de l'application. L'émetteur connaît aussi un champ facultatif `data` (un
objet de chaînes), mais aucune notification ne le remplit aujourd'hui, il est
donc absent : un client ne doit pas en dépendre, et ouvre sa liste de
notifications quand l'utilisateur en touche une.

**Ensuite.** Un endpoint qui répond 410 Gone est supprimé aussitôt et n'est
plus jamais essayé. Tout autre échec (404, 413, 429, une erreur 5xx, un délai
dépassé après 30 secondes) est journalisé et l'abonnement est gardé.

**Seulement des endpoints publics.** L'endpoint vient du client : le serveur
résout donc son hôte et refuse de se connecter à une adresse privée, de
bouclage, lien-local, partagée (CGNAT), multicast ou réservée. Abonner un tel
endpoint réussit, mais rien ne lui est jamais livré. Un proxy réglé dans
`HTTPS_PROXY` / `HTTP_PROXY` est utilisé quand l'administrateur en a configuré
un.

## Applications natives

Une application native participe au Web Push comme un navigateur :

1. Après la connexion, elle génère une paire de clés P-256 et un secret
   d'authentification de 16 octets pour cette installation, et garde la clé
   privée sur l'appareil.
2. Elle crée un abonnement pour l'appareil, avec la clé publique comme
   `p256dh` et le secret comme `auth`, et s'abonne à nouveau après un
   changement de profil (l'abonnement suit le dernier profil avec lequel il a
   été enregistré).
3. À la déconnexion, elle le retire (`DELETE /api/v1/push/web/unregister`).
4. Elle déchiffre chaque message avec sa clé privée et le secret (RFC 8291,
   `aes128gcm`) et affiche `title` et `body`.

Ce qui change entre les deux plateformes, c'est l'origine de l'endpoint.

**Android.** [UnifiedPush](https://unifiedpush.org/developers/intro/) donne à
une application un endpoint Web Push standard : l'application s'inscrit auprès
d'un distributeur (une application push que l'utilisateur installe, ou un
distributeur intégré à l'application qui passe par FCM) et reçoit une URL
d'endpoint, qu'elle enregistre telle quelle chez Evey, sans `platform`.
UnifiedPush exige le codage `aes128gcm` qu'Evey envoie. Certains
distributeurs demandent la clé VAPID du serveur à l'inscription : leur donner
la `publicKey` de `GET /api/v1/push/vapid-key`.

**iOS.** Apple ne donne à une application aucun endpoint Web Push, seulement
APNs, donc un relais fait le pont : l'endpoint que l'application enregistre est
une URL du relais qui nomme le jeton de l'appareil, et le relais transmet le
corps chiffré à APNs dans une notification que déchiffre une extension de
service de notification de l'application. Le relais ne détient jamais la clé
privée de l'appareil, il ne voit donc que du chiffré et les en-têtes, et il doit
être joignable sur une adresse publique. Enregistrer un tel endpoint avec
`"platform": "apns"` : un contenu APNs est limité à 4 Ko et le relais réencode
le corps pour l'y faire entrer, donc le serveur complète ces messages jusqu'à
un enregistrement de 2048 octets au lieu de 4096. Un message dont le texte ne
tiendrait pas voit son `body` raccourci, terminé par « … ». Un relais ouvert
de ce genre qui accepte `aes128gcm` est le
[fork de toot-relay sur Codeberg](https://codeberg.org/juandjara/toot-relay) :
ses endpoints s'écrivent `/relay-to/<environment>/<device-token>`, il met le
corps, encodé en base85, dans la clé `p` du contenu APNs, et il transforme
l'en-tête `TTL` en échéance APNs, donc avec `TTL: 0` APNs essaie une fois et
ne garde pas le message pour plus tard.

<!-- sources
routes and checks: proto/evey/v1/push.proto ; internal/adapters/driving/grpcapi/push_handler.go - RegisterWebPush, isBase64, UpdatePushConsent, GetPushConsent
register limit: cmd/evey/grpc.go - PushRegisterRL
keys: cmd/evey/wire_helpers.go - resolveVAPIDKeys ; cmd/evey/wire_services.go ; internal/config/config.go - VAPIDConfig
per profile, upsert on endpoint: internal/adapters/driven/postgres/push_subscription_repo.go - Upsert
fan-out, 410 prune: internal/app/notification/push.go - persistAndDispatch, sendPush
payload, encryption, public addresses: internal/adapters/driven/webpush/sender.go - Send ; internal/pkg/ssrf/dialer.go - SafeHTTPClient
platform and record size: internal/domain/notification/model.go - ParsePushPlatform ; internal/adapters/driven/webpush/sender.go - recordSizeFor, fitPayload
web client: frontend/apps/web/src/lib/webpush.ts ; frontend/apps/web/public/sw.js
-->
