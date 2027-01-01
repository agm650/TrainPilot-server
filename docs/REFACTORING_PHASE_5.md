# Phase 5 — Robustesse et exploitation

Branche : `refactoring/phase-1`. Un commit par ticket ou sous-lot.
La CI sera consultée seulement en fin de phase, toutes les cinq minutes.
Un job Apple Silicon annulé par GitHub ne sera pas relancé automatiquement.
Les essais matériels nécessitent un banc autorisé ; aucun matériel réel n'est
utilisé pendant cette implémentation.

## Décisions validées

- REF-020 : remplacer le transport WebSocket maison par une bibliothèque Go maintenue, avec compatibilité des clients et builds sans CGO. Mesurer les performances ; aucun gain présumé.
- REF-015a : 3 échecs/minute par couple compte/IP, 3 par IP tous comptes confondus et 2 vérifications de mots de passe simultanées ; seuils configurables, politique précisée après revue.
- REF-015b/023 : sessions révolues non référencées 7 jours, audit 14 jours, leases définitivement libérées 7 jours. Les 14 jours remplacent les 90 jours retenus en phase 2.
- Nettoyage après migration au démarrage puis à 01 h 00 locale, en ligne par petits lots, sans chevauchement. Protéger les références, réservations et obligations STOP/OFF.
- `dccctl maintenance purge` : catégories sélectionnables et durée personnalisée pour une invocation. Diagnostic par défaut et application explicite par administrateur. Même moteur que le nettoyage automatique.
- Logs fichiers : logrotate. Sauvegardes et archives ont une politique distincte.
- Les sauvegardes automatiques pré-purge sont conservées **7 jours**, selon la décision complémentaire de l'opérateur.

## REF-011 — Codecs Z21 purs

`codec_encode.go` possède les encodeurs LAN/X-BUS, conversions d'adresses et
paquets d'accessoires. `codec_decode.go` décode les records LAN, les groupes
R-BUS, statuts, firmware et observations d'accessoires, sans connexion ni horloge.
Les observations pures restent sans date ; le driver ajoute la date de réception.

Le driver conserve sockets, health, générations, verrous, waiters et publications.
La politique antérieure reste inchangée : une longueur incohérente interrompt le
datagramme, un checksum X-BUS invalide saute seulement le record concerné ; les
records LAN inconnus complets comptent encore pour la health sans inventer
d'observation. Le payload décodé emprunte le buffer UDP et n'est pas conservé.

Validation : paquets golden, concaténation/troncature, deux groupes R-BUS complets,
observations typées et tests UDP existants. La recette matérielle reste distincte.

## REF-012 — Fuzzing des protocoles et imports

Cinq cibles natives Go couvrent les records LAN, observations typées Z21,
framing DCC-EX avec lectures fragmentées, parsing des aiguillages et archives
layout/matériel roulant. Aucun transport de centrale n'est ouvert. Le test
d'import utilise SQLite temporaire et compare les données métier avant/après
validation ou rejet, avec contrôle des clés étrangères. L'audit d'un refus
reste un effet attendu distinct des données métier.

Les campagnes bornent taille d'entrée et parallélisme. Les seeds passent via
`go test` normal sur chaque plateforme ; le job Ubuntu `fuzz-smoke` exécute
chaque cible pendant 10 secondes, sans multiplier ce coût sur macOS Intel.
Les failures sont archivées et leurs corpus réduits doivent être commités avec
une régression et un correctif documenté. Aucun crash absent pendant un run court
ne constitue une preuve de robustesse complète.

Exemple de campagne locale plus longue (une cible par commande) :

```bash
go test ./internal/station/z21 -run '^$' -fuzz '^FuzzLANRecords$' -fuzztime=5m -parallel=2
go test ./internal/station/dccex -run '^$' -fuzz '^FuzzSplitFrames$' -fuzztime=5m -parallel=2
go test ./internal/transfer -run '^$' -fuzz '^FuzzArchiveImports$' -fuzztime=5m -parallel=2
```

Les cibles WebSocket relèvent de REF-020.

## REF-020 — Transport WebSocket maintenu

`coder/websocket` v1.8.17 remplace le framing maison derrière l'adaptateur JSON.
Le protocole conserve la limite agrégée de 1 Mio et la compression désactivée.
Les textes fragmentés sont réassemblés ; les trames malformées sont rejetées.
La vérification d'origine de la bibliothèque reste active (même hôte ou client
natif sans Origin), avec authentification bearer inchangée. Cette restriction
des origines navigateur est documentée dans API_COMPATIBILITY et le changelog.

Une capture de la connexion physique permet d'interrompre le handshake de
fermeture après 250 ms, sans attendre les cinq secondes de la bibliothèque.
Les échéances d'écriture réseau sont réutilisées pour éviter un contexte et un
timer supplémentaires à chaque événement. Les tests couvrent fermeture concurrente,
lecteur/écrivain bloqués, ping/pong, limites exactes, corpus et fuzzing en mémoire.

Les snapshots complets de référence mesurent 16 261, 76 843, 251 472 et 1 112 422
octets pour small/medium/large/xlarge. Ce dernier dépasse la limite historique :
aucune troncature ou nouveau découpage incompatible n'est introduit.

Le benchmark JSON utilise le même test et des connexions TCP locales avant/après,
trois répétitions séquentielles, Go 1.27.5 sur darwin/arm64 Apple M5. Les allocations
passent de 5 à 4 par message ; le coût à 4 Kio passe d'environ 6,3 à 7,1 µs et reste
proche de 37 µs à 64 Kio. Le remplacement n'est pas présenté comme un gain de
débit ; la maintenance et la conformité justifient ce léger coût de transport.
Les mesures du benchmark simulateur de fin de phase complètent ce microbenchmark.

La suite API complète passe sous race detector ; les vérifications globales et
la qualification multiplateforme seront exécutées en fin de phase.

## REF-015a — Admission des connexions

Un limiteur commun dans AuthService applique les seuils validés avant vérification
des credentials. Les tentatives en cours sont réservées pour fermer la course
d'admission, les compteurs glissants sont bornés et expirent avec l'horloge
injectée. Le peer HTTP réel fournit l'IP ; les headers de proxy restent ignorés.
Le nombre de vérifications simultanées est borné sans file d'attente illimitée.
Le KDF, les tokens et les contrôles des sessions ouvertes restent inchangés.

La réponse 429 et Retry-After sont documentés dans OpenAPI 1.35.0 ; les anciens
mappings d'erreurs restent gelés. L'audit agrégé et les métriques distinguent
`rate_limited` sans dimensions utilisateur/IP. Les tests couvrent bornes temporelles,
casse/IP mappées, compteurs saturés, annulation, admission concurrente réelle,
réponses HTTP génériques et emergency STOP d'une session déjà authentifiée.

## REF-015b — Purge sûre des sessions

Le moteur reçoit des lots bornés, un cutoff et un curseur. Seules les sessions
révoquées depuis la rétention, ou dont les deux jetons ont expiré depuis celle-ci,
sont examinées. Les dates historiques à fractions/offsets utilisent la collation
chronologique ; une date illisible interrompt le lot sans suppression partielle.

Les leases de tout état (y compris historiques), réservations et références
d'audit nécessaires protègent la session. Les requêtes HTTP et WebSockets épinglent
leur session jusqu'à la fin des hooks. Une admission est coordonnée avec chaque
lot, sans tenir le verrou pendant toute la connexion. L'attente est annulable et
le lot est borné à 50 ms pour préserver l'admission des commandes de sécurité.

Sélection, revalidation et suppressions sont transactionnelles. Le diagnostic
ne supprime rien ; échecs et rollback annulent le lot. Une issue incertaine reste
signalée. Les tests couvrent bornes, refresh valide, révocation, références,
requête en cours, pagination, idempotence, FK, dates malformées et panne injectée.
Le déclenchement configuré, les sauvegardes et la CLI sont intégrés dans REF-023.

## REF-023 — Rétention et exploitation

La politique validée est active au démarrage puis à 01 h 00 locale. Le moteur
commun sérialise les demandes, mesure les volumes et protège les références,
STOP/OFF et requêtes en cours. Les suppressions sont bornées par lot à 50 ms,
avec restitution du pool entre lots ; les workers de sécurité démarrent avant
la sauvegarde initiale. Un échec conserve les données non traitées et rapporte
les lots confirmés et toute issue incertaine.

SQLite passe au schéma 2 : `released_at` fiable et huit indexes. Les anciennes
leases libérées commencent leur rétention à la date de migration. La baseline 1
reste gelée. La sauvegarde en ligne emploie une connexion distincte, puis une
restauration temporaire vérifie intégrité, FK, schéma et readiness avant toute
suppression. Les copies pré-purge sont gardées 7 jours dans un répertoire privé
appartenant à la base ; les autres archives ne sont pas purgées.

HTTP 1.36.0 expose le diagnostic/application administrateur et `dccctl maintenance
purge` fournit catégories, override par invocation, JSON et sorties partielles.
Les métriques bornées et les règles Prometheus couvrent échec de maintenance,
audit à 100 Mio et espace libre faible, sans interpréter une mesure absente
comme une valeur connue. Les logs restent gérés par logrotate.

Les tests SQLite réel couvrent purge combinée, protections, reprise, sauvegarde
et restauration, rollback, dates, rétention des copies, calendrier local/DST,
autorisations et contrats CLI/HTTP. Le test de démarrage bloque volontairement
la sauvegarde et vérifie que le STOP persistant est transmis pendant ce blocage.
La fixture de 3 000 lignes historiques montre une purge avec sauvegarde vérifiée
en 2,35 s sur Apple M5, sans réduction automatique du fichier physique.
Voir [la procédure et les mesures détaillées](RETENTION.md).

Validation du ticket : suites complètes maintenance, backup, SQLite, store,
application, architecture, configuration, observabilité et CLI avec `-race` ;
contrats HTTP réels et schémas OpenAPI, contrôles sans CGO et tests promtool.
La qualification globale et CI suit en fin de phase, pas entre les tickets.

## Complément REF-020 — textes UTF-8 et distribution

Une régression dédiée a montré que JSON accepte des octets UTF-8 invalides
avec remplacement, alors que le transport ne les rejetait pas. L'adaptateur
les refuse désormais avec le statut 1007 ; les messages binaires utilisent
1003. La fermeture garde son budget existant. Le fuzzing vérifie aussi UTF-8.
La notice ISC de coder/websocket accompagne les archives via `docs/licenses`.

## Qualification de fin de phase

Les suites globales `go test -count=1 -timeout=10m ./...` et la variante
`CGO_ENABLED=0` passent sur darwin/arm64, Go 1.27.5. `go vet ./...`, gofmt et
le contrôleur AST passent. Les six campagnes de fuzzing courtes passent ; le
complément UTF-8 a aussi passé une nouvelle campagne de 10 s et les tests race.
Les règles Prometheus (11 alertes) et leur recette promtool passent.

GoReleaser a construit les vingt exécutables sans CGO : quatre binaires pour
linux/386, linux/amd64, linux/arm64, darwin/amd64 et darwin/arm64. Les cinq
archives passent inventaire et SHA-512. La recette de l'archive darwin/arm64
passe démarrage, versions, bootstrap, SIGHUP et sauvegarde/restauration.
Les scripts de recette Python existants ont été utilisés sans ajout de script
ni dépendance d'installation ; le nouveau code de maintenance est en Go.
La recette des gestionnaires de services Linux et des collecteurs reste en CI.

La suite globale avec `-race -count=1 -timeout=10m` passe également : aucun
échec sur les 52 packages, dont 40 avec tests. Le paquet API termine en
250,906 s sur cette machine. Les trois profils simulateur passent : smoke,
reconnexion WebSocket et resynchronisation. Ils rapportent zéro violation ;
le dernier résout les sept trous de séquence observés. Les invariants non
exercés restent explicitement NOT_OBSERVED dans les rapports.
Le smoke mesure notamment p95 throttle 0,884 ms et heartbeat 0,707 ms ; cette
courte recette locale concurrente des vérifications ne prouve pas une capacité
matérielle ou une progression par rapport à une autre campagne.

La qualification GitHub doit porter sur le commit publié de fin de phase.
Les jobs Linux, macOS Intel et Apple Silicon restent distincts des tests locaux.
Conformément à la décision opérateur, une annulation Apple Silicon par GitHub
ne déclenche pas de relance automatique et est acceptée pour la phase.

## Correction CI REF-023 — lots adaptatifs

Le premier run GitHub `53039366349` valide snapshot, benchmark et fuzzing, mais
le test de volume Intel s'arrête sur le budget de 50 ms : audit et leases
supprimés, 580 sessions confirmées, puis rollback d'un lot de 20. Aucun résultat
incertain ni violation de protection n'est signalé.

Le moteur peut désormais retenter trois fois un lot arrivé à échéance après
rollback confirmé, en divisant sa taille par deux et en cédant le pool entre
les essais. Il conserve son curseur et ne compte pas les écritures annulées.
Le budget de 50 ms par tentative et la limite globale de deux minutes restent
inchangés. Une annulation, erreur de stockage distincte, issue incertaine ou
suppression déjà confirmée interdit cette reprise automatique. Des régressions
déterministes couvrent ces cas ; le test de volume continue d'exiger toutes
les suppressions et une sauvegarde vérifiée.

Validation du correctif : suite maintenance complète sous race detector, puis
répétée trois fois avec `GOMAXPROCS=2` (20,384 s), tests API/maintenance sans CGO,
et go vet. Les budgets et le test de volume restent actifs sur chaque plateforme.

## Correction de recette REF-023 — reprise après résultat incertain

Le run `53040478710` passe les tests normaux Intel et Ubuntu, mais la recette de
volume sous race Ubuntu interrompt un lot de leases. SQLite annule lui-même la
transaction ; le rollback explicite reçoit « no transaction is active ». Le
moteur signale correctement l'issue incertaine et ne reprend pas ce lot.
Cette protection reste inchangée.

La recette de volume ne suppose plus que 3 000 suppressions terminent en une
seule invocation malgré les échéances de production. Elle vérifie chaque
comptage annoncé contre l'état réel, exige la conservation des données non
supprimées, contrôle intégrité/FK, réouvre la base et effectue une nouvelle
invocation explicite avec des lots plus petits. Le nombre d'invocations est
borné à six. Une erreur autre qu'une échéance, une fausse déclaration de succès,
un comptage incohérent, une FK invalide ou un solde non nul reste un échec.
Toutes les lignes doivent finalement être supprimées ; aucun test n'est ignoré
et aucun budget de production n'est augmenté.

La suite complète de maintenance passe trois fois sous race detector avec deux
processeurs (21,083 s), ainsi que sans CGO et go vet après ce changement de recette.

## Correction CI REF-018 — échec BEGIN et état du pool

Le run `53042621945` révèle sur Intel une connexion avec transaction encore
ouverte après échec de BEGIN. Un appel suivant reçoit « transaction within a
transaction ». La régression SQLite réelle reproduit cet état sans dépendre
du timing : le callback n'est pas exécuté, mais la connexion doit être écartée.
Le correctif ferme désormais toute connexion dont BEGIN échoue. Il conserve
l'erreur initiale et le résultat `begin_error`, annule les écritures non
commitées à la fermeture et permet une nouvelle transaction sur une connexion
propre. La preuve vérifie aussi conservation des données commitées et intégrité.

Validation REF-018 : suites SQLite/store complètes sous race detector et
scénario de révocation manuelle des signaux répété cinq fois sous race detector.

La même recette de reprise contrôlée est partagée avec l'intégration SQLite
combinée : les échéances/interruptions du diagnostic ne sont plus confondues
avec une violation métier. Les autres erreurs restent des échecs. Les données
actives, OFF, référence de session, sauvegarde initiale et idempotence sont
toujours contrôlées ; les suppressions confirmées sont suivies séparément entre
les invocations. La suite maintenance passe trois fois sous race detector.

## Correction finale REF-018 — fuite du pilote lors d'une annulation

Le run Intel `53044507029` échoue sous race dans le test de volume avec
`SQLITE_BUSY` après réouverture. Aucun `WARNING: DATA RACE` n'est présent.
L'analyse de modernc 1.37.0 révèle un résultat devenu inaccessible lorsque le
contexte est annulé entre la création des Rows et le retour du pilote. Le
statement reste ouvert ; écarter ou réouvrir la connexion ne libère alors pas
tous les verrous. Ce défaut a été corrigé en amont en 1.40.1 ; une autre course
d'interruption tardive est corrigée en 1.42.2.

Le pilote est épinglé à **1.42.2**, avec **libc 1.66.10** requis par son go.mod.
La nouvelle régression sur résultat large reproduit un checkpoint WAL bloqué
**dès l'itération 0 avec 1.37.0**. Elle contrôle la libération réelle du WAL,
avec et sans transaction, et complète les tests d'annulation avant/après SQL.
Les budgets de production restent inchangés. Aucun test ni plateforme n'est
ignoré ; les schémas gelés et les protections d'issue incertaine restent actifs.

Validation du pilote : suites SQLite/maintenance répétées trois fois sous race,
régression de libération WAL en échec sur 1.37.0 puis réussie sur 1.42.2, vet et
intégrité des modules. Les vingt exécutables sans CGO sont reconstruits ; les
cinq archives passent SHA-512 et la recette native passe démarrage, bootstrap,
SIGHUP et sauvegarde/restauration. Les empreintes de schéma restent gelées.
La suite globale sans CGO a révélé une fragilité indépendante dans la recette
Z21 : un scan intermédiaire peut être remplacé avant ses deux groupes. Ce
point de recette sera traité séparément avant la qualification CI finale.

La suite globale sous race passe avec le nouveau pilote : 40 paquets avec tests,
aucun échec (API 253,818 s). Les sondes d'annulation passent aussi trois fois
avec un seul cœur, et la suite SQLite trois fois avec deux cœurs. La sonde
SQL bloquée accepte sa propre erreur de fonction annulée ; les assertions de
checkpoint et d'admission du writer restent obligatoires à chaque itération.

## Correction de recette REF-011 — scan Z21 remplacé en cours

Le contrôle sans CGO du nouveau pilote expose une hypothèse incorrecte dans
`latestBALScan` : il appelle d'abord le collecteur de démarrage, qui exige une
paire complète avant tout changement d'endpoint. Pendant la récupération, une
époque réseau peut être remplacée par une époque puissance après un seul groupe.
Une régression sans socket reproduit ce mélange de groupes de façon déterministe.

Le collecteur de récupération suit désormais directement les endpoints et
n'accepte qu'une paire complète de la dernière époque reçue. Le collecteur de
démarrage reste strict. Les contrôles d'aspects restrictifs et de non-réutilisation
d'occupation périmée sont conservés. Le scénario complet et la régression passent
cinq fois sans CGO (35,125 s), puis cinq fois sous race (45,568 s). La suite API
complète repasse sans CGO (42,976 s), complétant les 39 autres paquets déjà verts.

La qualification finale du nouveau pilote inclut également les trois profils
simulateur (smoke, reconnexion et resynchronisation) : PASS, zéro violation.
Le fuzzing des imports SQLite repasse sur 10 secondes. Le formatage et vet sont
validés après correction de la recette Z21. La CI doit confirmer cet état publié.

## Complément REF-015a — quotas par source, configurables

La politique validée après revue remplace le compteur global du compte par
un compteur du couple compte/IP. Le plafond IP cumule tous les comptes et passe
par défaut de 20 à 3 échecs sur 60 secondes glissantes. Les deux seuils restent
configurables, avec les mêmes clés JSON, pour les installations partageant une
adresse source. Le plafond de deux vérifications simultanées est conservé.

Des clés structurées distinguent les couples et les IP, sans concaténation
ambiguë d'identifiants. Normalisation, capacité mémoire, réservations en cours,
expiration, refus génériques et indépendance des sessions ouvertes restent
contrôlés. Les régressions reproduisent avant correctif le blocage d'un compte
depuis une autre IP et la quatrième tentative encore admise depuis une IP.
La recette HTTP vérifie aussi qu'un mot de passe valide est accepté depuis
une autre adresse et que le STOP d'une session ouverte reste disponible.

Validation locale : les 40 paquets contenant des tests passent avec
`go test -race -count=1 -timeout=10m ./...`, puis avec
`CGO_ENABLED=0 go test -count=1 -timeout=10m ./...`.
`go vet ./...`, le formatage et le contrôle d'architecture passent également
(546 fichiers, 3 601 imports, aucune violation). La CI multiplateforme reste
à confirmer sur le commit publié, avec des vérifications espacées de dix minutes.
