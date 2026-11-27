# Automatisation des signaux — lot D

Ce document suit le nouveau backlog `trainpilot_tickets/Lot_D`. Les anciens
SIG-001 à SIG-020 désignent une autre série. Version cible : 2.0.0.
Le client macOS reste reporté.

| Ticket | Livraison |
| --- | --- |
| AUTO-001 | Modèle, références, persistance et contrats livrés |
| AUTO-002 | Calcul BAL par itinéraire et filtre de stabilité livrés |
| AUTO-003 | Arbitrage, contrôle manuel et verrouillage concurrent livrés |
| AUTO-004 | À réaliser |
| AUTO-005 | À réaliser |

## Dépendances et itinéraires

Un signal protège un canton dans le sens défini par `placement.entryNodeId`.
Sans itinéraire, il conserve son `downstream` fixe. Avec des itinéraires, il
déclare `downstream: {}` et une liste `routes` :

```json
{
  "downstream": {},
  "routes": [
    {"routeId": "main", "downstream": {"kind": "signal", "signalId": "s-main"}},
    {"routeId": "siding", "downstream": {"kind": "terminal", "aspect": "S"}}
  ]
}
```

Chaque itinéraire commence à l'entrée orientée du signal et contient le canton
protégé. Les connexions des aiguillages dans ce canton viennent des positions
déclarées par l'itinéraire. Un aval absent, mal orienté ou ambigu est refusé.
Les profils matériels ne déterminent ni le sens ni les dépendances.
Un canton sans détecteur peut être configuré. Son occupation reste UNKNOWN.

Le modèle autorise plusieurs itinéraires par signal. L'autorisation de passage
exige un seul itinéraire établi pour ce signal. Plusieurs itinéraires sans
conflit peuvent fonctionner ailleurs sur le réseau.

Les horaires et l'horloge d'exploitation accélérée sont une évolution séparée.
Ils pourront demander des réservations et activations. Les contrôles de sécurité
et leurs délais utilisent le temps réel.

## Politique acceptée

- Canton protégé occupé ou UNKNOWN : STOP.
- Canton protégé libre, suivant occupé ou UNKNOWN : WARNING.
- CLEAR exige un aval libre et une ouverture aval fiable dans la génération courante.
- Délai avant une ouverture moins restrictive : 500 ms par défaut, configurable.
- Une restriction ne subit aucun délai de stabilité.

Les essais logiciels ne valent pas recette physique. La chaîne z21/R-BUS/ATtiny85
reste à vérifier sur le banc de l'ancien SIG-019.

## AUTO-002 — Calcul automatique

Ordre des règles : configuration valide, disponibilité centrale/voie,
absence d'erreur de commande, autorisation d'itinéraire, occupation protégée,
puis état de l'aval. La raison est exposée par `inhibitedReason`.

| Situation | Cible calculée |
| --- | --- |
| Centrale/voie indisponible ou erreur | STOP |
| Aucun itinéraire actif, plusieurs actifs, conflit ou aiguillage non confirmé | STOP |
| Canton protégé occupé ou UNKNOWN | STOP |
| Canton protégé libre, limite terminale | WARNING |
| Canton protégé libre, suivant occupé, UNKNOWN ou restrictif | WARNING |
| Deux cantons libres, aval synchronisé et commandé WARNING/CLEAR | CLEAR |

Un itinéraire réservé ne suffit pas. Les positions des aiguillages doivent
être connues, conformes aux positions requises, sans commande en cours ou en
erreur. Une qualité `assumed` ou `station` garde sa signification ; elle ne
prouve pas la position physique. Les conflits déclarés dans les deux sens et
les ressources partagées avec un itinéraire réservé/actif sont vérifiés.

```json
{
  "signalling": {
    "openingDelay": "500ms"
  }
}
```

`openingDelay` accepte une durée Go positive ou nulle. `0s` désactive le filtre.
La valeur par défaut est `500ms`. Le délai utilise le temps réel. Le changement
vers une cible moins restrictive doit rester stable pendant cette durée ; un
changement d'itinéraire recommence ce délai après une commande STOP. Toute
restriction s'applique immédiatement, sans attendre les 500 ms. La réconciliation
périodique ajoute au plus son pas nominal de 100 ms, hors charge/transport.
`computedAspect` donne la cible brute ; `desiredAspect` peut encore être retenu
avec la raison `opening_stability_wait`.

## AUTO-003 — Arbitrage et verrouillages

La priorité est : sécurité globale et STOP, verrouillage d'itinéraire, calcul
automatique, puis commande manuelle autorisée. Changer de mode exige une
commande explicite et conserve un audit avec auteur, tentative et résultat.
Un changement de mode annule une ouverture en cours et impose un STOP préalable.

Les ouvertures manuelles vérifient l'occupation et l'itinéraire à l'admission,
puis au dernier moment avant l'écriture. La réconciliation maintient ces
conditions en continu. Une libération ne rejoue pas une ancienne commande
manuelle ; une nouvelle demande est requise. Même règle après redémarrage.

Un signal fixe intermédiaire garde son aval explicite. Sur les ressources d'un
itinéraire réservé/actif, il respecte son orientation. Un itinéraire réservé,
opposé ou non confirmé bloque son ouverture. Les signaux alignés peuvent
fonctionner dans un itinéraire actif sans changer leur aval fixe.

Les changements d'itinéraire et d'état d'aiguillage annulent les ouvertures en
cours avant de modifier la configuration observée. Une barrière en mémoire
protège le contrôle final jusqu'à la fin de l'écriture. La transaction SQLite
est fermée avant l'accès transport. STOP et arrêt d'urgence ne prennent pas
cette barrière et peuvent interrompre une écriture lente.

Les réservations et activations revérifient atomiquement les conflits déclarés,
les cantons communs et les aiguillages communs. Des demandes simultanées ne
peuvent pas réserver deux itinéraires incompatibles.
