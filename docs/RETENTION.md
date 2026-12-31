# Rétention SQLite et maintenance — REF-015b / REF-023

## Politique validée

La purge automatique est active après les migrations au démarrage, puis chaque
nuit à **01 h 00 locale**. Les mêmes règles s'appliquent aux demandes manuelles.
Un arrêt prolongé est rattrapé au démarrage. La prochaine échéance utilise le
calendrier local, pas un intervalle de 24 heures. Une heure répétée ne provoque
pas deux exécutions ; une heure inexistante reporte au premier instant valide.

| Catégorie | Conservation par défaut | Début du délai et protections |
| --- | --- | --- |
| Audit | 14 jours | Date de l'événement. Les 14 jours remplacent la proposition de 90 jours de phase 2. |
| Leases | 7 jours | Date de libération définitive, jamais expiration. Toute obligation OFF protège sa lease. Les états active/stopping sont exclus. |
| Sessions | 7 jours | Révocation, ou expiration des deux jetons. Toute lease conservée, réservation de route, référence d'audit ou requête en cours protège la session. |
| Sauvegardes automatiques pré-purge | 7 jours | Date du nom d'archive produit par le serveur ; suppression seulement après création et vérification d'une nouvelle sauvegarde. |

Une session avec refresh encore utilisable ne devient pas éligible sur la seule
expiration du jeton d'accès. Les WebSockets épinglent leur session jusqu'à la
fin des hooks de déconnexion. Les références indirectes aux sessions dans
`routes.reserved_by_session` et l'audit sont vérifiées en plus des FK des leases.
Les obligations OFF ne sont jamais supprimées en cascade. La configuration,
les utilisateurs, mots de passe, profils, bindings, réservations et états
nécessaires à la reprise restent hors des catégories de purge.

Le schéma SQLite 2 ajoute une date fiable `released_at`. Pour une lease déjà
libérée lors de la migration, cette date est celle de la mise à jour : les sept
jours commencent alors, par prudence. Les nouvelles libérations utilisent
l'horloge du contrôle. Voir [les migrations](SQLITE_MIGRATIONS.md).

## Configuration

```json
{
  "maintenance": {
    "sessions": "7d",
    "audit": "14d",
    "leases": "7d",
    "backupRetention": "7d",
    "backupDirectory": "/var/backups/dccd/pre-purge",
    "runAt": "01:00",
    "batchSize": 100
  }
}
```

Ces valeurs, sauf le chemin d'exemple, sont les défauts du serveur. Sans
`backupDirectory`, le répertoire est le chemin de base suivi de
`.maintenance-backups`. Le compte du serveur doit pouvoir créer ce répertoire
privé dans son parent. Choisir un chemin absolu dans une installation.
Les durées acceptent des jours entiers (`7d`) ou les unités Go (`24h`, `30m`).
Un jour de rétention vaut 24 heures écoulées ; l'horaire quotidien utilise le
calendrier local. Les durées doivent être positives et au plus de 36 500 jours.
`batchSize` est compris entre 1 et 1 000. Les changements de politique JSON
s'appliquent au prochain démarrage.

La conservation illimitée n'est pas le mode retenu. Pour un besoin d'archivage
plus long, conserver des sauvegardes distinctes sur un support dimensionné et
surveillé. Ne pas étendre silencieusement les délais de production.
Les fichiers de logs restent sous logrotate ; Loki conserve sa propre politique.

## Diagnostic et purge à la demande

L'opération est réservée à un administrateur authentifié. `dccctl` appelle le
serveur ; il n'ouvre pas le fichier SQLite. Les options globales de connexion
et de credentials sont celles des autres commandes.

```bash
# Diagnostic seul, sans sauvegarde ni suppression.
dccctl maintenance purge --type all --dry-run
# Utiliser la politique configurée sur le serveur.
dccctl maintenance purge --type all --apply
# Modifier la durée pour cette invocation seulement.
dccctl maintenance purge --type audit --older-than 14d --apply
dccctl maintenance purge --type sessions,leases --older-than 7d --apply
```

Sans `--apply`, la commande reste un diagnostic. `--apply` et `--dry-run`
sont incompatibles. Les catégories inconnues, doublons et mélange de `all`
avec une autre catégorie sont refusés. Un override ne modifie pas le JSON ni
les protections. Le délai client est de trois minutes (`--timeout` réglable),
celui du moteur de deux minutes. L'endpoint est
`POST /api/v1/maintenance/purge`, contrat HTTP **1.36.0**.

Le rapport JSON contient les cutoffs, lignes examinées, candidates, supprimées
et protégées, le nom de sauvegarde et les volumes avant/après lorsque connus.
Le diagnostic combiné projette les références historiques qui seraient retirées,
puis l'application revalide les références réelles. Des requêtes concurrentes
peuvent donc faire varier les comptages. Une erreur peut survenir après des lots
déjà commités : `complete=false` et les comptages confirmés restent fournis.
`uncertain=true` signale une issue transactionnelle non confirmée ; ne pas
interpréter un tel rapport comme la preuve d'une suppression ou d'un rollback.
`dccctl` affiche ce rapport et sort en échec. Conserver la sauvegarde et le
rapport d'une issue incertaine. Vérifier la base et la récupération sur une
copie restaurée, puis contrôler readiness avant une nouvelle demande explicite.
Une nouvelle invocation observe l'état effectivement conservé ; elle ne permet
pas de déduire rétrospectivement le résultat d'une transaction incertaine. Un second traitement repart de la
base courante, sans doubler les suppressions. HTTP 409 indique une maintenance
déjà en cours, 503 un échec de stockage ou une échéance dépassée.

## Sauvegarde et sécurité des lots

Avant toute suppression, le serveur crée une sauvegarde cohérente via l'API
SQLite de sauvegarde en ligne. La connexion est distincte du pool des commandes.
En WAL, une vue de lecture stable ne bloque pas les écritures ; elle peut retenir
le checkpoint pendant la copie. En journal non-WAL, la copie avance par petits
pas. Aucune copie brute d'un fichier vivant DB/WAL n'est utilisée.

L'archive conserve le format d'installation 1, avec configuration et fichiers
TLS disponibles. Elle est restaurée dans un répertoire temporaire, contrôlée
par `quick_check`, `foreign_key_check`, ouverture avec le schéma courant et test
de readiness. Elle est publiée seulement après ces vérifications. Aucune
centrale n'est contactée par cette recette. Les comptes et tokens présents
rendent ces archives sensibles : répertoire 0700, archives 0600.

Le répertoire géré doit être nouveau ou porter le marqueur d'appartenance créé
pour cette base. Un répertoire existant sans marqueur ou un lien est refusé.
La rotation ne retire que les archives régulières reconnues `pre-purge-*`
âgées de plus de sept jours ; les fichiers étrangers et liens sont conservés.
La nouvelle sauvegarde est vérifiée avant de retirer les anciennes. Si l'espace
manque, aucune donnée n'est supprimée et les anciennes sauvegardes restent :
l'opérateur peut devoir libérer de l'espace ailleurs. La rétention ne remplace
pas une limite de capacité disque ni une copie sur un autre support.

Un seul traitement s'exécute à la fois. Chaque transaction est limitée à 50 ms,
avec un nombre de lignes borné, puis cède le pool entre les lots. Après un
timeout avec rollback confirmé, trois reprises au maximum réduisent la taille
du lot sans avancer le curseur ni allonger le budget. Les compteurs annulés
ne sont pas comptés deux fois. Une issue incertaine interdit toute reprise. Les sessions
sont revalidées avec leurs références et admissions en cours. Aucun verrou
n'englobe la sauvegarde, l'archive ou l'attente entre lots. Les workers de
sécurité démarrent avant la maintenance initiale et restent indépendants.
Un échec de maintenance est journalisé sans retirer les commandes de gestion
ou de sécurité ; les protections de stockage du contrôle restent applicables.

La purge ne lance ni VACUUM, ni ANALYZE, ni checkpoint forcé pendant la conduite.
Elle libère des pages pour réutilisation ; le fichier DB ne rétrécit pas
nécessairement. Le checkpoint WAL habituel reste celui de SQLite. Une réduction
physique éventuelle exige une maintenance opérateur hors circulation, précédée
d'une sauvegarde vérifiée. Suivre [sauvegarde/restauration](BACKUP_RESTORE.md).
Les copies pré-migration sont distinctes et ne suivent pas cette rotation.

## Mesure et surveillance

Le rapport inventorie DB/WAL, tables et indexes via `dbstat`, nombre de lignes
historiques et espace libre. L'inventaire utilise une connexion de lecture
séparée pour une base fichier. Une mesure longue ou impossible échoue avant
suppression. Les labels de métriques ne contiennent aucun identifiant métier.

| Métrique | Interprétation |
| --- | --- |
| `trainpilot_maintenance_runs_total{trigger,result}` | Déclenchements startup/scheduled/manual et résultat borné. |
| `trainpilot_maintenance_records_total{type,result}` | Suppressions confirmées et données protégées, par catégorie. |
| `trainpilot_audit_storage_bytes` | Dernier volume de la table d'audit, hors indexes. |
| `trainpilot_audit_storage_known` | Validité de cette mesure ; actualisée pendant les traitements. |
| `trainpilot_storage_free_bytes` / `trainpilot_storage_free_known` | Espace disponible et validité, mesurés au scrape, cache d'une seconde. |

Une revue opérateur est demandée à **100 Mio d'audit**. Les règles d'exploitation
ajoutent `TrainPilotAuditVolume`, `TrainPilotStorageLow` et
`TrainPilotMaintenanceFailed`. Une valeur inconnue n'est pas traitée comme
un disque vide. L'audit enregistre le déclenchement, l'acteur, le résultat et
les comptages, sans secrets. Les pertes d'audit restent surveillées séparément.

La fixture `TestRetentionRepresentativeVolumeAndBatches` crée 1 000 lignes
anciennes dans chacune des trois catégories, avec références croisées et lots
de 20. Sur Apple M5, Go 1.27.5, SQLite réel : pages allouées **438 272 →
1 335 296 octets**, dont **184 320 octets** de table audit ; WAL **1 437 912
octets** avant purge. La purge de 3 000 lignes et la sauvegarde restaurée et
vérifiée ont pris **2,35 s**. Les pages allouées sont revenues à **438 272**,
mais le fichier principal est resté à **1 335 296 octets**. C'est un ordre de
grandeur de fixture, pas une capacité garantie ni une prévision de production.
Le débit d'événements et les détails d'audit changent fortement ces volumes.

Les tests couvrent dates limites, références, OFF, rollback, résultat partiel,
backup invalide, rétention des copies, restauration, concurrence, arrêt et DST.
La reprise d'un STOP pendant une sauvegarde initiale bloquée est vérifiée avec
le simulateur. La recette matérielle reste distincte.
