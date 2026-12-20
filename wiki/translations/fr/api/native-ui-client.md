---
source_sha: be54388cf2e9c3521e5121bb0517534de8fd019074cb36d6fc5217798f3c25f3
reviewed: true
---
# Afficher les interfaces des plugins dans un client { #rendering-plugin-interfaces-in-a-client }

Cette page s'adresse à qui écrit un client d'un serveur Evey (une application
de téléphone ou de télévision dans une autre technologie, un client de bureau)
et veut que les plugins y apparaissent. Un plugin peut décrire son interface
sous forme de données, un **document** fait de nœuds, au lieu d'embarquer une
page web. Un client récupère le document en HTTP et le dessine avec ses
propres widgets : pas de navigateur embarqué, pas de JavaScript à exécuter.

Les applications officielles font exactement ce que décrit cette page. Ce
qu'un auteur de plugin voit du même contrat se trouve dans
[Interface native](../plugins/native-ui.md), qui contient aussi la référence
de chaque nœud.

## Les appels { #the-calls }

Tous les appels prennent le jeton de session d'un utilisateur connecté,
`Authorization: Bearer <accessToken>`, obtenu comme dans
[Écrire un client de lecture](playback-client.md#1-sign-in). Une clé d'API
n'est pas acceptée sur ces routes.

### 1. Trouver les surfaces { #1-find-the-surfaces }

```http
GET /api/v1/plugins
```

```json
{
  "plugins": [
    {
      "id": "0196f1d3-8a44-7f0e-b6a1-3c5d7e9f1b20",
      "name": "sdui-library-stats",
      "version": "1.0.0",
      "kind": "plugin",
      "webRoot": "",
      "frontend": [],
      "externalFetch": [],
      "hostPermissions": [],
      "sdui": [ { "slot": "home.section" }, { "slot": "library.sidebar" } ],
      "held": { "frontend": [], "sdui": [] }
    }
  ]
}
```

La liste contient les plugins activés. `sdui` nomme les emplacements qu'un
plugin remplit avec une surface native ; c'est toujours un tableau.
`frontend` liste des modules web destinés à un cadre isolé : un client sans
navigateur embarqué l'ignore.

Un plugin peut fournir le même emplacement à la fois en module web et en
surface native. La liste nomme alors cet emplacement une seule fois, sous le
type à dessiner : dans `sdui` quand la surface native est choisie (par
l'auteur du plugin ou par l'administrateur), dans `frontend` quand c'est le
module web. La moitié laissée de côté se trouve sous `held`, avec les deux
mêmes tableaux. Un client qui ne dessine que des surfaces natives lit `sdui`
et `held.sdui` : il affiche alors la surface du plugin même là où le module
web a été choisi. Un client qui dessine les deux types lit `sdui` et
`frontend`, et ignore `held`.

Un emplacement est un endroit de l'application :

| Emplacement | Où le dessiner | Contexte à envoyer |
|---|---|---|
| `home.section` | Une section de l'écran d'accueil | aucun |
| `home.hero` | Le haut de l'écran d'accueil | aucun |
| `library.sidebar` | À côté ou en dessous du contenu d'une bibliothèque | `libraryId` |
| `media.detail.sidebar` | Sur la page d'un film, d'une série ou d'un épisode | `mediaId` |
| `sidebar.bottom` | Le pied de la navigation principale | aucun |
| `settings.user.appearance` | La page propre au plugin dans les réglages du profil connecté | aucun |
| `admin.plugin.config` | Le panneau propre au plugin dans l'administration, à la place du formulaire de réglages généré. Réservé aux administrateurs : toute autre personne reçoit un `404`. | aucun |

Dessinez les emplacements pour lesquels votre application a une place et
laissez les autres. Récupérez la liste à nouveau quand l'application revient
au premier plan : des plugins sont installés, mis à jour et désactivés
pendant qu'elle tourne.

### 2. Récupérer le document d'une surface { #2-fetch-a-surfaces-document }

```http
GET /api/v1/plugins/{id}/sdui/{slot}?surface=tv&version=1&mediaId={mediaId}
```

| Paramètre | Valeur |
|---|---|
| `surface` | `web`, `mobile`, `tv` ou `other` (le défaut). Transmis au plugin à titre d'indication. |
| `version` | La version du schéma que le client dessine : `1`. Envoyez-la. |
| `mediaId` | L'élément à l'écran, pour `media.detail.sidebar`. |
| `libraryId` | La bibliothèque à l'écran, pour `library.sidebar`. |

```json
{
  "version": 1,
  "layout": "grid",
  "refresh": 300,
  "nodes": [
    {
      "type": "panel",
      "title": "Library at a glance",
      "subtitle": "All libraries",
      "children": [
        { "type": "kv", "pairs": [ { "k": "Titles in all", "v": "100", "tone": "accent" } ] },
        { "type": "statBar", "items": [ { "label": "Films", "value": 30, "max": 100 } ] },
        { "type": "text", "value": "Counted when this panel was drawn.", "tone": "muted" }
      ]
    },
    {
      "type": "panel",
      "title": "Share of the titles",
      "subtitle": "",
      "children": [
        { "type": "table", "columns": ["Kind", "Titles", "%"], "rows": [ { "cells": ["Films", "30", "30 %"], "tone": "default", "to": "" } ] },
        { "type": "link", "label": "Search the library", "to": "/search", "tone": "accent" }
      ]
    }
  ]
}
```

Le serveur a déjà validé le document : chaque champ de chaque nœud est
présent avec son type, les défauts renseignés. Un document sans nœud
signifie que le plugin n'a rien à afficher : ne donnez aucune place à
l'emplacement.

### 3. Envoyer une action { #3-send-an-action }

Pour un bouton, une option ou un champ de saisie dont l'action est `invoke` :

```http
POST /api/v1/plugins/{id}/sdui/{slot}/actions?surface=tv&version=1&mediaId={mediaId}
Content-Type: application/json

{ "name": "verdict", "params": { "value": "like" } }
```

Envoyez le `name` et les `params` de l'action de la commande, inchangés,
avec les mêmes paramètres d'URL que pour la récupération. Un `input` ajoute
un paramètre : le texte que le spectateur a tapé, sous le `name` du champ. Il
ne remplace jamais un paramètre que l'action porte déjà, et la table reste
dans la limite de 16 entrées.

```json
{ "name": "search", "params": { "q": "Springfield" } }
```

La réponse est le nouveau document de la surface, au même format :
dessinez-le à la place de l'ancien. Le corps est limité à 16 Kio.

### 4. Récupérer une image { #4-fetch-a-picture }

Un `image` et un `video` nomment un fichier du plugin par un chemin, `src` :

```http
GET /api/v1/plugins/{id}/assets/{src}?v={rev}
Authorization: Bearer <accessToken>
```

Construisez l'adresse à partir de l'identifiant du plugin et du `src` du
nœud, chaque segment de chemin étant encodé en pourcent ; ajoutez
`?v={rev}` quand le `rev` du nœud n'est pas vide. `src` n'est jamais une
adresse : il n'y a aucun autre endroit d'où récupérer une image, et un
client ne suit jamais une adresse trouvée dans un document.

- Le fichier exige le jeton de session, dans l'en-tête. Un lecteur ou une
  vue d'image qui ne peut pas envoyer d'en-tête peut le passer en
  `?token=` ; préférez l'en-tête, une adresse finit dans des journaux.
- La réponse porte un `ETag` et accepte `Range`. **Gardez ce que vous
  téléchargez**, indexé par l'adresse (`rev` compris) : un document qui
  nomme à nouveau le même fichier, lors d'un rechargement ou après une
  action, ne doit pas le télécharger une seconde fois. Un nouveau `rev` est
  un nouveau fichier.
- Une image est un PNG, un JPEG ou un WebP de 2 Mio au plus ; une vidéo est
  un MP4 en H.264 de 3 Mio au plus. Le serveur a vérifié l'un et l'autre
  avant de servir le document.
- `404` : le fichier a disparu (le plugin a été mis à jour). Dessinez le
  nœud vide et récupérez à nouveau le document.

### Statuts { #statuses }

| Statut | Signification | Que faire |
|---|---|---|
| `200` | Le document. | Le dessiner. |
| `400` | Une requête mal formée. Avec `{"message": "unsupported schema version", "supported": [1]}` : le serveur ne parle pas la `version` envoyée. | Ne pas réessayer. Ne rien dessiner. |
| `401` | Le jeton de session manque ou a expiré. | Renouveler le jeton, réessayer une fois. |
| `404` | Pas de telle surface : le plugin a disparu, est désactivé, arrêté, ou ne remplit plus cet emplacement. La même réponse est donnée quand l'utilisateur connecté ne peut pas ouvrir le `mediaId` ou le `libraryId` de la requête, et quand un utilisateur qui n'est pas administrateur demande un emplacement dont le nom commence par `admin.`, si bien que ces cas ne se distinguent pas. | Retirer la surface ; récupérer à nouveau la liste des plugins. |
| `429` | Trop de requêtes. | Attendre avant la prochaine récupération. |
| `502` | Le plugin a répondu un document que le serveur ne peut pas servir. | Afficher une courte ligne « chargement impossible » ; réessayer plus tard. |
| `504` | Le plugin n'a pas répondu en cinq secondes. | De même. |

Les réponses ne peuvent jamais être mises en cache (`Cache-Control: no-store`) : un
document dépend du spectateur. Gardez un document, et toute image que vous
stockez, sous le compte et le profil avec lesquels ils ont été récupérés, et
écartez la réponse à une requête envoyée au nom d'un spectateur qui est
parti depuis : ce qui a été montré à un profil n'est jamais ce que trouve le
suivant.

## Le document { #the-document }

```json
{ "version": 1, "layout": "stack", "refresh": 0, "nodes": [] }
```

| Champ | Valeur |
|---|---|
| `version` | `1`. |
| `layout` | `stack` (un nœud sous l'autre) ou `grid` (côte à côte quand l'écran est large ; empiler est toujours un rendu correct). |
| `refresh` | Secondes entre les rechargements automatiques tant que la surface est visible, `0` pour aucun ou de `10` à `3600`. |
| `nodes` | Les nœuds à dessiner, dans l'ordre. |

La version 1 compte douze types de nœuds. Leurs champs sont décrits dans la
[référence des nœuds](../plugins/native-ui.md#nodes) ; tels qu'ils sont
servis, ce sont :

| `type` | Champs |
|---|---|
| `panel` | `title`, `subtitle` : texte. `children` : nœuds. |
| `text` | `value` : texte. `tone`. `size` : `sm`, `md`, `lg` ou `xl`. `weight` : `regular` ou `bold`. |
| `kv` | `pairs` : liste de `{k, v, tone}`. |
| `table` | `columns` : liste de textes. `rows` : liste de `{cells, tone, to}`. |
| `statBar` | `items` : liste de `{label, value, max}` ; des nombres, `max` au moins 1. |
| `link` | `label` : texte. `to` : cible. `tone`. |
| `button` | `label` : texte. `tone`. `action` : une action ou `null`. |
| `image` | `src` : le chemin d'une image. `alt` : texte. `fit` : `contain` ou `cover`. `size` : `auto`, `sm`, `md`, `lg` ou `fill`. `rev`. |
| `video` | `src` : le chemin d'une image, un MP4. `poster` : le chemin d'une image, ou vide. `alt` : texte. `rev`. |
| `overlay` | `src` : le chemin d'une image, un MP4. `blend` : `screen`. `rev`. |
| `layers` | `ratio` : `16:9`, `21:9`, `32:9`, `4:3`, `3:1` ou `1:1`. `layers` : liste de `{anchor, child}`, `child` étant un seul nœud. Les calques qui partagent une ancre se placent l'un sous l'autre, dans leur ordre. |
| `input` | `name`, `label`, `placeholder`, `value`, `submit` : texte. `action` : une action `invoke` ou `null`. |
| `options` | `label` : texte. `items` : liste de `{label, detail, selected, action}`. |

- **Le texte** est du texte brut de 500 caractères au plus. Ne l'interprétez
  jamais comme du balisage.
- **`tone`** vaut `default`, `accent`, `ok`, `warn` ou `muted`. Associez
  chacun à une couleur de votre thème. Le schéma ne transporte aucune couleur.
- **Une cible** (`to`) est soit vide, soit un chemin de l'application :
  `/home`, `/search`, `/settings` et ce qui se trouve dessous,
  `/library/{id}`, `/media/{id}`, `/player/{id}`. Associez-la à votre propre
  écran pour cette chose. Ce n'est jamais une URL.
- **Le chemin d'une image** (`src`, `poster`) est un chemin relatif fait de
  noms composés de lettres, de chiffres et de `. _ -`, qui se termine par
  `.png`, `.jpg`, `.jpeg`, `.webp` ou, pour une vidéo, `.mp4`. Ce n'est
  jamais une URL. **`rev`** est vide, ou un court jeton fait des mêmes
  caractères.
- **Une ancre** vaut `fill`, `top-start`, `top`, `top-end`, `start`,
  `center`, `end`, `bottom-start`, `bottom` ou `bottom-end`.
- **Une action** est `{"type": "navigate", "to": "..."}`,
  `{"type": "refresh"}` ou `{"type": "invoke", "name": "...", "params": {...}}`
  où `params` associe du texte à du texte.

## Règles de rendu { #rendering-rules }

1. **Dessinez les nœuds dans l'ordre**, avec vos propres widgets et votre
   propre thème. Un panneau est un groupe titré ; un élément de `statBar` est
   une barre remplie à `value / max`, bornée entre vide et pleine.
2. **Commandes.** Un `link` avec une cible, une ligne de tableau avec une
   cible et un `button` avec une action sont des commandes : focalisables,
   activées par un appui, un clic, ou OK sur une télécommande. Un `link` ou
   une ligne dont le `to` est vide est du texte simple, et un `button` dont
   l'`action` est `null` est dessiné désactivé. Sur une télévision, faites de
   chaque commande un arrêt du focus, dans l'ordre du document, et ne donnez
   aucun arrêt du focus à un document sans commande. Une page de télévision
   ne défile en général que jusqu'à la commande focalisée : quand une
   commande située dans une zone `layers` prend le focus, amenez la zone
   entière à l'écran si elle y tient.
3. **Navigation.** Sur un `link`, une ligne ou une action `navigate`, ouvrez
   votre écran pour la cible. Si votre application n'a pas d'écran pour elle,
   ne faites rien.
4. **Action `refresh`.** Récupérez à nouveau le document.
5. **Action `invoke`.** Envoyez-la, retenez les commandes de la surface
   jusqu'à l'arrivée de la réponse, dessinez le document répondu. Un appui
   envoie une seule action : ignorez un second appui tant que le premier n'a
   pas reçu sa réponse. La réponse est le document le plus récent : un
   rechargement encore en route quand elle arrive, demandé avant l'action ou
   pendant qu'elle s'exécutait, en porte un plus ancien, écartez donc sa
   réponse. Abandonnez une action restée sans réponse au bout d'une quinzaine
   de secondes et rendez les commandes. En cas d'erreur, gardez le document
   qui est à l'écran et dites au spectateur, en une courte ligne, que
   l'action n'a pas abouti.
6. **Rechargement automatique.** Tant que la surface est visible et que
   `refresh` n'est pas `0`, récupérez à nouveau toutes les `refresh` secondes.
   Arrêtez quand elle quitte l'écran. Gardez le document courant à l'écran
   pendant que le suivant charge, et gardez le focus où il est quand la
   commande sur laquelle il se trouve existe encore.
7. **Échec.** Une surface qui ne se charge pas prend une courte ligne, ou
   rien ; elle ne bloque jamais l'écran où elle se trouve. Quand un
   rechargement échoue, gardez le dernier document à l'écran et dites, en
   une courte ligne, qu'il n'est pas à jour. Après un `429`, un `502`, un
   `504` ou une absence de réponse, redemandez au bout de 2, 5 et 15
   secondes, puis pas plus souvent que toutes les 30 secondes : un plugin
   mis en sommeil est réveillé par la requête et répond quelques secondes
   plus tard. Après un `400`, un `403` ou un `404`, ne dessinez rien, ne
   dites rien et ne redemandez pas sur une minuterie : redemandez quand la
   liste des surfaces change ou quand l'écran est rouvert.
8. **Tailles de `text`.** `sm`, `md`, `lg`, `xl` sont quatre crans de votre
   propre échelle typographique, `md` étant votre texte courant.
9. **`image`.** Dessinez le fichier à une taille de votre choix pour `sm`,
   `md`, `lg` ; `fill` prend la largeur du conteneur ; `auto` est la taille
   propre de l'image, dans les limites du conteneur. `alt` est le nom
   accessible ; un `alt` vide désigne une décoration, cachée à un lecteur
   d'écran.
10. **`layers`.** Une zone aussi large que la surface, au `ratio` donné :
    dans un `grid`, elle prend une rangée à elle seule, et les nœuds qui la
    précèdent et la suivent se partagent les autres rangées. Dessinez les calques dans l'ordre, le premier étant le plus bas. `fill`
    couvre la zone ; toute autre ancre place l'enfant dans ce coin, sur ce
    bord ou au centre, à l'intérieur d'une marge de votre choix, `start` et
    `end` suivant le sens de lecture. Le texte d'un calque se lit sur une
    image : dessinez-le clair, avec une ombre ou un voile, quel que soit
    votre thème ; conservez un ton que le document a demandé. Rognez le
    contenu de la zone à sa forme.
11. **`video`.** Un fond, jamais un lecteur :
    - jouez-la **muette**, en **boucle**, **sans commandes**, mise à
      l'échelle pour couvrir sa boîte ; elle n'est pas un arrêt du focus et
      ne passe jamais en plein écran ni en image dans l'image ;
    - un document en contient une au plus. **Ne la téléchargez que lorsque
      sa surface est visible** (à l'écran, sur l'écran au premier plan), et
      ne téléchargez rien que le document ne nomme pas : aucun préchargement
      des vidéos d'autres états ;
    - **gardez le fichier** (règle de
      [la récupération d'une image](#4-fetch-a-picture)) : un rechargement
      qui nomme la même vidéo doit la réutiliser ;
    - montrez `poster` jusqu'à la première image, et à la place de la vidéo
      chaque fois qu'elle ne joue pas ;
    - arrêtez-la, et **libérez son décodeur**, quand la surface quitte
      l'écran ou qu'un autre écran passe au premier plan ;
    - sur un appareil qui n'a qu'un seul décodeur vidéo matériel (la plupart
      des télévisions), libérez-le **avant** que votre lecteur ouvre un
      film, et ne démarrez pas de vidéo de fond pendant qu'un film joue.
      L'application officielle de télévision retient toutes les vidéos de
      fond depuis l'ouverture de son écran de lecture jusqu'à sa fermeture ;
    - un client qui ne joue aucune vidéo dessine `poster` comme une image,
      ou rien.
    - un **`overlay`** est une seconde boucle dessinée par-dessus les calques qui le précèdent, en mélange `screen` (le noir disparaît, la lumière s'ajoute), découpée au cadre et sans rien mélanger hors de lui. Lisez-le et libérez-le comme la `video`, sans affiche ; hors d'une zone `layers`, ou dans un client qui ne sait pas mélanger, ne dessinez rien. Un document en porte au plus un.
12. **`input`.** Un champ de texte d'une seule ligne, avec son `label`, son
    `placeholder` et sa `value` initiale, limité à 100 caractères, et un
    bouton libellé `submit` quand celui-ci n'est pas vide. La validation
    (par le bouton, ou par la touche du clavier) envoie l'`action` avec le
    texte tapé ajouté à ses `params` sous `name`. Une `action` à `null`
    dessine le champ désactivé. Quand un nouveau document arrive avec une
    autre `value`, montrez celle-là. Sur une télévision, le champ est un
    arrêt du focus : OK ouvre le clavier à l'écran, et le bouton d'envoi
    est l'arrêt suivant.
13. **`options`.** Une liste dans laquelle une ligne est choisie : dessinez
    `label` comme son titre, chaque élément comme une ligne avec son
    `detail` en dessous ou à côté, et marquez les éléments dont `selected`
    est vrai. Chaque élément qui a une action est une commande (un arrêt du
    focus sur une télévision) ; le choisir exécute l'action. Exposez la
    liste à un lecteur d'écran comme un groupe à choix unique.

## Types, champs et versions inconnus { #unknown-types-fields-and-versions }

Le schéma grandit sans casser un client qui suit ces règles. Elles sont les
mêmes pour tous les clients, et le serveur les applique aussi : un client ne
reçoit donc normalement rien qu'il ne connaisse pas. Il doit les appliquer
quand même : un client peut être plus ancien que le serveur auquel il parle.

| Ce que le client rencontre | Ce qu'il fait |
|---|---|
| Un champ qu'il ne connaît pas | Il l'ignore. |
| Un `tone` ou un `layout` qu'il ne connaît pas | Il utilise `default`, `stack`. |
| Un `size`, un `fit`, un `ratio` ou un `anchor` qu'il ne connaît pas | Il utilise le défaut : `md` (texte) ou `auto` (image), `contain`, `16:9`, `center`. |
| Un `type` d'action qu'il ne connaît pas | Il dessine la commande désactivée. |
| Un `type` de nœud qu'il ne connaît pas, avec un champ `fallback` | Il dessine le nœud `fallback` à la place (qui peut lui-même être inconnu et porter un repli). |
| Un `type` de nœud qu'il ne connaît pas, sans `fallback` | Il saute le nœud. Ses voisins sont dessinés. |
| Un document dont la `version` n'est pas une de celles qu'il dessine | Il ne dessine rien pour cette surface. |
| Un `400` qui liste les versions `supported` | Il ne dessine rien pour cette surface, sur ce serveur. |

Un serveur ne sert jamais que la version demandée dans `version`. Un serveur
plus récent qui parle plusieurs versions continue de répondre `version=1` à
un client qui la demande.

La version 1 a déjà grandi ainsi une fois : `image`, `video`, `overlay`, `layers`,
`input`, `options` et le `size` d'un texte ont été ajoutés après sa première
publication. Un client écrit pour les sept premiers types de nœuds dessine
leur `fallback`, ou les saute, et reste correct.

## Vecteurs de conformité { #conformance-vectors }

[`conformance.json`](https://github.com/eveyproject/evey/blob/master/frontend/packages/client/src/sdui/conformance.json) contient
les règles de cette page sous forme de données : une liste de
`{name, input, output}` où `output` est exactement ce que la validation de
`input` doit donner. Le serveur et les applications officielles la rejouent
dans leurs tests, et c'est ce qui les garde d'accord.

Un client qui valide lui-même les documents (recommandé : c'est ce qui rend
un client plus ancien sûr face à un serveur plus récent) peut rejouer le même
fichier. Un client qui se fie à la validation du serveur peut utiliser chaque
`output` comme jeu d'essai de rendu : ensemble, ils contiennent chaque type
de nœud, chaque action et chaque défaut.

Trois plugins de référence produisent de vrais documents avec lesquels
développer et, à eux trois, utilisent tous les types de nœuds :
[`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md) (lecture seule),
[`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md) (des boutons, un
repli) et
[`sdui-weather`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-weather/README.md) (une vidéo
derrière des calques, des images, un champ de texte et des listes
d'options).

## Un exemple complet { #a-complete-example }

```bash
SERVER=https://evey.example.com
AUTH="Authorization: Bearer $TOKEN"

# Les surfaces de l'écran d'accueil.
curl -s "$SERVER/api/v1/plugins" -H "$AUTH" \
  | jq -r '.plugins[] | select(any(.sdui[]; .slot == "home.section")) | .id'

# Le document d'une surface, en tant que télévision.
curl -s "$SERVER/api/v1/plugins/$PLUGIN/sdui/home.section?surface=tv&version=1" -H "$AUTH" | jq

# Un bouton pressé sur la page d'un titre.
curl -s -X POST "$SERVER/api/v1/plugins/$PLUGIN/sdui/media.detail.sidebar/actions?surface=tv&version=1&mediaId=$MEDIA" \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"name": "verdict", "params": {"value": "like"}}' | jq

# Ce qui a été tapé dans un champ de saisie nommé "q", dans les réglages d'un profil.
curl -s -X POST "$SERVER/api/v1/plugins/$PLUGIN/sdui/settings.user.appearance/actions?surface=tv&version=1" \
  -H "$AUTH" -H "Content-Type: application/json" \
  -d '{"name": "search", "params": {"q": "Springfield"}}' | jq

# La vidéo que nomme un document, gardée sur le disque.
curl -s "$SERVER/api/v1/plugins/$PLUGIN/assets/sky/clear-day.mp4" -H "$AUTH" -o clear-day.mp4
```

<!-- sources
routes, query, statuses: internal/adapters/driving/http/plugin_sdui_handler.go - registerPluginSduiRoutes, pluginSduiRequest, writePluginSdui ; internal/adapters/driving/http/plugin_sdui_handler_test.go
admin slots: internal/domain/plugin/slots.go - IsAdminSlot ; internal/adapters/driving/http/plugin_sdui_handler_test.go - TestPluginSdui_AdminSlot
pictures: internal/adapters/driving/http/plugin_asset_handler.go - handlePluginAsset ; internal/domain/sdui/sdui.go - SafeAsset ; internal/app/plugin/sdui_assets.go ; frontend/packages/client/src/sdui/schema.ts - sduiAssetPath
video on first-party clients: frontend/apps/web/src/features/sdui/sduiAssets.ts ; frontend/apps/tv/src/features/sdui/SduiVideo.tsx ; frontend/apps/mobile/src/features/sdui/SduiVideo.tsx ; frontend/packages/client/src/sdui/videoGate.ts ; frontend/apps/tv/app/(auth)/player/[id].tsx - holdSduiVideos
typed values: frontend/packages/client/src/sdui/useSduiSurface.ts - withTypedValues
plugin list: internal/adapters/driving/http/plugin_public_handler.go - publicPlugin
service: internal/app/plugin/sdui_surface.go - Render, Invoke, ErrSduiNotFound, ErrSduiNoAnswer, ErrSduiBadAnswer
schema and rules: internal/domain/sdui/sdui.go - Sanitize, SupportedVersion ; frontend/packages/client/src/sdui/schema.ts ; frontend/packages/client/src/sdui/conformance.json
first-party client behaviour: frontend/packages/client/src/sdui/useSduiSurface.ts - useSduiSurface, sduiViewer, sduiRetryDelay, SDUI_ERROR_BACKOFF_MS, SDUI_ERROR_RETRY_MS, SDUI_REQUEST_TIMEOUT_MS ; frontend/apps/web/src/features/sdui/sduiAssets.ts - useSduiAsset ; frontend/packages/client/src/native/SduiView.tsx
rate limit: cmd/evey/http.go - pluginSduiRL
-->
