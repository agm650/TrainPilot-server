# DEX-TURN-010 — Recette des aiguillages DCC-EX déclarés

**Statut global : `NOT_TESTED`.** Procédure préparée le 28 novembre 2026.
Aucun essai physique n’a été réalisé lors de cette préparation. Le matériel,
les adresses et la disponibilité de la détection restent à confirmer.

La base logicielle DEX-TURN-009 est le commit `8bce8c6`. Relever le commit
réellement utilisé lors de chaque campagne. La
[matrice logicielle](../../DCCEX_DECLARED_TURNOUT_SCENARIOS.md) ne remplace
pas les observations demandées ci-dessous.

## Préparation de la campagne

Reprendre les conditions électriques et mécaniques du
[guide commun](README.md#1-sécurité). Copier cette fiche sous un nom daté
lors du premier essai et conserver les lignes non exécutées à `NOT_TESTED`.
Les essais doivent être déclenchés explicitement, un par un, par l’opérateur.
Aucun script de tests Go, CI ou conformité passive ne doit ouvrir le banc.

Sauvegarder la base SQLite locale, le layout et la configuration de centrale
avant les modifications du banc. Identifier la provenance des objets gérés.
Les archives layout n’exportent pas cette propriété locale. Ne pas enregistrer
de jetons, mots de passe ou fichiers d’authentification dans cette fiche.

| Information à relever | Valeur réelle |
| --- | --- |
| Date / opérateur | Non renseigné |
| TrainPilot : version et commit | Non relevé ; référence logicielle préparée : `8bce8c6` |
| OS, machine et liaison réseau | Non renseigné |
| Carte centrale / interface TCP / firmware | Non renseigné ; identité logicielle requise : DCC-EX **5.6.6** |
| Options de compilation influençant les accessoires / polarité | Non relevées |
| Décodeur accessoire et firmware | Non renseigné |
| Actionneur mécanique ou charge électrique | Non renseigné |
| Alimentation / limites d’activation du décodeur | Non renseigné |
| Détecteur d’occupation, câblage et provider | Disponibilité non confirmée |
| Moyen de capture TCP et des paquets DCC | Non renseigné |
| Observation mécanique indépendante | Non renseignée |
| `station.dccexTurnoutIdentity` du banc | À choisir pour cette installation isolée |
| `station.offlineAfter` / `turnout.confirmationTimeout` | À relever dans le fichier utilisé |
| Séquence composée et `waitAfterMs` par étape | À relever si appareil composé |
| Références des captures sans secrets | Aucune |

Le firmware relevé doit correspondre à l’identité vérifiée par le pilote. Une
version inconnue ou différente de 5.6.6 doit rester refusée ; elle n’est pas
qualifiée par cette campagne sans une évolution logicielle distincte.

### Disponibilité de la détection

L’initialisation publique exige des cantons explicitement associés à l’aiguillage
et connus libres par une source opérationnelle. En l’absence de détection fiable,
les essais de diagnostic, inventaire et reconnexion peuvent vérifier le maintien
restrictif. L’initialisation, les mouvements déclarés et les itinéraires restent
`NOT_TESTED`. Ne pas injecter artificiellement `free` pour contourner ce contrôle.
Une autre source indépendante réellement opérationnelle peut être documentée.

Le prototype ATtiny de signalisation ne constitue pas, à lui seul, un banc de
décodeur d’aiguillage ou une détection d’occupation DCC-EX qualifiée.

## Configuration et observations

Activer le mode dans une configuration de banc dédiée, en reprenant le
[guide d’exploitation](../../DCCEX_DECLARED_TURNOUTS.md). Les paramètres
`dccexTurnoutMode: "declared"` et `dccexTurnoutIdentity` sont requis. MAIN reste
sous le contrôle explicite de l’opérateur.

Avant de commander, relever les associations avec le CLI déjà authentifié :

```text
dccctl [options de connexion] turnouts --diagnostics
dccctl [options de connexion] turnouts
dccctl [options de connexion] turnout T1 --positions
```

`T1` est un exemple à remplacer par l’ID réel. Les commandes d’action, à utiliser
uniquement dans l’essai correspondant, sont :

```text
dccctl [options de connexion] turnout T1 straight --initialize
dccctl [options de connexion] turnout T1 diverging
```

Remplacer aussi les positions par celles retournées par `--positions`. Pour un
composé inconnu, vérifier sa `initializationSequence` validée et ses attentes.
Le retour `station` confirme l’état logique ciblé de la centrale ; vérifier
séparément les lames. Une cible identique doit émettre à nouveau la commande
native, même si aucun mouvement mécanique supplémentaire n’est visible.

| Aiguillage / endpoint | ID objet central | Adresse créée / souhaitée | Adresse constructeur | Inversion | Position / sortie observée |
| --- | ---: | --- | --- | --- | --- |
| À renseigner | À renseigner | À renseigner | À renseigner | À renseigner | Non observée |

Capturer, avant et après chaque transition :

- GET `/api/v1/station/status`, `/api/v1/turnouts` et `/api/v1/turnouts/diagnostics` ;
- GET `/api/v1/blocks`, les diagnostics `/blocks/{id}/occupancy-sources` et
  `/signals/{id}/journal` pour les ressources concernées ;
- les événements de `/api/v1/events`, puis un nouveau snapshot après reconnexion ;
- les commandes TCP, les sorties DCC et l’observation mécanique indépendante.

Les routes des deux derniers diagnostics sont relatives à `/api/v1` et exigent
les permissions d’exploitation appropriées. Les logs de feedback détaillés restent
optionnels (`--log-feedback` ou `diagnostics.logFeedback`). Relever les versions
réellement utilisées dans `/api/v1/system/info` et le manifeste d'export.
La préparation courante porte HTTP **1.36.0**, Events **1.26.0** et layout **16** ;
vérifier la [table des versions](../../API_COMPATIBILITY.md#versions-courantes-de-la-préparation-200)
avant la campagne. La référence historique `8bce8c6` portait HTTP 1.27.0,
Events 1.20.0 et layout 12. Aucun résultat matériel n'est déduit de ces versions.

## Essais à exécuter

Une réponse `<O>`, une écriture TCP réussie ou une valeur initiale de centrale
ne suffisent pas à valider la réception DCC ou la mécanique.

| N° | Manipulation explicite | Résultat attendu dans TrainPilot / sur le protocole | Observation mécanique ou électrique | Statut |
| --- | --- | --- | --- | --- |
| 1 | Activer le mode déclaré et attendre la préparation | Associations stables ; créations manquantes ciblées ; `initialization_required`, jamais `ready` sur simple valeur initiale | Aucune sortie déplacée par la seule préparation | NOT_TESTED |
| 2 | Avec cantons réellement libres, initialiser puis commander les deux positions | `<T id state>` et lecture ciblée ; position connue, qualité `station` ; adresses/inversions correctes | Relever paquet reçu, sortie réellement activée et lames | NOT_TESTED |
| 3 | Redémarrer seulement TrainPilot, centrale conservée | Mêmes IDs ; objets conformes conservés ; position inconnue jusqu’à initialisation explicite | Aucun mouvement pendant le redémarrage | NOT_TESTED |
| 4 | Retirer Ethernet ; attendre degraded puis offline ; reconnecter sans manœuvrer | Invalidation, notifications/snapshot inconnus ; nouvelle préparation sans réinitialisation automatique ; signal restrictif | Aucun mouvement, remise sous tension ou rejeu de vitesse implicite | NOT_TESTED |
| 5a | Redémarrer DCC-EX avec les objets restaurés | État restauré non utilisable avant initialisation explicite | Relever l’état central initial et la position réelle séparément | NOT_TESTED |
| 5b | Redémarrer une configuration de banc prévue avec objets gérés absents | Recréation ciblée aux IDs réservés ; objets étrangers préservés | Aucun déplacement lié à la création ; consigner l’état logique par défaut | NOT_TESTED |
| 6 | Lire un objet recréé, puis demander explicitement l’initialisation | Les seules lectures gardent `unknown` ; l’action réussie produit au mieux `station` | Observer séparément l’activation explicite | NOT_TESTED |
| 7 | Préparer un objet étranger / une définition contrôlée incompatible sur le banc isolé | Diagnostic `definition_conflict`, aucune adoption/modification ; indépendants disponibles | Vérifier l’objet étranger avant/après | NOT_TESTED |
| 8 | Couper seulement la puissance DCC puis la rétablir, serveur et centrale allumés | Initialisation invalidée, nouvelles observations nécessaires, aucune ouverture périmée | Aucun mouvement ou retour en vitesse implicite | NOT_TESTED |
| 9a | Couper la liaison pendant une préparation ou une commande | Échec/état partiel inconnu ; aucune confirmation fabriquée ni rejeu ; création ambiguë non adoptée | Relever les sorties effectivement activées avant la coupure | NOT_TESTED |
| 9b | Essayer un appareil composé disponible | Séquence/vecteurs conformes, position complète uniquement, arrêt sûr après échec partiel | Distinguer validation électrique et mécanique du composé | NOT_TESTED |
| 9c | Déclencher STOP ou voie OFF pendant une lecture sans réponse | Commande de sécurité envoyée sans attendre la fin du timeout de lecture | Relever l’ordre des paquets et le délai | NOT_TESTED |
| 10 | Avec détection opérationnelle, tester occupation et itinéraire actif | Canton occupé/inconnu restrictif ; récupération après réinitialisation, nouvelle validation d’itinéraire et lectures fraîches | Confronter train réel, détecteur, lames et signal | NOT_TESTED |
| 11 | Initialiser sur cible identique ; recommencer en zone occupée, inconnue ou avec route active | Cible identique réémise seulement sur action explicite autorisée ; refus de sécurité sans action de sortie | Contrôler le paquet de cible identique et l’absence de paquet sur refus | NOT_TESTED |

Pour 5b/7, préparer les objets de test par une intervention de maintenance
identifiée, sur des adresses réservées au banc. TrainPilot ne doit envoyer ni
flush global, ni `<E>` de sauvegarde, ni `<e>` d’effacement. Ne pas supprimer
une définition étrangère pour faire réussir la recette. Le firmware peut avoir
ses propres écritures EEPROM ; les relever sans les confondre avec une commande
de sauvegarde émise par TrainPilot.

## Mesures de reprise

La politique stricte impose une initialisation opérateur après perte de continuité.
Séparer le délai automatique de préparation du temps d’attente de cette action.

| Repère | Horodatage observé | Source de preuve |
| --- | --- | --- |
| Coupure physique | Non relevé | Opérateur / capture |
| Première détection degraded | Non relevé | Événement / statut |
| Invalidation de la position | Non relevé | REST / événement |
| Retour de communication online | Non relevé | TCP / statut |
| Fin de préparation, initialisation requise | Non relevé | Diagnostic |
| Début / fin de l’initialisation explicite | Non relevé | CLI / TCP / diagnostic |
| Itinéraire revalidé / aspect commandé | Non relevé | Route / journal signal |

Relever les écarts et les comparer aux paramètres réels. Ne pas conclure à une
récupération lente parce que l’opérateur n’a pas encore réinitialisé. Une coupure
Ethernet silencieuse peut être détectée différemment d’une fermeture TCP simulée.

## Compte rendu et clôture

Pour chaque essai, noter `PASS`, `FAIL` ou `NOT_TESTED`, avec versions, références
de captures, résultat central et observation électrique/mécanique distincts.
Associer chaque défaut reproductible à un ticket de correction séparé.

**Résultat à ce jour : aucun essai exécuté, aucune qualification matérielle.**
La préparation documentaire est terminée. DEX-TURN-010 reste ouvert jusqu’aux
observations réelles ; les parties sans matériel/détection restent non testées.
Mettre alors à jour cette fiche datée, le guide, le backlog et le CHANGELOG avec
le périmètre effectivement observé.
