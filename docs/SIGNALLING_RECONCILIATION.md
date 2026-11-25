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
| Lot_A/SIG-002 | SIG-012 | Logiciel couvert, références du prototype testées ; recette serveur/matériel à compléter dans SIG-019 |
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
