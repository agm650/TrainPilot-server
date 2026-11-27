# Automatisation des signaux — lot D

Ce document suit le nouveau backlog `trainpilot_tickets/Lot_D`. Les anciens
SIG-001 à SIG-020 désignent une autre série. Version cible : 2.0.0.
Le client macOS reste reporté.

| Ticket | Livraison |
| --- | --- |
| AUTO-001 | Modèle, références, persistance et contrats livrés |
| AUTO-002 | À réaliser |
| AUTO-003 | À réaliser |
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
