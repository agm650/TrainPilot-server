# Politique de compatibilité des API

TrainPilot versionne séparément le serveur, l'API HTTP et le protocole
d'événements. Les versions courantes sont exposées par
`GET /api/v1/system/info` :

- `serverVersion` identifie le binaire ;
- `apiVersion` et `minimumClientApiVersion` décrivent le contrat HTTP ;
- `eventApiVersion` et `minimumClientEventApiVersion` décrivent le contrat
  WebSocket.

Les versions HTTP et événements suivent `MAJEUR.MINEUR.CORRECTIF` :

- un correctif précise ou corrige le comportement sans modifier un message
  valide ;
- une version mineure peut ajouter des endpoints, champs optionnels, types
  d'événements ou codes d'erreur ;
- une version majeure est nécessaire pour retirer ou renommer un élément,
  changer son type ou modifier une sémantique existante de manière
  incompatible.

Le préfixe `/api/v1` représente la version majeure HTTP. Une rupture HTTP
nécessitera donc un nouveau préfixe, une période de coexistence documentée ou
un mécanisme de migration explicite.

## Versions courantes de la préparation 2.0.0

| Élément | Version |
| --- | --- |
| Application | Injectée à la construction ; `dev` hors release |
| HTTP | 1.36.0 ; minimum client 1.0.0 |
| Événements | 1.26.0 ; minimum client 1.3.0 |
| Archive de circuit | 16 ; formats 1 à 15 lisibles |
| Matériel roulant | 7 |
| Schéma SQLite (`user_version`) | 2 |
| Scénarios du simulateur | 2 ; format 1 lisible |
| Archive de sauvegarde d'installation | 1 |
| Rapport de benchmark | 3 ; format 2 lisible |
| Profils, fixtures, fichiers d'authentification et métadonnées de benchmark | 1 |
| Comparaisons et analyses soak de benchmark | 1 |

Les sources de vérité sont `internal/api/handlers_auth.go`, les contrats dans
`api/`, `internal/transfer/archive.go`, `internal/store/migrations.go`,
`internal/station/simulator/scenario/scenario.go`, `internal/backup/backup.go`
et les constantes de schéma dans `internal/benchmark/`. Les quatre exécutables
partagent `internal/buildinfo` ; la cible de livraison **2.0.0** n'est pas
une version publiée ni une version d'API.

Les sections de livraison ci-dessous conservent leurs versions historiques.

## Négociation côté client

Avant d'ouvrir une session, un client lit `/api/v1/system/info`. Il doit
refuser proprement la connexion si la version majeure est inconnue ou si la
version de contrat qu'il implémente est antérieure au minimum annoncé par le
serveur. Il doit appliquer la même règle séparément au protocole d'événements.

Un client compatible avec une version mineure doit :

- ignorer les champs JSON inconnus ;
- accepter de nouveaux types ou codes en les présentant comme inconnus plutôt
  que comme un succès ;
- conserver un traitement de repli fondé sur `category` et le statut HTTP ;
- ne jamais supposer qu'une capacité matérielle est présente sans lire
  `station` dans les informations système ou le snapshot.

## Erreurs

Une réponse d'erreur publique utilise le schéma `Problem` et contient au
minimum `status` et `category`, avec un `code` stable lorsqu'une condition doit
être distinguée par le client. Les catégories sont
`authentication`, `authorization`, `validation`, `not_found`, `conflict`,
`safety`, `station_unavailable` et `internal`.

Un code existant ne change pas de sens dans une même version majeure. De
nouveaux codes peuvent être ajoutés dans une version mineure. Les détails
d'une erreur interne ne sont jamais contractuels et ne doivent pas être
affichés comme une instruction opérateur.

## Événements et resynchronisation

La séquence WebSocket est monotone pendant la vie du processus serveur, mais
n'est pas persistée entre deux démarrages. Après connexion, reconnexion ou trou
de séquence, le client prend `system.snapshot` comme nouvelle base et ignore
les événements dont la séquence est inférieure ou égale à celle du snapshot.
Il envoie `client.snapshot_request` lorsqu'il détecte une perte. Le serveur ne
garantit actuellement aucun replay. Il filtre aussi les séquences anciennes ou
dupliquées. Si la file de 64 événements d'une connexion déborde, le plus ancien
événement en attente est remplacé par le plus récent. Le trou de séquence permet
alors au client de demander un snapshot complet sur la même connexion. Une
écriture dépassant 5 secondes ferme toujours le WebSocket ; le client doit se
reconnecter et repartir du snapshot complet.

Les ajouts de champs optionnels et de nouveaux événements sont compatibles en
version mineure. Toute suppression, modification de type, réutilisation d'un
nom avec une autre sémantique ou changement des règles de séquence impose une
version majeure du protocole d'événements et une stratégie de migration.

## Dépréciation et migration

Une dépréciation doit être annoncée dans OpenAPI ou AsyncAPI et dans le
changelog. Sauf correction de sécurité imposant une action immédiate, un
élément déprécié reste disponible pendant au moins une version mineure. Sa
suppression s'accompagne d'une version majeure, de la correspondance ancien →
nouveau et d'une procédure de migration testable.

Les contrats `api/openapi.yaml` et `api/asyncapi.yaml`, les tests d'intégration
et l'inventaire de `dcc-api-conformance --list-endpoints` constituent ensemble
la référence vérifiable de compatibilité.

Le contrôle automatisé de phase 3, sa référence approuvée pour l'application
1.2.0 et sa couverture sont décrits dans
[CONTRACT_VALIDATION.md](CONTRACT_VALIDATION.md).

## Migration des aiguillages en API HTTP 1.5 et événements 1.7

Le modèle canonique ajoute `kind`, `endpoints`, `positions`,
`desiredPosition`, `reportedPosition` et `pending`.

Pour un aiguillage simple, `dccAddress`, `desiredState` et `reportedState`
restent exposés pendant la période de dépréciation. Un client récent doit lire
les champs canoniques. Un appareil composé n'a pas de valeur historique fidèle
pour une adresse unique. Il n'expose donc pas ces champs dépréciés.

Un client annonçant la prise en charge de l'API 1.5 ou des événements 1.7 doit :

- construire les positions depuis leurs vecteurs d'endpoints ;
- traiter une position rapportée vide comme inconnue ou invalide ;
- ne pas déduire la géométrie depuis `position1` ou `position2` ;
- ignorer les champs historiques lorsqu'un modèle canonique est présent.

Les commandes REST multi-endpoints ne font pas partie de cette évolution.
Elles seront introduites avec un contrat distinct.

## Préparation de la signalisation pour le serveur 2.0.0

La [spécification SIG-001](SIGNALLING.md) décrit les contrats validés pour
l'implémentation. Les profils et mappings matériels sont configurables sans
dépendance au fabricant du décodeur ni au système SNCF.
La version majeure du serveur ne change pas automatiquement
les majeures HTTP ou événements. Les ajouts compatibles peuvent conserver
`/api/v1`, selon la politique ci-dessus.

Cette spécification n'ajoute aucun endpoint ni événement disponible. Les
capacités, schémas et versions seront mis à jour avec leur implémentation.
Le calcul d'un aspect, l'envoi de sa commande et l'observation des feux devront
rester distincts dans les réponses et événements futurs.


Pour préserver les anciens clients qui recalculent le checksum physique,
`topologyRevision` garde son calcul historique. Les profils et définitions de
signaux utilisent le champ optionnel `signallingRevision`, dans la lecture de
la topologie et les snapshots. Un client récent suit les deux clés ; un ancien
client peut ignorer la signalisation et conserver ses lectures de graphe.
Les contrats du lot B sont HTTP 1.18.0 et événements 1.15.0.

SIG-010 porte HTTP à **1.19.0**, sans modifier le minimum client. Les routes
`/signals`, `/signals/{id}` et `/signal-profiles` ajoutent des lectures avec
permission `view`. Les commandes `PUT /signals/{id}/aspect` et `/mode` exigent
`dispatcher` ou `administrator`. Les listes vides conservent `items: []`.
`system/info.signalling.manualControl` annonce le service ; il faut aussi
vérifier `station.extendedAccessoryControl` pour commander un matériel.
`automaticControl` reste faux jusqu'au lot D. Les anciens clients peuvent
ignorer ces nouveaux champs et routes. Les événements restent en 1.15.0.

SIG-011 porte les événements à **1.16.0**, sans modifier le minimum client.
Les snapshots ajoutent `signals` et `signalProfiles`, y compris deux tableaux
vides sur un réseau sans signaux. Les clients antérieurs peuvent ignorer ces
champs. Ils doivent ignorer les types d'événements inconnus tout en suivant
la séquence globale. Un trou de séquence exige `client.snapshot_request`.
Le nouveau client retrouve l'état courant après reconnexion ou débordement ;
aucun rejeu des événements intermédiaires n'est fourni. Les schémas des signaux
dans AsyncAPI référencent le fichier OpenAPI livré à côté de ce contrat.

SIG-015 porte HTTP à **1.20.0** et les événements à **1.17.0**. Les minima
clients restent inchangés. `automaticControl` annonce le moteur `bal-3` ;
un profil sans ce ruleset reste refusé en 409. `SignalState` ajoute les champs
optionnels `calculationRevision` et `occupancyRevision`. Les clients antérieurs
peuvent les ignorer. L'envoi d'une commande ne confirme toujours pas les feux.

### Lot D / AUTO-001

HTTP **1.23.0**, Events **1.19.0** and layout archives **11** add signal `routes`
bindings. Each binding contains `routeId` and an explicit `downstream`. A routed
signal has `downstream: {}`; a fixed signal keeps its existing downstream and
omits `routes`. Missing route or downstream references are rejected atomically.
Topology responses include `routeDefinitions` when needed to validate bindings.
Archives 1..10 remain readable but cannot declare route bindings.

### Lot D / AUTO-005

HTTP **1.24.0** ajoute la lecture `GET /signals/{id}/journal` avec permission
`view` et son client Go typé. Les entrées sont des données runtime bornées,
jamais exportées dans le layout. `sequence` est locale au journal du signal ;
`eventSequence` référence l'événement public associé lorsqu'il existe.
Le contrat Events reste **1.19.0** ; aucun type d'événement public n'est ajouté.
Le format des archives layout reste **11**, avec import des formats **1..10**.

## DEX-TURN-002: local DCC-EX associations

The declared-turnout associations are deployment-local SQLite metadata, not
part of the public turnout definition or layout archive. Layout import/export
does not transfer object ownership. Existing HTTP, event and archive versions
are unchanged by 002. Old clients cannot erase these associations by omitting
fields. New installations must allocate/check their own central bindings.

## DEX-TURN-005

HTTP **1.25.0** ajoute le code de conflit HTTP 409
`turnout_initialization_required` pour une commande ordinaire d'aiguille DCC-EX
déclarée non initialisée. Les commandes brutes restent compatibles. L'action
d'initialisation publique est une étape distincte (007), encore indisponible.
Les contrats Events **1.19.0** et archives layout **11** ne changent pas.

## DEX-TURN-007

HTTP **1.26.0** ajoute POST `/turnouts/{id}/initialize`. Events **1.20.0** et
archives layout **12** portent `initializationSequence`, optionnelle. Les formats
antérieurs restent lisibles ; une séquence omise conserve le réglage local, un
tableau vide le retire. L’action est explicite et ne modifie pas la commande PUT
ordinaire. Les versions minimales des clients sont conservées.

## DEX-TURN-008

HTTP **1.27.0** ajoute GET `/turnouts/diagnostics`, accessible au rôle viewer.
Il expose uniquement les diagnostics locaux, sans requête matérielle. Le client
Go et `dccctl turnouts --diagnostics` utilisent ce contrat. Les raisons sont
décrites dans OpenAPI et le guide DCC-EX. Events **1.20.0** et layout **12**
restent inchangés. Les transitions identiques ne sont pas republiées.


## REL-002 — Identification de la construction

HTTP **1.28.0** ajoute l’objet optionnel `build` à `system/info` : version de
l’application, commit et date. `serverVersion` reprend la version injectée.
Les versions minimales, Events 1.20.0 et layout 12 restent inchangés. Les
quatre exécutables acceptent `--version` sans connexion ni authentification.

## SIG-024 — cibles complexes

HTTP 1.29.0 et Events 1.21.0 ajoutent les positions locales optionnelles des
lampes et les capacités optionnelles des décodeurs. Les minima sont conservés.
Le preset DECORATIVE_9 reste manuel. Layout 13 conserve ces informations ;
les formats 1..12 restent lisibles sans les nouveaux champs. Voir
[SIGNALLING_LOT_E.md](SIGNALLING_LOT_E.md).

## SIG-021 — manœuvre

HTTP 1.30.0 et Events 1.22.0 ajoutent le preset SNCF_MANOEUVRE_2 et le ruleset
manuel shunting-2. M et Cv utilisent la commande existante et les mêmes droits.
Les minima clients et le format layout 13 restent inchangés.

## SIG-022 — TID

HTTP 1.31.0 et Events 1.23.0 ajoutent direction-3, `mainSignalId` et
`routes[].indication`. Layout 14 conserve ces champs ; les formats 1..13 restent
lisibles sans les nouveaux champs. Les versions minimales restent inchangées.

## SIG-023 — carré et protection

HTTP 1.32.0 et Events 1.24.0 ajoutent le preset SNCF_BAL_4 et le ruleset
bal-protected-4. Les deux arrêts sont distincts, C pour la protection du chemin
et S pour un canton occupé sur un chemin établi. Les minima clients et le format
layout 14 restent inchangés. Les anciens profils BAL gardent leurs règles.

## Aspects personnalisés et règles déclaratives

HTTP **1.33.0**, Events **1.25.0** et layout **15** ajoutent `declarative-v1`,
`selectionRules`, `clientPresentation`, `ownerSignalId` et `sourceProfileId`.
Les nouveaux profils peuvent décrire uniquement les aspects métier.
Les écritures HTTP de signal copient le modèle dans un profil exclusif et
retournent son `profileId`. Les références historiques importées restent
compatibles. `profileConfiguration` permet d'écrire le profil et ses codes DCC
atomiquement ; ce champ HTTP d'entrée n'est jamais exporté.

Les minima clients et les types d'événements existants restent inchangés.
Le serveur choisit l'ID d'aspect ; les clients et décodeurs gèrent le rendu.
Les clients relisent le profil après `signal.configuration.changed`.
Voir [le contrat des règles](SIGNAL_RULES.md) pour les conditions, limites,
inconnues et protections prioritaires.

## Ancrage graphique des signaux

HTTP **1.34.0**, Events **1.26.0** et layout **16** ajoutent les ancrages relatifs
aux sections. Les minima clients restent inchangés. Chaque symbole récent
déclare `anchor`, objet complet ou `null`. Les anciens symboles restent libres.
Le GET de présentation ajoute les révisions logiques et un ETag fort. Le nouveau
PUT administrateur exige `If-Match` et toutes les collections graphiques.
Les erreurs 412 et 428 utilisent la catégorie `conflict`.

`layout.presentation.changed` invalide le cache graphique. Une écriture
identique est silencieuse. L’import conserve son seul événement `layout.imported`.
Les anciens imports menaçant des ancrages sont refusés en 409
`layout_signal_anchor_upgrade_required`. Les suppressions de signaux calculées
apparaissent dans `layout/validate.effects.deletedSignalIds`.
Voir [le contrat livré](LAYOUT_SIGNAL_ANCHOR_CONTRACT.md).

## REF-020 — Transport WebSocket

Les schémas JSON, séquences, authentification, expiration, révocation et
resynchronisation restent inchangés. Le transport utilise `coder/websocket`
v1.8.17 derrière l'adaptateur interne ; aucune dépendance ne doit être installée
chez les clients ou sur le serveur distribué.

La limite est **1 Mio par message**, en lecture et en écriture. Les messages
texte fragmentés sont désormais acceptés ; la limite porte sur leur contenu
total réassemblé. Les frames binaires restent refusées et la compression reste
désactivée. Les clients doivent masquer leurs frames et respecter les limites
des contrôles ping/pong/close. Les handshakes invalides retournent désormais
une erreur HTTP explicite (400, 405 ou 426 selon le défaut).

La vérification d'origine de la bibliothèque est conservée : un en-tête `Origin`
doit désigner le même hôte que la requête ; les clients natifs sans cet en-tête
restent acceptés. Une page hébergée sur un autre hôte ne peut pas ouvrir cette
connexion. L'authentification bearer reste nécessaire dans tous les cas.

Les snapshots ne sont jamais tronqués ni découpés en un nouveau format. Sur les
jeux de référence, `large` représente environ 251 Ko et `xlarge` environ 1,11 Mo.
Ce dernier dépasse la limite historique et reste non supporté par ce transport.
Ces tailles mesurent le JSON complet sur simulateur, pas une capacité matérielle.

Le protocole de fermeture est tenté pendant au plus 250 ms, puis la connexion
physique est fermée pour libérer lecteurs et écrivains. Le délai des écritures
API reste de cinq secondes, sans bloquer le bus ni les autres connexions.

## REF-015a — Limitation du login

HTTP **1.35.0** ajoute la réponse **429** sur `POST /api/v1/auth/login`, avec
code `login_rate_limited`, catégorie `authentication` et en-tête `Retry-After`
en secondes. Les clients attendent ce délai avant une nouvelle tentative ; ils
ne doivent pas boucler sur le login. Les autres échecs gardent leur réponse
générique historique. Minima clients, refresh, commandes et événements sont
inchangés. Voir [la politique configurable](SECURITY.md).

## REF-023 — Maintenance et rétention

HTTP **1.36.0** ajoute `POST /api/v1/maintenance/purge`, réservé à
`administrator`, et la commande `dccctl maintenance purge`. Le diagnostic
est le mode par défaut ; l'application est explicite. Les catégories et durées
de conservation sont configurables. Les rapports distinguent les suppressions
confirmées, les erreurs et une maintenance déjà en cours.

Le schéma SQLite **2** ajoute la date de libération définitive des leases et
les indexes de rétention. Les minima clients, Events **1.26.0** et les formats
layout **16** / matériel roulant **7** restent inchangés. Voir
[la rétention](RETENTION.md) et [les migrations SQLite](SQLITE_MIGRATIONS.md).
