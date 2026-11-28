# Automatisation des signaux — lot D

Ce document suit le nouveau backlog `trainpilot_tickets/Lot_D`. Les anciens
SIG-001 à SIG-020 désignent une autre série. Version cible : 2.0.0.
Le client macOS reste reporté.

| Ticket | Livraison |
| --- | --- |
| AUTO-001 | Modèle, références, persistance et contrats livrés |
| AUTO-002 | Calcul BAL par itinéraire et filtre de stabilité livrés |
| AUTO-003 | Arbitrage, contrôle manuel et verrouillage concurrent livrés |
| AUTO-004 | Reprise logicielle et débit livrés ; recette physique à réaliser |
| AUTO-005 | Journal, métriques et scénarios logiciels livrés ; banc à répéter |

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
Les profils matériels ne déterminent ni le sens ni les dépendances. Un canton
déclaré comme protection supplémentaire ne suffit pas à autoriser une route qui
part derrière le signal. La route doit traverser sa section orientée et atteindre
la sortie de son canton protégé.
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

## AUTO-004 — Reprise et resynchronisation

Au démarrage, après coupure DCC et après perte réseau dès `degraded`, les
observations de signal sont invalidées. Un STOP précède toute ouverture. Les
occupations doivent être fraîches dans la génération courante. Le cas accepté
« protégé libre, suivant UNKNOWN » conserve WARNING ; il ne produit pas CLEAR.
Une configuration invalide ou un canton protégé UNKNOWN conserve STOP.

Une position d'aiguillage persistée ne suffit pas. Les itinéraires actifs
conservent leur intention de sélection, mais chaque sortie de leurs aiguillages
est relue dans la nouvelle génération. Toutes les sorties d'un appareil composé
doivent répondre dans la même ronde. Les réponses partielles ne sont jamais
fusionnées entre rondes. Une ancienne ronde ne valide pas une nouvelle génération.
Les lectures ne commandent aucun mouvement d'aiguillage.

Le pilote z21 utilise sa requête d'état basic existante, sans impulsion de
commutation. Le simulateur fournit la même interface de lecture. Un pilote sans
lecture d'aiguillage, notamment DCC-EX en mode brut, garde les itinéraires avec
aiguillages au STOP (`route_turnout_refresh_unsupported`). Les signaux sans ces
dépendances gardent leur fonctionnement. La lecture indique l'état de sortie
connu de la centrale ; elle ne confirme pas physiquement les lames.

Les sondes tournent hors de la file des commandes de signal. Une absence de
réponse ne bloque pas un STOP. Elles ont un délai de 2 s et une nouvelle tentative
au plus toutes les 500 ms après la précédente. Seules les lectures sont réessayées.

```json
{
  "signalling": {
    "openingDelay": "500ms",
    "resyncInterval": "50ms"
  }
}
```

`resyncInterval` est l'intervalle minimal en temps réel entre les premières
ouvertures automatiques de reprise. Défaut : `50ms` (20 ouvertures/s au maximum).
`0s` désactive cette limitation. STOP, arrêt d'urgence et commandes manuelles
explicites ne sont pas retardés par ce réglage. Le délai transport de 2 s commence
après l'attente de file et de débit pour les commandes automatiques.

Sur le prototype ATtiny85, la perte DCC conserve la dernière couleur : aucun
ordre serveur ne peut changer cette couleur pendant l'absence DCC. Le logiciel
ne transforme jamais un envoi ou un état z21 en confirmation physique.
La recette réelle Ethernet/DCC/10819/ATtiny reste à exécuter dans SIG-019.

## AUTO-005 — Journal et métriques

HTTP passe à **1.24.0**. `GET /api/v1/signals/{id}/journal` exige la permission
`view` et retourne `items` et `capacity` (128). Le client Go expose
`SignalJournal(ctx, id)`. Une lecture ne déclenche aucune commande.

Le journal conserve les 128 dernières entrées par signal en mémoire. Il survit
à un rechargement de configuration si l'identifiant du signal est conservé.
Il disparaît après suppression du signal ou redémarrage du processus. Il ne
remplace pas l'audit persistant des commandes manuelles et changements de mode.
Il ne garantit ni historique complet ni rejeu WebSocket.

Chaque entrée contient :

- Une `sequence` locale au journal et un horodatage UTC.
- `eventSequence` lorsqu'un événement public est associé. Les entrées `context`
  enregistrent un changement causal sans republier un état WebSocket identique.
- Canton protégé, canton suivant, occupations observées et révision du contexte.
- Itinéraire sélectionné ou contraignant, raison de décision et adresse/codage DCC.
- Générations réseau, alimentation et runtime ; génération de la commande pour
  les envois/résultats, même si le runtime a changé depuis son admission.
- Les aspects calculé, souhaité, envoyé et rapporté, avec la qualité du rapport.

Les erreurs de transport restent génériques ; aucun détail privé n'est copié.
Un état connu par la centrale ou supposé n'est pas une confirmation physique.
Les journaux de rétrosignalisation STDOUT gardent leur activation explicite.

Les diagnostics Prometheus privés ajoutent :

| Métrique | Sens |
| --- | --- |
| `trainpilot_signal_commands_total{kind,result}` | Tentatives admises au dispatch ; certaines sont préemptées avant le transport |
| `trainpilot_signal_command_duration_seconds{kind,result}` | Durée de dispatch, hors attente de file et de débit |
| `trainpilot_signal_states{state}` | Nombre de signaux non synchronisés ou sans aspect envoyé/rapporté connu |
| `trainpilot_station_commands_total{operation="extended_accessory",result}` | Appels réels au transport étendu |

`kind` distingue `normal`, `recovery` et `refresh` (répétition d'un aspect déjà
commandé dans la génération courante). `result` distingue `ok`, `failed`,
`preempted`, `unavailable` et `timeout`. Les identifiants de signal/itinéraire et
les messages d'erreur ne deviennent jamais des labels Prometheus.

La matrice et les commandes de répétition sont dans
[SIGNALLING_SCENARIOS.md](SIGNALLING_SCENARIOS.md). La recette z21 réelle reste
à répéter dans l'ancien SIG-019. DCC-EX matériel reste reporté à SIG-020.
## Complément DEX-TURN-006 : reprise DCC-EX déclarée

Le mode brut DCC-EX conserve l'absence de lecture fiable. En mode déclaré,
chaque sortie doit être préparée et explicitement initialisée dans une continuité
connue. Une reconnexion ne déplace aucune aiguille et ne lève pas cette exigence.
Les lectures complètes portent des générations de connexion, d'alimentation,
de configuration et d'observation ; leurs jetons sont revérifiés avant ouverture.
Un changement de sortie invalide son itinéraire sans bloquer les itinéraires
indépendants. Une coupure DCC brève reste invalidante même si le statut global
est déjà revenu à ON lors du cycle suivant. Les politiques des cantons inconnus,
la temporisation d'ouverture et la priorité STOP restent inchangées.

La recette physique DCC-EX n'est pas acquise par ces tests logiciels. Voir
[`DCCEX_DECLARED_TURNOUTS.md`](DCCEX_DECLARED_TURNOUTS.md) pour le périmètre livré
et les étapes d'initialisation/qualification encore nécessaires.
