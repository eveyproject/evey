---
source_sha: 737c0a1bc6704919d98acec035c7912dc77345ada3f3e314876b2b0d17072b9a
reviewed: true
---
# Automatisations { #automations }

Une automatisation envoie une requête à l'un de vos outils quand quelque chose
se produit dans Evey : une demande de média approuvée part vers l'outil qui
récupère les films ou les séries, une analyse terminée arrive sur le tableau de
bord de votre maison. L'outil peut être sur internet ou sur votre réseau local.

**Administration → Automatisations → Nouvelle automatisation** :

- **Quand** : l'événement qui la déclenche. Tous les événements des webhooks
  sont proposés, plus `media.request.approved` (une demande a reçu la réponse
  « approuvée »). Le menu affiche chaque événement sous un nom traduit, et son
  nom technique reste écrit en dessous.
- **Seulement pour** (facultatif) : un type de média, une bibliothèque, un
  utilisateur. Un événement qui ne porte pas le champ ne correspond jamais à un
  filtre posé dessus.
- **Action** : une **Requête HTTP** que vous écrivez (méthode, URL, en-têtes,
  corps avec des variables), ou un **Webhook Evey** (le contenu du webhook,
  signé exactement comme les webhooks de
  [Webhooks et clés d'API](../webhooks-api-keys.md)).
- **Vérifier l'adresse** avant d'enregistrer : Evey résout l'adresse et s'y
  connecte.

**Simuler**, dans le formulaire, montre la requête telle qu'elle partirait pour
ce même événement fictif : la méthode, l'URL, les en-têtes et le corps une fois
les variables remplies. Rien n'est envoyé, l'adresse n'est pas résolue, et la
clé est remplacée par `hidden-key`. Sous le corps, **Insérer un exemple** écrit
un JSON de départ, et un clic sur une variable l'insère à l'endroit du curseur.

**Tester** envoie un événement fictif (valeurs factices : `tmdb_id` 0, titre
`Evey test`) une seule fois et n'affiche que le code de statut HTTP, jamais le
corps de la réponse. **Historique** liste chaque envoi avec son code de statut
ou la raison de son échec : en vert quand il a été livré, en rouge quand il a
échoué, et marqué **Incertain** quand il a pu atteindre l'outil (voir
[Envoyer une seule fois](#sending-once)).

## Variables { #variables }

Les variables s'écrivent `{{name}}`, dans le corps, le chemin et les paramètres.
Elles ne sont jamais acceptées dans l'hôte. Dans un corps JSON (le
`Content-Type` par défaut), une variable écrite à la place d'une valeur devient
la valeur entière : un texte arrive avec ses guillemets (`"title": {{title}}`
envoie `"title": "Dune"`), un nombre reste un nombre, et une valeur JSON est
insérée telle quelle. Dans une chaîne (`"note": "Demande pour {{title}}"`), la
même variable n'est que son texte, échappé, si bien qu'un titre contenant un
guillemet ne peut pas sortir de la chaîne où il se trouve. Un corps qui n'est
plus du JSON valide une fois rempli n'est pas envoyé.

| Variable | Remplie par | Valeur |
| --- | --- | --- |
| `tmdb_id` | les événements de demande | identifiant TMDB du titre demandé |
| `tvdb_id` | les événements de demande | identifiant TVDB, tiré des identifiants externes de TMDB |
| `imdb_id` | les événements de demande | identifiant IMDb, tiré des identifiants externes de TMDB |
| `musicbrainz_id` | les événements de demande de musique | identifiant MusicBrainz de l'album demandé (son release group) |
| `title`, `year`, `media_type` | les événements de demande | tels que demandés (`movie`, `tv`, `music`) |
| `seasons` | les événements de demande | liste JSON des numéros de saison connus de TMDB, `[]` pour un film |
| `requested_by` | les événements de demande | nom de l'utilisateur qui a fait la demande |
| `request_id` | les événements de demande | identifiant Evey de la demande |
| `event`, `occurred_at` | tous les événements | nom de l'événement, heure RFC 3339 |
| `payload` | tous les événements | l'événement en JSON (inséré tel quel) |

Un nombre (`tmdb_id`, `tvdb_id`, `year`) écrit comme une valeur
(`"tmdbId": {{tmdb_id}}`) rend le corps invalide quand la valeur manque :
l'envoi échoue alors avec cette raison, au lieu d'arriver à l'outil avec un
identifiant vide.

## La clé { #the-key }

**Envoyer la clé** place une clé dans un en-tête ou un paramètre de l'URL,
avec un modèle de valeur (`{key}` représente la clé, par exemple
`Bearer {key}`). La clé est stockée chiffrée, n'est plus jamais affichée,
n'est jamais écrite dans le journal d'audit, et elle est masquée dans les
messages d'erreur. Laissez le champ vide en modification pour la garder ; elle
n'est gardée que tant que le schéma, l'hôte, le port et l'adresse restent les
mêmes.

## Réseau local { #local-network }

Une adresse de votre réseau (privée, NAT de l'opérateur, locale unique) est une
destination du **Réseau local** :

- l'adresse résolue par Evey est affichée et doit être confirmée ; seule cette
  adresse, sur ce port, est contactée. Quand le nom pointe plus tard ailleurs,
  rien n'est envoyé tant que l'adresse n'a pas été vérifiée et confirmée à
  nouveau ;
- un nom d'un seul mot (un nom de conteneur) qui se résout dans l'un des
  réseaux Docker du serveur est au contraire résolu à chaque envoi, et chaque
  réponse doit rester dans ces réseaux ; Evey ne le prend pour un conteneur que
  quand Docker répond à la résolution inverse de son adresse par ce nom suivi
  du nom du réseau, celui qu'il donne aussi à l'adresse d'Evey. Tout autre nom
  est figé comme une adresse, car le DNS de Docker transmet au résolveur
  suivant les noms et les résolutions inverses qu'il ne connaît pas. Un cas
  reste ouvert : un résolveur placé en amont de Docker qui répondrait avec le
  nom saisi et ce même nom de réseau, pour une adresse libre de ces réseaux,
  serait pris pour un conteneur ;
- le loopback, les adresses lien-local, le multicast, les services de
  métadonnées et les propres adresses du serveur sont refusés quoi que vous
  saisissiez, de même que les adresses de réseau et de broadcast des réseaux
  du serveur ;
- la passerelle Docker du réseau du serveur (`172.17.0.1`, `172.18.0.1`...)
  est acceptée : c'est l'hôte sur lequel tourne Evey, et un outil publié sur
  l'hôte ou lancé dans le réseau de l'hôte (`network_mode: host`, courant pour
  Home Assistant) y est joignable. Elle est confirmée et figée comme toute adresse ;
- en HTTPS, la clé du certificat est affichée et figée (les certificats
  auto-signés fonctionnent) ; le HTTP simple est permis, avec un
  avertissement ;
- les redirections ne sont jamais suivies ; le code de statut de la réponse est
  enregistré tel quel.

Une adresse publique est jointe comme le sont les webhooks : résolue à chaque
connexion, refusée si elle se révèle privée. Les automatisations sont
verrouillées sur l'instance de démonstration.

## Envoyer une seule fois { #sending-once }

Chaque envoi reçoit un identifiant de livraison, transmis dans l'en-tête
`X-Evey-Delivery` par les deux actions. Il reste le même à chaque tentative et
à un renvoi manuel, si bien qu'un outil qui garde les identifiants déjà vus peut
ignorer un envoi qu'il a déjà traité.

Un envoi n'est relancé de lui-même (après 5 s, 30 s, 2 min et 10 min) que s'il
ne peut pas avoir été traité deux fois :

- rien n'a atteint l'outil : le nom ne s'est pas résolu, la connexion a été
  refusée ou a expiré avant de s'ouvrir, la négociation TLS a échoué. Aucun
  octet de la requête n'a été écrit, elle est donc renvoyée quelle que soit sa
  méthode ;
- ou la requête est idempotente : un `GET`, un `PUT` ou un `DELETE` que vous
  avez écrit, relancé aussi quand la connexion a été coupée après l'écriture ou
  que l'outil a répondu `5xx` ou `429`.

Un `POST` ou un `PATCH`, et tout Webhook Evey, qui a pu atteindre l'outil n'est
jamais renvoyé de lui-même. Quand la connexion est coupée après l'écriture de
la requête, ou qu'aucune réponse n'arrive à temps, l'envoi est **Incertain** :
l'outil a pu créer le film et perdre seulement sa réponse. Une réponse `5xx` à
un `POST` est un échec, qui n'est pas relancé non plus : l'outil a pu agir avant
d'échouer. Les deux restent dans l'historique avec **Renvoyer**, qui envoie la
même requête une fois de plus, avec le même identifiant de livraison ;
vérifiez d'abord l'outil. Ils sont gardés 7 jours.

### La file survit à un redémarrage { #the-queue-survives-a-restart }

Les envois attendent dans une file enregistrée dans la base de données, pas en
mémoire. Avant d'écrire la requête, Evey note qu'une connexion à l'outil est
ouverte. Au démarrage :

- un envoi qui attendait, ou dont la connexion ne s'est jamais ouverte, est
  envoyé une fois ;
- un envoi dont la requête a pu être écrite quand le serveur s'est arrêté est
  **Incertain** (pour un `POST`, un `PATCH` ou un webhook) et attend
  **Renvoyer**, ou bien il est renvoyé (pour un `GET`, un `PUT` ou un
  `DELETE`).

Un arrêt normal attend jusqu'à 15 secondes que les envois en cours se
terminent. La file contient au plus 10 000 envois ; un événement au-delà est
abandonné, et l'abandon est écrit dans l'historique. Un envoi qui attend encore
un jour après son événement (le serveur était éteint) est abandonné de la même
façon.

Un envoi est conservé à partir du moment où il est dans la file. Entre
l'événement et la file, il n'existe qu'en mémoire : un arrêt normal met encore
en file les événements qu'il détient, un serveur tué ou coupé à cet instant les
perd, et un événement qui arrive alors que le serveur est trop chargé pour le
prendre en compte est perdu aussi. Rien n'est écrit dans l'historique pour
ceux-là.

## Suivi d'une demande de média { #follow-up-of-a-media-request }

Quand une automatisation `media.request.approved` envoie une requête, la page
de la demande indique à quelle automatisation elle est partie et le code de
statut. À chaque analyse, une demande ouverte dont l'identifiant TMDB
correspond à un nouveau film ou une nouvelle série de la bibliothèque, ou dont
l'album est complet dans une bibliothèque musicale ([comment un album est
reconnu](users.md#requests)), passe à **Disponible** (événement
`media.request.available`).

## Demandes faites depuis la page d'un plugin { #requests-made-from-a-plugin-page }

Un plugin qui a la permission `media.request` peut proposer, sur sa page
d'administration, de demander les films qui manquent à vos sagas. Evey vous
montre sa propre confirmation et, si vous acceptez, crée les demandes en votre
nom, **déjà approuvées** : elles n'attendent pas dans **Administration →
Demandes de média**, aucune notification n'est envoyée pour elles, et chaque
automatisation `media.request.approved` active qui accepte les films les reçoit
aussitôt, exactement comme si vous les aviez approuvées à la main. Seul
`media.request.answered` est publié pour elles, pas `media.request.created`.
Quand aucune automatisation de ce type n'existe, la confirmation le dit : les
demandes sont approuvées, mais rien ne les transmet tant que vous n'en avez
pas créé une.

## Exemples { #examples }

Les corps ci-dessous ont été vérifiés avec l'API actuelle des outils (v3).
Remplacez le profil de qualité et le dossier racine par les vôtres
(`GET /api/v3/qualityprofile`, `GET /api/v3/rootfolder`).

### Radarr : les demandes de films approuvées { #radarr-approved-movie-requests }

- Quand : `media.request.approved`, seulement pour : Film
- `POST http://192.168.1.20:7878/api/v3/movie`
- Envoyer la clé : dans un en-tête, `X-Api-Key`, valeur `{key}`, clé : la clé
  d'API de Radarr

```json
{
  "title": {{title}},
  "tmdbId": {{tmdb_id}},
  "year": {{year}},
  "qualityProfileId": 1,
  "rootFolderPath": "/movies",
  "monitored": true,
  "minimumAvailability": "released",
  "addOptions": { "searchForMovie": true, "monitor": "movieOnly" }
}
```

### Sonarr : les demandes de séries approuvées { #sonarr-approved-series-requests }

- Quand : `media.request.approved`, seulement pour : Série
- `POST http://192.168.1.20:8989/api/v3/series`
- Envoyer la clé : dans un en-tête, `X-Api-Key`, valeur `{key}`, clé : la clé
  d'API de Sonarr

```json
{
  "title": {{title}},
  "tvdbId": {{tvdb_id}},
  "qualityProfileId": 1,
  "rootFolderPath": "/tv",
  "monitored": true,
  "seasonFolder": true,
  "seriesType": "standard",
  "addOptions": { "monitor": "all", "searchForMissingEpisodes": true }
}
```

Sonarr trouve une série par son identifiant TVDB, qu'Evey lit chez TMDB.

### Home Assistant : une automatisation par webhook { #home-assistant-a-webhook-automation }

Dans Home Assistant, une automatisation avec un déclencheur **Webhook**
(`webhook_id` `evey_events`, local uniquement) reçoit ce qu'Evey envoie.

- Quand : `media.request.available` (ou n'importe quel événement)
- `POST http://192.168.1.30:8123/api/webhook/evey_events`
- Action : Requête HTTP, sans clé (l'identifiant du webhook est le secret :
  choisissez-le long)

```json
{ "event": {{event}}, "title": {{title}}, "requested_by": {{requested_by}}, "at": {{occurred_at}} }
```

Pour vérifier l'origine par une signature à la place, choisissez l'action
**Webhook Evey** et vérifiez `X-Evey-Signature-V2` côté réception, comme décrit
dans [Webhooks et clés d'API](../webhooks-api-keys.md).
