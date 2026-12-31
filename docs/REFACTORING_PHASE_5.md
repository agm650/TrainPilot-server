# Phase 5 — Robustesse et exploitation

Branche : `refactoring/phase-1`. Un commit par ticket ou sous-lot.
La CI sera consultée seulement en fin de phase, toutes les cinq minutes.
Un job Apple Silicon annulé par GitHub ne sera pas relancé automatiquement.
Les essais matériels nécessitent un banc autorisé ; aucun matériel réel n'est
utilisé pendant cette implémentation.

## Décisions validées

- REF-020 : remplacer le transport WebSocket maison par une bibliothèque Go maintenue, avec compatibilité des clients et builds sans CGO. Mesurer les performances ; aucun gain présumé.
- REF-015a : 3 échecs/minute par compte, 20 par IP et 2 vérifications de mots de passe simultanées ; paramètres configurables.
- REF-015b/023 : sessions révolues non référencées 7 jours, audit 14 jours, leases définitivement libérées 7 jours. Les 14 jours remplacent les 90 jours retenus en phase 2.
- Nettoyage après migration au démarrage puis à 01 h 00 locale, en ligne par petits lots, sans chevauchement. Protéger les références, réservations et obligations STOP/OFF.
- `dccctl maintenance purge` : catégories sélectionnables et durée personnalisée pour une invocation. Diagnostic par défaut et application explicite par administrateur. Même moteur que le nettoyage automatique.
- Logs fichiers : logrotate. Sauvegardes et archives ont une politique distincte.

## REF-011 — Codecs Z21 purs

`codec_encode.go` possède les encodeurs LAN/X-BUS, conversions d'adresses et
paquets d'accessoires. `codec_decode.go` décode les records LAN, les groupes
R-BUS, statuts, firmware et observations d'accessoires, sans connexion ni horloge.
Les observations pures restent sans date ; le driver ajoute la date de réception.

Le driver conserve sockets, health, générations, verrous, waiters et publications.
La politique antérieure reste inchangée : une longueur incohérente interrompt le
datagramme, un checksum X-BUS invalide saute seulement le record concerné ; les
records LAN inconnus complets comptent encore pour la health sans inventer
d'observation. Le payload décodé emprunte le buffer UDP et n'est pas conservé.

Validation : paquets golden, concaténation/troncature, deux groupes R-BUS complets,
observations typées et tests UDP existants. La recette matérielle reste distincte.

## REF-012 — Fuzzing des protocoles et imports

Cinq cibles natives Go couvrent les records LAN, observations typées Z21,
framing DCC-EX avec lectures fragmentées, parsing des aiguillages et archives
layout/matériel roulant. Aucun transport de centrale n'est ouvert. Le test
d'import utilise SQLite temporaire et compare les données métier avant/après
validation ou rejet, avec contrôle des clés étrangères. L'audit d'un refus
reste un effet attendu distinct des données métier.

Les campagnes bornent taille d'entrée et parallélisme. Les seeds passent via
`go test` normal sur chaque plateforme ; le job Ubuntu `fuzz-smoke` exécute
chaque cible pendant 10 secondes, sans multiplier ce coût sur macOS Intel.
Les failures sont archivées et leurs corpus réduits doivent être commités avec
une régression et un correctif documenté. Aucun crash absent pendant un run court
ne constitue une preuve de robustesse complète.

Exemple de campagne locale plus longue (une cible par commande) :

```bash
go test ./internal/station/z21 -run '^$' -fuzz '^FuzzLANRecords$' -fuzztime=5m -parallel=2
go test ./internal/station/dccex -run '^$' -fuzz '^FuzzSplitFrames$' -fuzztime=5m -parallel=2
go test ./internal/transfer -run '^$' -fuzz '^FuzzArchiveImports$' -fuzztime=5m -parallel=2
```

Les cibles WebSocket relèvent de REF-020.
