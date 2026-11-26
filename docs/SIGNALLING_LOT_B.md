# Nouveau lot B — profils matériels, administration et synchronisation

Référence : `trainpilot_tickets/Lot_B`, backlog du 25 novembre 2026.
Ces SIG-005/006/007 sont distincts des anciens tickets de mêmes numéros.
Version cible : serveur 2.0.0. Mise à jour : 26 novembre 2026.
Le client macOS est explicitement hors périmètre de cette implémentation.

| Ticket | Livraison |
| --- | --- |
| SIG-005 | Profils matériels réutilisables, migration, associations et DARK manuel |
| SIG-006 | CRUD individuel, catalogues de préréglages et commande manuelle protégée |
| SIG-007 | Complément serveur temps réel : à suivre ; macOS reporté |

## SIG-005 — Deux types de profils

`SignalProfile` décrit les cibles, jusqu'à neuf feux, les aspects logiques,
leurs rôles et le ruleset. `SignalDecoderProfile` décrit les codes numériques
des fonctions du décodeur. Il ne contient ni placement, ni adresse de signal,
ni convention de constructeur imposée.

Le préréglage `ATtiny85TargetAProfile()` fournit :

```json
{"id":"ATTINY85_TARGET_A","name":"Cible A / ATtiny85",
 "aspectCodes":{"STOP":0,"CLEAR":1,"WARNING":2,"DARK":3}}
```

L'endpoint du signal associe ses aspects aux fonctions du profil matériel :

```json
{"kind":"dcc-extended","linearAddress":10,
 "decoderProfileId":"ATTINY85_TARGET_A",
 "aspectBindings":{"S":"STOP","A":"WARNING","VL":"CLEAR","DARK":"DARK"}}
```

La lecture conserve aussi `aspectCodes`, calculé depuis les associations.
Un ancien endpoint avec uniquement `aspectCodes` reste valide. Si les deux
représentations sont fournies, elles doivent être identiques. Un profil ou une
fonction absent, une association incomplète ou des codes dupliqués sont refusés.
La conversion d'adresse propre au pilote reste indépendante de ces profils.

Un profil matériel référencé ne peut plus changer de codes. Créer une copie
avec un nouvel identifiant, modifier cette copie puis réaffecter explicitement
les signaux concernés. Le remplacement d'un layout respecte aussi cette règle.
La suppression d'un profil utilisé est refusée. Changer de profil conserve
le placement logique et les coordonnées du symbole graphique.

`SNCFBAL3WithDarkProfile()` ajoute une extinction `DARK`, de rôle `other`, avec
`manualOnly: true`. BAL conserve exactement trois aspects automatiques : stop,
caution et proceed. Il ne choisit jamais DARK. Un signal aval éteint ne permet
pas de déduire une voie libre. La commande manuelle reste soumise aux contrôles
existants et exige le mode manuel.

La migration ajoute la table `signal_decoder_profiles`. Les associations sont
persistées dans la définition du signal. Les références et l'unicité des codes
sont validées dans la transaction. L'unicité d'adresse reste celle du système
DCC de cette instance serveur. Les états runtime ne sont pas persistés.

Les archives layout passent à **10** ; le matériel roulant reste à **7**.
Les formats 1..9 restent lisibles. Un manifeste ancien ne peut pas annoncer
les nouveaux profils/associations ou `manualOnly`. La révision de signalisation
inclut les profils matériels, indépendamment de la topologie physique et du
dessin. L'API HTTP passe à **1.21.0** ; le contrat événementiel reste à **1.17.0**
jusqu'au complément SIG-007.

Les tests couvrent migration/redémarrage, clonage, conservation du placement,
rejet des imports invalides et rollback, aller-retour d'archive et DARK/BAL.
Aucun test ne commande une centrale physique.

Validation SIG-005 : suite complète `go test -race ./...`, `go vet ./...` et
tests ciblés modèle/store/topologie/transfert sans CGO réussis. Les cinq archives
de benchmark sont régénérées par l'outil existant pour le manifeste layout 10.

## SIG-006 — Administration et commandes

L'API HTTP passe à **1.22.0**. Les endpoints restent dans `/api/v1` :

| Collection | Lecture | Administration |
| --- | --- | --- |
| `signals` | GET collection et `/{id}` avec définition/runtime | POST collection, PUT/DELETE `/{id}` |
| `signal-profiles` | GET collection et `/{id}` | POST collection, PUT/DELETE `/{id}` |
| `signal-decoder-profiles` | GET collection et `/{id}` | POST collection, PUT/DELETE `/{id}` |

GET `/signal-profile-presets` fournit les préréglages BAL trois feux et BAL avec
DARK manuel. GET `/signal-decoder-profile-presets` fournit le profil ATtiny85.
Ces catalogues sont des modèles : POST crée une configuration persistée.
Tous les endpoints sont authentifiés. La lecture exige le droit de vue.
Le CRUD exige le rôle administrateur (`configure`) ; dispatcher ne suffit pas.

POST renvoie 201 et la définition persistée. PUT renvoie 200 et exige que
l'identifiant du corps corresponde à celui du chemin. DELETE renvoie 204.
Créer un identifiant existant renvoie 409 ; modifier/supprimer un identifiant
absent renvoie 404. Les identifiants restent stables. Mode manuel et aspect
d'arrêt du profil sont les valeurs par défaut à la création d'un signal.

Exemple d'utilisation du client Go, sans interface macOS :

```go
profiles, err := c.SignalProfilePresets(ctx)
decoders, err := c.SignalDecoderProfilePresets(ctx)
// Choisir les préréglages voulus, puis les persister avec :
profile, err := c.CreateSignalProfile(ctx, profiles[1])
decoder, err := c.CreateSignalDecoderProfile(ctx, decoders[0])
// Construire SignalDefinition avec les références/associations ci-dessus.
signal, err := c.CreateSignal(ctx, definition)
```

Les validations complètes et les vérifications d'existence ont lieu dans la
transaction. Un POST concurrent n'écrase pas un autre POST. Un profil utilisé,
un signal référencé en aval et un mapping incompatible ne peuvent pas être
supprimés ou modifiés en laissant des références invalides.

Le contrôleur annule les ouvertures en attente avant la mutation, puis recharge
les définitions dans un état restrictif. L'occupation nécessite de nouvelles
observations après cette frontière de configuration. Les valeurs runtime ne
sont pas rétablies depuis le stockage et les anciennes ouvertures ne sont pas
rejouées.

Supprimer un signal ou modifier son adresse/mapping exige d'envoyer son ancien
aspect d'arrêt avant le commit. Cela nécessite une centrale disponible et une
voie alimentée connue. Une panne ou une préemption conserve la définition
précédente. Une coupure de voie/urgence peut préempter cet envoi : elle n'attend
pas son délai de transport de deux secondes. Les coordonnées graphiques sont
conservées lors d'un changement de profil.

Les commandes existantes `PUT /signals/{id}/aspect` et `/mode` restent celles
des dispatchers/administrateurs. DARK ne contourne ni le mode manuel ni les
protections du canton. Un succès 204 signifie transmission, sans confirmation
physique. Le runtime conserve les champs génériques :

| Information | Champ |
| --- | --- |
| Demande logique | `desiredAspect` |
| Dernière commande valide dans la génération courante | `commandedAspect`, sinon null |
| Observation de centrale | `reportedAspect` avec `reportQuality: "station"` |
| Hypothèse du simulateur | `reportedAspect` avec `reportQuality: "assumed"` |
| Confirmation physique | Seulement un rapport de qualité `physical`, absent actuellement du banc |

L'absence de rapport reste null. Il n'y a pas de champ spécifique à la z21 ni
de confirmation physique fabriquée. L'inventaire et la CLI de conformité
incluent ces routes ; ses mutations de profils restent explicitement activées
par `--allow-configuration-mutations` sur une instance jetable.

Tests SIG-006 : API réelle, droits avant tout effet, CRUD/clonage, erreurs,
conservation du dessin, rollback après échec d'arrêt, concurrence à la création
et préemption de l'arrêt lent par la coupure de voie.
La suite complète `go test -race ./...`, `go vet ./...` et les tests ciblés
sans CGO réussissent. L'inventaire serveur/OpenAPI est également vérifié.

## Suite des tickets

SIG-007 complétera les événements et snapshots serveur. Le décodage et
l'affichage macOS, ainsi que sa production d'archives adaptées, restent reportés.
