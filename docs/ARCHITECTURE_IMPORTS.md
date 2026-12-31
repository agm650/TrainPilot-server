# Carte des imports directs — phases 4–5

Inventaire AST de 544 fichiers et 3583 imports.
Les fichiers exclus par les build tags courants sont aussi analysés.
Aucun réseau ni répertoire de métadonnées Git n'est lu par le contrôleur.

Régénération depuis la racine :

```sh
go run -buildvcs=false ./cmd/trainpilot-archcheck --root . --graph > /tmp/trainpilot-imports.json
```

| Rôle de fichier | Nombre |
|---|---:|
| benchmark | 18 |
| cli | 19 |
| composition | 2 |
| maintenance | 12 |
| production | 201 |
| test | 292 |

La table suivante fusionne les imports par package et rôle. Les imports de
la bibliothèque standard restent présents dans le JSON complet. Les dépendances
de fixtures sont visibles avec le rôle `test` ; elles ne décrivent pas un import
compilé dans le serveur de production.

| Package | Rôles présents | Imports projet directs | Dépendances externes directes |
|---|---|---|---|
| `cmd/dcc-api-conformance` | `cli`, `test` | `internal/api`, `internal/auth`, `internal/buildinfo`, `internal/client`, `internal/clock`, `internal/events`, `internal/model`, `internal/model/topologyfixture`, `internal/presentation`, `internal/service`, `internal/station`, `internal/station/simulator`, `internal/store`, `internal/topology`, `internal/transfer` | `gopkg.in/yaml.v3` |
| `cmd/dccctl` | `cli`, `test` | `internal/buildinfo`, `internal/client`, `internal/diagnostic`, `internal/maintenance`, `internal/model`, `internal/model/topologyfixture`, `internal/service`, `internal/station`, `internal/topology` | `github.com/spf13/cobra` |
| `cmd/dccd` | `cli`, `test` | `internal/admin`, `internal/api`, `internal/application`, `internal/backup`, `internal/buildinfo`, `internal/config`, `internal/database`, `internal/datatransfer`, `internal/datatransfer/sqlite`, `internal/diagnostic`, `internal/instance`, `internal/logfile`, `internal/model`, `internal/observability`, `internal/station`, `internal/station/dccex`, `internal/station/simulator`, `internal/station/z21`, `internal/store` |  |
| `cmd/trainpilot-archcheck` | `cli` | `internal/architecture` |  |
| `cmd/trainpilot-bench` | `cli`, `test` | `internal/benchmark`, `internal/buildinfo` | `github.com/spf13/cobra` |
| `internal/admin` | `production` | `internal/model`, `internal/observability`, `internal/service` |  |
| `internal/api` | `production`, `test` | `internal/application`, `internal/auth`, `internal/backup`, `internal/benchmark`, `internal/buildinfo`, `internal/client`, `internal/clock`, `internal/config`, `internal/contracttest`, `internal/diagnostic`, `internal/events`, `internal/maintenance`, `internal/model`, `internal/model/topologyfixture`, `internal/model/turnoutfixture`, `internal/observability`, `internal/persistence`, `internal/persistence/faults`, `internal/presentation`, `internal/service`, `internal/sqlite`, `internal/station`, `internal/station/dccex`, `internal/station/simulator`, `internal/station/simulator/scenario`, `internal/station/z21`, `internal/store`, `internal/topology`, `internal/transfer`, `internal/websocket` |  |
| `internal/application` | `composition`, `test` | `internal/backup`, `internal/clock`, `internal/config`, `internal/coordination`, `internal/events`, `internal/maintenance`, `internal/model`, `internal/observability`, `internal/service`, `internal/station`, `internal/station/simulator`, `internal/store`, `internal/transfer` |  |
| `internal/architecture` | `production`, `test` |  |  |
| `internal/auth` | `production`, `test` |  |  |
| `internal/backup` | `maintenance`, `test` | `internal/buildinfo`, `internal/config`, `internal/database`, `internal/instance`, `internal/maintenance`, `internal/model`, `internal/sqlite`, `internal/station`, `internal/store` | `modernc.org/sqlite` |
| `internal/benchmark` | `benchmark`, `test` | `internal/api`, `internal/auth`, `internal/benchmark`, `internal/client`, `internal/clock`, `internal/events`, `internal/model`, `internal/service`, `internal/station`, `internal/station/simulator`, `internal/station/simulator/scenario`, `internal/store`, `internal/transfer`, `internal/websocket` | `github.com/prometheus/client_golang/prometheus`, `github.com/prometheus/client_golang/prometheus/promhttp`, `gopkg.in/yaml.v3` |
| `internal/buildinfo` | `production`, `test` |  |  |
| `internal/client` | `production` | `internal/buildinfo`, `internal/model`, `internal/service`, `internal/station` |  |
| `internal/clock` | `production`, `test` |  |  |
| `internal/config` | `production`, `test` | `internal/auth`, `internal/maintenance`, `internal/station` |  |
| `internal/contracttest` | `production` |  | `github.com/santhosh-tekuri/jsonschema/v6`, `gopkg.in/yaml.v3` |
| `internal/coordination` | `production`, `test` | `internal/coordination`, `internal/domain`, `internal/model`, `internal/station`, `internal/store` |  |
| `internal/database` | `composition`, `test` | `internal/config`, `internal/store` |  |
| `internal/datatransfer` | `maintenance`, `test` | `internal/application`, `internal/auth`, `internal/backup`, `internal/clock`, `internal/config`, `internal/database`, `internal/datatransfer`, `internal/datatransfer/sqlite`, `internal/events`, `internal/instance`, `internal/model`, `internal/service`, `internal/station`, `internal/station/simulator`, `internal/store` |  |
| `internal/datatransfer/sqlite` | `maintenance`, `test` | `internal/config`, `internal/datatransfer`, `internal/sqlite`, `internal/store` |  |
| `internal/diagnostic` | `maintenance`, `test` | `internal/client`, `internal/model`, `internal/station`, `internal/station/dccex`, `internal/station/simulator`, `internal/station/z21` |  |
| `internal/domain` | `production`, `test` | `internal/model`, `internal/model/topologyfixture`, `internal/model/turnoutfixture`, `internal/persistence/faults`, `internal/presentation`, `internal/topology` |  |
| `internal/events` | `production`, `test` | `internal/observability` |  |
| `internal/instance` | `production` |  |  |
| `internal/lifecycle` | `production`, `test` |  |  |
| `internal/logfile` | `production`, `test` |  |  |
| `internal/maintenance` | `maintenance`, `test` | `internal/backup`, `internal/clock`, `internal/config`, `internal/coordination`, `internal/lifecycle`, `internal/maintenance`, `internal/model`, `internal/observability`, `internal/persistence`, `internal/persistence/faults`, `internal/sqlite`, `internal/store` | `golang.org/x/sys/unix` |
| `internal/model` | `production`, `test` | `internal/model`, `internal/model/routefixture`, `internal/model/topologyfixture`, `internal/model/turnoutfixture`, `internal/station` |  |
| `internal/model/routefixture` | `production` | `internal/model` |  |
| `internal/model/topologyfixture` | `production` | `internal/model`, `internal/model/turnoutfixture` |  |
| `internal/model/turnoutfixture` | `production` | `internal/model` |  |
| `internal/observability` | `production`, `test` | `internal/buildinfo`, `internal/logfile` | `github.com/prometheus/client_golang/prometheus`, `github.com/prometheus/client_golang/prometheus/collectors`, `github.com/prometheus/client_golang/prometheus/promhttp` |
| `internal/persistence` | `production` | `internal/domain`, `internal/model`, `internal/station` |  |
| `internal/persistence/contracttest` | `production` | `internal/model`, `internal/model/topologyfixture`, `internal/persistence`, `internal/persistence/faults` |  |
| `internal/persistence/faults` | `production` |  |  |
| `internal/presentation` | `production`, `test` | `internal/model` |  |
| `internal/service` | `production`, `test` | `internal/auth`, `internal/clock`, `internal/coordination`, `internal/domain`, `internal/events`, `internal/lifecycle`, `internal/model`, `internal/model/routefixture`, `internal/model/topologyfixture`, `internal/model/turnoutfixture`, `internal/observability`, `internal/persistence`, `internal/persistence/faults`, `internal/sqlite`, `internal/station`, `internal/station/dccex`, `internal/station/simulator`, `internal/station/z21`, `internal/store`, `internal/topology` |  |
| `internal/sqlite` | `production`, `test` | `internal/persistence/faults` | `modernc.org/sqlite`, `modernc.org/sqlite/lib` |
| `internal/station` | `production`, `test` | `internal/station`, `internal/station/contracttest` |  |
| `internal/station/contracttest` | `production` | `internal/station` |  |
| `internal/station/dccex` | `production`, `test` | `internal/model`, `internal/station`, `internal/station/contracttest` |  |
| `internal/station/simulator` | `production`, `test` | `internal/clock`, `internal/station`, `internal/station/contracttest` |  |
| `internal/station/simulator/scenario` | `production`, `test` | `internal/clock`, `internal/station`, `internal/station/simulator` |  |
| `internal/station/z21` | `production`, `test` | `internal/station`, `internal/station/contracttest` |  |
| `internal/store` | `production`, `test` | `internal/coordination`, `internal/domain`, `internal/maintenance`, `internal/model`, `internal/model/routefixture`, `internal/model/topologyfixture`, `internal/observability`, `internal/persistence`, `internal/persistence/contracttest`, `internal/persistence/faults`, `internal/presentation`, `internal/sqlite`, `internal/station`, `internal/store`, `internal/topology` | `modernc.org/sqlite` |
| `internal/topology` | `production`, `test` | `internal/model`, `internal/model/topologyfixture`, `internal/station`, `internal/topology` |  |
| `internal/transfer` | `production`, `test` | `internal/clock`, `internal/coordination`, `internal/events`, `internal/model`, `internal/model/topologyfixture`, `internal/model/turnoutfixture`, `internal/observability`, `internal/persistence`, `internal/persistence/faults`, `internal/presentation`, `internal/service`, `internal/store`, `internal/topology` |  |
| `internal/websocket` | `production`, `test` |  | `github.com/coder/websocket` |
| `scripts` | `test` |  |  |
| `tests/contract` | `test` | `internal/contracttest` |  |
| `tests/integration` | `test` | `internal/admin`, `internal/api`, `internal/auth`, `internal/client`, `internal/clock`, `internal/events`, `internal/model`, `internal/service`, `internal/station`, `internal/station/simulator`, `internal/store`, `internal/transfer` |  |

Les décisions et exceptions sont décrites dans [ADR-001](adr/001-phase-4-boundaries.md).
Le JSON du contrôleur demeure la carte reproductible à jour après de futurs ajouts.
