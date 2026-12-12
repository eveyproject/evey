---
source_sha: 5d567772fdacb82a9f45a4a00b4237ce5e76f99558e7cca5be7963566e9dc73b
reviewed: true
---
# Permissions et emplacements { #permissions-and-slots }

Pour les auteurs de plugins : ce qu'un manifeste peut déclarer, ce que
l'installateur vérifie, et les règles qui s'appliquent à un plugin pendant
son exécution. Le catalogue ci-dessous est la liste dans laquelle choisir ;
la façon dont le serveur confine un plugin, et ce que ce confinement ne peut
pas empêcher, est décrite dans
[Sandbox des plugins et modèle de menace](../SECURITY.md).

## Ce qui est vérifié à l'installation { #what-is-checked-at-install }

Un plugin est refusé à l'installation quand :

- sa source n'est ni un ZIP envoyé ni un lien `https://` : un chemin sur le
  serveur et un lien `http://` simple sont refusés (voir
  [D'où vient le paquet](../SECURITY.md#where-the-package-comes-from)) ;
- `kind` manque, ou ne vaut ni `plugin` ni `theme` ;
- un `kind: plugin` n'a pas de `language` ou d'`entrypoint`, ou un
  `kind: theme` les déclare, ou déclare des `permissions` ou des
  `capabilities` ;
- une permission ou une capacité est inconnue ;
- un module d'interface vise un emplacement hors de la
  [liste des emplacements](#slot-whitelist) ;
- une entrée de `external_fetch` enfreint les
  [règles d'accès externe](#external-fetch-rules), ou `network` est déclaré
  sans aucune entrée ;
- le ZIP enfreint les [limites d'extraction](../SECURITY.md#zip-extraction) ;
- l'analyse statique trouve un motif critique, ou un avertissement que
  l'installateur traite comme tel (désérialisation non sûre, obfuscation).
  Les binaires compilés, les archives embarquées et le code natif sont
  refusés sauf si le manifeste déclare `native-binary`.

Les commentaires sont retirés avant l'analyse : une ligne mise en commentaire
n'est pas signalée. Les catégories sont listées dans
[Sandbox des plugins et modèle de menace](../SECURITY.md#static-analysis).

Avant l'installation, l'administrateur voit les permissions et les capacités
déclarées, et ce que l'analyse a trouvé ; les emplacements, les hôtes et la
signature sont montrés à la mise à jour et dans le Tableau de bord sécurité. Rien de ce qu'un plugin
déclare n'est accordé en silence.

## Dans quelles conditions le plugin s'exécute { #what-the-plugin-runs-under }

Quoi que déclare le manifeste :

- le plugin voit son propre dossier, pas les données du serveur ;
- il n'a aucun accès direct au réseau : un plugin qui a la permission
  `network` atteint les hôtes de sa liste `external_fetch` par l'appel
  `Fetch` de l'hôte, et rien d'autre ; avec `network.lan`, il atteint aussi les
  serveurs du réseau de l'administrateur que l'administrateur lui a
  accordés, par `FetchLan` ;
- sans `subprocess`, il ne peut pas lancer de processus enfants (les threads
  fonctionnent) ;
- il tourne sous des limites de ressources que l'administrateur peut
  ajuster : 256 Mio de mémoire, 64 processus et threads, 100 Mio de disque
  pour son dossier, et une priorité processeur abaissée, par défaut.

La signature est facultative pendant le développement. Comment signer un
plugin, et la politique de signature qu'un serveur peut imposer :
[Écrire un plugin](dev-setup.md#7-sign-your-plugin).

## Catalogue des permissions { #permissions-catalog }

Une permission se déclare sous `permissions` ; toute autre valeur fait refuser
l'installation. Recevoir des webhooks (`webhook.receiver`) et fournir des
métadonnées (`metadata.provider`) sont des capacités, déclarées sous
`capabilities` : voir
[Référence de l'API des plugins](api-reference.md#capabilities).

| Permission | Ce qu'elle accorde |
|---|---|
| `network` | Le backend peut appeler `Fetch`. Doit être combinée avec une liste `external_fetch` non vide ; refusée à l'installation sans elle. Le processus lui-même n'a toujours aucun socket. |
| `network.lan` | Le backend peut appeler `FetchLan`, vers les serveurs du réseau de l'administrateur que l'administrateur accorde après l'installation, chacun une source avec son adresse et sa clé. Le manifeste ne nomme aucun hôte. Sans accès accordé, chaque appel est refusé. Voir les [règles des destinations du réseau local](#lan-destination-rules). Le manifeste doit lister dans `lan_routes` les appels que le plugin y fait. |
| `history.import` | Le backend peut appeler `ImportWatchHistory` et reçoit les événements `history.users` et `history.export`, uniquement pendant que l'administrateur prépare ou lance un import pour ce plugin. Voir [Import de l'historique de visionnage](api-reference.md#watch-history-import). |
| `subprocess` | Le backend peut créer des processus enfants. Sans elle, le filtre noyau du lanceur refuse `fork`, `vfork` et `clone` sans `CLONE_THREAD`, et la couche seccomp refuse `execve` pour les plugins interprétés. Les threads fonctionnent dans les deux cas. L'administrateur voit un avertissement dédié. |
| `native-binary` | Le paquet peut livrer des `.so`, `.dll`, `.exe`, `.wasm`, `.jar`, des archives embarquées ou du code natif que l'analyse ne sait pas lire. L'administrateur voit et doit accepter du code opaque. Obligatoire pour un plugin `go`. |
| `filesystem` | Intention déclarée de toucher au système de fichiers au-delà du dossier du plugin. Enregistrée et montrée à l'administrateur ; la sandbox n'accorde aucun accès hors du dossier du plugin, quoi qu'il soit déclaré. |
| `media.read` | `GetMediaItem` et `ListMediaItems` sur l'hôte : la fiche média complète. |
| `media.write` | `UpdateMetadata` sur l'hôte, pour un plugin qui déclare aussi la capacité `metadata.provider`. |
| `api.library` | Les mêmes appels de lecture des médias que `media.read`. |
| `api.user` | Place les identifiants de l'utilisateur et du profil qui regardent dans la requête d'une [interface native](native-ui.md#answer-the-request). Réservée aussi à `GetUserPreferences`, non servi aujourd'hui. |
| `api.metadata` | Le même appel `UpdateMetadata` que `media.write`, sous la même condition de capacité. |
| `notification.sender` | Réservée à `SendNotification`, non servi aujourd'hui. |
| `public` | L'interface peut lire une projection sûre des médias (identifiant, titre, type, année, résumé, affiche), jamais les chemins ni les flux. Voir [`evey.media.*`](api-reference.md#eveymedia-permission-public). |
| `media.files` | Ajoute le chemin et la taille du fichier de chaque média à ce que renvoie `public`. Le jeton ne la porte que si la personne qui regarde est administrateur ; pour toute autre personne elle est retirée à l'émission du jeton. Un chemin nomme les dossiers du serveur, l'administrateur la voit donc dans le consentement d'installation. |
| `media.gaps` | L'interface peut lire ce qui manque aux bibliothèques (épisodes diffusés des séries présentes, films sortis des sagas entamées), calculé par Evey d'après ce qu'il a stocké de TMDB. Jamais un appel à TMDB par le plugin. Le jeton ne la porte que si la personne qui regarde est administrateur. Sur sa page `admin.nav`, l'interface peut aussi demander à la page hôte l'affiche d'un film manquant : voir la note sur les affiches plus bas. |
| `media.trash` | Sur sa page `admin.nav`, l'interface peut demander à Evey de mettre des fichiers à la corbeille de la bibliothèque. Jamais une portée de jeton : la page hôte affiche la confirmation d'Evey, tirée des fiches d'Evey, et seul le oui de l'administrateur appelle l'endpoint admin, sur la session de l'administrateur. Les fichiers sont déplacés dans `.evey-trash`, et un appel en demande 200 au plus. Sur la même page, elle peut lister ce que contiennent les dossiers corbeille (chemins, tailles, noms des bibliothèques : session d'un administrateur seulement), remettre des fichiers à leur place, et demander à Evey d'effacer définitivement du disque des fichiers de la corbeille. Effacer n'est là encore qu'une demande : Evey lit lui-même la corbeille, affiche sa propre confirmation à partir de cette liste (nombre de fichiers, espace libéré, les fichiers, les 500 premiers quand il y en a plus, avec un décompte qui les couvre toujours tous, et le fait que c'est irréversible) et n'efface que ce que l'administrateur y a confirmé, et seulement dans une corbeille de bibliothèque. Le plugin n'efface jamais un fichier, ne choisit jamais ce que dit la confirmation, et ne peut pas y répondre. |
| `media.request` | Sur sa page `admin.nav`, l'interface peut demander à Evey de réclamer des films qui manquent aux bibliothèques. Elle ne fait que demander, et seulement là : jamais une portée de jeton, et refusé dans tout autre emplacement. Le plugin nomme les films par leur identifiant TMDB et rien d'autre ; la page hôte affiche la confirmation propre à Evey, construite à partir de la résolution de chaque identifiant par Evey (titre, année, affiche, les films laissés de côté et pourquoi), et seul le oui de l'administrateur à cet endroit crée les demandes, sur la session de l'administrateur, déjà approuvées en son nom. Les automatisations sur les demandes approuvées les envoient ensuite aux outils de l'administrateur : le plugin n'atteint jamais ces outils, ne choisit jamais ce que dit la confirmation et ne peut pas y répondre. Des films seulement, 50 par appel. Voir [`evey.media.request`](api-reference.md#eveymediarequestitems-permission-mediarequest-slot-adminnav-only). |
| `media.merge` | Sur sa page `admin.nav`, l'interface peut demander à Evey de fusionner deux entrées d'une même série : les fichiers d'épisodes de l'une sont déplacés dans le dossier de l'autre, et l'entrée vidée quitte la bibliothèque. Elle ne fait que demander, et seulement là : jamais une portée de jeton, et refusé dans tout autre emplacement. Le plugin nomme les deux entrées par leur identifiant et rien d'autre ; la page hôte affiche la confirmation propre à Evey, construite à partir de l'aperçu calculé par Evey (les deux entrées avec leur titre, leur année et leur dossier, chaque fichier qui sera déplacé et vers où, les épisodes qui restent et pourquoi), et seul le oui de l'administrateur à cet endroit déplace les fichiers, sur la session de l'administrateur. Les fichiers sont déplacés à l'intérieur d'une seule bibliothèque et aucun n'est supprimé. Le plugin ne déplace jamais un fichier, ne choisit jamais ce que dit la confirmation et ne peut pas y répondre. Voir [`evey.media.mergeSeries`](api-reference.md#eveymediamergeseriespair-permission-mediamerge-slot-adminnav-only). |
| `prefs` | L'interface peut lire et écrire les préférences de l'utilisateur courant dans l'espace propre du plugin. Voir [`evey.prefs.*`](api-reference.md#eveyprefs-permission-prefs). |
| `hardware.gpu` | Le processus reçoit le noeud de rendu DRM de l'hôte (le vrai `renderD1xx`, jamais un noeud carte). Une surface d'attaque sur le pilote noyau et une frontière de mémoire GPU partagée avec le transcodeur : un GPU bloqué peut figer le transcodage. Sans elle, les noeuds GPU sont entièrement exclus de la liste Landlock ; avec elle, le lanceur ajoute une règle `IOCTL_DEV` limitée à ce seul fichier (Landlock ABI 5 ou plus ; sur un noyau plus ancien, l'accès en lecture et écriture suffit déjà à soumettre des commandes). Le Tableau de bord sécurité affiche un avertissement critique une fois le plugin installé. Ne l'accordez qu'à un plugin que vous feriez tourner hors sandbox. |

**Les confirmations qu'un plugin demande.** `media.trash`, `media.request` et
`media.merge` aboutissent à une fenêtre qu'Evey dessine lui-même. Elle nomme le plugin qui
demande, par le nom sous lequel Evey le liste, jamais par une chaîne envoyée
par le plugin, et une seule est ouverte à la fois. Deux garde-fous empêchent
un plugin d'orienter la réponse. Le bouton de confirmation reste désactivé
environ une seconde après l'ouverture, pour qu'un clic que le plugin a fait
viser ailleurs ne puisse pas tomber dessus. Après un non, le même plugin ne
peut pas rouvrir de confirmation pendant deux secondes (l'appel est rejeté) :
il ne peut pas redemander sans cesse jusqu'à ce que l'administrateur cède.
Quitter la page, ou la faire passer à un autre plugin, ferme une fenêtre en
attente comme un non ; une action déjà confirmée va jusqu'au bout et le
plugin reçoit son vrai résultat.

**Les affiches que l'hôte va chercher pour un plugin.** Un cadre ne peut pas
charger une image depuis un autre hôte ; deux appels du pont font donc
chercher l'image par la page hôte, qui la remet sous forme d'URL `data:`.
`evey.media.trashedPoster` (permission `media.trash`) lit l'affiche qu'Evey a
gardée d'un fichier de la corbeille, depuis le serveur d'Evey, sur la session
de l'administrateur. `evey.media.catalogPoster` (permission `media.gaps`) est
le seul appel qui fait joindre un autre hôte par le navigateur de
l'administrateur ; il n'accepte donc qu'une forme d'URL et rien d'autre :
`https://image.tmdb.org/t/p/<size>/<file>`, un seul nom de fichier avec une
extension d'image. Evey ne va jamais chercher la chaîne envoyée par le
plugin : il reconstruit l'URL à partir du nom de fichier, à une taille qu'il
choisit, n'envoie ni cookie ni référent, ne suit aucune redirection, et
n'accepte qu'une image de taille bornée. Le nom de fichier est tout ce que le
plugin choisit. Il peut faire chercher par l'hôte un fichier d'affiche de ce
seul hôte d'images ; il ne peut pas lui faire appeler l'API d'Evey sur la
session de l'administrateur, joindre une machine du réseau local, ni joindre
un autre site. Ce qu'il reçoit en retour, c'est l'image, ou le fait qu'il n'y
en a pas.

## Règles d'accès externe { #external-fetch-rules }

Déclarées dans `external_fetch: [...]` et vérifiées à l'installation
(`validateExternalFetch`). Tout ou rien : une seule entrée invalide refuse
toute l'installation.

Une entrée est un **nom d'hôte**. Un préfixe de schéma et un chemin final sont
retirés à l'analyse ; seul le nom d'hôte est conservé. Les hôtes correspondent
exactement et un joker `*.example.com` est refusé à l'installation. Une entrée
sans port n'autorise que les ports 80 et 443 ; `host:port` n'autorise que ce port.

| Entrée | Valide | Raison |
|---|---|---|
| `api.tmdb.org` | Oui | Nom d'hôte exact, la forme normale |
| `https://api.tmdb.org` | Oui | Schéma et chemin retirés à l'analyse, nom d'hôte conservé |
| `api.example.com:8443` | Oui | Cet hôte sur le port 8443 seulement |
| `*.tmdb.org` | Non | Les jokers sont refusés à l'installation ; listez chaque hôte |
| `*` | Non | Un joker seul est refusé |
| `192.168.1.1`, `::1` | Non | Les adresses IP sont refusées, dans les deux familles |

À l'exécution, le courtier de l'hôte ajoute ses propres limites, que le
manifeste ne peut pas élargir : `http` et `https` seulement, `GET` et `HEAD`
seulement, l'hôte cible comparé à votre liste sans tenir compte de la casse,
le port cible comparé à l'entrée (80 ou 443 sans port déclaré), les adresses privées ou
réservées refusées après résolution DNS, un corps plafonné à 8 Mio et une
requête à 20 secondes. Les redirections sont revérifiées contre la liste,
la règle de port et la règle d'adresse.

La même liste d'hôtes est le `connect-src` du cadre du plugin, préfixée de
`https://` : un widget peut appeler ces hôtes directement, en `https`
seulement.

## Règles des destinations du réseau local { #lan-destination-rules }

`network.lan` permet à un plugin d'atteindre des serveurs du réseau de
l'administrateur, par exemple un Jellyfin ou un Plex sur `192.168.1.10`.
Chaque serveur accordé est une *source* du plugin, avec son identifiant, son
libellé, son adresse, sa clé et son type de serveur ; un plugin en a 16 au
plus. Le manifeste ne nomme aucun hôte : l'administrateur saisit l'adresse de
chaque serveur sur la page du plugin après l'installation, voit vers quoi elle se résout et,
en HTTPS, l'empreinte de la clé publique de son certificat, et confirme les
deux
([Donner à un plugin l'accès à un serveur de votre réseau](../plugins.md#give-a-plugin-access-to-a-server-of-your-network)).
Seule cette confirmation écrit l'accès accordé ; le plugin ne peut ni le lire
ni le modifier. Le plugin désigne la source de chaque requête par son
`source_id`, que l'hôte lui donne dans les événements `history.users` et
`history.export` ; un identifiant vide n'est accepté que si le plugin a
exactement une source.

Ce que le plugin peut y appeler est fixé par son manifeste. La clé que le
serveur ajoute ouvre en général tout l'outil (dans Radarr, elle supprime
aussi un film avec ses fichiers) : le manifeste liste donc dans `lan_routes`
chaque appel que fait le plugin, une méthode (`GET`, `HEAD` ou `POST`) et un
préfixe de chemin : `POST /api/v3/movie`, `GET /api/v3/rootfolder`.
L'administrateur lit la liste sur la page du plugin quand il accorde une
source, et une mise à jour qui ajoute une route attend un administrateur. Le
serveur refuse tout autre appel avant qu'il ne parte, y compris pour un
plugin qui ne fait que lire (un import depuis Jellyfin ou Plex) :

- la méthode doit être celle d'une route (une route `GET` couvre aussi
  `HEAD`), et le chemin doit être le préfixe de la route ou se trouver en
  dessous, segment par segment : `POST /api/v3/movie` couvre
  `/api/v3/movie/import`, jamais `/api/v3/movies` ;
- un chemin avec un segment `.` ou `..` (y compris suivi d'un paramètre `;` :
  `..;`, que les serveurs Java lisent comme `..`), un segment vide, un `/`,
  un `\` ou un `.` encodé en pourcent, ou les octets UTF-8 trop longs `%c0`
  et `%c1`, est refusé quelles que soient les routes : un serveur pourrait le
  lire comme un autre chemin ;
- les en-têtes de changement de méthode (`X-HTTP-Method-Override`,
  `X-HTTP-Method`, `X-Method-Override`) sont retirés, et un paramètre
  `_method` dans la requête est refusé : un `POST` déclaré ne peut pas
  devenir un `DELETE` sur un serveur qui les respecte.

Ce que le plugin fournit, et ce qu'il ne voit jamais :

- Le plugin fournit un **chemin**, qui commence par `/`, avec sa requête
  (`/Items?userId=...&limit=500`). Une URL complète, un chemin qui commence
  par `//`, une barre oblique inverse ou un caractère de contrôle est refusé.
  Le serveur construit l'URL à partir du schéma, de l'hôte, du port et du
  chemin de base accordés : exactement ceux-là, sans joker.
- Le **chemin de base** est le chemin sous lequel l'outil répond sur son
  hôte, saisi par l'administrateur après le port
  (`http://192.168.1.20:8264/radarr`) et vérifié à l'enregistrement de la
  source, avec les mêmes refus que le chemin d'un plugin (segments `.` et
  `..`, `..;`, segment vide, `/`, `\` et `.` encodés en `%`, `%c0`, `%c1`),
  sans requête, fragment, identifiants ni `@`. Le serveur le place devant le
  chemin du plugin et compare `lan_routes` au seul chemin du plugin, comme si
  les routes commençaient après lui : avec le chemin de base `/radarr`,
  `POST /api/v3/movie` atteint `/radarr/api/v3/movie` et ne couvre toujours
  jamais `/radarr/api/v3/moviefile`. Le plugin ne le lit jamais : aucune API
  ne le lui donne, une redirection sous ce chemin revient au plugin sans ce préfixe
  (`/radarr/login` se lit `/login`), et un chemin qui en sortirait (`/..`,
  `/%2e%2e`) est refusé. Ce que l'outil écrit dans le corps de ses propres
  réponses est renvoyé tel quel. Changer le chemin de base, comme l'adresse,
  redemande la clé.
- Le plugin ne voit jamais l'hôte, l'adresse ni la clé. L'administrateur
  saisit la clé et choisit comment le serveur l'ajoute : un en-tête ou un
  paramètre d'URL, sous le nom qu'il a choisi, avec la clé seule ou dans une
  valeur qu'il écrit autour (`MediaBrowser Token="{key}"` : `{key}` une seule
  fois, caractères imprimables uniquement, sans retour à la ligne, 256 au
  plus). Un en-tête ou un paramètre de même nom envoyé par le plugin est
  d'abord retiré. Les messages d'erreur renvoyés au plugin ne portent aucune
  URL, et la clé comme la valeur entière envoyée sont retirées des en-têtes
  de la réponse (un `Location` qui reprend la requête) et, quand elles font
  8 caractères ou plus, du corps.
- La clé est stockée chiffrée dans la base de données (voir
  [Secrets chiffrés au repos](../backups.md#secrets-encrypted-at-rest)) et
  déchiffrée seulement pour la requête à laquelle elle est ajoutée. Elle est liée à son plugin et à sa source : une clé scellée copiée sur une autre source ne s'ouvre pas. Le fichier
  de clé maîtresse se trouve dans le dossier `keys` du dossier de données,
  qu'aucun bac à sable de plugin ne peut lire.
- `X-Forwarded-*`, `Forwarded`, `X-Real-IP`, `Via` et l'en-tête dans lequel
  le serveur lit l'adresse du client sont retirés des en-têtes du plugin, sur
  `FetchLan` comme sur `Fetch`.

Ce que le serveur impose à chaque requête :

- `GET`, `HEAD` et `POST`, et seulement sur une route déclarée ; le corps d'un `POST` est plafonné à 1 Mio, et celui de la réponse est plafonné à 8 Mio (`truncated` le
  signale), la requête à 20 secondes, les en-têtes à 8 Kio, et un plugin a au
  plus 4 requêtes en cours, `Fetch` et `FetchLan` ensemble.
- Un 3xx est renvoyé au plugin tel quel, jamais suivi.
- Le serveur se connecte à l'adresse que l'administrateur a confirmée et à
  rien d'autre. Un nom est résolu à nouveau avant la connexion : quand il ne
  pointe plus vers l'adresse confirmée, la requête est refusée jusqu'à ce que
  l'administrateur confirme la nouvelle. Le nom d'un conteneur des réseaux
  Docker du serveur (comme `jellyfin`) fait exception : Docker répond à
  la résolution inverse de l'adresse de ce conteneur par son nom suivi du nom
  du réseau, celui qu'il donne aussi pour l'adresse du serveur, si bien que le
  serveur le
  reconnaît de nouveau à chaque requête et ne se connecte qu'à cette adresse,
  dans ces réseaux, et le port reste fixé. Tout autre nom sans point, un alias
  de réseau ou un nom auquel répond le résolveur en amont, est confirmé et
  figé comme n'importe quel nom. Un cas reste ouvert : un résolveur en amont
  de Docker qui répond à la résolution inverse d'une adresse libre de ces
  réseaux par le nom saisi suivi de ce même nom de réseau est pris pour un
  conteneur. Les adresses de
  bouclage, de lien local, non spécifiées et multicast, les adresses du
  serveur lui-même, les adresses de réseau et de diffusion des réseaux du
  serveur, et les services de métadonnées des clouds (`100.100.100.200`,
  `fd00:ec2::254`, les noms `metadata.google.internal`, `metadata` et
  `instance-data`) sont refusés dans tous les cas : à la vérification, à
  l'autorisation et à chaque connexion, y compris pour une adresse confirmée
  auparavant. Les automatisations refusent la même liste.
- En HTTPS, le certificat du serveur doit porter la clé publique dont
  l'administrateur a confirmé l'empreinte SHA-256. Sa chaîne et son nom ne
  sont pas vérifiés : un serveur d'un réseau domestique a un certificat
  auto-signé, ou un certificat pour un autre nom (Plex : `*.plex.direct`),
  donc c'est la clé épinglée qui sert de vérification. Ce contrôle ne peut pas
  être désactivé.
- Le HTTP simple est accepté : l'administrateur est averti que la clé et les
  données circulent en clair.

Révoquer une source la supprime avec sa clé, l'association de ses
utilisateurs pour l'import et son dernier rapport d'import. Toutes les sources
du plugin sont supprimées quand une mise à jour ajoute ou retire une
permission du plugin, et l'administrateur les accorde à nouveau. Sur une
instance de démonstration, `FetchLan` est toujours refusé.

| Cas | Code |
|---|---|
| Aucune destination accordée, l'accès a été révoqué, ou `source_id` ne désigne aucune des sources du plugin | `FAILED_PRECONDITION` |
| `source_id` vide alors que le plugin a plusieurs sources (« several sources: say which one ») | `FAILED_PRECONDITION` |
| Le nom ne se résout plus vers l'adresse que l'administrateur a confirmée | `FAILED_PRECONDITION` |
| Le certificat du serveur ne porte plus la clé épinglée | `FAILED_PRECONDITION` |
| Le plugin est désactivé, l'instance est une démonstration, l'adresse fait partie de celles qui sont toujours refusées, ou aucune route de `lan_routes` ne couvre l'appel | `PERMISSION_DENIED` |
| Un chemin qui n'en est pas un, une méthode autre que `GET`, `HEAD` ou `POST`, un corps sur un `GET` ou un `HEAD`, un corps de plus de 1 Mio, des en-têtes de plus de 8 Kio | `INVALID_ARGUMENT` |
| 4 requêtes déjà en cours pour le plugin | `RESOURCE_EXHAUSTED` |
| La requête a duré plus de 20 secondes | `DEADLINE_EXCEEDED` |
| Le serveur est injoignable | `UNAVAILABLE` |

## Liste des emplacements { #slot-whitelist }

Les plugins ne peuvent injecter des éléments d'interface que dans des emplacements
explicitement autorisés. Les chemins critiques en sont volontairement
absents.

| Emplacement | Authentification requise | Notes |
|---|---|---|
| `home.section` | Oui | Zone de contenu de la page d'accueil |
| `home.hero` | Oui | Zone de bannière |
| `library.sidebar` | Oui | Barre latérale des vues de bibliothèque |
| `media.detail.sidebar` | Oui | Barre latérale d'une fiche média |
| `player.overlay` | Oui | Surcouche du lecteur |
| `settings.user.appearance` | Oui | Section apparence des paramètres utilisateur |
| `sidebar.bottom` | Oui | Bas de la barre de navigation |
| `admin.nav` | Oui | Une entrée de menu dans le panneau d'administration qui ouvre la page isolée du plugin ; n'injecte rien dans les écrans d'administration existants |
| `admin.plugin.config` | Oui | Le panneau de configuration propre au plugin, à la place du formulaire généré, dans sa propre carte de l'écran d'administration des plugins |

**Jamais autorisés :** `admin.*` (sauf `admin.nav` et `admin.plugin.config`), `login.*`, `setup.*`,
`profile.security.*`. Ces chemins sont critiques pour l'authentification ou
les privilèges, et une injection à cet endroit est un vecteur d'élévation de
privilèges ou d'hameçonnage.

Le contenu de `admin.nav` est isolé comme tout autre emplacement : il
s'affiche dans un `<iframe sandbox="allow-scripts">` sans
`allow-same-origin`, dans une page dont la politique est
`default-src 'none'`. C'est du contenu tiers affiché dans la zone
d'administration, pas une capacité d'administration accordée au plugin. Il en va de même pour
`admin.plugin.config`, avec un appel de pont de plus dans cet emplacement :
`evey.config.save` écrit la configuration de ce plugin et rien d'autre, avec
la session de l'administrateur et validée par rapport au schéma comme le
formulaire généré. L'hôte ne le traite que dans cet emplacement.

Le pont limite ce qu'un cadre peut demander à la page : `evey.toast` au plus
3 messages par seconde, 200 caractères, sans HTML ; `evey.navigate` seulement
`/home`, `/library`, `/media`, `/player`, `/settings` et `/search` ;
`evey.openExternal` seulement des pages https de `themoviedb.org` et
`imdb.com`, dans un nouvel onglet, après un clic dans le cadre (web
seulement) ; `evey.resize` borné à 50-800 px. Le cadre ne détient aucun jeton : l'hôte
émet un jeton de cinq minutes limité à (plugin, utilisateur) pour les appels
`public` et `prefs`, et le serveur refuse par défaut toute méthode que ce
jeton ne nomme pas.

## Déroulement d'une mise à jour { #update-workflow }

1. L'administrateur envoie un nouveau ZIP. `PreviewPluginUpdate` lance
   l'analyse statique et la vérification de signature, et renvoie la
   différence de permissions, de capacités, d'emplacements et
   d'`external_fetch` et de `lan_routes` par rapport à la version installée.
2. Si la différence n'est pas vide, l'administrateur doit l'accepter
   avant que la mise à jour ne soit appliquée (`requires_ack = true` ; par la
   route d'envoi, `accept_permission_changes=true`).
3. L'empreinte du paquet est relevée à l'aperçu et vérifiée à l'application :
   le ZIP analysé est le ZIP installé.
4. Quand la différence ajoute ou retire une permission, la
   [destinations du réseau local](#lan-destination-rules) du plugin, s'il en a,
   sont révoquées à l'application : l'administrateur les accorde à nouveau.
5. La clé de signature est contrôlée pour la continuité : une mise à jour
   signée par une autre clé que la version installée, ou qui n'est plus
   signée, est refusée tant que l'administrateur n'a pas accepté le nouvel
   éditeur. Sous `EVEY_PLUGINS_COSIGN_POLICY=enforce`, une signature non
   fiable ou invalide à l'application bloque la mise à jour même si l'aperçu
   a réussi.

## Mises à jour automatiques { #automatic-updates }

Un plugin peut suivre le dépôt depuis lequel il a été installé
(`https://github.com/<owner>/<repo>`). Toutes les heures, le serveur lit la
dernière release par l'API de GitHub, télécharge son zip une seule fois, juge
ces octets et installe ces mêmes octets, par toute la chaîne d'installation
décrite plus haut.

- **Refusée** quand l'analyse statique refuse le code : une découverte
  critique, ou un avertissement que l'installation bloque elle-même
  (`deserialization`, `obfuscation`, `native_code` sans `native-binary`). Les
  administrateurs sont notifiés ; rien n'est installé.
- **Mise en attente d'un administrateur** quand la release demande une
  permission, une capacité, un emplacement ou un hôte `external_fetch` que la
  version installée n'a pas, porte un type d'avertissement d'analyse que la
  version installée n'avait pas, change le `kind` (thème et plugin) ou le `language`, est une pré-release, est signée par une autre clé ou ne l'est
  plus, ou quand la version installée n'est pas signée du tout, ou quand
  l'administrateur a coupé les mises à jour automatiques. Les administrateurs
  sont notifiés une fois par release.
- **Appliquée** sinon. La version doit être supérieure, le zip doit
  correspondre au sha256 que publie la release, la release doit être le même
  plugin (même `name`), et le zip doit venir des fichiers de release du dépôt
  lui-même.

C'est la signature qui rend cela sûr : l'analyse repère des motifs connus,
pas tout code malveillant, donc une release qui s'installe seule doit être
signée par la clé épinglée à l'installation du plugin. Quelqu'un qui prend le
contrôle du dépôt sans cette clé obtient une release en attente, pas une
release installée.

Trois autres garde-fous entourent cette règle :

- Le dépôt est suivi par son identifiant GitHub permanent, pas par son nom :
  un nom repris après un renommage ou une suppression n'atteint rien.
- L'installation ne se fait que sur le plugin tel qu'il a été jugé. Si un
  administrateur le désinstalle, le met à jour, change sa clé, le dépôt qu'il
  suit ou son interrupteur pendant qu'une release est jugée, rien n'est
  installé.
- Une installation depuis un lien de dépôt est épinglée aux octets que
  l'aperçu a montrés : l'aperçu renvoie le lien du zip de la release avec son
  sha256, et c'est lui que l'installation reçoit.

<!-- sources
manifest validation: internal/adapters/driven/pluginrunner/manifest.go - validateManifest, validateExternalFetch ; internal/domain/plugin/model.go - Validate ; capabilities.go - KnownPermissions, KnownCapabilities
escalated warnings, native-binary: internal/app/plugin/install.go - checkEscalatedWarnings, validateStagedPlugin
comments stripped before analysis: docs/SECURITY.md (Static analysis) ; internal/adapters/driven/pluginrunner/analyzer_normalize.go
subprocess, deny-fork, deny-inet, render-dev: cmd/evey-plugin-launcher/main.go ; i18n admin.plugins.subprocessWarning
resource defaults: internal/config/config.go - Plugins
permission per RPC: internal/adapters/driving/grpcapi/plugin_interceptor.go ; served or not: internal/adapters/driving/pluginhost/host_server.go
broker: internal/adapters/driving/pluginhost/fetch.go - Fetch, hostAllowed, maxFetchBytes, fetchTimeout
LAN routes: internal/domain/plugin/lan_routes.go - ParseLanRoute, LanRouteAllowed, checkLanRoutePath ; lan_routes_test.go ; pluginhost/fetch_lan_test.go - TestFetchLan_UndeclaredRoutesRefused ; fetch_lan.go - methodOverrideHeaders, maxLanBodyBytes ; internal/app/plugin/update.go - checkPermissionEscalation (lan_route:)
min_evey_version first: internal/domain/plugin/min_version.go - CheckMinEveyVersion ; pluginrunner/manifest.go - checkVersionFirst ; internal/app/plugin/min_version_chain_test.go
LAN destination: internal/adapters/driving/pluginhost/fetch_lan.go - FetchLan ; key sealed at rest: internal/app/plugin/lan_destination.go - Set, ResolveForFetch ; internal/pkg/ssrf/lan.go ; internal/domain/plugin/lan_destination.go ; internal/adapters/driven/postgres/migrations/000205_plugin_lan_destination_history_import.up.sql
frame connect-src: frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc ; internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy
slots: internal/domain/plugin/slots.go - AllowedSlots
bridge limits: frontend/packages/client/src/plugins/hostProtocol.ts ; token: internal/app/plugin/token_service.go - PluginTokenTTL ; docs/adr/0012-plugin-token-deny-by-default.md
update workflow: internal/app/plugin/update.go - ApplyUpdate ; internal/app/plugin/install.go - resolveExistingPlugin ; proto/evey/v1/admin_plugin.proto - PreviewPluginUpdate, ApplyPluginUpdate
automatic updates: internal/app/plugin/auto_update.go - updateFromRelease, newWarningCategories, checkUpdateExpectation ; update.go - KindChange, LanguageChange ; preview.go - ResolvedSource ; install.go - blockingWarning ; internal/adapters/driven/pluginrelease/github.go - Latest (asset prefix check) ; internal/domain/plugin/update.go - NormalizeRepoURL
-->
