# Observabilité

TrainPilot peut exposer des métriques Prometheus et les profils Go `pprof`.
Ces fonctions sont optionnelles et désactivées par défaut.

La signalisation ajoute `trainpilot_safety_dispatch_seconds` (histogramme) et
`trainpilot_safety_dispatch_over_budget_total` (compteur). Le label `operation`
est borné à `emergency_stop`, `track_power_off` ou `other`. Le délai mesure la
prise en charge serveur jusqu'à l'appel au pilote, sans la transmission ni
l'action physique. `signalling.safetyDispatchBudget` règle le seuil du compteur
(**`100ms` par défaut**). Un dépassement n'abandonne pas la commande de sécurité.

## Journaux et rotation

L’exemple d’exploitation utilise `logging.file: "/var/log/dccd/dccd.log"`.
Sans ce paramètre, le lancement direct conserve stdout/stderr. Les retours
capteurs restent optionnels (`diagnostics.logFeedback` ou `--log-feedback`).
Le fichier reçoit aussi ces retours lorsqu’ils sont activés.

### Format et corrélation des diagnostics

Depuis REF-032, les diagnostics utilisent un logger structuré injecté dans
les services. Le format texte reste le format par défaut. Le format JSON
produit un objet par ligne et conserve la rotation par SIGHUP.

```json
{
  "logging": {
    "file": "/var/log/dccd/dccd.log",
    "format": "json",
    "level": "info"
  }
}
```

- `format` accepte `text` et `json`.
- `level` accepte `debug`, `info`, `warn` et `error` (par défaut `info`).
  Le niveau s'applique également aux retours capteurs activés.
- Sans fichier, les diagnostics généraux vont sur stderr et les retours
  capteurs optionnels sur stdout.
- Les champs de corrélation contiennent `time` en UTC, `level`, `component`,
  `operation`, `phase`, `result`, `reason`, `duration_ms`, `version` et
  `commit`. Le serveur génère `operation_id` à l'entrée HTTP et le conserve
  jusqu'au résultat de la commande. Les observations asynchrones indiquent
  leur qualité et, si disponibles, les générations du driver, sans inventer
  une causalité avec une requête. Un résultat réussi du driver ne garantit
  pas une confirmation physique.
- Les corps, autorisations, identifiants fournis par en-tête, jetons, hashes,
  mots de passe et chaînes de connexion sont exclus. Les erreurs brutes sont
  remplacées par une raison de diagnostic sans contenu sensible.

Chaque sortie dispose d'une file de 512 lignes, chacune limitée à 16 Kio.
La production d'une ligne n'attend pas l'écriture du sink. Un sink lent
entraîne des pertes mesurées, sans bloquer STOP/OFF. En cas de retour du sink,
une ligne de synthèse indique les compteurs cumulés. La fermeture attend au
plus deux secondes par sortie et signale les pertes ou l'échec du drainage.
Les métriques `trainpilot_diagnostic_log_dropped_total` et
`trainpilot_diagnostic_log_write_errors_total` ont un label `sink` borné
(`server` ou `feedback`). Le journal d'audit persistant relève de REF-033.

La référence simulateur est reproductible avec
`go test -v ./internal/api -run TestEmergencyStopDiagnosticCorrelation`.
Le test vérifie l'ID commun de l'API, du contrôle et du driver, sans secrets.
La [capture du 30 décembre 2026](fixtures/observability/ref-032-simulator.jsonl)
est issue du test local avec les changements REF-032 sur la base de `a1ea3db`.
Le binaire de test indique `dev` et un commit inconnu.
`TestSaturatedDiagnosticLogDoesNotDelayEmergencyStop` vérifie le STOP et la
coupure de voie avec un sink bloqué.

L’installateur Linux pose `/etc/logrotate.d/dccd` et le helper
`/usr/local/libexec/dccd-reopen-logs`. Il préserve une politique existante.
La politique fournie effectue une rotation quotidienne, ou au-delà de 100 Mo
lors du prochain passage de logrotate. Elle garde **14 archives**, compresse
les anciennes et attend une rotation avant compression du fichier précédent.
Ce nombre représente des archives, pas une garantie de quatorze jours.
Adapter la fréquence de cron/logrotate et les seuils au volume réel ; le seuil
n’est pas une limite stricte de taille entre deux passages.

Installer le paquet `logrotate` de la distribution et vérifier son ordonnanceur
cron ou timer. TrainPilot ne l’active pas à la place de l’administrateur.
La rotation renomme le fichier puis demande SIGHUP, sans `copytruncate`.
Le service continue sans recharger sa configuration ni agir sur les trains.
Le helper utilise le gestionnaire choisi à l’installation (SysVinit, OpenRC ou
systemd), consigné dans `/etc/dccd/service-manager`. Ce fichier doit rester
propriété de root et non modifiable par `dccd`.

Après rotation, le fichier actif est créé en `0640`, propriétaire `dccd:dccd`.
Si la réouverture échoue, le serveur garde le descripteur précédent et y
consigne l’erreur. Corriger les permissions, puis relancer `reload` ; vérifier
le nouveau fichier avant compression ou suppression du précédent.

Contrôles opérateur :

```sh
sudo logrotate --debug /etc/logrotate.d/dccd
sudo logrotate --force /etc/logrotate.d/dccd
sudo tail -n 50 /var/log/dccd/dccd.log
```

Exécuter une rotation forcée uniquement pour la recette, pas comme tâche
récurrente. Pour une autre valeur de `logging.file`, adapter aussi la politique.
Sous macOS/lancement direct, l’opérateur gère le renommage et le SIGHUP.
Les règles de rotation suivent le [manuel logrotate](https://man7.org/linux/man-pages/man8/logrotate.8.html).

## Disponibilité et audit (REF-033)

`GET /healthz` conserve HTTP 200 et le corps `{"status":"ok"}` tant que
l'API répond. Il sert à la liveness du processus.

`GET /readyz` ne requiert pas d'authentification et expose uniquement
`{"status":"ready"}` (HTTP 200) ou `{"status":"unavailable"}` (HTTP 503).
Il vérifie :

- l'accès en lecture aux tables SQLite des utilisateurs, sessions et leases,
  puis une petite écriture validée dans une table dédiée `readiness_probe`,
  avec un budget global de 200 ms. Cette table contient au plus une ligne
  de 32 octets utiles et ne touche aucune donnée métier. Le probe attend
  un verrou SQLite pendant au plus 50 ms, puis restaure le délai précédent
  avant de rendre la connexion au pool ;
- la progression du monitor leases (budget maximal de 5 s ou trois périodes
  configurées), du worker de fraîcheur de l'occupation et du worker de
  signalisation lorsqu'il est configuré (5 s chacun) ;
- l'état de démarrage et d'arrêt du serveur.

Une centrale hors ligne, l'alimentation coupée ou une observation inconnue
n'empêchent pas à elles seules la gestion du réseau. Les contrats autorisés
`/api/v1/station/status`, `/api/v1/blocks` et leurs diagnostics représentent
l'état ferroviaire et l'autorité de commande. Il est donc possible d'avoir
un serveur prêt avec un réseau en état restrictif. L'arrêt de la readiness
n'est pas une demande de redémarrage ni une instruction de reprise de conduite.
Une base en lecture seule ou refusant l'écriture du probe produit HTTP 503.
Le probe réalise une écriture réelle à chaque appel et son échec ne provoque
aucune relance du serveur. Sa réussite vérifie cette petite écriture au moment
du contrôle. Le suivi de la capacité disque et de la croissance des tables
reste nécessaire pour les écritures futures.

L'audit persiste les résultats de login, rotation, révocation, échecs
d'authentification, administration locale, leases critiques, STOP/OFF,
aiguillages, itinéraires et imports dans `audit_events`. Les commandes de
signal conservent leurs traces de tentative et de résultat. L'acteur est
l'utilisateur ou la session connue, le système, un administrateur local
authentifié par les permissions Unix, ou `unknown`. Les résultats contiennent
les codes bornés, l'identifiant de corrélation interne quand disponible et
les cibles nécessaires. Les secrets, hashes, mots de passe et corps des
requêtes sont exclus.

Les échecs anonymes d'authentification sont regroupés par action
(`auth.authenticate`, `auth.login`, `auth.refresh`) sur des fenêtres d'une
minute. Le premier échec est enregistré immédiatement. Les suivants alimentent
un résumé avec le total, les raisons bornées et les dates de la fenêtre.
Le résumé est envoyé à l'expiration de la fenêtre ou à l'arrêt du serveur.
Les trois fenêtres et leurs compteurs ont une taille bornée. Aucun jeton,
nom de compte fourni ou adresse source ne sert de clé d'agrégation.
`trainpilot_audit_anonymous_aggregated_total` compte les tentatives regroupées.
Ce regroupement limite les écritures d'audit et laisse la limitation des
requêtes et des vérifications de mots de passe à REF-015.

Le tampon en mémoire du journal persistant est alimenté en parallèle ou après
la décision. Seuls les événements effectivement écrits sont durables. Un arrêt
brutal du processus peut perdre les événements encore en attente.
La file réservée aux événements identifiés, administratifs et de sécurité
contient au plus 256 événements. Les premiers échecs anonymes et leurs résumés
utilisent une file distincte de 16 événements, traitée après la file réservée.
Une saturation de celle-ci reste possible et est comptabilisée. Le worker accorde 100 ms à chaque
écriture SQLite. L'échec ou la saturation incrémentent
`trainpilot_audit_events_total{result="error"|"dropped"}` et produisent un
diagnostic structuré. Les résultats `queued` et `written` permettent de
suivre le traitement. Un STOP/OFF ne dépend d'aucune validation de l'audit.
Le résultat de commande reste celui effectivement établi. L'arrêt tente un
drainage borné de deux secondes. L'audit ne confond jamais un résultat
transmis avec une confirmation physique.

La rétention REF-023 est implémentée : **14 jours** d'audit, **7 jours** pour
les leases définitivement libérées et sessions révolues non référencées.
Elle remplace les 90 jours proposés en phase 2. Le serveur nettoie après
migration au démarrage puis à **01 h 00 locale**, par lots bornés, après
sauvegarde restaurée et vérifiée. Les sauvegardes pré-purge sont gardées
**7 jours**. Les obligations STOP/OFF et références nécessaires sont protégées.

`dccctl maintenance purge` fournit le diagnostic par défaut et `--apply`
pour une suppression explicite par administrateur. Les catégories et durées
peuvent être choisies pour l'invocation. Le rapport donne les comptages et les
volumes DB/WAL, tables/indexes et espace disponible. Le seuil de revue audit
reste **100 Mio**. Voir [configuration, métriques et procédure](RETENTION.md).
Les fichiers de logs restent gérés par logrotate.

## Métriques de fiabilité (REF-034)

Les métriques HTTP, WS, centrale, SQLite, occupation, signalisation et
benchmark existantes restent disponibles. Les nouveaux signaux complètent
les scénarios REF-014, REF-016, REF-017, REF-018a et REF-037.

| Métrique | Unité / signification |
| --- | --- |
| `trainpilot_control_stop_obligations{stage}` | Nombre de leases de la dernière lecture réussie : `pending` (expiration ou STOP à transmettre) et `grace_or_off` (délai de grâce/OFF à terminer). |
| `trainpilot_control_inventory_available` | 1 si la dernière lecture du monitor a réussi, 0 sinon. Les compteurs d'obligations restent à leur dernière valeur connue quand cette lecture échoue. |
| `trainpilot_control_storage_inhibited` | 1 pendant l'inhibition de conduite consécutive à une panne de persistance. |
| `trainpilot_safety_operations_total{operation,result}` | Résultats des STOP individuels, STOP d'urgence, coupures de voie, OFF momentanés et STOP liés à la perte de la base. |
| `trainpilot_safety_completion_seconds` | Histogramme, temps entre l'admission de la requête HTTP (avant authentification quand le contexte est disponible) ou le début de l'opération interne et le résultat serveur. Une tentative interne de STOP DB inclut le probe du cycle concerné. |
| `trainpilot_auth_operations_total{operation,result}` | Résultats agrégés login, authentification, rotation et logout. |
| `trainpilot_persistence_errors_total{engine,operation,result}` | Erreurs, timeouts et annulations du store, avec moteur `sqlite`. Les annulations ne prouvent pas une panne du fichier. |
| `trainpilot_turnout_commands_in_flight` | Commandes d'aiguillage et initialisations en cours, y compris les attentes du gate. |
| `trainpilot_feedback_last_observation_age_seconds{provider}` | Âge depuis la dernière observation acceptée par classe de fournisseur : `simulator`, `z21-rbus`, `dccex`, `other`; -1 si inconnue. La fraîcheur requise reste mesurée par `trainpilot_occupancy_source_stale`. |
| `trainpilot_station_last_seen_age_seconds` | Âge depuis la dernière réponse valide de la centrale, -1 si inconnue. |
| `trainpilot_track_power_state{state}` et `trainpilot_emergency_stop_active` | État serveur de l'alimentation (`on`, `off`, `unknown`) et interverrouillage d'arrêt d'urgence. |
| `trainpilot_worker_last_progress_age_seconds{worker}` / `trainpilot_worker_ready{worker}` | Âge depuis le dernier cycle et progression dans le budget de readiness, -1/0 si worker arrêté. |
| `trainpilot_management_ready` | Estimation issue des workers, du dernier inventaire et de l'absence d'échec connu du dernier probe HTTP. `/readyz` réalise le contrôle borné de lecture et d'écriture. |
| `trainpilot_build_info{version,commit}` | Valeur 1 avec les métadonnées du seul binaire actif. |

Le résultat serveur de `trainpilot_safety_completion_seconds` inclut les
attentes jusqu'au traitement de la commande. Le précédent histogramme
`trainpilot_safety_dispatch_seconds` et son compteur de dépassement continuent
de mesurer le serveur jusqu'à l'appel au driver. Ces mesures n'établissent
aucun arrêt physique. Tous les labels sont bornés par listes ou par les
métadonnées d'un binaire; aucune identité de session, locomotive, utilisateur,
requête ou canton n'est utilisée comme label.

La [capture simulateur REF-034](fixtures/observability/ref-034-simulator.txt)
provient des tests `SafetyInventoryAndAuthDiagnostics`,
`StorageContentionInhibitsBeforeEmergencyStop`,
`SaturatedDiagnosticLogDoesNotDelayEmergencyStop` et
`EmergencyStopDiagnosticCorrelation`. Elle documente un STOP HTTP,
un STOP/OFF avec sink bloqué et une tentative automatique après contention
SQLite, sans Loki. Le budget de tolérance de 2 s est exercé avec une horloge
factice; les durées capturées mesurent les opérations serveur de test.

## Collecte optionnelle des diagnostics (REF-035)

Le serveur continue à produire ses journaux JSON localement. Le profil
Docker Compose supplémentaire `monitoring/logs.compose.yml` ajoute Fluent
Bit et Loki à la stack de monitoring existante. Il provisionne la source
Loki `trainpilot-loki` dans Grafana. Les services de collecte ne sont pas
requis pour démarrer dccd.

### Démonstration isolée

Construire le serveur et exécuter la recette sur une machine disposant de
Docker Compose. Le script démarre un simulateur, une base et un socket
privés. Il lance les services de collecte et Grafana dans un projet
temporaire, puis retire leurs volumes de démonstration.

```sh
go build -o /tmp/trainpilot-log-demo-dccd ./cmd/dccd
ruby scripts/check-log-collection.rb --dccd /tmp/trainpilot-log-demo-dccd
```

Cette recette vérifie les six phases corrélées d'un STOP via l'API Grafana,
les quatre labels, l'accès authentifié, la rotation SIGHUP, le STOP/OFF et
la readiness pendant l'arrêt de Loki et du collecteur, puis la reprise.
Elle réduit le tampon à 4 Mio, injecte des diagnostics synthétiques et
exerce la saturation. Elle est incluse dans le job snapshot de la CI.
Les outils de recette utilisent Ruby et sa bibliothèque standard sur la
machine de validation, avec Docker Compose. Les binaires dccd distribués
et leur installateur shell fonctionnent sans Python ni Ruby.

### Activation sur une installation

- Configurer `logging.format: "json"` et un `logging.file` dans un
  répertoire exclusivement réservé aux diagnostics dccd. Sous systemd,
  conserver le fichier et la rotation décrits ci-dessus. Pour collecter
  stdout/stderr hors systemd (y compris macOS), lancer dccd sans
  `logging.file` avec une redirection vers un fichier dédié, par exemple
  `dccd serve --config config.json >> "$TRAINPILOT_LOG_DIR/dccd.log" 2>&1`.
  Le superviseur doit alors gérer la rotation et la réouverture de la
  redirection. Sous systemd, préférer le fichier natif avec SIGHUP.
- Donner au collecteur un accès en lecture au répertoire (fichiers 0640)
  et réserver l'écriture à dccd et au gestionnaire de rotation.
  Les volumes d'état et de Loki contiennent des diagnostics et doivent
  bénéficier de la même protection. Adapter les UID/GID si nécessaire.
- Définir `TRAINPILOT_LOG_DIR` sur ce répertoire absolu,
  `TRAINPILOT_INSTANCE` sur un nom stable et unique par instance
  (caractères alphanumériques, tirets et points), et
  `TRAINPILOT_GRAFANA_PASSWORD` via un environnement protégé.
  Utiliser un mot de passe unique. Sur un volume Grafana existant,
  le mot de passe d'administration existant reste applicable.

```sh
docker compose -f monitoring/docker-compose.yml -f monitoring/logs.compose.yml up -d
```

Grafana et Prometheus sont accessibles sur loopback. Loki et Fluent Bit
restent sur le réseau interne Compose. Pour un déploiement distant,
prévoir un réseau privé, un proxy TLS authentifié et des comptes Grafana
réservés aux administrateurs. Loki mono-instance utilise un stockage local
sans authentification propre et doit rester inaccessible aux clients directs.
Le profil de production doit dimensionner le stockage, les sauvegardes et
la supervision selon le débit réel. La configuration d'exemple n'active
aucune collecte sur une installation existante.

### Recherche et comportement en dégradation

Dans Grafana Explore, sélectionner TrainPilot Loki et exécuter
`{service="trainpilot",instance="simulator"} | json | operation="emergency_stop"`.
Copier un `operation_id` et rechercher ses phases avec
`{service="trainpilot"} | json | operation_id="<ID>"`.
Pour une panne de base, filtrer `component="control"` ou `component="store"`
et examiner les résultats et raisons. Les seuls labels indexés sont
`service`, `instance`, `level` et `component`. Les valeurs inconnues
de niveau/composant sont regroupées sous `other`. Le champ `time` UTC
conserve l'heure d'émission, l'horodatage Loki représente la lecture par
Fluent Bit. Les lignes non structurées sont ignorées.

Fluent Bit conserve les offsets de lecture et les chunks en attente dans
un volume persistant. La file de livraison à Loki est limitée par défaut
à 64 Mio (`TRAINPILOT_LOG_BUFFER_LIMIT`). Lorsque cette limite est dépassée,
les chunks les plus anciens sont évincés. La rotation de fichier garde
également l'ancien inode sous surveillance pendant 10 s. Une absence
prolongée du collecteur, la suppression d'archives ou une saturation
peuvent perdre des diagnostics. Surveiller les erreurs du collecteur,
l'espace libre, les compteurs de pertes du serveur et les échecs de
livraison. En cas d'incident, conserver les journaux locaux utiles avant
rotation.

Loki conserve les diagnostics pendant 7 jours avec le compactor TSDB
et un index sur 24 h. Cette durée est une politique d'exemple indépendante
de l'audit SQLite. La limite du tampon concerne la file de sortie et la
rétention Loki concerne l'âge des données. Dimensionner et surveiller
séparément les volumes et l'espace utilisé par les fichiers locaux.
Les commandes STOP/OFF et la disponibilité de dccd restent indépendantes
des services de collecte.

Références : [Fluent Bit Tail](https://docs.fluentbit.io/manual/data-pipeline/inputs/tail),
[gestion du tampon](https://docs.fluentbit.io/manual/administration/backpressure),
[sortie Loki](https://docs.fluentbit.io/manual/data-pipeline/outputs/loki)
et [rétention Loki](https://grafana.com/docs/loki/latest/operations/storage/retention/).

## Tableau d'exploitation et alertes (REF-036)

Le tableau **TrainPilot / Operations** est provisionné avec les quatre
tableaux existants. Sélectionner l'instance Prometheus à surveiller. Les
panneaux utilisent exclusivement Prometheus. Le lien Logs ouvre Explore
sur la source Loki facultative et permet de corréler les opérations par
`operation_id` lorsque la collecte est configurée. Le sélecteur d'instance
Loki est le nom stable configuré du collecteur.

Les panneaux d'état présentent la connectivité au point de mesure,
l'estimation de readiness, la centrale, l'alimentation, l'arrêt d'urgence,
la base, les obligations STOP et les versions. Les autres panneaux
présentent les erreurs, la fraîcheur, la latence et la progression des workers.
Vérifier `/healthz` et `/readyz` sur l'API pour confirmer les probes.
Une série absente représente un état inconnu. Une série de compteur à zéro
signifie qu'aucun résultat de ce type n'a été compté. Une absence de requêtes
ne permet pas de calculer une latence. Pour les obligations STOP, contrôler
la disponibilité du dernier inventaire avant d'interpréter le nombre.

Le profil Compose exige un mot de passe administrateur fourni par
`TRAINPILOT_GRAFANA_PASSWORD`, désactive l'accès anonyme et l'inscription
libre. Pour une instance Grafana existante, réserver l'organisation et
les comptes qui accèdent à ces diagnostics aux administrateurs autorisés.
Vérifier la liste des utilisateurs et les intégrations d'authentification.

### Règles et modes d'exploitation

Les seuils du fichier `trainpilot-operations-alerting-rules.yml` sont des
valeurs initiales pour l'exploitation. Le groupe suit l'intervalle
d'évaluation Prometheus (2 s dans l'exemple générique, 15 s dans la stack
de monitoring). Adapter ces intervalles aux délais de détection souhaités.
Le serveur applique son propre budget de distribution STOP/OFF configuré
par `signalling.safetyDispatchBudget` (100 ms par défaut). Le compteur
de dépassement reste disponible même lorsqu'une commande réussit.

Pour une centrale volontairement hors ligne ou des capteurs indisponibles
pendant une préparation du layout, positionner respectivement les labels
de cible Prometheus `station_expected: "false"` ou
`occupancy_expected: "false"` sur cette instance (valeur par défaut vraie).
Les panneaux continuent à montrer l'état réel. Rétablir ces labels après
la maintenance et vérifier les observations avant toute reprise.
Si Alertmanager est utilisé, une maintenance ponctuelle peut utiliser un
silence limité à l'instance et à l'alerte attendue, avec une date de fin.
Une coupure d'alimentation volontaire ou un arrêt d'urgence réussi ne
déclenche pas à lui seul ces alertes. Les obligations STOP, les erreurs de
sécurité et de base restent surveillées pendant ces modes.

### Procédures de diagnostic

| Alerte | Condition et gravité | Vérifications et preuve attendue |
| --- | --- | --- |
| TrainPilotUnavailable | Warning, scrape de l'instance en échec pendant 30 s. | Vérifier le processus, le réseau et le listener diagnostics. Confirmer le retour de `up` à 1 et vérifier `/healthz` puis `/readyz`. La règle appartient au fichier d'exploitation. |
| TrainPilotAuditLoss | Critical, augmentation sur 5 min des événements d'audit `error` ou `dropped`. | Examiner `trainpilot_audit_events_total`, la contention SQLite, les permissions et l'espace disque. Les tentatives anonymes regroupées sont suivies par `trainpilot_audit_anonymous_aggregated_total`. Vérifier une reprise des écritures et l'absence de nouvelles pertes pendant 5 min. Les événements déjà perdus nécessitent une investigation à partir des autres preuves disponibles. |
| TrainPilotAuditVolume | Warning, table audit connue au moins égale à 100 Mio pendant 10 min. | Examiner le rapport de maintenance, les durées, le débit d'audit et la place disponible. Le seuil exclut les indexes ; les détails figurent dans l'inventaire. Confirmer la purge et la sauvegarde avant toute réduction de rétention. |
| TrainPilotStorageLow | Warning, espace libre connu inférieur à 100 Mio pendant 1 min. | Contrôler le volume de la base, WAL, logs et sauvegardes. Une sauvegarde impossible empêche la purge ; libérer de l'espace sans supprimer la seule copie de récupération. Vérifier ensuite readiness et reprise de maintenance. |
| TrainPilotMaintenanceFailed | Warning, erreur, timeout ou issue incertaine de maintenance dans l'heure. | Examiner le rapport partiel, permissions, sauvegarde et contention. Contrôler l'intégrité avant de relancer ; seuls les comptages confirmés font foi. |
| TrainPilotStationUnavailable | Warning, centrale attendue sans état online pendant 30 s. | Examiner `trainpilot_station_state`, âge de dernière réponse, alimentation et connexion réseau du driver. Explorer les logs `{service="trainpilot",component="station"}`. Vérifier une transition online et des réponses valides. Une reconnexion seule ne valide pas l'état ferroviaire. |
| TrainPilotSafetyOperationFailed | Critical, augmentation sur 5 min des STOP/OFF en échec (hors refus de permission). | Examiner `trainpilot_safety_operations_total`, obligations en attente et les raisons de commande. Rechercher la trace serveur et driver par `operation_id`. Appliquer la procédure d'arrêt locale si nécessaire. Vérifier la transmission réussie, les obligations résolues et l'état physique avec l'opérateur. |
| TrainPilotStopBudgetExceeded | Warning, au moins un dépassement du budget de dispatch sur 5 min. | Consulter `trainpilot_safety_dispatch_over_budget_total` et les histogrammes dispatch/completion. Vérifier contention, progression des workers et latence driver. Comparer les phases corrélées. Confirmer l'absence de nouveaux dépassements pendant le délai d'observation et l'état de sécurité effectif. |
| TrainPilotDatabaseUnavailable | Critical, inventaire indisponible ou conduite inhibée pendant 10 s. | Examiner `trainpilot_control_inventory_available`, `trainpilot_control_storage_inhibited`, erreurs de persistance et espace disque. Vérifier la contention SQLite, les logs store/control et `GET /readyz`. Attendre la réconciliation (inventaire à 1, inhibition à 0), puis contrôler les obligations STOP et les données de sécurité. |
| TrainPilotRequiredOccupancyStale | Warning, source obligatoire attendue manquante, indisponible ou périmée pendant 30 s. | Vérifier `trainpilot_occupancy_source_stale{required="true"}`, l'âge des observations, la centrale et les mappings. Identifier la source via les diagnostics autorisés. Confirmer des observations nouvelles, cohérentes et le retour du compteur à 0. |
| TrainPilotObservabilityMissing | Warning, cible joignable sans au moins une des jauges requises pendant 30 s. | Contrôler version, endpoint `/metrics`, diagnostics activés et progression des workers. Vérifier que les jauges inventaire, centrale, occupation et readiness sont présentes. Si la collecte entière échoue, TrainPilotUnavailable signale la perte de scrape au bout de 30 s. |

Les alertes sont des outils de diagnostic. Leur résolution ne constitue
pas une autorisation de remise en mouvement. L'opérateur doit valider
les conditions ferroviaires et les interverrouillages.

Les tests de règles `promtool test rules trainpilot-operations-rules.test.yml`
dans `deploy/monitoring/prometheus` couvrent le déclenchement, la résolution,
l'absence de trafic et de données et les modes de maintenance. La recette
simulateur [REF-036](fixtures/observability/ref-036-simulator.txt) capture les
indicateurs de STOP en échec, défaut SQLite, reprise, centrale hors ligne
et source d'occupation périmée. Le budget de dispatch est testé avec
des durées injectées. La CI archive les résultats du benchmark smoke
et la recette des règles, ainsi que la vérification Grafana et la
démonstration Loki. La recette de collecte de REF-035 vérifie aussi
les traces corrélées accessibles via Grafana.
L'artefact `observability-baseline` contient le commit, les versions des
outils et les paramètres de démonstration dans `manifest.txt`, les résultats
de règles et de provisioning, les scénarios de panne et les six phases
JSON d'un STOP retrouvées via Grafana. L'artefact
`benchmark-smoke-baseline` conserve les trois rapports, la configuration
du simulateur, ses diagnostics et une capture Prometheus. Ces artefacts
sont conservés pendant 90 jours et sont rattachés au commit du run GitHub.

## Configuration

```json
{
  "diagnostics": {
    "enabled": false,
    "listen": "127.0.0.1:6060",
    "metrics": true,
    "pprof": false,
    "logFeedback": false
  }
}
```

`enabled` démarre le listener de diagnostic. Sa valeur par défaut est `false`.
`listen` vaut `127.0.0.1:6060` par défaut. Il doit différer de `http.listen`.
`metrics` active `/metrics`. Sa valeur par défaut est `true`.
`pprof` active `/debug/pprof/`. Sa valeur par défaut est `false`.

Le listener de diagnostic utilise son propre serveur et son propre mux HTTP.
Il ne modifie pas le contrat de l'API publique.

## Logs de feedback sur STDOUT

`diagnostics.logFeedback` active les logs des événements de feedback reçus de la
centrale, dont les entrées R-BUS de la z21. Cette option vaut `false` par défaut.
Elle fonctionne même si `diagnostics.enabled` vaut `false`.

On peut aussi l'activer au démarrage :

```bash
dccd serve --config config.json --log-feedback
```

Le flag prime sur le fichier JSON. `--log-feedback=false` désactive ces logs.
Chaque ligne sur STDOUT contient l'horodatage, la source, le type, l'adresse,
l'état `active` et le résultat : `mapped`, `unmapped`, `mapping_error` ou
`update_error`. Le bloc associé et l'erreur sont ajoutés lorsqu'ils existent.
Les lignes ajoutent `generation` et `power_generation` pour identifier la
synchronisation réseau et puissance de l'observation.
Les capteurs sans mapping sont donc visibles. Les logs de fonctionnement
existants restent sur STDERR.

Pour les entrées R-BUS, seuls les changements d'état sont affichés, par adresse.
Chaque changement affiche aussi `occupied_addresses`, la liste complète des
adresses R-BUS occupées connues, triée par ordre croissant, avec ou sans mapping.
La liste vaut `[]` quand toutes les adresses sont libres.
L'état initial pour les logs est `free` (`active=false`) : une première réception
`free` reste silencieuse, une première réception `occupied` est affichée.
Les répétitions du même état sont ignorées dans les logs, même sans mapping.
Cet historique repart de `free` au redémarrage du serveur. Le traitement des
observations et l'état d'occupation de sécurité restent indépendants de ce filtre.

Une trame rejetée lors d'une resynchronisation produit une seule ligne
`station.feedback.discarded`, avec `result=resynchronizing`. Elle précise
`received_generation`, `current_generation`, `received_power_generation`,
`current_power_generation`, `available` et `input_count`. Ce rejet attendu ne
produit pas d'erreur `update_error` et ne modifie pas le cache des adresses
occupées. Les métriques de feedback le classent sous `result=stale_generation`.
Ces traces utilisent la même option `logFeedback`, désactivée par défaut.

Le pilote z21 accepte immédiatement une réponse système complète et fraîche,
même si la réponse secondaire X manque. Une réponse X seule maintient le
transport, mais laisse la puissance inconnue jusqu'à réception de l'état système.
L'absence des deux réponses invalide toujours l'occupation dès `degraded`.
Les réponses provenant d'une ancienne génération réseau/puissance restent rejetées.

## Sécurité

Les endpoints de diagnostic ne demandent pas d'authentification applicative.
Le bind par défaut est donc limité à l'interface loopback.

Ne pas utiliser une adresse publique sans pare-feu ou tunnel sécurisé.
Les profils `pprof` peuvent contenir des données présentes dans la mémoire du
processus. Leur activation doit rester temporaire et contrôlée.

Aucun endpoint de diagnostic n'est enregistré sur le listener de l'API.
Aucun ID de locomotive, utilisateur, session, route ou lease n'est utilisé
comme label Prometheus. Les tokens et le texte SQL ne sont jamais des labels.

## Métriques

Les métriques runtime et processus standard sont exposées sous les préfixes
`go_*` et `process_*`. Certaines métriques processus, comme les descripteurs de
fichiers, dépendent de la plateforme.

### HTTP

- `trainpilot_http_requests_total`
- `trainpilot_http_requests_in_flight`
- `trainpilot_http_request_duration_seconds`
- `trainpilot_http_request_size_bytes`
- `trainpilot_http_response_size_bytes`

Les labels HTTP sont la méthode, la route templatisée et la classe de statut.
Une valeur telle que `/api/v1/locomotives/{id}` est utilisée à la place de
l'URL réelle.

### WebSocket

- `trainpilot_websocket_connections`
- `trainpilot_websocket_connections_total`
- `trainpilot_websocket_events_total`
- `trainpilot_websocket_events_dropped_total`
- `trainpilot_websocket_queue_overflows_total`
- `trainpilot_websocket_snapshot_requests_total`
- `trainpilot_websocket_snapshot_generation_duration_seconds`
- `trainpilot_websocket_snapshot_size_bytes`

Un overflow évince le plus ancien événement en attente et conserve le plus
récent. La connexion reste ouverte afin que le client détecte le trou de
séquence et demande une resynchronisation complète.
Le serveur ne maintient pas d'identité de connexion durable. Une reconnexion ne
peut donc pas être distinguée sûrement d'une nouvelle connexion. Le compteur
`trainpilot_websocket_connections_total` fournit le nombre total accepté.

### Feedback

- `trainpilot_feedback_events_total`
- `trainpilot_feedback_processing_duration_seconds`
- `trainpilot_feedback_mapping_errors_total`
- `trainpilot_feedback_occupancy_updates_total`

Les providers sont normalisés vers `simulator`, `z21-rbus`, `dccex` ou `other`.
Les adresses des capteurs ne sont jamais des labels.

### Contrôle, itinéraires et accessoires

- `trainpilot_control_leases_active`
- `trainpilot_control_lease_operations_total`
- `trainpilot_control_commands_total`
- `trainpilot_control_lease_stop_duration_seconds`
- `trainpilot_control_safety_stops_total`
- `trainpilot_route_operations_total`
- `trainpilot_turnout_commands_total`
- `trainpilot_turnout_confirmations_total`
- `trainpilot_turnout_command_duration_seconds`
- `trainpilot_turnout_command_phase_duration_seconds`
- `trainpilot_turnout_confirmation_detail_duration_seconds`

Les résultats possibles sont bornés. Ils distinguent notamment les succès,
refus, conflits, timeouts et erreurs.
Les histogrammes de durée détaillent l'attente de confirmation et son
traitement. Leurs labels sont bornés et n'exposent aucun identifiant d'aiguille.

### Centrale

- `trainpilot_station_state`
- `trainpilot_station_state_changes_total`
- `trainpilot_station_reconnections_total`
- `trainpilot_station_commands_total`
- `trainpilot_station_command_duration_seconds`

`trainpilot_station_state` est un gauge one-hot pour `online`, `degraded`,
`offline` et `unknown`. Les commandes sont observées sans ajout de retry.

### SQLite

- `trainpilot_store_operations_total`
- `trainpilot_store_operation_duration_seconds`
- `trainpilot_store_transactions_total`
- `trainpilot_sqlite_file_size_bytes`
- `trainpilot_sqlite_connections_in_use`
- `trainpilot_sqlite_wait_count_total`
- `trainpilot_sqlite_wait_duration_seconds_total`

Les opérations sont identifiées par un nom logique borné. La taille du fichier
principal et du WAL est lue au moment du scrape. Aucun contenu SQL n'est exposé.

## Vérification avec curl

Activer les diagnostics puis démarrer le serveur :

```bash
go run ./cmd/dccd serve --config config.json
curl --fail http://127.0.0.1:6060/metrics
```

Les URLs suivantes doivent rester absentes du port public :

```bash
curl -i http://127.0.0.1:8080/metrics
curl -i http://127.0.0.1:8080/debug/pprof/
```

## Scrape Prometheus

Prometheus doit idéalement tourner sur une autre machine que le serveur mesuré.

```yaml
scrape_configs:
  - job_name: trainpilot
    scrape_interval: 5s
    static_configs:
      - targets: ["trainpilot-host:6060"]
```

Si Prometheus est distant, configurer explicitement `diagnostics.listen` et
protéger le port par le réseau. Ne pas exposer ce port sur Internet.

## Captures pprof

Activer temporairement `diagnostics.pprof`, puis utiliser :

```bash
curl --fail --output heap.pb.gz http://127.0.0.1:6060/debug/pprof/heap
go tool pprof heap.pb.gz

curl --fail --output cpu.pb.gz 'http://127.0.0.1:6060/debug/pprof/profile?seconds=30'
go tool pprof cpu.pb.gz

curl --fail --output trace.out 'http://127.0.0.1:6060/debug/pprof/trace?seconds=5'
go tool trace trace.out
```

Désactiver `pprof` après la capture.

Pour la collecte externe et les dashboards Grafana de benchmark, voir
`docs/BENCHMARK-MONITORING.md`.

`trainpilot-bench` possède un registre distinct. Il reste désactivé par défaut
et n'est exposé que lorsque `--metrics-listen` est fourni au générateur.

## Automatisation des signaux (AUTO-005)

Le journal `GET /api/v1/signals/{id}/journal` est protégé par la permission
`view`. Il conserve les 128 dernières entrées par signal en mémoire, avec les
occupations, itinéraires, raisons, aspects logiques/codes DCC et générations.
Une entrée `context` peut documenter une coupure DCC alors que l'aspect était
déjà au STOP, sans dupliquer l'événement WebSocket.

Les métriques privées `trainpilot_signal_commands_total{kind,result}` et
`trainpilot_signal_command_duration_seconds{kind,result}` distinguent les
commandes normales, reprises, répétitions, erreurs et préemptions. Les jauges
`trainpilot_signal_states{state}` comptent les états `unsynchronized`,
`command_unknown` et `report_unknown`. Elles n'indiquent pas la couleur physique.
Les appels réels au transport sont aussi comptés comme opération
`extended_accessory` dans les métriques de centrale existantes.

Aucun identifiant de signal/itinéraire ni message de transport ne sert de label.
Voir [le lot D](SIGNALLING_LOT_D.md) et [les scénarios](SIGNALLING_SCENARIOS.md)
pour les limites de rétention et la validation.

## DCC-EX declared turnout preparation

`declared_turnout_prepare` is a bounded station-command operation, with the
existing outcome counters and latency histogram. IDs and addresses are never
labels. Optional feedback logs record changed per-output preparation failures
and recovery. `dccctl turnouts --diagnostics` reads cached progress and stable
reason codes without hardware queries; see [the guide](DCCEX_DECLARED_TURNOUTS.md#diagnostics-and-operation-008).
