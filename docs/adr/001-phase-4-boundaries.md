# ADR-001 — Frontières après les extractions de phase 4

Date : 31 décembre 2026. Décision : adoptée pour SQLite seul.

## Contexte

REF-004 a extrait des collaborateurs purs sans remplacer les façades métier.
REF-007 possède désormais la composition et l'arrêt des services. REF-025/026
séparent décisions et coordination de SQLite. REF-027/028 introduisent les
interfaces des consommateurs et un choix explicite de backend. REF-031 ajoute
une maintenance hors ligne à contrats internes dédiés.

La [carte des imports directs](../ARCHITECTURE_IMPORTS.md) décrit le code réel,
y compris fixtures, CLI, maintenance et benchmark. Les règles ci-dessous gardent
ces frontières utiles. Elles n'imposent ni ORM ni architecture hexagonale stricte.

## Décisions vérifiées

| Règle | Frontière |
|---|---|
| database-boundary | SQL, modernc, store et adaptateurs SQLite réservés aux fichiers de composition/adaptation déclarés |
| consumer-composition | API, services et Transfer ne sélectionnent pas de backend |
| station-boundary | Les drivers concrets sont construits dans les points serveur/diagnostic déclarés ; le métier emploie le contrat station |
| pure-domain | Modèles, règles domain, topology et presentation ne dépendent pas de l'application, de l'API ou de l'infrastructure |
| pure-domain-io | Ces règles de production n'importent pas os ou net ; parsing et sérialisation en mémoire restent permis |
| coordination-boundary | Le coordinateur possède des guards, sans service, stockage ou matériel |

```mermaid
flowchart TD
  CLI[cmd/dccd] --> APP[application : composition et cycle de vie]
  CLI --> DB[database : sélection SQLite]
  CLI --> MAINT[backup / datatransfer : maintenance hors ligne]
  API[api : HTTP / WS] --> SVC[service : façades et collaborateurs]
  API --> CONTRACTS[persistence : valeurs et erreurs]
  SVC --> CONTRACTS
  SVC --> DOMAIN[domain / model / topology / presentation]
  SVC --> COORD[coordination : guards indépendants]
  SVC --> STATION[station : contrat matériel]
  DB --> STORE[store : adaptateur SQLite et unités atomiques]
  STORE --> DOMAIN
  STORE --> SQLITE[sqlite : driver et erreurs classées]
  MAINT --> STORE
```

Le diagramme résume les responsabilités ; le JSON du contrôleur reste la carte
complète des imports directs, incluant la bibliothèque standard.

## Exceptions explicites

Les imports de DB sont autorisés dans `application/application.go` pour la
propriété du store, `database/backend.go` pour sa sélection,
`datatransfer/sqlite/adapter.go` et `cmd/dccd/database.go` pour la maintenance,
`backup/sqlite.go` pour l'intégrité de snapshot, `observability/sqlite.go` pour
les collecteurs conservés, ainsi que dans les deux packages d'adaptateur
`store` et `sqlite`. Aucun package consommateur n'obtient une exception globale.

Les drivers matériels sont construits dans `cmd/dccd/main.go` et le diagnostic
opérateur `diagnostic/extended_accessory.go`. Leurs packages station peuvent
référencer leurs implémentations. L'API possède une exception **simulator seul**
dans `server.go` et `handlers_simulator.go`, pour son API test explicitement
activée. Le benchmark réutilise les scénarios simulator dans `scenario.go`.
Ces exceptions ne permettent pas d'importer z21/DCC-EX dans les handlers métier.

Les fichiers `*_test.go` sont des points de composition inter-couches autorisés.
Cette exception est contrôlée par leur rôle Go, qui les exclut des binaires de
production. Elle permet fixtures SQLite, doubles de drivers et tests d'intégration.
Les fichiers de benchmark de production restent soumis aux règles normales.

La dépendance historique `model → station` de base est conservée pour les aliases
de positions, directions et qualités déjà partagés. Elle ne permet aucun driver
concret. Les métriques restent couplées à SQLite dans leur fichier isolé afin de
préserver les dashboards. Aucune réarchitecture de cette dette n'est engagée ici.

## Contrôle et évolution

```sh
go test ./internal/architecture
go run -buildvcs=false ./cmd/trainpilot-archcheck --root .
go run -buildvcs=false ./cmd/trainpilot-archcheck --root . --graph
```

Le contrôleur utilise uniquement go/parser et la bibliothèque standard. Il lit
les imports des racines cmd/internal/scripts/tests, y compris les build tags non
actifs. Il ne consulte pas .git, ne résout pas de module distant et ne lance pas
de driver. `verify.yml` l'exécute explicitement ; le test du dépôt l'exécute aussi
dans les suites normales. Le coût de parsing mesuré localement est d'environ 25 ms
sur 499 fichiers ; une compilation à froid du petit binaire s'ajoute à go run.

Chaque violation indique fichier, ligne, import et règle. Les tests injectent un
import interdit dans un fichier conditionnel Windows, puis vérifient les imports
autorisés des fixtures, du benchmark et des compositions. Les règles portent sur
les imports directs ; le compilateur Go continue de contrôler types et cycles.

Pour modifier une frontière, mettre à jour cet ADR, la règle/exception nommée dans
`internal/architecture/check.go` et un cas positif/négatif dans ses tests. Rejouer
la carte et les contrôles du dépôt. Une nouvelle exception doit préciser son
fichier, son rôle et sa raison ; elle ne doit pas masquer une régression générale.
