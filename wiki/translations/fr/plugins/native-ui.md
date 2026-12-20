---
source_sha: 4e7639fac4ca74f58b243bc6d7182e1ca72933a3c19d06d250107b8908a91154
reviewed: true
---
# Interface native (interface pilotée par le serveur) { #native-interface-server-driven-ui }

Un plugin peut afficher une interface sans embarquer de page web. Il déclare
une *surface* dans un emplacement, et quand un client dessine cet emplacement,
le serveur demande au plugin un **document** : un petit arbre de nœuds (un
panneau, un tableau, un bouton...) écrit en JSON. Chaque client dessine le
document avec ses propres composants : l'application web, le téléphone, la
télévision et les clients tiers.

C'est le moyen d'atteindre tous les écrans avec une seule réponse :

| | Cadre (`frontend`) | Surface native (`sdui`) |
|---|---|---|
| Ce que le plugin embarque | Un module JavaScript, chargé dans un cadre isolé | Rien : il répond à un événement par du JSON |
| Apparence | Celle du plugin | Celle de l'application : thème, polices, anneau de focus |
| Télévision | Un moteur de page caché par widget, lourd sur les petits boîtiers | Des vues natives, pilotées à la télécommande comme le reste de l'application |
| Clients tiers | Ont besoin d'un navigateur embarqué | La dessinent avec leurs propres widgets |
| Liberté | Tout ce qu'une page web sait faire | Les nœuds ci-dessous, rien d'autre |

Choisissez une surface native pour de l'information, des images et quelques
commandes, télévision comprise ; choisissez un cadre pour ce que les nœuds
ci-dessous ne savent pas dessiner. Un plugin peut déclarer les deux, dans des
emplacements différents ou
[dans le même](#both-in-one-slot).

Trois plugins complets se trouvent dans le dépôt et, à eux trois, utilisent
tous les nœuds du schéma :

- [`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md) : un panneau en
  lecture seule (`panel`, `statBar`, `kv`, `table`, `text`, `link`) ;
- [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md) : un panneau
  interactif (`button` et ses trois actions, l'identité du spectateur, un
  repli) ;
- [`sdui-weather`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-weather/README.md) : des images et
  de la saisie (`layers`, `video`, `overlay`, `image`, `input`, `options`), sur l'écran
  d'accueil, dans les réglages de chaque profil et dans l'administration.

## Déclarer une surface { #declare-a-surface }

```yaml title="plugin.yaml"
min_evey_version: "0.1.22"   # le premier serveur qui connaît `sdui`
permissions:
  - api.user                 # facultatif : la requête nomme alors le spectateur
sdui:
  - slot: home.section
  - slot: media.detail.sidebar
```

- Une surface native a besoin d'un backend (`kind: plugin` avec un
  `entrypoint`) : le document vient du processus du plugin. Un thème ne peut
  pas en déclarer.
- Les emplacements qu'une surface native peut remplir sont `home.section`,
  `home.hero`, `library.sidebar`, `media.detail.sidebar`, `sidebar.bottom`,
  `settings.user.appearance` (la page du plugin dans les réglages de chaque
  profil) et `admin.plugin.config` (le panneau propre au plugin dans
  l'administration,
  [dessiné pour les seuls administrateurs](#administration-surfaces)).
- Un emplacement est listé une seule fois sous `sdui`. Il peut aussi être
  listé sous `frontend` : voir [Les deux dans un même emplacement](#both-in-one-slot).
- Pas d'étape de build, et pas d'`external_fetch` pour l'interface. Un
  `web_root` n'est nécessaire qu'à un plugin dont les documents montrent des
  [images](#pictures) : c'est le dossier depuis lequel elles sont servies.

Une surface est une chose à laquelle l'administrateur consent, comme un
cadre : l'écran d'installation la liste, et une surface ajoutée par une mise à
jour attend un administrateur avant que la mise à jour soit appliquée.

## Les deux dans un même emplacement { #both-in-one-slot }

Un plugin peut remplir le même emplacement des deux façons : un module web
sous `frontend` et une surface native sous `sdui`. Un seul des deux est
dessiné, jamais les deux.

```yaml title="plugin.yaml"
min_evey_version: "0.1.24"   # le premier serveur qui accepte un emplacement déclaré des deux façons
web_root: dist
preferred_ui: native         # ou webview, ou auto
frontend:
  - slot: home.section
    src: dist/home.js
sdui:
  - slot: home.section
```

- `preferred_ui` est le choix de l'auteur pour ces emplacements : `native`
  (qui s'applique aussi quand il est absent), `webview` ou `auto`. Il ne change
  rien pour un emplacement déclaré d'une seule façon.
- `auto` laisse le choix à chaque appareil. Une télévision dessine la surface
  native. Ailleurs, le module web est dessiné là où l'appareil le tient, et la
  surface native sur un appareil qui a peu de mémoire, dans un navigateur sans
  WebGL, ou sur un appareil qui n'a pas suivi le module : l'hôte compare les
  images que la page du module demande à celles qu'elle obtient tant qu'elle
  est visible, et une page qui en obtient moins de la moitié de ce que son
  budget d'images permet pendant dix secondes, ou qui est gelée pour son temps
  de calcul, fait dessiner le plugin en natif sur cet appareil, pendant un jour
  la première fois et pendant deux semaines si cela se reproduit. Ce qu'un
  appareil dessine, et pourquoi, est écrit dans le journal du plugin quand cela
  change. Un client antérieur à `auto` dessine le module web.
- L'administrateur peut en décider autrement, plugin par plugin, sur la carte
  du plugin dans l'administration : le choix de l'auteur, natif, le module web
  ou automatique. Son choix est conservé quand le plugin est mis à jour.
- Un client qui ne sait pas dessiner le type choisi dessine l'autre.
  L'application web pour navigateurs de télévision affiche le module web même
  en mode natif ; un client tiers sans navigateur embarqué affiche la surface
  native même en mode webview.
- Ce sont deux interfaces distinctes du même backend. Les valeurs d'un
  spectateur sont partagées quand les deux les gardent dans ses `prefs` : le
  module web par `evey.prefs`, le backend par l'autorisation
  [`viewer`](#answer-the-request) de la requête. Ce que le backend garde dans
  son propre stockage reste à lui.
- Un serveur plus ancien refuse un tel manifeste : indiquez la version dans
  `min_evey_version`.

## Répondre à la requête { #answer-the-request }

Le serveur envoie au plugin un appel `OnEvent` et attend la réponse, comme
pour une requête de métadonnées :

| `event_type` | Quand | Réponse |
|---|---|---|
| `sdui.render` | Un client dessine l'emplacement, ou le recharge | Le document |
| `sdui.action` | Le spectateur a pressé un bouton, choisi une option ou validé un champ de saisie dont l'action est `invoke` | Le nouveau document, dessiné à la place de l'ancien |

`payload_json` est la requête :

```json
{
  "slot": "media.detail.sidebar",
  "schema_version": 1,
  "surface": "tv",
  "locale": "fr",
  "context": { "media_id": "0196f0c2-7d3e-7c55-9a41-2f7f6f1f8a10", "library_id": "" },
  "user": { "id": "0196e9aa-10b2-7e0f-8e0b-51c1c1a6f3d2", "profile_id": "0196e9aa-2c44-7b1a-b0d3-9c2f0e1d4a77" },
  "viewer": "q3J0Yk1uV2s4dE5aR2hMc1pvQ2VjVzNyX2x0bUNkR0E",
  "action": { "name": "verdict", "params": { "value": "like" } }
}
```

| Champ | Signification |
|---|---|
| `slot` | L'emplacement en cours de dessin. Un même plugin peut en remplir plusieurs. |
| `schema_version` | La version du schéma que le serveur attend en retour : `1`. |
| `surface` | Qui dessine : `web`, `mobile`, `tv` ou `other` (un client tiers qui ne l'a pas dit). Une indication sur la quantité à afficher, jamais une raison de changer de format. |
| `locale` | La langue du spectateur. |
| `context.media_id` | Le titre à l'écran, dans `media.detail.sidebar` ; vide ailleurs. |
| `context.library_id` | La bibliothèque à l'écran, dans `library.sidebar` ; vide ailleurs. |
| `user` | Les identifiants de l'utilisateur et du profil qui regardent. Présent seulement quand le plugin détient la permission `api.user`. |
| `viewer` | Une autorisation sur les `prefs` du spectateur, présente seulement quand le plugin détient la permission `prefs`. Passée en `viewer` à `GetData`, `SetData`, `DeleteData` ou `ListDataKeys`, elle atteint les valeurs que le module web du plugin garde pour ce spectateur. Elle ne nomme personne et expire dès que le plugin a répondu. |
| `action` | Seulement dans `sdui.action` : le `name` et les `params` de la commande. Un [champ de saisie](#input) ajoute à `params` ce que le spectateur a tapé, sous son propre nom. |

La réponse est une réponse d'événement avec `handled: true` et le document
dans `result_json` :

```js
OnEvent(call, callback) {
  if (call.request.event_type !== "sdui.render") return callback(null, { handled: false });
  const request = JSON.parse(call.request.payload_json || "{}");
  const doc = {
    version: 1,
    nodes: [{ type: "panel", title: "Hello", children: [{ type: "text", value: `Drawn on ${request.surface}` }] }],
  };
  callback(null, { handled: true, result_json: JSON.stringify(doc) });
}
```

Règles de l'échange :

- **Cinq secondes.** Un emplacement est dessiné pendant qu'un écran s'ouvre.
  Passé cinq secondes, le client apprend que le plugin n'a pas répondu.
  Répondez avec ce que le plugin détient déjà, et laissez un `refresh`
  apporter le reste. Un client qui n'a pas reçu de réponse garde le document
  qu'il avait, le dit en une courte ligne, et redemande deux secondes plus
  tard, puis de moins en moins souvent : un plugin qu'Evey avait mis en
  sommeil est réveillé par la requête et répond à la suivante.
- **Un spectateur à la fois.** Un client garde un document pour le profil
  qui l'a demandé et pour personne d'autre, envoie une action par appui, et
  dessine la réponse à une action par-dessus tout rechargement qui était
  encore en route.
- **Rien à afficher** se dit `handled: false`, ou un document sans nœud :
  l'emplacement ne prend aucune place.
- **Une action est une entrée.** Un client renvoie le `name` et les `params`
  que le document a donnés au bouton, mais un client peut envoyer n'importe
  quoi. Vérifiez le nom, vérifiez chaque paramètre, et répondez le document
  tel qu'il est désormais.
- **Le document vaut pour une requête.** Le serveur n'en garde aucun : chaque
  dessin redemande, et rien n'est mis en cache entre spectateurs.
- La réponse est limitée à 1 Mio.

### À qui sont les permissions { #whose-permissions }

Le contexte est vérifié avant que le plugin soit interrogé. Un `media_id` ou
un `library_id` n'arrive au plugin que si le spectateur peut l'ouvrir :
l'élément existe, sa bibliothèque fait partie des siennes, et le contrôle
parental de son profil le laisse passer. Une requête qui nomme autre chose
reçoit un `404`, comme une surface qui n'existe pas, et le plugin n'entend
rien.

Cette vérification couvre le contexte et rien d'autre. **Chaque appel que le
plugin fait à l'hôte s'exécute avec les permissions du plugin, pas celles du
spectateur.** `GetMediaItem`, `ListMediaItems` ou `SearchMedia` répondent ce
que `api.library` accorde au plugin : toutes les bibliothèques, quels que
soient les accès du spectateur, et des titres que son contrôle parental
masquerait. L'hôte ne sait pas pour quel spectateur un appel est fait.

Un document qui montre plus que le contexte de la requête relève donc de la
responsabilité du plugin :

- Montrez librement le `media_id` et le `library_id` de la requête : le
  spectateur a été vérifié pour eux.
- Tout ce qui est lu d'autre auprès de l'hôte (une liste, une recherche, une
  autre bibliothèque, un élément nommé par les `params` d'une action) ne doit
  pas mettre de titres, d'images ni de chiffres sur un élément précis dans un
  document, sauf si tous les spectateurs du serveur peuvent les voir. Des
  totaux sur une bibliothèque entière en disent peu ; une liste de titres dit
  ce dont un profil a été tenu à l'écart.
- Les `params` d'une action viennent du client. Un identifiant qui s'y trouve
  n'a **pas** été vérifié : ne le lisez pas auprès de l'hôte pour en montrer
  le résultat.

Il en va de même pour ce qu'un plugin **écrit**. `SetData` et `SetConfig`
s'exécutent en tant que plugin : l'hôte ne demande pas si le spectateur a le
droit de changer la valeur. Rangez ce qui appartient à un spectateur dans ses
`prefs`, par l'autorisation `viewer` de la requête (ou sous une clé faite à
partir du `user` de la requête), et n'écrivez une valeur commune à tout le
serveur que pour une action qui vient d'une surface d'administration.

### Surfaces d'administration { #administration-surfaces }

Une surface dans un emplacement dont le nom commence par `admin.` est
destinée aux administrateurs : le serveur ne la dessine, et n'accepte ses
actions, que pour un administrateur. Toute autre personne reçoit un `404`,
comme pour une surface qui n'existe pas, et le plugin n'entend rien. Dans un
tel emplacement, et seulement là, le `slot` de la requête est donc la preuve
qu'un administrateur agit.

Un plugin qui remplit à la fois `settings.user.appearance` et
`admin.plugin.config` lit donc `slot` avant d'appliquer une action :

```js
// Le choix propre à un profil, depuis les réglages du profil.
if (request.slot === "settings.user.appearance") await setData(`place:${request.user.profile_id}`, value);
// Le défaut du serveur, depuis l'administration seulement.
if (request.slot === "admin.plugin.config") await setConfig("city", value);
```

`SetConfig` écrit une clé du `config_schema` du plugin, validée comme le
formulaire de l'administration ; le formulaire généré et la surface montrent
alors la même valeur. Un plugin qui remplit `admin.plugin.config` voit sa
surface dessinée à la place de ce formulaire.

## Le document { #the-document }

```json
{
  "version": 1,
  "layout": "stack",
  "refresh": 60,
  "nodes": [ { "type": "text", "value": "Hello" } ]
}
```

| Champ | Valeur | Défaut |
|---|---|---|
| `version` | `1`. Un document d'une autre version n'est pas dessiné. | `1` |
| `layout` | `stack` : les nœuds l'un sous l'autre. `grid` : côte à côte là où il y a la place (le web, la télévision) ; le téléphone les empile. Une zone `layers` prend toujours une rangée à elle seule. | `stack` |
| `refresh` | Secondes entre deux rechargements automatiques tant que la surface est à l'écran, de 10 à 3600. `0` : jamais. | `0` |
| `nodes` | Les nœuds, de haut en bas. | aucun |

Le serveur valide le document avant qu'un client le voie, et corrige plutôt
que de refuser : une valeur fausse prend son défaut, une valeur trop grande
est coupée. Ce qui est validé :

- toute valeur visible est du **texte brut**. Le balisage s'affiche tel qu'il
  est tapé ; le schéma ne connaît ni HTML, ni Markdown, ni couleur ;
- une **image** est un fichier du plugin, nommé par son chemin : jamais une
  adresse. Voir [Images](#pictures) ;
- un nombre là où du texte est attendu est écrit en chiffres décimaux ; toute
  autre valeur devient vide ;
- un **ton** est l'un de `default`, `accent`, `ok`, `warn`, `muted`.
  L'application choisit la couleur ;
- une **cible** (`to`) est un écran de l'application : un chemin sous `/home`,
  `/library`, `/media`, `/player`, `/settings` ou `/search`, fait de lettres,
  de chiffres et de `/ . _ ~ -`. Une URL, une chaîne de requête ou `..` n'est
  pas une cible : la commande est alors dessinée comme du texte, ou désactivée.

## Nœuds { #nodes }

### panel { #panel }

Une boîte titrée qui contient d'autres nœuds.

```json
{ "type": "panel", "title": "Library", "subtitle": "All libraries", "children": [ ] }
```

| Champ | Valeur |
|---|---|
| `title`, `subtitle` | Texte, facultatif. |
| `children` | Des nœuds. Les panneaux s'imbriquent sur six niveaux ; les enfants plus profonds sont écartés. |

### text { #text }

Un paragraphe.

```json
{ "type": "text", "value": "Nothing here yet.", "tone": "muted", "size": "md" }
```

`size` vaut `sm`, `md` (le défaut), `lg` ou `xl` : des crans de l'échelle
typographique de l'application, pas une mesure. `weight` vaut `regular`
(le défaut) ou `bold`.

### kv { #kv }

Des valeurs étiquetées, une par ligne.

```json
{ "type": "kv", "pairs": [ { "k": "Films", "v": "120", "tone": "accent" } ] }
```

### table { #table }

Des lignes de cellules sous des titres de colonnes. Une ligne avec un `to` est
une commande : un clic, un appui ou OK sur la télécommande ouvre la cible.

```json
{
  "type": "table",
  "columns": ["Kind", "Titles"],
  "rows": [ { "cells": ["Films", "120"], "tone": "default", "to": "/library/0196e9ab-55d0-7a3c-93f1-0b6d2a4c8e19" } ]
}
```

| Champ | Valeur |
|---|---|
| `columns` | Jusqu'à 12 titres. |
| `rows[].cells` | Jusqu'à 12 cellules. |
| `rows[].tone` | Facultatif. |
| `rows[].to` | Cible facultative. |

### statBar { #statbar }

Des barres étiquetées, chacune remplie en proportion de son propre maximum.

```json
{ "type": "statBar", "items": [ { "label": "Films", "value": 120, "max": 200 } ] }
```

`value` et `max` sont des nombres ; `max` vaut au moins 1, et une barre ne
dépasse jamais le plein.

### link { #link }

Une ligne qui ouvre un écran de l'application.

```json
{ "type": "link", "label": "Open the library", "to": "/library/0196e9ab-55d0-7a3c-93f1-0b6d2a4c8e19", "tone": "accent" }
```

### button { #button }

Une commande avec une action.

```json
{ "type": "button", "label": "I liked it", "tone": "accent", "action": { "type": "invoke", "name": "verdict", "params": { "value": "like" } } }
```

| Action | Effet |
|---|---|
| `{ "type": "invoke", "name": "...", "params": { } }` | Le plugin reçoit `sdui.action` et répond le nouveau document. `name` commence par une lettre, puis des lettres, des chiffres, `.`, `_` ou `-`, 64 caractères au plus. `params` est une table plate de textes, 16 entrées au plus, avec des noms de la même forme. |
| `{ "type": "refresh" }` | Le client redemande le document (`sdui.render`). |
| `{ "type": "navigate", "to": "/search" }` | Le client ouvre un de ses propres écrans. Le plugin n'en sait rien. |

Un bouton dont l'action manque ou n'est pas comprise est dessiné désactivé.
Tant qu'un `invoke` est en route, les commandes de la surface sont retenues.

### image { #image }

Une image du plugin.

```json
{ "type": "image", "src": "moon/8.png", "alt": "Full moon", "fit": "contain", "size": "md", "rev": "" }
```

| Champ | Valeur |
|---|---|
| `src` | Le fichier, sous forme de chemin sous le `web_root` du plugin. Voir [Images](#pictures). |
| `alt` | Ce que montre l'image, pour un lecteur d'écran. Vide pour une décoration. |
| `fit` | `contain` (le défaut) : l'image entière. `cover` : elle remplit sa boîte, rognée. |
| `size` | `auto` (le défaut), `sm`, `md`, `lg` : des crans que l'application choisit. `fill` : la largeur de son conteneur. |
| `rev` | Révision facultative du fichier. Voir [Images](#pictures). |

### video { #video }

Une vidéo courte, muette, en boucle : un fond animé, pas un film.

```json
{ "type": "video", "src": "sky/clear-day.mp4", "poster": "sky/clear-day.jpg", "alt": "Clear sky" }
```

| Champ | Valeur |
|---|---|
| `src` | Un fichier MP4 sous le `web_root` du plugin, encodé en H.264. |
| `poster` | Image facultative montrée jusqu'à ce que la vidéo joue, et à sa place partout où elle ne joue pas. |
| `alt`, `rev` | Comme pour une image. |

Elle joue toujours muette, en boucle, sans commandes, et ne prend aucun
focus. Un document porte **une seule** vidéo ; une seconde est remplacée par
son `fallback`. Nommez la vidéo de l'état dans lequel se trouve le document
(le ciel de cette heure), pas une vidéo par état : un client télécharge ce
que le document nomme et rien d'autre.

### overlay { #overlay }

Une courte vidéo muette en boucle, dessinée en `screen` par-dessus les calques qui la précèdent : son noir disparaît et sa lumière s'ajoute à l'image. De la pluie ou de la neige filmée seule sur fond noir, posée sur un ciel.

```json
{ "type": "overlay", "src": "fx/rain.mp4", "blend": "screen" }
```

| Champ | Valeur |
|---|---|
| `src` | Un fichier MP4 sous le `web_root` du plugin, encodé en H.264, clair sur fond noir. |
| `blend` | `screen`, le seul mélange ; toute autre valeur se lit `screen`. |
| `rev` | Comme pour une image. |

Elle n'est dessinée que comme calque d'une zone `layers`, par-dessus ce qui la précède, et se lit comme une `video` : muette, en boucle, sans affiche. Un document porte **un seul** overlay ; un second est remplacé par son `fallback`. Un client qui ne le connaît pas le saute : l'image dessous s'affiche telle quelle. Séparées du ciel, les trois mêmes boucles de pluie et de neige servent tous les ciels d'un plugin, au lieu que chaque ciel porte la sienne.

### layers { #layers }

Une zone dont les enfants sont dessinés les uns sur les autres : un fond, et
ce qui se lit par-dessus.

```json
{
  "type": "layers",
  "ratio": "3:1",
  "layers": [
    { "anchor": "fill", "child": { "type": "video", "src": "sky/clear-day.mp4", "poster": "sky/clear-day.jpg" } },
    { "anchor": "top-end", "child": { "type": "image", "src": "sun.png", "alt": "Sun", "size": "lg" } },
    { "anchor": "start", "child": { "type": "text", "value": "7 °C", "size": "xl" } }
  ]
}
```

| Champ | Valeur |
|---|---|
| `ratio` | La forme de la zone : `16:9` (le défaut), `21:9`, `32:9`, `4:3`, `3:1` ou `1:1`. Sa largeur est celle de la surface. Dans `home.section`, la zone prend la hauteur que l'accueil donne à chaque plugin, module web compris, et le ratio ne s'applique pas. |
| `layers` | Jusqu'à 12 calques, le premier étant le plus bas. |
| `layers[].anchor` | Où se place l'enfant : `fill` (couvre la zone), `top-start`, `top`, `top-end`, `start`, `center` (le défaut), `end`, `bottom-start`, `bottom`, `bottom-end`. `start` et `end` suivent le sens de lecture. |
| `layers[].child` | Un seul nœud : `text`, `image`, `video`, `overlay`, `kv`, `statBar`, `link` ou `button`. |

Les calques qui partagent une ancre se placent l'un sous l'autre, dans leur
ordre : une température avec la ville dessous, ce sont deux calques `top-end`.

Il n'y a pas de coordonnées : une ancre nomme un coin, un bord ou le centre,
et l'application garde une marge. Le texte posé sur une image est dessiné
clair avec une ombre, quel que soit le thème : gardez donc l'image qui se
trouve dessous assez sombre pour qu'il reste lisible.

### input { #input }

Un champ de texte dont la valeur est envoyée au plugin.

```json
{ "type": "input", "name": "q", "label": "Change city", "placeholder": "City name", "value": "", "submit": "Search", "action": { "type": "invoke", "name": "search" } }
```

| Champ | Valeur |
|---|---|
| `name` | Le nom sous lequel la valeur tapée est envoyée. Même forme que le nom d'un paramètre d'action. |
| `label`, `placeholder` | Texte. |
| `value` | Ce que contient le champ quand le document est dessiné, 100 caractères au plus. |
| `submit` | Le libellé du bouton qui l'envoie. Sans libellé, c'est la touche du clavier qui l'envoie. |
| `action` | Une action `invoke`. Rien d'autre n'est accepté : un champ de saisie qui n'en a pas est dessiné désactivé. |

Quand le spectateur valide, le plugin reçoit `sdui.action` avec les `params`
de l'action et le texte tapé ajouté sous `name` : ici
`{ "name": "search", "params": { "q": "Springfield" } }`. Le texte est celui
du spectateur : 100 caractères au plus, et n'importe quoi dedans. Répondez le
nouveau document avec la `value` du champ réglée sur ce qui a été cherché, et
les résultats en dessous.

### options { #options }

Une liste dans laquelle le spectateur choisit une ligne.

```json
{
  "type": "options",
  "label": "Choose a city",
  "items": [
    { "label": "Springfield", "detail": "Illinois, United States", "selected": true, "action": { "type": "invoke", "name": "city", "params": { "lat": "39.80172", "lon": "-89.64371" } } }
  ]
}
```

| Champ | Valeur |
|---|---|
| `label` | Texte, facultatif : ce qui est en train d'être choisi. |
| `items[].label` | La ligne. |
| `items[].detail` | Seconde ligne facultative : ce qui distingue deux lignes de même libellé. |
| `items[].selected` | `true` sur la ligne en vigueur. |
| `items[].action` | Exécutée quand la ligne est choisie. Une ligne qui n'en a pas est dessinée désactivée. |

## Images { #pictures }

Un `image` et un `video` nomment un **fichier du plugin**, par son chemin
sous le `web_root` du plugin :

```yaml title="plugin.yaml"
web_root: assets          # assets/sky/clear-day.mp4 se nomme "sky/clear-day.mp4"
```

- Un chemin est fait de noms composés de lettres, de chiffres et de `. _ -`,
  séparés par des `/`. Une adresse (`https://...`, `//host/...`, `data:`), un
  `/` en tête, une chaîne de requête ou `..` n'est pas un chemin : le nœud
  est remplacé par son `fallback`, ou écarté. Un document ne peut pas faire
  récupérer quoi que ce soit à un client auprès d'un autre hôte.
- Une image est un PNG, un JPEG ou un WebP de **2 Mio** au plus. Une vidéo
  est un MP4 dont l'image est en **H.264**, de **3 Mio** au plus. Le serveur
  ouvre le fichier avant que le document parte : un fichier absent, trop
  lourd ou d'une autre nature est remplacé par son `fallback`, ou écarté.
- Evey sert le fichier au spectateur connecté. Les clients gardent ce qu'ils
  ont téléchargé : un document qui nomme à nouveau le même fichier ne coûte
  rien.
- **Un fichier est le même pour tout le monde.** Tout spectateur connecté
  peut le récupérer, et une télévision ou un téléphone le garde pour la
  personne qui utilisera l'appareil ensuite. Ce qui est personnel va dans le
  document, jamais dans un fichier.
- **`rev`** leur dit quand le récupérer à nouveau. Un fichier dont le contenu
  change sous le même nom (une image que le plugin réécrit) porte un `rev`
  qui change avec lui : des lettres, des chiffres et `. _ -`, 32 caractères
  au plus.

**Une image que le plugin fabrique.** Le dossier du plugin lui appartient :
il peut écrire un fichier sous son `web_root` pendant qu'il tourne (un
graphique qu'il a tracé, une photo qu'il a lue par le `Fetch` de l'hôte),
puis le nommer comme n'importe quel autre, avec un `rev`. Le serveur le
vérifie comme les fichiers du paquet.

**Gardez les vidéos légères.** Une boucle de fond, ce sont quelques secondes
de formes douces dans une taille modeste (640 par 360 suffit derrière du
texte), encodées pour le web : H.264, pas de piste audio, l'index au début du
fichier (`-movflags +faststart` avec ffmpeg). La plupart tiennent dans
quelques centaines de kilo-octets. Dessinez-les de sorte que la dernière
image s'enchaîne avec la première.

## Limites { #limits }

| Quoi | Limite |
|---|---|
| Nœuds dans un document | 250 |
| Imbrication des panneaux | 6 niveaux |
| Texte | 500 caractères par valeur |
| Enfants, paires, lignes, éléments | 100 par nœud |
| Colonnes, cellules par ligne | 12 |
| Paramètres d'un `invoke` | 16 |
| Calques dans un nœud `layers` | 12 |
| Vidéos dans un document | 1 |
| Un fichier vidéo | 3 Mio, H.264 dans un MP4 |
| Un fichier image | 2 Mio, PNG, JPEG ou WebP |
| Le chemin d'une image | 200 caractères |
| La valeur d'un `input` | 100 caractères |
| `refresh` | 10 à 3600 secondes |

Au-delà d'une limite, le document est coupé, pas refusé.

## Versions et clients plus anciens { #versions-and-older-clients }

Le schéma ne fait que grandir. Au sein de la version 1, un serveur et des
applications plus récents peuvent connaître plus de types de nœuds et plus de
champs que ceux de cette page, et chaque client suit les mêmes règles pour ce
qu'il ne connaît pas :

- un **champ inconnu** est ignoré ;
- une **valeur inconnue** de `tone`, `layout`, `size`, `fit`, `ratio` ou
  `anchor` prend le défaut ;
- une **action inconnue** laisse sa commande désactivée ;
- un **type de nœud inconnu** est remplacé par son `fallback` quand il en
  porte un, et écarté sinon.

`fallback` est la façon dont un plugin utilise un nœud plus récent sans
laisser un trou chez les clients plus anciens :

```json
{ "type": "gauge", "value": 2, "max": 2, "fallback": { "type": "text", "value": "Score: 2 / 2" } }
```

Un client qui connaît `gauge` le dessine ; tout autre dessine le texte. Un
repli peut porter son propre repli.

`image`, `video`, `overlay`, `layers`, `input`, `options`, le `size` et le `weight`
d'un texte, et les calques empilés sur une ancre ont rejoint la version 1 après sa première publication. Une application
antérieure suit les règles ci-dessus : donnez à chacun de ces nœuds un
`fallback` quand la surface doit quand même dire quelque chose à cet endroit
(les chiffres d'une zone `layers` sous forme de `panel`, un `video` sous
forme de son `image` fixe).

Un changement auquel les clients plus anciens ne survivraient pas serait une
version 2. Le `schema_version` de la requête dit quelle version le serveur
attend ; répondez celle-là. Un document qui déclare une autre version est
refusé par le serveur et n'est dessiné par aucun client.

## Sur chaque écran { #on-each-screen }

- **Web** : une disposition `grid` place les panneaux côte à côte, une zone
  `layers` sur une rangée à elle seule. Les liens et les lignes sont de vrais
  liens (ils s'ouvrent dans un nouvel onglet à la
  demande). Une vidéo est récupérée quand le défilement amène sa surface à
  l'écran, et se met en pause dès qu'elle en sort ; un spectateur qui a
  demandé à son système de réduire les animations voit l'image d'attente.
- **Téléphone** : les nœuds sont empilés, les commandes sont des cibles
  tactiles, un lecteur d'écran lit le libellé de chaque commande. Une vidéo
  joue tant que son écran est au premier plan et que sa surface est visible.
- **Télévision** : une disposition `grid` place jusqu'à trois nœuds côte à
  côte, une zone `layers` sur une rangée à elle seule ; tout autre document
  est empilé. Chaque lien, ligne navigable, bouton, option et champ de saisie
  est un arrêt pour la télécommande, dans l'ordre du document ; un document
  sans commande ne prend aucun focus. La page défile jusqu'à la commande qui
  tient le focus et vers rien d'autre : une zone qui ne contient aucune
  commande peut rester hors de l'écran, mettez donc une commande dans ce qui
  doit être vu (l'exemple météo déplace son bouton de rechargement dans le
  ciel quand `surface` vaut `tv`). OK
  sur un champ de saisie ouvre le clavier à l'écran, dont la touche de
  recherche envoie le texte. Gardez peu de commandes et des libellés courts.
  Une vidéo ne tient le décodeur vidéo de l'appareil que tant que son écran
  est au premier plan : il est rendu avant qu'un film démarre, et l'image
  d'attente la remplace entre-temps. Les cibles sous `/media`, `/library` et `/player`, ainsi
  que `/home`, `/search` et `/settings`, ouvrent l'écran correspondant ; un
  chemin plus profond des réglages ne mène nulle part sur la télévision.
- L'application web pour navigateurs de télévision ne dessine que les cadres :
  un plugin qui ne déclare que des surfaces natives n'y affiche rien. Un
  emplacement déclaré [des deux façons](#both-in-one-slot) y affiche son
  module web.

## Le tester { #test-it }

`surface.js`, dans les trois exemples, construit le document à partir de
données simples, sans dépendance : il tourne donc sous n'importe quel lanceur
de tests, sans serveur. Pour voir ce que le serveur fait d'un document,
installez le plugin et lisez ce qu'un client reçoit :

```bash
curl -s "$SERVER/api/v1/plugins/$PLUGIN_ID/sdui/home.section" -H "Authorization: Bearer $TOKEN" | jq
```

Les [vecteurs de conformité](../api/native-ui-client.md#conformance-vectors)
listent, cas par cas, ce que la validation fait d'un document.

<!-- sources
manifest: internal/domain/plugin/model.go - PluginManifest.Sdui, validateSdui, validateWebRoot, SlotNames ; internal/domain/plugin/slots.go - SduiSlots, IsAdminSlot ; internal/domain/plugin/sdui_manifest_test.go
admin slots: internal/adapters/driving/http/plugin_sdui_handler.go - pluginSduiRequest ; internal/adapters/driving/http/plugin_sdui_handler_test.go - TestPluginSdui_AdminSlot
pictures: internal/domain/sdui/sdui.go - SafeAsset, MaxVideoBytes, MaxImageBytes, MaxVideos ; internal/app/plugin/sdui_assets.go - SduiAssetDir.Check, isH264MP4 ; internal/app/plugin/sdui_assets_test.go ; internal/adapters/driving/http/plugin_asset_handler.go
input, options: frontend/packages/client/src/sdui/useSduiSurface.ts - withTypedValues
video on each client: frontend/apps/web/src/features/sdui/sduiAssets.ts ; frontend/apps/tv/src/features/sdui/SduiVideo.tsx ; frontend/packages/client/src/sdui/videoGate.ts ; frontend/apps/tv/app/(auth)/player/[id].tsx - holdSduiVideos
consent: internal/app/plugin/permissions.go - DiffSlots ; internal/app/plugin/sdui_escalation_internal_test.go
events, payload, timeout: internal/app/plugin/sdui_surface.go - SduiRenderEvent, SduiActionEvent, sduiPayload, sduiAskTimeout ; internal/app/plugin/sdui_surface_test.go
schema, limits, validation: internal/domain/sdui/sdui.go - Sanitize, SafePath, NodeTypes ; frontend/packages/client/src/sdui/schema.ts - sanitizeSduiDocument ; frontend/packages/client/src/sdui/conformance.json
renderers: frontend/apps/web/src/features/sdui/SduiRenderer.tsx ; frontend/packages/client/src/native/SduiView.tsx ; frontend/apps/tv/src/features/sdui/SduiSurface.tsx - tvSduiNavTarget ; frontend/apps/mobile/src/features/sdui/SduiSurface.tsx
examples: frontend/packages/client/src/sdui/examplePlugins.test.ts ; frontend/packages/client/src/sdui/weatherExample.test.ts
decision: docs/adr/0021-plugins-on-tv.md
-->
