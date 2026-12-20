---
source_sha: 22e91622186c8b53d74dd246c9af8771e898caa1896aa44dfd29517748bae909
reviewed: true
---
# Référence de l'API des plugins { #plugin-api-reference }

Le contrat que doit respecter un plugin : les champs de `plugin.yaml`, les
deux services gRPC que le backend et le serveur échangent, et le pont
`window.evey` qu'un module d'interface reçoit dans son cadre. Le parcours qui
les met en oeuvre est [Écrire un plugin](dev-setup.md) ; ce que chaque
permission autorise et ce que l'installateur refuse est dans
[Permissions et emplacements](security-model.md).

## Manifeste { #manifest }

Chaque ZIP porte un `plugin.yaml` (ou `plugin.yml`) à sa racine, de 1 Mo au
plus.

```yaml title="plugin.yaml"
name: my-plugin              # obligatoire ; unique, en kebab-case
version: 1.2.3               # obligatoire ; semver, X.Y.Z ou X.Y.Z-label
kind: plugin                 # obligatoire ; "plugin" ou "theme"
language: nodejs             # obligatoire pour un plugin ; choisit les stubs copiés
entrypoint: node index.js    # obligatoire pour un plugin ; la ligne de commande que le serveur lance

display_name: My Plugin      # facultatif ; une chaîne, ou une table {en: ..., fr: ...}
description: "..."           # facultatif
author: "..."                # facultatif
min_evey_version: "1.0.0"    # facultatif ; lu en premier : un serveur plus ancien refuse le plugin par sa version

permissions:                 # ce que le backend et l'interface peuvent appeler
  - network
  - media.read
external_fetch:              # obligatoire avec "network" ; noms d'hôte nus uniquement
  - api.themoviedb.org
capabilities:                # les rôles que le plugin dit remplir
  - metadata.provider

web_root: public/            # obligatoire quand frontend est déclaré ; servi en ressources statiques
frontend:
  - slot: home.section       # l'un des emplacements autorisés
    src: public/front.js     # doit être sous web_root

config_schema:               # les champs du panneau Config sur la carte du plugin
  api_key:
    type: password           # jamais renvoyé à un client
    label: Clé d'API         # non affiché : le panneau nomme les champs par leur clé
    required: true
  city:
    type: string
    default: Paris
    description: Résolue par géocodage
```

| Champ | Règle |
|---|---|
| `name`, `version`, `kind` | Obligatoires. `version` doit suivre `X.Y.Z` ou `X.Y.Z-label` ; une mise à jour doit porter une version supérieure à celle installée. |
| `min_evey_version` | Facultatif. Lu avant le reste du manifeste : sur un serveur plus ancien, l'installation, une mise à jour, la vérification des mises à jour et le démarrage d'un plugin installé sont refusés avec « needs Evey X or later », quoi que nomme le reste du manifeste. Les serveurs jusqu'à 0.1.17 vérifient d'abord les permissions et répondent « unknown permission » à la place. |
| `display_name` | Le nom que voient les gens ; `name` reste l'identifiant qui relie une mise à jour à son plugin. Une chaîne seule compte comme de l'anglais et vaut pour toutes les langues ; une table est indexée par code de langue (`en`, `fr`, `pt-BR`). Chaque valeur fait de 1 à 40 caractères, sans espace autour ni caractère de contrôle. Aujourd'hui, c'est le sélecteur de thème qui l'affiche. |
| `language` | Obligatoire pour `kind: plugin`, toute valeur. Il choisit les stubs copiés à côté du point d'entrée (ceux de `sdk/<language>/`). Pour un script lancé par son shebang (`entrypoint: main.py`), `python`, `nodejs`, `php`, `ruby`, `lua`, `bash` et `sh` exigent en plus cet interpréteur dans l'image. Il ne lance rien. |
| `entrypoint` | Obligatoire pour `kind: plugin`. Le premier mot est un fichier du paquet (un binaire, avec `native-binary`, ou un script) ou sinon une commande de l'image trouvée dans son `PATH` (`node`, `python3`, `java`, `dotnet`), le reste ses arguments ; une commande absente refuse l'installation. Le processus tourne dans le dossier du plugin. |
| `permissions` | Chaque valeur doit figurer dans le [catalogue des permissions](security-model.md#permissions-catalog). `network` exige un `external_fetch` non vide. `network.lan` ne nomme aucun hôte : l'administrateur accorde la destination après l'installation ([règles des destinations du réseau local](security-model.md#lan-destination-rules)). `network.lan` exige aussi des `lan_routes` non vides. |
| `lan_routes` | Les appels que le plugin fait vers sa destination du réseau local, un `"METHOD /path"` chacun : `GET`, `HEAD` ou `POST`, et un préfixe de chemin sans requête, sans segment `.` ou `..`, sans segment vide et sans `/`, `\` ou `.` encodé en pourcent (64 au plus). `FetchLan` refuse tout autre appel. Une route couvre son chemin et ce qui se trouve en dessous, segment par segment (`POST /api/v3/movie` couvre `/api/v3/movie/import`, jamais `/api/v3/movies`) ; une route `GET` couvre aussi `HEAD`. Obligatoire avec `network.lan`, refusée sans. L'administrateur voit la liste quand il accorde la destination, et une route ajoutée par une mise à jour attend un administrateur comme une nouvelle permission. Les routes commencent après le chemin de base de la destination, que l'administrateur peut saisir après le port (`/radarr`) : le plugin déclare `/api/v3/movie` quel que soit le préfixe. |
| `external_fetch` | Des noms d'hôte. Un schéma et un chemin final sont retirés à l'analyse ; les hôtes correspondent exactement, un joker `*.example.com` est refusé à l'installation ; une entrée sans port n'autorise que les ports 80 et 443, `host:port` n'autorise que ce port ; une adresse IP fait refuser l'installation ([règles](security-model.md#external-fetch-rules)). |
| `capabilities` | `metadata.provider`, `request.fulfiller`, `media.read`, `media.write`, `webhook.receiver` ou `notification.sender` ; toute autre valeur est refusée. Un thème ne peut en déclarer aucune. |
| `web_root` | Obligatoire quand `frontend` n'est pas vide ; relatif, sans `..`, sans barre oblique inverse. `.` sert tout le dossier du plugin et ne produit qu'un avertissement. |
| `frontend[]` | `slot` doit figurer dans la [liste des emplacements](#slots) ; `src` doit être sous `web_root`. |
| `sdui[]` | `slot` seulement : un emplacement que le plugin remplit avec une [interface native](native-ui.md) au lieu d'un cadre. L'un de `home.section`, `home.hero`, `library.sidebar`, `media.detail.sidebar`, `sidebar.bottom` ; listé une seule fois. Un emplacement peut aussi figurer sous `frontend` : [un seul des deux est dessiné](native-ui.md#both-in-one-slot). Demande un `entrypoint` : un thème ne peut pas en déclarer. |
| `preferred_ui` | `native` ou `webview` : lequel des deux est dessiné dans un emplacement listé à la fois sous `frontend` et sous `sdui`. Absent : `native`. L'administrateur peut en décider autrement pour chaque plugin. |
| `config_schema` | Une table nom de champ vers `{type, label, description, required, default, min, max, options}` ; `label` n'est pas affiché, le panneau nomme les champs par leur clé. Types : `string`, `text`, `password`, `boolean`, `integer`, `number`, `select` (avec `options: [{value, label}]`). |

Un thème (`kind: theme`) ne doit déclarer ni `language`, ni `entrypoint`, ni
`permissions`, ni `capabilities` ; son format est dans [Thèmes](../themes.md).

**Secrets.** Un champ de `type: password`, ou avec `secret: true`, est
stocké et transmis au backend normalement, mais revient masqué de toute route
de lecture, panneau **Config** de l'administration compris. Enregistrer le
panneau avec le masque inchangé conserve la valeur stockée : modifier un autre
champ n'efface jamais un secret. Le serveur le chiffre au repos et ne le
déchiffre que pour le backend. Un champ qu'une nouvelle version du plugin
marque secret est chiffré par la mise à jour elle-même ; sans la clé
maîtresse du serveur, cette mise à jour est refusée.

## Backend : les deux services { #backend-the-two-services }

Le processus backend et le serveur communiquent en gRPC sur deux sockets Unix dont les
chemins arrivent dans l'environnement :

```
EVEY_PLUGIN_ID=<id du plugin>
EVEY_PLUGIN_SOCK=<chemin>   # votre processus écoute ici et sert PluginService
EVEY_HOST_SOCK=<chemin>     # votre processus se connecte ici pour appeler HostService
```

Le serveur authentifie le processus sur son socket par le PID que rapporte le
noyau (`SO_PEERCRED`) ; aucun jeton n'est remis au processus. Les appels sont
limités à 600 par minute et par plugin. `proto/plugin/v1/plugin_api.proto`
est le contrat ; les stubs des langages fournis sont copiés à côté du point
d'entrée au démarrage du plugin ([prérequis](dev-setup.md#1-prerequisites)).

### Types et champs obsolètes { #types-and-deprecated-fields }

Les nouveaux champs de l'API des plugins n'utilisent que des types que tous
les langages lisent de la même façon : `string`, `int32`, `double`, `bool`,
des messages, `repeated` et `map<string, string>`. Ils n'ont ni
`google.protobuf.Struct`, ni `Value`, ni `Any`, ni `Timestamp`, et aucun
entier sur 64 bits. Les identifiants sont des chaînes, les dates des chaînes
RFC 3339 en UTC, et un contenu libre est un objet JSON porté par un champ
texte dont le nom finit par `_json`.

Six champs antérieurs à cette règle sont obsolètes (`[deprecated = true]` dans
le proto). Ils continuent de fonctionner, et chacun a un remplaçant à préférer
:

| Champ obsolète | Remplaçant |
|---|---|
| `EventNotification.payload` (Struct) | `payload_json`, un objet JSON (`{}` quand il est vide) |
| `EventNotification.timestamp` (Timestamp) | `occurred_at`, RFC 3339 |
| `EventResponse.result` (Struct) | la réponse typée de l'événement (`metadata`, `history_users`, `history_export`), sinon `result_json` |
| `EmitEventRequest.payload` (Struct) | `payload_json` |
| `MediaItem.extra_fields` (Struct) | `extra_fields_json` |
| `MediaStream.bitrate` (int64) | `bitrate_bps` (int32, bits par seconde) |

Trois champs de `WatchRecord` ont changé de type sur place, sans garder
l'ancienne forme : `last_played_at` est une chaîne RFC 3339 (vide quand elle
est inconnue), et `position_ms` et `duration_ms` sont des `int32`.

**Ce que le serveur lit.** Pour une réponse, le champ typé qui correspond à
l'événement demandé passe en premier, puis `result_json`, puis le `result`
déprécié. `result_json` et `payload_json` doivent contenir un objet JSON (des
espaces autour sont acceptés ; une chaîne vide compte comme absente). Tout le
reste est refusé, jamais deviné : une réponse dont le `result_json` n'est pas
un objet fait échouer la requête avec une erreur qui nomme le plugin et le
champ, et un `EmitEvent` dont le `payload_json` n'en est pas un répond
`INVALID_ARGUMENT`. Les deux sont bornés à 1 Mio.

**Ce que le serveur envoie.** Toujours les deux formes, à tous les plugins :
le `payload` et le `timestamp` Struct d'un événement à côté de `payload_json`
et `occurred_at`, `MediaItem.extra_fields` à côté de `extra_fields_json`, et
`MediaStream.bitrate` à côté de `bitrate_bps`. Un plugin peut migrer champ par
champ, et aucun plugin ne déclare ni ne négocie quoi que ce soit.

**Avis d'obsolescence.** Quand un plugin envoie un champ obsolète
(`EventResponse.result` ou `EmitEventRequest.payload`), le serveur consigne un
avertissement qui nomme le plugin, le champ et son remplaçant, une fois par
champ et par démarrage du plugin, et la carte du plugin dans **Admin >
Plugins** affiche un badge **API obsolète** tant que ce plugin tourne. Le
badge reflète ce que le plugin en cours a réellement envoyé, jamais une
version déclarée : un plugin qui reçoit les deux formes mais n'envoie que des
champs actuels n'en a pas. Une valeur Struct sans type renseigné (une `Value`
vide, que certaines bibliothèques écrivent pour un null) est consignée en
avertissement avec le plugin et le chemin du champ.

### PluginService : ce que le serveur appelle { #pluginservice-what-the-server-calls }

| Méthode | Quand |
|---|---|
| `Initialize(plugin_id, config, host_version)` | Une fois que le processus a ouvert son socket. `config` porte les valeurs de `config_schema` saisies par l'administrateur. Répondez `success: false` avec un `error` pour refuser de démarrer. |
| `HealthCheck()` | Périodiquement, pour distinguer un processus actif d'un processus bloqué. Répondez `healthy: true` tant que vous pouvez servir. |
| `Shutdown(reason)` | Quand le plugin est désactivé, mis à jour, désinstallé, ou que le serveur s'arrête. Quittez peu après avoir répondu. |
| `OnEvent(event_type, payload_json, occurred_at, source)` | `metadata.request`, vers un plugin doté de la capacité `metadata.provider` ([requêtes de métadonnées](#metadata-requests) plus bas) ; `history.users` et `history.export`, vers un plugin doté de la permission `history.import` pendant que l'administrateur prépare ou lance un import ([import de l'historique de visionnage](#watch-history-import) plus bas). `request.fulfill` est envoyé au plugin doté de la capacité `request.fulfiller` que l'administrateur a désigné, pour chaque demande de média validée ([demandes de médias](#media-requests) plus bas). Répondez `handled: false` à tout autre événement. |
| `GetCapabilities()` | Défini dans le contrat ; le serveur ne l'appelle pas aujourd'hui. |

### HostService : ce que le plugin peut appeler { #hostservice-what-the-plugin-can-call }

Un appel dont le manifeste ne déclare pas la permission est refusé avec
`PermissionDenied`. Les méthodes marquées *non servie* répondent
`Unimplemented` ; elles font partie du contrat pour une version ultérieure et
sont listées pour qu'un stub ne vous induise pas en erreur.

| Méthode | Permission | Notes |
|---|---|---|
| `Log(level, message, fields)` | aucune | Écrit dans le journal du plugin, affiché sous **Logs** sur sa carte. |
| `GetConfig(key)` / `SetConfig(key, value)` | aucune | La configuration du plugin : les valeurs du panneau **Config**, plus les clés que le plugin écrit lui-même. Au plus 256 clés, des clés de 256 octets, des valeurs de 16 Kio. |
| `GetData`, `SetData`, `DeleteData`, `ListDataKeys` | aucune | Le [stockage de données](#data-store) ci-dessous. |
| `EmitEvent(event_type, payload_json)` | aucune | Publié sur le bus d'événements du serveur sous `plugin.event.<event_type>`, où les webhooks peuvent s'y abonner. `payload_json` est un objet JSON ; tout autre contenu répond `INVALID_ARGUMENT`. |
| `GetMediaItem(id)`, `ListMediaItems(library_id, type, parent_id, limit, offset)` | `api.library` ou `media.read` | La fiche média complète, `file_path`, `provider_ids` et `genres` compris. |
| `Fetch(url, method, headers)` | `network` | Le seul accès au réseau depuis la sandbox : `http` ou `https`, `GET` ou `HEAD`, un hôte de `external_fetch`, adresses privées refusées après résolution et à travers les redirections. Le corps est plafonné à 8 Mio (`truncated` le signale) et la requête entière à 20 secondes. Le serveur n'ajoute aucun identifiant qui lui appartienne. |
| `FetchLan(path, method, headers, source_id)` | `network.lan` | Un serveur du réseau de l'administrateur que l'administrateur a accordé à ce plugin, une *source*. Un plugin peut en avoir plusieurs ; `source_id` en désigne une, comme le donnent les charges `history.users` et `history.export`. Un `source_id` vide ne marche que si le plugin a exactement une source ; avec aucune, ou plusieurs, l'appel répond `FAILED_PRECONDITION` (« several sources: say which one »), comme pour un `source_id` inconnu. Le plugin donne un chemin avec sa requête (`/Users?limit=50`) ; le serveur construit l'URL à partir de l'accès accordé à cette source et ajoute sa clé d'API, que le plugin ne voit jamais. `GET`, `HEAD` ou `POST` (avec `body`, 1 Mio au plus, et son `Content-Type` dans `headers`), et seulement sur une route que le manifeste déclare dans `lan_routes` : tout autre appel répond `PERMISSION_DENIED` et ne quitte jamais le serveur. Un 3xx est renvoyé tel quel, jamais suivi. Les mêmes limites que `Fetch` ([règles des destinations du réseau local](security-model.md#lan-destination-rules)). |
| `UpdateRequestStatus(request_id, status, progress, message)` | aucune, et la capacité `request.fulfiller` | Rend compte de l'avancement, dans son outil, d'une demande que le serveur a confiée à ce plugin ([demandes de médias](#media-requests) plus bas). Une demande qui n'est pas celle du plugin ou qui est terminée, ou un plugin qui n'est plus désigné, est refusé et inscrit au journal d'audit. |
| `ImportWatchHistory(records, playlists, source_id)` | `history.import` | Remet au serveur jusqu'à 500 éléments d'historique et 50 playlists lus sur un autre serveur multimédia, uniquement pendant qu'un import lancé par l'administrateur tourne pour ce plugin et pour la source que désigne `source_id` ([import de l'historique de visionnage](#watch-history-import) plus bas). |
| `GetMediaStreams(id)` | `api.library` ou `media.read` | Les flux vidéo, audio et sous-titres d'un média tels que sondés (pièces jointes exclues), chaque champ de `MediaStream` rempli, avec `bitrate_bps` et l'ancien `bitrate` tous deux renseignés. Même règle d'accès que `GetMediaItem` ; un id inconnu répond `NOT_FOUND`. |
| `SearchMedia`, `GetChapters`, `GetSubtitles` | `api.library` ou `media.read` | *Non servie.* |
| `UpdateMetadata(media_item_id, fields, provider_ids)` | `api.metadata` ou `media.write`, et la capacité `metadata.provider` | Fournit votre texte pour un film ou une série sans qu'on vous le demande, comme le ferait une [réponse de métadonnées](#metadata-requests). `fields` porte `locale` (obligatoire) et tout ou partie de `title`, `overview`, `tagline` ; le texte remplace ce que vous aviez fourni pour cette langue, et un `fields` qui ne porte que `locale` retire ce que vous aviez fourni pour cette langue. `provider_ids` est refusé : c'est TMDB qui identifie l'élément. Ce qu'un plugin stocke est borné : 16 langues par élément, 200 000 textes et 128 Mio en tout. Au-delà, l'appel répond `RESOURCE_EXHAUSTED` ; remplacer ou retirer un texte déjà fourni reste possible. |
| `GetUserPreferences` | `api.user` | *Non servie.* |
| `SendNotification` | `notification.sender` | *Non servie.* |

### Requêtes de métadonnées { #metadata-requests }

Chaque fois que le serveur identifie ou actualise un film ou une série depuis
TMDB, il envoie à chaque plugin `metadata.provider` activé un `OnEvent` dont
l'`event_type` est `metadata.request`, un plugin après l'autre, et attend
jusqu'à 15 secondes chacun. `payload_json` contient :

| Champ | Contenu |
|---|---|
| `media_item_id` | L'identifiant de l'élément, pour un `UpdateMetadata` ultérieur. |
| `type` | `movie` ou `series`. |
| `title`, `original_title` | Le titre TMDB dans la langue du serveur, et le titre original. |
| `year` | Absent quand il est inconnu. |
| `provider_ids` | `tmdb`, `imdb` et les autres identifiants connus de l'élément. |
| `language` | La langue du texte TMDB, par exemple `fr`. |
| `locales` | Toutes les langues que le serveur affiche. |

Répondez `handled: true` avec `metadata`, un `MetadataResult` dont les
`texts` portent un `MetadataText` par langue :

```js
{ handled: true, metadata: { texts: [
  { locale: "fr", title: "...", overview: "...", tagline: "..." },
  { locale: "de", overview: "..." },
] } }
```

Un texte sans `locale` est dans la `language` de la requête. Laissez vide un
champ que vous ne couvrez pas. Un plugin sans le champ typé peut encore
répondre la même chose sous forme d'objet JSON dans `result_json` :
`{"locale": "fr", "title": "...", "overview": "...", "tagline": "...",
"translations": {"de": {"overview": "..."}}}`. Les étiquettes de
langue sont ramenées à leur langue (`fr-FR` se lit `fr`), et un champ de plus
de 8 Kio est ignoré. Une réponse remplace tout ce que vous aviez fourni pour
l'élément ; `handled: false`, ou une réponse sans texte, signifie que vous ne
connaissez pas l'élément et efface ce que vous aviez fourni. Une erreur ou un délai dépassé conserve
ce que vous aviez fourni.

L'administrateur choisit lesquels de `title`, `overview` et `tagline` votre
texte remplace, et peut vous interroger sur toute la bibliothèque d'un coup
([Plugins de métadonnées](../plugins.md#metadata-plugins)). Les saisons et les
épisodes ne sont pas envoyés.

### Demandes de médias { #media-requests }

L'administrateur désigne un plugin doté de la capacité `request.fulfiller`
(**Administration → Demandes de média**, onglet **Plugin**). À chaque
validation d'une demande de film, de série ou de musique, le serveur envoie à ce plugin
un `OnEvent` dont l'`event_type` est `request.fulfill`, et attend jusqu'à
30 secondes. Le plugin n'est appelé que pour une demande validée, et
seulement tant qu'il est le plugin désigné : les deux sont vérifiés à
nouveau juste avant l'appel. Il ne reçoit jamais une demande en attente,
refusée ou reportée, ni les demandes des autres utilisateurs, ni la note de
l'administrateur. `payload_json` contient ces champs et aucun autre :

| Champ | Contenu |
|---|---|
| `request_id` | Cette transmission de la demande, `<request id>.<n>`, pour `UpdateRequestStatus`. Quand l'administrateur renvoie la demande, la nouvelle transmission prend le `n` suivant, et les comptes rendus sur l'ancienne sont refusés. |
| `media_type` | `movie`, `series` ou `music`. |
| `provider_ids` | Les identifiants connus parmi `tmdb`, `tvdb` et `imdb` ; pour la musique, `musicbrainz`, l'identifiant MusicBrainz de l'album (son release group). |
| `title` | Le titre choisi par le demandeur. |
| `year` | Absent quand elle est inconnue. |
| `seasons` | Pour une série, les numéros de ses saisons quand ils sont connus (`[1, 2, 3]`) ; absent sinon. |
| `requested_by` | Une référence opaque au demandeur, `usr-` suivi de 32 caractères hexadécimaux : la même pour toutes les demandes d'un même utilisateur à ce plugin, différente pour chaque plugin, pour que deux plugins ne puissent pas rapprocher les leurs. Ni le nom de l'utilisateur ni son identifiant ne quittent le serveur. |

Répondez `handled: true` avec `request_fulfill`, un `RequestFulfillResult` :

```js
{ handled: true, request_fulfill: { accepted: true, external_ref: "603", message: "Added to Radarr" } }
```

`accepted: false` est un refus que l'administrateur lit avec son `message` ;
`external_ref` (200 caractères au plus) est l'identifiant de la demande dans
votre outil, montré à l'administrateur. Les deux textes sont gardés en texte
brut sur une ligne, `message` coupé à 500 caractères. Un plugin sans le
champ typé peut répondre le même objet dans `result_json`. `handled: false`
compte comme un refus.

Le serveur ne rappelle jamais de lui-même une demande dont l'appel a pu
atteindre le plugin : un délai dépassé, une erreur après le départ de
l'appel ou un serveur arrêté pendant l'attente laissent la demande
*incertaine*, et l'administrateur décide (renvoyer, ou noter qu'elle est
arrivée dans l'outil). Seul un appel qui n'a jamais quitté le serveur (le
plugin ne tournait pas) est retenté, pendant une journée. Répondez vite et
faites le travail long ensuite.

Rendez compte ensuite avec `UpdateRequestStatus` : `status` vaut `queued`,
`searching`, `downloading`, `imported` ou `failed`, `progress` est un
pourcentage de 0 à 100 (0 quand il est inconnu), `message` un texte brut
coupé à 500 caractères. Le serveur ne l'accepte que tant que tout ceci est
vrai, et le refuse sinon en inscrivant le refus et sa raison au journal
d'audit :

| Cas | Code | Raison au journal d'audit |
|---|---|---|
| Le `request_id` n'a jamais été confié à ce plugin, appartient à un autre plugin, ou la demande a été supprimée | `PERMISSION_DENIED` | `not_entrusted` |
| Le plugin n'est plus le plugin désigné | `PERMISSION_DENIED` | `not_designated` |
| Le `request_id` désigne une transmission que l'administrateur a remplacée en renvoyant la demande | `FAILED_PRECONDITION` | `superseded` |
| La demande est terminée : vous avez déjà signalé `imported` ou `failed`, elle n'est plus validée (refusée, reportée, arrivée), ou sa transmission a été annulée | `FAILED_PRECONDITION` | `closed` |

`imported` et `failed` sont définitifs : aucun compte rendu ne les suit.
L'administrateur peut renvoyer une demande que vous avez signalée en échec :
vous recevez alors un nouveau `request.fulfill` avec un nouveau `request_id`. Le
journal d'audit inscrit tout de suite le premier refus d'un plugin et compte
ceux de la minute suivante dans une seule entrée : un plugin qui essaie des
identifiants en boucle se voit sans noyer le journal. Le serveur reste
maître de la demande : les statuts que voient les utilisateurs, leurs
notifications, et *disponible*, que seul un scan de la bibliothèque pose
quand le titre arrive. `imported` dit que votre outil a mis le fichier en
place ; la demande devient disponible au scan suivant.

Les appels à l'outil lui-même passent par
[`FetchLan`](#hostservice-what-the-plugin-can-call) vers la destination que
l'administrateur a accordée, limités aux `lan_routes` du manifeste.
Déclarez les routes depuis la racine de l'API de l'outil, jamais avec un
préfixe : quand l'outil répond sous un chemin de son hôte (un Radarr avec
l'URL Base `/radarr`, ou un hôte qui sert son API Radarr sous `/radarr`),
l'administrateur le saisit après le port (`http://192.168.1.20:8264/radarr`),
le serveur le place devant chaque chemin que vous donnez et compare les
routes sur ce qui suit : `POST /api/v3/movie` atteint `/radarr/api/v3/movie`, et
le même plugin fonctionne avec ou sans préfixe. Vous ne voyez jamais le
préfixe : une redirection vous revient sans lui. Pour Radarr et Sonarr :

```yaml
capabilities: [request.fulfiller]
permissions: [network.lan]
lan_routes:
  - POST /api/v3/movie
  - POST /api/v3/series
  - GET /api/v3/qualityprofile
  - GET /api/v3/rootfolder
```

Tailles, toutes imposées par le serveur :

| Quoi | Limite |
|---|---|
| Corps d'un `POST` envoyé par `FetchLan` | 1 Mio ; au-delà, l'appel répond `INVALID_ARGUMENT` et rien ne part |
| Corps de réponse renvoyé par `FetchLan` | 8 Mio, le reste coupé (`truncated`) |
| `message` de `UpdateRequestStatus` et de `request_fulfill` | 500 caractères, coupé, sur une ligne, caractères de contrôle retirés |
| `external_ref` de `request_fulfill` | 200 caractères, coupé de la même façon |
| `lan_routes` | 64 entrées, chaque chemin de 256 caractères au plus |

Sur une instance de démonstration, la désignation, les appels et les
comptes rendus sont verrouillés.

### Import de l'historique de visionnage { #watch-history-import }

Un plugin doté de la permission `history.import` lit ce qu'ont regardé les
utilisateurs d'un autre serveur multimédia et le remet à Evey, qui retrouve
lui-même les médias et les profils. En pratique, il lit ce serveur par
[`FetchLan`](security-model.md#lan-destination-rules), donc il déclare aussi
`network.lan`. Le plugin peut avoir plusieurs sources (des serveurs accordés,
chacun avec son adresse, sa clé, son libellé et son type de serveur), et tout
l'import est par source : l'association, la simulation, l'application et le
rapport. L'administrateur pilote l'import de chaque source : il associe chacun
de ses utilisateurs à un utilisateur et un profil Evey, simule l'import,
examine ce qu'il changerait, puis l'applique
([Importer l'historique de visionnage](../plugins.md#import-watch-history-from-jellyfin-or-plex)).
Le plugin ne prend part qu'à la simulation ; l'application écrit ce que la
simulation a montré, sans redemander quoi que ce soit au plugin.
Le plugin reçoit deux `OnEvent`. Les deux charges portent `source_id`, la
source à lire, à transmettre à chaque appel de `FetchLan` et
`ImportWatchHistory`, et `server_kind`, ce que l'administrateur a dit du
serveur (`jellyfin`, `plex`), vide quand il a laissé le plugin le découvrir :

| Événement | `payload_json` | Réponse (`handled: true`) |
|---|---|---|
| `history.users` | `{"source_id": "...", "server_kind": "..."}` | `history_users` : `users`, une liste de `HistoryUser` (ci-dessous), les utilisateurs du serveur source, sous 60 secondes. En cas d'échec, `error` avec une phrase que lit l'administrateur. |
| `history.export` | `{"source_id": "...", "server_kind": "...", "source_user_id": "...", "source_user_name": "..."}` | Envoyé une fois par utilisateur source associé, l'un après l'autre ; le serveur attend jusqu'à 30 minutes chaque réponse. Lisez l'historique de cet utilisateur sur la source, page par page, et appelez `ImportWatchHistory` pour chaque lot ; puis répondez `history_export` avec `sent`, le nombre d'éléments remis, et `error` quand l'export s'est arrêté avant la fin. |

Un `HistoryUser` porte ce dont l'administrateur a besoin pour associer l'utilisateur :

| Champ | Contenu |
|---|---|
| `id`, `name` | L'identifiant et le nom de l'utilisateur sur le serveur source. |
| `avatar_base64` | La photo de l'utilisateur, en base64, petite (demandez au serveur environ 96 px). Le serveur ne la garde que si elle fait au plus 32 Kio une fois décodée et que ses octets sont une image PNG, JPEG, GIF ou WebP ; sinon elle est écartée, et l'utilisateur est listé sans photo. Vide quand l'utilisateur n'en a pas. |
| `audio_language`, `subtitle_language` | Les réglages de langue de l'utilisateur, tels que la source les stocke (`fre`, `en`, `pt-BR`) ; vides quand ils ne sont pas définis. Le serveur les ramène au code ISO 639-1 à deux lettres qu'Evey stocke (`fre` et `fra` en `fr`, `pt-BR` en `pt`) et écarte une valeur qui ne désigne aucune langue (`und`, le `C.` de Plex). |
| `subtitle_mode` | Le mot de la source pour son mode de sous-titres (`Always`, `OnlyForced`, ou le nombre de Plex), montré tel quel à l'administrateur, 32 caractères au plus. |
| `has_parental_limit`, `parental_max_age` | La limite d'âge de l'utilisateur sur la source : `parental_max_age` est la classification d'âge la plus élevée que l'utilisateur peut regarder (`0` pour tous publics seulement), lue seulement quand `has_parental_limit` est posé. Le serveur garde un âge entre 0 et 99. |
| `blocked_tags` | Les tags bloqués pour l'utilisateur sur la source, 100 au plus, chacun nettoyé de ses espaces et gardé une seule fois. |
| `all_libraries`, `libraries` | L'utilisateur voit toutes les bibliothèques (`all_libraries`), ou seulement `libraries`, chacune un `SourceLibrary` avec son `name` et les chemins racines (`paths`) de ses dossiers tels que la source les voit. Le serveur rattache chacune à la bibliothèque Evey du même nom (sans tenir compte de la casse), sinon à celle dont le dossier se termine par le même nom de dossier ; une qu'il ne peut pas rattacher est signalée comme telle. N'envoyer ni l'un ni l'autre ne dit rien : le serveur ne propose alors aucun changement d'accès aux bibliothèques, jamais « aucune bibliothèque ». |

Le serveur lit aussi `history.users` une fois au début de chaque simulation,
pour les langues, la photo, les limites parentales et les bibliothèques qu'il
montre dans l'aperçu ; un échec à ce moment-là les laisse seulement de côté.

`ImportWatchHistory` n'est accepté qu'entre le début d'une simulation et sa
fin, c'est-à-dire le temps pendant lequel le serveur attend les réponses à
`history.export`, et seulement avec le `source_id` de cette simulation. Une
simulation tourne à la fois par plugin, quelle que soit sa source ; les
aperçus de deux sources d'un même plugin peuvent attendre côte à côte
l'administrateur. Il n'écrit rien : les éléments forment l'aperçu de la
simulation. En dehors de cette fenêtre, ou pour une autre source, il répond `FAILED_PRECONDITION`, et à
un lot de plus de 500 éléments, de plus de 50 playlists ou à une playlist de
plus de 2000 éléments `INVALID_ARGUMENT`. Sa réponse fait le compte des
éléments du lot :

| Champ | Éléments |
|---|---|
| `imported` | Rattachés à un média : dans l'aperçu, écrits si l'administrateur l'applique. |
| `unmatched` | Dont le média n'est pas dans les bibliothèques ; listés dans le rapport de l'administrateur. |
| `skipped_user` | D'un utilisateur source que l'administrateur n'a pas associé ; rien n'est écrit. |
| `ignored` | Sans rien qui vaille d'être gardé : non lus, moins d'une minute de lecture, et ni favori ni note. |

Une page de la source qui échoue ne marque pas la fin de la bibliothèque :
arrêtez-vous, et répondez avec l'`error`, plutôt que de répondre comme si
tout avait été envoyé.

#### WatchRecord { #watchrecord }

Un élément correspond à ce qu'un utilisateur source a fait d'un film ou d'un
épisode.

| Champ | Contenu |
|---|---|
| `source_user_id` | L'identifiant de l'utilisateur sur le serveur source, tel que `history.users` l'a listé. |
| `kind` | `movie` ou `episode`. |
| `ids` | Les identifiants **propres** de l'élément, clés `tmdb`, `imdb`, `tvdb` : ceux du film, ou ceux de l'épisode. Ne mettez jamais ici les identifiants d'une série pour un épisode. |
| `show_ids` | Épisode uniquement : les identifiants de la **série**, mêmes clés. |
| `title`, `original_title` | Le titre du film, ou le titre de la **série** pour un épisode, jamais celui de l'épisode. |
| `year` | L'année du film, ou la première année de la série ; `0` quand elle est inconnue. |
| `season`, `episode` | Épisode uniquement. La saison `0` regroupe les épisodes spéciaux. |
| `episode_end` | Épisode uniquement : le dernier épisode d'un fichier qui en contient plusieurs (`episode` 1, `episode_end` 2) ; `0` sinon. Une plage est coupée à 10 épisodes. |
| `played` | La source le compte comme vu. |
| `position_ms`, `duration_ms` | La position de reprise et la durée, en millisecondes `int32` (environ 24 jours au plus) ; `0` quand il n'y en a pas ou qu'elle est inconnue. |
| `play_count` | Le nombre de fois où il a été regardé. |
| `last_played_at` | La dernière fois qu'il a été regardé, en RFC 3339 (`2023-11-14T22:13:20Z`). Laissez-le vide quand la source ne le sait pas : n'y mettez jamais l'heure de l'export. |
| `source_item_id` | L'identifiant de l'élément sur la source, pour le rapport. |
| `files` | Les fichiers de l'élément tels que la source les voit, un `SourceFile` par version : `path` (absolu, sur la source), `library_relative_path` (relatif à la racine de sa bibliothèque source, séparé par des `/` ; vide quand il est inconnu) et `size_bytes` (un `double`, exact jusqu'à 2^53 ; `0` quand elle est inconnue). |
| `favorite` | L'utilisateur a marqué l'élément comme favori sur la source. |
| `rating` | L'avis propre de l'utilisateur, ramené à celui d'Evey : `1` aime, `-1` n'aime pas, `0` aucun. Ne traduisez qu'un avis explicite : une source qui garde une note la ramène par une règle documentée (les plugins officiels : seulement un « j'aime » ou « je n'aime pas » de Jellyfin ; pour Plex, `8` et plus aime, au-dessus de `0` jusqu'à `2` n'aime pas, le reste aucun). Le serveur garde le signe. |

Un élément peut ne porter que `favorite` ou `rating`, sans lecture : envoyez
ainsi les favoris et les avis de l'utilisateur, même pour un élément jamais
regardé.

#### SourcePlaylist { #sourceplaylist }

`playlists` porte les playlists de films et d'épisodes de l'utilisateur, 50
au plus par appel. Un `SourcePlaylist` a le `source_user_id`, son `id` sur la
source, son `name`, et ses `items` dans l'ordre, 2000 au plus : chacun un
`WatchRecord` qui désigne le média comme n'importe quel élément (`kind`,
identifiants, titres, numéros, `files`), dont les champs de visionnage ne
sont pas lus. Une playlist envoyée en plusieurs appels avec le même `id` n'en
fait qu'une, ses éléments mis bout à bout. Le serveur rattache les éléments
comme les autres, garde l'ordre et compte les éléments qu'il ne trouve pas ;
les playlists d'un utilisateur source sont bornées à 200.

Omettez un identifiant que la source n'a pas vraiment (`0`, `none`, une
chaîne vide), et écrivez un identifiant IMDb sous sa forme `tt...`.

Ce que le serveur fait d'un élément :

- **Retrouver le média.** Le fichier passe en premier : un
  `library_relative_path` égal au chemin d'un fichier d'Evey relatif à la
  racine de sa bibliothèque (exact d'abord, puis sans tenir compte de la
  casse quand un seul fichier correspond), sinon le même nom de fichier avec
  la même taille. Un fichier trouvé ainsi décide de l'élément, même quand les
  identifiants de l'élément pointent ailleurs ; l'aperçu compte ces
  identifiants divergents pour information, et un épisode trouvé par son
  fichier n'a besoin ni de saison ni de numéro. Sans fichier correspondant,
  un film est cherché par ses identifiants, puis par son titre (ou son titre
  original) et son année ; un film sans année n'est retrouvé que par ses
  identifiants. Un épisode est cherché par sa série (par `show_ids`, puis par
  le titre et l'année de la série), puis par sa saison et son numéro, et en
  dernier par ses propres `ids`. Chaque exemplaire du média trouvé est écrit,
  dans chaque bibliothèque. L'import ne change jamais les métadonnées ni
  l'identification d'Evey.
- **Garder ce qui compte.** Un élément non lu et de moins d'une minute de
  lecture est ignoré. Une position à 90 % ou plus d'une durée connue compte
  comme lue. Un élément lu marque l'élément comme vu, avec un nombre de
  lectures d'au moins un, et ne garde sa position que si elle dépasse la
  première minute (un revisionnage en cours).
- **Ne jamais revenir en arrière.** Un élément ne démarque jamais un élément
  vu, ne baisse jamais un nombre de lectures, et ne remplace jamais une date
  plus récente : lancer deux fois le même import ne change rien la seconde
  fois. Un élément sans `last_played_at` ne remplace jamais une date
  qu'Evey connaît déjà.
- **Face à l'état d'Evey.** Par profil et par média, vu reste vu si l'un des
  deux côtés le dit ; la position de reprise est celle de l'import seulement
  si sa date est strictement plus récente que celle d'Evey, sinon celle
  d'Evey reste ; le nombre de lectures est le plus grand des deux, et un de
  plus que celui d'Evey quand c'est l'import qui marque l'élément comme vu ;
  la date de dernière lecture est la plus tardive. Un média dont le résultat
  est l'état d'Evey tel quel n'est pas écrit.
- **Sur option, par utilisateur.** En plus de l'historique, l'administrateur
  choisit pour chaque utilisateur source ce que l'application écrit d'autre,
  chaque catégorie décochée par défaut : les favoris (ajoutés, jamais
  retirés), les « j'aime » (posés seulement là où le profil n'a pas d'avis ;
  un autre avis dans Evey est gardé), les playlists (par nom sur le profil :
  créée comme playlist manuelle avec les éléments trouvés dans l'ordre, ou
  complétée des éléments trouvés qui lui manquent ; une playlist intelligente
  de ce nom est laissée telle quelle ; le plafond de 500 éléments d'Evey
  tient), la photo (elle remplace celle du profil), les limites parentales
  (l'âge et les tags bloqués de la source remplacent ceux du profil, contrôle
  parental activé ; le code PIN et l'indicateur de profil enfant ne sont
  jamais touchés, donc sur un profil sans code PIN qui n'est pas un profil
  enfant la limite ne s'applique qu'une fois un code PIN défini) et l'accès
  aux bibliothèques (de l'utilisateur Evey, chacun de ses profils : restreint
  aux bibliothèques rattachées, ou ouvert à toutes ; pas proposé quand deux
  utilisateurs source associés à un même utilisateur Evey ne sont pas
  d'accord).
- **Exactement ce qui a été montré.** L'application écrit les valeurs de
  l'aperçu, et refuse tout l'import (`FAILED_PRECONDITION`) quand l'aperçu a
  plus d'une heure, quand l'association d'un utilisateur qu'il inclut a
  changé, quand un état de visionnage qu'il couvre a changé dans Evey depuis
  son calcul, ou quand un profil, un utilisateur ou une playlist où elle écrit
  a changé. Un favori ou un « j'aime » posé dans Evey entre-temps est
  simplement gardé. Une catégorie demandée pour un utilisateur exclu, inconnu
  ou sans rien à faire est refusée (`INVALID_ARGUMENT`).

### Stockage de données { #data-store }

Chaque plugin possède un stockage clé/valeur persistant, sans permission à
déclarer : curseurs, caches, horodatage de la dernière synchronisation, tout
ce qu'il faut retenir entre deux redémarrages. Les valeurs sont des chaînes
opaques ; encodez le JSON vous-même. L'identifiant du plugin vient du socket
authentifié, donc un plugin ne lit et n'écrit que son propre espace, et tout
le stockage est supprimé avec le plugin.

| Méthode | Rôle |
|---|---|
| `SetData(key, value, viewer)` | Crée ou remplace une valeur. |
| `GetData(key, viewer)` | Renvoie `value` et `found`. |
| `DeleteData(key, viewer)` | Supprime une clé. |
| `ListDataKeys(viewer)` | Les clés du plugin. |

**Ne jamais y stocker un secret.** Le stockage de données est conservé en
clair dans la base. Une clé d'API, un mot de passe ou un jeton va dans un
champ de `config_schema` marqué secret (`type: password`, ou
`secret: true`) : le serveur chiffre ceux-là au repos.

Ce stockage est global au plugin. Les données **par utilisateur** (une
préférence de la personne qui regarde le widget) sont gérées côté interface, par
la permission `prefs` ci-dessous. Un backend les atteint pendant qu'il répond à
une [surface native](native-ui.md#answer-the-request) : l'autorisation `viewer`
de la requête, passée en `viewer` à ces quatre appels, les limite aux `prefs`
de ce spectateur, les mêmes valeurs que lit `evey.prefs`. Laissez `viewer` vide
pour le stockage global ; une autorisation inconnue, expirée ou d'un autre
plugin est refusée (`PERMISSION_DENIED`).

## API de l'interface { #frontend-api }

Un module d'interface tourne dans un cadre à origine opaque, sous une
politique `default-src 'none'` : aucun accès à la page hôte, à ses cookies ou
à son stockage, pas de formulaire, pas de fenêtre surgissante, et un
`connect-src` limité aux hôtes de `external_fetch` en `https`. Tout le reste
passe par `window.evey`, injecté avant l'exécution du module. Le même module
tourne sans modification dans l'application web et dans les applications
mobile et télévision.

### `evey.onInit(callback)` { #eveyoninitcallback }

Appelé une fois avec le contexte qu'envoie l'hôte ; un callback enregistré
après l'arrivée du contexte est appelé immédiatement.

```js
evey.onInit(function (data) {
  // data.config          - les valeurs de configuration du plugin (config_schema)
  // data.context         - le contexte de l'hôte
  // data.locale          - la langue active, par ex. "fr-FR"
  // data.theme           - "dark" ou "light"
  // data.surface         - "web", "mobile" ou "tv"
  // data.suggestedHeight - home.section seulement : la hauteur (px) que l'hôte recommande
  // data.viewportHeight  - tv seulement : la hauteur du panneau en dp
});
```

### `evey.navigate(path)` { #eveynavigatepath }

Déplace l'application hôte vers `path`. Seuls les préfixes `/home`,
`/library`, `/media`, `/player`, `/settings` et `/search` sont suivis ; tout
le reste (la zone d'administration, la connexion, une URL absolue) est ignoré
en silence.

### `evey.openExternal(url)` { #eveyopenexternalurl }

Ouvre une page publique de catalogue dans un nouvel onglet du navigateur : une
adresse `https` sur `themoviedb.org` ou `imdb.com`, rien d'autre (toute autre
adresse est ignorée en silence). L'onglet ne s'ouvre qu'après un clic dans le
cadre du plugin : un plugin ne peut pas ouvrir de pages de lui-même. Web
seulement : les apps téléphone et TV l'ignorent. Un Evey plus ancien n'a pas
cet appel ; testez `typeof evey.openExternal === "function"` avant d'afficher
un lien.

### `evey.toast(level, message)` { #eveytoastlevel-message }

Affiche une notification dans l'interface hôte. `level` vaut `"success"`,
`"error"` ou `"info"` ; `message` est du texte brut, coupé à 200 caractères ;
au plus 3 notifications par seconde sont affichées.

### `evey.resize(height)` { #eveyresizeheight }

Demande une hauteur d'emplacement de `height` pixels, bornée entre 50 et
800. `0` replie l'emplacement : un widget qui n'a rien à montrer ne prend
aucune place. Un widget `home.section` s'ouvre à `data.suggestedHeight` sans
rien faire : l'hôte connaît la surface où il vous a placé et recommande la
hauteur qu'un widget d'accueil y a, pour que tous les widgets aient la
même taille. Ne redimensionnez que si vous avez une raison précise de le faire.

Une page `admin.nav` ignore `evey.resize` : son cadre remplit la fenêtre à
partir de son bord haut et fait défiler son propre contenu.

### `evey.prefs.*` (permission `prefs`) { #eveyprefs-permission-prefs }

Les préférences de l'utilisateur courant dans l'espace propre du plugin,
liées à (ce plugin, cet utilisateur) par le jeton que l'hôte détient pour le
cadre. Chaque appel renvoie une promesse ; une permission absente la rejette.
Les préférences sont stockées en clair, comme le stockage de données : n'y
mettez jamais un secret.

```js
await evey.prefs.set("units", "celsius");
const { value, found } = await evey.prefs.get("units");
const all = await evey.prefs.list();        // [{ key, value }]
await evey.prefs.delete("units");
```

### `evey.media.*` (permission `public`) { #eveymedia-permission-public }

Une projection sûre des médias : identifiant, titre, type, année, résumé, URL
d'affiche, et les identifiants publics de catalogue d'un film ou d'une série
(`tmdbId`, `0` si inconnu, et `imdbId`, vide si inconnu), pour qu'un plugin
puisse renvoyer vers sa page TMDB ou IMDb. Jamais un flux, et ni chemin ni
taille de fichier sauf si le plugin détient aussi `media.files` (plus bas).

```js
const item  = await evey.media.get(id);
const page  = await evey.media.list({ libraryId });  // { items, total }
const data  = await evey.media.poster(id);  // l'affiche en URL data:
```

`list` renvoie une page d'au plus 500 éléments, tous types mélangés (séries,
saisons, épisodes...) sauf si `type` la restreint. Un plugin qui a besoin de
toute la bibliothèque demande un type et parcourt les pages jusqu'à avoir
`total` éléments :

```js
const page = await evey.media.list({ type: "MEDIA_ITEM_TYPE_MOVIE", page: 2, pageSize: 500 });
```

Avec la permission `media.files`, et seulement quand la personne qui regarde
est administrateur, chaque élément porte aussi `filePath`, `fileSize` (une
chaîne, comme tout nombre 64 bits de l'API) et `quality` : `width`, `height`,
`videoCodec`, `hdrType` (vide en SDR), `bitDepth`, `bitrate` (bits par
seconde), `durationMs`, `container`, `audioCodec` et `audioChannels`, tirés de
la première piste vidéo et de la piste audio par défaut. Pour toute autre personne le
jeton est émis sans cette permission et ces champs restent vides : un
module montré à tout le monde ne doit pas compter dessus, leur place est
l'emplacement `admin.nav`.

Sous la même règle une série, qui n'a pas de fichier à elle, porte `series` :
`folder`, le dossier le plus profond qui contient tous les fichiers de ses
épisodes, `seasons` et `episodes`, qui ne comptent que ceux qui ont un
fichier, et `size`, les octets de tous ces fichiers (une chaîne). Il est
absent pour une série sans aucun fichier d'épisode. Deux entrées de la même
série, rangées dans deux dossiers, se distinguent ainsi.


`poster` renvoie une URL `data:` parce que la politique du cadre interdit de
charger une image depuis le serveur directement ; utilisez-la comme source
d'un `<img>` ou comme texture.

### `evey.media.gaps()` (permission `media.gaps`) { #eveymediagaps-permission-mediagaps }

Ce qui manque aux bibliothèques, calculé par Evey : les épisodes déjà
diffusés des séries présentes qui n'y sont pas, et les films déjà sortis des
sagas entamées. Evey apprend ce que contient une série ou une saga auprès de
TMDB lui-même, à son rythme (une réponse stockée est renouvelée au bout d'une
semaine) ; un plugin n'appelle jamais TMDB, il lit le résultat.

```js
const { series, sagas } = await evey.media.gaps();
// series: [{ seriesId, title, year, tmdbId, imdbId, fromCatalog, seasons: [{ season,
//   whole, episodes: [{ episode, title, airDate }] }] }]
// sagas: [{ collectionId, name, tmdbId, owned,
//   missing: [{ title, releaseDate, posterUrl, tmdbId, requestStatus }] }]
```

Seul ce qui est sorti compte : un épisode ou un film sans date, ou daté après
aujourd'hui, ne manque pas encore, et les spéciaux (saison 0) sont écartés.
Une série que TMDB ne connaît pas est listée d'après les trous de sa propre
numérotation (`fromCatalog` faux) : épisodes manquants sous le plus haut
présent, saisons manquantes sous la plus haute présente (`whole`, sans liste
d'épisodes). Sur la session d'un administrateur seulement, comme `media.files`.

`tmdbId` (une série, une saga, chaque film manquant) et `imdbId` (une série)
sont les identifiants publics de catalogue, `0` ou vides si inconnus, pour
qu'un constat puisse renvoyer vers sa page TMDB ou IMDb.

`requestStatus`, sur chaque film manquant, dit si une demande de média
ouverte le réclame : `none`, `pending` (en attente de la réponse de
l'administrateur, ou remise à plus tard) ou `approved`. Seul le statut est
donné, jamais qui a demandé.

### `evey.media.catalogPoster(url)` (permission `media.gaps`, emplacement `admin.nav` seulement) { #eveymediacatalogposterurl-permission-mediagaps-slot-adminnav-only }

L'affiche d'un film qui n'est pas dans la bibliothèque, sous forme d'URL
`data:`. Un film manquant de `evey.media.gaps()` porte un `posterUrl` sur
l'hôte d'images du catalogue, que la politique du cadre ne lui laisse pas
charger ; la page hôte va le chercher à sa place.

```js
const src = await evey.media.catalogPoster(film.posterUrl);
```

Une seule forme d'URL est acceptée :
`https://image.tmdb.org/t/p/<size>/<file>`, où la taille vaut `original` ou
`w` suivi de chiffres, et où le fichier est un seul nom fait de lettres, de
chiffres, de `_` et de `-`, terminé par `.jpg`, `.jpeg`, `.png` ou `.webp`.
Aucun autre hôte, aucun port, aucun identifiant, aucune requête, aucun
fragment, aucun chemin plus long. Evey ne va pas chercher la chaîne reçue : il
reconstruit l'URL à partir du nom de fichier, toujours à la taille de 342 px,
et la demande sans cookie ni référent, sans suivre de redirection. La réponse
doit être une image de 2 Mo au plus.

La promesse est rejetée avec `no poster` quand l'hôte d'images n'en a pas,
avec une erreur d'usage pour toute autre URL, et avec `method not permitted`
partout ailleurs que sur une page `admin.nav` d'un plugin qui a reçu
`media.gaps`, dans le navigateur.

### `evey.media.trash(ids)` (permission `media.trash`, emplacement `admin.nav` seulement) { #eveymediatrashids }

Demande à Evey de mettre des fichiers à la corbeille de leur bibliothèque. Le
plugin ne fait que demander : Evey affiche sa propre confirmation, construite
à partir de sa propre fiche de chaque élément (titre, année, chemin, taille,
qualité), jamais de ce que le plugin a envoyé, et rien ne bouge tant que
l'administrateur n'a pas dit oui.

```js
const res = await evey.media.trash([id1, id2]);
// { trashed: [{ id, trashedPath, pending }], failed: [{ id, message }] }
```

Sur un oui, chaque fichier part, avec ses sous-titres et son `.nfo`, dans
`.evey-trash` à la racine de sa bibliothèque, sous le même chemin relatif, et
l'élément quitte Evey. Rien n'est effacé du disque : l'administrateur vide ce
dossier, et un fichier remis à sa place revient au scan suivant. Un film ou un
épisode seulement : une série est un dossier. La promesse est rejetée avec
`cancelled` quand l'administrateur dit non, et avec `method not permitted`
ailleurs que sur une page `admin.nav` d'un plugin qui a `media.trash`, dans le
navigateur (les apps téléphone et TV ne la proposent pas encore). Un refus par
fichier (montage en lecture seule, fichier déjà parti) revient dans `failed`.
`pending` vaut vrai quand le fichier est copié en arrière-plan vers un dossier
corbeille situé sur un autre disque : l'élément reste dans `evey.media.list`
jusqu'à ce que la copie soit complète, et les administrateurs reçoivent une
notification dans tous les cas.

Un second argument dit pourquoi, pour la liste de la corbeille :

```js
await evey.media.trash([id1, id2], {
  reason: "duplicate",       // "duplicate" | "duplicate_episode" | "manual"
  kept: { [id1]: keptId },   // id1 goes, keptId is the copy that stays
});
```

`reason` et `kept` sont enregistrés avec chaque fichier mis à la corbeille et
reviennent dans `evey.media.trashed()` sous `reason` et `keptPath`. Ils ne
changent rien à ce que montre la confirmation, qui reste la fiche propre à
Evey. `reason` est l'une des trois valeurs ; chaque clé de `kept` est un
identifiant de l'appel, et sa valeur l'identifiant d'un autre média, la
copie qui a été gardée. Tout le reste est refusé avant la confirmation.
`trash(ids)` seul fonctionne comme avant.

`evey.media.restore(paths)` l'annule, sous la même règle : à partir des
valeurs `trashedPath`, Evey remet chaque fichier et ses sous-titres à leur
place et scanne la bibliothèque, si bien que le titre revient, comme une
nouvelle entrée reconnue à nouveau d'après son nom (l'état de lecture de
l'ancienne entrée n'est pas restauré). La promesse donne `{ restored: [{
trashedPath, restoredPath }], failed: [...] }` ; Evey refuse tout chemin hors
d'une corbeille de bibliothèque, et une place reprise entre-temps. Pas de
confirmation : rien n'est détruit.

Un appel prend de 1 à 200 identifiants pour `trash` et de 1 à 200 chemins
pour `restore` ; une liste plus longue est refusée en entier, un plugin
l'envoie donc en plusieurs appels. Une seule confirmation est ouverte à la
fois : un appel fait pendant qu'une autre est ouverte est rejeté.

Une liste coûte deux requêtes quelle que soit sa longueur : Evey lit tous les
éléments en un appel (`POST /api/v1/admin/media/trash/preview`) et, sur un
oui, les déplace en un autre (`POST /api/v1/admin/media/trash`), un fichier
après l'autre côté serveur. Une restauration tient aussi en un appel
(`POST /api/v1/admin/media/trash/restore-batch`), suivi d'une analyse par
bibliothèque qui a récupéré un fichier. Un élément qui ne peut pas aller à la
corbeille (il n'est plus dans la bibliothèque, c'est un dossier, son fichier
est hors des dossiers de sa bibliothèque) est affiché grisé avec la raison et
revient dans `failed` ; si aucun ne peut y aller, la promesse est rejetée
sans confirmation.

Chaque confirmation nomme le plugin qui demande, tel qu'Evey le liste. Son
bouton de confirmation s'active environ une seconde après l'ouverture, et
après un `cancelled` le même plugin ne peut pas rouvrir de confirmation
pendant deux secondes : un appel fait à ce moment est rejeté avec
`a confirmation was just refused`. Si l'administrateur quitte la page pendant
qu'une action confirmée s'exécute, l'action se termine et la promesse est
tout de même résolue avec son vrai résultat.

### `evey.media.trashed()` (permission `media.trash`, emplacement `admin.nav` seulement) { #eveymediatrashed-permission-mediatrash-slot-adminnav-only }

Liste ce que contiennent maintenant les dossiers corbeille de toutes les
bibliothèques, les plus gros d'abord. Une lecture, sans confirmation, sous la
même règle que `evey.media.trash`.

```js
const { items, totalSize } = await evey.media.trashed();
// items: [{ trashedPath, originalPath, libraryId, libraryName,
//           size, companions, companionsSize, trashedAt,
//           title, year, itemType, seriesTitle, season, episode,
//           reason, keptPath, trashedBy, pluginId, hasPoster,
//           tmdbId, imdbId }]
```

`trashedPath` est ce que prennent `restore` et `purge`, `originalPath`
l'endroit où était le fichier. `size` est le fichier seul, en octets ;
`companions` compte les sous-titres et le `.nfo` qui le suivent et
`companionsSize` leurs octets ; `totalSize` additionne tout ce qui est listé.
`trashedAt` est le moment où le fichier est entré dans la corbeille
(RFC 3339), pour autant que le disque le dise. Un fichier encore en cours de
copie vers un dossier corbeille sur un autre disque n'est listé qu'une fois
la copie entière.

Chaque élément porte aussi ce qu'Evey a enregistré quand le fichier a été
mis à la corbeille : `title` et `year` ; `itemType`, `movie` ou `episode` ;
pour un épisode `seriesTitle`, `season` et `episode` ; `reason`, tel que
l'appel l'a donné ; `keptPath`, l'emplacement de la copie gardée à sa place ;
`trashedBy`, qui l'a mis à la corbeille, et `pluginId`, le plugin qui l'a
demandé ; `tmdbId` et `imdbId` ; et `hasPoster`, qui dit si
`evey.media.trashedPoster` a une image pour lui. Un champ qu'Evey n'a pas
enregistré est vide ou vaut `0` : un fichier déposé à la main dans le dossier
n'en a aucun.

### `evey.media.trashedPoster(trashedPath)` (permission `media.trash`, emplacement `admin.nav` seulement) { #eveymediatrashedpostertrashedpath-permission-mediatrash-slot-adminnav-only }

L'affiche d'un fichier de la corbeille, sous forme d'URL `data:`, pour un
élément dont `hasPoster` est vrai : l'élément a quitté la bibliothèque, donc
`evey.media.poster` ne le connaît plus.

```js
const src = await evey.media.trashedPoster(item.trashedPath);
```

Une lecture, sans confirmation, sous la même règle que `evey.media.trash`. La
promesse est rejetée avec `no poster` quand Evey n'en a gardé aucune.

### `evey.media.purge(paths)` (permission `media.trash`, emplacement `admin.nav` seulement) { #eveymediapurgepaths-permission-mediatrash-slot-adminnav-only }

Demande à Evey d'effacer définitivement du disque des fichiers de la
corbeille : de 1 à 500 valeurs `trashedPath`, ou `{ all: true }` pour tout
ce que contient la corbeille.

```js
const res = await evey.media.purge([trashedPath1, trashedPath2]);
const all = await evey.media.purge({ all: true });
// { purged: [trashedPath], freedBytes, failed: [{ trashedPath, message }] }
```

Le plugin ne fait que demander. Evey relit la corbeille à ce moment-là et
affiche sa propre confirmation à partir de cette liste, jamais de ce que le
plugin a envoyé : le nombre de fichiers, l'espace libéré, le chemin d'origine,
la taille et la bibliothèque de chaque fichier, et le fait que la suppression
est irréversible. Un chemin qu'Evey ne trouve plus dans la corbeille est
écarté avant de demander ; s'il n'en reste aucun, ou si la corbeille est vide,
la promesse est rejetée sans confirmation. Sur un oui, Evey efface exactement
les fichiers qu'il a comptés, chacun avec ses sous-titres et son `.nfo` : un
fichier mis à la corbeille pendant que la confirmation était ouverte reste.
La promesse est rejetée avec `cancelled` sur un non, et avec
`method not permitted` sous la même règle que `evey.media.trash`. Un fichier
qui n'a pas pu être effacé revient dans `failed`.

La confirmation liste les fichiers, les 500 premiers quand il y en a plus, et
les compte toujours tous : son titre, son total et son bouton donnent le
nombre complet, et un oui efface chaque fichier compté, listé ou non.

### `evey.media.mergeSeries(pair)` (permission `media.merge`, emplacement `admin.nav` seulement) { #eveymediamergeseriespair-permission-mediamerge-slot-adminnav-only }

Demande à Evey de fusionner deux entrées d'une même série rangées dans la
même bibliothèque. `pair` vaut `{ from, into }` : les fichiers d'épisodes de
`from` sont déplacés dans le dossier de `into`, et `from` quitte la
bibliothèque une fois vide. Les deux sont des identifiants de série, tels que
`evey.media.list()` les donne.

```js
const res = await evey.media.mergeSeries({ from: duplicateId, into: keptId });
// { moved:   [{ episodeId, season, episode, fromPath, toPath }],
//   skipped: [{ episodeId, season, episode, fromPath, state }],
//   failed:  [{ episodeId, fromPath, message }],
//   sourceRemoved, rescan? }
```

Le plugin ne fait que demander, et ne nomme rien d'autre que les deux
identifiants. Evey calcule la fusion lui-même et affiche sa propre
confirmation à partir de ce calcul, jamais de ce que le plugin a envoyé :
l'entrée qui est vidée et celle qui reçoit, chacune avec son titre, son année
et son dossier ; chaque fichier qui sera déplacé, avec sa destination, sa
taille et le nombre de sous-titres et de `.nfo` qui le suivent ; les épisodes
qui resteront où ils sont, chacun avec la raison ; et le fait que les
fichiers sont déplacés sur le disque et que l'entrée vidée quitte la
bibliothèque. Sur un oui, Evey déplace les fichiers et chaque épisode déplacé
rejoint `into` avec son historique de lecture. Aucun fichier n'est supprimé.

`moved` liste les épisodes dont le fichier a été déplacé. `skipped` liste
ceux qui sont restés dans le dossier de `from`, avec le `state` qui a retenu
chacun : `conflict_episode` (`into` a déjà cette saison et cet épisode),
`conflict_path` (un fichier occupe la place à l'arrivée), `no_file`
(l'épisode n'a pas de fichier) ou `outside_library` (son fichier est en
dehors des dossiers de la bibliothèque). `failed` liste les fichiers qu'Evey
n'a pas pu déplacer. `sourceRemoved` est vrai quand `from` ne contenait plus
rien et a quitté la bibliothèque ; l'entrée reste quand un épisode a été
laissé de côté ou a échoué.

Deux autres états peuvent retenir un épisode : `unreadable_name` (Evey ne
peut pas réécrire le nom du fichier pour qu'il corresponde à `into`) et
`missing_file` (le catalogue d'Evey liste un fichier qui n'est plus sur le
disque). Quand un épisode porte `missing_file`, la confirmation dit que le
catalogue n'est plus à jour pour ces fichiers et propose à l'administrateur
une analyse de la bibliothèque à côté de ses autres boutons. Si
l'administrateur lance l'analyse, rien n'est fusionné et la promesse est
résolue avec `rescan: true`, rien dans `moved` et les épisodes qui seraient
restés dans `skipped` : redemandez une fois l'analyse terminée. `rescan` est
absent de toute autre réponse. Quand chaque épisode reste parce que `into`
l'a déjà, la confirmation indique à l'administrateur de mettre à la corbeille
la copie dont il ne veut pas, depuis la page qui a fait la demande.

Certaines paires ne peuvent pas être fusionnées du tout. La confirmation dit
alors seulement pourquoi, ne propose rien à confirmer, et une fois que
l'administrateur l'a fermée la promesse est rejetée avec
`media.mergeSeries refused: <state>`, où l'état vaut `not_found` (une entrée
n'est plus dans la bibliothèque), `not_series`, `same_entry`,
`different_library`, `different_series` ou `no_folder` (Evey n'a trouvé aucun
dossier de série sur le disque). Quand la paire peut être fusionnée mais que
chaque épisode resterait, la confirmation liste les raisons, et la fermer
résout la promesse avec tout dans `skipped` et rien de déplacé.

La promesse est rejetée avec `cancelled` sur un non, et avec
`method not permitted` partout ailleurs que sur une page `admin.nav` d'un
plugin qui a reçu `media.merge`, dans le navigateur. `from` et `into` doivent
être deux identifiants différents et non vides, sinon l'appel est rejeté
avant toute demande. Quand Evey ne parvient pas à calculer la fusion, la
promesse est rejetée avec le message du serveur ; quand la fusion elle-même
échoue en bloc, la confirmation le dit à l'administrateur et la promesse est
ensuite rejetée avec le même message. Elle partage la confirmation unique de
`evey.media.trash` : un appel fait pendant qu'une confirmation est ouverte
est rejeté.

### `evey.media.request(items)` (permission `media.request`, emplacement `admin.nav` seulement) { #eveymediarequestitems-permission-mediarequest-slot-adminnav-only }

Demande à Evey de réclamer des films qui manquent aux bibliothèques, pour que
les [automatisations](../administration/automations.md) de l'administrateur
les envoient à l'outil qui récupère les films. Des films seulement, chacun
nommé par son identifiant TMDB tel que `evey.media.gaps()` le donne :

```js
const res = await evey.media.request([
  { type: "movie", tmdbId: 603 },
  { type: "movie", tmdbId: 604 },
]);
// { requested: [{ type, tmdbId, requestId }],
//   skipped:   [{ type, tmdbId, reason }],
//   failed:    [{ type, tmdbId, message }],
//   automations }
```

Le plugin ne fait que demander. Evey résout lui-même chaque identifiant
(titre, année, affiche, depuis ce qu'il a enregistré de la saga, sinon depuis
TMDB) et affiche sa propre confirmation à partir de cela, jamais de ce que le
plugin a envoyé : les films qu'il va demander et, grisés, ceux qu'il laissera
de côté avec la raison. Sur un oui, Evey crée une demande de média par film,
déjà approuvée, au nom de l'administrateur, et chaque automatisation sur
`media.request.approved` qui correspond aux films la reçoit. Evey ne
télécharge rien lui-même.

`skipped` liste les films laissés de côté et pourquoi : `already_requested`
(une demande ouverte existe, quel qu'en soit l'auteur), `in_library` (les
bibliothèques ont déjà le film) ou `unknown` (Evey n'a pas pu résoudre
l'identifiant). `failed` liste les films dont la demande n'a pas pu être
enregistrée. `automations` est le nombre d'automatisations actives qui
reçoivent une demande de film approuvée : à `0`, la confirmation prévient que
les demandes seront approuvées mais que rien ne les transmettra, et
l'administrateur peut tout de même dire oui.

Un appel prend de 1 à 50 éléments ; une liste plus longue est refusée en
entier, et un film nommé deux fois compte une fois. Une série (`type: "tv"`)
est refusée avec `series are not supported yet` : une demande ne nomme pas de
saisons. La promesse est rejetée avec `cancelled` sur un non, et avec
`method not permitted` partout ailleurs que sur une page `admin.nav` d'un
plugin ayant `media.request`, dans le navigateur. Quand aucun film de l'appel
ne peut être demandé, la confirmation ne liste que les raisons, et la fermer
résout la promesse avec tout dans `skipped`. Elle partage l'unique
confirmation de `evey.media.trash` : un appel fait pendant qu'une est ouverte
est rejeté.

Un film porte `lookup_failed`, dans la confirmation et dans `skipped`, quand
Evey ne l'a pas dans son catalogue enregistré et que TMDB n'a pas répondu :
contrairement à `unknown`, redemander plus tard peut fonctionner. Dans
`requested`, `requestId` peut être l'identifiant d'une demande antérieure de
l'administrateur qu'Evey a rouverte, pour un film arrivé puis reparti de la
bibliothèque.

### `evey.assets.read(path)` { #eveyassetsreadpath }

Lit l'un des fichiers `web_root` du plugin lui-même, par chemin relatif, en
URL `data:` : un fichier écrit par le backend à l'exécution devient utilisable
dans le cadre sans question d'origine croisée. Seules les ressources du
plugin sont accessibles.

### `evey.config.save(values)` (emplacement `admin.plugin.config` uniquement) { #eveyconfigsavevalues }

Écrit la configuration serveur du plugin, les valeurs qu'un administrateur
renseigne selon `config_schema`. Les clés données sont fusionnées dans la
configuration enregistrée, les autres clés restent telles quelles, et le
serveur valide le résultat par rapport au schéma exactement comme pour le
formulaire généré. Les valeurs sont des chaînes, comme dans le formulaire. La
promesse est résolue avec `{ values }`, la configuration telle qu'enregistrée
(champs secrets masqués), et rejetée avec le message du serveur quand une
valeur est refusée. Partout ailleurs que dans `admin.plugin.config`, l'appel
est rejeté.

```js
await evey.config.save({ city: "Brest", lat: "48.39", lon: "-4.49" });
```

Les valeurs actuelles arrivent dans `onInit` sous le nom `config`, comme dans
chaque emplacement.

### Sur une télévision { #on-a-television }

L'application télévision exécute le module dans une WebView, et quelques
comportements habituels du navigateur n'y sont plus valables :

- **Ne dimensionnez pas le widget d'après sa propre fenêtre.** Dans la WebView,
  `window.innerHeight` est l'emplacement que l'hôte vient de vous accorder.
  Partez de `data.viewportHeight` ou de `data.suggestedHeight`.
- **Ni focus, ni pointeur.** Le widget ne reçoit jamais le focus de la
  télécommande et il n'y a pas de survol ; tout ce qui est interactif
  appartient aux surfaces web et mobile.
- **Éloignez le texte des bords.** Les télévisions rognent l'image : laissez
  environ 5 % de la largeur et de la hauteur libres de chaque côté.
- **Testez le WebGL sur un vrai boîtier.** Un shader tourne sur le GPU et le
  pilote du boîtier, pas sur ceux de votre bureau ; gardez les coordonnées de
  bruit bornées. [eveyproject/evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) est le widget de référence pour
  tout ce qui précède.

## Emplacements { #slots }

| Emplacement | Où il apparaît |
|---|---|
| `home.section` | Une section de contenu sur la page d'accueil |
| `home.hero` | La zone de bannière de la page d'accueil |
| `library.sidebar` | Un panneau latéral dans les vues de bibliothèque |
| `media.detail.sidebar` | Un panneau latéral sur une fiche média |
| `player.overlay` | Une surcouche sur le lecteur vidéo |
| `settings.user.appearance` | La section apparence des paramètres utilisateur |
| `sidebar.bottom` | Le bas de la barre de navigation principale |
| `admin.nav` | Une entrée du menu d'administration, qui ouvre la page du plugin |
| `admin.plugin.config` | Le panneau de configuration propre au plugin, dans sa carte de l'écran d'administration des plugins |

`admin.nav` et `admin.plugin.config` sont les seuls emplacements de la zone
d'administration. Aucun n'injecte rien dans les écrans d'administration
existants : `admin.nav` ajoute une entrée de menu qui ouvre la page du plugin
dans le même cadre isolé, sur une route réservée aux administrateurs ;
`admin.plugin.config` prend la place du formulaire généré à partir de
`config_schema`, dans la carte du plugin lui-même, pour une valeur qu'un champ
simple ne sait pas bien choisir (une ville parmi des homonymes, par exemple).
Demander l'un ou l'autre apparaît dans la différence soumise au consentement.
Tout autre emplacement `admin.*`, `login.*`, `setup.*` et
`profile.security.*` est refusé à l'installation.

## Capacités { #capabilities }

Une capacité déclare le rôle que le plugin dit remplir : `metadata.provider`,
`request.fulfiller`, `media.read`, `media.write`, `webhook.receiver` ou
`notification.sender`. L'installateur vérifie le nom, l'administrateur voit
la liste dans l'aperçu et tout ajout à la mise à jour, et le Tableau de bord
sécurité l'enregistre. Le serveur oriente les appels selon deux d'entre
elles : un `metadata.provider` reçoit les
[requêtes de métadonnées](#metadata-requests) et peut appeler
`UpdateMetadata` ; un `request.fulfiller` désigné par l'administrateur reçoit
les [demandes de médias](#media-requests) validées et peut appeler
`UpdateRequestStatus`. Les autres n'orientent rien aujourd'hui ; un
`webhook.receiver` ne reçoit aucune requête entrante. Ce qu'un plugin peut
réellement faire est décidé par ses **permissions**.

## Permissions de l'interface { #permissions-of-the-interface }

`public` et `prefs` se déclarent sous `permissions` comme les autres. Elles
n'accordent rien au processus backend ; elles donnent accès à `evey.media.*` et
`evey.prefs.*` dans le cadre. Le cadre ne détient jamais de jeton : l'hôte
émet un jeton de cinq minutes limité à (plugin, utilisateur) et relaie les
appels, et le serveur refuse par défaut toute méthode que les portées du
jeton ne nomment pas
([ADR-0012](https://github.com/eveyproject/evey/blob/master/docs/adr/0012-plugin-token-deny-by-default.md)).

!!! note "Ce qu'un plugin ne peut jamais demander"
    `admin.*`, `auth.*`, `system.*`, `user.write` et `library.write` sont
    interdits : un manifeste qui les nomme est refusé, un jeton ne peut
    jamais les porter, et les méthodes d'administration refusent un jeton de
    plugin quelles que soient ses portées.

## Exemples { #examples }

`examples/plugins/` contient des plugins fonctionnels au format de manifeste
courant : des bases en Node.js et en Python (`nodejs-example`,
`python-example`), un fournisseur de métadonnées (`metadata-example`), un
récepteur de webhooks (`webhook-receiver`), le stockage de données avec les
permissions `public` et `prefs` et l'emplacement `admin.nav` (`data-demo`) et
un exemple de chaque type de champ de `config_schema`, avec une page
`admin.nav` (`config-demo`). `make plugin-zips` les empaquette tous. Les
plugins et thèmes du projet - le widget météo, CShell, Dark Blue et les
autres - vivent chacun dans leur propre dépôt sous [eveyproject](https://github.com/eveyproject).

<!-- sources
manifest fields, validation: internal/domain/plugin/model.go - PluginManifest, Validate, validateWebRoot, validateSrcUnderWebRoot, IsSecretConfigField ; display_name.go - DisplayName ; internal/adapters/driven/pluginrunner/manifest.go - Parse, validateManifest, validateExternalFetch ; capabilities.go - KnownCapabilities, KnownPermissions
runtimes: internal/adapters/driven/pluginrunner/runtime_availability.go - CheckEntrypoint ; launchers: runner_start.go - resolveCommand ; launcher_resolve.go - lookupLauncher
config field types: frontend/apps/web/src/features/admin/PluginCard.tsx ; examples/plugins/config-demo/plugin.yaml
secrets masked: internal/adapters/driving/grpcapi/admin_plugin.go (SecretMask)
env vars, Initialize call: internal/adapters/driven/pluginrunner/runner_start.go ; ipc_client.go - Initialize, Shutdown, HealthCheck, OnEvent, Ask ; runner_control.go - SendEvent (no caller), Ask
api version: internal/adapters/driving/pluginhost/compat/compat.go - Notification, Answer, EmitPayload, MediaItem, MediaStream ; json.go - DecodeObject, MaxBytes ; proto/plugin/v1/plugin_api.proto - EventNotification, EventResponse, MetadataResult, HistoryUsersResult, HistoryExportResult ; internal/domain/plugin/api_usage.go ; internal/adapters/driving/grpcapi/admin_plugin.go (deprecated_api) ; frontend/apps/web/src/features/admin/PluginCard.tsx (Deprecated API badge)
import matching: internal/app/historyimport
import extras, playlists, parental, libraries: internal/app/historyimport/extras.go - previewExtras, resolveSourceLibraries, gatherExtras, lockExtras, writeExtras, maxPlaylistItems ; ingest.go - IngestBatch, ingestPlaylists, foldRating, maxPlaylistsPerUser ; internal/adapters/driving/pluginhost/import.go - MaxPlaylistsPerCall, MaxPlaylistItems ; compat/compat.go - maxHistoryUserTags ; internal/adapters/driven/postgres/history_import_extras.go
metadata requests: internal/app/plugin/metadata_source.go - MetadataRequestEvent, metadataAskTimeout, metadataRequestPayload, parseMetadataAnswer, maxAnswerField, normalizeLocale ; internal/app/metadata/enricher.go - enrichPluginTexts, takesPluginTexts ; internal/app/plugin/metadata_source_test.go
peer auth, rate limit: internal/adapters/driving/pluginhost/host_server.go - makePluginAuthInterceptor, pluginRPCRatePerMin ; peer_creds.go
host RPCs and permissions: internal/adapters/driving/grpcapi/plugin_interceptor.go ; fetch_lan.go - FetchLan (maxLanBodyBytes, methodOverrideHeaders) ; domain/plugin/lan_routes.go - lan_routes (ParseLanRoute, LanRouteAllowed) ; request_status.go - UpdateRequestStatus ; app/mediarequest/fulfiller.go - request.fulfill (FulfillEvent, fulfillAskTimeout, fulfillGiveUp, PlainText) ; import.go - ImportWatchHistory ; pluginhost/host_server.go - Log, GetConfig, SetConfig (maxConfigKeys, maxConfigKeyLen, maxConfigValueLen), EmitEvent (pluginEmittedEvent.EventName), GetMediaItem, GetMediaStreams, ListMediaItems, mediaItemToProto, UpdateMetadata (maxPluginTextField, normalizePluginLocale, library.CheckPluginTextQuota: MaxPluginTextLocalesPerItem, MaxPluginTextRows, MaxPluginTextBytes), GetUserPreferences (Unimplemented), UnimplementedHostServiceServer ; fetch.go - Fetch, maxFetchBytes, fetchTimeout
proto: proto/plugin/v1/plugin_api.proto - PluginService, HostService, InitRequest, FetchRequest, FetchResponse, MediaItem
frame policy: internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy ; frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc, ALLOWED_NAV_PREFIXES, SLOT_MAX_HEIGHT, clampSlotHeight, TOAST_MAX, TOAST_WINDOW_MS, TOAST_MAX_LENGTH ; frontend/packages/client/src/web/PluginIframe.tsx - MIN_SLOT_HEIGHT, suggestedSlotHeight ; frontend/packages/client/src/native/PluginWebView.tsx (surface)
bridge: frontend/packages/client/src/plugins/bridgeScript.ts - EveyBridge ; pluginRpc.ts - pluginRequestFor
slots: internal/domain/plugin/slots.go - AllowedSlots
token, deny by default: internal/app/plugin/token_service.go - PluginTokenTTL ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes, forbiddenPrefix ; docs/adr/0003-plugin-scoped-tokens.md ; docs/adr/0012-plugin-token-deny-by-default.md
examples: examples/plugins/* ; Makefile - plugin-zips
-->
