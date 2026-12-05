---
source_sha: 949637a94314890c65667ac6d43d7cfbebb240e912e62304559100227afcfd85
reviewed: true
---
# Écrire un client de lecture { #writing-a-playback-client }

Cette page s'adresse à qui écrit une application qui lit des médias d'un
serveur Evey sans lire le code du serveur : une application de téléphone ou de
télévision, un client qui parle à plusieurs serveurs, un script. Elle suit une
lecture dans l'ordre où les appels se font, puis liste les erreurs qu'un client
doit traiter.

Deux ensembles de fichiers OpenAPI décrivent les appels :

- les fichiers de l'[API publique](public/README.md), générés à partir des
  définitions gRPC du serveur : la connexion, les profils, la bibliothèque et
  la session de lecture (`/api/v1/playback/...`) ;
- [streaming.swagger.json](public/streaming.swagger.json), écrit à la main,
  pour les routes qu'un lecteur charge directement : la décision de lecture,
  le fichier, les manifestes HLS et DASH et leurs segments, les sous-titres,
  le trickplay, les visuels, les segments d'intro, et les contrôles par
  lesquels passe un profil enfant.

Les deux suivent la même règle de stabilité : une route ou un paramètre n'est
jamais supprimé ni renommé sur place ; il est marqué obsolète et conservé au
moins deux versions du serveur
([ADR-0004](https://github.com/eveyproject/evey/blob/master/docs/adr/0004-proto-deprecation-strategy.md),
[ADR-0032](https://github.com/eveyproject/evey/blob/master/docs/adr/0032-streaming-routes-are-public-api.md)). Un test du dépôt
échoue dès que le fichier écrit à la main ne correspond plus aux routes et aux
paramètres que lit le serveur.

## Le parcours { #the-walkthrough }

1. Se connecter, obtenir un jeton de session et un jeton de renouvellement.
2. Choisir le profil : lister les profils du compte, changer par un
   renouvellement.
3. Trouver dans la bibliothèque le média à lire.
4. Demander à `playback-info` ce qui sera servi à cet appareil, avec ses
   capacités.
5. Émettre un jeton de flux pour ce média.
6. Ouvrir l'URL que désigne la décision : le fichier (`/stream`) ou le master
   HLS (`/hls/master.m3u8`).
7. Ouvrir une session de lecture, signaler la position pendant la lecture.
8. Signaler la dernière position, puis arrêter la session.

Chaque requête ci-dessous va à l'adresse du serveur, par exemple
`https://media.example.com`. Les noms de champs JSON sont en camelCase dans
les requêtes et les réponses des routes de la passerelle (`accessToken`,
`mediaItemId`) ; la réponse de `playback-info` est en snake_case
(`play_method`), comme le dit la spécification.

## 1. Se connecter { #1-sign-in }

```http
POST /api/v1/auth/login
Content-Type: application/json
X-Persistent-Session: true

{"username": "alice", "password": "..."}
```

La réponse porte `accessToken` (le jeton de session), `refreshToken` et
`user` (avec `user.id`). Envoyez le jeton de session à chaque appel, en
`Authorization: Bearer <accessToken>`.

Le jeton de session a une durée de vie courte (15 minutes, sauf si
l'administrateur a changé `EVEY_JWT_ACCESS_TTL`). Avant qu'il expire, ou sur
un 401, demandez une nouvelle paire :

```http
POST /api/v1/auth/refresh
Content-Type: application/json
X-Persistent-Session: true

{"refreshToken": "..."}
```

Le jeton de renouvellement tourne : gardez celui que renvoie chaque réponse et
oubliez le précédent. `X-Persistent-Session: true` demande le jeton de
renouvellement longue durée que garde une application d'appareil (180 jours,
sauf réglage de `EVEY_JWT_REFRESH_LONG_TTL`) ; sans cet en-tête, il dure
7 jours. Une télévision sans clavier peut se connecter par Quick Connect
(`/api/v1/auth/quick-connect/...` dans `user.swagger.json`).

Un jeton de session est un JWT. Son contenu dit pour quel profil il agit
(`profile_id`) et quand il expire (`exp`) ; un client peut les lire, il n'en a
jamais besoin.

## 2. Choisir le profil { #2-pick-the-profile }

La connexion active le profil par défaut du compte. Listez les profils pour
proposer un choix :

```http
GET /api/v1/users/{userId}/profiles
Authorization: Bearer <accessToken>
```

Chaque profil dit s'il est un profil enfant (`isKids`) et s'il a un code PIN
(`hasPin`). Pour changer, renouvelez avec l'identifiant du profil :

```http
POST /api/v1/auth/refresh
Content-Type: application/json

{"refreshToken": "...", "profileId": "prf-..."}
```

Le nouveau jeton de session agit pour ce profil : ce que liste la
bibliothèque, ce qui peut être lu et l'endroit où la progression est
enregistrée en dépendent.

**Quitter un profil restreint demande un code PIN.** Passer d'un profil enfant
(ou d'un profil avec contrôle parental et code PIN) à un profil moins
restreint est refusé en 403 avec le message *Parental PIN required to switch
to this profile*, tant que la requête ne porte pas de preuve. Demandez le code
PIN du profil cible, puis :

```http
POST /api/v1/profiles/{targetProfileId}/parental/verify-pin
Authorization: Bearer <accessToken>
Content-Type: application/json

{"pin": "1234"}
```

La réponse est `{"valid": false}`, ou `{"valid": true, "pinToken": "..."}`.
Refaites le renouvellement avec `"pinToken": "..."` à côté de `profileId`. La
preuve a une durée de vie courte : utilisez-la tout de suite. Les codes erronés
sont limités par profil ; au-delà de la limite, la réponse est 429
`errors.auth.too_many_attempts`. Passer à un profil enfant ne demande pas de
code PIN.

Passer à un profil restreint révoque aussi les jetons de flux émis avant : une
URL confiée à un lecteur sous le profil précédent cesse de fonctionner.
Émettez-en de nouveaux (étape 5).

**Plages horaires.** Un profil enfant peut avoir des plages horaires. Passer
sur ce profil fonctionne à toute heure ; hors de ses plages, les appels faits
pour lui répondent alors 403 avec ce corps (`message` est traduit dans la
langue du profil sur les routes de la passerelle), et les routes de lecture
ajoutent l'en-tête `X-Evey-Error: profile_closed`. Fiez-vous à
`reason: PROFILE_CLOSED`, présent dans les deux cas :

```json
{
  "code": 7,
  "message": "errors.profile.closed",
  "details": [{
    "@type": "type.googleapis.com/google.rpc.ErrorInfo",
    "reason": "PROFILE_CLOSED",
    "domain": "evey",
    "metadata": {"profile_id": "prf-...", "next_open": "2026-01-01T17:00:00Z"}
  }]
}
```

Quelques appels répondent encore quand le profil est fermé : le
renouvellement (pour passer sur un autre profil), la déconnexion,
l'utilisateur courant (`GET /api/v1/users/me`) et la liste des profils, les
avatars, `verify-pin`, `GET /api/v1/profiles/{id}/schedule` (les plages,
`access.open`, `access.nextOpen`) et
`POST /api/v1/profiles/{id}/schedule/unlock` avec `{"pin": "..."}` (n'importe
quel code PIN d'un profil adulte du compte l'ouvre jusqu'au début de la
prochaine plage de son planning). Un client peut ainsi dire quand le profil
rouvre, laisser un parent l'ouvrir, ou revenir au choix du profil. Une réponse
en cours d'écriture quand la plage se termine (un film lu comme une seule
longue plage d'octets) est coupée à ce moment.

## 3. Trouver le média { #3-find-the-media-item }

Les appels de bibliothèque sont dans `library.swagger.json`. Ceux dont un
lecteur a besoin :

- `GET /api/v1/libraries` : les bibliothèques (`libraries[].id`, `type`
  `LIBRARY_TYPE_MOVIES` ou `LIBRARY_TYPE_SHOWS` pour la vidéo) ;
- `GET /api/v1/media?libraryId=...&type=MEDIA_ITEM_TYPE_MOVIE` : les films
  d'une bibliothèque (`items[]`) ; `type=MEDIA_ITEM_TYPE_SERIES` pour les
  séries ;
- `GET /api/v1/media?parentId=<id de la série>` : ses saisons
  (`MEDIA_ITEM_TYPE_SEASON`), et `parentId=<id de la saison>` : ses épisodes
  (`MEDIA_ITEM_TYPE_EPISODE`).

Sans `type` ni `parentId`, la liste mélange toutes les sortes d'éléments. Un
élément lisible est un film ou un épisode ; son `id` est l'identifiant de
média qu'utilisent les étapes suivantes.

`GET /api/v1/media/{id}` renvoie l'élément avec ses `streams`. Un client qui
propose un choix de piste audio ou de sous-titres les numérote **au sein de
leur sorte**, dans l'ordre où l'élément les liste, à partir de 0 : le premier
flux audio est la piste audio 0, quel que soit son `index` dans le fichier.
C'est la numérotation de `audioTrack`, `subtitleTrack` et `/subtitle/{track}`
ci-dessous.

## 4. Demander ce qui sera servi { #4-ask-what-will-be-served }

```http
GET /api/v1/media/{id}/playback-info?videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
Authorization: Bearer <accessToken>
```

Les paramètres décrivent l'appareil. S'il est absent, chacun retombe sur ce que lit un
navigateur courant, ce qui convient rarement à une application native :
déclarez-les.

| Paramètre | Sens |
| --- | --- |
| `videoCodecs` | Codecs vidéo que prend le décodeur : `h264`, `hevc`, `vp9`, `av1`. |
| `audioCodecs` | Codecs audio que l'appareil décode : `aac`, `mp3`, `opus`, `flac`, `ac3`, `eac3`, `dts`, `truehd`. |
| `containers` | Conteneurs que le lecteur ouvre comme fichier. Un fichier Matroska n'est remis tel quel qu'à un client qui déclare `mkv`. |
| `pixelFormats` | Formats de pixels que prennent les décodeurs (`yuv420p`, `yuv420p10`, `hevc:yuv420p10`). |
| `hdr` | `1` quand l'écran affiche le HDR10 ou le HLG ; sinon une source HDR est convertie en SDR. |
| `dv` | `1` quand l'écran affiche aussi le Dolby Vision et que l'appareil lit un flux en profil 8. Lu uniquement à côté de `hdr` : une piste en profil 7 à deux couches est alors servie convertie en profil 8.1, au lieu de sa seule couche de base HDR10. |
| `maxAudioChannels` | Canaux de la sortie audio (2 pour une télévision stéréo). |
| `maxHeight`, `maxWidth` | Plafond du décodeur, ou la qualité choisie par le spectateur. |
| `maxH264Level`, `maxH264Height` | Limites du décodeur H.264 quand elles sont plus basses que le reste. |
| `maxBitrate` | Un plafond que le client se fixe, en kbit/s. |
| `networkType` | `cellular` applique le plafond mobile du profil. |
| `fmp4AudioPassthrough` | `mp3` quand le lecteur prend le MP3 dans du MP4 fragmenté. |
| `audioTrack` | La piste audio à lire. Absent : celle que choisissent les langues du profil. |
| `subtitleTrack` | La piste de sous-titres activée. Seul un sous-titre image change la décision : il est incrusté dans l'image. |

La réponse :

```json
{
  "play_method": "direct_stream",
  "video_decision": "copy",
  "audio_decision": "copy",
  "subtitle_decision": "external",
  "transcode_reasons": ["container_incompatible"]
}
```

`play_method` décide de l'URL de l'étape 6 : `direct_play` veut dire que
l'appareil lit le fichier tel quel, ouvrez `/stream` ; toute autre valeur
(`direct_stream`, `transcode`) veut dire que le serveur construit le flux,
ouvrez le master HLS.

Ce qui arrive à l'image et au son est dans `video_decision` et
`audio_decision` : `copy` (la piste est envoyée telle qu'elle est dans le
fichier, réempaquetée en segments) ou `transcode` (réencodée ; `video_codec`,
`audio_codec`, `max_height`, `max_audio_channels` disent en quoi).
`play_method: transcode` peut venir avec deux décisions `copy` : la raison
porte alors sur le fichier, pas sur les pistes, par exemple
`sibling_audio_undecodable` (une autre piste audio du fichier est une piste
que l'appareil ne décode pas, donc le fichier n'est pas remis entier).
`transcode_reasons` explique le choix, pour l'affichage ou les journaux ; de
nouvelles raisons peuvent apparaître. La décision est celle que fait le
master : avec les mêmes paramètres, le master sert ce que décrit cette
réponse. La façon dont le serveur y arrive est expliquée dans
[Comment la lecture est décidée](../playback/how-playback-is-decided.md).

## 5. Émettre un jeton de flux { #5-mint-a-stream-token }

Un lecteur charge lui-même les URL du média, souvent sans moyen d'ajouter un
en-tête. Donnez-lui un jeton de flux au lieu du jeton de session :

```http
POST /api/v1/media/{id}/stream-token?purpose=native
Authorization: Bearer <accessToken>
```

```json
{"token": "1dd3966e-...", "mediaId": "..."}
```

Le jeton ouvre les routes de lecture de ce média, pour ce profil, et rien
d'autre. Sa durée de vie glisse : chaque requête faite avec lui la prolonge.
`purpose=native` lui donne la durée plus longue dont un lecteur natif a besoin
pour tenir une longue pause ; sans cela, le jeton dure quelques minutes entre
deux requêtes, ce qui convient à un lecteur qui charge sans arrêt. Un jeton de
session dans une URL (`?token=<JWT>`) est refusé sur les routes de lecture :
seul un jeton de flux peut voyager dans l'URL.

Le jeton de flux s'utilise de trois façons : `?token=` dans l'URL,
`Authorization: Bearer <jeton de flux>`, ou le cookie `evey_hls` que le
serveur pose sur les réponses HLS de ce média.

## 6. Ouvrir le flux { #6-open-the-stream }

**Lecture directe :**

```
GET /api/v1/media/{id}/stream?token=<jeton de flux>
```

Le fichier tel qu'il est sur le disque, avec plages d'octets
(`Range: bytes=0-` répond 206). Ne l'ouvrez que pour `direct_play` : pour
toute autre méthode, l'appareil ne sait pas lire ce fichier.

**HLS** (`direct_stream` et `transcode`), avec les mêmes paramètres de
capacités qu'à l'étape 4 :

```
GET /api/v1/media/{id}/hls/master.m3u8?token=<jeton de flux>&videoCodecs=h264,hevc&audioCodecs=aac,ac3,eac3&containers=mp4,mkv&maxAudioChannels=6&audioTrack=0
```

Confiez cette URL au lecteur (AVPlayer, ExoPlayer/Media3, hls.js). Tout ce
que le master référence (playlists de variantes, rendus audio, rendus de
sous-titres, segments, clés) est une URI relative qui porte déjà ce dont le
serveur a besoin, jeton compris : résolvez-la par rapport à l'URL du master et
demandez-la telle quelle, ne la reconstruisez jamais. Les segments sont en MP4
fragmenté (CMAF). Chaque piste audio du média est un rendu audio du master
(`EXT-X-MEDIA TYPE=AUDIO`, avec sa langue), chaque sous-titre texte un rendu
WebVTT (`TYPE=SUBTITLES`, `X-EVEY-TRACK` = son numéro de piste de
sous-titres) : un lecteur en change sans nouveau master. `audioTrack` ne
choisit que celle par défaut.

**DASH :** la même route avec `manifest.mpd` au lieu de `master.m3u8` renvoie
un MPD sur les mêmes segments. Les URI de sous-titres du MPD ne portent pas le
jeton : un lecteur DASH doit garder le cookie `evey_hls` que pose la réponse du
manifeste, ou envoyer le jeton de flux en `Authorization: Bearer`.

Paramètres facultatifs du master : `startSec` (où la lecture commencera, pour
que le serveur prépare d'abord ces segments ; le manifeste commence malgré tout à 0 et le lecteur se déplace), `screenHeight` (aucun rendu plus haut que
l'écran), `audioOffsetMs` (un décalage du son demandé par le spectateur,
positif = plus tard), `gapless=1` sur un épisode (un master qui enchaîne les
épisodes suivants quand le serveur le peut). La spécification liste les
paramètres que le serveur écrit dans les URI qu'il donne (`fp`, `vd`, `src`,
...) : un client ne les pose jamais.

**Sous-titres hors HLS.** Pour la lecture directe, récupérez une piste texte
en WebVTT :

```
GET /api/v1/media/{id}/subtitle/{track}?token=<jeton de flux>
```

`{track}` est le numéro de piste de sous-titres. Une piste image (PGS,
VobSub, DVB) répond en `application/vnd.evey.pgs`, des images décodées dans un
conteneur propre à Evey dont le format ne fait pas partie de cette API ; un
client envoie plutôt `subtitleTrack` à `playback-info` et au master, et lit le
flux HLS dans lequel le serveur dessine le sous-titre.

**Autour du lecteur**, toutes avec le même jeton :

| Route | À quoi elle sert |
| --- | --- |
| `GET /api/v1/media/{id}/segments` | Les plages d'intro, de résumé, de générique de fin et d'aperçu (`startMs`, `endMs`) pour un bouton « passer » ; `introAutoSkip` dit si le serveur demande aux clients de passer l'intro d'eux-mêmes. |
| `GET /api/v1/media/{id}/chapters` | Titres et instants des chapitres. |
| `GET /api/v1/media/{id}/trickplay` | Les vignettes de la barre de progression : un index WebVTT dont les repères pointent vers des tuiles d'images-planches (`...#xywh=x,y,w,h`), URL prêtes à charger. Vide tant qu'il n'y en a pas. |
| `GET /api/v1/media/{id}/artwork/{artType}` | `poster`, `backdrop`, `logo`, `thumb`, `still`. Public, sans jeton. `?w=` demande une largeur (WebP quand l'en-tête Accept le cite). |

## 7. Ouvrir la session, signaler la progression { #7-open-the-session-report-progress }

La session de lecture est ce que le serveur compte comme « en train de
regarder » : elle porte la position de reprise, l'historique, les limites de
flux du compte et le panneau Lectures en cours de l'administrateur.

```http
POST /api/v1/playback/start
Authorization: Bearer <accessToken>
Content-Type: application/json

{"mediaItemId": "...", "deviceName": "Living room TV", "clientName": "My Player"}
```

La réponse est la session ; gardez son `id`. `deviceName` et `clientName` sont
ce que voit l'administrateur ; les champs `playMethod` et `deviceId` de la
requête ne sont pas enregistrés aujourd'hui. Ensuite, pendant la lecture,
régulièrement, à quelques secondes d'intervalle, et à la pause, à la reprise et au déplacement :

```http
POST /api/v1/playback/progress
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-...", "positionMs": 754000, "isPaused": false}
```

Chaque signalement d'une position supérieure à 0 l'enregistre en quelques
secondes (le serveur regroupe les écritures) :
`GET /api/v1/playback/{mediaItemId}/progress` la relit (`positionMs`,
`durationMs`, `percentComplete`, `played`). Commencez la lecture suivante à
cette position avec `startSec` et un déplacement. Un élément de moins de
5 minutes ne garde pas de position de reprise, et une position au-delà de 90 %
de la durée marque l'élément comme vu (`played: true`).

`GET /api/v1/playback/resume` est la liste « Reprendre » :
`{"items": [...], "progress": [...]}`, les médias et leurs positions. Un
élément y apparaît dès que sa position enregistrée atteint 3 minutes, et en
sort quand il est vu ; en dessous de 3 minutes, la position est gardée pour
l'élément lui-même mais la liste ne le propose pas.

`start` refuse en `RESOURCE_EXHAUSTED` (HTTP 429) avec
`errors.playback.max_streams_reached` ou `errors.playback.max_devices_reached`
quand le compte ou le profil a atteint sa limite. Une session qui ne signale
plus rien est terminée par le serveur au bout d'un moment : un lecteur qui a
planté ne garde pas une place de flux.

## 8. Arrêter { #8-stop }

Envoyez la dernière position comme un signalement de progression, puis
arrêtez la session :

```http
POST /api/v1/playback/stop
Authorization: Bearer <accessToken>
Content-Type: application/json

{"sessionId": "ps-..."}
```

`stop` termine la session ; il n'enregistre pas de position. Le champ
`positionMs` de sa requête n'est pas lu aujourd'hui : la position gardée est la
dernière signalée.

## Erreurs { #errors }

| Statut | Quand | Que faire |
| --- | --- | --- |
| 401 | Pas d'identifiant, un jeton de session expiré, un jeton de flux inconnu ou expiré, un jeton de session dans une URL de lecture. | Renouveler la session, ou émettre un nouveau jeton de flux, et réessayer. |
| 403 `X-Evey-Error: profile_closed` | Un profil enfant hors de ses plages. | Afficher `next_open` ; proposer le choix du profil ou l'ouverture par un parent. |
| 403 autre | Un jeton de flux utilisé sur un autre média, un profil d'un autre compte. | Émettre un jeton pour ce média. |
| 404 | Pas d'élément, ou un élément que ce profil ne peut pas voir (pas d'accès à la bibliothèque, contrôle parental). Le serveur répond la même chose dans les trois cas, exprès. | Ne pas réessayer. |
| 410 `X-Evey-Error: stale_rendition` | Un rendu transcodé (`stream_N.m3u8` et ses segments) dont la lecture a été remodelée depuis la lecture du master : un réglage a changé sur le serveur, ou les paramètres de l'URL ne décrivent plus la même lecture. | Redemander `playback-info` et le master, et recharger le lecteur à la position courante. |
| 410 sans `X-Evey-Error` | Une playlist ou un segment d'un rendu copié (`od_...`) dont le fichier a été remplacé sur le disque depuis la lecture du master (son paramètre `src` ne désigne plus le fichier sur le disque). | Pareil : tout 410 sur une URL HLS ou DASH veut dire reconstruire depuis `playback-info`. |
| 503 avec `X-Evey-Error` | Le serveur ne peut pas servir maintenant. `too_many_streams`, `calibrating`, `file_not_ready`, `cache_full` : réessayer après `Retry-After` secondes. `file_needs_remux`, `source_too_heavy` : réessayer n'y change rien (le premier demande que l'administrateur remuxe le fichier, le second un appareil qui lit la source telle quelle). | Choisir le message d'après le code ; le `message` du corps est un texte technique en anglais. |
| 503 sans `X-Evey-Error` | La limite de débit des requêtes de lecture. | Réessayer après `Retry-After`. |

Sur les routes de lecture, les corps d'erreur sont du JSON
(`{"message": "..."}`) envoyé avec `Content-Type: text/plain` : lisez le corps
quel que soit le type annoncé, et fiez-vous au statut et à `X-Evey-Error`. Les
routes de la passerelle (connexion, profils, bibliothèque, session de lecture)
renvoient leurs erreurs sous la forme d'un statut gRPC,
`{"code": ..., "message": ..., "details": [...]}`, avec `message` traduit dans
la langue du profil.

## Un exemple complet { #a-complete-example }

Une session shell avec `curl` et `jq`, de la connexion à l'arrêt. Elle lit le
premier film de la première bibliothèque sur un appareil qui décode le H.264
et l'AAC et ouvre les fichiers MP4.

```sh
SERVER=https://media.example.com

# 1. Connexion
LOGIN=$(curl -s -X POST "$SERVER/api/v1/auth/login" \
  -H 'Content-Type: application/json' -H 'X-Persistent-Session: true' \
  -d '{"username":"alice","password":"secret"}')
ACCESS=$(echo "$LOGIN" | jq -r .accessToken)
REFRESH=$(echo "$LOGIN" | jq -r .refreshToken)
USER_ID=$(echo "$LOGIN" | jq -r .user.id)
AUTH="Authorization: Bearer $ACCESS"

# 2. Profils (celui par défaut est déjà actif)
curl -s "$SERVER/api/v1/users/$USER_ID/profiles" -H "$AUTH" | jq '.profiles[] | {id, name, isKids, hasPin}'

# 3. Un film
LIB=$(curl -s "$SERVER/api/v1/libraries" -H "$AUTH" | jq -r '.libraries[0].id')
MEDIA=$(curl -s "$SERVER/api/v1/media?libraryId=$LIB&type=MEDIA_ITEM_TYPE_MOVIE" -H "$AUTH" | jq -r '.items[0].id')

# 4. La décision pour cet appareil
CAPS='videoCodecs=h264&audioCodecs=aac&containers=mp4&maxAudioChannels=2'
INFO=$(curl -s "$SERVER/api/v1/media/$MEDIA/playback-info?$CAPS" -H "$AUTH")
METHOD=$(echo "$INFO" | jq -r .play_method)

# 5. Un jeton de flux
TOKEN=$(curl -s -X POST "$SERVER/api/v1/media/$MEDIA/stream-token?purpose=native" -H "$AUTH" | jq -r .token)

# 6. L'URL à confier au lecteur
if [ "$METHOD" = direct_play ]; then
  URL="$SERVER/api/v1/media/$MEDIA/stream?token=$TOKEN"
else
  URL="$SERVER/api/v1/media/$MEDIA/hls/master.m3u8?token=$TOKEN&$CAPS"
fi
echo "$URL"

# 7. Session et progression
SESSION=$(curl -s -X POST "$SERVER/api/v1/playback/start" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"mediaItemId\":\"$MEDIA\",\"deviceName\":\"Shell\",\"clientName\":\"example\"}" | jq -r .id)
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":60000,\"isPaused\":false}"

# 8. Dernière position, puis arrêt
curl -s -X POST "$SERVER/api/v1/playback/progress" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\",\"positionMs\":90000,\"isPaused\":true}"
curl -s -X POST "$SERVER/api/v1/playback/stop" -H "$AUTH" -H 'Content-Type: application/json' \
  -d "{\"sessionId\":\"$SESSION\"}"

# Le serveur a gardé la position (écrite en quelques secondes)
sleep 6
curl -s "$SERVER/api/v1/playback/$MEDIA/progress" -H "$AUTH" | jq '{positionMs, durationMs}'
```

## Ce que cette API ne couvre pas encore { #what-this-api-does-not-cover-yet }

Piloter une lecture sur un autre appareil (mettre la télévision en pause
depuis un téléphone) passe aujourd'hui par des routes réservées aux
applications officielles. Un client tiers lit sur l'appareil où il tourne.

<!-- sources
login, refresh, profile switch, PIN proof: internal/app/user/auth.go - RefreshToken ; internal/adapters/driving/http/auth_handler.go - verifyPIN, writePINResult ; proto/evey/v1/user.proto - RefreshTokenRequest
persistent session: cmd/evey/gateway.go - gatewayHeaderMatcher ; internal/adapters/driving/grpcapi/user_handler.go - refreshTTLOverride ; internal/config/config.go - EVEY_JWT_ACCESS_TTL, EVEY_JWT_REFRESH_TTL, EVEY_JWT_REFRESH_LONG_TTL
opening hours: internal/adapters/driving/http/profile_closed.go - allowedWhileClosed, gateProfile, WriteProfileClosed ; internal/adapters/driving/http/schedule_handler.go ; internal/domain/user/schedule.go - OverrideUntil
track numbering: internal/adapters/driving/http/transcode_vod_fingerprint.go - explicitAudioTrack ; internal/app/transcoding/source_facts.go - SourceSubtitleCodec ; internal/adapters/driving/http/subtitle_handler.go
capabilities: internal/adapters/driving/http/client_capabilities.go - parseClientCapabilities ; internal/domain/transcoding/playback_decision.go - DefaultWebProfile ; internal/app/transcoding/decision.go - checkContainer
playback-info: internal/adapters/driving/http/transcode_handler.go - playbackInfoDTO ; docs/adr/0030-one-plan-one-decision.md
stream token: internal/adapters/driving/http/stream_token_handler.go ; internal/app/media/stream_token_store.go ; internal/adapters/driving/http/helpers.go - tokenRedactMiddlewareFn, jwtQueryRoutes
HLS dispatch, stale rendition: internal/adapters/driving/http/transcode_handler_vod.go - serveHTTP, refuseStaleFP
shed codes: internal/adapters/driving/http/transcode_vod_admission.go - writeShed ; internal/pkg/ratelimit/limiter.go - RefuseStreaming
session: internal/adapters/driving/grpcapi/playback_handler.go - StartStream, StopStream ; internal/app/playback/command_service.go - StopStream, EndStaleSessions, reportProgress, MinAutoResumeDurationMs ; internal/domain/playback/model.go - MinResumeRailPosition ; internal/adapters/driven/postgres/watch_progress_repo.go - GetResumeItems ; internal/app/playback/watch_progress_buffer.go
closed profile on the gateway: internal/adapters/driving/grpcapi/interceptors/profile_hours.go
play method vs track decisions: internal/app/transcoding/decision.go - applySiblingAudioUndecodable
410 on the packaged path: internal/adapters/driving/http/transcode_ondemand.go
spec conformance: internal/contractguard/streaming_spec_test.go
-->
