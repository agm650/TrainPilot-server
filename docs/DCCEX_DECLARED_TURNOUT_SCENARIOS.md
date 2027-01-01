# DEX-TURN-009 — Scénarios logiciels DCC-EX déclarés

Version cible : 2.0.0. Référence historique de DEX-TURN-009 (`8bce8c6`,
28 novembre 2026) : HTTP 1.27.0, Events 1.20.0, layout 12.
Les [versions courantes](API_COMPATIBILITY.md#versions-courantes-de-la-préparation-200)
ont évolué depuis. Les résultats datés ci-dessous restent ceux de cette campagne.
Cette matrice relie chaque exigence du ticket à des tests exécutables.
Les transports TCP/UDP utilisent des fixtures locales. Aucun banc matériel
n’est sollicité. La recette physique reste DEX-TURN-010.

## Scénario complet du serveur

[`TestDeclaredTurnoutServerLifecycleRequiresExplicitInitialization`](../internal/api/declared_turnout_lifecycle_test.go)
utilise une base SQLite sur disque, le pilote DCC-EX réel et une centrale TCP
simulée. Les services d’occupation, d’itinéraire et de signalisation sont actifs.

Le scénario vérifie successivement :

1. La création ciblée d’un objet manquant, en préservant un objet étranger.
2. Le maintien du signal à STOP et de l’aiguillage à `unknown` en REST/snapshot.
3. Le refus d’initialisation pour occupation inconnue, puis occupée, sans mouvement.
4. L’initialisation explicite, l’activation d’itinéraire et le calcul de WARNING
   pour la limite aval restrictive de la fixture.
5. Le refus d’initialisation pendant l’itinéraire actif.
6. La perte TCP : notification aux clients connectés et snapshot inconnu pour
   un client qui se reconnecte. Les objets conservés restent non initialisés.
7. L’absence de création, mouvement, suppression, commande de traction,
   alimentation implicite ou action EEPROM pendant la reprise conforme.
8. Le redémarrage des services et la réouverture du même fichier SQLite : IDs
   et révisions stables, ancienne position rapportée inutilisable.
9. La perte des objets gérés simulant un redémarrage central : recréation
   ciblée au même ID, état initial inutilisable, objet étranger préservé.
10. La nouvelle initialisation explicite et une observation de qualité `station`.

Une réponse native fraîche ne lève jamais à elle seule l’exigence
d’initialisation. La fixture conserve volontairement un état logique par défaut
opposé à la cible pour vérifier cette distinction.

## Matrice de non-régression

Les noms ci-dessous sont ceux des tests Go. Les tests complémentaires prouvent
les limites de chaque couche ; ils ne constituent pas tous un second serveur
complet. Les chemins regroupent les assertions correspondantes.

| Situation | Preuve logicielle et résultat attendu |
| --- | --- |
| Démarrage, inventaire conforme | Scénario complet, phase redémarrage ; `TestDeclaredReconciliationCreatesAndPreservesConformingObjects` : aucun objet conforme réécrit, lecture ciblée, état inconnu tant que non initialisé. |
| Serveur redémarré, centrale conservée | Scénario complet avec SQLite rouvert ; `TestDCCEXBindingsPersistAndRemainLocal` : associations/provenance conservées, aucun mouvement. |
| Ethernet coupé puis reconnecté | Scénario complet avec rupture TCP ; `TestConnectionLossBecomesDegradedThenOffline` et `TestDeclaredReconnectPreservesObjectsButRequiresExplicitInitialization` : invalidation dès perte reconnue, reprise restrictive sans mouvement. Une vraie coupure Ethernet reste à mesurer. |
| Centrale redémarrée, objets absents | Scénario complet, phase recréation : même ID réservé, création ciblée, `unknown` jusqu’à l’action explicite. |
| Objets restaurés après redémarrage central | `TestDeclaredPowerPulseAndIdentityInvalidateReadyEpoch` : une nouvelle identité invalide même sur le même flux ; reconnexion du scénario complet avec objets conservés, sans confiance dans leur état initial. |
| Objet étranger au même identifiant | `TestDeclaredReconciliationRefusesForeignOrIncompatibleObjects` : refus sans modification, même pour une définition DCC apparemment conforme sans provenance locale. |
| Objet géré de type/adresse différent | `TestDeclaredReconciliationCorrectsOnlyOwnedPreviousAddress` et test de conflits : correction de l’ancienne adresse possédée ; refus des définitions incompatibles. |
| Coupure pendant réconciliation/commande | `TestDeclaredInterruptedCreationNeverAcquiresOwnership` : création sans acceptation connue non adoptée au retour ; `TestDeclaredInterruptedCommandIsNotReplayedAfterReconnection` : aucune confirmation ni rejeu après coupure avant lecture terminale. |
| Réponse tardive, dupliquée ou ancienne | `TestDeclaredQueryCancellationRetiresStreamAndDoesNotBlockStop`, `TestDeclaredReadDoesNotPromoteInitialState` et `TestDeclaredExternalChangesAndRetiredEvents` : anciens flux/associations rejetés, doublons insuffisants pour initialiser. |
| Voie OFF puis ON | `TestDeclaredPowerLossPublishesUnknownAndMasksPersistedTurnoutState`, `TestDeclaredPowerInterruptionRequiresNewInitialization` et `TestDeclaredSignalRemainsStopUntilExplicitReinitialization` : REST/événements inconnus, cache d’itinéraire inutilisable, STOP jusqu’à réinitialisation. |
| Import concurrent ou changement d’adresse | `TestDCCEXBindingLeaseIsPreemptedByLayoutMutation`, `TestDCCEXCommandPreparationRejectsDefinitionReplacedAfterRead` et `TestDeclaredManagerReconcilesChangedLayout` : anciennes opérations invalidées, nouvelle révision vérifiée. |
| Aiguillage composé partiellement lu | `TestDeclaredCompoundRecoveryRequiresCurrentCompleteEpochAndInitialization` et `TestSignalTurnoutProbeNeverMergesPartialRounds` : pas de mélange de lectures/époques, position non exploitable. |
| Une aiguille en conflit | `TestDeclaredManagerPreparesIndependentBindingsAndResumesAfterReconnect`, `TestDeclaredLocalRefusalPreservesIndependentInitializedOutput` et test composé ci-dessus : préparation et itinéraires indépendants préservés. |
| STOP/voie OFF pendant lecture muette | `TestDeclaredQueryCancellationRetiresStreamAndDoesNotBlockStop`, `TestDeclaredPowerOffDoesNotWaitForSilentTurnoutRead` et `TestSignalIOCannotDelayEmergencyOrPowerOff` : priorité de sécurité conservée. |
| Mode brut, z21 et simulateur | `TestCompoundTurnoutHTTPToDriverAndWebSocket`, `TestRailwayServiceCommandsSimpleTurnoutThroughDCCEX`, suites de conformité accessoires/simulateur : qualité et modes existants conservés. |
| Ancien client ou ancienne archive | `TestLegacyLayoutArchiveImportsAsSimpleTurnout`, `TestTurnoutInitializationArchiveRoundTrip`, `TestTurnoutInitializationPersistsAndLegacyImportPreserves` et suite de conformité HTTP/WS : formats antérieurs lisibles, séquence omise préservée, ajout HTTP compatible. |

Points d’entrée : [API](../internal/api/declared_turnout_lifecycle_test.go),
[pilote](../internal/station/dccex/turnout_recovery_test.go),
[réconciliation](../internal/station/dccex/turnout_reconcile_test.go),
[reprise des signaux](../internal/service/declared_turnout_recovery_test.go),
[stockage](../internal/store/dccex_turnouts_test.go),
[archives](../internal/transfer/turnout_initialization_test.go).

## Vérifications reproductibles

```bash
go test -race ./internal/api -run '^TestDeclaredTurnoutServerLifecycleRequiresExplicitInitialization$' -count=3
go test -race ./internal/station/dccex -run '^TestDeclared(Interrupted|PowerOff)' -count=3
go test -race ./...
CGO_ENABLED=0 go test ./...
go vet ./...
mkdir -p /tmp/trainpilot-linux-arm64
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o /tmp/trainpilot-linux-arm64/ ./cmd/dccd ./cmd/dccctl ./cmd/dcc-api-conformance ./cmd/trainpilot-bench
```

Vérifier aussi `gofmt -l .`, les références locales OpenAPI/AsyncAPI et
l’inventaire de conformité. Les tests de contrats s’exécutent dans la suite
complète. Une compilation croisée ne prouve pas une exécution sur ARM64.

## Résultats du 28 novembre 2026

- `go test -race ./...` : 1 478 tests passent dans 33 packages.
- `CGO_ENABLED=0 go test ./...` : 1 478 tests passent dans 33 packages.
- Les quatre nouveaux scénarios passent aussi sur trois répétitions avec `-race`.
- `go vet ./...`, formatage et références locales OpenAPI/AsyncAPI : vérifiés.
- Les quatre exécutables compilent sans CGO pour Linux ARM64 ; leurs fichiers
  sont des ELF AArch64 liés statiquement. Ils n’ont pas été exécutés sur ARM64.

## Limites

La rupture simulée est une fermeture TCP ; elle ne mesure pas le temps de
détection d’un câble retiré laissant un socket silencieux. Les tests avec lecteur
muet vérifient séparément timeout, retrait du flux et priorité de sécurité.
Les essais physiques doivent relever ces délais sur le firmware réel.

Les retours `station` ne prouvent ni réception du paquet DCC par le décodeur,
ni position des lames. Les options de compilation du firmware, son EEPROM,
les temporisations mécaniques et la détection réelle d’occupation restent à
qualifier. Une observation externe simulée n’est pas une détection DCC-EX validée.
