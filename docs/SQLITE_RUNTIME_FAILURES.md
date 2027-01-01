# REF-018b — Défaillances SQLite en exploitation

Qualification avec `modernc.org/sqlite v1.42.2`, sans substitution de pilote.
Le pool reste limité à une connexion ; WAL, foreign keys et durabilité restent
inchangés. Chaque connexion reçoit les PRAGMA du DSN.

| Point de panne | Résultat et récupération | Preuve automatisée |
| --- | --- | --- |
| Attente du pool | Retour de l'erreur de contexte, callback non exécuté | `TestRuntimeCancellationPanicAndPoolWait` |
| Deux writers indépendants | `SQLITE_BUSY` avant callback ; nouvel essai explicite après libération | `TestRuntimeIndependentWriterContention` |
| BEGIN en échec, état de transaction inconnu | Connexion physique écartée, callback non exécuté ; les données non commitées sont annulées avant réutilisation | `TestRuntimeBeginFailureDiscardsConnectionWithUncertainTransactionState` |
| Annulation pendant la construction de résultats | Résultats fermés par le pilote, checkpoint WAL et writer récupérés | `TestCancellationDuringResultConstructionDoesNotLeakWALReader`, `TestCanceledQueryReleasesRowsAndWALLocks` |
| Annulation après succès | Aucune interruption ne déborde sur la transaction suivante | `TestCancelAfterCompletedQueryDoesNotInterruptNextOperation` |
| Annulation après écriture ou panic | Rollback indépendant du contexte annulé, aucune écriture partielle | `TestRuntimeCancellationPanicAndPoolWait` |
| Contrainte différée au commit | Échec retourné, rollback, aucun succès ni donnée partielle | `TestRuntimeDeferredCommitFailureRollsBack` |
| Base pleine, rollback automatique SQLite | `SQLITE_FULL` conservé avec `ErrRollbackFailed` ; connexion écartée | `TestRuntimeFullDatabaseDiscardsFailedRollbackConnection` |
| Commit puis rollback en échec | Les deux erreurs restent accessibles avec `errors.Is/As` ; connexion écartée | `TestRuntimeCommitAndRollbackErrorsAreBothRetained` |
| Remplacement de connexion | `foreign_keys=1`, `busy_timeout=5000`, pool utilisable | Tests FULL et `TestPragmasSurviveConnectionReplacement` |
| Renouvellement avant mouvement | Refus avant envoi et aucun événement de vitesse | `TestPersistenceFailureBeforeDriveAndAfterTransmittedStop` |
| Renouvellement après STOP envoyé | STOP et son événement conservés, échéance initiale inchangée, erreur métrique | Même test ; réconciliation par sweep après retour de la DB |
| Lecture de configuration occupation | Effacement des observations, état unknown publié ; lecture réussie insuffisante pour réutiliser l'ancien free | `TestOccupancyStorageFailureInvalidatesCachedFreeUntilNewObservation` |
| Sweep indisponible | Inhibition immédiate, STOP après 2 s de timeouts continus ; erreur non transitoire restrictive immédiatement | `TestStorageContentionInhibitsBeforeEmergencyStop`, `TestStorageStopRetriesOfflineAndReconcilesLiveLease` |
| Authentification indisponible | HTTP 503 y compris STOP ; arrêt interne et commande locale disponibles | `TestStorageLossDeniesHTTPAndStopsSimulator` |

Le test FULL fixe `max_page_count` à la taille initiale d'une base temporaire.
Il n'épuise jamais le disque hôte. Les tests vérifient ensuite `integrity_check`
et `foreign_key_check`. Le rollback échoué faisait auparavant retourner la
connexion au pool ; le test reproduit désormais son élimination effective.

## Erreurs auparavant ignorées

- Les sweeps critiques retournent et comptabilisent leurs erreurs depuis 018a.
- Le constructeur occupation initialise uniquement unknown. L'échec de sa
  première lecture ne crée aucun canton libre.
- La configuration des métriques occupation est best effort. Les échecs de
  mapping invalident désormais aussi les observations runtime.
- Les callbacks de disponibilité et de puissance ne retournent pas d'erreur à
  leur producteur. Une lecture de mapping échouée invalide les états, y compris
  dans ces callbacks. La reprise exige de nouveaux retours.
- Les reloads signal ignorés par la boucle ont déjà invalidé la configuration
  avant de retourner une erreur. Les lectures de routage échouées inhibent les
  ouvertures ; aucune liste vide de remplacement n'autorise une activation.
- Les `Aspect`/normalisations dont l'erreur est ignorée utilisent une
  configuration déjà validée. Les lectures de contexte de journal et touches
  de session restent best effort, sans autoriser une commande.

## Budgets, diagnostics et reprise

Le timeout SQLite général reste 5 s. L'acquisition du pool respecte le contexte.
SQLite peut terminer certaines attentes de verrou seulement à la fin de son
busy timeout. La readiness utilise son propre budget de 50 ms et restaure le
réglage, ou écarte la connexion. Les nettoyages commit/rollback utilisent chacun
un contexte indépendant borné à 5 s, afin de terminer malgré l'annulation HTTP.
Le sweep conserve son probe de 250 ms et sa grâce validée de 2 s.

`trainpilot_store_transactions_total{result="rollback_error"}` distingue un
rollback échoué. Les valeurs existantes commit/rollback/begin_error/
commit_error/panic sont conservées. Les logs d'opération et compteurs de
commandes restent corrélés ; l'occupation unknown et les obligations STOP/OFF
alimentent les dashboards existants. L'alerte de perte d'audit reste indépendante
de la centrale. Les règles Prometheus se vérifient avec leurs fixtures ; leur
installation sur un réseau ferroviaire n'est pas une preuve de sécurité.

Aucune commande de mouvement n'est rejouée automatiquement. Seules les
corrections restrictives déjà prévues sont réessayées. Une erreur de commit ne
prouve jamais que le matériel n'a rien reçu. Les obligations persistantes restent
exclusives jusqu'à leur achèvement et la reprise requiert des observations fraîches.
Voir aussi [la matrice d'atomicité](OPERATION_ATOMICITY.md).

Les tests simulateur qualifient les décisions logicielles. Les recettes physiques
STOP/OFF, la coupure électrique et une panne réelle du système de fichiers
restent à exécuter sur un banc autorisé avant livraison matérielle.
