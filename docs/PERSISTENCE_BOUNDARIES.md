# REF-024 — Frontières de persistance

## Décision de conception

Le serveur conserve une instance de contrôle par centrale. Le service décide
si une action est admissible. Le dépôt garantit les préconditions persistantes
au moment de la mutation. SQLite via modernc reste le moteur autonome.
Les commandes composent le store concret, les services et les transports.
Le transfert utilise les opérations de lecture et d’import du store.

Une unité de travail regroupe les écritures et les lectures dont elles dépendent
sur la même connexion. Pour une transition sur une ligne, utiliser une écriture
conditionnelle et vérifier son résultat. Pour plusieurs lignes, la transaction
SQLite `BEGIN IMMEDIATE` réserve l’écriture avant la lecture. Tous les helpers
participent à cette transaction. Une seconde acquisition du pool de taille un
depuis le callback attendrait la libération de sa propre connexion.

La transmission à la centrale intervient après clôture de la transaction.
Les gardes de routage et de configuration arbitrent les commandes du processus.
Les contraintes SQL doivent tenir aussi entre connexions indépendantes.
Un mutex du store ne protège pas deux instances. Une abstraction pour un futur
pilote Go pur devra garantir la même isolation et les mêmes erreurs métier.
Les extractions effectives relèvent de REF-025 à REF-027.

## Inventaire par destination

### Lecture et projections

Dépôt SQLite du domaine nommé par la méthode.

| Fichier dans `internal/store` | Méthodes |
|---|---|
| block_definitions.go | `ListBlockDefinitions`, `BlockForTrackSection`, `BlockForTurnout`, `ResourcesForBlock` |
| dccex_turnouts.go | `ListDCCEXTurnoutBindings` |
| layout_export.go | `ExportLayout` |
| layout_presentation.go | `GetLayoutPresentation` |
| leases.go | `GetLease`, `LiveLeaseForLoco`, `LiveLeases`, `LiveLeasesForSession`, `ExpiredActiveLeases`, `StoppingLeasesReady`, `PendingFunctionOffs` |
| occupancy.go | `OccupancyProvider`, `ListOccupancyProviders`, `OccupancySensorMapping`, `ListOccupancySensorMappings` |
| presentation_snapshot.go | `LayoutPresentationDefinition` |
| railway.go | `ListLocomotives`, `GetLocomotive`, `ListBlocks`, `ListTurnouts`, `GetTurnout`, `GetTurnoutRuntimeState`, `ListTurnoutsByAccessoryAddress`, `BlockForFeedback`, `ListFeedbackMappings` |
| routes.go | `ListRoutes`, `GetRoute`, `RouteBlocksOccupied`, `RouteBlockIDs`, `RouteTurnoutRequirements` |
| sessions.go | `SessionByAccessHash`, `SessionByID`, `SessionByRefreshHash` |
| signal_crud.go | `SignalDecoderProfile` |
| signal_decoder_profiles.go | `ListSignalDecoderProfiles` |
| signals.go | `ListSignalProfiles`, `ListSignals`, `SignalConfiguration`, `SignalConfigurationWithDecoders`, `SignalProfile`, `Signal` |
| topology.go | `ListTopologyNodes`, `ListTrackSections`, `ListTurnoutTopologies`, `GetTopologyDefinition` |
| users.go | `UserCount`, `GetUserByUsername`, `GetUserByID`, `ListUsers` |

### Écriture simple

Dépôt SQLite. Conserver intégrité et normalisation des valeurs.

| Fichier dans `internal/store` | Méthodes |
|---|---|
| audit.go | `AddAudit` |
| occupancy.go | `SetOccupancyProvider`, `SetOccupancySensorMapping` |
| railway.go | `SetBlockOccupied`, `SetFeedbackMapping` |
| sessions.go | `CreateSession` |
| users.go | `CreateUser`, `UpdateLastLogin` |

### Écriture conditionnelle ou transactionnelle

Dépôt SQLite. La vérification et la mutation forment une unité de travail.

| Fichier dans `internal/store` | Méthodes |
|---|---|
| dccex_turnouts.go | `ConfirmDCCEXTurnoutDeclaration` |
| leases.go | `CreateLease`, `HeartbeatLease`, `TransferActiveLease`, `RenewActiveLeaseForCommand`, `MarkLeaseStopping`, `MarkLeaseStoppingForSession`, `ReleaseLease`, `BeginLeaseStop`, `RecordLeaseStop`, `RequireFunctionOff`, `CompleteFunctionOff` |
| railway.go | `SetBlockOccupiedObserved`, `CreateLocomotive`, `UpdateLocomotive`, `DeleteLocomotive`, `ReplaceLocomotives` |
| sessions.go | `CreateVerifiedSession`, `RotateSessionTokens`, `TouchSession`, `RevokeSession`, `RevokeUserSessions` |
| signal_crud.go | `CreateSignal`, `UpdateSignal`, `CreateSignalProfile`, `UpdateSignalProfile`, `CreateSignalDecoderProfile`, `UpdateSignalDecoderProfile` |
| signal_decoder_profiles.go | `SetSignalDecoderProfile`, `DeleteSignalDecoderProfile` |
| signals.go | `SetSignalProfile`, `SetSignal`, `DeleteSignal`, `DeleteSignalProfile`, `ReplaceSignalDefinitions` |
| topology.go | `ReplaceTopologyDefinition` |
| users.go | `CreateFirstUser`, `SetUserEnabled`, `SetUserRole`, `SetPassword` |

### Décision métier avec accès aux données

Service pour la décision. Dépôt pour les lectures et la précondition atomique finale.

| Fichier dans `internal/store` | Méthodes |
|---|---|
| dccex_turnouts.go | `SyncDCCEXTurnoutBindings` |
| layout_presentation.go | `ReplaceLayoutPresentation` |
| layout_signal_deletion.go | `PlanLayoutImport`, `ImportLayoutVersion` |
| occupancy.go | `ResolveOccupancySensorMapping` |
| presentation_snapshot.go | `UpdateLayoutPresentation` |
| routes.go | `RouteHasActiveConflict`, `ValidateRouteActivation` |
| layout_import.go | `ValidateLayoutImport`, `ImportLayout` |

### Coordination d’une transition

Service propriétaire de la coordination. Dépôt pour la précondition, la mutation et le snapshot.

| Fichier dans `internal/store` | Méthodes |
|---|---|
| dccex_turnouts.go | `PrepareDCCEXTurnoutCommand`, `WithCurrentDCCEXTurnoutBinding` |
| railway.go | `SetTurnoutState`, `SetTurnoutDesiredPosition`, `SetTurnoutReportedPosition`, `SetTurnoutObservation`, `SetTurnoutCommandResult` |
| routes.go | `ReserveRoute`, `ReserveRouteWithAdmission`, `ActivateRoute`, `ActivateRouteWithAdmission`, `ReleaseRoute` |
| signal_routing.go | `SignalRoutingSnapshot`, `WithSignalRoutingSnapshot` |
| turnout_configuration_guard.go | `WithTurnoutConfiguration` |
| turnout_initialization.go | `BeginTurnoutInitialization` |

### Cycle de vie et outillage

Composition du serveur et administration SQLite.

| Fichier dans `internal/store` | Méthodes |
|---|---|
| railway.go | `SeedDemo` |
| store.go | `Close`, `SetMetrics`, `Migrate` |

## Garanties à conserver

| Invariant | Mécanisme et preuve de référence |
|---|---|
| Une lease vivante par locomotive, état stopping compris | Index partiel sur active/stopping. Les lectures incluent les leases en attente. Voir TestConcurrentLeaseAcquisitionAllowsOneWinner et TestFailedStopSurvivesSweepAndRestart. |
| Deux routes incompatibles ne peuvent être réservées | Le prédicat de conflit porte aussi sur les autres lignes et ressources. TestIndependentRouteReservations utilise deux pools sur le même fichier. L’admission d’occupation utilise le service en mémoire. |
| Un binding DCC-EX actif par identité et adresse | Index unique conditionnel, révision de déclaration, conservation des identifiants retirés. Voir TestDCCEXBindingRevisionsRetirementAndStaleConfirmation et TestDCCEXBindingAllocationRollbackAndNoObservation. |
| Configuration cohérente au remplacement | FK, cascades ciblées, identités composées et transaction de remplacement. Voir TestInvalidLayoutPresentationRollsBackLayoutImport. Une erreur de validation ne supprime pas les données existantes. |
| Session utilisable et identité unique | Unicité des hashes, noms en COLLATE NOCASE SQLite, révocation nullable et compte activé. Voir TestRefreshSingleConsumption et TestRotationRechecksPreviouslyReadSession. |
| Reprise fiable | Conserver la distinction entre NULL et une valeur, les booléens 0/1 et les échéances UTC. Les comparaisons TEXT à fractions variables sont analysées dans REF-037. |
| Résultat vérifiable | ErrNotFound, ErrConflict, annulation et erreur de stockage restent distinguables. Un résultat de commit incertain interdit toute annonce de succès ou répétition de commande active. |
| Concurrence et composition | Configurer les PRAGMA par connexion. Les réglages de la connexion initiale et le pool à une connexion ne démontrent pas le comportement après remplacement. Cette qualification étendue relève de REF-018b. |

Les opérations ajoutées en REF-033 suivent les mêmes frontières. `CheckReady`
lit les tables de gestion et valide une écriture dans la table mono-ligne
`readiness_probe`. `AuditStats` est une lecture de diagnostic. `QueueAudit` assure la
coordination du tampon d'audit au sein de la composition SQLite ; `AddAudit`
reste l'écriture atomique persistante.
