# REF-019 — Invariants et séquences reproductibles

La campagne emploie SQLite temporaire, le simulateur et les horloges factices.
Le modèle de référence lease conserve séparément l'instant, l'échéance, le
propriétaire, la vitesse attendue et l'obligation d'arrêt. Le modèle route
conserve deux routes incompatibles et l'état d'occupation de leur protection.
Le modèle signal impose les conditions nécessaires à une ouverture.
Ils ne réutilisent ni les requêtes d'admission ni les calculateurs de production.

Après chaque transition, les tests comparent les états persistants et runtime
au modèle. La campagne lease consomme le stream complet jusqu'à un événement
barrière et vérifie sa continuité. Les contrôles n'exigent pas qu'un canton
reste libre après activation : un passage sur une route active est permis.

| Invariant / source de vérité | Contrôle positif et négatif |
| --- | --- |
| Lease exclusive, obligations STOP avant libération / SQLite et contrat | `TestGeneratedLeaseSafetyInvariants`, corpus expiration/release ; mutants deux propriétaires et libération prématurée ; `TestFailedStopSurvivesSweepAndRestart` (REF-016) |
| Routes incompatibles / conflits persistants | `TestGeneratedRouteAndOccupancyInvariants` réserve et libère deux routes ; mutant deux routes vivantes ; `TestIndependentRouteReservations` (REF-037b) |
| Admission sur occupation libre / snapshot protégé | Corpus réserve puis occupied/unknown avant activation ; mutant activation interdite ; `TestRouteOccupancyDuringTurnoutCommand` (REF-014), admission finale concurrente existante |
| Inconnu/absent/périmé différent de libre / observations et horloge | Séquences free/occupied/unknown ; mutant unknown remplacé par free ; `TestOccupancyAggregationSafetyRules`, fraîcheur et panne de stockage REF-018b |
| Retour partiel ou périmé différent de confirmation actuelle / identité, génération et endpoints | Les activations générées traversent les commandes et retours du simulateur ; `TestRailwayServiceReproducesPartialAccessoryFailure`, `TestRailwayServiceIgnoresStaleConfirmationForNewCommand`, `TestSignalTurnoutProbeNeverMergesPartialRounds` injectent les cas négatifs |
| Ouverture sous protection valide / occupation, disponibilité, urgence et génération | `TestGeneratedSignalRecoveryInvariants` inclut import, OFF/ON, offline/online et urgence ; mutant ouverture VL sans protection ; stabilité et fencing REF-008, `TestSignalLayoutBarrierCancelsOpeningAndReplacesEndpoint` |
| Reconnexion sans mouvement implicite / commandes du simulateur | Les retours online/import ne commandent pas de traction ; modèle de vitesse et mutant mouvement implicite ; tests de perte/retour de centrale et absence de rejeu existants |
| STOP/OFF prioritaire, obligations persistantes / gate et driver | Séquences STOP/OFF/expiration ; `TestSafetyCommandPreemptsQueuedOrdinaryCommands`, `TestSignalRestrictiveCommandPreemptsOpeningAndAuditsFailure`, `TestMomentaryFailedOffRetriesAndBlocksLeaseRelease` injectent préemption et échec OFF |
| Événements ordonnés et resynchronisation / bus et snapshot serveur | Barrière complète après chaque transition lease ; `TestGeneratedWebSocketResynchronizationInvariants` reconnecte, publie et demande un snapshot ; mutants snapshot périmé/incomplet et tests overflow/duplication existants |

Les régressions réduites sont conservées dans
`internal/service/testdata/invariants/regressions.json`. Elles incluent
les bornes REF-037a (avant l'expiration à la nanoseconde, égalité, renouvellement
refusé), REF-014 et les obligations exclusives REF-016. Les formats historiques
de date et les connexions indépendantes gardent leurs tests REF-037 dédiés.
Les échecs affichent le domaine, la graine et toute la séquence exécutée.
Un cas réduit supplémentaire peut être ajouté au JSON pour le rejouer à chaque CI.

## Campagnes et budgets

Le smoke est inclus dans `go test ./...`, sans nouveau service ou outil.
Trois graines fixes 14/16/37, 64 transitions par domaine, trois domaines,
plus quatre corpus et 36 cycles WebSocket. Le mode long utilise le même harnais.

```bash
go test ./internal/service -run 'TestGenerated|TestInvariantMonitors|TestSignalInvariant' -v
go test ./internal/api -run 'TestGeneratedWebSocket|TestSnapshotInvariant' -v
TRAINPILOT_INVARIANT_STEPS=1000 go test ./internal/service -run '^TestGenerated' -count=1
TRAINPILOT_INVARIANT_SEED=37 TRAINPILOT_INVARIANT_STEPS=1000 go test ./internal/service -run '^TestGenerated' -v
```

Mesures locales du 30 décembre 2026 : 9 000 transitions générées plus corpus
en 1,405 s ; cinq répétitions du smoke service avec race detector en 12,822 s ;
WebSocket avec race detector en 2,811 s. Le budget attendu du smoke est inférieur
à 30 s par paquet sur cette machine. Les limites réseau existantes bornent une
panne de test et ne servent pas à attendre le temps métier.

Ces campagnes bornées et les barrières de concurrence de REF-014/016/037
explorent des ordonnancements choisis. Elles ne prouvent pas tous les
interleavings. Une confirmation `assumed` du simulateur ne prouve aucune
position physique. Les moniteurs du benchmark restent indépendants et utilisables.
