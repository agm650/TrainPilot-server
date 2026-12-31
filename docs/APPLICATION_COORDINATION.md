# Coordination applicative — REF-026

`internal/coordination.Coordinator` ne connaît ni SQLite ni les pilotes.
La composition crée une autorité commune à Railway, Occupancy, Signal, Route et
Transfer. Les fixtures partielles peuvent créer un domaine indépendant, puis
injecter explicitement le coordinateur partagé avant de démarrer leurs workers.
Il n'existe aucun registre global associant implicitement une DB à des services.

Deux domaines restent distincts :

- routing : read lease annulable pour la validation finale et l'envoi d'une
  ouverture ; les mutations de routes et du runtime aiguillage la préemptent ;
- configuration : read lease annulable pour les opérations natives DCC-EX ;
  l'import réel la préempte, les observations runtime et dry runs la conservent.

Ordre conservé : configuration puis routing pour les imports réels. Un writer
annonce son attente et annule les lecteurs avant de prendre son RWMutex. Routing
garde son RLock bloquant ; configuration garde son TryRLock et son ticker de 1 ms.
Les erreurs d'admission et releases idempotentes restent identiques à REF-003.

| Producteur | Mutation ou lecture concernée | Protection applicative |
|---|---|---|
| RouteService / API routes | ReserveRouteWithAdmission, ActivateRouteWithAdmission, ReleaseRoute | MutateRouting, avant le guard d'occupation de l'admission |
| Railway / commande normale | SetTurnoutDesiredPosition, PrepareDCCEXTurnoutCommand | MutateRouting, seulement autour de la préparation persistante |
| Railway / confirmation ou échec | SetTurnoutCommandResult | MutateRouting, sans attente matérielle |
| Railway / feedback, reconnexion | SetTurnoutObservation | MutateRouting, sans prendre le domaine configuration |
| Railway / initialisation | BeginTurnoutInitialization et résultat final | MutateRouting aux frontières persistantes existantes |
| Railway / métadonnées natives | Validation de binding, préparation et confirmation | WithTurnoutConfiguration ; la validation SQL finit avant l'E/S |
| Railway / dispatch déclaré | Relecture de définition et commande | WithTurnoutConfiguration |
| Signal / snapshot de calcul | SignalRoutingSnapshot | ReadRouting, transaction SQL terminée au retour |
| Signal / ouverture finale | Snapshot frais puis callback d'envoi | WithRouting ; transaction terminée avant l'envoi |
| Transfer / API import réel | ImportLayoutVersion | MutateLayout(false), configuration puis routing |
| Transfer / validation et préparation | PlanLayoutImport | MutateLayout(true), routing seulement |
| Maintenance hors ligne | Migrations, seed, restauration, futur transfert complet | Verrou exclusif d'instance ; aucun worker ou pilote actif |

Le store contient uniquement les lectures, décisions pures déléguées et écritures
atomiques. Il n'expose plus de callback pour envelopper une commande matérielle.
La validation courante d'un binding est une lecture sans callback. Les callbacks
d'admission de route ne couvrent que le guard d'occupation, l'update conditionnel
et sa publication ; ils ne couvrent aucune commande de centrale.

Les helpers historiques SetTurnoutState/SetTurnoutReportedPosition sont employés
par les fixtures SQLite. Les producteurs runtime utilisent SetTurnoutObservation
et les services ci-dessus. Une mutation directe de l'adaptateur SQL ne constitue
pas une entrée applicative autorisée pendant l'exploitation. Les interfaces de
REF-027 et la garde de dépendances de REF-022 matérialisent cette frontière.

Les commandes restrictives, STOP et OFF ne prennent pas le lease routing. Le gate
prioritaire partagé et les vérifications atomiques SQLite restent inchangés.
Un coordinateur ne rend pas deux instances sûres sur une même centrale réelle,
même si leurs bases sont différentes. Aucun mécanisme HA ou distribué n'est ajouté.

Les tests de guards sont déplacés vers ce package. Des fixtures SQLite explicites
vérifient préemption de layout, provenance native, indépendance du runtime et
rollback de dry run. Le test de libération par RouteService exige une annulation
effective de l'ouverture, sans attendre son timeout de transport. Les suites
services, API/import et campagnes générées sont rejouées sous race detector.
