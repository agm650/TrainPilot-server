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
- Les sauvegardes automatiques pré-purge sont conservées **7 jours**, selon la décision complémentaire de l'opérateur.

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

## REF-020 — Transport WebSocket maintenu

`coder/websocket` v1.8.17 remplace le framing maison derrière l'adaptateur JSON.
Le protocole conserve la limite agrégée de 1 Mio et la compression désactivée.
Les textes fragmentés sont réassemblés ; les trames malformées sont rejetées.
La vérification d'origine de la bibliothèque reste active (même hôte ou client
natif sans Origin), avec authentification bearer inchangée. Cette restriction
des origines navigateur est documentée dans API_COMPATIBILITY et le changelog.

Une capture de la connexion physique permet d'interrompre le handshake de
fermeture après 250 ms, sans attendre les cinq secondes de la bibliothèque.
Les échéances d'écriture réseau sont réutilisées pour éviter un contexte et un
timer supplémentaires à chaque événement. Les tests couvrent fermeture concurrente,
lecteur/écrivain bloqués, ping/pong, limites exactes, corpus et fuzzing en mémoire.

Les snapshots complets de référence mesurent 16 261, 76 843, 251 472 et 1 112 422
octets pour small/medium/large/xlarge. Ce dernier dépasse la limite historique :
aucune troncature ou nouveau découpage incompatible n'est introduit.

Le benchmark JSON utilise le même test et des connexions TCP locales avant/après,
trois répétitions séquentielles, Go 1.27.5 sur darwin/arm64 Apple M5. Les allocations
passent de 5 à 4 par message ; le coût à 4 Kio passe d'environ 6,3 à 7,1 µs et reste
proche de 37 µs à 64 Kio. Le remplacement n'est pas présenté comme un gain de
débit ; la maintenance et la conformité justifient ce léger coût de transport.
Les mesures du benchmark simulateur de fin de phase complètent ce microbenchmark.

La suite API complète passe sous race detector ; les vérifications globales et
la qualification multiplateforme seront exécutées en fin de phase.

## REF-015a — Admission des connexions

Un limiteur commun dans AuthService applique les seuils validés avant vérification
des credentials. Les tentatives en cours sont réservées pour fermer la course
d'admission, les compteurs glissants sont bornés et expirent avec l'horloge
injectée. Le peer HTTP réel fournit l'IP ; les headers de proxy restent ignorés.
Le nombre de vérifications simultanées est borné sans file d'attente illimitée.
Le KDF, les tokens et les contrôles des sessions ouvertes restent inchangés.

La réponse 429 et Retry-After sont documentés dans OpenAPI 1.35.0 ; les anciens
mappings d'erreurs restent gelés. L'audit agrégé et les métriques distinguent
`rate_limited` sans dimensions utilisateur/IP. Les tests couvrent bornes temporelles,
casse/IP mappées, compteurs saturés, annulation, admission concurrente réelle,
réponses HTTP génériques et emergency STOP d'une session déjà authentifiée.

## REF-015b — Purge sûre des sessions

Le moteur reçoit des lots bornés, un cutoff et un curseur. Seules les sessions
révoquées depuis la rétention, ou dont les deux jetons ont expiré depuis celle-ci,
sont examinées. Les dates historiques à fractions/offsets utilisent la collation
chronologique ; une date illisible interrompt le lot sans suppression partielle.

Les leases de tout état (y compris historiques), réservations et références
d'audit nécessaires protègent la session. Les requêtes HTTP et WebSockets épinglent
leur session jusqu'à la fin des hooks. Une admission est coordonnée avec chaque
lot, sans tenir le verrou pendant toute la connexion. L'attente est annulable et
le lot est borné à 50 ms pour préserver l'admission des commandes de sécurité.

Sélection, revalidation et suppressions sont transactionnelles. Le diagnostic
ne supprime rien ; échecs et rollback annulent le lot. Une issue incertaine reste
signalée. Les tests couvrent bornes, refresh valide, révocation, références,
requête en cours, pagination, idempotence, FK, dates malformées et panne injectée.
Le déclenchement configuré, les sauvegardes et la CLI sont intégrés dans REF-023.
