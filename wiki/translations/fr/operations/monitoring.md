---
source_sha: d57fbec5deb6a085e883037a1ba2450f54fe55a5608fea644dd0288d682b3c54
reviewed: true
---
# Supervision et logs { #monitoring-and-logs }

Où voir ce que fait le serveur, pour l'administrateur qui veut le surveiller
plutôt que réparer quelque chose : de ce qui est lu en ce moment aux
statistiques du mois, avec les logs entre les deux. Pour un symptôme précis,
commencez par le [Dépannage](troubleshooting.md).

## Ce qui est lu en ce moment { #what-is-playing-now }

**Administration → En cours de lecture** liste tous les flux en cours : qui, quoi, sur
quel appareil, et comment, piste par piste (copiée, transcodée, et le backend
qui l'encode). Un administrateur peut **Arrêter** une session ou **Envoyer un
message** au spectateur.

La carte **Qui est en ligne** du tableau de bord liste qui est connecté en ce
moment, par profil, avec l'ancienneté du dernier signal de chaque application.
Un Chromecast dont la TV garde le récepteur d'Evey chargé reste listé après la
fin de sa lecture, une fois sorti de **En cours de lecture** ; **Arrêter ce
Chromecast** lui envoie un ordre d'arrêt, que la TV applique en 30 secondes environ.

**Administration → Santé du système** montre le processeur, la mémoire, la bande
passante, le stockage, et la part de la capacité de transcodage utilisée. Elle
liste aussi les disques de la machine, chacun avec le temps moyen qu'une
requête a attendu sur la dernière minute, son taux d'occupation et ses débits
en lecture et en écriture. L'attente est le chiffre à surveiller : un disque
peut être occupé à 100 % et suivre, alors qu'un disque qui fait attendre
chaque requête plusieurs fois plus longtemps qu'au repos transforme la lecture
en mise en mémoire tampon, même quand le processeur paraît libre. Un disque est
marqué **Saturé** quand son attente atteint au moins 20 ms et au moins 2,5 fois
son attente au repos, avec un disque occupé ou un processeur qui l'attend. La
carte CPU indique la part du temps processeur passée à attendre les disques.

**Tendances**, sous les cartes en direct, trace les dernières 24 heures, 7 jours
ou 30 jours à partir des échantillons que le serveur enregistre chaque minute :
processeur et attente disque, mémoire, attente disque avec ses lignes de repos
et de saturation, occupation et débit des disques, réseau entrant et sortant à
côté du streaming réellement servi, flux et transcodages, et remplissage des
disques des bibliothèques. Processeur, disques et réseau concernent toute la
machine : une copie ou un service voisin qui lit les mêmes disques y apparaît
aussi. Le tableau de bord porte une tuile **Disques** avec le disque qui attend
le plus.

<figure class="evey-shot" markdown="span">
  ![Admin → Santé du système sur le serveur de démo](../images/admin-system-health.webp){ loading=lazy }
  <figcaption><strong>Admin → Santé du système</strong>, avec le travail de fond en cours juste en dessous.</figcaption>
</figure>

## Logs { #logs }

**Administration → Logs & Debug** permet de chercher dans le journal du serveur et de
le suivre en **Direct**, restreint avec **Zone** à un seul domaine (lecteur et
transcodage, index de lecture, sous-titres, détection d'intro, Chromecast,
authentification, infrastructure...). C'est le premier endroit où regarder
quand un utilisateur signale un problème.

Le même journal est sur le disque, un fichier JSON par jour dans
`./evey-data/logs/` (`/data/logs/evey-AAAA-MM-JJ.log` dans le conteneur), plus
un fichier suffixé par l'heure (`evey-AAAA-MM-JJ-HH.log`) quand un fichier
dépasse 50 Mo (`EVEY_LOG_MAX_SIZE_MB`), conservé 90 jours par défaut. `docker compose logs evey` ne montre que ce que
le conteneur affiche pendant qu'il démarre, ce qu'il faut lire quand le
serveur ne se lance pas. Voir [Dépannage](troubleshooting.md#the-logs).

## Comment les lectures se sont vraiment passées { #how-playback-actually-went }

**Administration → Qualité streaming** s'appuie sur ce que les lecteurs remontent
pendant la lecture (niveau de mémoire tampon, recharges, débit, au format
CMCD) : à quelle fréquence les spectateurs ont attendu, quels titres se bloquent le
plus souvent, et quels types d'appareils peinent, sur le dernier jour ou la dernière
semaine.

Le serveur s'en sert aussi. Quand une catégorie de sources fait régulièrement
attendre les spectateurs, il abaisse pour un temps la qualité maximale de cette
catégorie, en plus du plafond mesuré, puis lève la limite de lui-même. Les
limites en cours figurent sous **Limites de qualité automatiques**, avec leur
raison et leur échéance ; **Réinitialiser** en supprime une immédiatement.

### Une lecture à la fois, depuis un autre outil { #one-playback-at-a-time-from-another-tool }

Pour répondre à « pourquoi cette lecture a-t-elle mis en mémoire tampon ? »
depuis votre propre tableau de bord, le serveur liste ses sessions de lecture
récentes avec leur qualité, et donne le détail de chacune, à un administrateur
ou à une clé d'API qui a la permission `qoe:read` :

```bash
curl -H "Authorization: Bearer evey_..." \
  "https://media.example.com/api/v1/admin/qoe/sessions?limit=20"
curl -H "Authorization: Bearer evey_..." \
  "https://media.example.com/api/v1/admin/qoe/sessions/<session id>"
```

Chaque session indique qui a lu (compte et profil), sur quel appareil, quel
titre, ce que le serveur a décidé (copie ou transcodage pour chaque piste, avec
les codes de raison) et servi, la limite de qualité temporaire appliquée s'il y
en a une, et comment la lecture s'est passée : le temps jusqu'à la première
image, le nombre et la durée des blocages, la mémoire tampon indiquée par le
lecteur, les paliers entre lesquels il a changé et le débit de ce qu'il a
téléchargé, et si le lecteur a abandonné. Le détail ajoute la chronologie :
chaque blocage avec sa position, l'échec avec sa position et son code d'erreur,
chaque changement de palier, et les relevés du lecteur requête par requête.

D'où viennent les chiffres :

| Chiffre | Source |
| --- | --- |
| Mémoire tampon, débit, bande passante, changements de palier | Les clés CMCD que chaque lecteur web et chaque application native joint à ses requêtes (`bl`, `br`, `mtp`, `tb`, `bs`), rangées sous la session de lecture (`sid`). |
| Remarque sur la mémoire tampon | Un lecteur envoie `bl` quand il demande le segment suivant, juste après avoir ajouté le précédent : le minimum n'est jamais une mémoire tampon vide. Ce sont les blocages qui disent quand elle s'est vidée. |
| Temps jusqu'à la première image, blocages | Le relevé du lecteur lui-même, le même sur le web, le téléphone et les applications TV : du moment où il commence à charger le flux jusqu'à la première image, et chaque attente de données après le début de la lecture, hors saut et pause, de 100 ms ou plus. Le lecteur des applications n'a pas d'événement de saut : une attente pendant laquelle la position de lecture a sauté est comptée comme un saut. |
| Échec | Le relevé du lecteur lui-même quand il abandonne (l'écran d'erreur) : la position, un code d'erreur court (`hls:fragLoadError`, `hls:http_404`, `ERROR_CODE_...`, jamais un message) et depuis combien de temps il attendait des données. Un blocage en cours à ce moment est clos avec lui. La liste les compte par session (`fatals`, avec le dernier `fatalCode`) : un compte différent de zéro est une lecture échouée. |
| Décision, raisons, limite de qualité | Enregistrées par le serveur quand il sert la playlist principale. Une lecture directe n'en a pas (pas de playlist principale). |

La route donne le nom du compte et le nom d'appareil choisi par le lecteur,
jamais une adresse IP ni un user agent. Une clé `qoe:read` donne donc
l'historique de visionnage nominatif : qui a regardé quoi, quand et sur quel
appareil, aussi longtemps que les sessions de lecture sont conservées ; ne la
donnez qu'à un outil de confiance. Rien n'est envoyé nulle part : un outil doit
interroger le serveur. Les relevés CMCD sont conservés pendant la durée de
conservation de la QoE (`EVEY_QOE_RETENTION_DAYS`, 30 jours par défaut), les
marques de démarrage, de blocage et d'échec aussi longtemps que leur session de
lecture (500 marques par session au plus).

## Historique et statistiques { #history-and-statistics }

- **Administration → Analytique** : lectures du jour et de la semaine, utilisateurs
  actifs, titres les plus regardés des 30 derniers jours.
- **Administration → Activité** : l'historique des lectures et des actions
  d'administration, et les tâches de fond en cours.

La durée de conservation de chaque historique se règle dans **Administration →
Configuration du serveur → Données et conservation** (sessions de lecture,
journal d'audit, métriques du serveur, qualité de streaming). Un changement
s'applique au nettoyage quotidien suivant.

## Métriques Prometheus { #prometheus-metrics }

`GET /metrics` sert les compteurs du serveur au format texte de Prometheus,
tous nommés `evey_...`. Il répond à un jeton fixe défini dans
`EVEY_METRICS_SCRAPE_TOKEN` et envoyé en `Authorization: Bearer <jeton>`, pour
que Prometheus ou Grafana puissent collecter de n'importe où sans se
connecter ; une session administrateur n'est acceptée que depuis la boucle
locale du conteneur
([Sauvegardes, logs et supervision](../environment/logs-monitoring.md)).
Les familles qui méritent un premier graphique :

| Métrique | Ce qu'elle indique |
| --- | --- |
| `evey_transcodes_active`, `evey_transcode_queue_depth` | Tâches de transcodage en arrière-plan (hors lecture en direct) en cours, et en attente d'une place. |
| `evey_hlsvod_sessions_active`, `evey_hlsvod_sessions_rejected_total` | Processus FFmpeg qui produisent des segments de lecture, et démarrages refusés parce que le serveur était à sa limite. |
| `evey_hlsvod_cache_size_bytes`, `evey_hlsvod_cache_evicted_bytes_total` | Taille du cache de segments sur le disque, et ce que le balayage a libéré. |
| `evey_hls_first_segment_seconds` | Le temps qu'une lecture a attendu entre sa playlist et son premier segment, par chemin de service (`transcode`, `ffmpeg-copy`). L'attente que ressentent les spectateurs au démarrage. |
| `evey_mkvgo_walks_in_flight`, `evey_mkvgo_plan_stats` | L'empaqueteur intégré : fenêtres en cours de lecture, lectures en attente (`stat="slot_waits"`), voir [MKVGo dans Evey](../playback/mkvgo.md#load-replaced-files-and-updates). |
| `evey_http_requests_total`, `evey_http_request_duration_seconds` | Requêtes et latence par méthode et par chemin. |
| `evey_watcher_alive`, `evey_scan_queue_depth` | Si la surveillance des dossiers de chaque bibliothèque a répondu à sa dernière vérification (1 ou 0), et fichiers en attente d'analyse. |

[`alerts.example.yml`](https://github.com/eveyproject/evey/blob/master/docs/operations/alerts.example.yml) contient des exemples de règles d'alerte bâties sur ces métriques, à copier dans vos propres fichiers de règles Prometheus.

## Ligne de commande { #command-line }

`evey admin doctor` vérifie tout le serveur en un seul rapport ; les autres
commandes de diagnostic sont listées dans la
[Ligne de commande](../runbooks/cli.md).
