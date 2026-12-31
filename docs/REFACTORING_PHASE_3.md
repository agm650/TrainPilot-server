# Phase 3 — Garde-fous et migrations SQLite

Validation locale du 31 décembre 2026, Go 1.27.5, macOS ARM64.
Branche conservée : `refactoring/phase-1`. Un commit par ticket.

| Ticket | Livraison |
| --- | --- |
| REF-008 | Horloge métier de signalisation injectable, délais de transport et fences réels conservés ; [qualification](BUSINESS_CLOCK.md). Généralisation coordonnée avec les extractions de phase 4. |
| REF-018b | Qualification des pannes réelles SQLite, élimination des connexions après rollback incertain, invalidation de l'occupation en panne de lecture ; [matrice](SQLITE_RUNTIME_FAILURES.md). |
| REF-019 | Modèles indépendants, graines et corpus de régression ; vérifications après transition et reconnexions WS ; [campagnes](DOMAIN_INVARIANTS.md). |
| REF-021 | Schémas appliqués aux réponses HTTP/WS réelles, comparaison avec la référence approuvée, toutes les versions d'archive relues ; [couverture](CONTRACT_VALIDATION.md). |
| REF-005 | Schéma embarqué version 1, adoption sans perte de la référence application 1.2.0, refus explicite des variantes expérimentales ; [migration et restauration](SQLITE_MIGRATIONS.md). |

## Contrôles locaux

- `go test ./...` : PASS.
- `CGO_ENABLED=0 go test ./...` : PASS.
- `go test -race -count=1 -timeout=10m ./...` : PASS ; API 219,680 s,
  service 72,864 s pendant cette exécution.
- `go vet ./...`, formatage et `git diff --check` : PASS.
- Horloges ciblées : 20 répétitions normales et avec race detector.
- Invariants : 9 000 transitions générées plus corpus ; répétitions et WS avec race.
- Contrats : cinq répétitions avec race, puis 20 passages du scénario HTTP/WS
  après isolation de son injection d'erreur sur STOP.
- SQLite/store/backup : cinq répétitions avec race, intégrité, FK et reprise.
- Quatre exécutables compilés sans CGO pour macOS ARM64/AMD64 et Linux
  ARM64/AMD64/386. Les binaires Linux sont statiques. Seule l'exécution native
  macOS ARM64 est qualifiée ici ; la compilation ne prouve pas le runtime 386.
- Promtool 3.5.0 natif : 24 recording rules, 11 alertes soak, huit alertes
  d'exploitation et leurs tests PASS. Le lancement Docker du provisioning
  Grafana/Loki n'est pas disponible localement ; ses contrôles CI sont conservés.

## Benchmark simulateur

Les quatre binaires autonomes ont été construits dans `/tmp/trainpilot-phase3-bin`.
Le script existant `benchmark-ci-smoke.sh` utilise une base neuve isolée et le
simulateur. Rapports locaux dans `/tmp/trainpilot-phase3-smoke` : smoke 30 s,
reconnexion 15 s, resynchronisation 10 s. Les profils qui n'exercent pas un
invariant le conservent explicitement `NOT_OBSERVED`.

Le smoke utilise les mêmes profil, fixture et graine 650 que la baseline
archivée du run CI 52705154351. Les trois opérations throttle/function/heartbeat
conservent zéro erreur inattendue. Les mesures de latence Linux CI et macOS ARM64
ne constituent pas une comparaison sur matériel identique ; aucun gain de
performance STOP/OFF n'en est déduit. Les tests de priorité, panne DB et obligations
persistantes conservent les budgets validés en phase 1.

## Décisions et limites

La référence approuvée `d3b4e7b7153862e0b32bafbc361b4fed73275b2e` reste distincte
des versions de contrats et du numéro SQLite. La rupture SQLite figure dans les
notes préparatoires de livraison. Aucune base réelle n'a été ouverte ou modifiée.
Aucun matériel, purge, moteur distant ou dépendance d'exploitation n'est activé.
Les nouvelles vérifications sont en Go ; aucun nouveau script Python n'est ajouté.

Les recettes physiques pertinentes restent à exécuter sur un banc autorisé.
Les campagnes bornées ne prouvent pas tous les ordonnancements possibles.
La généralisation des horloges, frontières et contrats suit les phases suivantes.

Le contrôle GitHub intervient après le commit final de la phase, par
interrogations espacées de cinq minutes. Son résultat est rapporté dans le compte
rendu de livraison ; les compilations locales ne remplacent pas cette validation.
