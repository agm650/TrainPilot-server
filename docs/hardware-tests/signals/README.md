# Diagnostic des accessoires étendus — Lot_A/SIG-004

Ce guide concerne `trainpilot_tickets/Lot_A/SIG-004`, backlog du 25 novembre
2026. Il complète l'ancien SIG-019 ; il ne remplace pas sa recette R-BUS/BAL.
Le logiciel est destiné à la version serveur 2.0.0.

## Deux modes

| Mode | Commande | Usage |
| --- | --- | --- |
| Autonome | `dccd diagnostic extended-accessory` | Commande de transport sur un banc isolé, sans signal configuré |
| Serveur actif | `dccctl diagnostic extended-accessory` | Commande d'un signal configuré via l'API authentifiée |

Les deux acceptent `--driver z21|dccex|simulator`, `--address` (adresse logique),
`--aspect` (code numérique), `--dry-run` et `--timeout`.
Le délai vaut **5s** par défaut. Il doit être positif. Il borne la découverte
et l'envoi autonome, ou les appels de diagnostic après authentification en
mode serveur. Les options ne modifient pas le fichier de configuration.

Les codes n'imposent aucune signalisation ni aucun constructeur.
Leur signification vient du décodeur et de son mapping configuré.

## Dry-run autonome, sans centrale

```bash
dccd diagnostic extended-accessory --driver z21 --address 10 --aspect 1 --dry-run
dccd diagnostic extended-accessory --driver dccex --address 10 --aspect 1 --dry-run
dccd diagnostic extended-accessory --driver simulator --address 10 --aspect 1 --dry-run
```

Ce mode ne fait ni connexion, ni résolution DNS, ni authentification.
Il n'exige pas `--station-address` et ne découvre pas le firmware.
Les résultats sont des lignes JSON :

| Champ | z21, adresse 10/code 1 | DCC-EX | Simulateur |
| --- | --- | --- | --- |
| `convertedAddress` | `13` | `10`, paramètre transmis inchangé | `null` |
| `packetHex` | `0a 00 40 00 54 00 0d 01 00 58` | absent | absent |
| `packetBinary` | dix octets, chacun affiché sur huit bits | absent | absent |
| `xor` | `"0x58"` | `null` | `null` |
| `commandText` | absent | `"<A 10 1>\n"` | absent |
| `transport` | `udp` | `tcp` | `in-memory` |

Le paquet affiché est le datagramme **z21 LAN SET**, pas le paquet DCC sur les
rails. La z21 construit ce dernier. Le XOR couvre la partie X-BUS.
L'envoi réel ajoute la découverte du pilote et, pour z21, un GET après le SET.
Le dry-run décrit la commande d'aspect ; il n'affiche pas ces requêtes annexes.

## Envoi autonome sur le banc

Arrêter TrainPilot-server et les autres commandes automatiques visant le banc.
Le diagnostic autonome ne connaît ni les cantons, ni les profils, ni les
restrictions du service de signalisation. Réserver ce mode aux essais isolés.

Pour les pilotes réels, `--station-address` est obligatoire : `hôte:port`,
ou `[IPv6]:port`. Aucun hôte ni port réel n'est choisi par défaut.
Remplacer le nom d'hôte dans les exemples :

```bash
dccd diagnostic extended-accessory --driver z21 \
  --station-address adresse-de-la-z21:21105 --address 10 --aspect 0

dccd diagnostic extended-accessory --driver dccex \
  --station-address adresse-dccex:2560 --address 10 --aspect 1
```

Le diagnostic attend une centrale online et une alimentation de voie connue
ON. Il refuse les états OFF, arrêt d'urgence, court-circuit, perte de puissance
et programmation. Une puissance inconnue ou une capacité absente finit en
erreur au délai imparti. Il ne commande jamais la mise sous tension réelle.
Les capacités viennent du firmware observé : **z21 >= 1.40**, **DCC-EX 5.6.6**.
Les limites sont 1..2040 pour l'adresse, 0..255 pour les aspects z21/simulateur,
et 0..31 pour DCC-EX. Aucun code n'est tronqué.

Le simulateur autonome crée un banc virtuel neuf, alimenté, puis le ferme :

```bash
dccd diagnostic extended-accessory --driver simulator --address 10 --aspect 1
```

Il n'a pas d'adresse réseau et n'affecte pas un serveur simulateur déjà lancé.

Chaque invocation envoie au plus une commande d'aspect. Il n'y a ni répétition
automatique, ni rejeu après reconnexion, ni restauration de l'aspect à la sortie.

## Diagnostic via le serveur actif

```bash
dccctl --server http://127.0.0.1:8080 --username dispatcher \
  diagnostic extended-accessory --driver z21 --address 10 --aspect 1 --dry-run

dccctl --server http://127.0.0.1:8080 --username dispatcher \
  diagnostic extended-accessory --driver z21 --address 10 --aspect 1
```

Les options de session habituelles restent disponibles : `--password-env` et
`--state-file`. Le dry-run serveur s'authentifie et lit `system/info` et
`signals`. Il n'envoie aucune commande d'aspect. Il vérifie le pilote attendu,
l'adresse et le mapping, mais ne constitue pas une autorisation de sécurité
pour un envoi ultérieur. La configuration peut changer entre deux invocations.

L'adresse doit correspondre à un seul signal `dcc-extended` du layout.
Le code doit correspondre à un seul aspect de son mapping. La CLI affiche
`signalId` et `signalAspect`, puis utilise l'endpoint existant
`PUT /api/v1/signals/{id}/aspect`. Aucun endpoint brut n'est ajouté.

L'envoi conserve les droits dispatcher/administrateur, le mode manuel,
les contrôles du canton protégé et les protections de puissance/reprise.
Les refus structurés du serveur sont conservés. Le diagnostic ne change pas
le mode du signal et ne configure pas son profil à la volée.

Pour le prototype, utiliser l'adresse logique **10** et le mapping
`{"S":0,"A":2,"VL":1}` avec BAL trois aspects. Le code 3 (extinction) demande
un profil manuel qui le déclare. Sinon, le tester en mode autonome.
La CLI ne suppose pas que ces noms ou couleurs conviennent aux autres décodeurs.

## Journaux et résultats

Une invocation produit une ligne JSON sur stdout, avec un horodatage UTC `at`,
`event: "diagnostic.extended_accessory"`, le mode, le pilote et les paramètres.
Les erreurs d'arguments rejetées par le parseur restent sur stderr.

- `result: "dry_run"` : aperçu, aucune commande d'aspect demandée.
- `result: "dispatched"` : appel du transport ou de l'API réussi.
- `result: "failed"` : échec, détaillé dans `error` ; code de sortie non nul.
- `dispatchAttempted` : appel de la primitive d'envoi ou soumission à l'API,
  même si celle-ci refuse ensuite la commande.
- `physicalState: "unknown"` dans tous les cas.

Le serveur conserve aussi son audit des commandes de signaux.
Le diagnostic n'attend pas de retour physique ou de réponse au GET z21.
Une erreur après un SET partiellement envoyé, ou pendant son GET, ne prouve
pas que rien n'a été transmis. Ne pas relancer automatiquement une commande
en erreur. Un éventuel rapport z21 reste une information de centrale,
à consulter dans l'état du signal, sans preuve de couleur réelle.

## Recette manuelle des quatre aspects à l'adresse 10

État initial : **NOT_TESTED** depuis ces nouvelles commandes TrainPilot.
Les résultats antérieurs du prototype restent ceux rapportés par l'utilisateur.
Les tests automatisés n'utilisent que des sockets locaux simulés.

Sur le banc z21/ATtiny85, relever les versions du serveur, du firmware z21 et du
décodeur. En mode autonome, envoyer séparément les codes 0, 1, 2 et 3 avec la
commande ci-dessus, puis observer les LED après chaque envoi :

| Code | Indication du prototype | SET attendu | Observation/date |
| --- | --- | --- | --- |
| 0 | Rouge | `0a 00 40 00 54 00 0d 00 00 59` | NOT_TESTED |
| 1 | Vert | `0a 00 40 00 54 00 0d 01 00 58` | NOT_TESTED |
| 2 | Jaune | `0a 00 40 00 54 00 0d 02 00 5b` | NOT_TESTED |
| 3 | Extinction | `0a 00 40 00 54 00 0d 03 00 5a` | NOT_TESTED |

Conserver les lignes JSON et, si possible, une capture UDP. Vérifier le GET
après chaque SET, sans considérer l'absence de réponse comme un acquittement.
Après fermeture du diagnostic, relancer le serveur pour la recette SIG-019 :
mode serveur, occupations R-BUS, calcul BAL, pertes Ethernet/DCC et reprise.
Consigner séparément l'intention, le retour de centrale et les LED observées.

## Validation logicielle

`internal/diagnostic/extended_accessory_test.go` couvre les quatre paquets et
leur envoi avec le vrai pilote sur une fausse z21 UDP, le transport DCC-EX TCP,
le simulateur, les limites, les erreurs et les dry-runs sans envoi.
`internal/api/signal_diagnostic_test.go` vérifie les protections de l'API réelle.
Les tests des deux CLI couvrent aussi les arguments, l'aide et l'authentification.

```bash
go test -race ./internal/diagnostic ./cmd/dccctl ./cmd/dccd
go test -race ./internal/api -run TestSignalDiagnostic
```

## Complément lot D / AUTO-004 — à réaliser sur banc

Statut : **NOT_TESTED** sur matériel pour cette évolution.

1. Activer un itinéraire avec aiguillage et obtenir un aspect ouvert.
2. Couper Ethernet, attendre `degraded`, changer la position réelle de
   l'aiguillage depuis la centrale, puis reconnecter.
3. Sans déplacer le train, vérifier le STOP initial, la lecture d'état basic
   de chaque sortie et l'absence d'ancienne ouverture si l'alignement diffère.
4. Rétablir l'alignement et vérifier l'ouverture après occupations fraîches et
   délai `signalling.openingDelay` (500 ms par défaut).
5. Répéter avec DCC off/on. Pendant DCC off, l'ATtiny peut conserver sa couleur ;
   le serveur doit afficher un état non confirmé. Aucune confirmation physique
   ne doit être inventée après remise sous tension.
6. Avec plusieurs signaux, vérifier l'espacement des ouvertures de reprise
   (`signalling.resyncInterval`, 50 ms par défaut). Un STOP doit rester prioritaire.

Conserver versions de firmware, configuration, captures UDP et observations des
LED. Les tests UDP locaux ne remplacent pas cette recette de SIG-019.

## Complément lot D / AUTO-005 — preuves à conserver

Statut : **NOT_TESTED** sur matériel pour cette évolution.
Pour chaque scénario Ethernet, DCC, occupation et conflit d'itinéraire :

- Exporter `GET /api/v1/signals/{id}/journal` avant que sa fenêtre de 128 entrées
  ne soit dépassée. Ne pas enregistrer de jeton d'API dans les preuves.
- Conserver les compteurs de commandes `recovery`/`refresh`/`failed`/`preempted`
  et les jauges d'états inconnus depuis les diagnostics privés.
- Rapprocher les horodatages, `eventSequence`, générations et captures UDP.
- Noter séparément la couleur LED observée. Un envoi réussi ou un rapport z21
  ne remplace pas cette observation physique.

Les scénarios logiciels et commandes de répétition figurent dans
`docs/SIGNALLING_SCENARIOS.md`.
