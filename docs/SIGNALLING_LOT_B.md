# Nouveau lot B — profils matériels, administration et synchronisation

Référence : `trainpilot_tickets/Lot_B`, backlog du 25 novembre 2026.
Ces SIG-005/006/007 sont distincts des anciens tickets de mêmes numéros.
Version cible : serveur 2.0.0. Mise à jour : 26 novembre 2026.
Le client macOS est explicitement hors périmètre de cette implémentation.

| Ticket | Livraison |
| --- | --- |
| SIG-005 | Profils matériels réutilisables, migration, associations et DARK manuel |
| SIG-006 | CRUD individuel et commande manuelle : à suivre |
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

## Suite des tickets

SIG-006 ajoutera les opérations d'administration dans l'API existante, avec
transactions et invalidation du runtime. Les champs `desiredAspect`,
`commandedAspect`, `reportedAspect` et `reportQuality` restent génériques.
SIG-007 complétera les événements et snapshots serveur. Le décodage et
l'affichage macOS, ainsi que sa production d'archives adaptées, restent reportés.
