# Phase 4 — Métier, cycle de vie et persistance

Branche conservée : `refactoring/phase-1`. Commits isolés par ticket ou sous-lot.
La CI est consultée à la fin de la phase, à intervalles de cinq minutes.
Un job Apple Silicon annulé par GitHub reste sans relance automatique.

Décisions approuvées : SQLite seul ; contrats publics conservés ; transfert
hors ligne vers une cible vide pour la même installation ; historique et
références préservés, sessions révoquées, états runtime invalidés. Une lease
active/stopping ou une obligation STOP/OFF restante interdit le transfert.
L'arrêt coordonné aura un budget global `shutdown.timeout`, par défaut `10s`.
Le délai du gestionnaire de service doit rester supérieur à ce budget.

## REF-006 — Séparation route/layout

Les opérations et le prédicat SQL de route restent dans `store/routes.go`.
L'export, l'import, les ressources d'import et la persistance des aiguillages
sont déplacés dans des fichiers dédiés du même package. Signatures, SQL,
transactions, ordre des écritures et appels de guards sont conservés.

`RouteBlocksOccupied` reste un helper historique utilisé uniquement par ses
tests. Il lit le booléen persistant et ne représente ni UNKNOWN ni la fraîcheur.
Il est conservé pour ce déplacement sans changement fonctionnel. L'autorité
d'occupation des admissions reste `OccupancyService`.

Validation : suites store/transfer/contrats, pure Go et race detector ciblés ;
les vérifications globales sont exécutées après les tickets de la phase.

## REF-001 — Contrats de conflit route

`model.HasRouteConflict` est l'unique calcul Go utilisé par les deux chemins
de signalisation. Le prédicat SQL et les écritures conditionnelles de réservation
et d'activation sont inchangés. Un aiguillage partagé reste un conflit, y compris
avec la même position demandée. Occupation et confirmation restent indépendantes.

Une table commune de 35 cas compare modèle, décisions de signalisation et
SQLite : conflits directs/inverses, cantons et aiguillages communs, soi-même,
états idle/reserved/active/absent/inconnu. Les tests de concurrence indépendante
et d'occupation tardive sont rejoués, avec cinq répétitions sous race detector.

## REF-002 — État cohérent par endpoint

`accessoryEndpoints` remplace les quatre maps position/rapport/qualité/confirmation.
La présence d'une entrée reste distincte d'un rapport unknown ou invalid.
Les champs sont mis à jour ensemble sous `accessoryMu`, avec le même fencing
temporel et les mêmes epochs des pilotes. Le vecteur de positions donné au
résolveur est une projection temporaire, pas une seconde collection persistante.

Le cache d'erreurs DCC-EX reste distinct : il est indexé par identité d'objet
natif et son cycle de vie diffère de celui d'une observation d'endpoint.
Validation : absence, unknown, invalid, partiel, qualité minimale, vecteur interdit,
générations obsolètes, récupération déclarée et contrats des trois pilotes.

## REF-003 — Registre de lecteurs annulables

Deux instances de `mutationReaders` partagent seulement l'enregistrement,
l'annulation et le comptage des writers. Les RWMutex restent indépendants.
Le routing garde son RLock bloquant ; la configuration garde son TryRLock et
son ticker réel de 1 ms. Les erreurs d'admission conservent leurs types et textes.
Les releases des registres et writers sont idempotentes.

Ordre conservé : configuration puis routing pour les mutations combinées ;
annonce du writer et annulation des lecteurs avant attente du verrou exclusif.
Le mutex du registre est libéré avant l'attente de ce verrou. Le snapshot SQL
est terminé avant le callback de transport. Les commandes restrictives ne prennent
pas le lease de routing. Les deux domaines restent distincts lors de REF-026.

Validation : cancellation, writers multiples, admission refusée, releases répétées,
erreur de callback, indépendance de la confirmation native, 20 répétitions sous
race detector et scénarios de préemption des services.

## REF-004a — Décisions de cycle de vie des leases

`leaseSweepPlanner` décide attente, STOP initial, retry STOP ou passage à la
libération depuis un inventaire et un instant immuables. Il n'effectue aucune
E/S. Les bornes d'expiration et de grâce se testent sans store ni station.

L'autorité persistante reste SQLite ; la précondition atomique finale et les
obligations OFF sont toujours vérifiées dans les mêmes méthodes. ControlService
garde sa façade, le gate de commandes, `sweepMu`, les états de sécurité et les
mutex de fonctions. Le planner possède uniquement les entrées immuables du
cycle, sans nouveau verrou ni goroutine. Les raisons, métriques et événements
restent associés aux mêmes transitions.

Validation : bornes à la nanoseconde, panne/reprise stockage, STOP échoué après
restart, obligations momentary et séquences générées, pure Go et race detector.

## REF-004b — Collaborateur d'observations des aiguillages

`turnoutObservations` possède la collection d'endpoints, le seed, la réception,
le fencing temporel, l'interprétation logique et l'invalidation. Ses tests
n'instancient ni store ni pilote. RailwayService garde `accessoryMu`, les
générations de commandes, les notifications, les accès persistants et le dispatch.
Le collaborateur ne démarre aucune goroutine et ne prend aucun verrou supplémentaire.

Validation : rapports tardifs/actuels, seed après unknown, invalidation complète,
qualités, vecteurs composés et contrats Simulator/z21/DCC-EX avec race et CGO=0.

## REF-004c — État temporel de livraison des signaux

`signalDeliveryState` possède les échéances de retry, le backoff et le dernier
envoi réussi. Ses décisions de refresh et de reprise sont testées sans store,
station ou attente réelle. L'horloge métier de REF-008 lui fournit les instants.
Le filtre d'ouverture et les calculateurs BAL/déclaratifs restent séparés.

SignalService conserve le mutex runtime, les générations, la file, le gate partagé,
la validation finale et les timeouts réels de transport. Les métriques restent
en temps réel. Les durées 250 ms → 2 s, le refresh désactivé par défaut et le
fencing des observations sont conservés. Une invalidation ne recrée aucune
observation et ne réinitialise pas la date du dernier envoi réussi.

Validation : bornes à la nanoseconde, reset/retry/refresh, suite signalisation et
reprises automatiques/générées, avec race detector et CGO=0.

## REF-007 — Composition et arrêt coordonnés

`internal/application` possède les services, le bus, la centrale et le store après
construction réussie. `cmd/dccd` garde configuration, logs, verrou d'instance,
signaux système et serveurs HTTP/diagnostics/admin. Les fixtures complètes peuvent
injecter centrale, horloge et authentification ; les fixtures partielles restent
indépendantes. Aucun démarrage matériel supplémentaire n'est ajouté.

Ordre : connexion centrale, configuration déclarée, feedback, contrôle, signaux.
Un échec de démarrage déclenche le même nettoyage idempotent. `Close` attend ce
nettoyage. Un nouveau cycle nécessite une nouvelle application.

Arrêt : readiness passe en arrêt, WebSocket explicitement fermés, lecteurs et
écrivains rejoints, hooks OFF terminés ; requêtes HTTP et admin drainées ; workers
annulés et attendus ; centrale puis SQLite fermées ; logs drainés en dernier.
Les workers contrôle et feedback possèdent des groupes de suivi dédiés. Le
consommateur unique des statuts et le gate prioritaire restent inchangés.

`shutdown.timeout` accepte une durée JSON strictement positive, par défaut `10s`
y compris avec une ancienne configuration. Ce budget global est partagé par les
serveurs, services et logs. À expiration, les requêtes sont annulées et l'arrêt
retourne une erreur explicite. Le nettoyage conserve la propriété des ressources
jusqu'à la fin effective des consommateurs ; il peut continuer après le budget.
Le processus peut alors être terminé par son gestionnaire de service. Aucun
acquittement physique de STOP n'est déduit de l'arrêt du processus. Augmenter aussi
le délai du gestionnaire de service si le budget configuré dépasse son délai.

Validation : cycles complets simulator avec WS connectés, OFF momentané terminé
avant fermeture, requête encore active à expiration, connexion interrompue,
échecs connexion/configuration/reload, fermeture répétée et compteurs de workers.

## REF-009 — Classification des erreurs HTTP

`api/error_mapping.go` regroupe le mapping commun et les overrides d'opération.
Le statut et le code ont des priorités indépendantes, conservées pour `errors.Is`,
les wraps et `errors.Join`. Les détails fixes des aiguillages et les politiques
distinctes d'occupation et de scénario simulator restent explicites.

Une capture antérieure à l'extraction fige 122 cas dans quatre contextes, soit
488 réponses complètes : statut, Content-Type et tous les champs du problème.
Elle inclut les conflits de priorité dans les deux ordres, erreurs inconnues,
wraps et erreurs simples d'authentification. Les tests d'authentification fixent
aussi les priorités spécifiques de login, refresh et bearer. Un login incorrect
et un compte désactivé gardent la même réponse publique.

Les erreurs inconnues restent masquées. Les opérations reconnues conservent leurs
détails publics historiques. Login/refresh gardent leur politique 401 ; le bearer
en panne de stockage garde son 503 générique. Aucun changement de contrat, de
permissions ou de spécification OpenAPI n'est introduit.

## REF-010 — Événements typés

Les 27 noms publiés utilisent des constantes communes. Tous les producteurs
précédemment fondés sur des maps utilisent désormais des DTO à tags explicites.
Les DTO existants de signalisation, occupation, leases et locomotives sont
réutilisés. [L'inventaire](EVENT_PAYLOADS.md) précise producteurs, consommateurs
et règles de présence, dont les variantes de `track.*`.

Validation : golden JSON sémantiques, vrais producteurs contre les schémas
publics, commandes/confirmations, nettoyage OFF et scénarios WS de séquence,
overflow et reconnexion. Aucun changement de bus, de version ou de schéma public.

## REF-025 — Plans métier indépendants de SQLite

`internal/domain` porte normalisation, cascade des signaux, protection des anciens
ancrages, fusion de présentation, appartenance des ressources et préconditions
de commandes. Le store reste responsable des lectures, transactions et écritures.
[Le contrat détaillé](DOMAIN_PERSISTENCE.md) précise les frontières et les règles
SQL conservées. Les aliases d'erreurs préservent les réponses publiques.

Validation : plans purs sans DB, équivalence validation/plan/import dans six cas
merge/replace, absence d'effets après rollback, régressions d'import et commandes,
concurrence sous race detector, suite store/transfer/contrats en CGO=0.

## REF-026 — Coordination hors du store

`internal/coordination` possède les guards indépendants de routing et de
configuration. Ils sont partagés explicitement à la composition, puis utilisés
aux mêmes frontières persistantes et matérielles. Les callbacks de transport
quittent le store ; la validation de binding y reste une lecture SQL simple.
[L'inventaire des producteurs](APPLICATION_COORDINATION.md) précise chaque entrée
et l'ordre des verrous. Aucun verrou global ni locator implicite n'est ajouté.

Validation : guards déplacés et rejoués, préemption par RouteService avec erreur
d'annulation distincte d'un timeout, partage du coordinateur en production,
suite services complète et scénarios HTTP/import/generated sous race detector,
puis contrôles ciblés CGO=0. Les contraintes atomiques SQL restent inchangées.

## REF-027 — Interfaces de persistance et unités de travail

Les consommateurs possèdent leurs interfaces étroites. Les facettes et opérations
atomiques sont décrites dans [le contrat de persistance](PERSISTENCE_INTERFACES.md).
Les valeurs et sentinelles partagées quittent l'adaptateur ; des aliases conservent
la compatibilité interne. Les fixtures ne gonflent pas les interfaces de production.

Services, API et Transfer n'importent plus SQLite ni le store concret. Le mapping
de contrainte de layout appartient à l'adaptateur. Les contrats HTTP, diagnostics,
transactions et politiques restrictives sont conservés.

## REF-028 — Sélection, erreurs et qualification de backend

Le sélecteur optionnel conserve SQLite par défaut et refuse les autres valeurs
avant toute ouverture/migration. Les erreurs immédiates et différées sont classées
dans l'adaptateur. La vérification des sauvegardes et les collecteurs SQLite sont
isolés, avec conservation du format et des métriques existants.

[Le contrat commun](PERSISTENCE_BACKENDS.md) s'exécute réellement sur SQLite avec
des connexions indépendantes, y compris les issues incertaines. Aucun backend
serveur n'est ajouté. Les tests de panne, de mode dégradé, de sélection et les
suites concernées passent sous race detector et CGO=0.

## REF-031 — Transfert hors ligne vers une installation vide

`dccd database transfer` réutilise les sauvegardes existantes sous verrou source
conservé. Les interfaces de records et l'adaptateur SQLite appliquent une copie
atomique, avec contrôle complet du contenu et des références. Le staging marqué
reste interdit au démarrage ; seule une destination vérifiée est publiée.

[La procédure](OFFLINE_DATABASE_TRANSFER.md) détaille les politiques validées :
historique et références conservés, sessions révoquées, runtime invalidé, refus
des obligations STOP/OFF et retour arrière restrictif. Les tests couvrent source
inchangée, dry run, cible vide, interruption, intégrité, credentials, reprise
simulator et sauvegarde/restauration. Aucun format public ou moteur supplémentaire.

## REF-022 — Garde des frontières réelles

[ADR-001](adr/001-phase-4-boundaries.md) et la [carte des imports](ARCHITECTURE_IMPORTS.md)
décrivent production, composition, maintenance, CLI, benchmark et fixtures.
Le contrôleur Go léger vérifie les imports interdits et les exceptions explicites,
y compris sous build tags non actifs. Ses tests couvrent violations simulées et
compositions autorisées. Le contrôle est intégré à `verify.yml`, sans nouveau
framework, accès réseau ou dépendance d'installation.
