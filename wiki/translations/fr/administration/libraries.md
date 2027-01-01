---
source_sha: fb8b412a6009568c69470d1bbcbab5eb3e1f41d193400b42bfaa706c97c66aaf
reviewed: true
---
# Bibliothèques et métadonnées { #libraries-and-metadata }

Une **bibliothèque**, c'est un type de média (films, séries, musique ou
photos) rangé dans un ou plusieurs dossiers. Evey lit les dossiers, reconnaît
chaque fichier d'après son nom, et va chercher ses informations sur
Internet : titre, résumé, affiche, distribution, notes. Ces informations
s'appellent les **métadonnées**. Pour les films et les séries, elles viennent
de The Movie Database (TMDB), une base de films gratuite en ligne.

Les trois choses que vous ferez en premier viennent en premier sur cette
page : ajouter une bibliothèque, nommer vos fichiers, corriger un titre mal
reconnu. Le fonctionnement des scans, la musique et les photos, les
collections et les sources de métadonnées viennent ensuite.

<figure class="evey-shot" markdown="span">
  ![Administration → Bibliothèques sur le serveur de démo](../images/admin-libraries.webp){ loading=lazy }
  <figcaption><strong>Administration → Bibliothèques</strong> : une ligne par bibliothèque, avec ses dossiers, son nombre d'éléments et son dernier scan.</figcaption>
</figure>

## Ajouter une bibliothèque { #add-a-library }

1. **Administration → Bibliothèques → Ajouter une bibliothèque**.
2. Donnez-lui un **Nom** et un **Type**. Gardez les films et les séries dans
   des bibliothèques séparées : le type indique au scanner ce qu'il doit
   chercher.
3. Sous **Chemins**, choisissez un dossier dans la liste, ou **Entrer un
   chemin personnalisé...** pour en saisir un ; **+ Ajouter un chemin** ajoute
   un deuxième dossier à la même bibliothèque.
4. Appuyez sur **Créer une bibliothèque**. Evey lit les dossiers dans les
   deux minutes qui suivent ; appuyez sur **Scanner** sur la ligne de la
   bibliothèque pour commencer tout de suite. Les affiches et les résumés
   arrivent en arrière-plan : une grosse bibliothèque se remplit en quelques
   minutes.

| Type | Reconnu comme | Métadonnées venant de |
| --- | --- | --- |
| **Films** | Un film par fichier (ou par dossier) | TMDB, complété par OMDb quand une clé est renseignée |
| **Séries TV** | Séries, saisons, épisodes | TMDB |
| **Musique** | Artistes, albums, morceaux | Les tags des fichiers ; pochettes venant des fichiers, du dossier de l'album, de Cover Art Archive (MusicBrainz), puis d'iTunes |
| **Photos** | Albums, photos avec les informations de prise de vue | Les fichiers |

!!! note "Les dossiers portent le nom qu'ils ont pour Evey"
    La liste montre les dossiers tels qu'Evey les voit, dans son conteneur.
    Avec le fichier compose de l'[installation](../installation.md), votre
    dossier de médias s'appelle `/media`. Un dossier `/srv/media/films` sur
    votre ordinateur devient donc `/media/films` dans Evey. Un deuxième
    dossier de médias (`/media2`) fonctionne de la même façon.

## Nommer les fichiers pour qu'ils soient reconnus { #name-files-so-they-are-recognised }

Le scanner reconnaît des noms comme ceux-ci :

```text
/media/films/The Mirror (1999)/The Mirror (1999) 1080p.mkv
/media/films/Lantern.2010.1080p.BluRay.x264.mkv
/media/series/The Outpost/Season 01/The.Outpost.S01E05.720p.mkv
/media/series/Quiet Storm/Quiet.Storm.03x10.mkv
```

- **Pour un film**, c'est l'année qui compte le plus : `The Mirror (1999)`.
- **Pour un épisode**, le numéro de saison et d'épisode : `S01E05` ou
  `1x05`.
- Les mots en plus dans le nom sont ignorés : résolution, source, codec, son,
  mentions de langue comme `VOSTFR` ou `MULTI`, éditions comme « Director's
  Cut ».

Si vos fichiers portent un mot qu'Evey n'ignore pas encore, ajoutez-le dans
**Administration → Configuration du serveur → Jetons d'analyse** : **Jetons
de qualité supplémentaires** pour un mot seul (`HDRIP`), **Suffixes
d'édition supplémentaires** pour une expression. Cela s'applique dès le scan
suivant.

## Corriger un titre faux ou manquant { #fix-a-wrong-or-missing-title }

Un film montre l'affiche d'un autre film du même nom ? La correction la plus
rapide :

1. Ouvrez le titre et choisissez **Modifier les métadonnées**.
2. Appuyez sur **Identifier sur TMDB**, et cherchez le bon titre.
3. Appuyez sur **Choisir ce résultat**.

Autres possibilités dans **Modifier les métadonnées** :

- **Modifier un champ à la main.** Une valeur que vous changez est gardée :
  les actualisations suivantes ne l'écrasent pas. Changer l'**ID TMDB** ou
  l'**ID IMDB** va chercher les informations de cet identifiant quand vous
  enregistrez.
- **Actualiser les métadonnées** va rechercher les informations pour le titre
  reconnu actuellement.
- **Réinitialiser les métadonnées** et **Réidentifier** repartent du nom du
  fichier et abandonnent vos modifications. La réinitialisation retire aussi
  les images et la distribution, ainsi que les saisons et les épisodes d'une
  série.

Pour toute une bibliothèque, sa ligne dans **Administration →
Bibliothèques** propose :

- **Identifier les orphelins** réessaie pour les fichiers qui n'ont jamais
  été reconnus. C'est rapide.
- **Tout réidentifier avec TMDB** refait la recherche pour tous les titres.
  C'est lent. Servez-vous-en après avoir renommé beaucoup de fichiers.
  Les titres identifiés à la main gardent votre choix.
- **Réparer les sagas** rattache à leur saga les films qui ne sont dans
  aucune collection, quand les autres films de la saga sont déjà dans la
  bibliothèque.

## Prise en compte des nouveaux fichiers { #how-new-files-are-picked-up }

Vous n'avez rien à faire : un fichier nouveau, renommé ou supprimé apparaît
dans Evey en quelques minutes.

Pour forcer la lecture, ou pour ajouter un scan complet régulier, utilisez
la ligne de la bibliothèque :

| Action | Ce qu'elle fait |
| --- | --- |
| **Scanner** | Lit les dossiers tout de suite. La ligne affiche **Scan en cours...**, puis le résultat. Un dossier qui n'a pas pu être lu est nommé. |
| **Planifier** | Un scan complet **Toutes les 6 heures**, **Toutes les 12 heures**, **Quotidien (3h du matin)**, **Hebdomadaire (dimanche 3h du matin)**, ou selon une **Expression cron**. |

Un fichier en cours de copie est laissé de côté tant qu'il n'a pas passé une
minute sans écriture. Un fichier vide est ignoré : il n'obtient aucune fiche,
et la fiche d'un fichier devenu vide est retirée.

??? info "Comment le serveur vérifie les dossiers"

    - Le serveur lit chaque bibliothèque à chaque démarrage, puis toutes les
      2 minutes (**Administration → Configuration du serveur → Bibliothèques → Intervalle d'analyse périodique**, appliqué au
      redémarrage). Pendant une lecture, il attend 15 minutes entre deux
      lectures des dossiers, pour ne pas ralentir la vidéo.
    - Le système peut aussi le prévenir quand un fichier change
      (**Administration → Configuration du serveur → Bibliothèques →
      Surveillance des fichiers de la bibliothèque**), pour les
      bibliothèques dont la surveillance en temps réel est activée. Pour
      vérifier que cela fonctionne toujours, il écrit un petit fichier de test
      dans le dossier pendant quelques secondes. Une bibliothèque où cela
      fonctionne de façon vérifiée n'est lue qu'une fois par heure au lieu de toutes les
      2 minutes.
    - Les formulaires de bibliothèque du web et de l'application mobile
      proposent tous deux un interrupteur **Surveillance en temps réel**,
      activé par défaut pour une nouvelle bibliothèque ; s'il est désactivé,
      la lecture toutes les 2 minutes trouve les fichiers.

!!! note "Partages réseau"
    Sur un partage NFS ou SMB, un fichier écrit par une autre machine
    n'envoie aucun signal au serveur. C'est la lecture régulière des
    dossiers qui le trouve.

## Le dossier corbeille { #the-trash-folder }

Une page de plugin qui a la permission `media.trash` (le Bibliothécaire,
pour les doublons) peut proposer de mettre des fichiers à la corbeille. Evey
demande d'abord, dans sa propre fenêtre qui nomme chaque fichier, son chemin,
sa taille et sa qualité. Sur un oui, le fichier part, avec ses sous-titres et
son `.nfo`, dans `.evey-trash` à la racine de sa bibliothèque, sous les mêmes
dossiers, et le titre quitte Evey.

Mettre à la corbeille n'efface rien du disque. Pour récupérer un fichier,
utilisez **Annuler** sur la page du plugin juste après, ou remettez-le à sa
place et scannez la bibliothèque. Evey ne scanne jamais ce dossier : ce qui
est dans la corbeille n'est pas dans la bibliothèque. Une bibliothèque montée
en lecture seule ne peut pas utiliser la corbeille : le déplacement est refusé
et le titre reste.

La même page de plugin peut lister ce que contient la corbeille dans toutes
les bibliothèques (où était chaque fichier, sa taille, depuis quand il y
est), remettre des fichiers à leur place, et proposer de vider la corbeille,
en entier ou fichier par fichier. Vider est la seule étape qui efface : Evey
demande d'abord, dans sa propre fenêtre qui donne le nombre de fichiers,
l'espace libéré et le chemin de chacun. Sur un oui, chaque fichier est effacé
du disque avec ses sous-titres et son `.nfo`, et rien ne permet de le
récupérer. Seuls les fichiers dans `.evey-trash` peuvent être effacés ainsi.
Vous pouvez aussi vider `.evey-trash` à la main.

Evey garde une fiche de chaque fichier qu'il met à la corbeille, pour que la
liste puisse dire ce qu'était le fichier : son titre (pour un épisode, sa
série, sa saison et son numéro), son affiche, qui l'a déplacé, quand, et
pourquoi. La raison est celle que le plugin a donnée : un doublon d'un film
dont l'autre copie a été gardée, un épisode que l'autre entrée de sa série a
déjà, ou un déplacement à la main ; pour les deux premières, la liste nomme le
fichier gardé à la place. La fiche disparaît quand le fichier est remis en
place ou effacé. Un fichier mis à la corbeille avant l'existence des fiches,
ou déposé à la main dans `.evey-trash`, est listé avec son chemin et sa
taille seulement.

Une sélection est déplacée, ou remise en place, en une seule requête quelle
que soit sa taille (200 fichiers au plus par appel), et le journal d'audit
garde une entrée pour l'appel, avec le nombre de fichiers et les cinquante
premiers.

Sur des disques en pool (mergerfs, unRAID), le dossier corbeille peut se
trouver sur un autre disque que le fichier. Le fichier y va alors comme avec
`mv` : copié, vérifié, puis retiré de son ancienne place. Pour un gros film
cela prend le temps d'une copie, quelques minutes sur des disques mécaniques ;
l'original reste intact tant que la copie n'est pas complète.
Cette copie se fait en arrière-plan : la confirmation se ferme tout de suite,
la page du plugin montre le déplacement en cours, et une notification Evey
prévient les administrateurs quand c'est fini, ou dit pourquoi le fichier est
resté.

## Fusionner deux entrées d'une même série { #merge-two-entries-of-one-series }

Evey classe un épisode d'après le titre de série écrit dans le nom de son
fichier : une série dont les fichiers la nomment de deux façons
(`Quiet Storm S02E01.mkv` dans un dossier, `Quiet Storm the long way S02E02.mkv`
dans un autre) apparaît donc deux fois. Un administrateur peut fusionner une
entrée, la source, dans l'autre, la cible. Les deux doivent être dans la même
bibliothèque et être la même série : le même identifiant TMDB, sinon le même
identifiant IMDb, sinon le même titre et la même année. Tant que ce n'est pas
le cas, la fusion est refusée : une entrée qu'Evey n'a jamais identifiée doit
d'abord l'être (voir
[Corriger un titre faux ou manquant](#fix-a-wrong-or-missing-title)).

Pour chaque épisode de la source, le fichier part dans le dossier de la
cible, sous un dossier de saison du même nom, avec ses sous-titres et son
`.nfo`. Un fichier dont le nom porte le titre de la source prend celui de la
cible à la place, le reste du nom étant conservé : laissé tel quel, le scan
suivant le classerait de nouveau sous une seconde entrée. L'épisode rejoint
la saison de même numéro de la cible et garde son historique de lecture, sa
position de reprise et ses pistes.

Un épisode reste où il est quand la cible a déjà cette saison et cet
épisode, quand un fichier occupe la destination (rien n'est jamais écrasé),
quand son entrée désigne un fichier qui n'est plus sur le disque (scannez la
bibliothèque, puis refaites la fusion), quand il se trouve hors des dossiers de la
bibliothèque ou derrière un lien symbolique, ou quand aucun nom ne ferait
classer le fichier sous la cible par un scan. Une fois vide, la source quitte
la bibliothèque, et les dossiers que la fusion a vidés sont supprimés. Ce qui
était attaché à l'entrée source elle-même n'est pas repris : son favori, sa
note, sa marque « vu » et ses visuels personnalisés.

Deux points d'accès d'administration s'en chargent.
`POST /api/v1/admin/media/series/merge/preview` avec
`{"sourceId": "...", "targetId": "..."}` dit ce qui se passerait, épisode par
épisode, et ne change rien. `POST /api/v1/admin/media/series/merge` avec le
même corps le fait et rapporte ce qui a bougé, ce qui est resté et pourquoi ;
le journal d'audit garde une entrée pour la fusion. Une fusion attend la fin
d'un scan en cours de la bibliothèque et est refusée s'il ne se termine pas :
réessayez. Entre deux dossiers d'une bibliothèque, ou sur des disques
regroupés, un fichier est copié, vérifié, puis retiré de son ancien
emplacement, et la réponse arrive une fois tous les fichiers traités.

## Bibliothèques de musique { #music-libraries }

Le scanner lit les fichiers MP3, FLAC, M4A, OGG, Opus, WAV et AAC, et prend
chaque morceau dans ses tags : titre (le nom du fichier s'il manque),
artiste, artiste de l'album, album, année, numéros de piste et de disque,
genre. Les artistes sont regroupés par artiste de l'album, ou par artiste
quand ce tag est vide.

**Un album, c'est un dossier.** Gardez chaque album dans un seul dossier.
Evey regroupe les morceaux selon le dossier où ils sont, pas selon leur tag
d'album. Deux dossiers avec le même tag d'album font donc deux albums, et un
album coupé en sous-dossiers `CD1` et `CD2` s'affiche en deux. Dans un album,
les morceaux sont classés par numéro de disque, puis par numéro de piste, et
l'album prend le nom que portent la plupart de ses morceaux.

La pochette est l'image intégrée aux fichiers, sinon une image du dossier de
l'album (`cover.jpg`, `folder.jpg` ou `front.jpg`), sinon Cover Art Archive
(trouvé via MusicBrainz), sinon iTunes.

## Bibliothèques de photos { #photo-libraries }

Le scanner lit les fichiers JPEG, PNG, HEIC, WebP, GIF, TIFF et BMP.
L'album d'une photo est son dossier, à partir du dossier de la
bibliothèque ; une photo à la racine n'en a pas, et déplacer un fichier dans
un autre dossier le fait passer dans cet album au scan suivant. La date de
prise de vue et le modèle d'appareil viennent des données EXIF des fichiers
JPEG ; les autres formats sont listés sans. Les miniatures sont
redimensionnées sur le serveur et gardées dans le cache de transcodage.

## Collections { #collections }

**Collections** regroupe des titres sous un même nom, pour tous les comptes.
Il y en a trois sortes :

- **Collections TMDB** : les sagas, remplies automatiquement quand TMDB range
  un film dans l'une d'elles. **Réparer les sagas** (plus haut) rattache les
  films qui n'ont pas été ajoutés à la leur.
- **Nouvelle collection** : une liste qu'un administrateur remplit à la main,
  avec **Ajouter à la collection** sur un titre ou sur une sélection, et qu'il
  met dans l'ordre.
- **Nouvelle collection intelligente** : des règles sur **Genre**,
  **Année**, **Type**, **Note ≥** et **Bibliothèque**, qu'un titre doit
  toutes respecter. Son contenu est recalculé à chaque ouverture : les
  nouveaux titres y apparaissent sans rien faire.

Seuls les administrateurs créent et modifient les collections. Tout le monde
peut les parcourir, et **Télécharger la collection** sur le web récupère les
fichiers d'origine dans un seul ZIP (jusqu'à 1000 titres), sauf ce que
l'accès aux bibliothèques ou la limite d'âge du compte masquent.

## Clés de métadonnées { #metadata-keys }

Evey est livré avec une clé TMDB : les métadonnées fonctionnent sans rien
régler. Les autres sources sont facultatives. Pour les utiliser, vous
demandez une clé (une sorte de mot de passe) à ce service et vous la collez
dans **Administration → Configuration du serveur → Clés API**. Une clé
réglée là passe avant la même clé donnée dans l'environnement (voir
[Environnement : bibliothèques et métadonnées](../environment/libraries.md)).

| Clé | Ce qu'elle apporte |
| --- | --- |
| TMDB (la vôtre) | Votre propre quota de requêtes au lieu du quota partagé. |
| OMDb | Une deuxième source pour les films que TMDB connaît mal. |
| OpenSubtitles | Chercher et télécharger des sous-titres qu'un fichier n'a pas, par l'API du serveur (les applications ne le proposent pas encore). Voir [Sous-titres](../playback/subtitles.md). |
| TheIntroDB | Les moments d'intro, de résumé et de générique tirés d'une base communautaire : 500 recherches par jour avec une clé, au lieu de 100 sans. |

## Intro, résumé et générique { #intro-recap-and-credits }

Evey repère l'intro, le résumé des épisodes précédents et le générique des
épisodes et des films, pour que les lecteurs proposent de les passer. Les
moments viennent de bases communautaires (TheIntroDB, puis IntroDB) quand
elles connaissent le titre. Sinon, le serveur les trouve en analysant les
fichiers. Un administrateur peut les ajuster à la main pour un titre, ou
relancer la détection.

La détection propre au serveur lit, dans l'ordre :

- les chapitres du fichier, quand l'un d'eux nomme l'intro. Un chapitre
  **Intro** qui ouvre le fichier est pris pour le résumé quand le son de la
  saison place l'intro après lui ;
- le son que partagent les épisodes d'une saison : la musique d'une intro
  revient d'un épisode à l'autre ;
- le carton-titre que partagent les épisodes d'une saison, pour un épisode que
  le son n'a pas pu placer. Un carton que d'autres séries montrent aussi,
  comme celui d'une chaîne, ne compte pas.

Par défaut, les lecteurs affichent les boutons **Passer l'intro**, **Passer
le résumé** et **Passer le générique**. **Saut automatique des intros**
(**Administration → Configuration du serveur → Bibliothèques**,
désactivé par défaut) fait passer automatiquement les intros dans tous
les lecteurs.
