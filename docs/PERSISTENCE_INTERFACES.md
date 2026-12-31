# Interfaces et unités de travail — REF-027

Les interfaces appartiennent aux consommateurs :

- `service/repository.go` : comptes, authentification, contrôle, occupation,
  locomotives, aiguillages, routes et signalisation ;
- `api/repository.go` : readiness, sessions WS, audit, occupation, layout et CRUD
  des signaux ; l'interface d'entrée HTTP compose uniquement ces besoins ;
- `transfer/repository.go` : layout, matériel roulant et audit des imports.

Railway compose ses facettes locomotive/aiguillage/occupation. Aucun service ne
reçoit une interface reproduisant la totalité du store. Les méthodes exposées
proviennent des usages effectifs, sans SQL générique ni méthode pour un moteur
futur. Les constructeurs conservent leur câblage et acceptent l'adaptateur par
satisfaction structurelle des interfaces.

Les unités de travail exposent des intentions atomiques : création de session
vérifiée et rotation conditionnelle ; transitions conditionnelles de lease ;
réservation/activation de route ; snapshot cohérent de routing ; préparation de
commande/initialisation d'aiguillage ; validation et application d'import.
Leur implémentation termine l'opération atomique avant de retourner. Il n'existe
pas de transaction SQL passée aux consommateurs ni de pseudo-ORM.

Les lectures de préconditions, décisions pures et écritures restent dans les
transactions existantes. Un snapshot est entièrement chargé avant de rendre
la main au coordinateur pour un envoi matériel. Les callbacks d'admission de
route conservent le guard d'occupation et l'update conditionnel, sans E/S de
centrale. Une interface n'élargit ni les locks ni le périmètre transactionnel.

`internal/persistence` porte les valeurs échangées sans handle de DB.
`internal/persistence/faults` porte les sentinelles sans importer de pilote.
Les aliases du store et de la couche SQLite conservent les identités d'erreurs,
les signatures de fixtures et les diagnostics existants. La reconnaissance
des contraintes SQLite quitte Transfer pour l'adaptateur, avec conservation du
texte et de la cause originale. Une contrainte accompagnée d'un rollback échoué
reste un résultat incertain et ne devient pas un simple layout invalide.

La composition serveur ouvre SQLite dans `cmd/dccd` et fournit l'adaptateur à
`internal/application`. Les outils hors ligne et fixtures sont les autres points
de composition explicites. Les services, l'API et Transfer n'importent plus le
store, `internal/sqlite`, `database/sql` ni le pilote modernc.

Les fixtures SQLite partielles peuvent accéder à leur adaptateur pour préparer
des données ou provoquer une panne. Cet accès est explicite dans des helpers
`*_test.go` ; il n'ajoute pas de méthodes aux interfaces de production. Les
fixtures complètes continuent d'employer la composition serveur de REF-007.

Validation : compilation de tous les consommateurs, tests de validation avec un
repository sans pilote, contrainte réelle avec cause conservée, tests historiques
de problèmes HTTP, suites services/API/transfert/store/SQLite et intégration sous
race detector ; suites store/transfert/contrats en CGO=0.
