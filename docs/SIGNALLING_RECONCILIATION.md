# Réconciliation du nouveau lot A — 25 novembre 2026

Source : `Downloads/trainpilot_tickets/README.md` et `Lot_A/SIG-001..004.md`.
La réconciliation porte sur le code présent, pas sur les mentions « À faire »
du nouveau backlog. La version cible reste 2.0.0.

## Identifiants et périmètre

Les noms de fichiers externes sont conservés. Une référence au nouveau backlog
doit toujours préciser `trainpilot_tickets/Lot_A/SIG-00N` et sa date.
Les anciens SIG-001 à SIG-020 conservent leurs identifiants et leur historique.
Les chemins de code cités ci-dessous sont relatifs à TrainPilot-server.

| Nouveau ticket | Correspondance avec l'ancien backlog | Conclusion |
| --- | --- | --- |
| Lot_A/SIG-001 | SIG-003, SIG-009, SIG-010 | Contrat logiciel couvert ; responsabilités et erreurs précisées ci-dessous |
| Lot_A/SIG-002 | SIG-012 | Logiciel couvert, références du prototype testées ; recette serveur/matériel à compléter dans SIG-019 |
| Lot_A/SIG-003 | SIG-012, SIG-008, SIG-011 | Logiciel couvert, abonnement et retours spontanés vérifiés ; captures réelles à consigner dans SIG-019 |
| Lot_A/SIG-004 | Complément CLI pour SIG-019 | Implémenté le 26 novembre : autonome et serveur actif, trois pilotes ; recette réelle à consigner |

## Lot_A/SIG-001 — Contrat des commandes étendues

**État : réconcilié, couvert par l'existant.** Aucun nouveau contrat ni endpoint
n'est nécessaire pour les critères exprimés.

| Critère initial | Preuve dans le code et les tests |
| --- | --- |
| Commande indépendante des centrales | `internal/station/extended_accessory.go` : `ExtendedAccessoryCommand`, adresse utilisateur 1..2040 et aspect 0..255 |
| Capacité et absence de support | `ExtendedAccessoryController`, `Capabilities.ExtendedAccessoryControl`, `ExtendedAccessoryLimits`, `ErrUnsupported` |
| Adresse/aspect invalides | Validation avant envoi ; `ErrInvalidExtendedAccessoryAddress`, `ErrInvalidExtendedAccessoryAspect` |
| Centrale indisponible et erreur de transport | `CheckCommandAllowed`, `ErrOffline` ; erreurs du transport conservées par `SendExtendedAccessory` |
| Voie indisponible | `internal/service/signal_commands.go` et `signal.go` refusent la commande si puissance/réseau indisponibles ; `ErrSignalUnavailable` |
| Erreurs HTTP structurées | `internal/api/http.go`, schéma `Problem` OpenAPI ; notamment 503 `signal_unavailable` pour la voie OFF/inconnue |
| Aucun décalage métier | `ExtendedAccessoryCommand` transmet l'adresse utilisateur ; le décalage est propre au pilote z21 |
| Limites, erreurs et non-envoi des demandes rejetées | `internal/station/extended_accessory_test.go`, `internal/station/contracttest/extended_accessory.go`, `internal/service/signal_commands_test.go`, `internal/api/signals_test.go` |

La primitive de transport ne possède pas le contexte d'un signal ou d'un canton.
La politique voie OFF et les restrictions d'ouverture appartiennent au service
de signalisation. Une future CLI brute devra expliciter son contexte de diagnostic.
Pour les signaux, OFF et indisponibilité réseau partagent actuellement le code
HTTP `signal_unavailable`. Le ticket n'impose pas de nouveaux sous-codes distincts.
Le profil peut utiliser moins de codes que le transport ; les limites DCC-EX
restent plus étroites que celles de la z21.

Une écriture réussie ne confirme aucune LED. La recette de chaîne complète
reste l'ancien SIG-019. Aucun essai matériel n'est effectué par cet audit.

Validation de cette réconciliation : tests existants des contrats étendus,
commandes de signaux, erreurs REST et transport ; aucun changement Go pour ce ticket.

## Lot_A/SIG-002 — Adressage et trames du prototype

**État : réconcilié, logiciel couvert ; recette complète du serveur sur banc
encore ouverte dans l'ancien SIG-019.** L'encodage n'est pas réimplémenté.

`internal/station/z21/extended_accessory.go` contient déjà la conversion `n+3`,
la commande `0x54`, l'aspect sur huit bits, les octets réservés et le XOR.
Les fonctions de transport sont celles du pilote existant. Les bornes 1..2040,
les codes 0..255, les erreurs réseau, l'annulation et le refus hors capacité
sont couverts par les tests existants du pilote et du contrat commun.

Les références supplémentaires du README du prototype sont maintenant figées
dans `TestExtendedAccessoryPrototypeReferencePackets` :

| Code du prototype | Indication rapportée | Trame à l'adresse utilisateur 10 |
| --- | --- | --- |
| 0 | Rouge | `0a 00 40 00 54 00 0d 00 00 59` |
| 1 | Vert | `0a 00 40 00 54 00 0d 01 00 58` |
| 2 | Jaune | `0a 00 40 00 54 00 0d 02 00 5b` |
| 3 | Extinction | `0a 00 40 00 54 00 0d 03 00 5a` |

`TestExtendedAndBasicAccessoryAddressesRemainIndependent` vérifie également
qu'à l'adresse utilisateur 10, l'étendu utilise 13, alors que le basic conserve
9. Le protocole basic et les commandes de locomotives ne sont pas modifiés.

Le README du 25 novembre rapporte un prototype ATtiny85 8 MHz / 6N137, alimenté
en 5 V, fonctionnel sur z21 blanche. Les quatre indications, les répétitions et
la stabilité sont déclarées validées par l'utilisateur. Ce sont des résultats
rapportés, pas des essais réalisés par l'agent ni une preuve de chaîne complète
10819/BAL/serveur/LED.

Pour ce prototype, `linearAddress` vaut **10** et le mapping BAL est
`{"S":0,"A":2,"VL":1}`. Le code 3 peut être testé au niveau transport ou avec
un profil manuel adapté ; le ruleset `bal-3` exige exactement trois aspects.
Aucune de ces couleurs/codes n'est imposée aux autres décodeurs.

La conservation du dernier aspect lors d'une perte DCC est un comportement
matériel rapporté. Un repli logique serveur ne constitue pas un rouge physique.
Un éventuel watchdog local est un travail de décodeur distinct de cet audit.
La recette SIG-019 doit relever les firmwares et vérifier les commandes émises
par TrainPilot, les occupations réelles, les reprises et les LED.

## Lot_A/SIG-003 — Requêtes, retours et broadcasts z21

**État : réconcilié, logiciel couvert ; captures et observations réelles encore
à consigner dans l'ancien SIG-019.** Aucun nouveau mécanisme d'abonnement requis.

| Critère initial | Preuve et conclusion |
| --- | --- |
| GET et réception `0x44` | `extendedInfoPacket`, `SetExtendedAccessory`, `parseExtendedAccessoryInfo` dans `internal/station/z21/extended_accessory.go` |
| Adresse brute et aspect | Conversion inverse `raw-3`, plage validée et aspect huit bits |
| Statuts connus/inconnus | `0x00` devient `known`, `0xff` devient `unknown` sans aspect ; autres statuts conservativement invalides |
| Absence de réponse | Une écriture ne fabrique aucun retour ; `reportedAspect` reste nul sans observation |
| Qualité de l'information | Le pilote publie `AccessoryReportStation` ; le service expose `reportedAspect` et `reportQuality`, sans confirmation physique inventée |
| Abonnement | Le flag `0x00000001` déjà activé couvre les infos étendues ; le masque existant `0x00000003` conserve aussi R-BUS |
| Retours spontanés et régressions | `TestExtendedAccessoryBroadcastSubscriptionAndUnsolicitedInfo` vérifie le masque sur le réseau et deux références `0x44` sans GET préalable, à l'adresse utilisateur 10 |
| Retours invalides/anciens | `TestExtendedAccessoryReportsValidateChecksumStatusAndConnectionEpoch` écarte checksum, adresse et génération invalides |

Le point d'abonnement a été vérifié dans la
[spécification officielle z21 v1.13, sections 2.16 et 5.5–5.6](https://www.z21.eu/media/Kwc_Basic_DownloadTag_Component/root-en-main_47-1652-959-downloadTag-download/default/d559b9cf/1628743384/z21-lan-protokoll-en.pdf#page=36).
Il complète la réserve de l'analyse initiale : le logiciel possède déjà le bon
flag et décode aussi les messages non sollicités. Les tests s'appuient sur des
références protocolaires construites, pas sur une capture de la centrale réelle.

La requête matérielle GET est envoyée après SET par le pilote. Le GET REST d'un
signal lit son état runtime ; il ne constitue pas une interrogation matérielle
à la demande. Aucun getter brut supplémentaire n'est annoncé par cet audit.

Les événements/snapshots des signaux sont déjà livrés par les anciens SIG-008
et SIG-011. Les tests `internal/api/signal_websocket_test.go` couvrent erreurs,
états inconnus et reconnexion. Il reste à capturer une réponse `0x44` réelle,
sa qualité et, si émis par la centrale, un retour spontané causé par un autre
client. Relever l'absence éventuelle de réponse sans la transformer en succès
physique. Comparer ensuite ces observations avec les LED dans SIG-019.

## Lot_A/SIG-004 — Diagnostic de transport

**État : logiciel implémenté le 26 novembre 2026 ; essai matériel ouvert.**
Les deux modes ont été confirmés par l'utilisateur, pour les trois pilotes.

- `dccd diagnostic extended-accessory` utilise directement le pilote sur un
  banc isolé. Le dry-run fonctionne sans centrale. L'envoi réel exige une cible
  explicite, découvre les capacités et vérifie une voie alimentée connue.
- `dccctl diagnostic extended-accessory` résout l'adresse/code dans le mapping
  d'un signal configuré. L'API existante conserve droits, mode manuel et
  protections d'occupation/reprise. Aucun endpoint brut n'est créé.
- Les aperçus utilisent les encodeurs de production. La z21 affiche son SET
  LAN en hexadécimal et binaire, l'adresse convertie et le XOR. DCC-EX affiche
  sa commande texte ; le simulateur reste en mémoire.
- Les résultats JSON distinguent dry-run, dispatch et échec, avec état physique
  inconnu. Aucun aspect n'est rejoué automatiquement et aucune voie réelle
  n'est mise sous tension par le diagnostic autonome.

Les commandes et la fiche des quatre aspects à l'adresse 10 sont dans
[`hardware-tests/signals/README.md`](hardware-tests/signals/README.md).
Les tests locaux utilisent le vrai pilote z21 avec une fausse centrale UDP,
le pilote DCC-EX sur TCP local, le simulateur et l'API authentifiée réelle.
L'essai z21/LED depuis les nouvelles commandes reste `NOT_TESTED`.

## Suite du travail

Les trois premiers tickets ont été rapprochés de l'existant. Le logiciel du
nouveau `Lot_A/SIG-004` est livré avec ses procédures de validation.
L'ancien SIG-019 reste la recette complète du banc, désormais équipé du
prototype fonctionnel. L'ancien SIG-020 reste reporté selon le choix utilisateur.
Les autres lots du nouveau backlog n'ont pas été audités par ce rapprochement.

## Validation de la réconciliation

Résultats locaux du 25 novembre 2026, sans matériel physique :

| Étape | Résultat |
| --- | --- |
| Lot_A/SIG-001 | 11 tests ciblés des contrats, services et API réussis |
| Lot_A/SIG-002 | 1 290 tests dans 32 packages ; 70 tests du pilote z21 avec `-race` réussis |
| Lot_A/SIG-003 et intégration finale | 1 293 tests dans 32 packages réussis en standard, avec `-race` et avec `CGO_ENABLED=0` |
| Contrôles complémentaires | `go vet ./...`, `git diff --check`, formatage et références de fichiers vérifiés |

Pour SIG-001 à SIG-003, les tests de transport utilisent des sockets UDP locaux
et des vecteurs fixes. Ils complètent la couverture existante sans modifier le
code de production des pilotes ni les contrats HTTP/WebSocket. Les trois tickets
externes et leur README sont mis à jour. Ce document conserve la trace versionnée
dans le dépôt serveur, puisque le dossier Downloads n'appartient pas à ce dépôt.

### Validation de l'implémentation SIG-004 — 26 novembre 2026

- Suite complète `go test -race ./...` réussie, y compris les nouveaux tests
  UDP/TCP, CLI et API réelle. Un premier passage avait rencontré un refus 401
  dans le test existant `TestExternalOccupancyAuthenticationAndLimits`.
  Trois reprises isolées, puis la suite complète passent, sans modifier
  le code d'authentification ni ce test existant.
- `go vet ./...`, formatage Go et différences Git vérifiés.
- Tests de `internal/diagnostic`, `cmd/dccctl` et `cmd/dccd` réussis avec
  `CGO_ENABLED=0` ; compilation des deux binaires Linux ARM64 sans CGO réussie.
- Invocations réelles des CLI vérifiées pour les aperçus z21/DCC-EX et l'envoi
  au simulateur autonome. Aucun envoi à une centrale physique.

SIG-004 expose les encodeurs existants pour le diagnostic. Les chemins de
transport et les contrats HTTP/WebSocket restent ceux déjà livrés.
La recette réelle des quatre aspects à l'adresse 10 demeure ouverte.
