# Décisions métier et intégrité persistante — REF-025

`internal/domain` contient des décisions sans SQL, station, horloge ou goroutine.
Le store lit les valeurs courantes et applique leurs résultats. Les sentinelles
partagées gardent leurs noms, textes et identités via des aliases dans le store.

| Décision pure | Données d'entrée | Application persistante |
|---|---|---|
| NormalizeLayoutRequest | Demande de layout | Validation locale avant transaction |
| PreserveTurnoutInitialization | Définition et séquence courante | Lecture et upsert dans la même transaction |
| PlanLayoutWrite | Ressources courantes, présentation et demande | Cascade, fusion et résolution puis écritures dans la même transaction |
| ValidatePendingTurnoutConfiguration | IDs pending courants et IDs demandés | Contrôle avant remplacement dans la transaction |
| ValidateExistingTurnoutAddressOwnership | Endpoints courants et demandés | Contrôle avant upsert dans la transaction |
| PlanBlockMemberships | Cantons inclus et politique merge/replace | Chaque propriétaire est lu puis validé avant les écritures |
| LayoutRetirements | Signaux anciens et prochains | Plan de retrait issu du même dry run |
| PlanDeclaredTurnoutCommand | Définition courante/attendue et cible | Lecture, comparaison et passage pending atomiques |
| PlanTurnoutInitialization | Définition courante/attendue, cible et route établie | Lecture, comparaison et passage pending atomiques |

Une séquence d'initialisation absente conserve la séquence courante. Une séquence
explicitement vide la supprime. La comparaison d'une définition de commande
exclut les observations runtime et conserve les comparaisons exactes des
endpoints, positions et séquences. Une erreur de définition/pending précède une
erreur de réservation d'itinéraire, comme avant l'extraction.

La transaction SQLite `BEGIN IMMEDIATE` reste l'autorité pour la lecture et
l'écriture d'un état courant. Un plan isolé ne constitue pas une autorisation de
commande ou d'import. `ValidateLayoutImport` et `PlanLayoutImport` exécutent les
mêmes écritures et contraintes que l'import réel, puis font un rollback.

Les règles suivantes restent volontairement en persistance :

- clés étrangères, identités de ressources, unicité des relations et memberships ;
- index partiel interdisant deux leases actives/stopping sur une locomotive ;
- updates conditionnels des leases, réservations, acquisitions et rotations de
  sessions, avec vérification du nombre de lignes affectées ;
- prédicat SQL de conflit de route au moment de la transition, éprouvé par la
  table de comparaison commune de REF-001 ;
- allocation persistante des identités DCC-EX et contrôle de leurs révisions.

L'index d'adresse des endpoints est un index de recherche. Le contrôle métier
d'appartenance entre aiguillages reste une décision pure, exécutée avec les
endpoints lus dans la transaction d'import. Aucun contrôle préalable en mémoire
ne remplace une protection atomique de la base.

Les plans sont testés sans base sur les géométries partagées. Les contrats SQLite
comparent dry run, plan et import réel en merge/replace, y compris les refus
pending/adresse et l'absence de mutation après rollback. Les campagnes existantes
vérifient imports, ancrages, routes concurrentes et initialisation/DCC-EX tardive.
