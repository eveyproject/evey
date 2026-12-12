---
source_sha: 32a250afc2e596d1919a29567deccd731f0a54987d87c34a4d4e7e91a0db1c2b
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

Choisissez un cadre pour un widget riche et animé ; choisissez une surface
native pour de l'information et quelques commandes. Un plugin peut déclarer
les deux, dans des emplacements différents.

Deux plugins complets se trouvent dans le dépôt et, à eux deux, utilisent tous
les nœuds du schéma :

- [`sdui-library-stats`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-library-stats/README.md) : un panneau en
  lecture seule (`panel`, `statBar`, `kv`, `table`, `text`, `link`) ;
- [`sdui-watch-notes`](https://github.com/eveyproject/evey/blob/master/examples/plugins/sdui-watch-notes/README.md) : un panneau
  interactif (`button` et ses trois actions, l'identité du spectateur, un repli).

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
  `home.hero`, `library.sidebar`, `media.detail.sidebar` et `sidebar.bottom`.
- Un emplacement est listé une seule fois, et pas à la fois sous `sdui` et
  sous `frontend`.
- Pas de `web_root`, pas d'étape de build, pas d'`external_fetch` pour
  l'interface.

Une surface est une chose à laquelle l'administrateur consent, comme un
cadre : l'écran d'installation la liste, et une surface ajoutée par une mise à
jour attend un administrateur avant que la mise à jour soit appliquée.

## Répondre à la requête { #answer-the-request }

Le serveur envoie au plugin un appel `OnEvent` et attend la réponse, comme
pour une requête de métadonnées :

| `event_type` | Quand | Réponse |
|---|---|---|
| `sdui.render` | Un client dessine l'emplacement, ou le recharge | Le document |
| `sdui.action` | Le spectateur a pressé un bouton dont l'action est `invoke` | Le nouveau document, dessiné à la place de l'ancien |

`payload_json` est la requête :

```json
{
  "slot": "media.detail.sidebar",
  "schema_version": 1,
  "surface": "tv",
  "locale": "fr",
  "context": { "media_id": "0196f0c2-7d3e-7c55-9a41-2f7f6f1f8a10", "library_id": "" },
  "user": { "id": "0196e9aa-10b2-7e0f-8e0b-51c1c1a6f3d2", "profile_id": "0196e9aa-2c44-7b1a-b0d3-9c2f0e1d4a77" },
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
| `action` | Seulement dans `sdui.action` : le `name` et les `params` du bouton pressé. |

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
  apporter le reste.
- **Rien à afficher** se dit `handled: false`, ou un document sans nœud :
  l'emplacement ne prend aucune place.
- **Une action est une entrée.** Un client renvoie le `name` et les `params`
  que le document a donnés au bouton, mais un client peut envoyer n'importe
  quoi. Vérifiez le nom, vérifiez chaque paramètre, et répondez le document
  tel qu'il est désormais.
- **Le document vaut pour une requête.** Le serveur n'en garde aucun : chaque
  dessin redemande, et rien n'est mis en cache entre spectateurs.
- La réponse est limitée à 1 Mio.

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
| `layout` | `stack` : les nœuds l'un sous l'autre. `grid` : côte à côte là où il y a la place (le web) ; le téléphone et la télévision les empilent. | `stack` |
| `refresh` | Secondes entre deux rechargements automatiques tant que la surface est à l'écran, de 10 à 3600. `0` : jamais. | `0` |
| `nodes` | Les nœuds, de haut en bas. | aucun |

Le serveur valide le document avant qu'un client le voie, et corrige plutôt
que de refuser : une valeur fausse prend son défaut, une valeur trop grande
est coupée. Ce qui est validé :

- toute valeur visible est du **texte brut**. Le balisage s'affiche tel qu'il
  est tapé ; le schéma ne connaît ni HTML, ni Markdown, ni image, ni couleur ;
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
{ "type": "text", "value": "Nothing here yet.", "tone": "muted" }
```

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
Tant qu'un `invoke` est en route, les boutons de la surface sont retenus.

## Limites { #limits }

| Quoi | Limite |
|---|---|
| Nœuds dans un document | 250 |
| Imbrication des panneaux | 6 niveaux |
| Texte | 500 caractères par valeur |
| Enfants, paires, lignes, éléments | 100 par nœud |
| Colonnes, cellules par ligne | 12 |
| Paramètres d'un `invoke` | 16 |
| `refresh` | 10 à 3600 secondes |

Au-delà d'une limite, le document est coupé, pas refusé.

## Versions et clients plus anciens { #versions-and-older-clients }

Le schéma ne fait que grandir. Au sein de la version 1, un serveur et des
applications plus récents peuvent connaître plus de types de nœuds et plus de
champs que ceux de cette page, et chaque client suit les mêmes règles pour ce
qu'il ne connaît pas :

- un **champ inconnu** est ignoré ;
- une **valeur inconnue** de `tone` ou de `layout` prend le défaut ;
- une **action inconnue** laisse son bouton désactivé ;
- un **type de nœud inconnu** est remplacé par son `fallback` quand il en
  porte un, et écarté sinon.

`fallback` est la façon dont un plugin utilise un nœud plus récent sans
laisser un trou chez les clients plus anciens :

```json
{ "type": "gauge", "value": 2, "max": 2, "fallback": { "type": "text", "value": "Score: 2 / 2" } }
```

Un client qui connaît `gauge` le dessine ; tout autre dessine le texte. Un
repli peut porter son propre repli.

Un changement auquel les clients plus anciens ne survivraient pas serait une
version 2. Le `schema_version` de la requête dit quelle version le serveur
attend ; répondez celle-là. Un document qui déclare une autre version est
refusé par le serveur et n'est dessiné par aucun client.

## Sur chaque écran { #on-each-screen }

- **Web** : une disposition `grid` place les panneaux côte à côte. Les liens
  et les lignes sont de vrais liens (ils s'ouvrent dans un nouvel onglet à la
  demande).
- **Téléphone** : les nœuds sont empilés, les commandes sont des cibles
  tactiles, un lecteur d'écran lit le libellé de chaque commande.
- **Télévision** : les nœuds sont empilés. Chaque lien, ligne navigable et
  bouton est un arrêt pour la télécommande, dans l'ordre du document ; un
  document sans commande ne prend aucun focus. Gardez peu de commandes et des
  libellés courts. Les cibles sous `/media`, `/library` et `/player`, ainsi
  que `/home`, `/search` et `/settings`, ouvrent l'écran correspondant ; un
  chemin plus profond des réglages ne mène nulle part sur la télévision.
- L'application web pour navigateurs de télévision ne dessine que les cadres :
  un plugin qui ne déclare que des surfaces natives n'y affiche rien.

## Le tester { #test-it }

`surface.js`, dans les deux exemples, construit le document à partir de
données simples, sans dépendance : il tourne donc sous n'importe quel lanceur
de tests, sans serveur. Pour voir ce que le serveur fait d'un document,
installez le plugin et lisez ce qu'un client reçoit :

```bash
curl -s "$SERVER/api/v1/plugins/$PLUGIN_ID/sdui/home.section" -H "Authorization: Bearer $TOKEN" | jq
```

Les [vecteurs de conformité](../api/native-ui-client.md#conformance-vectors)
listent, cas par cas, ce que la validation fait d'un document.

<!-- sources
manifest: internal/domain/plugin/model.go - PluginManifest.Sdui, validateSdui, SlotNames ; internal/domain/plugin/slots.go - SduiSlots ; internal/domain/plugin/sdui_manifest_test.go
consent: internal/app/plugin/permissions.go - DiffSlots ; internal/app/plugin/sdui_escalation_internal_test.go
events, payload, timeout: internal/app/plugin/sdui_surface.go - SduiRenderEvent, SduiActionEvent, sduiPayload, sduiAskTimeout ; internal/app/plugin/sdui_surface_test.go
schema, limits, validation: internal/domain/sdui/sdui.go - Sanitize, SafePath, NodeTypes ; frontend/packages/client/src/sdui/schema.ts - sanitizeSduiDocument ; frontend/packages/client/src/sdui/conformance.json
renderers: frontend/apps/web/src/features/sdui/SduiRenderer.tsx ; frontend/packages/client/src/native/SduiView.tsx ; frontend/apps/tv/src/features/sdui/SduiSurface.tsx - tvSduiNavTarget ; frontend/apps/mobile/src/features/sdui/SduiSurface.tsx
examples: frontend/packages/client/src/sdui/examplePlugins.test.ts
decision: docs/adr/0021-plugins-on-tv.md
-->
