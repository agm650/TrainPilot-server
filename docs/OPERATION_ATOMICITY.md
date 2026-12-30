# REF-037 — Atomicité des opérations

## 037a — Échéances

Le test TestHeartbeatAroundWholeSecondExpiry a reproduit la prolongation
d’une lease expirée depuis une nanoseconde. SQLite comparait une seconde
entière se terminant par Z à une date contenant une fraction.
La collation trainpilot_instant compare les instants RFC3339Nano avec la
précision nanoseconde. Elle accepte les anciennes fractions et décalages UTC.
Les nouvelles écritures conservent le format UTC RFC3339Nano. Le format
public et les données existantes sont conservés sans migration.
Le test TestLeaseHistoricalTimestampOrdering couvre les listes d'expiration,
l'égalité, le takeover et le délai de libération. Les sessions utilisent les
mêmes comparaisons pour la rotation et l'activité. Le journal d'audit écrit
l'instant UTC et ne réalise actuellement aucun tri chronologique en SQL.

## 037b — Matrice des opérations

| Opération / autorité | Invariant et point de transition | Échec, reprise, événement | Test ou suivi |
|---|---|---|---|
| Réservation / occupation runtime + SQLite | Garde de routage puis garde d'occupation. UPDATE conditionnel sur les conflits et les aiguillages en attente. | Refus restrictif, publication après écriture. | TestIndependentRouteReservations, TestRouteReserveValidationAndConflict |
| Activation / occupation runtime + SQLite | Admission finale après manœuvres, avant publication. | Réservation conservée après échec, aucune manœuvre inverse automatique. | TestRouteOccupancyDuringTurnoutCommand |
| Libération route / SQLite | UPDATE conditionné au propriétaire. | Pas d'événement en cas d'échec. | TestRouteActivationAndRelease |
| Acquisition, heartbeat, takeover / SQLite | Index unique des leases vivantes, mutation conditionnelle sur état, propriétaire et échéance. Gate de commande durant takeover et STOP. | La lease reste exclusive en cas d'échec, aucune reprise de mouvement. | TestConcurrentLeaseAcquisitionAllowsOneWinner, TestTransferActiveLease, TestHeartbeatAroundWholeSecondExpiry |
| STOP de lease / SQLite + driver | Intention stopping, STOP transmis, puis délai enregistré. OFF persistants avant ON. | STOP/OFF à réessayer après échec ou restart, exclusivité jusqu'à achèvement. | TestFailedStopSurvivesSweepAndRestart, TestMomentaryFailedOffRetriesAndBlocksLeaseRelease |
| STOP/OFF global / driver | Gate prioritaire, transmission indépendante d'une écriture préalable. | Aucune confirmation physique déduite. Inhibition sur panne DB et procédure locale autorisée. | TestStorageLossDeniesHTTPAndStopsSimulator, TestStorageStopRetriesOfflineAndReconcilesLiveLease |
| Throttle / fonctions / lease + driver | Vérification du propriétaire, gate, préconditions de conduite et transmission. | Résultat matériel incertain, aucun rejeu de mouvement. OFF prioritaire. | Tests Control et Momentary, REF-016 |
| Rotation / SQLite | Hash courant, expiration, compte activé, absence révocation sous transaction. | Une seule rotation, aucune paire gagnante fictive. | TestRefreshSingleConsumption, TestRotationRechecksPreviouslyReadSession |
| Connexion, administration / SQLite | Création bootstrap conditionnelle, ouverture de session conditionnée au hash vérifié. Révocation et changement des credentials dans la même transaction. | Refus d'une preuve périmée, rollback des écritures. | TestVerifiedLoginCannotOutlivePasswordChange, TestUserMutationsAndVerification |
| Aiguillages déclarés / définition persistante | Préparation et lecture de géométrie sous BEGIN IMMEDIATE. | Intention pending, confirmation de déclaration par identité et révision. Inconnu après incertitude. | TestDCCEXCommandPreparationRejectsDefinitionReplacedAfterRead, TestDCCEXBindingRevisionsRetirementAndStaleConfirmation |
| Initialisation / SQLite | Exclusion route réservée/active et pending dans la transaction de préparation. | Échec restrictif, pas de confirmation fictive. | TestIndependentInitializationAndReservation |
| Signaux / service + observations | Garde de routage, génération et priorité du STOP. Transaction de snapshot terminée avant E/S. | Reprise restrictive et annulation de l'ouverture obsolète. | TestSignalServiceStartupRecoveryImportAndRestart, TestSignalRestrictiveCommandPreemptsOpeningAndAuditsFailure |
| Imports layout et ressources signal / SQLite | Les mutations et validations finales partagent une transaction; configuration puis routage. | Rollback des écritures, pas de publication de succès après échec. Retrait matériel dans le service. | TestInvalidLayoutPresentationRollsBackLayoutImport, TestSignalResourceCreateDoesNotOverwriteConcurrentCreation |
| Matériel roulant / SQLite | Précondition absence de lease vivante dans la transaction de modification/remplacement. Suppression vérifie aussi l'historique. | Conflit avant modification, rollback. | TestLocomotiveCannotBeUpdatedOrDeletedWithLiveLease |
| Audit / SQLite | INSERT d'un événement atomique. | Une commande matérielle transmise reste transmise même si l'audit échoue. REF-033 prévoit la visibilité explicite de l'échec de journalisation. | TestSignalManualPermissionsSafetyRecoveryAndAudit |

Les transactions sont limitées à la persistance. Un résultat de commit
incertain est retourné comme erreur. Seules les commandes restrictives et
idempotentes peuvent être réessayées. Les validations de terrain restent
nécessaires pour qualifier la transmission et la position physique.

La qualification runtime étendue de la connexion et les injections de
pannes disque, commit et rollback sont décrites dans
[REF-018b](SQLITE_RUNTIME_FAILURES.md). Les tests
d'invariants et la couverture généralisée des contrats sont suivis par REF-019.
Les essais à connexions indépendantes emploient des bases temporaires et
n'autorisent pas deux contrôleurs sur une centrale.
