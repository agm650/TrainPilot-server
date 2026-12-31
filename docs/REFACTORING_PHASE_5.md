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
