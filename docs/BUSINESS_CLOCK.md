# Horloge métier — REF-008, incrément de phase 3

La signalisation accepte `SetClock` avant `Start`, avec `clock.Fake` et son
`WaitUntil` annulable. Aucun réglage d'horloge n'est exposé par l'API.
Sans injection, `time.Now` conserve sa composante monotone. Les durées de
production restent inchangées.

| Usage | Source de temps |
| --- | --- |
| Stabilité d'ouverture, règles déclaratives | Horloge métier injectable |
| Retry signal, retry de lecture d'aiguillage, refresh optionnel | Horloge métier injectable |
| Espacement des ouvertures de resynchronisation | Même horloge, `WaitUntil` annulable ; STOP exempté |
| Leases et occupation | Horloges déjà injectables, conservées |
| Fences comparées aux observations des pilotes | Temps réel, domaine des `ObservedAt` matériels |
| Deadlines de commande, sockets et annulation I/O | Contextes et timers réels |
| Durée Prometheus, logs, journal d'événements et progression des workers | Temps réel |
| Réveil périodique du worker | Ticker réel de 100 ms ; les tests appellent explicitement `reconcile` après une avancée |
| Synchronisation des tests ciblés | Événements publiés, mutex et canaux ; timeout réel uniquement contre un blocage |

Les tests vérifient 499/500 ms, la restriction immédiate, le premier retry à
250 ms, son doublement jusqu'à 2 s, le pacing de 50 ms et son annulation.
L'horloge figée ne peut retenir ni STOP ni un timeout de transport.
Les tests réseau et de reconnexion gardent leurs véritables attentes I/O.
Le polling existant des autres scénarios reste une coordination d'intégration ;
sa généralisation relève des extractions de phase 4.

Mesure locale du 30 décembre 2026, même machine et cache Go, paquet service,
20 répétitions : les trois tests historiques opening/recovery/resync passent
en 6,848 s avant l'injection. Après modification, ces tests et les deux nouveaux
tests d'horloge passent en 0,788 s, puis en 6,118 s avec `-race`.
Ce résultat qualifie ce sous-ensemble ; il ne prédit pas la durée de la CI Intel.

```bash
go test ./internal/service -run 'TestSignal(Clock|RecoveryRetries|ResyncPacing|OpeningStability)' -count=20
go test -race ./internal/service -run 'TestSignal(Clock|RecoveryRetries|ResyncPacing|OpeningStability)' -count=20
```
