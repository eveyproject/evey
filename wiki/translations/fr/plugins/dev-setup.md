---
source_sha: 1ba94e93b001bb986bbda6b0c6069f0e0f0665adfd526577dbdacba71a65053e
reviewed: true
---
# Écrire un plugin { #writing-a-plugin }

Cette page mène un développeur d'un clone d'Evey à un plugin qui tourne sur un
serveur local, puis à un paquet signé que d'autres administrateurs peuvent
installer. Le tutoriel de la [section 3](#3-your-first-plugin-step-by-step)
est le chemin principal ; le reste est de la référence à laquelle vous
reviendrez. Les appels et les champs eux-mêmes sont dans la
[Référence de l'API des plugins](api-reference.md).

```mermaid
flowchart LR
  subgraph server["Serveur Evey"]
    host["HostService<br/>vérifie chaque appel selon<br/>les permissions déclarées"]
    ui["Interface web<br/>emplacements des plugins"]
  end
  subgraph plugin["Plugin, dans sa sandbox"]
    backend["PluginService<br/>votre processus backend"]
    front["Module d'interface<br/>iframe isolée"]
  end
  backend <-->|"gRPC sur un socket Unix"| host
  front <-->|"pont postMessage"| ui
  host -->|"Fetch : hôtes déclarés uniquement"| net(("Internet"))
```

Un plugin est un ZIP avec un `plugin.yaml` à sa racine et un processus
backend que le serveur démarre dans une sandbox. Le processus sert un petit
service gRPC sur un socket Unix et rappelle le serveur sur un autre. Il peut
aussi embarquer un module d'interface, affiché dans un cadre isolé de la page,
et ne communique avec l'extérieur que par l'intermédiaire du serveur, vers
les hôtes qu'il a déclarés.

## 1. Prérequis { #1-prerequisites }

| Outil | Pourquoi |
|---|---|
| Go 1.27, Node.js 22 avec pnpm, Docker avec Compose | La pile de développement (`make dev`) construit le serveur et l'application web. |
| `bubblewrap` (`bwrap`) | Seulement pour les modes de sandbox `bubblewrap` et `strict`. Le mode `auto` par défaut utilise Landlock et n'a besoin de rien sur un noyau 5.13 ou plus récent. |
| [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) | Pour signer votre paquet avant de le distribuer ([section 7](#7-sign-your-plugin)). Inutile pour développer. |

Choisissez le langage de votre plugin. Le point d'entrée nomme ce qui le lance : un environnement de l'image (`node main.js`, `python3 main.py`, `java -jar plugin.jar`, `dotnet plugin.dll`) ou un binaire que le paquet livre (`go`, avec la permission `native-binary`). L'image par défaut embarque Python, Node.js, PHP, Ruby et Lua ; l'image `-nodejs` garde Python et Node.js et l'image `-lean` ne garde que Python. Tout autre environnement s'ajoute à l'image ([ci-dessous](#a-runtime-the-image-does-not-carry)). Un plugin dont le point d'entrée nomme une commande absente de l'image, et que son paquet ne livre pas, est refusé à l'installation.

Ce que chaque image fournit à un plugin, selon `language` :

| `language` | Images | Interpréteur | gRPC fourni par l'image | Ce que le paquet apporte |
|---|---|---|---|---|
| `python` | par défaut, `-nodejs`, `-lean` | Python 3.13 | `grpcio`, `protobuf` | Son code. Le serveur copie les stubs générés à côté du point d'entrée. |
| `nodejs` | par défaut, `-nodejs` | Node.js 24 à partir de la 0.1.21, 20 jusqu'à la 0.1.20 | `@grpc/grpc-js` 1.14.7, `@grpc/proto-loader` 0.8.1, à partir de la 0.1.9 | Son code. Jusqu'à la 0.1.8, les deux modules gRPC dans son `node_modules`. |
| `php` | par défaut | PHP 8.4 | aucun | Une implémentation gRPC et les stubs qu'elle a générés. |
| `ruby` | par défaut | Ruby 3.3 | aucun | Une implémentation gRPC et les stubs qu'elle a générés. |
| `lua` | par défaut | Lua 5.4 | aucun | Une implémentation gRPC et les stubs qu'elle a générés. |
| `bash`, `sh` | les trois | bash 5.2, dash | aucun | Ce qui sert la socket gRPC. |
| `go` | les trois | aucun, compilé | inutile | Un binaire statique, avec la permission `native-binary`. |

Node.js est le binaire officiel de la ligne à support long terme que le
tableau nomme, épinglé dans la construction de l'image. Les autres
interpréteurs et les modules Python sont les paquets de la version de
Debian sur laquelle l'image est construite : leurs versions majeures ne
bougent qu'avec elle. Les deux modules Node.js sont épinglés dans
`docker/plugin-runtime-node/package.json`. La construction de l'image échoue
si l'un d'eux ne se charge pas : une image ne sort jamais sans ce que ce
tableau promet.

Le contrat gRPC tient dans un fichier, `proto/plugin/v1/plugin_api.proto`. Seul
le SDK Python livre des stubs générés ; les autres langages sous
`sdk/<langage>/` contiennent le `.proto`. Le serveur copie les fichiers de
votre langage à côté de votre point d'entrée au démarrage du plugin. L'image
fournit `grpcio` aux plugins Python, qui n'ont donc rien à embarquer. Les
images `nodejs` et `full` fournissent de la même façon `@grpc/grpc-js` et
`@grpc/proto-loader` aux plugins Node.js. Les images jusqu'à la 0.1.8 ne le
font pas : un plugin Node.js qui doit aussi tourner dessus garde les deux dans
le `node_modules` de son paquet, et celui qui compte sur l'image le déclare avec
`min_evey_version`. Un `node_modules` livré dans le paquet passe toujours avant
celui de l'image. Pour un autre langage, générez les stubs avec `protoc` et
livrez-les dans le ZIP :

```bash
protoc --proto_path=proto \
       --<lang>_out=OUT_DIR --grpc_<lang>_out=OUT_DIR \
       proto/plugin/v1/plugin_api.proto
```

`make plugin-sdk` régénère les stubs fournis ; chaque `sdk/<lang>/README.md`
nomme le plugin gRPC dont son langage a besoin.

### Un environnement que l'image n'embarque pas { #a-runtime-the-image-does-not-carry }

Installez l'environnement dans une image construite par-dessus celle d'Evey, et utilisez cette image dans votre `compose.yaml`. Le serveur lance n'importe quelle commande de son `PATH`, rien d'autre ne change. Deux exemples, un JRE pour les plugins livrés en `.jar` et l'environnement .NET pour les plugins livrés en `.dll` :

```dockerfile title="Dockerfile"
FROM eveyproject/evey:latest

# Java: plugins shipped as a .jar, started by "java -jar plugin.jar"
# (the JRE's install script links its manual page, a slim image has no man1)
RUN mkdir -p /usr/share/man/man1 \
    && apt-get update && apt-get install -y --no-install-recommends openjdk-21-jre-headless \
    && rm -rf /var/lib/apt/lists/*

# .NET: plugins shipped as a .dll, started by "dotnet plugin.dll"
RUN curl -fsSL https://packages.microsoft.com/config/debian/13/packages-microsoft-prod.deb -o /tmp/ms.deb \
    && dpkg -i /tmp/ms.deb && rm /tmp/ms.deb \
    && apt-get update && apt-get install -y --no-install-recommends dotnet-runtime-8.0 \
    && rm -rf /var/lib/apt/lists/*
```

Le manifeste du plugin nomme l'environnement dans son point d'entrée. L'analyse statique ne sait pas lire un `.jar` ni une `.dll` ; le paquet déclare donc `native-binary`, comme un plugin Go compilé :

```yaml title="plugin.yaml"
language: java                  # a label: no stubs are copied for it
entrypoint: java -jar plugin.jar
permissions:
  - native-binary
```

Le paquet apporte sa propre implémentation gRPC (grpc-java dans le `.jar`, Grpc.Net dans le dossier de la `.dll`). Dans la sandbox, le plugin voit, en plus des dossiers système habituels, le dossier d'installation de l'environnement quand il se trouve sous `/opt` et les dossiers de `/etc` vers lesquels le paquet de l'environnement pointe (`/etc/alternatives`, `/etc/java-21-openjdk`), rien de plus. Un runtime installé ailleurs en dehors des dossiers système, ou dans un dossier qui contient aussi les plugins ou le serveur, est refusé : installez-le sous `/usr` ou dans un dossier à lui sous `/opt`. La JVM et le ramasse-miettes de .NET dimensionnent leur tas d'après la limite de mémoire du plugin (**Mémoire max (Mio)** dans **Limites de ressources**), pas d'après la mémoire de l'hôte ; un `-Xmx` sur le point d'entrée garde la priorité pour Java.

## 2. Lancer Evey en local { #2-bring-up-evey-locally }

```sh
git clone git@github.com:eveyproject/evey.git
cd evey
cp .env.dev.example .env.dev   # puis renseignez MEDIA_DIR, EVEY_DB_PASSWORD, MEILI_MASTER_KEY
make setup                      # une fois : ajoute evey.test à /etc/hosts
make dev                        # postgres, meilisearch, le serveur (Air), l'application web (Vite)
```

Ouvrez `https://evey.test`. L'assistant d'installation crée le compte
administrateur au premier lancement, comme décrit dans
[Première configuration](../getting-started/first-setup.md). Dans cette pile de
dev, les fichiers des plugins arrivent dans `./plugins/<id-du-plugin>/`, monté en
`/data/plugins` dans le conteneur.

## 3. Votre premier plugin, pas à pas { #3-your-first-plugin-step-by-step }

L'exemple `examples/plugins/nodejs-example` est le plus petit plugin complet :
il sert `PluginService`, se connecte à `HostService`, et écrit une ligne dans
son journal quand le serveur le démarre. Nous le copions, changeons une chose,
et l'installons.

1. **Copiez l'exemple.**

    ```sh
    cp -r examples/plugins/nodejs-example ~/hello-plugin
    cd ~/hello-plugin
    ```

2. **Donnez-lui un nom.** Modifiez `plugin.yaml` :

    ```yaml title="plugin.yaml"
    name: hello-plugin          # unique, en kebab-case
    kind: plugin
    version: 1.0.0              # semver : à incrémenter à chaque envoi
    description: Dit bonjour dans son journal
    author: vous
    language: nodejs            # l'environnement que le serveur doit avoir
    entrypoint: node main.js    # la ligne de commande que le serveur lance
    permissions:
      - api.library             # laisse le backend lire les médias
    ```

    `language` indique au serveur quels stubs copier ; `entrypoint` est ce
    qu'il lance, dans le dossier du plugin, avec l'environnement de l'étape
    suivante. Son premier mot est une commande de l'image (`node`) ou un
    fichier du paquet.

3. **Lisez `main.js`.** Le serveur passe trois variables au processus :
   `EVEY_PLUGIN_ID`, `EVEY_PLUGIN_SOCK` (le socket sur lequel *votre*
   processus doit écouter, en servant `PluginService`) et `EVEY_HOST_SOCK`
   (le socket auquel vous vous connectez pour appeler `HostService`).
   L'exemple charge `plugin_api.proto` depuis son propre dossier, où le
   serveur l'a copié, et implémente les cinq méthodes de `PluginService`.
   Changez le message dans `Initialize` :

    ```js title="main.js (extrait)"
    Initialize(call, callback) {
      hostLog("LOG_LEVEL_INFO", `bonjour de ${process.env.EVEY_PLUGIN_ID}`);
      callback(null, { success: true });
    },
    ```

    Le nouveau code lit le contenu d'un événement dans `payload_json` et
    sa date dans `occurred_at`, et répond dans un champ typé ou dans
    `result_json` ; les champs `google.protobuf.Struct` sont obsolètes,
    mais toujours remplis et lus. Un plugin qui en envoie un reçoit le
    badge **API obsolète** sur sa carte ([types et champs
    obsolètes](api-reference.md#types-and-deprecated-fields)).

4. **Compressez-le.** Le manifeste doit être à la racine de l'archive, pas
   dans un sous-dossier :

    ```sh
    zip -r ../hello-plugin.zip . -x ".*"
    ```

5. **Installez-le.** Dans **Administration → Plugins**, **Installer un plugin**,
   choisissez le ZIP puis **Aperçu et installation** : l'aperçu liste
   `api.library` et le résultat de l'analyse statique. Par l'API, le même
   envoi s'écrit :

    ```sh
    curl -F "plugin=@hello-plugin.zip" \
         -H "Authorization: Bearer $EVEY_TOKEN" \
         https://evey.test/api/v1/admin/plugins/upload
    ```

6. **Lisez le journal.** Sur la carte du plugin, **Logs** montre la ligne
   écrite par `Initialize`. `docker compose logs evey` montre le côté serveur du
   même démarrage, sous l'identifiant du plugin.

7. **Itérez.** Modifiez le code, incrémentez `version`, compressez de nouveau
   et utilisez **Mettre à jour depuis la source…** sur la carte. Un envoi avec
   la même version ou une version inférieure est refusé ; une nouvelle
   permission dans le manifeste déclenche l'étape de consentement que
   l'administrateur doit approuver.

Vous avez là tout le contrat backend. À partir d'ici, un plugin peut être
étendu de trois façons : appeler le serveur (`HostService`, section 4),
afficher une interface (section 5), et accéder à l'extérieur (section 6).

## 4. Appeler le serveur depuis le backend { #4-call-the-server-from-the-backend }

Chaque appel à `HostService` porte l'identité du plugin : le serveur vérifie
le processus sur le socket par son PID, et un intercepteur refuse tout appel
dont le manifeste ne déclare pas la permission. Trois groupes n'ont besoin
d'aucune permission :

- `Log` écrit dans le journal du plugin, affiché sur sa carte ;
- `GetConfig` lit les valeurs que l'administrateur a saisies dans **Config**
  (déclarées dans `config_schema`), `SetConfig` laisse le plugin y conserver
  ses propres clés ;
- `GetData` / `SetData` / `DeleteData` / `ListDataKeys` est le stockage
  clé/valeur privé du plugin, effacé à la désinstallation. Il est stocké en
  clair : un identifiant va dans un champ de configuration marqué secret
  (`type: password` ou `secret: true`), que le serveur chiffre au repos.

`GetMediaItem` et `ListMediaItems` demandent `api.library` ou `media.read` ;
`Fetch` demande `network`, `FetchLan` demande `network.lan` et
`ImportWatchHistory` demande `history.import`. Le tableau complet, avec les méthodes déclarées
dans le contrat mais pas encore servies, est dans la
[référence de l'API](api-reference.md#hostservice-what-the-plugin-can-call).

## 5. Ajouter une interface { #5-add-an-interface }

Une interface est un module JavaScript que la page charge dans un cadre isolé,
dans l'un des emplacements que le serveur autorise. Déclarez où sont les
fichiers et où va le module :

```yaml title="plugin.yaml"
web_root: dist               # le dossier servi comme ressources statiques
frontend:
  - slot: home.section       # voir la liste des emplacements
    src: dist/index.js       # doit être sous web_root
```

Le module reçoit un pont `window.evey` : `evey.onInit` lui remet la
configuration du plugin, la langue, le thème et la surface sur laquelle il
s'affiche ; `evey.resize`, `evey.toast` et `evey.navigate` agissent sur la
page dans des limites fixes ; et, quand le manifeste déclare `prefs` ou
`public`, `evey.prefs.*` et `evey.media.*` atteignent le serveur par un jeton
de courte durée que l'hôte détient pour le cadre.
[evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather) est un widget complet avec une étape de build ;
`examples/plugins/data-demo` montre `prefs`, `public` et l'emplacement
`admin.nav`. Le pont et les emplacements sont décrits dans la
[référence de l'API](api-reference.md#frontend-api).

Un plugin qui n'affiche que des informations et quelques boutons peut se
passer entièrement du module : il déclare l'emplacement sous `sdui`, répond à
une requête par un document JSON, et chaque application le dessine avec ses
propres composants, télévision comprise. Voir
[Interface native](native-ui.md).

## 6. Accéder à l'extérieur { #6-reach-the-outside-world }

Un processus de plugin ne peut ouvrir aucun socket vers Internet, dans tous
les modes où le lanceur tourne (`basic` sans le lanceur interdit seulement `execve`). Le seul accès possible est l'appel `Fetch` de
`HostService` : le serveur vérifie la cible contre le manifeste, puis fait la
requête lui-même.

```yaml title="plugin.yaml"
permissions:
  - network
external_fetch:
  - api.open-meteo.com       # noms d'hôte nus : pas de schéma, pas de joker, pas d'IP
```

`network` sans `external_fetch` est refusé à l'installation. À l'exécution, le
courtier accepte `http` et `https`, `GET` et `HEAD`, répond jusqu'à 8 Mio en
20 secondes, et refuse les adresses privées ou réservées même derrière une
redirection. Le cadre de l'interface reçoit la même liste d'hôtes comme
`connect-src`, donc un widget peut appeler ces hôtes directement en `https`.
Les règles sont dans
[Permissions et emplacements](security-model.md#external-fetch-rules).

!!! note "Les hôtes sont un contrat avec l'administrateur"
    L'administrateur voit la liste des hôtes à la mise à jour et dans le Tableau de bord sécurité, et doit
    approuver tout ajout à la mise à jour. Limitez-la à ce dont le plugin a
    besoin, et indiquez dans votre README ce que chaque hôte reçoit.

### Serveurs du réseau de l'administrateur { #servers-of-the-administrators-network }

`Fetch` refuse les adresses privées, donc un plugin qui parle à des serveurs
du propre réseau de l'administrateur (un Jellyfin, un Plex, un NAS) déclare
plutôt `network.lan`. Le manifeste ne nomme aucun hôte : le choix des
serveurs revient à l'administrateur, qui le fait sur la carte du plugin après
l'installation. Chaque serveur est une *source* : une étiquette, une adresse,
une clé d'API et la façon de l'envoyer, et en option son type (`jellyfin`,
`plex`, ou vide si le plugin le détermine lui-même). L'administrateur peut en
accorder plusieurs.

```yaml title="plugin.yaml"
permissions:
  - network.lan
```

Le plugin appelle ensuite `FetchLan` avec un chemin, jamais une URL, et le
`source_id` de la source à lire ; le serveur ajoute le schéma, l'hôte, le port
et la clé. Les événements `history.users` et `history.export` donnent le
`source_id` (et le `server_kind`) dans leur payload. Un `source_id` vide ne
vaut que si le plugin a exactement une source ; avec plusieurs, l'appel
répond `FAILED_PRECONDITION` ("several sources: say which one") :

```js title="main.js (extrait)"
host.FetchLan({ source_id: payload.source_id, path: "/System/Info", method: "GET", headers: { Accept: "application/json" } }, (err, res) => {
  if (err && err.code === grpc.status.FAILED_PRECONDITION) {
    // aucun serveur accordé pour l'instant, ou son adresse a changé : prévenir l'administrateur
  }
});
```

Le plugin ne sait jamais où se trouve un serveur ni quelle est sa clé, donc il
ne peut pas les envoyer ailleurs. Indiquez dans votre README quel serveur le
plugin attend, de quelle clé il a besoin (une clé d'API, un jeton) et si elle
passe dans un en-tête ou dans un paramètre d'URL, pour que l'administrateur
remplisse correctement le formulaire. Tant qu'aucun serveur n'est accordé,
chaque appel répond `FAILED_PRECONDITION` : affichez cet état plutôt que de
réessayer en boucle. Révoquer une source fait oublier à l'hôte sa
correspondance d'import et son dernier rapport. Les règles, les limites et les
codes d'erreur sont dans
[Permissions et emplacements](security-model.md#lan-destination-rules).

## 7. Signer son plugin { #7-sign-your-plugin }

!!! info "Ce que prouve une signature"
    Une signature atteste que le ZIP que l'administrateur installe est, octet
    pour octet, celui que **vous** avez publié. Votre clé publique voyage dans
    le paquet (`cosign.pub` à la racine du ZIP), et Evey épingle son empreinte
    sur le plugin à l'installation : une mise à jour signée avec une autre clé,
    ou qui n'est plus signée, est refusée tant que l'administrateur n'a pas
    accepté le changement. Elle n'indique rien de ce que fait le plugin : les
    permissions, les hôtes et l'analyse de l'aperçu s'appliquent toujours.
    Evey la vérifie hors ligne et dans son propre processus (ECDSA P-256 sur
    le SHA-256 du ZIP, le format que produit `cosign sign-blob --key`) : pas
    de binaire `cosign` sur le serveur, pas de réseau, pas de journal de
    transparence.

Vous n'avez besoin de [cosign](https://docs.sigstore.dev/cosign/system_config/installation/)
que sur votre machine.

Utilisez cosign 2 : cosign 3 refuse `--tlog-upload=false` sans
configuration de signature, et ce sont les commandes ci-dessous contre
lesquelles le format d'Evey est vérifié.

1. **Une fois : générez une paire de clés.**

    ```sh
    # choisissez une vraie phrase de passe ; cosign.key reste privée, ne la committez jamais
    COSIGN_PASSWORD="votre-phrase-de-passe" cosign generate-key-pair
    # -> cosign.key (privée) et cosign.pub (le fichier que vous distribuez)
    ```

2. **À chaque version : placez votre clé publique à la racine du plugin,
   compressez, puis signez** le fichier exact que vous distribuerez.

    ```sh
    cp cosign.pub hello-plugin/cosign.pub
    cd hello-plugin && zip -r ../hello-plugin.zip . && cd ..

    COSIGN_PASSWORD="votre-phrase-de-passe" cosign sign-blob \
      --key cosign.key --tlog-upload=false --yes \
      --output-signature hello-plugin.zip.sig \
      hello-plugin.zip
    ```

3. **Vérifiez avant de livrer**, avec la même vérification que fait le
   serveur :

    ```sh
    cosign verify-blob --key cosign.pub --signature hello-plugin.zip.sig \
      --insecure-ignore-tlog hello-plugin.zip      # -> Verified OK
    ```

4. **Publiez les deux fichiers ensemble** : `hello-plugin.zip` (votre clé
   publique est dedans) et `hello-plugin.zip.sig`, côte à côte, pour qu'une
   installation par URL trouve la signature à `<url>.sig`. Mettez l'empreinte
   de la clé (`sha256:...`, affichée par Evey sur la carte du plugin) dans
   votre README et vos notes de version, pour que les administrateurs puissent
   la comparer avant de faire confiance à la clé.

Sur l'instance qui l'installe, l'administrateur choisit le ZIP dans
**Administration → Plugins** et, dans **Fichier signature (.zip.sig,
optionnel)**, son `.zip.sig` ; par l'API, la signature est le champ `sig` de
l'envoi. Evey vérifie le paquet avec la clé qu'il porte et affiche l'un de :

- **Signé par <éditeur>** : la clé est dans la liste des **Éditeurs de
  confiance** de l'instance.
- **Signé - clé inconnue sha256:...** : la signature est bonne, la clé n'est
  pas encore de confiance. Un clic, **Faire confiance à cette clé**, l'ajoute
  à la liste sous un nom.
- **Non signé**, ou **Signature invalide**.

La politique décide de la suite : `EVEY_PLUGINS_COSIGN_POLICY=enforce`
(défaut) n'admet que les clés de confiance, un paquet non signé ne s'installe
donc pas ; `warn` enregistre le verdict et laisse passer toute installation.
L'administrateur qui installe votre plugin voit votre clé dans l'aperçu
d'installation et l'approuve là en un clic, puis installe. Quelle que soit la politique, une mise à jour dont
la clé diffère de la version installée, ou qui abandonne la signature, est
refusée tant que l'administrateur n'a pas coché **L'éditeur a changé,
j'accepte la nouvelle clé** dans la fenêtre de mise à jour.
`EVEY_PLUGINS_COSIGN_PUBLIC_KEY` est facultative : elle ajoute une clé à la
liste de confiance au démarrage (marquée comme celle de l'opérateur du
serveur).

Erreurs fréquentes :

- **Tout changement du ZIP invalide la signature**, même recompresser les mêmes
  fichiers. Signez le fichier que vous distribuez, et signez de nouveau à
  chaque version.
- **Gardez la même clé** d'une version à l'autre. Une nouvelle clé est un
  nouvel éditeur pour chaque administrateur qui vous a installé : on lui
  demandera de l'accepter. Changez de clé volontairement, et dites-le dans vos
  notes de version.
- **Seules les clés ECDSA P-256 sont acceptées**, ce que produit `cosign
  generate-key-pair`. La signature sans clé et les références KMS ne sont pas
  vérifiées.
- Un `.sig` sans `cosign.pub` dans le ZIP, ou l'inverse, compte comme **Non
  signé**.
- Une mauvaise clé, un ZIP altéré et un `.sig` manquant sont tous traités comme
  une signature en échec : sous `enforce`, l'installation ou la mise à jour
  est refusée.

## 8. Ce que vérifie l'installateur, dans l'ordre { #8-what-the-installer-checks-in-order }

Chaque étape peut refuser le paquet ; l'administrateur voit la raison, et le
journal du serveur contient le détail.

1. **Manifeste.** `plugin.yaml` est lu directement dans le ZIP : champs
   obligatoires, semver, permissions et capacités connues, emplacements dans
   la liste autorisée, entrées `external_fetch` qui sont des noms d'hôte nus,
   `web_root` présent quand `frontend` est déclaré. Le point d'entrée doit
   pouvoir démarrer : son premier mot est un fichier du paquet ou une commande
   de l'image, et un script lancé par son shebang (`entrypoint: main.py`)
   demande l'interpréteur de son `language` dans l'image.
2. **Version et escalade.** Pour un plugin déjà installé, la nouvelle version
   doit être supérieure, et toute nouvelle permission, capacité, emplacement
   ou hôte arrête l'installation ici tant que l'administrateur n'a pas
   approuvé la différence (`accept_permission_changes=true` sur la route
   d'envoi).
3. **Signature et empreinte.** La signature est vérifiée avec le
   `cosign.pub` que porte le paquet, sauf si la politique est `off` ; un échec
   ne bloque que sous `enforce`.
   L'empreinte du ZIP est enregistrée, et vérifiée de nouveau quand une mise
   à jour prévisualisée plus tôt est appliquée.
4. **Extraction** dans un dossier de transit : au plus 5 000 entrées, 100 Mo
   par fichier, 500 Mo au total, un taux de compression de 100:1, aucun lien
   symbolique, aucun chemin qui sort de l'archive. Une mise à jour ne touche
   jamais la version en cours tant que toutes les étapes suivantes n'ont pas
   réussi.
5. **Thèmes seulement :** la feuille de style est assainie et réécrite, et un
   `theme.js` qui correspond à un motif interdit fait refuser le paquet.
6. **Analyse statique** de chaque fichier texte : un constat critique refuse
   le paquet ; les avertissements `deserialization` et `obfuscation` le
   refusent aussi, et `native_code`, les binaires compilés et les archives
   embarquées le refusent sauf si le manifeste déclare `native-binary`.
7. **Enregistrement et démarrage.** Le dossier de transit est mis en place,
   la ligne est écrite, et le processus est démarré.

Ce que cherche l'analyse est listé dans
[Sandbox des plugins et modèle de menace](../SECURITY.md#static-analysis).
Les commentaires sont retirés avant l'analyse : une ligne mise en commentaire
n'est pas signalée.

## 9. Dans quelles conditions tourne votre processus { #9-what-your-process-runs-under }

Le serveur démarre le processus avec une priorité processeur abaissée, un
plafond de mémoire, une limite de processus et de threads, et une taille
maximale pour son dossier ; un moniteur arrête un plugin qui les dépasse. Les
défauts sont 256 Mio, 64 processus et 100 Mio, ajustables par
l'administrateur dans **Administration → Plugins → Limites de ressources**. Sans la
permission `subprocess`, le processus ne peut pas créer d'enfants, quel que
soit le langage ; les threads fonctionnent.

Dans tous les modes où le lanceur tourne, la sandbox confine le système de fichiers au dossier du plugin et bloque tout
socket réseau (`basic` sans le lanceur interdit seulement `execve`). Le mode en vigueur dépend de l'hôte, pas du
plugin : [Sandbox des plugins et modèle de menace](../SECURITY.md#sandbox-modes)
les décrit, et [Mise en place de la sandbox des plugins](sandbox-deployment.md)
indique à un administrateur lequel choisir.

## 10. Distribuer un plugin { #10-distribute-a-plugin }

Il n'y a pas de catalogue. Publiez le plugin sous forme de releases de son
propre dépôt GitHub : un administrateur l'installe alors en collant le lien du
dépôt, `https://github.com/<owner>/<repo>`, et le plugin suit ce dépôt pour
ses mises à jour ([Mises à jour automatiques](../plugins.md#automatic-updates)).
Un ZIP envoyé ou lié depuis ailleurs s'installe aussi, mais ne suit rien.

- Nommez le dépôt `evey-plugin-<nom>`, ou `evey-theme-<nom>` pour un thème :
  une recherche sur ces préfixes trouve tous les plugins.
- Étiquetez chaque release `v` + la `version` du manifeste, et joignez-y
  exactement un `.zip`, son `.sig` (section 7) et son `.sha256` (la sortie de
  `sha256sum`). Sans `.sha256`, c'est l'empreinte que GitHub publie pour le
  fichier qui sert.
- Gardez le `name` du manifeste d'une release à l'autre : c'est lui qui relie
  une mise à jour à son plugin. `display_name` peut changer librement.
- Signez chaque release avec la même clé. Une release ne s'installe seule que
  si elle est signée par la clé qu'Evey a épinglée à l'installation et ne
  demande rien de nouveau ; un plugin non signé attend toujours
  l'administrateur.
- Une release qui demande une nouvelle permission, capacité, zone d'affichage
  ou un nouvel hôte attend l'accord de l'administrateur : expliquez pourquoi
  dans ses notes.
  Il en va de même d'une release qui change le `kind` ou le `language` du
  manifeste, et une pré-release (`1.2.0-beta.1`) ne s'installe jamais seule.
- Renommer ou transférer le dépôt ne pose pas de problème : Evey le suit par
  son identifiant GitHub permanent.
- Indiquez les permissions et les hôtes `external_fetch` dans votre README :
  l'administrateur voit les permissions à l'installation, et les hôtes à la
  mise à jour et dans le Tableau de bord sécurité, et doit les approuver ; une
  surprise à cet endroit est la première cause de refus.

Les plugins du projet Evey sont publiés ainsi, avec un workflow de release
que vous pouvez copier : [evey-plugin-weather](https://github.com/eveyproject/evey-plugin-weather/blob/main/.github/workflows/release.yml)
construit un ZIP reproductible, le signe avec une clé gardée dans les secrets
du dépôt, et publie le ZIP, le `.sig` et le `.sha256` quand une étiquette de
version est poussée.

## 11. Dépannage { #11-troubleshooting }

| Symptôme | Cause | Solution |
|---|---|---|
| `plugin (language "nodejs", entrypoint "node main.js") cannot run on this image: the entrypoint runs "node", which is neither installed in this image nor shipped by the plugin` | L'image n'a pas l'environnement que nomme le point d'entrée. | Utilisez l'image par défaut ou `-nodejs`, [ajoutez l'environnement à l'image](#a-runtime-the-image-does-not-carry), ou écrivez le plugin en Python. |
| `manifest: external_fetch entry "*.tmdb.org" is a wildcard - use explicit hostnames` | Les jokers sont refusés à l'installation, sans exception. | Listez chaque nom d'hôte nécessaire (`api.tmdb.org`, `image.tmdb.org`). |
| `manifest: frontend slot "admin.section" not allowed` | L'emplacement est hors de la liste autorisée. | Prenez un emplacement de la [liste](api-reference.md#slots) ; `admin.nav` est le seul emplacement de la zone d'administration. |
| `manifest: network permission requires non-empty external_fetch` | `network` déclaré sans hôtes. | Ajoutez les hôtes, ou retirez la permission. |
| `FetchLan` répond `FAILED_PRECONDITION` | Aucun serveur n'est accordé au plugin, l'accès a été révoqué (une mise à jour qui a changé les permissions le révoque), ou le nom du serveur se résout maintenant vers une autre adresse. | Sur la carte du plugin, accordez le serveur, ou confirmez sa nouvelle adresse. |
| « La version 1.0.0 est déjà installée » (l'envoi répond `409`, code `plugin_version_installed`, ou `plugin_version_older` pour un ZIP plus ancien) | Le ZIP porte la version déjà installée, ou une version plus ancienne. | Incrémentez `version` au-delà de la version installée, ou désinstallez d'abord. |
| `signature does not match the package and its signing key` | Le `.sig` a été fait avec une autre clé, ou le ZIP a changé après la signature. | Re-signez le ZIP exact avec la clé privée correspondant au `cosign.pub` qu'il contient. |
| `plugin blocked: theme.js contains forbidden pattern` | Le scanner du script de thème a trouvé une API interdite. | Un thème ne peut appeler que `evey.theme.*` : voir [Thèmes](../themes.md#what-the-scanner-refuses). |
| Le journal se termine par `memory quota exceeded (... MB > ... MB)` | Le moniteur a arrêté le plugin au-delà de sa limite de mémoire. | Réduisez la consommation, ou montez **Mémoire max (Mio)** dans **Limites de ressources**. |
| `bwrap: ... permission denied` | Mode `bubblewrap` dans Docker, bloqué par le profil seccomp ou AppArmor du conteneur. | Gardez le mode `auto` par défaut. Sinon, voir [Mise en place de la sandbox des plugins](sandbox-deployment.md). |
| Le module d'interface n'apparaît pas | Le plugin est désactivé, l'emplacement est mal orthographié, ou `src` n'est pas sous `web_root`. | Vérifiez l'état de la carte, le nom de l'emplacement, et les requêtes `/api/v1/plugins/<id>/assets/...` dans le panneau réseau du navigateur. |

<!-- sources
runtimes, image variants: internal/adapters/driven/pluginrunner/runtime_availability.go - CheckEntrypoint, shebangInterpreters ; launcher_resolve.go - lookupLauncher, computeRuntimeReadPaths, runtimeRootExposable ; runner_start.go - resolveCommand, buildPluginEnv (JAVA_TOOL_OPTIONS, DOTNET_GCHeapHardLimit) ; runner_landlock.go - safeProcFiles ; internal/app/plugin/install.go - parseAndValidateManifest ; Dockerfile (RUNTIMES lean/nodejs/full) ; added runtimes measured by pluginrunner/runner_runtimes_test.go - TestRuntimeLaunchers (scripts/plugin-runtimes-itest.sh, testdata/runtimes/Dockerfile)
stubs copied at start, NODE_PATH: internal/adapters/driven/filesystem/plugin_fs.go - CopySDKStubs ; internal/adapters/driven/pluginrunner/runner_start.go ; sdk/python/README.md ; examples/plugins/nodejs-example/package.json
dev stack: DEV.md (Quick Start) ; Makefile - setup, dev ; docker-compose.yml (evey-data/plugins:/data/plugins)
example: examples/plugins/nodejs-example/main.js, plugin.yaml
env vars: internal/adapters/driven/pluginrunner/runner_start.go (EVEY_PLUGIN_ID, EVEY_PLUGIN_SOCK, EVEY_HOST_SOCK)
upload route, fields: internal/adapters/driving/http/plugin_asset_handler.go (plugin, sig, accept_permission_changes)
host RPC permissions: internal/adapters/driving/grpcapi/plugin_interceptor.go ; peer auth: internal/adapters/driving/pluginhost/peer_creds.go
host RPCs: internal/adapters/driving/pluginhost/host_server.go - Log, GetConfig, SetConfig, GetData ; fetch.go - Fetch (GET/HEAD, maxFetchBytes, fetchTimeout) ; fetch_lan.go - FetchLan
frame connect-src: frontend/packages/client/src/plugins/hostProtocol.ts - buildConnectSrc ; internal/adapters/driving/http/plugin_frame_handler.go - pluginFramePolicy
bridge: frontend/packages/client/src/plugins/bridgeScript.ts - EveyBridge
cosign: internal/adapters/driven/pluginrunner/cosign.go - NewCosignVerifier, readPackageKey, verifyBlobSignature ; cosign 3 vs --tlog-upload=false: release run of the project's plugin repositories (cosign-installer default) ; internal/config/config.go - CosignPolicy validation
distribution, repository links: internal/app/plugin/install_source.go - resolveInstallSource ; internal/adapters/driven/pluginrelease/github.go - Latest (one .zip, .sha256 or asset digest) ; internal/app/plugin/auto_update.go ;
install order: internal/app/plugin/install.go - installLocalZip, parseAndValidateManifest, resolveExistingPlugin, verifyPluginIntegrity, extractPluginToStaging, validateStagedPlugin, checkEscalatedWarnings, swapAndPersistPlugin ; update.go - ApplyUpdate ; zip limits: docs/SECURITY.md (ZIP extraction)
resource limits: internal/config/config.go - Plugins ; internal/adapters/driven/pluginrunner/runner_resmon.go ; i18n admin.plugins.resourceLimits.*
error texts: internal/adapters/driven/pluginrunner/manifest.go ; internal/domain/plugin/model.go ; internal/app/plugin/install.go ; cosign.go ; runner_resmon.go
-->
