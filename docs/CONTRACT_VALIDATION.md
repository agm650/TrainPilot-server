# REF-021 — Validation des contrats publics

## Référence et décision de dépendance

La référence approuvée de l'application **1.2.0** est
`d3b4e7b7153862e0b32bafbc361b4fed73275b2e`. Les deux fichiers originaux sont
figés dans `tests/contract/testdata/app-1.2.0/`, avec leurs empreintes SHA-256
contrôlées par les tests. Cette référence historique porte HTTP **1.34.0** et
événements **1.26.0**. Les contrats courants sont HTTP **1.36.0** et événements
**1.26.0** ; voir [la table des versions](API_COMPATIBILITY.md#versions-courantes-de-la-préparation-200).
Le numéro de l'application ne renumérote ni les API ni les archives.

Le validateur [jsonschema/v6 v6.0.2](https://pkg.go.dev/github.com/santhosh-tekuri/jsonschema/v6@v6.0.2)
est épinglé. Il fournit la validation JSON Schema des contrats OpenAPI 3.1 et
des payloads AsyncAPI 3 sans interpréteur maison. Son usage est limité aux tests,
via `internal/contracttest`. Aucun binaire serveur ne l'importe, aucune dépendance
d'installation n'est ajoutée. `x/text` suit la version déjà imposée par le graphe
Prometheus. Aucun outil Python, Node ou service externe n'est requis.

Le chargement des schémas est strictement local. Les références entre
`asyncapi.yaml` et `openapi.yaml` se résolvent depuis les ressources chargées ;
toute ressource non fournie est refusée. Les formats date-time/UUID sont vérifiés.

## Couverture exécutée

`TestPublicPayloadsMatchOpenAPIAndAsyncAPI` utilise un vrai serveur HTTP/WS,
l'authentification existante, SQLite et le simulateur. Il vérifie :

- health 200, readiness 503 au démarrage puis 200 ;
- refus anonyme 401, login, refresh, réutilisation refusée du refresh avec le
  code stable `invalid_refresh_token` ;
- inventaire système, locomotives, occupation, signal, état de centrale ;
- routes et aiguillages vides, signalisation non vide ;
- propriétés nullable requises, propriété optionnelle absente, rejet d'un type
  invalide ou d'un nullable requis supprimé ;
- acquisition, throttle transmis, activation refusée sur canton occupé puis
  activation/libération/réservation réussies ;
- validation d'archive invalide et refus d'import ;
- `system.snapshot`, acquisitions et vitesses, occupation, signaux commandés
  et changements d'aspect traversés, échec de commande signal injecté,
  événements de route. Chaque événement reçu pendant ces séquences est validé.

La validation a reproduit `items:null` pour les routes vides. Les handlers routes
et aiguillages normalisent désormais leurs listes vides en `[]`, conformément
aux schémas existants. La référence et les versions publiques restent inchangées.

Tous les schémas composants et tous les payloads messages compilent, y compris
les références inter-fichiers. Les tests d'inventaire, scénarios, conformance et
versions historiques restent en place. Cette sélection n'exécute pas chaque
endpoint ni chaque variante de message ; les autres sorties conservent leurs
tests existants, sans revendication de validation exhaustive de payloads.

## Comparaison de compatibilité

Le comparateur préserve champs, routes, messages, réponses, types, constantes,
valeurs enum existantes et champs requis. Il signale les contraintes nouvelles
ou modifiées. Les champs optionnels, endpoints, messages et valeurs enum ajoutés
sont compatibles selon la politique de repli des clients. Les tests négatifs
retirent un champ, changent type/enum/code, retirent une garantie requise ou
ajoutent une contrainte ; un test positif ajoute un champ optionnel et une enum.
La réponse réelle route 409 est également mutée avec un code inconnu : le schéma
la refuse.

Ce contrôle structurel est conservateur : un changement de contrainte même sûr
peut demander une revue. Il ne décide pas de la compatibilité sémantique d'un
code inchangé. Les réordonnancements d'alternatives ou de paramètres demandent
également une revue. Une rupture volontaire exige décision explicite, version
publique appropriée, note de migration, tests ancien/nouveau, puis remplacement
revue de la référence et de ses empreintes. Ne jamais régénérer celle-ci pour
faire disparaître un échec.

## Archives et CI

Deux documents JSON minimaux figés sont réemballés avec chacun des manifestes
supportés : layout **1 à 16**, matériel roulant **1 à 7**. Chaque cas est importé
dans une base temporaire, réexporté et relu, avec vérification des identifiants,
noms et adresses. Ces fixtures complètent les cas riches existants de topologie,
présentation, aiguillages, fonctions, signaux et limites de version. Elles ne
prétendent pas couvrir chaque fonctionnalité de chaque ancien format.
La rupture du schéma SQLite de REF-005 n'abandonne pas ces formats d'archive.

Les contrôles sont inclus dans les étapes `go test ./...`, pure Go et race de
la CI existante. Aucune récupération Git ni téléchargement de référence n'est
nécessaire pendant les tests. Le serveur de test est limité à cinq secondes
par requête ; les événements attendus ont des limites de taille et de lecture.

```bash
go test ./tests/contract ./cmd/dcc-api-conformance
go test ./internal/api -run '^TestPublicPayloads' -v
go test ./internal/transfer -run '^TestAllSupported' -v
go test -race ./internal/api ./tests/contract ./internal/transfer -run 'TestPublic|TestCompatibility|TestAllSupported' -count=5
```
