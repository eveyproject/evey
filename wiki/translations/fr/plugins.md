---
source_sha: d1f18db41f6941dd9f26c328e9633edc572c69dc96f84fa9831c313b86c0ae1e
reviewed: true
---
# Plugins { #plugins }

Cette page s'adresse à l'administrateur : comment installer un plugin ou un
thème, ce que vous acceptez en le faisant, et ce que le serveur lui permet
de faire sur votre machine. Tout se passe dans **Administration → Plugins** ; les pages
destinées aux auteurs de plugins sont listées [à la fin](#writing-a-plugin).

Un plugin ajoute à Evey ce qu'il ne fait pas lui-même : une section sur la
page d'accueil, une surcouche dans le lecteur, une source de métadonnées, un
thème. Chaque plugin est un processus à part, qui communique avec le serveur par
un socket local, confiné par une sandbox et limité aux permissions que déclare
son manifeste. Son interface, quand il en a une, s'exécute dans un cadre isolé
de la page.

<div class="evey-shot-pair" markdown>

<figure class="evey-shot" markdown="span">
  ![L'accueil sans plugin](images/home-no-plugin.webp){ loading=lazy }
  <figcaption>Sans plugin.</figcaption>
</figure>

<figure class="evey-shot" markdown="span">
  ![L'accueil avec le plugin météo](images/home.webp){ loading=lazy }
  <figcaption>Avec le plugin météo d'exemple : une section en haut, affichée dans son propre cadre.</figcaption>
</figure>

</div>

## Plugins officiels { #official-plugins }

Le projet Evey publie les plugins et les thèmes ci-dessous, chacun dans son
propre dépôt. Pour en installer un, collez le lien de son dépôt dans l'onglet
**Depuis une URL** de **Installer un plugin** : le serveur prend la dernière
release, et le paquet suit ensuite ce dépôt pour ses mises à jour. Leurs
releases sont signées avec la clé du projet, qui est approuvée dès le départ.

| Nom | Type | Ce qu'il fait | Dépôt |
| --- | --- | --- | --- |
| Météo | Plugin | La météo locale sur la page d'accueil, devant un ciel qui lui correspond. | [evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) |
| Marquee | Plugin | Un mur d'affiches construit à partir de votre bibliothèque, avec une roulette pour choisir le film du soir. | [evey-plugin-marquee](https://github.com/eveyproject/evey-plugin-marquee) |
| Librarian | Plugin | Liste les doublons probables et les films qui manquent dans une saga numérotée. Il lit la bibliothèque et ne touche jamais à un fichier. | [evey-plugin-librarian](https://github.com/eveyproject/evey-plugin-librarian) |
| Switcher | Plugin | Apporte ce qu'ont regardé les utilisateurs d'un serveur Jellyfin ou Plex, et le reste que vous choisissez, depuis un ou plusieurs serveurs ([plus bas](#import-watch-history-from-jellyfin-or-plex)). | [evey-plugin-switcher](https://github.com/eveyproject/evey-plugin-switcher) |
| CShell | Thème | Une allure de terminal : noir pur, ambre, police à chasse fixe. | [evey-theme-cshell](https://github.com/eveyproject/evey-theme-cshell) |
| Bleu sombre | Thème | Un thème de couleurs bleu sombre. | [evey-theme-dark-blue](https://github.com/eveyproject/evey-theme-dark-blue) |

Pour écrire le vôtre, [evey-plugin-template](https://github.com/eveyproject/evey-plugin-template) est un dépôt dont partir : un
plugin minimal, ses tests, et le workflow qui signe ses releases.

## Installer un plugin { #install-a-plugin }

1. Dans **Administration → Plugins**, ouvrez **Installer un plugin** et choisissez le
   **Fichier plugin (.zip)**. Si l'auteur fournit une signature, ajoutez-la
   dans **Fichier signature (.zip.sig, optionnel)**. L'onglet **Depuis une
   URL** installe à partir d'un lien `https://` ; un lien `http://` simple ou
   un chemin sur le serveur est refusé (voir
   [D'où vient le paquet](SECURITY.md#where-the-package-comes-from)).
   Ajoutez `#sha256:<empreinte>` au lien pour faire vérifier le téléchargement.
   Un lien de dépôt, `https://github.com/<owner>/<repo>`, installe le zip de
   sa dernière release, vérifié contre le sha256 qu'elle publie, et le plugin
   suit ensuite ce dépôt pour ses mises à jour (voir
   [Mises à jour automatiques](#automatic-updates)).
2. **Aperçu et installation** analyse le paquet sans l'installer. L'aperçu
   montre les **Permissions** et les **Capacités** que demande le plugin, le
   résultat de l'**Analyse statique** et, quand une signature a été fournie,
   le verdict **Signature** avec l'éditeur. Les emplacements et les hôtes sont
   montrés à la mise à jour et dans le **Tableau de bord sécurité**.
3. Lisez cette liste comme un contrat : ce sont les seules choses que le plugin
   pourra faire. Confirmez, et le plugin démarre.

<figure class="evey-shot" markdown="span">
  ![Admin → Plugins sur le serveur de démo](images/admin-plugins.webp){ loading=lazy }
  <figcaption><strong>Admin → Plugins</strong> : les environnements d'exécution disponibles, les limites de ressources, et une carte par plugin.</figcaption>
</figure>

Un paquet dont l'analyse relève un motif critique est refusé, quelle que soit
votre réponse. Les avertissements sont affichés et laissés à votre
appréciation. Le runtime qui démarre le plugin doit figurer dans l'image du
serveur : l'image par défaut embarque
Python, Node.js, PHP, Ruby et Lua ; l'image `-nodejs` garde Python et
Node.js, l'image `-lean` ne garde que Python, et
[tout autre s'ajoute à l'image](plugins/dev-setup.md#a-runtime-the-image-does-not-carry).
Les **Environnements d'exécution disponibles** listent ceux que le serveur a
trouvés, et celui par lequel démarre chaque plugin installé.

!!! tip "Plugins signés"
    L'auteur d'un plugin peut signer le ZIP avec [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) ;
    sa clé publique voyage dans le paquet. Evey vérifie la signature seul (pas
    de binaire `cosign`) et affiche **Signé par <éditeur>** quand la clé est
    dans votre liste d'**Éditeurs de confiance**, **Signé, clé inconnue** avec
    son empreinte sinon (un clic lui fait confiance), **Non signé** ou
    **Invalide**. Une mise à jour qui change de clé, ou qui abandonne la
    signature, attend votre acceptation explicite. La politique décide du
    reste :

    ```sh
    EVEY_PLUGINS_COSIGN_POLICY=enforce   # off | warn | enforce (défaut)
    ```

    Avec `enforce`, seuls les éditeurs de confiance s'installent : la clé du
    projet Evey est approuvée dès le départ, et celle d'un autre éditeur
    s'approuve depuis l'aperçu d'installation. Avec `warn`, le verdict est
    affiché et rien n'est bloqué. Auteurs : voir
    [Signer son plugin](plugins/dev-setup.md#7-sign-your-plugin).

## Mettre à jour un plugin { #update-a-plugin }

Sur la carte du plugin, **Mettre à jour depuis la source…** prend le lien
`https://` du nouveau ZIP et affiche le même aperçu. Une mise à jour doit
porter une version supérieure à celle installée. Quand elle demande de
nouvelles permissions, capacités, emplacements ou hôtes, l'aperçu indique
**Cette mise à jour demande de nouvelles permissions** et liste la
différence : rien n'est appliqué tant que vous n'avez pas choisi **Approuver
et installer**. Le paquet analysé est le paquet installé : son empreinte est
vérifiée de nouveau au moment d'appliquer la mise à jour.

La source peut aussi être le lien du dépôt du plugin : l'aperçu porte alors
sur sa dernière release.

### Mises à jour automatiques { #automatic-updates }

Un plugin installé depuis le lien de son dépôt, ou depuis un lien de release
de ce dépôt, suit ce dépôt. La section **Mises à jour** de sa carte affiche le
dépôt (**Modifier** en indique un autre, ou aucun), l'interrupteur **Mise à
jour automatique**, activé par défaut, et ce que la dernière vérification a
trouvé. Evey consulte la dernière release quelques minutes après son
démarrage, puis toutes les heures ; **Vérifier maintenant** le fait tout de
suite.

Une release plus récente est jugée avant que quoi que ce soit ne s'exécute :

| Ce que contient la release | Ce qui se passe |
|---|---|
| Rien de nouveau : aucune nouvelle permission, capacité, zone d'affichage ni hôte, aucun nouveau type d'alerte à l'analyse, la même clé de signature | Installée seule : **Version … installée automatiquement**. |
| Quelque chose de nouveau (une permission, un hôte, un passage entre thème et plugin, un autre langage), une pré-release, une version installée non signée, ou l'interrupteur coupé | **Version … en attente de votre accord**, et les administrateurs reçoivent une notification. **Examiner** ouvre l'aperçu de mise à jour habituel, où vous approuvez la différence. |
| Du code que l'analyse statique refuse | **Version … refusée**, avec la raison, et les administrateurs reçoivent une notification. Elle n'est installée ni automatiquement ni à la main. |

Un plugin non signé ne se met jamais à jour seul : quelqu'un qui aurait pris
le contrôle de son dépôt pourrait publier du code que l'analyse ne détecte
pas, et seule une clé de signature qu'il ne détient pas l'arrête. La
notification est envoyée une fois par release, pas toutes les heures. La
vérification interroge l'API de GitHub et ne télécharge que depuis les
fichiers de release du dépôt, nulle part ailleurs.

Le dépôt est suivi par le numéro permanent que GitHub lui attribue, pas par
son nom : un dépôt renommé ou transféré reste suivi, et quelqu'un qui
enregistre un nom abandonné ne fait rien suivre. Installer depuis le lien du dépôt
installe la release montrée par l'aperçu, même si une plus récente est publiée
entre-temps. Une release déjà jugée n'est pas retéléchargée tant que rien ne
change d'un côté ou de l'autre. Evey interroge GitHub sans jeton, ce qui donne
60 requêtes par heure et par adresse : une par plugin suivi et par heure ;
quand le quota est épuisé, la vérification s'arrête jusqu'à son prochain
passage.

## Gérer les plugins installés { #manage-the-installed-plugins }

Chaque carte montre l'état du plugin (**Activé** ou **Désactivé**) et propose
les actions ci-dessous. Un badge **API obsolète** apparaît quand le plugin en cours d'exécution a envoyé un champ obsolète de l'API des plugins depuis son démarrage : il fonctionne comme avant, et son infobulle nomme le champ et son remplaçant. Mettez le plugin à jour, ou demandez à son auteur d'utiliser les champs actuels.

| Action | Effet |
| --- | --- |
| **Activé** / **Désactivé** | Démarre ou arrête le processus du plugin. Un plugin désactivé garde ses fichiers et sa configuration. |
| **Config** | Les réglages que le plugin déclare (une clé d'API, une ville, une unité...). Les champs secrets sont affichés masqués et ne sont jamais renvoyés au navigateur. |
| **Logs** | Les dernières lignes que le plugin a écrites par l'intermédiaire de l'hôte. |
| **Métadonnées** | Sur un plugin de métadonnées seulement : les champs qu'il remplace et la récupération de la bibliothèque existante ([plus bas](#metadata-plugins)). |
| **Désinstaller** | Supprime le processus, les fichiers et les données stockées par le plugin. |

**Limites de ressources**, en haut de la page, plafonne chaque processus de
plugin. Les valeurs du panneau sont les défauts ; la variable d'environnement
les fixe tant que le panneau n'a jamais été enregistré.

| Champ | Défaut | Variable d'environnement |
| --- | --- | --- |
| **Mémoire max (Mio)** | 256 | `EVEY_PLUGINS_MEMORY_MB` |
| **Processus max** | 64 | `EVEY_PLUGINS_PIDS_MAX` |
| **Disque max (Mio)** | 100 | `EVEY_PLUGINS_DISK_MAX_MB` |
| **Nice CPU (0-19)** | 10 | `EVEY_PLUGINS_CPU_NICE` |
| **Mode sandbox** | `auto` | `EVEY_PLUGINS_SANDBOX_MODE` |

La mémoire, les processus et le disque s'appliquent au prochain balayage du
moniteur, qui arrête un plugin qui les dépasse ; la priorité processeur s'applique aux
plugins démarrés ensuite, et un changement de mode sandbox redémarre aussitôt
les plugins en cours. `0` rétablit la
valeur par défaut pour la mémoire et les processus ; seule la limite de disque traite `0` comme « désactivée ».

Le **Tableau de bord sécurité** conserve, par plugin, les constats de
l'analyse, le résultat de la signature et la dernière erreur. Sa ligne
**Sandbox de l'hôte** indique le mode de sandbox réellement appliqué sur cette
machine : s'il affiche `basic`, l'hôte n'offre aucune isolation du système de
fichiers par chemin, et [Mise en place de la sandbox des
plugins](plugins/sandbox-deployment.md) explique quoi changer.

Les plugins sont activés par défaut. `EVEY_PLUGINS_ENABLED=false` désactive tout
le sous-système.

## Plugins de métadonnées { #metadata-plugins }

Un plugin de métadonnées (capacité `metadata.provider`) fournit son propre
texte pour vos films et séries, depuis une autre source que TMDB. Il ne
remplace pas TMDB : TMDB identifie toujours chaque titre et fournit sa
distribution, ses visuels, ses notes, ses collections et ses traductions. Le
texte du plugin est conservé à côté de celui de TMDB, et affiché à sa place
champ par champ.

Ce que lit un spectateur, du plus faible au plus fort :

1. le texte de TMDB, dans la langue du spectateur quand TMDB l'a ;
2. le texte du plugin dans cette langue, pour les champs que le plugin a le
   droit de remplacer ;
3. votre propre correction du titre (**Modifier les métadonnées** sur sa page),
   qui l'emporte toujours.

**Métadonnées**, sur la carte du plugin, choisit les champs qu'il remplace
parmi **Titre**, **Synopsis** et **Accroche**. Tant que vous n'avez rien
choisi, un plugin remplace le synopsis et l'accroche, jamais le titre. Un
changement s'applique tout de suite à ce que le plugin a déjà fourni ; rien
n'est récupéré à nouveau.

Le plugin est interrogé sur chaque film et chaque série au moment de son
identification ou de son actualisation. **Récupérer pour toute la
bibliothèque**, sur le même panneau, l'interroge sur les titres déjà présents,
l'un après l'autre, montre où il en est et, à la fin, combien il en a trouvé
et combien sont restés sans réponse. Une actualisation du titre depuis TMDB
n'écrase jamais le texte du plugin ; désactiver le plugin masque ce texte, le
désinstaller le supprime.

Les saisons et les épisodes gardent le texte de TMDB, et la recherche trouve
toujours les titres de TMDB.

## Donner à un plugin l'accès à un serveur de votre réseau { #give-a-plugin-access-to-a-server-of-your-network }

Un plugin qui a la permission `network.lan` peut parler aux serveurs de votre
propre réseau que vous lui accordez : un Jellyfin, un Plex, un NAS, un ou
plusieurs. Son manifeste ne nomme aucun serveur : c'est vous qui ajoutez
chacun dans **Serveur de votre réseau**, sur la page du plugin, après
l'installation, et tant que vous ne l'avez pas fait, le plugin n'atteint rien.
Le plugin ne connaît jamais ni l'adresse d'un serveur ni sa clé ; il demande
un chemin sur l'un de ses serveurs au serveur Evey, et Evey ajoute le reste.

Chaque serveur a sa propre carte, avec son nom, son type et son adresse :
**Ajouter un serveur** ouvre le formulaire ci-dessous, avec deux champs de
plus. **Libellé** est votre nom pour ce serveur (« Jellyfin du salon »),
obligatoire et unique pour le plugin. **Type de serveur** (*Détecter
automatiquement*, *Jellyfin*, *Plex*) dit au plugin à quoi il parle ; choisir
un type présélectionne aussi la manière d'envoyer sa clé. Laissé sur
*Détecter automatiquement*, le plugin le découvre de lui-même.

1. **Saisissez l'adresse du serveur** dans **Adresse du serveur** : schéma,
   hôte et port : `http://192.168.1.10:8096`, `https://192.168.1.10:8920`,
   ou le nom d'un conteneur du même réseau Docker, `http://jellyfin:8096`.
   Quand l'outil répond sous un chemin de son hôte plutôt qu'à sa racine (un
   Radarr avec une **URL Base** `/radarr`, un Radarr derrière un reverse
   proxy sur `/radarr`, un même hôte qui sert plusieurs outils sous `/radarr`
   et `/sonarr`), ajoutez ce chemin après le port :
   `http://192.168.1.20:8264/radarr`. Evey le place devant chaque chemin que
   demande le plugin, et le plugin ne le voit jamais : un plugin qui appelle
   `/api/v3/movie` atteint `/radarr/api/v3/movie`. Le chemin est refusé
   quand un serveur pourrait le lire comme un autre (`..`, `..;`, `/`, `\` ou
   `.` écrits en `%`, `%c0`, `%c1`), tout comme une requête, un fragment, et
   un nom et un mot de passe dans l'adresse. **Vérifier** s'y connecte et
   montre ce qu'Evey a trouvé.
2. **Confirmez l'adresse** (**Cette adresse est bien mon serveur**). La
   vérification montre l'adresse IP vers laquelle le nom se résout. Evey se
   connecte à cette adresse et à aucune autre : si le nom pointe plus tard
   ailleurs (un nouveau bail DHCP, une entrée DNS modifiée), les requêtes du
   plugin sont refusées et la carte indique que l'adresse a changé, jusqu'à ce
   que vous confirmiez la nouvelle. Le nom d'un conteneur d'un réseau Docker où
   se trouve Evey (le nom propre du conteneur, pas un alias de réseau) fait
   exception : l'adresse du conteneur change à chaque redémarrage, donc Evey
   reconnaît de nouveau ce conteneur à chaque requête et ne se connecte qu'à
   lui ; il n'y a pas d'adresse à confirmer. Tout autre nom sans point se
   confirme comme les autres.
3. **En HTTPS, confirmez le certificat.** La vérification montre l'empreinte
   SHA-256 de la clé publique du certificat, avec son sujet et sa date
   d'expiration. Comparez-la au certificat de votre serveur. Une fois que vous
   l'avez confirmée, Evey accepte cette clé et aucune autre. C'est ce qui fait
   fonctionner un certificat auto-signé, ou le certificat de Plex pour
   `*.plex.direct` : aucun des deux ne peut être vérifié comme l'est le
   certificat d'un site public, donc c'est la clé que vous avez confirmée qui
   sert de vérification. Un serveur qui reçoit une nouvelle clé (une
   réinstallation, un certificat renouvelé avec une nouvelle clé) est refusé
   jusqu'à ce que vous confirmiez la nouvelle empreinte. Le HTTP simple est
   permis, avec un avertissement : la clé et les données traversent alors
   votre réseau en clair.
4. **Donnez la clé et dites comment elle est envoyée.** Dans **Type de
   serveur**, choisissez votre serveur, collez la clé dans **Clé**, puis
   **Accorder l'accès**. Pour un autre serveur, choisissez **Personnalisé** :
   prenez **Dans un en-tête** ou **Dans un paramètre d'URL** dans **Envoi de
   la clé**, saisissez son nom dans **Nom de l'en-tête ou du paramètre** et,
   quand le serveur attend plus que la clé seule, écrivez la valeur entière
   dans **Valeur envoyée**, avec `{key}` une fois à la place de la clé. Le
   README du plugin dit ce dont il a besoin ; pour les deux serveurs courants :

    | Type de serveur | Envoyée comme | Clé |
    | --- | --- | --- |
    | Jellyfin (en-tête Authorization) | l'en-tête `Authorization: MediaBrowser Token="<clé>"` | Une clé d'API créée dans **Dashboard > API Keys** de Jellyfin. |
    | Jellyfin (paramètre ApiKey dans l'adresse, solution de repli) | le paramètre d'URL `ApiKey` | La même clé d'API Jellyfin. Seulement quand l'en-tête n'arrive pas jusqu'à Jellyfin (plus bas). |
    | Plex (X-Plex-Token) | le paramètre d'URL `X-Plex-Token` | Le jeton du propriétaire du serveur. |

    La clé est enregistrée sur le serveur Evey, n'est plus jamais affichée, et
    n'est envoyée qu'à ce serveur : la clé d'un serveur n'en ouvre jamais un
    autre. **Modifier** change l'accès accordé ; changer l'adresse efface la
    clé : saisissez-la à nouveau.

**Ce que le plugin peut appeler** liste, au-dessus du formulaire, chaque
appel que son manifeste déclare vers ce serveur, une méthode et un chemin
(`POST /api/v3/movie`, `GET /api/v3/rootfolder`). La clé ouvre en général
tout le serveur, suppression comprise ; Evey refuse tout appel absent de
cette liste avant qu'il ne parte. Un plugin qui ne fait que lire ne liste
que des appels `GET`. Une mise à jour qui ajoute un appel vous attend, comme
une nouvelle permission.

Ce que le plugin reçoit, c'est ce que ce serveur répond, et le plugin peut le
montrer, dans ses widgets, à des personnes qui ne sont pas administrateurs.
N'accordez un serveur qu'à un plugin auquel vous confiez ce que cette clé
permet de lire.

**Révoquer** supprime d'un coup ce serveur, avec sa clé enregistrée,
l'association de ses utilisateurs et le rapport de son dernier import ; les
autres serveurs du plugin restent comme ils sont. Une mise à jour du plugin
qui ajoute ou retire une permission supprime tous ses serveurs, et vous les
accordez à nouveau après avoir lu les nouvelles permissions. Chaque accord,
modification et révocation est inscrit dans le journal d'audit, sans la clé.

## Confier les demandes validées à un plugin { #hand-approved-requests-to-a-plugin }

Un plugin doté de la capacité `request.fulfiller` peut prendre les demandes
de médias que vous validez et les transmettre à un outil de votre réseau,
comme Radarr pour les films, Sonarr pour les séries ou Lidarr pour la musique. Vous le choisissez,
et vous suivez chaque demande qu'il prend, dans **Administration → Demandes
de média** ([Demandes](administration/users.md#requests)). Un seul plugin
les prend à la fois.

Le plugin reçoit chaque demande de film, de série ou de musique que vous validez, et
seulement celles-là : une demande en attente, refusée ou reportée ne
l'atteint jamais, et un plugin installé mais non choisi ne reçoit rien. Il
reçoit le titre de la demande, son année, son type, ses identifiants (TMDB,
TVDB, IMDb, ou MusicBrainz pour la musique), ses saisons, et une référence opaque au demandeur, la même pour toutes les
demandes d'une même personne à ce plugin et différente pour tout autre
plugin ; ni son nom ni rien d'autre de vos utilisateurs, de leurs autres demandes ni de vos notes. Il atteint
l'outil par le serveur que vous lui accordez dans **Serveurs de votre
réseau** ([plus haut](#give-a-plugin-access-to-a-server-of-your-network)),
seulement avec les appels que liste son manifeste, et ne rend compte que des
demandes qui lui ont été confiées, jusqu'à ce que chacune soit terminée. Un
compte rendu sur une autre demande, ou après que vous avez choisi un autre
plugin, est refusé et inscrit au journal d'audit.

Les automatisations restent l'autre voie : un webhook sur **Demande :
approuvée**, sans plugin ([Automatisations](administration/automations.md)).

## Importer l'historique de visionnage depuis Jellyfin ou Plex { #import-watch-history-from-jellyfin-or-plex }

Le plugin Switcher lit ce que chaque utilisateur d'un serveur Jellyfin ou
Plex a regardé, et Evey marque les mêmes films et épisodes dans les profils
que vous choisissez : vu ou non, l'endroit où la lecture s'est arrêtée,
combien de fois, et quand. Il peut tenir plusieurs serveurs côte à côte, un
Jellyfin et un Plex par exemple : chacun a sa propre association, sa propre
simulation et son propre rapport, dans sa carte sur la page du plugin.

**Ce que l'import copie.** L'historique de visionnage, toujours. Et,
seulement quand vous les cochez pour un utilisateur : les langues audio et de
sous-titres, les favoris, les « j'aime » et « je n'aime pas », les playlists,
la photo, les limites parentales et l'accès aux bibliothèques.

**Ce à quoi il ne touche jamais.** Les titres d'Evey et leur identification,
ce qui est déjà vu (un import ne démarque jamais rien), les mots de passe, et
le serveur source, qui est seulement lu.

1. **Installez Switcher** depuis
   [Plugins officiels](#official-plugins). Il demande `network.lan` et
   `history.import`.
2. **Accordez-lui vos serveurs**, comme [plus haut](#give-a-plugin-access-to-a-server-of-your-network),
   une carte par serveur.
3. **Associez les utilisateurs.** Ouvrez la page du plugin dans
   l'administration, par le lien de sa carte, puis la carte du serveur à
   importer. **Charger les utilisateurs** liste les utilisateurs de ce
   serveur. Choisissez, pour chacun,
   l'**Utilisateur Evey** et le **Profil** qui reçoivent son historique, puis
   enregistrez l'association. Un utilisateur source laissé sur **Ne pas
   importer** est ignoré : rien de ce qui le concerne n'est écrit.
   La liste montre aussi la photo et les réglages de langue de chacun quand la source les a. Quand un utilisateur source porte le nom d'un seul utilisateur Evey, celui-ci est suggéré, avec son profil du même nom, sinon son profil par défaut : rien n'est gardé tant que vous n'enregistrez pas.
4. **Simulez.** Le plugin lit l'historique de chaque utilisateur associé, en
   arrière-plan, l'un après l'autre, et Evey calcule ce que l'import
   changerait, sans encore rien écrire. Une seule simulation tourne à la fois
   pour le plugin : celle du serveur suivant attend la fin de la première. Les
   aperçus de deux serveurs peuvent alors attendre côte à côte, chacun appliqué
   séparément.
5. **Examinez l'aperçu.** Par utilisateur : les médias nouvellement marqués
   comme vus, les positions de reprise ajoutées, les positions d'Evey que
   l'import remplacerait (montrées à part : une position plus récente de la
   source l'emporte sur une plus ancienne dans Evey), les positions d'Evey
   gardées parce qu'elles sont plus récentes, les nombres de lectures
   augmentés sur des titres qu'Evey avait déjà comme vus, les dates de
   dernière lecture mises à jour, et les médias introuvables. Excluez un
   utilisateur pour le laisser hors de cet import. En dessous viennent les
   catégories que vous pouvez ajouter, chacune avec une case laissée
   décochée, montrée seulement quand il y a quelque chose à faire :
   - **Langues**, quand la langue audio ou de sous-titres de la source
     diffère de celle du profil.
   - **Favoris** : les nouveaux ; un favori n'est jamais retiré.
   - **« J'aime »** : posés seulement là où le profil n'a pas d'avis ; un
     autre avis dans Evey est gardé.
   - **Playlists**, par nom sur le profil : une nouvelle est créée avec les
     médias trouvés, dans l'ordre de la source ; une qui existe est complétée
     des médias qui lui manquent. Une playlist intelligente de ce nom est
     laissée telle quelle.
   - **Photo** : celle de la source remplace celle du profil.
   - **Limites parentales** : la limite d'âge et les tags bloqués de la
     source remplacent ceux du profil, avec le contrôle parental activé. Le
     code PIN et l'indicateur de profil enfant ne sont jamais changés : sur
     un profil qui n'est pas un profil enfant, la limite ne s'applique qu'une
     fois qu'il a un code PIN.
   - **Accès aux bibliothèques** : pour l'utilisateur Evey, donc pour chacun
     de ses profils. Les bibliothèques de la source sont rapprochées des
     vôtres par leur nom, sinon par le nom de leur dossier ; une sans
     équivalent est signalée. Quand deux utilisateurs source associés au même
     utilisateur Evey voient des bibliothèques différentes, il n'est pas
     proposé.
6. **Appliquez.** Evey écrit exactement ce que l'aperçu a montré, pour les
   utilisateurs non exclus, et les catégories que vous avez cochées : les
   langues dans les réglages du profil et dans ce qu'Evey utilise pour
   choisir les pistes audio et de sous-titres, le reste comme décrit
   ci-dessus. Un aperçu peut être appliqué pendant une heure. Il est refusé
   quand un profil a lu l'un de ses médias depuis la simulation, quand un
   profil, un utilisateur ou une playlist où l'application écrit a changé, ou
   quand l'association d'un utilisateur inclus a changé : simulez à nouveau,
   le nouvel aperçu part de l'état actuel. Un favori ou un « j'aime » posé
   entre-temps est simplement gardé. **Abandonner** supprime un aperçu sans
   rien écrire.
7. **Lisez le rapport** de l'import appliqué : quand et par qui il a été
   appliqué, puis une phrase par utilisateur inclus qui dit ce qu'il a reçu
   (titres devenus vus, points de reprise ajoutés ou remplacés, compteurs de
   lecture augmentés, et les catégories facultatives écrites, comme les
   favoris ajoutés ou les listes de lecture créées), le rappel que rien n'a
   été démarqué, et les éléments reçus répartis entre écrits, déjà à jour et
   introuvables dans Evey. Les médias introuvables sont listés dessous (les
   premiers, avec leur titre et leur année), avec les utilisateurs non
   associés et les erreurs rencontrées par un utilisateur source.

Le relancer est sans risque : un import ne démarque jamais un élément vu, ne
baisse jamais un nombre de lectures, et ne remplace jamais une date plus
récente, donc un second passage ne change rien de ce que le premier a déjà
fait, et ajoute ce qui a été regardé depuis.

**Comment les médias sont retrouvés.** D'abord par leur fichier : le chemin
du fichier dans sa bibliothèque, puis son nom et sa taille. Un fichier
retrouvé ainsi décide, même quand les identifiants de la source désignent un
autre titre, et l'identification du titre par Evey n'est jamais modifiée.
Sans fichier, par leurs identifiants (TMDB, IMDb, TVDB), tels que le serveur
source les connaît, puis par titre et année (un film dont la source ne
connaît pas l'année n'est retrouvé que par ses identifiants). Un épisode est
retrouvé par son fichier, sinon par sa série, puis par sa saison et son
numéro. Un média présent dans deux de vos bibliothèques est marqué dans les
deux. Un média qu'Evey ne retrouve pas est listé dans le rapport et rien n'est
écrit pour lui : vérifiez son identification dans Evey, puis relancez
l'import.

**Ce que chaque source peut fournir.** Aucun des deux serveurs ne donne d'adresse e-mail : la suggestion se fait par le nom seul. Les langues arrivent sous le code à deux lettres qu'Evey stocke ; une langue que la source laisse vide, ou qu'Evey ne connaît pas, n'est pas montrée.

- **Plex.** Le plugin ne parle qu'à votre serveur, jamais à plex.tv, avec le
  jeton du propriétaire. Pour le propriétaire du serveur, il lit l'état
  complet : vus, positions de reprise, nombres de lectures et dates. Pour les
  autres comptes (utilisateurs gérés, amis qui ont lu sur le serveur), Plex ne
  garde dans son historique que les lectures allées jusqu'au bout : elles
  arrivent comme vues, avec leur nombre et leur date, mais sans position de
  reprise, et un élément marqué vu à la main sans avoir été lu est manqué. Si
  **Secure connections** est réglé sur **Required** dans Plex, utilisez
  l'adresse `https` : le `http` simple est refusé.
  Donnez le jeton même à un serveur qui n'est lié à aucun compte Plex : un
  tel serveur ne répond sans jeton qu'aux réseaux qu'il juge locaux, et dans
  Docker c'est le seul sous-réseau de son premier réseau, si bien qu'une
  requête venue d'un autre réseau Docker reçoit une *401*.
  Une photo gardée sur plex.tv, le cas habituel d'un compte lié à Plex, n'est pas montrée : le plugin n'accède pas à internet.
  Un serveur ne garde aucun favori à lui, donc aucun n'arrive ; les
  playlists sont celles du propriétaire, une note de 8 et plus est un
  « j'aime » et une note jusqu'à 2 un « je n'aime pas » ; les limites
  parentales et l'accès aux bibliothèques d'un compte sont sur plex.tv, donc
  rien n'en est proposé.
- **Jellyfin.** L'état complet de chaque utilisateur, avec sa photo, ses
  réglages de langue, ses favoris, ses « j'aime » (une note sans « j'aime »
  ni « je n'aime pas » n'en est pas un), ses playlists, ses limites
  parentales et son accès aux bibliothèques. Utilisez le type de
  serveur **Jellyfin (en-tête Authorization)**. `X-Emby-Token` et `api_key`
  sont refusés par défaut à partir de Jellyfin 12. Le type de serveur
  **Jellyfin (paramètre ApiKey dans l'adresse, solution de repli)** marche
  aussi, mais il met la clé dans l'URL, où les journaux d'un proxy peuvent la
  garder : ne le choisissez que si l'en-tête n'arrive pas à Jellyfin,
  derrière un proxy inverse qui retire ou remplace `Authorization`. Evey n'y
  passe jamais de lui-même : une *401* reste une *401* tant que vous ne
  changez pas le type de serveur.

!!! tip "Jellyfin répond un 503 vide"
    Quand **LAN networks** est renseigné dans Jellyfin et que les connexions
    distantes sont désactivées, Jellyfin refuse tout client extérieur à ces
    réseaux avec un `503` vide, et Evey, dans son réseau Docker, en est
    extérieur. Ajoutez le sous-réseau Docker d'Evey à **LAN networks**, ou
    autorisez les connexions distantes, dans **Dashboard > Networking** de
    Jellyfin. Le sous-réseau est donné par
    `docker network inspect <network> --format '{{(index .IPAM.Config 0).Subnet}}'`.

## Ce qu'un plugin peut faire sur votre machine { #what-a-plugin-can-do-on-your-host }

Quoi que déclare son manifeste, un plugin :

- voit son propre dossier, pas les données du serveur ni les fichiers média ;
- n'a aucun accès direct au réseau : un plugin qui a la permission `network`
  n'atteint que les hôtes qu'il a déclarés, par l'intermédiaire du serveur, en
  `GET` et `HEAD` ; un plugin qui a `network.lan` atteint les serveurs de
  votre réseau que vous lui avez accordés, et rien d'autre ;
- ne peut pas lancer de processus enfants sans déclarer `subprocess` ;
- tourne sous les limites de ressources ci-dessus et, quand l'hôte le permet,
  sous un utilisateur distinct.

Son interface est confinée aux emplacements que déclare le manifeste : une
section ou la zone de bannière de l'accueil, un panneau latéral dans une
bibliothèque ou sur une fiche, une surcouche du lecteur, les réglages
d'apparence, le bas de la barre de navigation, ou une entrée du menu
d'administration qui ouvre la page du plugin lui-même. Un plugin ne peut
jamais rien afficher dans les écrans de connexion, d'installation, de sécurité ni
dans les écrans d'administration existants. Dans son cadre, il n'a accès ni à
la page, ni à vos cookies, ni à votre session : ce qu'il lit sur le serveur
passe par un jeton de courte durée limité aux deux permissions qu'il peut
demander (`public` pour une projection sûre des titres et affiches, `prefs`
pour les préférences de l'utilisateur courant dans son propre espace).

Les permissions qu'un plugin peut demander sont listées dans
[Permissions et emplacements](plugins/security-model.md). Le fonctionnement
de la sandbox, et ce qu'elle ne peut toujours pas empêcher, sont décrits dans
[Sandbox des plugins et modèle de menace](SECURITY.md).

!!! warning "Le serveur contrôle les hôtes que contacte un plugin, pas ce qu'il leur envoie"
    Une fois qu'un hôte figure dans la liste d'un plugin, le serveur ne peut
    pas inspecter ce que le plugin lui envoie. Examinez un plugin tiers avant
    de l'installer, comme n'importe quel logiciel, et considérez sa liste
    d'hôtes comme la liste des tiers qui peuvent recevoir les titres de votre
    bibliothèque.

## Thèmes { #themes }

Un thème est un paquet de `kind: theme` sans processus : une feuille de style
et, en option, un script confiné dans un cadre caché. Il s'installe depuis la
même fenêtre **Installer un plugin** ; la feuille de style est assainie à
l'installation. Chaque utilisateur le choisit ensuite dans **Paramètres →
Apparence → Thème**. Ce qu'un thème peut contenir est décrit dans
[Thèmes](themes.md).

Les thèmes du projet sont listés dans
[Plugins officiels](#official-plugins).

## Écrire un plugin { #writing-a-plugin }

| Page | Contenu |
| --- | --- |
| [Écrire un plugin](plugins/dev-setup.md) | Un premier plugin pas à pas, la boucle d'installation, la signature, la distribution. À lire en premier. |
| [Référence de l'API des plugins](plugins/api-reference.md) | Le manifeste, les appels backend et le stockage de données, le pont `evey.*` de l'interface. |
| [Permissions et emplacements](plugins/security-model.md) | Ce qu'un manifeste peut déclarer, ce qui est vérifié à l'installation, les règles d'accès externe, les emplacements. |
| [Thèmes](themes.md) | Modifier l'apparence de l'interface avec du CSS et un script isolé. |
| [Webhooks et clés d'API](webhooks-api-keys.md) | Relier Evey à d'autres outils sans écrire de plugin. |

<!-- sources
official plugins, install by repository link whatever the kind, project key trusted: github.com/eveyproject (evey-plugin-weather, evey-plugin-marquee, evey-plugin-librarian, evey-theme-cshell, evey-theme-dark-blue, evey-plugin-template - plugin.yaml) ; internal/app/plugin/install_source.go - resolveInstallSource, followRepository ; migration 000196
install dialog, from URL with #sha256: i18n admin.plugins.installPlugin, pluginFileZip, sigFileOptional, fromUrl, installFromUrlHint, previewInstall, staticAnalysis ; internal/app/plugin/install.go - downloadIfURL, CheckRequestedSource ; internal/adapters/driving/grpcapi/admin_plugin.go - InstallPlugin, PreviewPluginUpdate, ApplyPluginUpdate ; i18n admin.plugin.updateSourceLabel
critical findings refuse, warnings: internal/app/plugin/install.go - validateStagedPlugin, checkEscalatedWarnings ; i18n admin.plugins.blockedByAnalysis, installAnyway
runtimes: internal/adapters/driven/pluginrunner/runtime_availability.go - runtimeBinaries ; i18n admin.plugins.availableRuntimes
cosign policy: internal/config/config.go - CosignPolicy, CosignPublicKey ; internal/adapters/driven/pluginrunner/cosign.go
update, version higher, escalation, hash re-checked: internal/app/plugin/install.go - resolveExistingPlugin ; internal/app/plugin/update.go - ApplyUpdate ; internal/app/plugin/permissions.go - DiffPermissions ; i18n admin.plugin.update, admin.plugins.permissionEscalation.*
card actions: i18n admin.plugin.enabled, disabled, config, logs, uninstall, metadata.title ;
deprecated API badge: frontend/apps/web/src/features/admin/PluginCard.tsx ; i18n admin.plugin.deprecatedApi, deprecatedApiHint ; internal/domain/plugin/api_usage.go
metadata plugins: internal/app/metadata/enricher.go - enrichPluginTexts, takesPluginTexts ; internal/app/library/query_service.go - GetMediaItemTranslations, pluginTextsFor ; internal/domain/library/plugin_text.go - OverlayPluginTexts ; internal/adapters/driving/grpcapi/media_item_overlay.go - overlayItems (admin edits after) ; internal/domain/plugin/metadata_fields.go - DefaultMetadataFields ; internal/adapters/driven/postgres/plugin_text_repo.go - DisplayedForLocale (enabled plugins only) ; migration 000182 (ON DELETE CASCADE) ; internal/app/metadata/plugin_text_refresh.go ; i18n admin.plugin.metadata.* ; search: internal/app/library/search_reindex.go (TMDB translations only)
 secrets masked: internal/domain/plugin/model.go - IsSecretConfigField ; internal/adapters/driving/grpcapi/admin_plugin.go
resource limits defaults and env: internal/config/config.go - Plugins (MemoryMB, PIDsMax, DiskMaxMB, CPUNice, SandboxMode) ; i18n admin.plugins.resourceLimits.*
security dashboard, host sandbox: i18n admin.plugins.security.* ; internal/app/plugin/security_dashboard_service.go
plugins enabled flag: internal/config/config.go - PluginsEnabled
fetch broker GET/HEAD: internal/adapters/driving/pluginhost/fetch.go - Fetch
subprocess: docs/plugins/security-model.md (Permissions catalog)
slots: internal/domain/plugin/slots.go - AllowedSlots
scoped token, public/prefs: docs/adr/0012-plugin-token-deny-by-default.md ; internal/pkg/auth/plugin_jwt.go - AllowedPluginScopes
theme selection: frontend/apps/web/src/features/user/ThemeSettings.tsx ; i18n common.appearance, common.theme
LAN destination: proto/evey/v1/admin_plugin.proto - ListPluginLanDestinations, GetPluginLanDestination, ProbePluginLanDestination, SetPluginLanDestination ; internal/app/plugin/lan_destination.go - MaxLanSources, checkLabelAndKind, pickSource ; internal/domain/plugin/lan_destination.go - NormalizeLanLabel, NormalizeLanServerKind ; migration 000205 ; internal/adapters/driving/pluginhost/fetch_lan.go - FetchLan ; internal/pkg/ssrf/lan.go ; frontend/apps/web/src/features/admin/PluginLanDestination.tsx ; i18n admin.plugin.lan.*
history import: internal/app/historyimport/ (resolve.go - Resolve, tally, preview.go - ApplyChoices, sourceinfo.go - AvatarDataURL, NormalizeLanguage, EffectiveLanguages, extras.go - previewExtras, resolveSourceLibraries, gatherExtras, writeExtras, libraryConflicts) ; internal/adapters/driven/postgres/history_import_extras.go ; internal/pkg/avatarfile ; proto/evey/v1/admin_plugin.proto - StartHistoryImportPreview, GetHistoryImportPreview, ApplyHistoryImport, DiscardHistoryImportPreview, GetHistoryImportStatus ; frontend/apps/web/src/features/admin/PluginHistoryImport.tsx ; i18n admin.plugin.historyImport.*
automatic updates: internal/app/plugin/auto_update.go - AutoUpdater, updateFromRelease ; install_source.go - resolveInstallSource, followRepository, settleUpdateState ; internal/adapters/driven/pluginrelease/github.go ; frontend/apps/web/src/features/admin/PluginAutoUpdate.tsx ; i18n admin.plugin.autoUpdate.*, common.notifications.pluginUpdateHeld, pluginUpdateRefused
-->
