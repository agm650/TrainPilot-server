# Livraison 2.0.0 — audit hors endurance

Audit du **29 novembre 2026**, sur le code `4179a11`.
Périmètre : préparation des exécutables, archives, installation et exploitation.
Les campagnes d’endurance de six/vingt-quatre heures sont exclues de cet audit.
Les recettes matérielles DEX-TURN-010, R-BUS et SIG-019 restent distinctes.
Aucun tag, publication ou déploiement n’a été réalisé.

## État après traitement REL-001 à REL-007

Les sept volets logiciels sont implémentés, avec un commit par volet.
L’audit initial ci-dessous est conservé comme historique des défauts corrigés.
Les versions et résultats de cette section décrivent la campagne de novembre
2026. Consulter [la table courante](API_COMPATIBILITY.md#versions-courantes-de-la-préparation-200)
pour la préparation actuelle de 2.0.0.

| Référence | Résultat |
| --- | --- |
| REL-001 | Cinq archives complètes ; contenu comparé aux sources et SHA-512 vérifiés |
| REL-002 | Version, commit et date communs aux quatre outils et à l’API ; HTTP 1.28.0 |
| REL-003 | Configuration d’exploitation ; installation SysVinit, OpenRC ou systemd ; bootstrap documenté |
| REL-004 | Sauvegarde à l’arrêt, restauration vérifiée, migration et retour arrière documentés |
| REL-005 | README, formats, commandes et notes 2.0.0 harmonisés |
| REL-006 | Publication conditionnée aux contrôles du commit tagué, notes datées et smoke de l’archive |
| REL-007 | Rotation des journaux, templates monitoring corrigés et contrôles Linux/Grafana ajoutés à la CI |

### Validation locale

- Suites complètes **avec `-race` et sans CGO : 1 486 tests réussis** chacune.
  Le test des templates monitoring ajouté ensuite passe aussi avec `-race`,
  ainsi que les 31 tests ciblés après le dernier ajustement des logs.
- `go vet ./...`, formatage, syntaxe shell/Python et `actionlint` réussis.
- Tests de staging des trois services : configuration et rétention existantes
  préservées lors d’une réinstallation.
- Snapshot des cinq plateformes construit et inventorié. Archive native macOS
  ARM64 exercée avec simulateur, bootstrap, versions, rotation HUP, sauvegarde et
  restauration des comptes/données. Aucun matériel connecté.
- `promtool` officiel **3.5.0**, téléchargement vérifié par SHA-256 :
  configuration valide, **24 règles recording et 12 règles alerting** valides.

### Validation externe encore nécessaire

Les jobs snapshot et release exécutent désormais les trois services sous Linux
et la rotation réelle avec logrotate : systemd et script SysVinit sur Ubuntu,
OpenRC sous Alpine en conteneur. Ils chargent les fichiers de provisioning et
les quatre dashboards dans Grafana **11.6.0**. Ces jobs sont préparés mais n’ont
pas été exécutés depuis ce poste macOS, dépourvu de Docker. Un résultat CI vert
reste requis. Les boots complets des distributions, Gentoo, les requêtes Grafana
sur données réelles et les autres versions restent hors de cette preuve.

Avant publication : finaliser la section datée du CHANGELOG, choisir le tag,
et obtenir les validations CI et matérielles retenues pour le périmètre livré.
Les recettes DEX-TURN-010, R-BUS et SIG-019 restent ouvertes ; SIG-020 et le client
macOS restent différés. L’endurance n’a pas été exécutée. Aucun tag, push,
déploiement ou publication n’a été réalisé par ces travaux.

## Audit initial — constats sur `4179a11`

## Vérifications effectuées

- `goreleaser check` : configuration validée avec GoReleaser **v2.18.0**.
- `actionlint` : workflows CI et release valides syntaxiquement.
- Snapshot GoReleaser construit avec une copie de la configuration, dont seul
  le répertoire de sortie est déplacé sous `/private/tmp`. Publication désactivée.
- **Cinq archives** produites : Linux 386/amd64/arm64 et macOS amd64/arm64.
  Chacune contient les quatre exécutables ; les sommes SHA-512 sont correctes.
- Exécution des binaires de l’archive macOS ARM64 : le benchmark affiche sa
  version ; `dccd`, `dccctl` et l’outil de conformité n’offrent pas `--version`.
- Démarrage du serveur extrait avec le simulateur, une base et une configuration
  temporaires : `/healthz` répond, `/system/info` annonce le serveur `0.2.0`,
  HTTP `1.27.0` et Events `1.20.0`. Arrêt par SIGTERM réussi.

Le nom du snapshot est `1.1.1-SNAPSHOT-4179a11`, dérivé des tags existants.
Ce n’est pas une publication 2.0.0. Les autres architectures ont été compilées,
mais n’ont pas été exécutées dans cet audit.

## Travaux identifiés

| Ordre | Référence | Travail à terminer | Constat actuel |
| --- | --- | --- | --- |
| 1 | REL-001 | Compléter les archives et contrôler leur contenu | Guides principaux, unité serveur et profils absents des cinq archives |
| 2 | REL-002 | Unifier version, commit et date de construction | Serveur fixé à `0.2.0` ; seul le benchmark expose sa version |
| 3 | REL-003 | Préparer la configuration d’exploitation et l’installation | Configuration empaquetée de développement ; socket admin `/tmp` incompatible avec les usages d’administration hors `PrivateTmp` |
| 4 | REL-004 | Documenter et tester sauvegarde, restauration, migration et retour arrière | Une consigne de copie après arrêt existe ; pas de recette complète de restauration |
| 5 | REL-005 | Harmoniser documentation et notes de version | README encore en layout 11 / Events 1.19 à certains endroits |
| 6 | REL-006 | Compléter les contrôles avant publication | Le job de publication ne lance que `go test ./...` ; pas de vérification du contenu des archives |
| 7 | REL-007 | Formaliser les journaux et valider le monitoring distribué | Politique de conservation non définie ; incohérences entre unités et instructions monitoring |

### REL-001 — Archives complètes

La construction réussit, mais l’inspection des cinq fichiers tar confirme
l’absence de fichiers annoncés ou utilisés dans les guides :

- `docs/CLIENT_SIMULATOR_GUIDE.md` et `.html` ;
- `docs/COMMANDS.md`, `docs/DCCEX_DECLARED_TURNOUTS.md`, `docs/VALIDATION.md`
  et les autres documents directement sous `docs/` ;
- `deploy/dccd.service` ;
- `benchmarks/profiles/smoke.yaml` et les autres profils directement sous
  `benchmarks/profiles/` ; GoReleaser signale aussi un glob sans correspondance ;
- `benchmarks/README.md`, référencé par les guides de benchmark.

Les fichiers imbriqués, dont les quinze fixtures, sont présents. Corriger les
sélections de fichiers dans `.goreleaser.yml` et ajouter une vérification
post-construction des chemins attendus. Vérifier les exemples depuis une archive
extraite, pas seulement depuis le dépôt source.

### REL-002 — Identification de la construction

Créer une information de construction partagée entre les quatre exécutables et
le serveur HTTP : version de l’application, commit et date. La version serveur
ne doit pas rester la constante `0.2.0` de `handlers_auth.go`. Ajouter une commande
ou option de version et vérifier l’injection effective dans les binaires produits.
Conserver la distinction entre version de l’application, HTTP, Events et archives.

### REL-003 — Configuration et installation

Conserver `config.json` comme exemple de développement, explicitement identifié.
Fournir un exemple d’exploitation avec `testAPI: false`, `seedDemo: false`, des
chemins persistants et un socket admin accessible aux opérateurs autorisés.

L’unité `deploy/dccd.service` active `PrivateTmp=true`, alors que le socket admin
par défaut est `/tmp/dccd-admin.sock`. Le CLI exécuté hors de ce service n’accède
pas au même `/tmp`. Aligner le fichier de configuration et le guide sur un chemin
d’exécution partagé, par exemple sous `/run/dccd`, avec les permissions adaptées.
Documenter la création de l’utilisateur/groupe, les répertoires, le bootstrap,
le lancement, l’arrêt et la mise à jour. Tester l’installation depuis l’archive.

### REL-004 — Données et retour arrière

Formaliser d’abord une sauvegarde à l’arrêt et une restauration sur une base
jetable. Inclure SQLite, le fichier de configuration et l’identité DCC-EX de
l’installation. Un export layout seul ne conserve ni les comptes ni la provenance
locale des objets. Vérifier utilisateurs, mappings, profils, séquences et bindings
après restauration, tout en gardant les états runtime inconnus jusqu’à reprise.

Tester une copie d’ancienne base avec les migrations courantes. Définir le retour
arrière par restauration de la sauvegarde préalable ; ne pas supposer que l’ancien
binaire peut ouvrir sans risque une base déjà migrée. La politique doit aussi
prévoir destination, fréquence et conservation. Une sauvegarde à chaud éventuelle
est une extension distincte ; elle n’est pas exigée pour la première procédure.

### REL-005 — Documentation de livraison

Harmoniser le README avec layout **12**, HTTP **1.27.0** et Events **1.20.0**.
Documenter les changements 2.0.0, les anciens clients/archives compatibles,
les commandes d’installation et le mode déclaré DCC-EX. Vérifier les liens depuis
la distribution extraite. Arrêter ensuite le périmètre du CHANGELOG publié et
relever les limites de qualification matérielle réellement observées.

### REL-006 — Publication contrôlée

Faire dépendre la publication des contrôles du commit tagué : formatage, tests,
`-race`, sans CGO, `go vet`, contrats, snapshot et contenu des archives. Une CI
séparée déclenchée sur les branches ne constitue pas, à elle seule, une dépendance
du workflow de publication déclenché par tag. Stabiliser la version majeure de
GoReleaser utilisée par la CI et la release, actuellement réglée sur `latest`.

Le smoke test court doit lancer un serveur simulateur depuis l’archive extraite,
vérifier health/versions/bootstrap et un arrêt/redémarrage propre. Il ne s’agit
pas d’un essai d’endurance. Les binaires Linux nécessitent aussi une exécution
courte dans un environnement Linux, au-delà de la compilation croisée.

### REL-007 — Journaux et monitoring

Le serveur écrit déjà sur stdout/stderr ; les détails de feedback sont optionnels.
Définir la collecte et la rétention, notamment via journald pour l’installation
systemd. Aucun moteur de rotation de fichiers intégré n’est nécessaire si la
plateforme de déploiement remplit ce rôle et que cela est documenté/testé.

Les unités monitoring livrées ne correspondent pas aux instructions : le guide
référence des fichiers `trainpilot-textfile@.service/.timer`, qui n’existent pas,
et installe un script par plateforme ; l’unité présente appelle un autre nom
`trainpilot-textfile.sh` et le timer vise une unité non instanciée. Corriger cet
ensemble, puis vérifier les unités dans Linux.

`promtool` et une instance Grafana ne sont pas disponibles dans cet environnement.
Leurs validations réelles restent à réaliser. Si ce monitoring est livré comme
option, distinguer sa qualification de celle du fonctionnement principal du serveur.

## Ordre recommandé

Traiter REL-001/002/003, puis REL-004/005, et verrouiller REL-006 avant publication.
Finaliser REL-007 pour le mode d’exploitation retenu. Les preuves d’endurance
restent une campagne séparée ; leur omission ne vaut pas validation de capacité
ou de stabilité prolongée.

## Diagnostic REF-000 du 29 décembre 2026

Le [journal du job Intel du 15 décembre](https://github.com/agm650/TrainPilot-server/actions/runs/49629812676/job/152847512405)
montre que Go 1.26.11 darwin/amd64 a interrompu le binaire de test
`internal/api` après dix minutes sous `-race`. À cet instant,
`TestReferenceSimulatorScenarios` tournait depuis 21 secondes et son sous-test
`feedback_event_loss` depuis deux secondes. Le journal ne rapporte aucune
`DATA RACE`. Le délai est celui du package entier.

Le job Intel accorde désormais 30 minutes par package sous `-race`.
Les délais internes des scénarios et les paramètres de production sont conservés.
La matrice exécute aussi les tests sur macOS ARM64 et Ubuntu, et conserve la
sortie de chaque race detector pendant 14 jours. La qualification de chaque
architecture dépend du résultat de son propre job.

Le job Ubuntu du [run 52647112481](https://github.com/agm650/TrainPilot-server/actions/runs/52647112481)
a ensuite échoué à l'attente de l'aspect S au redémarrage du scénario
`TestDeclaredTurnoutServerLifecycleRequiresExplicitInitialization`.
La fixture ne démarrait pas le consommateur des événements de statut.
La sonde initiale du service de signalisation peut donc lire une alimentation
inconnue avant réception de la trame DCC-EX. La fixture utilise désormais
le même câblage et ordre d'initialisation que dccd. Les huit répétitions
locales sous race detector avec GOMAXPROCS=1 ont réussi. Les assertions
de sécurité et délais du scénario sont conservés.
