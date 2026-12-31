# Inventaire des événements — REF-010

Les 27 noms de production sont définis dans `internal/events/types.go`.
Leurs valeurs sont conservées. Les payloads réutilisent les DTO du modèle ; les
nouveaux DTO se trouvent dans `internal/model/events.go`.

| Événement | Producteur | Payload du modèle |
|---|---|---|
| `track.power.changed` | Control : observation et commande | TrackPowerChanged |
| `track.emergency_stop` | Control : observation, arrêt automatique, commande, reset | TrackEmergencyStop |
| `station.status.changed` | Control : statut de centrale | StationStatusChanged |
| `route.reserved` | RouteService : admission validée | RouteReserved |
| `route.activated` | RouteService : admission validée | RouteChanged |
| `route.released` | RouteService : libération | RouteChanged |
| `turnout.commanded` | Railway : commande et initialisation | TurnoutCommanded |
| `turnout.command.failed` | Railway : finalisation en échec | TurnoutCommandFailedEvent |
| `turnout.state.changed` | Railway : publication du runtime | TurnoutStateChanged |
| `locomotive.created` | Railway : CRUD | Locomotive |
| `locomotive.updated` | Railway : CRUD | Locomotive |
| `locomotive.deleted` | Railway : CRUD | LocomotiveDeleted |
| `locomotive.speed.changed` | Control : commande envoyée | LocomotiveSpeedChanged |
| `locomotive.function.changed` | Control : commande et nettoyage OFF | LocomotiveFunctionChanged |
| `locomotive.control.acquired` | Control : acquisition | ControlLease |
| `locomotive.control.released` | Control : fin de grâce | ControlLease |
| `locomotive.control.expired` | Control : STOP enregistré | LocomotiveControlExpired |
| `locomotive.control.transferred` | Control : takeover | LocomotiveControlTransferred |
| `block.occupancy.changed` | OccupancyService : changement agrégé | BlockOccupancyChanged |
| `signal.commanded` | SignalService : dispatch | SignalCommanded |
| `signal.command.failed` | SignalService : échec | SignalCommandFailed |
| `signal.aspect.changed` | SignalService : état | SignalState |
| `signal.mode.changed` | SignalService : mode | SignalModeChanged |
| `signal.configuration.changed` | API : CRUD | SignalConfigurationChanged |
| `layout.presentation.changed` | API : présentation et cascade | LayoutPresentationChanged |
| `layout.imported` | Transfer : import appliqué | LayoutImported |
| `rolling-stock.imported` | Transfer : import appliqué | RollingStockImported |

Le WebSocket transmet l'enveloppe du bus sans transformer les payloads.
SignalService filtre les événements layout, occupation, route et aiguillage
pour recharger ou réconcilier ses observations. Les tests qui consomment le bus
directement utilisent les DTO ; les clients HTTP/WS reçoivent le même JSON.

`track.*` omet `userId` pour les observations. Les commandes de puissance et les
resets conservent une clé fournie, même vide. L'arrêt d'urgence système l'omet ;
l'arrêt utilisateur l'ajoute si l'identifiant n'est pas vide. Un pointeur permet
de distinguer absence et chaîne vide sans `MarshalJSON` personnalisé.

Les booléens `false`, fonctions et vitesses à zéro, comptes d'import à zéro et
sessions de réservation vides restent présents. `lastSeen` reste présent avec
`null` si inconnu. Les positions d'aiguillage inconnues restent des chaînes vides.
`reportQuality` est ajouté seulement si la qualité est valide, comme auparavant.

Les tests JSON sémantiques fixent ces variantes. Les tests de schémas publics et
de WebSocket vérifient les vrais producteurs, confirmations, pertes de séquence,
snapshot, overflow, reconnexion et resynchronisation. Le bus, sa séquence, sa
file et l'ordre des publications ne changent pas. Les spécifications et versions
publiques restent identiques.
