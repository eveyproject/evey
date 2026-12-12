---
source_sha: 04cd7d2456c20c24af05a0fee7d01a8c706679b1c8ab975c90f2ec2b6844453e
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
      "sdui": [ { "slot": "home.section" }, { "slot": "library.sidebar" } ]
    }
  ]
}
```

La liste contient les plugins activés. `sdui` nomme les emplacements qu'un
plugin remplit avec une surface native ; c'est toujours un tableau.
`frontend` liste des modules web destinés à un cadre isolé : un client sans
navigateur embarqué l'ignore.

Un emplacement est un endroit de l'application :

| Emplacement | Où le dessiner | Contexte à envoyer |
|---|---|---|
| `home.section` | Une section de l'écran d'accueil | aucun |
| `home.hero` | Le haut de l'écran d'accueil | aucun |
| `library.sidebar` | À côté ou en dessous du contenu d'une bibliothèque | `libraryId` |
| `media.detail.sidebar` | Sur la page d'un film, d'une série ou d'un épisode | `mediaId` |
| `sidebar.bottom` | Le pied de la navigation principale | aucun |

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

### 3. Envoyer un bouton pressé { #3-send-a-pressed-button }

Seulement pour un bouton dont l'action est `invoke` :

```http
POST /api/v1/plugins/{id}/sdui/{slot}/actions?surface=tv&version=1&mediaId={mediaId}
Content-Type: application/json

{ "name": "verdict", "params": { "value": "like" } }
```

Envoyez le `name` et les `params` de l'action du bouton, inchangés, avec les
mêmes paramètres d'URL que pour la récupération. La réponse est le nouveau
document de la surface, au même format : dessinez-le à la place de l'ancien.
Le corps est limité à 16 Kio.

### Statuts { #statuses }

| Statut | Signification | Que faire |
|---|---|---|
| `200` | Le document. | Le dessiner. |
| `400` | Une requête mal formée. Avec `{"message": "unsupported schema version", "supported": [1]}` : le serveur ne parle pas la `version` envoyée. | Ne pas réessayer. Ne rien dessiner. |
| `401` | Le jeton de session manque ou a expiré. | Renouveler le jeton, réessayer une fois. |
| `404` | Pas de telle surface : le plugin a disparu, est désactivé, arrêté, ou ne remplit plus cet emplacement. | Retirer la surface ; récupérer à nouveau la liste des plugins. |
| `429` | Trop de requêtes. | Attendre avant la prochaine récupération. |
| `502` | Le plugin a répondu un document que le serveur ne peut pas servir. | Afficher une courte ligne « chargement impossible » ; réessayer plus tard. |
| `504` | Le plugin n'a pas répondu en cinq secondes. | De même. |

Les réponses ne peuvent jamais être mises en cache (`Cache-Control: no-store`) : un
document dépend du spectateur.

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

La version 1 compte sept types de nœuds. Leurs champs sont décrits dans la
[référence des nœuds](../plugins/native-ui.md#nodes) ; tels qu'ils sont
servis, ce sont :

| `type` | Champs |
|---|---|
| `panel` | `title`, `subtitle` : texte. `children` : nœuds. |
| `text` | `value` : texte. `tone`. |
| `kv` | `pairs` : liste de `{k, v, tone}`. |
| `table` | `columns` : liste de textes. `rows` : liste de `{cells, tone, to}`. |
| `statBar` | `items` : liste de `{label, value, max}` ; des nombres, `max` au moins 1. |
| `link` | `label` : texte. `to` : cible. `tone`. |
| `button` | `label` : texte. `tone`. `action` : une action ou `null`. |

- **Le texte** est du texte brut de 500 caractères au plus. Ne l'interprétez
  jamais comme du balisage.
- **`tone`** vaut `default`, `accent`, `ok`, `warn` ou `muted`. Associez
  chacun à une couleur de votre thème. Le schéma ne transporte aucune couleur.
- **Une cible** (`to`) est soit vide, soit un chemin de l'application :
  `/home`, `/search`, `/settings` et ce qui se trouve dessous,
  `/library/{id}`, `/media/{id}`, `/player/{id}`. Associez-la à votre propre
  écran pour cette chose. Ce n'est jamais une URL.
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
   aucun arrêt du focus à un document sans commande.
3. **Navigation.** Sur un `link`, une ligne ou une action `navigate`, ouvrez
   votre écran pour la cible. Si votre application n'a pas d'écran pour elle,
   ne faites rien.
4. **Action `refresh`.** Récupérez à nouveau le document.
5. **Action `invoke`.** Envoyez-la, retenez les boutons de la surface jusqu'à
   l'arrivée de la réponse, dessinez le document répondu. En cas d'erreur,
   gardez le document qui est à l'écran.
6. **Rechargement automatique.** Tant que la surface est visible et que
   `refresh` n'est pas `0`, récupérez à nouveau toutes les `refresh` secondes.
   Arrêtez quand elle quitte l'écran. Gardez le document courant à l'écran
   pendant que le suivant charge, et gardez le focus où il est quand la
   commande sur laquelle il se trouve existe encore.
7. **Échec.** Une surface qui ne se charge pas prend une courte ligne, ou
   rien ; elle ne bloque jamais l'écran où elle se trouve. Ne réessayez pas
   plus souvent que toutes les 30 secondes.

## Types, champs et versions inconnus { #unknown-types-fields-and-versions }

Le schéma grandit sans casser un client qui suit ces règles. Elles sont les
mêmes pour tous les clients, et le serveur les applique aussi : un client ne
reçoit donc normalement rien qu'il ne connaisse pas. Il doit les appliquer
quand même : un client peut être plus ancien que le serveur auquel il parle.

| Ce que le client rencontre | Ce qu'il fait |
|---|---|
| Un champ qu'il ne connaît pas | Il l'ignore. |
| Un `tone` ou un `layout` qu'il ne connaît pas | Il utilise `default`, `stack`. |
| Un `type` d'action qu'il ne connaît pas | Il dessine le bouton désactivé. |
| Un `type` de nœud qu'il ne connaît pas, avec un champ `fallback` | Il dessine le nœud `fallback` à la place (qui peut lui-même être inconnu et porter un repli). |
| Un `type` de nœud qu'il ne connaît pas, sans `fallback` | Il saute le nœud. Ses voisins sont dessinés. |
| Un document dont la `version` n'est pas une de celles qu'il dessine | Il ne dessine rien pour cette surface. |
| Un `400` qui liste les versions `supported` | Il ne dessine rien pour cette surface, sur ce serveur. |

Un serveur ne sert jamais que la version demandée dans `version`. Un serveur
plus récent qui parle plusieurs versions continue de répondre `version=1` à
un client qui la demande.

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

Deux plugins de référence produisent de vrais documents avec lesquels
développer et, à eux deux, utilisent tous les types de nœuds :
[`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md) (lecture seule) et
[`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md) (des boutons, un
repli).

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
```

<!-- sources
routes, query, statuses: internal/adapters/driving/http/plugin_sdui_handler.go - registerPluginSduiRoutes, pluginSduiRequest, writePluginSdui ; internal/adapters/driving/http/plugin_sdui_handler_test.go
plugin list: internal/adapters/driving/http/plugin_public_handler.go - publicPlugin
service: internal/app/plugin/sdui_surface.go - Render, Invoke, ErrSduiNotFound, ErrSduiNoAnswer, ErrSduiBadAnswer
schema and rules: internal/domain/sdui/sdui.go - Sanitize, SupportedVersion ; frontend/packages/client/src/sdui/schema.ts ; frontend/packages/client/src/sdui/conformance.json
first-party client behaviour: frontend/packages/client/src/sdui/useSduiSurface.ts - useSduiSurface, SDUI_ERROR_RETRY_MS ; frontend/packages/client/src/native/SduiView.tsx
rate limit: cmd/evey/http.go - pluginSduiRL
-->
