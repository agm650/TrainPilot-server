# Lot E — extensions de signalisation

Référence : `TrainPilot-Signalling-Tickets/lot-E`, backlog du 17 novembre 2026.
Les SIG-021 à SIG-024 sont distincts du nouveau backlog `trainpilot_tickets`.
Version cible : serveur 2.0.0. La recette complète SIG-019 reste ouverte.
Les validations logicielles ci-dessous ne clôturent aucune recette physique.

## SIG-024 — cibles complexes

Le catalogue fournit `DECORATIVE_9`, modifiable avant sa création par l'API.
Il contient une cible, neuf lampes blanches en grille, DARK et ALL. DARK est
le repli ; ALL est une indication manuelle de rôle `other`. Aucun ruleset
automatique ni autorité de mouvement ne découle d'un profil décoratif.
Les protections existantes des commandes manuelles restent applicables.

Chaque lampe possède un identifiant, une cible, une couleur et une position
optionnelle `{x,y}` dans sa cible. Les coordonnées du signal sur le réseau
restent indépendantes. Plusieurs cibles peuvent partager un profil et son
adresse, dans la limite globale de neuf lampes. Un aspect déclare explicitement
sa combinaison ; les lampes omises sont éteintes. Les identifiants inconnus,
doublons et états invalides sont refusés.

Un profil matériel peut déclarer :

```json
{"id":"CUSTOM_9","name":"Décodeur neuf feux",
 "aspectCodes":{"DARK":3,"COMBINED":27},
 "capabilities":{"maxLights":9,"maxTargets":2,"flashing":true}}
```

Les associations de l'endpoint relient les aspects logiques à ces fonctions.
Les codes restent explicites. Les capacités sont déclarées par l'installateur,
sans découverte automatique du matériel. Le serveur rejette les profils qui
dépassent les nombres déclarés de lampes ou de cibles. Il refuse `flashing`
lorsque le décodeur déclare ne pas le supporter. Le code DCC choisi doit lancer
le clignotement dans le firmware : le serveur ne génère pas de temporisation
des lampes. Une capacité omise conserve les anciens mappings et reste inconnue.
Modifier les codes ou capacités d'un décodeur utilisé exige une copie.

HTTP 1.29.0, Events 1.21.0 et archives layout 13 portent ces champs optionnels.
Les formats layout 1..12 restent lisibles. Les nouveaux champs sont refusés
sous un ancien manifeste. Les types BAL et leurs codes restent inchangés.

Tests : modèle neuf feux et deux cibles, combinaison/clignotement, refus des
capacités insuffisantes et codes dupliqués, API réelle et aller-retour SQLite
et archive. Recette électronique : hors périmètre serveur, non exécutée.

Validation SIG-024 : `go test ./...` et `go test -race ./...` réussis,
1 501 tests dans 37 packages. `go vet ./...` et `git diff --check` réussis.
Les cinq archives de benchmark sont régénérées au format 13.
