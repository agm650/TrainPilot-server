# Pilote SQLite sans CGO

Le serveur utilise `modernc.org/sqlite` comme pilote `database/sql`.

## Motivations

- aucun compilateur C requis ;
- aucune dépendance à `libsqlite3` sur la machine cible ;
- cross-compilation Linux/macOS simplifiée ;
- conservation du format de fichier SQLite standard ;
- API de persistance fondée sur la bibliothèque standard `database/sql`.

## Versions retenues

```text
modernc.org/sqlite v1.42.2
modernc.org/libc   v1.66.10
```

La version de `modernc.org/libc` est volontairement déclarée directement dans
`go.mod`. Le projet `modernc.org/sqlite` recommande d'utiliser exactement la
version de `modernc.org/libc` déclarée dans son propre `go.mod`.

Lors d'une mise à niveau du pilote, mettre les deux versions à jour ensemble,
puis exécuter :

```bash
go mod tidy
go test ./...
go test -race ./...
```

## Annulations et verrous — REF-018 / REF-023

La version 1.42.2 couvre deux défauts du pilote précédent : résultats de requête
non fermés si l'annulation arrive pendant leur construction (corrigé en 1.40.1),
et interruption tardive pouvant atteindre une autre requête (corrigé en 1.42.2).
Les [changements amont sur les résultats](https://gitlab.com/cznic/sqlite/-/merge_requests/81)
et [les interruptions](https://gitlab.com/cznic/sqlite/-/merge_requests/86)
décrivent ces courses. Le premier défaut pouvait garder un lecteur WAL et des
verrous après abandon de la connexion ; une nouvelle connexion seule ne suffit
alors pas à récupérer dans le même processus.

La régression `TestCancellationDuringResultConstructionDoesNotLeakWALReader`
annule la lecture juste avant la construction d'un résultat large, avec et sans
transaction. Elle exige ensuite un checkpoint WAL non bloqué. Sur 1.37.0, elle
échoue dès la première itération (`busy=1`) ; elle passe avec le nouveau pilote.
Deux autres tests couvrent annulation pendant le SQL et annulation après succès,
qui ne doit jamais interrompre l'opération suivante. Les budgets de purge et
le refus de reprendre automatiquement une transaction incertaine sont conservés.

Le moteur SQLite embarqué passe à 3.50.4. Les schémas SQLite 1 et 2, leurs
empreintes, les fichiers et les contrats publics restent soumis aux mêmes
contrôles de compatibilité. Les dépendances restent pure Go ; les licences
accompagnent les archives dans [les notices](THIRD_PARTY_NOTICES.md).

## Gestion des connexions


`internal/sqlite.Open` limite `database/sql` à une seule connexion ouverte et
inactive. Ce choix :

- conserve la sérialisation de l'ancienne implémentation ;
- garantit qu'une base `:memory:` reste unique ;
- applique `foreign_keys=1` et `busy_timeout=5000` via le DSN à chaque connexion ;
- convient à la charge attendue d'un serveur pilotant une seule centrale.

Une évolution vers plusieurs connexions nécessiterait de revoir les tests de concurrence. Le test TestPragmasSurviveConnectionReplacement vérifie les réglages après remplacement de la connexion.

## Transactions

Les imports utilisent toujours `BEGIN IMMEDIATE`, au moyen d'une connexion
`database/sql` dédiée. Cela permet de réserver l'écriture dès le début de la
transaction et de conserver l'atomicité des imports.

## Compatibilité des bases existantes

Le format reste SQLite standard. Le runner embarqué utilise désormais
`user_version=2` et adopte uniquement le schéma de référence de l'application
1.2.0. Les anciennes variantes expérimentales sont refusées sans conversion
implicite. Voir [SQLITE_MIGRATIONS.md](SQLITE_MIGRATIONS.md).
Avant mise à jour, conserver une sauvegarde hors ligne complète avec ses
éventuels fichiers WAL/SHM et le binaire précédent.
