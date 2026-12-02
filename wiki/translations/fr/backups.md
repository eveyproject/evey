---
source_sha: 4f806f22ff79978c249600f23ae691a86b426ce3324db37c79d40cbdd8fff118
reviewed: true
---
# Sauvegardes et mises à jour { #backups-and-updates }

Deux habitudes protègent votre serveur :

- **Sauvegarder.** Activez une sauvegarde quotidienne de la base de données,
  et gardez une copie du dossier `evey-data` ailleurs.
- **Mettre à jour.** Une commande va chercher la nouvelle version. Evey
  sauvegarde d'abord la base de données, automatiquement, chaque fois qu'une mise
  à jour la modifie.

Cette page montre les deux, puis ce que contient une sauvegarde, comment en
restaurer une, et comment revenir à une version plus ancienne.

## Planifier les sauvegardes { #schedule-backups }

1. Allez dans **Administration → Sauvegarde BDD et restauration**, carte
   **Planification**.
2. Dans **Expression cron**, indiquez quand la lancer. `0 3 * * *` veut dire
   tous les jours à 3 h du matin. (Le format est : minute, heure, jour, mois,
   jour de la semaine.)
3. Dans **Rétention (jours)**, indiquez combien de temps garder chaque
   sauvegarde, par exemple `30`. Les sauvegardes plus anciennes sont
   supprimées après chaque sauvegarde planifiée.
4. Cochez **Activé**, puis appuyez sur **Enregistrer**.

**Lancer maintenant** fait une sauvegarde tout de suite, tout comme **Créer
une sauvegarde** en haut de la page.

<figure class="evey-shot" markdown="span">
  ![Administration → Sauvegarde BDD et restauration avec une sauvegarde quotidienne](images/admin-backup.webp){ loading=lazy }
  <figcaption>Une sauvegarde chaque jour à 3 h du matin, gardée 30 jours.</figcaption>
</figure>

Les sauvegardes sont rangées dans `./evey-data/backups`. C'est à l'intérieur
du dossier que vous devriez de toute façon copier sur un autre disque (voir
[Ce que contient une sauvegarde](#what-a-backup-contains)).

??? info "En ligne de commande"

    Un script ou une tâche cron sur la machine peut faire la même
    sauvegarde :

    ```bash
    docker exec evey-server evey admin backup
    ```

    Elle suit le réglage de télémétrie du panneau (plus bas) ;
    `--include-telemetry` ajoute la télémétrie pour cette fois seulement.

Le serveur sauvegarde aussi automatiquement la base de données avant qu'une mise à
jour la modifie, quelle que soit la planification (voir
[Mettre à jour Evey](#updating-evey)).

## Ce que contient une sauvegarde { #what-a-backup-contains }

Une sauvegarde est une copie de la **base de données** : comptes, profils,
bibliothèques et leur catalogue, historique de visionnage et points de
reprise, collections, playlists et favoris, réglages, informations des
plugins, webhooks, clés API, notifications et journaux d'audit.

Elle ne contient **pas** :

- vos fichiers de médias ;
- le cache vidéo (il se reconstitue automatiquement) ;
- l'index de recherche (reconstruit à partir de la base de données) ;
- les empreintes de détection des intros, gardées dans
  `./evey-data/fingerprints` (recalculées à partir des fichiers de médias
  quand elles manquent) ;
- les clés gardées dans `./evey-data` : `jwt.key`, qui protège toutes les
  connexions, le dossier `keys` (mot de passe de la base de données, clé de
  recherche), et `hls_aes.key`, la clé qui chiffre les segments de diffusion
  (créée au premier démarrage, droits 0600) ;
- les fichiers des plugins installés.

**Gardez donc aussi une copie de tout le dossier `./evey-data`.** Une
sauvegarde de la base de données remet Evey en état sur la même
installation. Pour reconstruire une machine à partir de rien, il vous faut le
dossier.

??? info "La télémétrie, et le format du fichier"

    Les mesures de lecture et du serveur (qui alimentent les graphiques de
    qualité et de charge) sont laissées de côté par défaut : ce sont elles qui
    grossissent le plus vite, et elles n'apportent aucune information sur votre catalogue.
    **Inclure la télémétrie dans les sauvegardes** (**Administration →
    Configuration du serveur**) les inclut, pour les sauvegardes
    manuelles, planifiées et en ligne de commande. Restaurer une sauvegarde
    vide toujours ces tables.

    Une sauvegarde est un fichier `.tar.gz` qui contient l'export de la base
    de données et une courte description avec son empreinte (SHA256) et sa
    version de schéma.

## Secrets chiffrés au repos { #secrets-encrypted-at-rest }

Les identifiants qu'Evey doit relire sont stockés chiffrés dans la base de
données : les clés d'API des métadonnées et des sous-titres, le mot de passe
SMTP, le secret client SSO, la clé privée des notifications push (VAPID), les
champs secrets des réglages d'un plugin, la clé de la destination réseau local
d'un plugin, et le secret de signature et les en-têtes personnalisés de chaque
webhook. Les mots de passe des comptes, les clés d'API, les sessions et les
liens de réinitialisation n'y figurent pas : la base n'en garde qu'une empreinte.

La clé maîtresse est le fichier `./evey-data/keys/secrets.key` (dans le
conteneur `/data/keys/secrets.key`, ou le chemin de `EVEY_SECRETS_KEY_FILE`).
Evey le crée au premier démarrage, lisible par le serveur seul. Il n'est jamais
écrit dans la base de données, donc jamais dans une sauvegarde, et aucun bac à
sable de plugin ne peut le lire.

- **Ce que cela protège :** un dump de la base ou un fichier de sauvegarde seul.
  Copié, divulgué ou restauré ailleurs, il ne contient aucun identifiant
  utilisable.
- **Ce que cela ne protège pas :** quiconque accède à la machine, ou possède une
  copie complète de `./evey-data` avec son dossier `keys`, a la clé à côté des
  données. Protégez ce dossier comme les mots de passe qu'il garde.

### Déplacer une installation { #moving-an-installation }

Copiez `keys/secrets.key` avec la sauvegarde (une copie de tout le dossier
`./evey-data` l'inclut). Restaurée sans sa clé, la base fonctionne, mais chaque
secret chiffré se lit comme vide : le panneau d'administration marque chacun
**À ressaisir** et le tableau de bord les liste. Une valeur ressaisie est
stockée avec la clé en place ; remettre l'ancien fichier de clé les rend toutes
lisibles à nouveau.

### Quand le fichier de clé est abîmé { #when-the-key-file-is-damaged }

Un `secrets.key` présent mais illisible n'est jamais écrasé. Le serveur démarre,
le tableau de bord indique que la clé est illisible, et chaque enregistrement
d'un secret est refusé tant que le fichier n'est pas réparé : un secret n'est
jamais stocké en clair. Un fichier absent est remplacé par une nouvelle clé, et
les valeurs chiffrées avec l'ancienne sont à ressaisir.

### Changer de clé { #rotating-the-key }

Le fichier contient une clé par ligne, `id:clé` (la clé en base64), la première
ligne étant celle qui chiffre les nouveaux secrets. Pour changer de clé, arrêtez
le serveur, ajoutez une nouvelle première ligne en gardant l'ancienne en
dessous, puis démarrez-le : à chaque démarrage, Evey rechiffre chaque secret
avec la première clé. Quand le tableau de bord n'a plus rien à ressaisir,
l'ancienne ligne peut partir.

```sh
printf '%s:%s\n' "$(openssl rand -hex 4)" "$(openssl rand -base64 32)"
```

## Restaurer une sauvegarde { #restore-a-backup }

**Administration → Sauvegarde BDD et restauration** liste les sauvegardes.
Restaurez-en une depuis la liste, ou envoyez un fichier avec **Restaurer
depuis un fichier**. Restaurer remplace la base de données actuelle : tout
ce qui a changé depuis cette sauvegarde est perdu.

!!! warning "Seulement une sauvegarde d'une version avec la même organisation de base"
    Le serveur vérifie d'abord le fichier et l'organisation de la base de
    données (la version du schéma). Il refuse une sauvegarde faite par une
    version dont l'organisation est différente, au lieu de la charger. Pour
    revenir à une version plus ancienne avec ses données, voir
    [Revenir en arrière](#going-back).

Si le serveur ne démarre plus, la ligne de commande peut restaurer les copies
de secours faites avant une mise à jour (`pre-migration-*.sql.gz`), pas les
sauvegardes `.tar.gz` de ce panneau : voir [Récupération](runbooks/recovery.md).

## Mettre à jour Evey { #updating-evey }

Dans le dossier qui contient votre fichier compose :

```bash
docker compose pull && docker compose up -d
docker compose logs -f evey
```

C'est toute la mise à jour.

- **Vos données sont sauvegardées d'abord.** Quand la nouvelle version doit
  modifier la base de données, elle en écrit d'abord une copie dans
  `./evey-data/backups/pre-migration-*.sql.gz` (les trois plus récentes sont
  gardées), puis fait le changement au démarrage.
- **Cela peut prendre quelques minutes** sur un gros catalogue. Le conteneur
  est de nouveau signalé en bonne santé dès qu'il répond.
- **Evey vous dit quand une mise à jour existe.** Il vérifie toutes les
  heures si une image plus récente est publiée, et le signale dans le
  panneau d'administration. Il ne se met jamais à jour de lui-même.
- **Les applications Android suivent.** Une image de release embarque le code
  des applications Android et Android TV qui va avec elle, et les
  applications connectées à votre serveur le récupèrent d'elles-mêmes
  ([Garder les applications à jour](getting-started/apps.md#keeping-the-apps-up-to-date)).
- **Quelle version tourne :** `docker exec evey-server evey version` affiche
  la version et le commit.

??? info "Fixer exactement la version que vous faites tourner"

    `latest` suit la dernière version publiée et change à chaque mise à jour.
    Pour un serveur sur lequel vous comptez, mettez un tag de version
    (`0.1.0`, ou `0.1` pour ne recevoir que ses correctifs) ou un tag fixe `sha-<commit>` sur la ligne `image:`, pour que
    deux `pull` à un jour d'écart fassent tourner le même code.
    Le tableau de [Installation](installation.md#common-variations) indique ce que chaque tag vous apporte.

### Revenir en arrière { #going-back }

1. Remettez le tag précédent sur la ligne `image:` de votre fichier compose.
2. Si la version plus récente a modifié la base de données, restaurez
   d'abord sa copie d'avant la mise à jour :
   `docker exec evey-server evey admin rollback` affiche les étapes exactes,
   avec le chemin du fichier.
3. Lancez `docker compose up -d`.

Les empreintes de détection des intros sont les seules données qui ne vous
suivent pas. Le premier démarrage d'une version qui les garde dans
`./evey-data/fingerprints` les y déplace depuis la base de données et efface
les lignes déplacées. Une version plus ancienne ne les lit que dans la base,
n'en trouve aucune et les recalcule à partir des fichiers au fil de la
détection des intros : rien n'est perdu, mais le serveur est plus occupé
pendant un moment. Une sauvegarde faite avant la mise à jour contient encore
ces lignes, et la restaurer les ramène.

Les applications Android ne reviennent pas en arrière avec le serveur : elles
gardent le code d'application le plus récent qu'elles ont exécuté, et le
serveur plus ancien doit fonctionner avec lui.

Les tags d'image, les autres variantes et les versions pour carte graphique
sont décrits dans
[Déploiements avancés](operations/advanced-deployments.md#image-tags-and-variants).

<!-- sources
contents: internal/app/backup/service.go - BackupTables, CreateBackup (sha256 + schema version in manifest), RestoreBackup (checksum + schema guard), CleanupOldBackups ; internal/adapters/driven/filesystem/backup_store.go
schedule: i18n admin.backup.schedule.* (cronLabel, retentionLabel, runNow) ; admin.backup.createBackup, restoreFromFile ; cmd/evey/main.go (DB cron scheduler, env fallback)
telemetry left out by default, emptied on restore: internal/adapters/driven/postgres/backup.go - DumpAll, telemetryTables ; internal/app/backup/service.go - WithIncludeTelemetry ; internal/adapters/driving/http/settings_handler.go - BackupIncludeTelemetryKey ; i18n admin.serverSettings.backupTelemetry, backupTelemetryHint
command-line backup: cmd/evey/admin_backup.go - adminBackup (--include-telemetry, else the panel setting)
keys outside the dump: internal/config/config.go (EVEY_JWT_PRIVATE_KEY_PATH /data/jwt.key, /data/keys)
pre-migration dump at boot, 3 kept: cmd/evey/database.go - RunMigrations BackupOpts Retention 3 ; internal/adapters/driven/postgres/migrate_backup.go (pre-migration-<stamp>.sql.gz, EVEY_BACKUP_DIR default /data/backups)
update check hourly, never self-updates: internal/app/updatecheck/service.go - checkInterval, firstCheck
app code in the image, apps never go back: Dockerfile (COPY client-updates) ; docs/client-updates.md ; frontend/packages/client/src/native/clientUpdates.test.ts
rollback advisor: cmd/evey/admin_commands.go - adminRollback ; image tags: .github/workflows/ci.yml (sha-<short>, latest gated on vX.Y.Z)
schedule card controls (Enabled, Save, Run now): frontend/apps/web/src/routes/_auth/admin/backup.lazy.tsx ; i18n admin.backup.schedule.enabledLabel, save, cronHelp
-->
