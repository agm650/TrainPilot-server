# Scénarios reproductibles — automatisation des signaux

Ces scénarios concernent `trainpilot_tickets/Lot_D/AUTO-005`. Ils n'envoient
aucun ordre à une centrale réelle. Le simulateur et les centrales UDP locales
des tests servent de banc logiciel.

| Situation | Test de référence | Résultat attendu |
| --- | --- | --- |
| Matrice BAL, UNKNOWN et itinéraires | `TestBALMatrixAndExplicitTerminal`, `TestBALRouteSelectionAndUnknownPolicy` | STOP si protégé inconnu ; WARNING si seul le suivant est inconnu ; jamais CLEAR sans conditions requises |
| Bruit et stabilité | `TestSignalOpeningStabilityAndImmediateRestriction` | Ouverture stable 500 ms ; restriction immédiate ; nouvelle route remet le délai à zéro |
| Transfert entre deux cantons | `TestAutomaticSignalPropagationAndAtomicTrainTransfer` | Pas de CLEAR transitoire pendant une mise à jour atomique |
| Perte Ethernet/R-BUS puis reprise sans mouvement | `TestAutomaticBALZ21RecoveryWithoutTrainMovement/DCC=false` | Anciennes observations invalidées ; STOP initial ; reprise après nouvelles réponses R-BUS |
| Coupure DCC puis reprise | `TestAutomaticBALZ21RecoveryWithoutTrainMovement/DCC=true` | Aucun ancien vert rejoué ; groupes R-BUS partiels restent restrictifs |
| Aiguillage déplacé pendant coupure réseau | `TestSignalRecoveryRequiresFreshTurnoutQueryAfterReconnect` | Lecture réelle de chaque sortie ; ancien alignement persisté insuffisant |
| Appareil composé partiellement lu | `TestSignalTurnoutProbeNeverMergesPartialRounds` | Pas de fusion de réponses entre rondes ou générations |
| Débit de reprise | `TestSignalResynchronizationOpeningPacing`, `TestSignalResyncPacingIsCancelableAndNeverDelaysStop` | Ouvertures espacées ; STOP non retardé |
| Route inversée ou ambiguë | `TestSignalRouteCannotAuthorizeUsingAnExtraProtectionBlockBehindSignal`, `TestFixedSignalConflictSelectionIsStable` | Pas d’ouverture depuis un canton déclaré en protection supplémentaire ; pas de générations qui oscillent selon l’ordre des maps |
| Conflit simultané | `TestConcurrentRouteReservationsCheckSharedResourcesAtomically` | Une seule réservation incompatible acceptée |
| Conflit observé au runtime | `TestSignalJournalRecordsRouteConflict` | STOP et raison `route_conflict`, avec itinéraire dans le journal |
| Libération pendant une ouverture lente | `TestRouteReleasePreemptsInflightManualOpening` | Écriture annulée ; STOP ; pas de rejeu manuel |
| Changement de mode concurrent | `TestSignalModeChangePreemptsConcurrentOpening` | Annulation, mode persisté et auteur/résultat audités |
| Redémarrage | `TestManualSignalRespectsRouteLocksAndDoesNotReplay` | Cible manuelle non restaurée ; STOP préalable |
| Journal et confidentialité | `TestSignalJournalRecordsCausalOccupancyAndRecovery`, `TestSignalJournalIsBoundedOwnedAndRetainedAcrossReload`, `TestSignalJournalSanitizesTransportErrors` | Contexte horodaté, 128 entrées maximum, copies indépendantes, erreurs génériques |
| API et métriques | `TestSignalJournalRESTAndPermissions`, `TestSignalMetricsAreBoundedAndDistinguishRecovery` | Lecture autorisée, labels bornés, distinction reprise/rafraîchissement/erreur |

Répéter la campagne logicielle :

```sh
go test -race ./internal/service ./internal/api ./internal/store ./internal/observability \
  -run 'Test(BAL|AutomaticSignal|AutomaticBAL|Signal|ManualSignal|RouteRelease|FixedManualSignal|ConcurrentRoute|RoutingMutation)' \
  -count=5 -timeout 15m
```

Les calculs purs et le filtre de stabilité utilisent des entrées et instants
explicites. Les scénarios d'intégration attendent la convergence observable ;
leur temps réel dépend du transport local et de la charge de la machine.
La temporisation de sécurité ne suit aucune horloge d'exploitation accélérée.

La validation complète du dépôt reste `go test -race ./...`, `go vet ./...`
et la compilation portable CGO désactivé.

## Recette physique restante

Statut : **NOT_TESTED** pour ces évolutions. Reprendre les mêmes scénarios avec
z21, 10819 et ATtiny85, selon [la procédure de banc](hardware-tests/signals/README.md).
Enregistrer versions, configuration, traces, journal et observations des LED.
Le prototype peut garder sa dernière couleur sans DCC : le serveur doit alors
la considérer non confirmée. DCC-EX matériel reste reporté à SIG-020.
