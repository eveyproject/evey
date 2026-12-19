---
source_sha: 4ba2c3fd1d7a2aac23fd6325052fe6333c50e02fb0ae20364169cd1d3ebcadf0
reviewed: true
---
# Écrire un client de lecture { #writing-a-playback-client }

Cette page s'adresse à qui écrit une application qui lit des médias d'un
serveur Evey sans lire le code du serveur : une application de téléphone ou de
télévision, un client qui parle à plusieurs serveurs, un script. Elle suit une
lecture dans l'ordre où les appels se font, liste les erreurs qu'un client
doit traiter, puis le reste de ce qu'appelle un client complet.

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

## Le reste d'un client complet { #the-rest-of-a-complete-client }

Le parcours lit un titre. Une application utilisée tous les jours se connecte
aussi sans clavier, remplit un écran d'accueil, tient l'état de visionnage,
télécharge pour le hors-ligne, lit de la musique et des photos, et parle aux
autres appareils du compte. Les routes générées depuis les définitions gRPC
sont décrites dans les fichiers de l'[API publique](public/README.md) ; celles
écrites à la main sont décrites ici, car aucun fichier OpenAPI ne les couvre.

### Se connecter sans mot de passe { #signing-in-without-a-password }

**Quick Connect** associe une télévision à un appareil déjà connecté :

1. La télévision appelle `POST /api/v1/auth/quick-connect/initiate?secretAware=true`
   (un paramètre de requête, pas un corps ; ajouter `X-Persistent-Session: true`
   pour une session longue). La réponse contient `code`, `secret` et
   `expiresAt`, deux minutes plus tard. Elle affiche les six derniers
   caractères de `code`, en majuscules.
2. Sur l'appareil connecté, l'utilisateur les saisit :
   `POST /api/v1/auth/quick-connect/authorize` avec `{"code": "K7Q2MX"}`. Un
   profil enfant, ou sous contrôle parental, est refusé (403
   `errors.auth.profiles_need_non_kids`) ; un code inconnu ou expiré répond
   404 `errors.user.invalid_expired_code`.
3. La télévision récupère ses jetons en envoyant le secret dans l'en-tête
   `X-Quick-Connect-Secret` (ou `?secret=`) : soit elle interroge
   `GET /api/v1/auth/quick-connect/{code}`, qui répond
   `{"authorized": false}` jusqu'à l'accord, puis une seule fois
   `{"authorized": true, "auth": {"accessToken": "...", "refreshToken": "..."}}` ;
   soit elle ouvre le flux d'événements `GET /api/v1/auth/quick-connect/{code}/events`,
   qui envoie une ligne `data:`, `{"event": "authorized", "accessToken": ...,
   "refreshToken": ...}`, `{"event": "expired"}` ou `{"event": "error"}`.

La nouvelle session agit pour le profil par défaut du compte. La déconnexion
est `POST /api/v1/auth/logout` avec `{"refreshToken": "..."}`, qui termine la
session de cet appareil ; `GET /api/v1/users/me` renvoie l'utilisateur
connecté.

### L'écran d'accueil { #the-home-screen }

`GET /api/v1/feeds/config` liste les rangées que montre le profil, avec
`feedType`, `enabled`, `displayOrder` et `maxItems` (les choix par défaut de
l'administrateur fusionnés avec ceux du profil). Plusieurs rangées ont une
route à elles sous `/api/v1/feeds/` (`recently-added`, `recommended`,
`similar/{mediaItemId}`, `resume-playback`, `next-episode`), qui répond
`{"items": [...]}` ; les autres (`most_popular`, `collections`, `library:<id>`,
`plugin:<id>`) n'en ont pas. La rangée « reprendre » des applications
officielles est `GET /api/v1/playback/resume`
([étape 7](#7-open-the-session-report-progress)), qui porte aussi l'épisode
suivant d'une série en cours ; `GET /api/v1/playback/next-up` est retirée et
répond une liste vide. Le bouton Lecture d'une série demande
`GET /api/v1/playback/series/{seriesId}/play-target` : le dernier épisode lu
s'il n'est pas terminé, sinon le suivant, sinon le premier.

### Parcourir et état de visionnage { #browsing-and-watch-state }

Tout est dans les fichiers OpenAPI : la recherche (`GET /api/v1/media/search`),
les filtres (`GET /api/v1/media/filter`, avec `/libraries/{id}/filter-facets`
et `/libraries/{id}/genres` pour les valeurs que contient une bibliothèque),
une série avec ses saisons (`GET /api/v1/media/{id}/series-aggregate`), les
personnes, les collections, les favoris, le pouce levé ou baissé
(`/media/{id}/rate`), les playlists et les demandes de médias. L'état de
visionnage : `POST /api/v1/playback/{mediaItemId}/watched` et `/unwatched`,
l'historique à `GET /api/v1/playback/history`, et
`DELETE /api/v1/playback/history`, qui efface toute la progression du profil.
`GET /api/v1/playback-settings` donne la durée des boutons de saut choisie par
l'administrateur (`skipForwardSeconds`, `skipBackwardSeconds`).

### Sous-titres d'un fournisseur { #subtitles-from-a-provider }

Un spectateur peut chercher un sous-titre chez le fournisseur de sous-titres
du serveur et l'ajouter à un titre, pour tous ceux qui le regardent :

- `GET /api/v1/media/{id}/subtitles/search?language=fr` :
  `{"results": [{"fileId", "fileName", "language", "format", "rating"}]}` ;
- `POST /api/v1/media/{id}/subtitles/download` avec
  `{"fileId": 123, "language": "fr", "format": "srt"}` : 201 avec le
  sous-titre enregistré ;
- `GET /api/v1/media/{id}/subtitles` : les sous-titres ajoutés ainsi.

En retirer un (`DELETE /api/v1/media/{id}/subtitles/{subtitleId}`) est réservé
à l'administrateur.

### Téléchargements hors-ligne { #offline-downloads }

Chaque route ci-dessous prend le jeton de flux du média (étape 5) et refuse le
jeton d'un invité de visionnage partagé.

- **Le fichier tel quel :** `GET /api/v1/media/{id}/download?token=...`, avec
  plages d'octets.
- **Une copie dont l'appareil sait lire l'audio** (vidéo et sous-titres
  copiés, audio réencodé en AAC stéréo) :
  `POST /api/v1/media/{id}/compat-download?renderable=aac,mp3` la lance et
  répond `{"status", "error", "permille"}`. `status` vaut `unnecessary` (le
  fichier a déjà une piste audio parmi `renderable`), `preparing` (202),
  `ready`, `failed` ou `absent`. Interroger
  `GET /api/v1/media/{id}/compat-download/status`, puis télécharger
  `GET /api/v1/media/{id}/compat-download` (409 avec le statut tant qu'elle
  n'est pas prête).
- **Une copie 720p plus légère, en tranches :**
  `GET /api/v1/media/{id}/reduced-download/plan` dit, sans rien lancer, si une
  copie vaut la peine (`available`), si le serveur la recommande (`offer`), sa
  taille estimée `estimatedBytes` et son nombre de tranches `slices` de
  `sliceSec` secondes. `POST /api/v1/media/{id}/reduced-download` la lance ;
  le statut ajoute `slicesReady`, `slices` et `durationMs`, et `status` peut
  aussi valoir `interrupted` (refaire le POST pour reprendre). Récupérer
  `GET .../reduced-download/slice/{n}` dans l'ordre : 409 veut dire pas encore
  produite, 410 déjà libérée, et récupérer la tranche n libère celles d'avant.
  Les tranches sont des fichiers Matroska à joindre dans l'ordre sur
  l'appareil ; la durée du fichier joint doit être fixée à `durationMs`.
  `DELETE .../reduced-download` libère le serveur à la fin.

Ces deux copies n'existent que sur un serveur capable de les produire ; sinon
les routes répondent 404, qui veut dire « ne pas proposer ». Les collections,
playlists, morceaux et albums se téléchargent avec un jeton à eux :
`POST /api/v1/download-token/{id}` renvoie `{"token": "..."}`, valable pour cet
id seulement, puis `GET /api/v1/collections/{id}/download?token=...` (ou
`/playlists/{id}/download`, `/music/tracks/{id}/download`,
`/music/albums/download?libraryId=...&albumId=...`, le jeton émis pour
l'`albumId`).

### Musique et photos { #music-and-photos }

Les listes sont dans `music.swagger.json` et `photo.swagger.json`. Un morceau
se lit comme un fichier, avec plages d'octets :
`GET /api/v1/music/tracks/{id}/stream`. Comme les lecteurs audio et les vues
d'image ne savent souvent pas poser d'en-tête, quelques routes acceptent le
jeton de session en `?token=`, en GET seulement : le flux du morceau, la
pochette du morceau et de l'album, `GET /api/v1/photos/{id}/serve` (`?w=` pour
une largeur, `?fmt=webp`), l'avatar du profil, les visuels du média et
`GET /api/v1/media/{id}/snapshot`. Toutes les autres routes refusent un jeton
de session dans l'URL.

`POST /api/v1/music/tracks/{id}/played` compte une écoute pour le profil.
Pendant la lecture d'un morceau, `POST /api/v1/music/nowplaying` toutes les dix
secondes environ, avec `{"sessionId", "trackId", "deviceName", "positionMs",
"isPaused"}` (et `"stopped": true` à la fin), l'affiche dans le panneau « En
cours de lecture » de l'administrateur ; le `remoteCommand` de la réponse
(`pause`, `stop`, ...) est un ordre venu de ce panneau.
`GET /api/v1/music/nowplaying/{sessionId}/command` en attend un jusqu'à 25
secondes.

### Profils { #profiles }

Les profils se créent, se modifient et se suppriment via `user.swagger.json`.
L'avatar s'envoie en `multipart/form-data`, champ `avatar`, une image de 5 Mo
au plus : `POST /api/v1/profiles/{profileId}/avatar`. Les réglages parentaux
d'un profil sont à `GET` et `PUT /api/v1/profiles/{id}/parental`, ses horaires
à `PUT /api/v1/profiles/{id}/schedule`.

### Notifications { #notifications }

La liste dans l'application, son nombre de non-lues et les réglages par profil
sont dans `notification.swagger.json`. Le serveur ne les diffuse pas en
continu : interroger `GET /api/v1/notifications/unread-count`. Pour être
prévenu quand l'application est fermée, abonner l'appareil au
[Web Push](web-push.md).

### Regarder ensemble { #watch-together }

Une salle se crée et se rejoint via `syncplay.swagger.json`
(`POST /api/v1/syncplay/rooms`, `POST /api/v1/syncplay/join` avec le code de
la salle). Quelqu'un sans compte rejoint avec
`POST /api/v1/syncplay/join-code` et `{"code": "..."}`, qui répond
`{"token", "roomId", "mediaId", "mediaType", "code"}` : `token` est un jeton de
flux pour ce titre seulement, pour les salles vidéo seulement (409 pour une
salle musique), qui ne peut pas télécharger.

La lecture reste synchronisée par un WebSocket,
`/api/v1/syncplay/rooms/{roomId}/ws`. Le jeton va dans
`Authorization: Bearer` ou, quand un WebSocket ne peut pas poser d'en-têtes,
dans le sous-protocole `Bearer.<token>` : le jeton de session d'un membre qui a
rejoint la salle, ou le jeton de l'invité. Les messages sont du JSON, 8 Kio au
plus.

- Le serveur envoie d'abord `{"type": "state", "playing", "positionMs"}` (la
  position en direct), puis `member_joined`, `member_left`, `host_changed` et
  les commandes des autres.
- `play`, `pause` et `seek` (avec `positionMs`) ne sont obéies que venant de
  l'hôte. Tout membre peut envoyer `resync` avec sa position, qui y met toute
  la salle, en lecture, ou `catch_up`, qui répond `state` au seul demandeur.
  `next`, `prev` et `setIndex` (`trackIndex`) déplacent la file d'une salle
  musique, depuis l'hôte.
- Envoyer `{"type": "ping"}` régulièrement : un client qui pingue est coupé
  après 90 secondes de silence, un qui ne pingue jamais après 5 minutes.

### Télécommande entre appareils { #remote-control-between-devices }

Chaque application du compte peut tenir un WebSocket sur `/api/v1/devices/ws`
(mêmes règles de jeton) pour recevoir des commandes des autres appareils du
compte. Sa première trame, dans les 10 secondes :

```json
{"type": "register", "deviceId": "a stable id per install", "name": "Living room TV", "deviceType": "tv"}
```

`deviceType` vaut `tv`, `mobile` ou `web` ; `"listenOnly": true` enregistre un
appareil qui entend les changements de réglages mais n'est jamais proposé
comme cible. L'appareil reçoit ensuite `{"type": "loadAndPlay", "mediaId",
"positionMs"}`, `play`, `pause`, `seek` (`positionMs`), et
`{"type": "settingsChanged", "scope": "profile" | "homeLayout", "profileId"}`
quand un réglage gardé sur le serveur a changé ailleurs. Le serveur ferme un
socket muet depuis 120 secondes ; les applications officielles envoient
`{"type": "ping"}` toutes les 45 secondes environ. Un compte tient au plus 50
appareils.

Pour en piloter un : `GET /api/v1/devices` liste les cibles connectées à cet
instant (`{"devices": [{"id", "name", "type", "connectedAt"}]}`), et
`POST /api/v1/devices/{id}/command` envoie une des commandes ci-dessus (404
quand cet appareil n'est plus connecté).

`POST /api/v1/presence/heartbeat` tant que l'application est au premier plan
montre l'utilisateur en ligne dans le panneau de l'administrateur.

## Ce que cette API ne couvre pas encore { #what-this-api-does-not-cover-yet }

La connexion par l'authentification unique du serveur (OpenID Connect) revient
à l'adresse propre des applications officielles (`evey://oidc-callback`) : une
application tierce ne peut pas la terminer, et se connecte avec un mot de passe
ou Quick Connect. Les mises à jour à distance sous `/api/v1/client-updates/`
ne servent que les applications officielles.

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
quick connect: internal/adapters/driving/grpcapi/user_handler_quickconnect.go ; internal/adapters/driving/http/quickconnect_sse.go ; internal/adapters/driven/postgres/quick_connect_repo.go - GetByShortCode
home rails: internal/adapters/driving/grpcapi/feed_handler.go ; internal/adapters/driving/grpcapi/playback_handler.go - GetNextUp ; proto/evey/v1/playback.proto - GetSeriesPlayTarget
provider subtitles: internal/adapters/driving/http/subtitle_handler.go
offline: internal/adapters/driving/http/compat_download_handler.go ; internal/adapters/driving/http/reduced_download_handler.go ; internal/adapters/driving/http/download_token.go ; internal/pkg/reduceddl/reduceddl.go
session token in the URL: internal/adapters/driving/http/helpers.go - jwtQueryRoutes
music: internal/adapters/driving/http/music_handler.go ; avatar: internal/adapters/driving/http/avatar_handler.go
watch together: internal/adapters/driving/http/syncplay_handler.go - syncplayJoinByCodeHandler, extractWSToken ; internal/app/syncplay/hub.go - HandleCommand, ConnectMember
remote control: internal/adapters/driving/http/devices_handler.go ; internal/app/syncplay/device_registry.go ; internal/domain/syncplay/device.go ; frontend/packages/client/src/lib/deviceRegistrationCore.ts - PING_INTERVAL_MS
sso app flow: internal/adapters/driving/http/oidc_app_flow.go - oidcAppRedirect
play method vs track decisions: internal/app/transcoding/decision.go - applySiblingAudioUndecodable
410 on the packaged path: internal/adapters/driving/http/transcode_ondemand.go
spec conformance: internal/contractguard/streaming_spec_test.go
-->
