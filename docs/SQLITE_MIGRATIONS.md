# REF-005 — Schéma SQLite versionné et embarqué

## Décision de compatibilité

La référence approuvée de l'application **1.2.0** est
`d3b4e7b7153862e0b32bafbc361b4fed73275b2e`. Son schéma non versionné constitue
la seule base existante adoptée. Les variantes expérimentales antérieures ne
sont plus converties automatiquement. Cette rupture est annoncée dans les
[notes de la future livraison](RELEASE_NOTES_2.0.0.md).

SQLite utilise maintenant **`PRAGMA user_version=2`**. Ce numéro ne correspond
ni à la version de l'application ni aux versions HTTP, événements ou archives.
Le format du fichier SQLite et le pilote modernc restent inchangés.

## Source de vérité et adoption

`internal/store/migrations/001_baseline.sql` est embarqué avec `go:embed`.
Il a été capturé depuis une base temporaire ouverte avec le migrateur au schéma
de référence, avant son remplacement. Il contient **44 objets** : tables et
indexes, avec FK, contraintes, bindings DCC-EX, obligations OFF, présentation,
profils et définitions de signalisation, audit et readiness. L'ancien
`migrations/001_init.sql`, incomplet, et les migrations conditionnelles dispersées
ont été retirés. Aucun dossier SQL n'est nécessaire dans une installation.

Empreinte de référence des objets SQL normalisés, triés tables puis indexes :
`7e4ba17eb73715d1b2399ada8511f679b52f4fa77edfdad4a2e2b1a36eeff2a0`.
Elle inclut le type, nom, table et texte DDL. Les seuls espaces de formatage
sont normalisés ; les définitions, contraintes et indexes restent contrôlés.
Une base personnalisée ou ayant subi des modifications DDL est refusée.

| État à l'ouverture | Traitement |
| --- | --- |
| Base vide, version 0 | Installation atomique des migrations 1 et 2 |
| Schéma de référence complet, version 0 | Vérification de l'empreinte et des FK ; adoption de la baseline 1 puis migration 2 dans la même transaction |
| Schéma de référence, version 1 | Contrôle de la baseline, puis migration 2 |
| Schéma de rétention, version 2 | Lectures de contrôle seulement ; aucune migration réexécutée |
| Schéma partiel, expérimental ou modifié | `ErrUnsupportedSchema`, aucune réparation, suppression ni conversion implicite |
| Version future | `ErrFutureSchema`, aucun changement de schéma ni de données |

Les erreurs indiquent la procédure de sauvegarde/export ou de restauration.
Ne jamais forcer `user_version` pour contourner un refus. Le réglage du journal
et des connexions reste celui de l'ouverture SQLite existante.

## Migration 2 — rétention

`002_retention.sql` ajoute `control_leases.released_at` et huit indexes pour les
références sessions et sélections de rétention. Le schéma compte **52 objets**,
avec l'empreinte `68db4afdf2b19b7163e1869ae794dcc56d94e5386ed9006ee789ab9aa2904f49`.
La baseline 1 et son empreinte restent gelées. Une base de version 2 marquée
artificiellement version 0 est refusée ; ne pas modifier `user_version`.

Les leases déjà libérées reçoivent la date de migration comme début de délai,
par prudence. Les états active/stopping conservent une date NULL. Aucune ligne
métier n'est supprimée par la migration. La purge autorisée se déroule ensuite
via le moteur distinct de [maintenance](RETENTION.md), avec sauvegarde vérifiée.
Une réouverture de la version 2 ne fait aucune écriture de migration.

## Runner transactionnel


Les versions sont contiguës et ordonnées à partir de 1. Le catalogue est limité
à SQLite. Une évolution complexe peut fournir un callback Go recevant le même
`*sqlite.Tx` que le SQL ; aucun helper de migration ne réacquiert le pool ni
n'ouvre une transaction imbriquée.

Le runner relit la version après `BEGIN IMMEDIATE`, pour traiter aussi deux
connexions indépendantes qui tentent l'adoption. Toutes les versions en attente,
leurs écritures `user_version` et le contrôle FK final partagent une transaction.
Un échec de la troisième étape annule aussi la deuxième si elles faisaient
partie du même démarrage. Erreur, annulation et panic laissent la dernière
version commitée intacte. La reprise répète uniquement les étapes non commitées.
Les erreurs commit/rollback et les connexions incertaines sont traitées par
[REF-018b](SQLITE_RUNTIME_FAILURES.md).

Une nouvelle migration s'ajoute au catalogue et à l'embarquement. Ne pas modifier
la migration 001 pour contourner la compatibilité des bases déjà adoptées.
Ajouter la fixture de la version précédente, les tests de panne et la note
opérateur. Aucun moteur distant ni dialecte supplémentaire n'est livré.

## Sauvegarde et retour arrière

Avant la mise à jour, arrêter explicitement l'installation et vérifier une
[sauvegarde hors ligne](BACKUP_RESTORE.md), avec son binaire et sa configuration.
Restaurer dans un répertoire neuf et valider sur cette copie avec le simulateur.
Une base expérimentale refusée peut être exportée en archives avec son ancien
binaire ; réimporter ces archives dans une base neuve. Un export layout seul
ne préserve pas les comptes, sessions, leases et bindings locaux : conserver
également l'archive complète d'installation.

Aucune suppression de données n'est autorisée par le runner. Aucun service ni
matériel n'est démarré par la sauvegarde, la restauration ou la migration.
Un retour arrière utilise la copie pré-migration et son ancien binaire ; aucune
downmigration automatique n'est proposée. Les archives layout 1–16 et matériel
roulant 1–7 restent prises en charge indépendamment de cette rupture SQLite.

## Preuves automatisées

Les tests vérifient base neuve, adoption WAL et MEMORY, données non vides dans
les domaines critiques, égalité des données et de `schema_version` après
adoption, second passage en `query_only`, variantes refusées inchangées,
version future, erreur initiale puis reprise, migrations suivantes injectées,
annulation, panic et adoption concurrente sur deux connexions.
Les anciens tests de variantes expérimentales vérifient maintenant le refus et
la conservation intégrale de leur fixture. Les assertions fonctionnelles de
persistance, clonage, placement et merge restent exécutées sur la référence.

Les tests de sauvegarde vérifient une restauration versionnée et l'adoption
d'une copie non versionnée, sans modifier la source, ainsi que le refus d'une
ancienne structure de locomotive restaurée sans perte de sa donnée.
`integrity_check` et `foreign_key_check` sont contrôlés après récupération.
Les tests sont exécutés avec SQLite réel, pure Go et race detector.

Cette preuve logicielle ne valide aucune occupation, position physique ou
initialisation au redémarrage. Les recettes sur banc restent distinctes.
