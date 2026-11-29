# Aspects personnalisés et règles de signalisation

Introduit avec HTTP **1.33.0**, événements **1.25.0**, archive layout **15**.
L’[ancrage graphique](LAYOUT_SIGNAL_ANCHOR_CONTRACT.md) étend ce contrat en
HTTP 1.34.0, événements 1.26.0 et layout 16.
Les versions minimales des clients restent inchangées.

## Responsabilités

Le serveur évalue les règles métier. Il sélectionne un ID d'aspect, puis envoie
le code de `endpoint.aspectCodes` au décodeur DCC étendu. Il ne pilote pas les
lampes individuellement. Le décodeur réalise les effets physiques.

Chaque client choisit comment représenter cet ID. Une même configuration peut
donc avoir des représentations SNCF, étrangères ou propres à une application.
Les préférences locales de thème restent locales.

Un aspect contient `id`, `name` et `role`. Les rôles sont `stop`, `caution`,
`proceed` et `other`. Les IDs sont stables et les noms sont libres.
Plusieurs aspects peuvent avoir le même rôle dans `declarative-v1`.
Le repli `fallbackAspect` doit désigner un aspect `stop`.

Les anciens champs `targets`, `lights` et `aspects[].indications` restent
compatibles. Ils décrivent une présentation, jamais une séquence DCC.
Un profil métier peut les omettre : les trois collections sont alors vides.
Si des lampes sont déclarées, leurs références restent validées.

## Profils et instances

`GET /api/v1/signal-profile-presets` fournit les préréglages intégrés.
`/api/v1/signal-profiles` conserve les modèles configurés et les instances.
Un préréglage obtenu par cette lecture peut être installé au catalogue ou
transmis directement dans `profileConfiguration`.

Lors d'un `POST /signals` ou `PUT /signals/{id}`, le serveur copie le profil
choisi dans une instance exclusive au signal. La réponse contient le vrai
`profileId` enregistré. Le client doit conserver cette valeur.
L'instance contient `ownerSignalId` et éventuellement `sourceProfileId`.
Ces deux champs sont gérés par le serveur. L'identifiant réservé commence par
`signal-instance:` ; le client ne doit pas le construire.

Une modification du modèle source ne change pas les instances existantes.
`sourceProfileId` est une provenance informative. Supprimer le modèle reste
possible s'il n'est plus utilisé directement. Supprimer un signal supprime
également son profil exclusif. Un autre signal ne peut pas réutiliser ce profil.

Pour conserver la compatibilité, les références des anciens layouts restent
partagées jusqu'à une sauvegarde explicite du signal via l'API. Un import
restitue exactement les modèles et instances présents dans son archive.

## Écriture atomique

Les routes de configuration restent réservées à `administrator`.
Les commandes d'aspect et de mode gardent les droits `dispatcher` ou
`administrator`. Le rôle `viewer` peut lire la configuration.

Un `PUT /signal-profiles/{id}` modifie un profil sans changer les mappings DCC.
Pour ajouter un aspect et son mapping ensemble, utiliser
`profileConfiguration` dans `POST /signals` ou `PUT /signals/{id}`.
Ce champ contient un profil complet, dont `id` doit égaler `profileId`.
Il peut définir un nouveau profil sans création préalable au catalogue.
La configuration et les codes DCC sont validés et enregistrés dans la même
transaction. Une erreur n'enregistre aucun des deux.

`profileConfiguration` est uniquement un champ d'écriture HTTP. Il est absent
des lectures et refusé dans les archives. Le profil définitif est présent
dans `signalProfiles`, référencé par le signal.

Exemple complet, pour une section `track-a` orientée depuis `node-a` et couverte
par `block-a`. Les offsets 1 et 2 supposent deux cantons suivants identifiables.

```json
{
  "id": "sig-a",
  "name": "A6",
  "profileId": "custom-three-aspects",
  "mode": "automatic",
  "placement": {"trackSectionId": "track-a", "entryNodeId": "node-a"},
  "protectedBlockId": "block-a",
  "downstream": {"kind": "terminal", "aspect": "stop"},
  "fallbackAspect": "stop",
  "endpoint": {
    "kind": "dcc-extended",
    "linearAddress": 13,
    "aspectCodes": {"stop": 0, "warning": 7, "clear": 16}
  },
  "profileConfiguration": {
    "id": "custom-three-aspects",
    "name": "Trois aspects personnalisés",
    "ruleSetId": "declarative-v1",
    "fallbackAspect": "stop",
    "aspects": [
      {"id": "stop", "name": "Arrêt", "role": "stop"},
      {"id": "warning", "name": "Annonce", "role": "caution"},
      {"id": "clear", "name": "Voie libre", "role": "proceed"}
    ],
    "selectionRules": {
      "schemaVersion": 1,
      "fallbackAspectId": "stop",
      "rules": [
        {
          "id": "second-next-occupied",
          "aspectId": "warning",
          "when": {"all": [
            {"type": "block.occupancy", "target": {"offset": 0}, "equals": "free"},
            {"type": "block.occupancy", "target": {"offset": 1}, "equals": "free"},
            {"type": "block.occupancy", "target": {"offset": 2}, "equals": "occupied"}
          ]}
        },
        {
          "id": "three-blocks-free",
          "aspectId": "clear",
          "when": {"all": [
            {"type": "block.occupancy", "target": {"offset": 0}, "equals": "free"},
            {"type": "block.occupancy", "target": {"offset": 1}, "equals": "free"},
            {"type": "block.occupancy", "target": {"offset": 2}, "equals": "free"}
          ]}
        }
      ]
    }
  }
}
```

L'aval logique explicite reste requis par le contrat existant. Les offsets
suivent la topologie orientée, indépendamment du nombre de signaux intermédiaires.
Une limite logique `terminal` ne remplace pas le prédicat `path.end`.
Les associations matérielles `decoderProfileId` et `aspectBindings` restent
utilisables à la place des codes directs, avec les mêmes validations.

## Expressions et priorité

`selectionRules` exige `ruleSetId: "declarative-v1"` et `schemaVersion: 1`.
`fallbackAspectId` doit égaler `fallbackAspect` du profil.
L'ordre du tableau `rules` donne la priorité. La première condition vraie
sélectionne son `aspectId`. Sans correspondance, le serveur choisit le repli.
Chaque règle possède un ID unique et cible un aspect déclaré non `manualOnly`.

Chaque nœud contient exactement un prédicat ou un opérateur :

- `{"all": [...]}` : toutes les conditions ;
- `{"any": [...]}` : au moins une condition ;
- `{"not": {...}}` : négation ;
- `{"type": "...", "target": {...}, "equals": "..."}` : prédicat typé.

Les tableaux `all` et `any` sont non vides. Les booléens de `equals` sont
les chaînes JSON `"true"` et `"false"`.
Les limites sont de 64 règles, 256 nœuds au total et 8 niveaux par profil.
Les scripts et les types inconnus sont refusés.

## Catalogue des conditions

| Type | Cible | Valeurs de `equals` / effet |
| --- | --- | --- |
| `block.occupancy` | `offset` ou `blockId` | `free`, `occupied`, `unknown` |
| `data.validity` | `offset` ou `blockId` | `known`, `unknown` pour l'occupation |
| `route.state` | `routeId` facultatif | `idle`, `reserved`, `active` |
| `route.established` | `routeId` facultatif | `true`, `false` ; chemin actif, orienté et aiguilles fiables |
| `route.conflict` | `routeId` facultatif | `true`, `false` ; autre route active/réservée incompatible |
| `turnout.position` | `turnoutId` | ID de position observée et fraîche |
| `signal.aspect` | `signalId` | ID d'aspect envoyé et stabilisé dans la génération courante |
| `signal.role` | `signalId` | `stop`, `caution`, `proceed`, `other` de cet aspect |
| `path.direction` | aucune | ID de l'itinéraire établi sélectionné |
| `path.end` | aucune | `true` si le chemin connu finit sans canton suivant ; sinon `false` |
| `station.availability` | aucune | `true`, `false` ; centrale et voie disponibles, sans arrêt d'urgence |
| `operation.mode` | aucune | `manual`, `automatic` |
| `operator.request` | aucune | ID de l'aspect demandé en mode manuel |
| `condition.stable` | aucune | condition imbriquée vraie pendant `durationMs` ; sans `equals` |

`target` ne peut désigner qu'une seule ressource.
L'offset 0 désigne le canton protégé. Les offsets 1, 2, etc. désignent les
cantons suivants distincts, jusqu'à 16. Plusieurs sections d'un même canton
ne changent pas l'offset.

Le serveur suit la section orientée, puis le chemin de l'itinéraire sélectionné.
Sans itinéraire, seule une continuation unique est utilisable. Un embranchement
non choisi, une zone sans couverture, une boucle ou une limite inconnue arrête
la résolution. Le serveur ne saute jamais une zone non détectée.
Une fin de chemin est reconnue à la sortie de l'itinéraire ou à une limite
physique terminale. Un offset absent reste inconnu, même en fin de chemin.

Une cible `blockId` doit exister. Une cible `routeId` doit appartenir aux routes
du signal. Sans cible de route, le serveur utilise la route sélectionnée ou
l'unique route associée. Plusieurs routes sans sélection donnent une inconnue.
`turnout.position` exige une position déclarée et une aiguille d'une route
associée, afin d'exiger des observations fraîches.
Les conflits comprennent les conflits déclarés et les ressources partagées.

Les références à d'autres signaux doivent exister et ne peuvent pas créer de
cycle, y compris avec les liens d'aval. Une commande en attente ou non
synchronisée ne constitue pas une observation utilisable. Un aspect envoyé
ne constitue toujours pas une confirmation physique des lampes.

## Inconnues et protections obligatoires

Une condition a trois résultats : vrai, faux, inconnu. `not(inconnu)` reste
inconnu. `all` est faux si un enfant est faux ; sinon une inconnue subsiste.
`any` est vrai si un enfant est vrai ; sinon une inconnue subsiste.
Les tests explicites `unknown` permettent de sélectionner un aspect restrictif.

Un résultat `proceed` est refusé si une règle prioritaire est inconnue ou si
un fait de sa propre condition est inconnu. Cela vaut aussi pour une branche
non déterminante d'un `any` et pour un test explicite `unknown`.
Le serveur utilise alors le repli, avec la raison `rule_data_unknown`.

Les règles ne contournent pas les protections existantes :

- disponibilité de la centrale, alimentation et génération de synchronisation ;
- chemin actif, sans conflit et aiguilles fiables si des routes sont associées ;
- zones de protection des aiguilles libres ;
- occupation connue du canton protégé, et canton libre pour tout aspect non `stop` ;
- validation du mapping et de l'adresse DCC étendue.

La sélection et ces protections sont revérifiées avant l'envoi. Une ouverture
en attente devenue invalide est annulée. Une perte réseau/DCC ou un redémarrage
impose une nouvelle synchronisation au repli.
Les règles BAL historiques ne modifient jamais le résultat `declarative-v1`.

## Conditions temporelles et commandes manuelles

```json
{
  "all": [
    {"type": "operator.request", "equals": "clear"},
    {
      "type": "condition.stable",
      "durationMs": 500,
      "condition": {"type": "block.occupancy", "target": {"offset": 0}, "equals": "free"}
    }
  ]
}
```

`durationMs` vaut de 1 à 60000. Le temps est réel et local au runtime.
L'attente reste inconnue jusqu'au délai écoulé. Un résultat faux ou inconnu
de l'enfant remet le compteur à zéro. Les pertes de synchronisation et les
changements de configuration logique le réinitialisent également.
Les compteurs ne sont jamais archivés. Leur évaluation périodique suit la
boucle du serveur ; il ne s'agit pas d'une temporisation matérielle précise.
Le filtre global d'ouverture existant reste applicable.

`operator.request` doit rester hors de `condition.stable`.
La commande existante `PUT /signals/{id}/aspect` fournit la demande manuelle.
Le serveur l'accepte si les règles autorisent exactement cet ID.
Le repli reste toujours demandable lorsque le transport est disponible.
Une restriction ramène la demande au repli : l'ancienne autorisation ne reprend
pas automatiquement quand le canton redevient libre.

## Présentation cliente et synchronisation

Un profil peut conserver une enveloppe opaque :

```json
{
  "clientPresentation": {
    "schema": "org.example.signal-rendering/v1",
    "data": {
      "aspects": {
        "warning": {"symbol": "two-yellow", "animation": "blink"},
        "clear": {"symbol": "green"}
      }
    }
  }
}
```

Cet exemple appartient au contrat du client. Le serveur ne valide pas ses
symboles, couleurs ou animations. Il conserve un JSON valide, borné à 65536
octets, avec un identifiant `schema` non vide d'au plus 128 caractères.
Une modification de la seule enveloppe ne réinitialise pas le runtime,
ne remet pas l'occupation à zéro et n'envoie pas de commande DCC.

Les profils et règles sont persistés en SQLite. Ils sont présents dans les
snapshots WebSocket et les archives layout 15. Une édition publie l'événement
existant `signal.configuration.changed`. Les clients relisent les définitions
et leurs profils, ou demandent un snapshot cohérent. Les événements runtime
continuent à publier les IDs d'aspect, avec leur génération et révision.
Un client ignorant le schéma visuel peut afficher le nom et le rôle de l'aspect.

Les formats layout 1 à 14 restent lisibles. Ils ne peuvent pas déclarer les
nouveaux champs de règles, de propriété d'instance ou de présentation opaque.
Les imports incohérents sont refusés dans leur totalité.
OpenAPI et AsyncAPI restent les schémas publics de référence.
