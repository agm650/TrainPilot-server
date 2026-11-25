# Réconciliation du nouveau lot A — 25 novembre 2026

Source : `Downloads/trainpilot_tickets/README.md` et `Lot_A/SIG-001..003.md`.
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
| Lot_A/SIG-002 | SIG-012 | Réconciliation à compléter |
| Lot_A/SIG-003 | SIG-012, SIG-008, SIG-011 | Réconciliation à compléter |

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
