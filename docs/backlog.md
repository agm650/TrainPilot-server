# Backlog restant — TrainPilot-server

Dernière mise à jour : 19 septembre 2026.

Ce document ne contient que les travaux restant à réaliser. Les fonctionnalités
terminées et leur historique restent consignés dans `DCC_BACKLOG.md`. Avant de
commencer une tâche, vérifier le code, les tests, les contrats et la branche
courante : une tâche peut demander une consolidation plutôt qu'une nouvelle
implémentation.

Priorités :

- **P0** : sécurité, cohérence ou fiabilité du socle ;
- **P1** : nécessaire pour compléter le MVP serveur ;
- **P2** : extension structurante après stabilisation ;
- **P3** : amélioration à plus long terme ;
- **Différé** : volontairement conservé hors du développement actuel.

## P0 — Fiabilité du socle

### Centrales

- [ ] Vérifier les reconnexions répétées et les réponses z21 intermittentes. **En attente d'une z21 disponible ; conserver la tâche ouverte.**

## P1 — Compléter le MVP serveur

### Matériel roulant

- [ ] Finaliser le modèle de décodeur et la correspondance entre fonctions logiques et numéros DCC.
- [ ] Définir les champs nécessaires pour les wagons et voitures.
- [ ] Ne proposer des fonctions sur un matériel remorqué que lorsqu'un décodeur le justifie.
- [ ] Étudier un format d'échange limité avec CVProgrammer sans coupler les deux applications.

### Simulateur

Le lot SIM-001 à SIM-008 est terminé : socle déterministe, télémétrie, faults,
rétrosignalisation, moteur JSON, API de contrôle externe et douze scénarios de
référence obligatoires dans `go test ./...`. La suite couvre notamment la panne
sans rejeu, les événements WebSocket, les feedbacks multiples/rebond/perte et
les bases de confirmation d'accessoire. Le guide client exhaustif est livré
avec chaque archive du serveur. Aucun ticket du lot simulateur ne reste ouvert
dans ce backlog.

### Rétrosignalisation et cantons

- [x] OCC-001 — Modèle multi-sources, validation et persistance de la configuration.
- [x] OCC-002 — Service d'agrégation conservative et gestion de la fraîcheur.
- [x] OCC-003 — Adaptation du feedback R-BUS au service d'occupation.
- [x] OCC-004 — API sécurisée pour les observations externes.
- [x] OCC-005 — Contrats REST/WebSocket, snapshot et sûreté des itinéraires.
- [ ] Tester un redémarrage du serveur lorsque des cantons sont déjà occupés sur le réseau réel.
- [ ] Valider sur le petit réseau les trois sections rouges extérieures et les deux sections rouges intérieures.

### Topologie ferroviaire

Le lot TOP est terminé. Il sépare la connectivité physique des zones de
détection et fournit le modèle, la persistance, les graphes physique et actif,
les requêtes, le pathfinding, les contrats publics, la validation des
itinéraires et les réseaux de référence. La prochaine étape est la localisation
des trains, puis les itinéraires sécurisés par réservation de ressources, puis
la signalisation.

- [x] TOP-001 — Modèle de domaine et validation statique.
- [x] TOP-002 — Persistance SQLite et migration des archives.
- [x] TOP-003 — Graphe physique statique et diagnostics structurels.
- [x] TOP-004 — Connexions actives selon les positions rapportées.
- [x] TOP-005 — Association des blocks aux ressources physiques.
- [x] TOP-006 — Service de requêtes topologiques et pathfinding.
- [x] TOP-007 — API REST, révision WebSocket, CLI et import/export atomique.
- [x] TOP-008 — Validation topologique des définitions d'itinéraires.
- [x] TOP-009 — Fixtures, scénarios et conformité finales.

### Accessoires

Le lot AIG-001 à AIG-010 est implémenté et couvert sans matériel. Les tâches
restantes sont les validations physiques et la préparation de la signalisation.

- [ ] Valider sur z21 réelle l'adressage des accessoires, la durée d'impulsion et la différence entre état de fonction rapporté et position physique.
- [ ] Exécuter AIG-009 sur les bancs z21 et DCC-EX, ajouter les fiches datées et documenter les observations réelles.
- [x] DEX-TURN-001 à 009 : mode DCC-EX déclaré, initialisation explicite et validation logicielle complète.
- [ ] Exécuter [DEX-TURN-010](hardware-tests/turnouts/dccex-declared-DEX-TURN-010.md) : procédure préparée, essais matériels `NOT_TESTED`, détection et banc à confirmer.
- [ ] Préparer les sorties nécessaires au pilotage futur des signaux.

## P2 — Localisation des trains

- [ ] Définir l'identité, la direction et la longueur d'un train localisé.
- [ ] Gérer l'initialisation et l'ambiguïté dans un block couvrant plusieurs ressources.
- [ ] Définir la récupération après feedback absent, contradictoire ou périmé.
- [ ] Valider le modèle sur le plan physique confirmé du petit réseau.

## P2 — Itinéraires et conduite sécurisée

- [ ] Réserver atomiquement les cantons nécessaires à un itinéraire.
- [ ] Définir quand une confirmation physique est obligatoire et une stratégie
  de récupération après succès partiel, sans rollback matériel aveugle.
- [ ] Définir et implémenter la libération progressive ou totale d'un itinéraire.
- [ ] Ajouter un mode de conduite assistée avant l'automatisation complète.
- [ ] Définir les règles de repli en cas de perte de détection ou de centrale.

## P2 — Signalisation SNCF

- [ ] Séparer le calcul d'aspect logique de l'activation électrique des feux.
- [ ] Définir les aspects minimaux : carré, indication rouge adaptée, avertissement orange et voie libre verte.
- [ ] Associer signaux, cantons, aiguillages et itinéraires.
- [ ] Définir l'état sûr des signaux en cas de perte du serveur ou de la centrale.
- [ ] Valider un montage minimal avec z21, Roco 10819 et Lectix LEC000043.
- [ ] Documenter le câblage et les limites électriques avant les essais matériels.

## P2 — Import, export et sauvegarde

- [ ] Ajouter une prévisualisation des imports et définir la stratégie de résolution des conflits.
- [ ] Ajouter des tests de compatibilité ascendante des formats d'archives.

## P2 — Exploitation et livraison

- [ ] Définir le répertoire et la politique de conservation des journaux.
- [ ] Documenter et tester la sauvegarde et la restauration de SQLite.
- [ ] Injecter les informations de version, commit et date dans `dccd`, `dccctl` et `dcc-api-conformance`.
- [ ] Définir une politique de rotation des journaux.
- [ ] Valider les règles de monitoring avec `promtool` et importer les
  dashboards dans une instance Grafana réelle.
- [ ] Publier une première plateforme validée après trois répétitions, un soak
  de six heures et la conservation des preuves décrites dans `PERFORMANCE.md`.

## Différé — Clients natifs

Le développement du client macOS n'est pas engagé pour le moment. Ces tâches
restent volontairement dans le backlog sans bloquer les travaux serveur.

### Client macOS

- [ ] Implémenter le login, le refresh, la révocation et la reconnexion WebSocket.
- [ ] Implémenter la bibliothèque de locomotives et décodeurs.
- [ ] Gérer acquisition, heartbeat, libération, expiration et conflits de lease.
- [ ] Fournir un throttle sûr fondé sur l'état confirmé par le serveur.
- [ ] Afficher puissance, arrêt d'urgence et connectivité `online/degraded/offline`.
- [ ] Désactiver clairement les commandes impossibles lorsque la centrale est hors ligne.
- [ ] Traiter les séquences WebSocket et demander un snapshot en cas de trou.
- [ ] Afficher les cantons et leur occupation.
- [ ] Préparer l'éditeur de réseau.
- [ ] Tester le décodage de toutes les réponses et de tous les événements utilisés.

### Autres clients

- [ ] **P3** Développer un client Linux natif après stabilisation du client macOS.

## P3 — Extensions

- [ ] Automatiser complètement la circulation après stabilisation des itinéraires et de la sécurité.
- [ ] Ajouter un historique durable des événements d'exploitation ; les
  métriques instantanées Prometheus sont déjà disponibles.
- [ ] Supporter de nouvelles centrales derrière l'abstraction existante.
- [ ] Fournir des outils graphiques de diagnostic des événements et séquences.
- [ ] Étudier la conversion ou l'import de plans AnyRail/Raily dans un projet séparé si nécessaire.

## Campagnes matérielles à conserver

Ces campagnes ne doivent jamais être exécutées automatiquement. Elles exigent
une activation explicite, un opérateur présent et un moyen physique de couper
l'alimentation.

- [ ] Couper puis rétablir l'alimentation de la z21 pendant qu'une locomotive roule.
- [ ] Déconnecter le réseau UDP avec retour avant puis après le délai `offline`.
- [ ] Appuyer sur STOP depuis la MultiMaus et vérifier la propagation API/WebSocket.
- [ ] Simuler un court-circuit selon une procédure contrôlée.
- [ ] Tester l'occupation successive et simultanée des cantons du réseau d'essai.
- [ ] Changer un aiguillage avec et sans confirmation de position.
- [ ] Perdre le WebSocket pendant des changements d'état puis vérifier la resynchronisation.
- [ ] Redémarrer le serveur sans redémarrer la centrale.
- [ ] Redémarrer la centrale sans redémarrer le serveur.

Chaque campagne doit consigner la version du serveur, la configuration, le
matériel utilisé, le résultat attendu, le résultat observé et les journaux
pertinents.
