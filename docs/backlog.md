# Todo — TrainPilot-server

Dernière mise à jour : **15 décembre 2026**. Version cible : **2.0.0**.

Cette liste contient uniquement le travail restant : essais matériels,
livraison, travaux différés et évolutions futures.
L’historique est dans le [CHANGELOG](../CHANGELOG.md) et les guides de chaque lot.

## Priorité immédiate — Recettes matérielles

### DEX-TURN-010 — Aiguillages DCC-EX déclarés

**Tous les essais physiques restent `NOT_TESTED`.**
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
perte de continuité.

### R-BUS — Réessais du correctif sur z21 / Roco 10819

Les réessais complets de reprise Ethernet et d’alimentation de voie restent
à consigner.
[Protocole et observations](hardware-tests/rbus/lot-A.md).

- [ ] Relever les versions serveur, z21, 10819 et les mappings utilisés.
- [ ] Retirer Ethernet, déplacer le train pendant la coupure, reconnecter et
  vérifier l’occupation réelle sans nouveau mouvement, en REST et WebSocket.
- [ ] Répéter les coupures avec retour avant/après `offline`. Vérifier
  l’invalidation dès `degraded` et l’absence de boucle de resynchronisation.
- [ ] Couper uniquement le DCC, puis rétablir la voie : train immobile et train
  déplacé hors tension. Vérifier les observations fraîches après rétablissement.
- [ ] Vérifier les occupations successives/simultanées du petit réseau, dont
  les trois zones rouges extérieures et les deux zones rouges intérieures.
- [ ] Conserver les captures de statut, occupation et logs de génération.

### SIG-019 — Signalisation z21 / ATtiny85 / 10819

Qualifier la chaîne complète avec TrainPilot et le prototype ATtiny85 existant.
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

**Différé à la demande de l’utilisateur.**
Vérifier le statut des fonctions dans le dépôt client avant toute adaptation.

- [ ] Reprendre la partie client du nouveau Lot_B/SIG-007 : décodage des profils
  et états de signal, affichage demandé/transmis/observé, éditions et reconnexion.
- [ ] Vérifier sa compatibilité avec les contrats serveur et les archives
  courants avant de programmer les adaptations nécessaires.
- [ ] Réconcilier dans le dépôt client sa liste login/refresh, leases, conduite,
  états centrale/voie, occupations et éditeur avec les fonctions déjà présentes.
- [ ] Tester les trous de séquence, snapshots et reconnexions côté client.

Les autres clients natifs, dont Linux, restent des extensions ultérieures.

## P1 — Livraison 2.0.0 hors endurance

[Suivi de livraison du 29 novembre](RELEASE_READINESS.md).

- [ ] Obtenir le résultat des nouveaux jobs Linux : démarrage/rotation/arrêt des
  trois services et provisioning réel des quatre dashboards Grafana.
- [ ] Finaliser le périmètre daté du CHANGELOG, puis choisir et pousser le tag
  de livraison après validation. Aucune publication n’est effectuée ici.

### Distribution macOS du serveur — MAC-SRV, planifié

Version de livraison à affecter. Ce lot concerne le serveur.
Le compte développeur Apple est disponible selon l’utilisateur.

Ordre prévu ; les fiches détaillées sont dans le répertoire local `ticket/`
(`MAC-SRV-README.md` et `MAC-SRV-001.md` à `MAC-SRV-005.md`), exclu de Git :

- [ ] **MAC-SRV-001 — Installation et lanceur :** lancement manuel `.command`,
  configuration/base dans Application Support, journaux dans Library/Logs,
  chemins privés, bootstrap et mises à jour préservant les données.
- [ ] **MAC-SRV-002 — LaunchAgent optionnel :** installation utilisateur,
  démarrer/arrêter/état/désinstaller, activation à l’ouverture de session
  explicite. Aucun démarrage automatique activé pendant l’installation.
- [ ] **MAC-SRV-003 — Journaux :** rotation utilisateur, réouverture SIGHUP,
  rétention configurable et diagnostic, sans dépendance au service Linux.
- [ ] **MAC-SRV-004 — Signature/notarisation :** Developer ID pour les quatre
  outils Intel/Apple Silicon, conteneur accepté par Apple (DMG proposé),
  notarytool, ticket agrafé lorsque possible et recette Gatekeeper. Certificats,
  Team ID et secrets CI restent à configurer ; aucun secret dans le dépôt.
- [ ] **MAC-SRV-005 — Livraison :** adapter ensemble packaging, CI et publication ;
  vérifier les artefacts finaux signés/notarisés et leurs SHA-512, les deux modes
  de lancement, mises à jour et sauvegarde/restauration. Documenter les versions
  macOS réellement testées et les essais manuels encore nécessaires.

Le lanceur reste le mode par défaut. LaunchDaemon, application graphique dédiée
et Homebrew restent des options futures hors de ce lot.

### Endurance — hors du présent audit

- [ ] Qualifier une plateforme de référence : trois répétitions, soak de six
  heures et preuves décrites dans [PERFORMANCE](PERFORMANCE.md). Cette campagne
  reste conservée pour la suite ; elle n’est pas réputée exécutée.

## P2 — Évolutions fonctionnelles

### Matériel roulant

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
- [ ] Ajouter un mode de conduite assistée avant la circulation automatique complète.

### Imports et archivage

- [ ] Compléter, selon les besoins, la prévisualisation et la gestion de conflits
  des imports non couverts, notamment le matériel roulant.

## P3 — Extensions

- [ ] Ajouter horaires, contraintes temporelles et horloge d’exploitation accélérée.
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
