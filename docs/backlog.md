# Todo — TrainPilot-server

Dernière réconciliation : **29 novembre 2026**. Version cible : **2.0.0**.

Cette liste distingue le logiciel livré, les essais matériels non réalisés et
les extensions futures. L’historique est dans le [CHANGELOG](../CHANGELOG.md)
et les guides de chaque lot. Une ligne terminée côté serveur ne clôture ni
une recette matérielle ni le travail d’un autre dépôt.

## État du socle logiciel

| Domaine | État vérifié |
| --- | --- |
| Simulateur SIM-001 à 008 | Livré, scénarios déterministes et défauts simulés |
| Occupation OCC et R-BUS RBUS-001 à 003 | Livré ; recettes physiques après correction encore ouvertes |
| Topologie TOP-001 à 009 | Livrée, graphes et validation des itinéraires |
| Aiguillages AIG-001 à 010 | Implémentation et tests logiciels livrés ; campagne AIG-009 ouverte |
| Signalisation SIG-001 à 018 | Livrée côté serveur, profils configurables, commandes, BAL, sécurité et reprises |
| Nouveau Lot_A/SIG-001 à 004 | Réconciliation et diagnostic CLI livrés ; essais réels liés à SIG-019 |
| Nouveau Lot_B/SIG-005 à 007 | Partie serveur livrée ; partie macOS de SIG-007 différée |
| Automatisation AUTO-001 à 005 | Livrée : plusieurs itinéraires par signal, arbitrage, stabilité, reprise et journal |
| DCC-EX DEX-TURN-001 à 009 | Livré ; initialisation explicite et validation logicielle complète |
| Imports de circuits | Prévalidation, remplacements transactionnels, diagnostics et compatibilité des archives déjà testés |
| Réservation d’itinéraires | Réservation atomique, conflits, activation et libération totale explicite déjà présentes |

Validation DEX-TURN-009 : **1 478 tests** avec `-race` et sans CGO,
`go vet` et compilation Linux ARM64 des quatre exécutables réussis.
Voir la [matrice logicielle](DCCEX_DECLARED_TURNOUT_SCENARIOS.md).
Ces résultats ne valident pas les décodeurs ou les mouvements mécaniques.

## Priorité immédiate — Recettes matérielles

### DEX-TURN-010 — Aiguillages DCC-EX déclarés

**Préparation livrée ; tous les essais physiques restent `NOT_TESTED`.**
[Procédure et compte rendu](hardware-tests/turnouts/dccex-declared-DEX-TURN-010.md).

- [ ] Confirmer le banc disponible : carte DCC-EX, firmware exact, décodeur,
  actionneur et adresses de test. Le pilote déclaré vérifie DCC-EX 5.6.6.
- [ ] Confirmer une détection ou une autre source d’occupation fiable, avec
  cantons explicitement associés aux aiguillages. Sans elle, l’initialisation
  publique et les essais d’itinéraires ne peuvent pas être qualifiés.
- [ ] Vérifier les deux positions, les inversions, la cible identique et les
  séquences composées sur le matériel réellement disponible.
- [ ] Exécuter les reprises : serveur seul, Ethernet, centrale avec objets
  conservés/absents et voie OFF/ON. Vérifier l’absence de mouvement/rejeu implicite.
- [ ] Tester conflits, objets étrangers, échecs partiels, priorité STOP/OFF et
  refus d’initialisation si occupation inconnue/occupée ou itinéraire actif.
- [ ] Mesurer les délais ; consigner séparément protocole, sorties électriques
  et position mécanique. Produire un compte rendu daté et les tickets de défaut.

Une lecture native fraîche ne remplace pas l’initialisation explicite après
perte de continuité. La préparation documentaire ne clôture pas DEX-TURN-010.

### R-BUS — Réessais du correctif sur z21 / Roco 10819

Le retour de banc du 19 novembre montre une récupération, avec des anomalies
corrigées ensuite dans le logiciel. Aucun réessai complet du nouveau binaire
n’est consigné. [Protocole et observations](hardware-tests/rbus/lot-A.md).

- [ ] Relever les versions serveur, z21, 10819 et les mappings utilisés.
- [ ] Retirer Ethernet, déplacer le train pendant la coupure, reconnecter et
  vérifier l’occupation réelle sans nouveau mouvement, en REST et WebSocket.
- [ ] Répéter les coupures avec retour avant/après `offline`. Vérifier
  l’invalidation dès `degraded` et l’absence de boucle de resynchronisation.
- [ ] Couper uniquement le DCC, puis rétablir la voie : train immobile et train
  déplacé hors tension. Vérifier les observations fraîches après rétablissement.
- [ ] Redémarrer le serveur avec des cantons déjà occupés, centrale conservée.
- [ ] Vérifier les occupations successives/simultanées du petit réseau, dont
  les trois zones rouges extérieures et les deux zones rouges intérieures.
- [ ] Conserver les captures de statut, occupation et logs de génération.

### SIG-019 — Signalisation z21 / ATtiny85 / 10819

Le prototype breadboard ATtiny85 a été déclaré fonctionnel par l’utilisateur.
Il reste à qualifier la chaîne complète avec TrainPilot. La fabrication du
prototype n’est plus une tâche restante.
[Recette et diagnostic](hardware-tests/signals/README.md).

- [ ] Consigner les firmwares, le câblage et les limites électriques réels.
- [ ] Vérifier depuis TrainPilot les quatre codes du prototype à l’adresse 10 :
  rouge 0, vert 1, jaune 2 et extinction 3.
- [ ] Vérifier BAL et les itinéraires, y compris UNKNOWN, occupation, conflits,
  stabilité avant ouverture et commande manuelle protégée.
- [ ] Refaire les pertes Ethernet/DCC, les réponses partielles et la reprise
  restrictive avant toute réouverture, avec les évolutions AUTO-004/005.
- [ ] Mesurer la priorité STOP/OFF et observer les feux réels. Distinguer retour
  logique de la centrale et confirmation physique.
- [ ] Publier le compte rendu daté avec journaux et captures.

### AIG-009 — Campagne générale des accessoires

[Guide commun](hardware-tests/turnouts/README.md).

- [ ] Valider l’adressage z21 et les impulsions sur le décodeur réel.
- [ ] Exécuter les essais de simple, triple/TJD si disponibles, changement
  externe, panne partielle et endurance sur les bancs concernés.
- [ ] Consigner séparément les résultats DCC-EX brut et déclaré. Éviter de
  répéter un essai déjà couvert : référencer sa preuve dans DEX-TURN-010.

## Différé — SIG-020 et clients

### SIG-020 — Signalisation DCC-EX

- [ ] Reprendre la recette des feux DCC-EX quand la détection d’occupation du
  banc sera opérationnelle. **Report demandé par l’utilisateur, maintenu.**

Ce ticket porte sur les signaux. Il reste distinct de DEX-TURN-010, qui porte
sur les aiguillages. Les prérequis matériels peuvent être communs.

### Client macOS

**Hors du travail serveur actuel, conformément à la demande de l’utilisateur.**
Le statut réel des fonctions du client doit être vérifié dans son propre dépôt.
Les captures et le prototype existants ne permettent pas de marquer tout le
client comme « non développé » ou comme terminé.

- [ ] Reprendre la partie client du nouveau Lot_B/SIG-007 : décodage des profils
  et états de signal, affichage demandé/transmis/observé, éditions et reconnexion.
- [ ] Vérifier sa compatibilité avec les contrats serveur et les archives
  courants avant de programmer les adaptations nécessaires.
- [ ] Réconcilier dans le dépôt client sa liste login/refresh, leases, conduite,
  états centrale/voie, occupations et éditeur avec les fonctions déjà présentes.
- [ ] Tester les trous de séquence, snapshots et reconnexions côté client.

Les autres clients natifs, dont Linux, restent des extensions ultérieures.

## P1 — Livraison 2.0.0 hors endurance

[Audit détaillé du 29 novembre](RELEASE_READINESS.md). Configuration GoReleaser
et workflows vérifiés ; cinq archives construites et inspectées. Leur génération
réussit, mais leur contenu est incomplet. Le smoke test macOS ARM64 démarre le
serveur simulateur ; il confirme la version serveur encore fixée à `0.2.0`.

- [ ] **REL-001 — Archives :** inclure les guides à la racine de `docs/`,
  `deploy/dccd.service`, les profils de benchmark et `benchmarks/README.md`.
  Ajouter un contrôle automatique du contenu après construction.
- [ ] **REL-002 — Identification :** version, commit et date partagés entre
  serveur/API et quatre exécutables ; option de version et test de l’injection.
- [ ] **REL-003 — Installation :** configuration d’exploitation sans démo ni
  API de test ; chemins/permissions/bootstrap documentés. Aligner le socket admin
  avec le service systemd `PrivateTmp` et tester l’installation depuis l’archive.
- [ ] **REL-004 — Données :** sauvegarde/restauration SQLite complète, incluant
  identité et associations DCC-EX ; recette de migration et retour arrière à
  partir d’une sauvegarde préalable, avec conservation définie.
- [ ] **REL-005 — Documentation :** README et guide de mise à jour alignés sur
  HTTP 1.27.0, Events 1.20.0 et layout 12 ; notes 2.0.0 et limites matérielles.
- [ ] **REL-006 — Publication :** contrôler le commit tagué avant publication,
  le contenu des archives et un démarrage/arrêt court depuis la distribution.
  Stabiliser GoReleaser v2 entre CI et release.
- [ ] **REL-007 — Exploitation :** politique de journaux/rétention ; corriger
  les chemins et noms des unités monitoring, puis les vérifier sous Linux.
  Valider `promtool` et Grafana si ce monitoring fait partie du périmètre livré.

### Endurance — hors du présent audit

- [ ] Qualifier une plateforme de référence : trois répétitions, soak de six
  heures et preuves décrites dans [PERFORMANCE](PERFORMANCE.md). Cette campagne
  reste conservée pour la suite ; elle n’est pas réputée exécutée.

La publication et le tag 2.0.0 restent des actions distinctes. Aucun tag ni
déploiement n’est déclenché par cet audit ou cette todo.

## P2 — Évolutions fonctionnelles

### Matériel roulant

Les fonctions `momentary` sont déjà stockées et traitées par le serveur.

- [ ] Compléter le modèle de décodeur et les correspondances entre fonctions
  métier et numéros DCC, au-delà du réglage `momentary` existant.
- [ ] Définir le modèle de wagons/voitures et ne proposer de fonctions que
  lorsqu’un décodeur embarqué le justifie.
- [ ] Étudier un échange limité avec CVProgrammer sans coupler les applications.

### Localisation des trains

- [ ] Définir identité, direction et longueur d’un train localisé.
- [ ] Gérer initialisation et ambiguïté lorsqu’un canton couvre plusieurs ressources.
- [ ] Définir la récupération après détection absente, contradictoire ou périmée.
- [ ] Valider le modèle sur le plan physique confirmé du petit réseau.

### Itinéraires et conduite

- [ ] Définir quand une confirmation mécanique est obligatoire et la récupération
  après succès partiel, sans rollback matériel aveugle.
- [ ] Ajouter une libération progressive des ressources d’un itinéraire.
  La libération totale explicite est déjà disponible.
- [ ] Ajouter un mode de conduite assistée avant la circulation automatique complète.

Les réservations/conflits atomiques et le repli des signaux sur données inconnues
ou centrale perdue sont déjà implémentés. Il reste à qualifier ces protections
sur le matériel ; elles ne doivent pas être redéveloppées comme fonctions absentes.

### Imports et archivage

- [ ] Compléter, selon les besoins, la prévisualisation et la gestion de conflits
  des imports non couverts, notamment le matériel roulant.

La validation préalable des circuits et les tests de lecture des anciennes
archives existent déjà. Leur compatibilité reste à maintenir à chaque évolution.

## P3 — Extensions

- [ ] Ajouter horaires, contraintes temporelles et horloge d’exploitation accélérée.
  Le modèle accepte déjà plusieurs itinéraires par signal.
- [ ] Automatiser complètement la circulation après stabilisation des itinéraires
  et de la localisation.
- [ ] Étudier séparément le freinage ABC et sa compatibilité électrique avec
  la détection de consommation, le 10819 et le matériel de locomotive.
- [ ] Ajouter un historique durable des événements d’exploitation.
- [ ] Supporter d’autres centrales et des diagnostics graphiques supplémentaires.
- [ ] Étudier l’import/conversion AnyRail ou Raily dans un projet séparé si nécessaire.

## Autres essais matériels à conserver

- [ ] Redémarrer la z21 pendant qu’une locomotive roule et vérifier l’absence
  de reprise de vitesse implicite.
- [ ] Appuyer sur STOP depuis la MultiMaus et vérifier REST/WebSocket.
- [ ] Tester un court-circuit selon une procédure de banc contrôlée.
- [ ] Perdre le WebSocket pendant des changements d’état, puis vérifier le
  snapshot et la resynchronisation d’un vrai client.

Ces essais restent manuels. Chaque campagne doit indiquer le matériel, les
versions, la configuration, les résultats observés et les preuves conservées.
