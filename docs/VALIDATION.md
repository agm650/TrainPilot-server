# Validation du dépôt

Environnements de référence : Linux et macOS, Go 1.26 ou supérieur, pilote SQLite pur Go `modernc.org/sqlite`. Les livrables distribués sont construits avec `CGO_ENABLED=0`.

## Contrôles de référence

```bash
go mod download
test -z "$(gofmt -l .)"
go test ./...
CGO_ENABLED=0 go test ./...
go test -race ./...
go vet ./...
goreleaser check
goreleaser release --snapshot --clean --skip=publish
```

Le détecteur de concurrence Go nécessite CGO, contrairement aux binaires de distribution. Il est donc exécuté séparément de la validation `CGO_ENABLED=0`.

La validation de sécurité de la conduite inclut les tests de concurrence de
`internal/service` : ils doivent démontrer qu'une commande de sécurité en
attente préempte les nouveaux ordres de traction sans qu'ils atteignent le
pilote, et qu'une reprise exige une action explicite.

La validation contractuelle inclut également :

- la parité entre les routes publiques, OpenAPI et l'inventaire de
  `dcc-api-conformance` ;
- la conformité passive et active exécutée en test contre le simulateur ;
- la rotation/révocation des jetons et l'expiration WebSocket ;
- le snapshot complet, la resynchronisation après trou de séquence et la
  reconnexion ;
- le filtrage des séquences anciennes ou dupliquées, la livraison des événements
  concurrents avec un snapshot, la conservation de l'événement le plus récent
  lors d'un overflow et la fermeture sur expiration d'écriture ;
- les catégories/codes d'erreur stables et le masquage des erreurs internes ;
- les bornes de fonctions propres aux capacités du simulateur, de z21 et de
  DCC-EX.

La validation d'occupation couvre le démarrage en `unknown`, l'agrégation
multi-sources conservative, l'expiration des sources requises, les séquences
hors ordre, les refresh sans événement métier, et la cohérence REST/WebSocket/
snapshot. Les tests de route prouvent que `unknown` et `occupied` bloquent
avant toute commande d'aiguillage, tandis que `free` seul poursuit les autres
validations. Le diagnostic par source et les métriques utilisent des labels
bornés.

Les commandes de conformité actives et les mutations de configuration ne sont
jamais lancées implicitement contre une centrale réelle : elles exigent les
options explicites documentées dans `docs/TESTING.md`.

La validation automatisée du feedback vérifie la migration des mappings, la
traduction active/inactive, l'invalidation sur `offline` et l'absence de faux
`free` au retour `online`. Elle utilise le simulateur et les faux pilotes. Elle
ne remplace pas les essais physiques du Roco 10819 : chaque entrée, les états
simultanés, le redémarrage et la coupure/reprise z21 restent à confirmer sur le
réseau réel.

Sur macOS, les sockets Unix ont une longueur de chemin limitée. Si `TestUserAdministrationOverUnixSocket` échoue avec `bind: invalid argument` dans un chemin temporaire long, relancer les tests avec :

```bash
TMPDIR=/tmp go test ./...
```

La CI exécute formatage, tests, détecteur de concurrence et `go vet` sur Linux
et macOS. Un job Ubuntu exécute aussi un smoke benchmark fonctionnel sur le
simulateur. Un autre job Linux construit une release snapshot GoReleaser pour
valider les quatre binaires et le contenu des archives.

Les tests Go vérifient structurellement les profils, rapports, dashboards JSON
et règles YAML. Ils ne prouvent pas un import Grafana, une validation
`promtool`, un soak réel de 6 ou 24 heures, ni un résultat matériel.


La consolidation DEX-TURN-009 est décrite dans la
[matrice DCC-EX déclarée](DCCEX_DECLARED_TURNOUT_SCENARIOS.md). Elle inclut
le cycle complet du serveur avec base SQLite rouverte, les ruptures TCP,
les objets absents/conservés, l’initialisation explicite et les vues clients.
Les tests logiciels ne clôturent pas la recette matérielle DEX-TURN-010.

## Publication d’une version

Avant de pousser un tag, déplacer le périmètre livré de `Unreleased` vers une
section datée `## vX.Y.Z - YYYY-MM-DD` dans `CHANGELOG.md`. Conserver les travaux
futurs dans `Unreleased`. Le workflow refuse un tag sans cette section.

La publication dépend des tests du commit tagué sous Linux et macOS : formatage,
tests, race detector, tests sans CGO sous Linux et vet. GoReleaser v2 construit
ensuite les cinq archives sans publier. Leur inventaire et les SHA-512 sont
contrôlés, puis un serveur simulateur est lancé depuis l’archive native :
versions, bootstrap, persistance, réouverture des logs et sauvegarde/restauration.
Les services systemd/SysVinit (Ubuntu) et OpenRC (Alpine) subissent aussi une
installation depuis l’archive, démarrage, health, rotation et arrêt. Les assets
monitoring sont chargés par promtool et Grafana en conteneurs jetables.
GitHub reçoit uniquement les archives contrôlées et leurs sommes. Aucun tag
n’est créé par le workflow ; une release existante n’est pas écrasée.

Validation locale équivalente des artefacts :

```sh
python3 -B -m unittest discover -s scripts -p '*_test.py'
goreleaser check
goreleaser release --snapshot --clean --skip=publish
python3 scripts/check-release-archives.py --dist dist
python3 scripts/smoke-release.py --dist dist
```

Ces contrôles courts n’exécutent ni les recettes matérielles ni l’endurance.
