# Backend, erreurs et contrat commun — REF-028

`database.backend` est optionnel. Une ancienne configuration conserve SQLite,
comme une valeur absente ou vide. La seule valeur explicite acceptée est `sqlite`.
`internal/database.Open` valide le sélecteur avant toute ouverture ou migration.
Un moteur inconnu est refusé sans fallback, création de DB ou verrou SQLite.

Le serveur sélectionne son adaptateur à la composition. Les commandes de
sauvegarde/restauration chargent et valident la même configuration avant
d'inspecter SQLite. Les outils admin HTTP/socket n'ouvrent pas un autre stockage.
Les paramètres `path` et `journalMode` restent ceux de SQLite. Aucun pilote de
serveur, paramètre distant obligatoire ou dépendance d'installation n'est ajouté.

La vérification de snapshot propre à SQLite se trouve dans `backup/sqlite.go`.
Les collecteurs de taille DB/WAL et de pool sont isolés dans
`observability/sqlite.go`. Le format de sauvegarde existant et tous les noms,
descriptions et labels des métriques restent conservés. Le label de moteur des
erreurs vaut toujours `sqlite`, seul backend opérationnel.

## Classes d'erreurs

Les erreurs SQL immédiates et différées de lecture sont classées dans l'adaptateur
SQLite. `errors.Is` reconnaît les classes de `persistence/faults`. Le texte et la
cause originale restent disponibles pour les diagnostics internes et `errors.As`.

| Classe | Signification |
|---|---|
| ErrNotFound | Ressource absente ; conserve les sentinelles existantes |
| ErrConflict | Transition conditionnelle ou unicité métier refusée |
| ErrConstraint | Intégrité persistante, dont FK et contraintes SQL |
| ErrUnavailable | Connexion fermée, contention, lecture seule, disque plein, E/S ou stockage inaccessible |
| ErrTransactionUncertain | Transaction terminée sans confirmation fiable de son résultat ; conserve l'alias ErrRollbackFailed |

Une annulation de l'appelant reste une annulation. Une erreur de programmation ou
de conversion non reconnue reste une erreur inattendue. Aucune classification ne
transforme une issue incertaine en réussite ou en simple archive invalide.
Les protections publiques de REF-009 conservent leurs statuts et leur masquage.

En panne de stockage, l'authentification HTTP reste restrictive, y compris pour
STOP. Un timeout d'inventaire bloque immédiatement les nouvelles commandes de
conduite ; l'arrêt automatique global suit le budget continu validé de 2 s.
Une panne autre qu'un timeout garde son arrêt automatique immédiat. La commande
locale de la centrale reste le moyen opérateur en mode dégradé. Aucun bypass
d'authentification ni acquittement physique fictif n'est ajouté. Les preuves
automatisées portent sur le simulateur et les pannes SQLite injectées.

## Qualification commune

`persistence/contracttest.Run` n'importe aucun SQL ni pilote. Chaque backend doit
fournir une fixture réelle et une ouverture indépendante sur le même stockage.
SQLite est exécuté par `store/backend_contract_test.go`, sans cas ignoré.

Le contrat couvre normalisation/collation des noms, absences et conflits, dates
avec offsets et nanosecondes, champs nullables, leases actives/stopping exclusives,
grâce inclusive, historique libéré, rotation de session à gagnant unique, FK et
rollback d'import, annulation, allocation de bindings concurrente et remplacement
d'un binding retiré sans réutilisation de provenance. Il exige aussi une panne
réelle de résultat incertain et la preuve que l'effet peut déjà être committé.
La fixture SQLite termine volontairement la transaction après cet effet ; les
COMMIT/ROLLBACK du wrapper échouent et sa connexion est remplacée.

Les tests spécifiques au moteur complètent ce contrat : SQLITE_FULL sans remplir
le disque hôte, commit différé refusé, rollback échoué, cancellation, remplacement
de connexion/PRAGMAs, migrations et contention du probe d'écriture. La suite commune
ne remplace pas ces injections ni les invariants applicatifs STOP/OFF.

Un futur moteur ne sera annoncé compatible qu'après la même qualification,
complétée par ses injections réelles de panne. Son éventuel secret devra venir
d'un fichier protégé ou d'une variable d'environnement, jamais d'un log ou d'un
argument de commande. Les deux sources seront exclusives. Les connexions distantes
devront vérifier TLS, le certificat et le nom du serveur par défaut. Ces règles
définissent une politique future ; aucune option réseau inutilisée n'est exposée.
