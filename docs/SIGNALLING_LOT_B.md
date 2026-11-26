# Nouveau lot B — profils matériels, administration et synchronisation

Référence : `trainpilot_tickets/Lot_B`, backlog du 25 novembre 2026.
Ces SIG-005/006/007 sont distincts des anciens tickets de mêmes numéros.
Version cible : serveur 2.0.0. Mise à jour : 26 novembre 2026.
Le client macOS est explicitement hors périmètre de cette implémentation.

| Ticket | Livraison |
| --- | --- |
| SIG-005 | Profils matériels réutilisables, migration, associations et DARK manuel |
| SIG-006 | CRUD individuel, catalogues de préréglages et commande manuelle protégée |
| SIG-007 | Serveur livré : notifications et snapshots cohérents ; partie macOS reportée, ticket global partiel |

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
Lors d'une réaffectation à un profil de codes différents, retirer les anciens
`aspectCodes` calculés de la requête et fournir les nouvelles associations.
Le serveur résout les codes ; une copie obsolète ne peut pas les remplacer.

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

## SIG-007 — Synchronisation serveur

Le contrat événementiel passe à **1.18.0**. L'API HTTP reste à **1.22.0**.
Le WebSocket existant conserve ses événements de commande, d'échec, de mode et
d'état. Le nouvel événement est une invalidation de configuration :

```json
{"type":"signal.configuration.changed","sequence":123,
 "timestamp":"2026-11-26T12:00:00Z",
 "payload":{"resource":"signals","id":"s1","operation":"updated"}}
```

`resource` vaut `signals`, `signal-profiles` ou `signal-decoder-profiles`.
`operation` vaut `created`, `updated` ou `deleted`. Les identifiants restent
ceux du stockage et du layout. Une transaction refusée et un PUT de contenu
identique ne publient pas cet événement. Les changements runtime peuvent
toutefois être publiés lors de la frontière restrictive d'un PUT ; les vrais
envois répétés restent des événements de commande distincts.

Après une notification, un client recharge la configuration ou envoie
`client.snapshot_request`. La notification n'est pas une commande d'aspect
et ne confirme aucun feu. L'import continue d'utiliser `layout.imported` et
les changements de mode conservent `signal.mode.changed`.

Les snapshots contiennent toujours les trois tableaux `signals`, `signalProfiles`
et `signalDecoderProfiles`, y compris vides. La révision de signalisation inclut
les profils matériels. La lecture des définitions/runtime et des ressources de
configuration est protégée contre une mutation concurrente : import, CRUD et
changement de mode ne peuvent pas produire des profils d'une génération avec
les signaux d'une autre.

La séquence globale est capturée avant les lectures. Les clients ignorent les
événements anciens/doublons, détectent les trous et demandent un snapshot.
Une reconnexion donne l'état courant avec ses profils et associations, sans
rejeu d'anciennes commandes d'ouverture. L'ajout est compatible avec les anciens
clients qui ignorent les nouveaux champs/événements.

Les tests serveur couvrent notifications CRUD des trois collections, échec et
PUT identique sans notification, snapshots/reconnexion, tableaux vides et
cohérence de la révision sous des créations/réaffectations/suppressions
concurrentes de profils. Les tests existants de perte de séquence et débordement
de file restent actifs.

Validation finale : suite complète `go test -race ./...`, `go vet ./...`,
tests ciblés sans CGO et compilation Linux ARM64 des binaires serveur/CLI
réussis. Aucun essai matériel ni test du client macOS n'est inclus.

**Partie macOS reportée sur demande de l'utilisateur.** Son décodage, son
affichage demandé/transmis/observé et ses tests de reconnexion restent à faire.
Son éditeur devra aussi produire les archives layout adaptées (v10). Aucun
fichier du client n'est modifié. SIG-007 ne doit donc pas être considéré comme
entièrement terminé dans le backlog commun serveur/client.
