# Phase 4 — Métier, cycle de vie et persistance

Branche conservée : `refactoring/phase-1`. Commits isolés par ticket ou sous-lot.
La CI est consultée à la fin de la phase, à intervalles de cinq minutes.
Un job Apple Silicon annulé par GitHub reste sans relance automatique.

Décisions approuvées : SQLite seul ; contrats publics conservés ; transfert
hors ligne vers une cible vide pour la même installation ; historique et
références préservés, sessions révoquées, états runtime invalidés. Une lease
active/stopping ou une obligation STOP/OFF restante interdit le transfert.
L'arrêt coordonné aura un budget global `shutdown.timeout`, par défaut `10s`.
Le délai du gestionnaire de service doit rester supérieur à ce budget.

## REF-006 — Séparation route/layout

Les opérations et le prédicat SQL de route restent dans `store/routes.go`.
L'export, l'import, les ressources d'import et la persistance des aiguillages
sont déplacés dans des fichiers dédiés du même package. Signatures, SQL,
transactions, ordre des écritures et appels de guards sont conservés.

`RouteBlocksOccupied` reste un helper historique utilisé uniquement par ses
tests. Il lit le booléen persistant et ne représente ni UNKNOWN ni la fraîcheur.
Il est conservé pour ce déplacement sans changement fonctionnel. L'autorité
d'occupation des admissions reste `OccupancyService`.

Validation : suites store/transfer/contrats, pure Go et race detector ciblés ;
les vérifications globales sont exécutées après les tickets de la phase.
