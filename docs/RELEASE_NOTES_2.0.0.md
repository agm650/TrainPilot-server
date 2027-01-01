# TrainPilot-server 2.0.0 — notes préparatoires

**Version non publiée.** Ce document décrit le périmètre logiciel préparé.
Le CHANGELOG sera figé et daté lors de la décision de publication.

## Fonctionnalités principales

- Signalisation configurable : profils logiques et matériels séparés, codes
  DCC étendus personnalisables, DARK manuel et BAL automatique à trois aspects.
- Plusieurs itinéraires par signal, arbitrage et verrouillages, stabilité avant
  ouverture, repli sur données inconnues, reprises et journal causal.
- Aiguillages DCC-EX déclarés : associations locales stables, inventaire et
  réconciliation ciblés, lectures natives, initialisation explicite protégée,
  séquences composées et diagnostics REST/CLI.
- Identification commune des exécutables et du serveur par version/commit/date.
- Distributions complètes contrôlées, configuration d’exploitation et choix
  entre SysVinit, OpenRC et systemd. Fichiers de logs et réouverture sur SIGHUP.
- Sauvegarde à l’arrêt, restauration vérifiée et procédure de retour arrière.

## Compatibilité et migration

**Breaking change SQLite — REF-005.** Les migrations sont désormais embarquées
et versionnées par `PRAGMA user_version`, actuellement **2** (baseline **1**). Le schéma non
versionné de la référence application **1.2.0**, commit
`d3b4e7b7153862e0b32bafbc361b4fed73275b2e`, est adopté sans perte de données.
Les variantes expérimentales antérieures ou modifiées sont refusées ; aucune donnée n'est effacée par la migration. Sauvegarder l'installation arrêtée puis
valider la mise à jour sur une copie. Pour une variante refusée, exporter avec
l'ancien binaire et réimporter dans une base neuve. Les comptes et bindings
locaux exigent la sauvegarde complète, pas seulement le layout. Le retour
arrière utilise le binaire précédent avec sa copie pré-migration.
Voir [la procédure détaillée](SQLITE_MIGRATIONS.md).
Les versions HTTP/événements et les archives restent indépendantes.

HTTP **1.36.0**, Events **1.26.0**, layout **16**, matériel roulant **7**.
Les minimums clients restent HTTP 1.0.0 et Events 1.3.0. Les anciennes archives
layout 1 à 15 restent lisibles ; un client doit tolérer les nouveaux champs
optionnels et consulter les capacités courantes de la centrale.

Avant mise à jour, suivre la [sauvegarde](BACKUP_RESTORE.md). Les migrations
s’appliquent à l’ouverture de la base. Un retour à l’ancien binaire exige la
copie pré-migration, pas la base déjà modifiée. L’installateur conserve le JSON
existant ; comparer ses chemins admin/logs avec l’exemple d’exploitation.

## Rétention et admission des connexions

**Changement de politique — REF-015/023.** Au démarrage puis à 01 h 00 locale,
le serveur supprime les audits de plus de 14 jours, les leases définitivement
libérées depuis 7 jours et les sessions révolues non référencées depuis 7 jours.
Les obligations STOP/OFF et références nécessaires sont protégées. Une archive
pré-purge restaurée et vérifiée précède toute suppression ; ces copies sont
conservées 7 jours. Paramètres et procédure : [rétention](RETENTION.md).
`dccctl maintenance purge` fournit le diagnostic par défaut et l'application
explicite par administrateur. Les logs restent gérés par logrotate.

Les connexions sont limitées par défaut à 3 échecs par couple compte/IP et minute,
3 par IP tous comptes confondus, et 2 vérifications de mots de passe simultanées.
Les deux seuils sont configurables, notamment pour un NAT ; les échecs depuis
une autre adresse ne bloquent plus globalement le compte. Le refus utilise HTTP 429 et
Retry-After. Les sessions existantes restent utilisables. Le transport
WebSocket utilise coder/websocket ; les origines navigateur doivent correspondre
à l'hôte serveur. Les clients natifs sans Origin restent acceptés.

## Mise en service DCC-EX

Le mode brut reste le défaut. Le mode déclaré est explicite et exige une identité
stable d’installation ainsi que le firmware DCC-EX 5.6.6 vérifié par le pilote.
Une reconnexion ou perte de continuité impose une initialisation opérateur :
la lecture de l’état initial d’un objet ne suffit pas. Aucun flush ou mouvement
ne doit être induit par la seule réconciliation. Qualité `station` signifie état
logique central, sans confirmation des lames.

Les accessoires étendus z21 exigent le firmware 1.40 ou supérieur. Les limites
de codes propres aux pilotes restent applicables. Voir les guides de
[signalisation](SIGNALLING.md) et [DCC-EX déclaré](DCCEX_DECLARED_TURNOUTS.md).

## Limites conservées

Les recettes DEX-TURN-010, z21/R-BUS et SIG-019 restent à consigner. Le prototype
ATtiny85 fonctionnel ne qualifie pas à lui seul toute la chaîne serveur/réseau.
SIG-020 et le client macOS restent différés selon les décisions utilisateur.
L’endurance n’est pas comprise dans la préparation de livraison demandée.
Les validations locales ou CI ne constituent pas une preuve mécanique.
