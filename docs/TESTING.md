# Stratégie de test

## Niveaux

- **Unitaires et composants** : fonctions de mot de passe, matrice de permissions, utilisateurs, leases, état de centrale, bus d’événements, feedback, itinéraires, archives, simulateur et codecs des pilotes.
- **Concurrence** : deux acquisitions simultanées doivent produire exactement un gagnant ; une commande de sécurité en attente doit préempter les nouveaux ordres de conduite.
- **Intégration** : serveur HTTP réel via `httptest`, SQLite réelle, centrale simulée et authentification réelle.
- **Scénarios contractuels** : les fichiers de `contract-tests/scenarios/` sont validés et décrivent les comportements partageables avec les clients natifs.
- **Conformité externe** : `dcc-api-conformance` s’exécute contre un processus actif.
- **Benchmark** : `trainpilot-bench` valide les profils et rapports, puis le
  smoke CI exerce un serveur Simulator par HTTP et WebSocket.
- **Matériel** : à ajouter pour z21 blanche, Z21 noire et DCC-EX.

## Invariants couverts

- un seul lease vivant par locomotive ;
- un viewer ne peut pas conduire ;
- le propriétaire du lease peut commander la vitesse ;
- une commande valide renouvelle le lease et une commande tardive ne peut pas le réactiver ;
- un heartbeat juste avant l'expiration renouvelle le lease, tandis qu'un heartbeat à l'expiration ou après celle-ci est refusé ;
- une réservation expirée commande l’arrêt avant la libération ;
- la locomotive reste indisponible pendant l’état `stopping` ;
- une session étrangère ou un lease libéré ne peut pas commander la locomotive ;
- les commandes de traction et de fonctions sont refusées lorsque la centrale simulée est hors ligne ;
- les vitesses positives et les fonctions sont refusées lorsque la puissance est coupée ou inconnue, ou lorsque l'arrêt d'urgence est actif ;
- l'arrêt d'urgence, la coupure de puissance et la vitesse zéro passent avant les commandes ordinaires en attente, qui sont refusées sans atteindre le pilote ;
- la reprise après arrêt d'urgence nécessite un ordre `power on` explicite réussi ;
- les transitions `online`, `degraded`, `offline` et le retour à `online` sont couvertes au niveau du suivi de santé ;
- un feedback R-BUS mappé traverse `OccupancyService`, traduit active/inactive
  en occupied/free et conserve plusieurs adresses et Blocks indépendants ;
- une centrale offline invalide les observations sticky de son provider et
  produit unknown pour une source required ; le retour online n'invente pas
  free avant un nouveau feedback ;
- un itinéraire occupé ou en conflit ne peut pas être réservé et une activation hors ligne échoue ;
- après réservation, une occupation tardive refuse l'activation avec `route_occupied`, sans commande d'aiguillage ni événement `route.activated` ;
- après réservation, un conflit tardif `reserved` ou `active` refuse l'activation avec `route_conflict`, sans commande d'aiguillage ni événement `route.activated` ;
- la création d’utilisateur n’existe pas dans l’API publique ;
- le socket Unix d’administration permet la création, la liste et la désactivation ;
- les paquets de puissance et de statut Z21 ont la forme attendue et les réponses d’état sont décodées ;
- les commandes DCC-EX sont encodées correctement et un faux serveur TCP couvre la connexion initiale, la perte du socket, les transitions `online/degraded/offline`, la reconnexion avant ou après `offline`, plusieurs cycles et l'arrêt pendant une reconnexion ;
- les accessoires DCC-EX utilisent exactement `<a linear 0|1>`, publient uniquement un état `assumed` après succès et ne publient rien après une erreur d'écriture ;
- cent commandes accessoires DCC-EX concurrentes restent des trames complètes, tandis qu'une commande refusée pendant une panne n'est jamais rejouée après reconnexion ;
- le contrat accessoire commun exécute les mêmes cas `position1`/`position2`, validation, refus hors ligne, absence de rejeu et concurrence sur Simulator, z21 et DCC-EX ;
- les fixtures logiques partagées simple, triple, TJD et TJS traversent réellement `RailwayService` et chacun des trois drivers ; toutes les transitions TJD et l'état interdit du triple sont couverts ;
- deux tests bout en bout commandent un triple par HTTP via les faux drivers z21/DCC-EX et vérifient les événements WebSocket terminaux avec les qualités `station`/`assumed` attendues ;
- les pannes avant envoi, après un premier endpoint, sans confirmation, avec confirmation incorrecte, pendant une annulation ou une perte de centrale ne peuvent produire un faux succès ;
- vingt aiguillages supportent cent commandes concurrentes puis des changements externes parallèles sans incohérence sous le détecteur de races ;
- un test d'intégration `RailwayService -> DCC-EX TCP` vérifie qu'un turnout simple à l'adresse 44 produit `<a 44 1>` puis atteint sa position logique grâce au retour `assumed` ;
- les commandes DCC-EX présentées sans socket sont refusées sans mise en file ni rejeu, tandis que les retours de capteurs reprennent sur le même canal après reconnexion ;
- les snapshots du simulateur sont profondément copiés, son horloge est injectable, son reset conserve la connexion et ses lectures restent sûres face aux commandes concurrentes ;
- les accessoires simulés distinguent état demandé et confirmé, couvrent les confirmations immédiates, différées, absentes ou incohérentes et ignorent toute confirmation différée devenue obsolète ;
- la télémétrie simulée possède un état nominal déterministe, expose tous les champs électriques de `station.Status` et combine les défauts sans effet implicite sur la puissance ;
- le simulateur permet les transitions `online/degraded/offline`, refuse toute commande active hors ligne, conserve un `LastSeen` cohérent et injecte sans rejeu des délais annulables ou un nombre exact d'erreurs par opération ;
- les capteurs simulés mémorisent leur état physique indépendamment des événements, reproduisent répétitions, rebonds et pertes, signalent la saturation et alimentent simultanément deux cantons via `RailwayService` ;
- les scénarios JSON v2, avec lecture v1 compatible, sont validés intégralement avant exécution, conservent l'ordre des étapes simultanées et sont reproductibles avec `clock.Fake` sans attente réelle ;
- un scénario expose son cycle de vie et son erreur, s'arrête sur une étape impossible et son mode temps réel est annulé par le contexte, `Close()` ou un reset externe du simulateur ;
- l'API de test du simulateur disparaît avec `testAPI=false` ou un pilote matériel, exige une authentification et expose snapshot, reset, connectivité, télémétrie, feedback, accessoires, faults et scénarios sans polluer l'API publique ;
- le feedback injecté par HTTP traverse le mapping de `RailwayService` jusqu'au WebSocket, tandis qu'une connectivité `offline` injectée produit le refus métier `503 station_offline` sans rejeu au retour `online` ;
- les douze scénarios de référence du simulateur exercent les réponses HTTP, les snapshots et événements WebSocket, l'arrêt d'urgence, le court-circuit, les feedbacks multiples/rebond/perte et les confirmations d'accessoire en temps logique ;
- le bus attribue des séquences monotones, expose sa séquence courante et ne bloque pas sur un abonné lent ;
- le WebSocket fournit un snapshot complet, permet la resynchronisation après un trou de séquence, supporte la reconnexion et ferme la connexion à l'expiration du jeton ou à la révocation de la session ;
- les événements anciens ou dupliqués sont filtrés, et un événement publié pendant un snapshot est transmis ensuite sans perte ;
- un débordement WebSocket conserve l'événement le plus récent et permet une resynchronisation sans déconnexion, tandis qu'une écriture expirée ferme la connexion ;
- une déconnexion WebSocket ne libère pas le lease, qui reste soumis à son heartbeat et à son expiration normale ;
- le refresh fait tourner les deux jetons, invalide immédiatement les anciens et le logout révoque la session ;
- la conformité opt-in distingue un access token expiré avec refresh encore valide d'un refresh token naturellement expiré ;
- le snapshot conserve les leases complets de la seule session authentifiée et expose séparément l'occupation `mine`, `same_user_other_session` ou `other` de toutes les locomotives contrôlées ;
- une locomotive libre est absente de `locomotiveControlStates`, et les événements d'acquisition, d'arrêt contrôlé et de libération sont diffusés aux autres sessions WebSocket ;
- le takeover est limité aux sessions d'un même utilisateur, conserve le lease, arrête la locomotive sans inverser son dernier sens, laisse les fonctions inchangées et invalide immédiatement les droits de l'ancienne session ;
- la barrière de takeover préempte les commandes ordinaires déjà en attente et son événement est reçu par l'ancien propriétaire, le nouveau et les autres utilisateurs ;
- chaque problème HTTP possède une catégorie et un code stable, et les erreurs internes sont masquées ;
- les sens et numéros de fonctions sont validés avant le pilote selon ses capacités déclarées ;
- les archives parc/circuit passent un aller-retour sans perte ;
- un rôle driver peut exporter mais ne peut pas importer ;
- un import invalide ou contenant des références cassées est rejeté sans modification partielle.
- la topologie REST exige une authentification, reste lisible par un viewer et
  expose des tableaux canoniques pour un réseau vide, triple, TJD ou complet ;
- `topologyRevision` reste stable lors des changements runtime et change avec
  le layout, tandis que `layout.imported` n'est publié qu'après un commit réussi ;
- `dccctl topology` couvre le résumé, le JSON déterministe et une validation
  qui retourne une erreur sur une fixture invalide.
- les anciennes routes sans extrémités topologiques restent compatibles ; les
  routes simples, via aiguillage simple, triple et TJD valident un chemin
  contraint par leurs positions déclarées ;
- une absence de chemin, de block traversé ou de position requise refuse
  l'import avant transaction, tandis qu'un block ou turnout de protection
  supplémentaire produit seulement un warning stable ;
- deux routes partageant une ressource physique ou un block traversé signalent
  chaque conflit directionnel absent sans modifier les réservations runtime ;
- les endpoints de route migrent avec une valeur vide et passent un
  aller-retour SQLite/archive sans perte.

## Commandes

### Jalon BAL logiciel — SIG-014 à SIG-018

La cible serveur reste **2.0.0**, sous `Unreleased`. Le jalon SIG-014 à SIG-018
a été livré en HTTP **1.22.0**, événements **1.18.0** et circuit **10**.
Les contrats courants sont HTTP **1.36.0**, événements **1.26.0**, circuit **16**
et matériel roulant **7** ; voir [la table des versions](API_COMPATIBILITY.md#versions-courantes-de-la-préparation-200).
Les minima clients restent HTTP 1.0.0 et événements 1.3.0. Le test
`TestSignallingContractVersionsMatchLiveServer` compare les versions des fichiers
OpenAPI/AsyncAPI à celles annoncées par un serveur actif. L'inventaire reste
vérifié par `TestPublicEndpointInventoryMatchesServerAndOpenAPI`.

Les tests `TestAutomaticBALSimulatorRESTWebSocketAndImport` et
`TestAutomaticBALZ21RecoveryWithoutTrainMovement` utilisent une chaîne de trois
signaux. Ils vérifient les aspects `VL/VL/A` après des observations fraîches,
le repli au démarrage/import, puis les reprises Ethernet et OFF/ON DCC.
Les réponses partielles ne libèrent pas les cantons restés inconnus. Les
retours passent par le vrai pilote UDP z21 ou l'API de test du simulateur.
L'ordre des paquets étendus impose le repli avant ouverture dans chaque
génération. REST, un WebSocket déjà connecté et un nouveau client retrouvent
l'état courant. Les échos de centrale ne confirment jamais physiquement les feux.

Le calcul pur, les profils personnalisés, les boucles, les transferts atomiques,
les erreurs/retries, le reset détectable, la file saturée, les rafales et le paquet
déjà en vol ont leurs tests de service. Les tests de priorité mesurent le délai
serveur avant appel au pilote pour EStop et OFF face à une ouverture lente ;
leur cible est 100 ms. La configuration et les métriques de dépassement sont
testées séparément. Ce contrôle n'est pas une garantie temps réel ou matérielle.

La suite existante couvre aussi les archives anciennes, les tableaux vides,
les droits, les commandes locomotives/aiguillages, les leases, les fonctions
momentary et les métriques. Ces tests sont conservés dans les suites complètes.

Commandes de validation reproductibles, sans centrale physique :

```bash
env GOCACHE=/tmp/trainpilot-rbus-go-cache rtk go test ./...
env GOCACHE=/tmp/trainpilot-rbus-go-cache rtk go test -race ./...
env CGO_ENABLED=0 GOCACHE=/tmp/trainpilot-rbus-go-cache rtk go test ./...
env GOCACHE=/tmp/trainpilot-rbus-go-cache rtk go vet ./...
rtk git diff --check
env GOCACHE=/tmp/trainpilot-rbus-go-cache rtk go test ./cmd/dcc-api-conformance -run 'TestPublicEndpointInventory|TestSignallingContractVersions|TestConformanceRunnerAgainstSimulator' -count=1
env GOCACHE=/tmp/trainpilot-rbus-go-cache rtk go run ./cmd/dcc-api-conformance --list-endpoints
```

Le runner de conformité utilise des serveurs simulés isolés en modes passif et
actif. Il ne commande aucun matériel. Le script `scripts/test-turnouts.sh` est
destiné à une recette matérielle interactive ; ses tests de garde-fous font
partie de `go test ./...`. Il n'est pas lancé contre le banc par cette recette.
La CI existante exécute les suites standard/race sur Linux et macOS, ainsi que
CGO désactivé sous Linux.

Résultat local du **18 novembre 2026**, Go **1.27.4**, **darwin/arm64** :
**1 267 tests dans 32 packages** réussis pour chacune des suites standard,
`-race` et `CGO_ENABLED=0`. `go vet ./...` et `git diff --check` passent.
La commande ciblée de conformité passe ses cinq tests, sous-tests inclus ;
l'inventaire CLI est affiché et sa correspondance avec les routes/OpenAPI est
vérifiée. Ces résultats locaux ne constituent pas une exécution de la CI distante.

Le prototype breadboard ATtiny85 est déclaré fonctionnel le **25 novembre 2026**.
Ses essais de transport sont rapportés dans le
[rapprochement du nouveau lot A](SIGNALLING_RECONCILIATION.md).
La recette complète **SIG-019 reste à réaliser** avec TrainPilot, le 10819,
les occupations et les LED réelles. La recette R-BUS après correction reste à
consigner. SIG-020 est
reporté à la demande de l'utilisateur. Aucune validation de feux réels,
de watchdog local, d'ABC ni de délai de réaction du matériel n'est déduite de
ces tests.

### Suite générale

```bash
go test ./...
CGO_ENABLED=0 go test ./...
go test -race ./...
go test -coverprofile=coverage.out ./...
go tool cover -html=coverage.out
```

Le workflow CI exécute `go test ./...` et `go test -race ./...` sur Linux et
macOS. Sur Linux, il rejoue aussi toute la suite avec `CGO_ENABLED=0`; les tests
de référence du simulateur appartiennent au package `internal/api` et sont donc
obligatoires dans chaque `go test ./...`. Le job Ubuntu `benchmark-smoke`
construit `dccd`, `dccctl` et `trainpilot-bench`, puis exécute séparément les
phases actives, de reconnexion et de resynchronisation sur une fixture réduite.
Il ne constitue ni un test de charge capacitaire ni une validation matérielle.

Les tests d'occupation multi-sources se trouvent principalement dans
`internal/service`, `internal/api` et `cmd/dcc-api-conformance`. Ils vérifient
notamment que `occupied` gagne indépendamment de la priorité, qu'une source
requise périmée produit `unknown`, que les séquences anciennes sont rejetées et
qu'un snapshot demandé sur la connexion WebSocket courante restitue l'état
agrégé. Ces tests utilisent SQLite en mémoire, le simulateur et des faux
pilotes ; ils ne remplacent pas une validation R-BUS ou caméra réelle.

La conformité HTTP passive, sans commande de voie, s'exécute contre un serveur
déjà démarré avec :

```bash
go run ./cmd/dcc-api-conformance --server http://127.0.0.1:8080 \
  --user1 alice --pass1 correct-horse-1 \
  --user2 bob --pass2 correct-horse-2
```

`--list-endpoints` affiche l'inventaire vérifié avec OpenAPI et les routes du
serveur. Les scénarios qui commandent la centrale exigent
`--allow-active-commands`. Le CRUD temporaire et les imports exigent aussi
`--allow-configuration-mutations` et un compte administrateur. Ces deux modes
ne doivent être utilisés que sur une instance de test explicitement choisie.

Sur une instance jetable configurée avec `station.driver=simulator`, les tests
de conduite et les mutations de configuration peuvent être activés ensemble :

```bash
go run ./cmd/dcc-api-conformance \
  --server http://127.0.0.1:8080 \
  --user1 alice --pass1 correct-horse-1 \
  --user2 bob --pass2 correct-horse-2 \
  --admin admin --admin-pass correct-horse-admin \
  --allow-active-commands \
  --allow-configuration-mutations
```

Ces options restent inactives par défaut et ne doivent pas être utilisées sur
un réseau ferroviaire réel sans activation volontaire.

La conformité des aiguillages est une mutation distincte, activée uniquement
avec `--check-turnouts`. Elle exige `--admin` et `--admin-pass`, contrôle la
validité des définitions retournées, commande une position déclarée, relit son
état confirmé, vérifie le rejet `invalid_turnout_position` et, si un triple est
présent, parcourt ses trois positions. Exemple sur une instance Simulator
jetable :

```bash
go run ./cmd/dcc-api-conformance \
  --server http://127.0.0.1:8080 \
  --user1 alice --pass1 correct-horse-1 \
  --user2 bob --pass2 correct-horse-2 \
  --admin admin --admin-pass correct-horse-admin \
  --check-turnouts
```

Sans cette option, aucune commande d'aiguillage n'est ajoutée au scénario de
conformité standard. Ne pas l'utiliser sur un réseau réel sans choisir et
sécuriser explicitement les appareils concernés.

L'expiration naturelle des sessions est volontairement absente du lancement
standard. Elle nécessite une instance de test avec des TTL courtes :

```json
"security": {
  "accessTokenTTL": "2s",
  "refreshTokenTTL": "5s"
}
```

```bash
go run ./cmd/dcc-api-conformance \
  --server http://127.0.0.1:8080 \
  --user1 alice --pass1 correct-horse-1 \
  --user2 bob --pass2 correct-horse-2 \
  --check-session-expiration \
  --session-expiration-max-wait 15s
```

Le scénario emploie une session dédiée à l'expiration de l'access token et une
autre à celle du refresh token. Il utilise les dates d'expiration retournées
par le serveur, ajoute une courte marge et attend avec un timer interruptible
par le contexte. `--session-expiration-max-wait`, égal à `15s` par défaut,
refuse immédiatement une expiration trop éloignée ; il faut alors raccourcir
les TTL du serveur de test ou augmenter explicitement cette limite.

Sur macOS, utiliser `TMPDIR=/tmp go test ./...` si le chemin temporaire par défaut rend le nom du socket Unix d’administration trop long.

## Aiguillages simples et composés

Les tests de `internal/model` couvrent les appareils simples, triples, TJD,
TJS et personnalisés. Ils vérifient la validation, les vecteurs inconnus et
l'inversion des endpoints.

Les tests de `internal/store` créent aussi une ancienne table `turnouts`, puis
exécutent deux fois la migration. Ils vérifient que les données historiques
restent intactes, que les nouvelles tables topologiques restent vides et que
les références empêchent les suppressions implicites. Les round-trips couvrent
une ligne, une boucle, un triple et une TJD avec un ordre déterministe.

Les tests de `internal/topology` couvrent aussi les memberships de blocks : une
ou plusieurs sections continues, branches autour d'un aiguillage, TJD,
ressources non affectées, doubles associations et îlots disjoints. Les tests de
`internal/store` vérifient les index inverses et l'indépendance entre membership
topologique et occupation issue du feedback.

Le pathfinding topologique couvre les parcours orientés aller/retour, impasses,
réseaux disjoints, cycles, chemins alternatifs, aiguillages simples et triples,
TJD, états actifs inconnus, exclusions de sections/turnouts/blocks et 100
répétitions déterministes. Les neuf fixtures de référence couvrent
`simple-line`, `passing-loop`, `three-way-yard`, `double-slip-station`,
`fixed-crossing`, `multi-section-block`, `undetected-section`, `loop` et le
réseau `conceptual-five-detection-zones`. Pour chacune, les tests vérifient le
modèle, le graphe, les composantes, les requêtes, les chemins statique et actif,
les memberships et le round-trip d'archive. Build, path et export sont répétés
100 fois. Toutes les positions d'aiguillage, `unknown` et `pending` sont
couvertes.

Les benchmarks sans seuil CI fournissent une baseline sur 100 et 1 000
sections :

```bash
go test ./internal/topology -run '^$' \
  -bench 'Benchmark(TopologyBuild|FindPath)$' -benchmem
```

Les tests de `internal/transfer` importent toutes les versions de circuit 1 à 16
et de matériel roulant 1 à 7, puis réexportent dans leurs formats courants.
Les tests de topologie vérifient aussi un round-trip déterministe. Une archive v4
conserve sa topologie mais donne des memberships vides aux anciens blocks. Une
archive v5 conserve les ressources des blocks sans restaurer les états runtime
des aiguillages ni `Block.Occupied`.

```bash
go test ./internal/model ./internal/topology ./internal/store ./internal/transfer
```

La conformité passive lit aussi `GET /api/v1/topology`. Elle exige les quatre
tableaux du contrat, une révision valide, des IDs uniques et des références
cohérentes. Le contrôle reste non destructif et fait partie de l'exécution
standard de `dcc-api-conformance`.

Le contrôleur métier est couvert par `internal/service/railway_accessory_test.go`.
Il vérifie les confirmations immédiates, absentes et incohérentes, les chemins
sûrs du triple, les quatre positions d'une TJD, les échecs et timeouts partiels,
les confirmations obsolètes, les changements externes et la sérialisation sous
concurrence.

```bash
go test ./internal/service -run RailwayService
go test -race ./internal/service
```

Les tests HTTP valident `{"position":"..."}`, la compatibilité `state` limitée
au simple et les codes publics. Ils couvrent une position invalide, un timeout,
une centrale offline et un échec partiel. Les tests WebSocket couvrent la suite
`turnout.commanded -> pending -> confirmed` et un snapshot de reconnexion
pendant une commande.

```bash
go test ./internal/api -run Turnout
go test ./cmd/dccctl -run Turnout
```

Pour tester rapidement un timeout, construire le service avec un délai court
ou charger une configuration jetable :

```json
{
  "turnout": {
    "confirmationTimeout": "50ms"
  }
}
```

Le modèle et les exemples sont décrits dans [`TURNOUTS.md`](TURNOUTS.md).

## Scénarios déterministes du simulateur

Le parcours complet destiné aux développeurs de clients est documenté dans
[`CLIENT_SIMULATOR_GUIDE.md`](CLIENT_SIMULATOR_GUIDE.md). Le présent document
se concentre sur les validations du dépôt serveur.

Les fichiers sous `tests/simulator/scenarios/` décrivent le monde extérieur vu
par la centrale simulée. Ils sont distincts des scénarios contractuels HTTP de
`contract-tests/scenarios/` : le moteur n'appelle aucun service métier et ne
modifie aucune base SQLite.

Un fichier contient obligatoirement `version`, `name`, `initial` et `steps`.
La version courante est `2`, les timestamps `at` sont relatifs au démarrage et
utilisent `time.ParseDuration`. Les étapes doivent être triées ; deux étapes au
même instant restent exécutées dans leur ordre JSON. Le parsing rejette avant
démarrage les champs inconnus, actions inconnues, durées invalides, adresses
négatives et champs requis absents.

Le mode manuel associe le simulateur et le runner à la même `clock.Fake`, puis
utilise `Start(ctx)` et `Advance(ctx, durée)`. Une avance peut franchir plusieurs
étapes sans `time.Sleep`. Pour un client interactif, `StartRealtime(ctx)` suit
le temps réel et `Done()` permet d'attendre sa terminaison. `Stop()`, l'annulation
du contexte, `Simulator.Close()` et un reset externe empêchent toute action
future. Une étape `simulator.reset` appartenant au scénario, elle, réinitialise
le banc puis laisse le scénario se poursuivre.

Les douze scénarios de référence obligatoires sont :

- `nominal-driving.json` et `emergency-stop.json` ;
- `station-degraded-recovery.json`, `station-offline-recovery.json` et
  `electrical-short-circuit.json` ;
- `feedback-single-block.json`, `feedback-multiple-blocks.json`,
  `feedback-bounce.json` et `feedback-event-loss.json` ;
- `accessory-confirmation-success.json`,
  `accessory-confirmation-timeout-base.json` et
  `accessory-wrong-confirmation.json`.

`TestReferenceSimulatorScenarios` valide chaque document puis exerce les
scénarios critiques par l'API HTTP/WebSocket d'un serveur `httptest` avec
SQLite et authentification réelles. Il vérifie notamment que la commande
refusée pendant `offline` ne réapparaît pas au retour `online`, que deux cantons
restent occupés simultanément, qu'un feedback perdu ne modifie pas l'état connu
du service et que les trois bases de confirmation d'accessoire restent
observables. Les anciens scénarios complémentaires `feedback-a-to-b.json` et
`accessory-electrical-fault.json` restent disponibles pour les essais ciblés.
Le lecteur accepte aussi les scénarios v1 et convertit leurs états
`straight/diverging` en `position1/position2`.

Les scénarios AIG-003 complètent cette base avec `accessory-simple`,
`accessory-triple`, `accessory-triple-invalid`, `accessory-tjd`,
`accessory-partial-failure` et `accessory-stale-confirmation`. Les tests du
service vérifient la résolution d'un triple, l'état physique interdit, les
quatre positions d'une TJD et une panne ciblée sur le second endpoint.

L'interface HTTP destinée aux tests externes est décrite dans
[`SIMULATOR_TEST_API.md`](SIMULATOR_TEST_API.md). Les tests API vérifient aussi
le routage absent en production, la validation JSON stricte, le snapshot, les
faults, l'avance manuelle et les lectures métier concurrentes sous le détecteur
de races.

Les tests du contrat accessoire vérifient aussi `position1`/`position2`, la
plage linéaire `1..2040`, les erreurs typées, le refus hors ligne et le provider
d'observations. La même fonction de contrat est appelée par Simulator, z21 et
DCC-EX. Elle couvre aussi vingt adresses et cent commandes concurrentes, ainsi
que la reconnexion sans rejeu. Le simulateur utilise une file non bloquante de
64 événements ; le snapshot reste la source de resynchronisation après une
saturation volontaire.

Les tests z21 couvrent sans matériel :

- la conversion réversible adresse linéaire ↔ `FAdr`, avec les bornes et des
  valeurs de référence autour des groupes de quatre ;
- les octets exacts `LAN_X_SET_TURNOUT` pour activation et désactivation de
  `position1` et `position2`, avec `Q=1` ;
- `LAN_X_GET_TURNOUT_INFO` et les quatre valeurs `ZZ` ;
- deux interrogations simultanées dont les réponses arrivent dans l'ordre
  inverse ;
- un broadcast spontané, l'impulsion complète, l'annulation contextuelle avec
  désactivation de sécurité et le refus hors ligne sans datagramme ;
- la configuration des broadcast flags lors de `Connect()`.

## Couverture restant à ajouter

- couverture protocolaire DCC-EX au-delà des commandes et retours actuellement pris en charge ;
- rétrosignalisation déjà présente au démarrage réel du serveur ;
- campagnes sur matériel réel.

## Test manuel facultatif DCC-EX

Ce contrôle n'est pas requis par les tests automatisés et ne doit être exécuté
que sur un banc explicitement choisi :

1. démarrer DCC-EX puis `dccd` avec le pilote `dccex` et un
   `station.offlineAfter` court mais adapté au banc ;
2. configurer un décodeur d'accessoires et relever son adresse ;
3. commander `position1`, puis `position2`, et vérifier les trames
   `<a LINEAR 0>` et `<a LINEAR 1>` ;
4. répéter de part et d'autre d'une frontière de groupe de quatre et noter la
   convention d'affichage du matériel ;
5. effectuer plusieurs changements rapides et vérifier l'absence de trame
   corrompue ;
6. vérifier que l'état serveur est `assumed` et non `physical` ;
7. comparer si possible avec un autre client et noter tout retour externe
   réellement observable, sans le supposer ;
8. vérifier que l'état annoncé est `online` et qu'un retour de capteur est reçu ;
9. couper le transport TCP après la connexion initiale et vérifier le passage à
   `degraded`, puis à `offline` si la coupure dépasse le délai ;
10. présenter une commande accessoire pendant la coupure et vérifier son refus ;
11. rétablir DCC-EX et vérifier le retour à `online` ainsi que la reprise des
   retours de capteurs ;
12. vérifier que la commande refusée n'est pas rejouée et qu'une nouvelle
   commande explicite est nécessaire.

Aucune ancienne vitesse, fonction ou position d'accessoire ne doit être
restaurée automatiquement après la reconnexion.

## Campagnes matérielles

La commande de diagnostic des signaux dispose de deux modes (autonome et
serveur actif), pour z21, DCC-EX et simulateur. Voir
[`hardware-tests/signals/README.md`](hardware-tests/signals/README.md).
Le dry-run autonome n'ouvre aucune connexion. Les tests du transport utilisent
des sockets locaux ; l'intégration vérifie l'API authentifiée et ses refus.
La fiche des quatre aspects à l'adresse 10 reste `NOT_TESTED` sur matériel.
Cette livraison concerne le nouveau `trainpilot_tickets/Lot_A/SIG-004` et
complète la recette physique de l'ancien SIG-019.

Les campagnes d'aiguillages disposent désormais d'une procédure, de fiches et
du script interactif `scripts/test-turnouts.sh`. Elles ne font jamais partie de
la CI et ne sont pas considérées comme réussies tant qu'une fiche datée ne
contient pas les observations réelles. Voir
[`hardware-tests/turnouts/README.md`](hardware-tests/turnouts/README.md).

Le script refuse toute commande réelle sans
`--acknowledge-hardware-risk`. Son mode `--dry-run` et ce garde-fou sont testés
par `go test ./...`. Les observations mécaniques restent confirmées manuellement.

De futurs tests Go directement reliés au matériel devront être protégés par un
build tag, par exemple :

```bash
go test -tags=hardware ./tests/hardware/z21
```

Ils devront utiliser une locomotive et un accessoire réservés au banc de test, avec une alimentation et un arrêt d’urgence physiques accessibles.

### Procédure z21 accessoire facultative

Ce contrôle n'est pas requis par la CI. Il doit viser une sortie sans risque et
un aiguillage visible, avec arrêt d'urgence accessible :

1. configurer le pilote `z21`, `station.accessoryPulse: "100ms"` et une adresse
   linéaire connue ;
2. vérifier hors tension de traction la correspondance entre l'adresse
   TrainPilot et l'adresse affichée par le décodeur ;
3. commander `position1`, puis `position2`, et vérifier une seule impulsion par
   ordre, suivie de la désactivation ;
4. vérifier que le retour z21 annonce la bonne position de fonction et qu'un
   changement issu d'une autre commande est publié ;
5. annuler une requête pendant une impulsion et vérifier que la sortie est bien
   désactivée ;
6. déconnecter la centrale jusqu'à `offline`, présenter une commande et
   vérifier qu'aucun paquet n'est envoyé ni rejoué au retour `online` ;
7. noter explicitement si le retour de centrale correspond seulement à l'état
   électrique de la sortie ou à une vraie détection mécanique.

Répéter avec les adresses linéaires `1`, `4`, `5`, `8` et `9` permet de détecter
rapidement un décalage de convention par groupe de quatre.

La campagne AIG-009 étend cette vérification aux pulses `50ms`, `100ms` et
`150ms`, aux changements externes, à la reconnexion sans rejeu, aux appareils
composés, aux échecs partiels et à l'endurance. Les modèles z21/DCC-EX restent
initialisés à `NOT_TESTED` jusqu'à leur exécution sur le banc.
