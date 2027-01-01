# Ancrage graphique des signaux — contrat livré

Statut : **implémenté côté serveur**. Date : 29 novembre 2026.
Référence : `trainpilot_tickets/Lot_C/LAY-001`, avec LAY-002 et LAY-003.
Contrats d'introduction : HTTP **1.34.0**, Events **1.26.0**, archive layout **16**.
Les [versions courantes](API_COMPATIBILITY.md#versions-courantes-de-la-préparation-200)
sont suivies séparément ; la livraison 2.0.0 reste en préparation.

## Décisions confirmées

- Le signal suit automatiquement sa section lorsque le dessin change.
- Sa position relative et son décalage latéral sont conservés.
- Supprimer une section logique supprime aussi les signaux qui y restent liés.
- Une API dédiée enregistre le dessin, avec droits administrateur et révisions.

L'ancrage vise une **section logique entière** (`trackSectionId`). Il ne vise
pas un indice dans le tableau des segments graphiques. Une conversion droite /
courbe ou une subdivision du dessin conserve ainsi l'ancrage.

## Données et responsabilités

Les trois niveaux actuels sont conservés :

| Niveau | Données |
| --- | --- |
| Définition du signal | `layout.signals[]` : profil, placement logique, canton, aval, mode et endpoint |
| Présentation | `layout.presentation.signals[]` : symbole, ancrage et coordonnées résolues |
| État courant | Aspect calculé, souhaité, envoyé, rapporté et qualité du rapport |

Le sens logique reste `signals[].placement.entryNodeId`. Il doit être une
extrémité de `placement.trackSectionId`. Une rotation du symbole ne modifie
jamais ce sens. L'ancrage ne donne aucune position physique de train.
Les états courants ne sont pas enregistrés dans l'archive de configuration.

## Format d'un symbole

Exemple pour une section horizontale allant de `(0,0)` à `(200,0)`. Le signal
est orienté depuis son extrémité A. Sa position résolue est `(70,12)`.

```json
{
  "signalId": "signal-1",
  "x": 70,
  "y": 12,
  "rotationDegrees": 0,
  "mirrored": false,
  "anchor": {
    "kind": "track-section",
    "trackSectionId": "section-1",
    "positionRatio": 0.35,
    "lateralOffset": 12,
    "rotationOffsetDegrees": 0
  }
}
```

| Champ de `anchor` | Contrat |
| --- | --- |
| `kind` | Valeur unique `track-section` pour cette version |
| `trackSectionId` | Section existante, identique au placement logique du signal |
| `positionRatio` | Nombre entre 0 et 1 inclus, mesuré sur la longueur du tracé depuis A vers B |
| `lateralOffset` | Décalage signé, en `layout-units`, indépendant du zoom |
| `rotationOffsetDegrees` | Rotation visuelle ajoutée à l'orientation du sens logique |

Tous les champs de l'objet `anchor` sont requis. Les nombres doivent être finis.
`positionRatio` est une fraction de longueur graphique. Ce n'est ni le paramètre
`t` d'une Bézier, ni une distance en millimètres du réseau réel.

Pour un symbole libre, `anchor` vaut `null`. `x`, `y`, `rotationDegrees` et
`mirrored` gardent alors leur sens actuel. Le serveur ne crée pas d'ancrage
en déduisant arbitrairement une voie depuis les coordonnées.

Pour un symbole ancré, l'objet `anchor` fait autorité. Le serveur recalcule
`x`, `y` et `rotationDegrees`. Les valeurs entrantes de ces trois champs sont
des valeurs provisoires, ignorées lors du calcul. La réponse les remplace
toujours par les valeurs recalculées depuis l'ancrage enregistré.
Le client utilise cette réponse comme état publié.

`mirrored` reste un réglage visuel explicite. Il ne change ni le sens logique,
ni le signe du décalage, ni le mapping DCC. La réflexion du symbole s'applique
sur son axe local Y avant sa rotation. Son origine est le point d'ancrage du
symbole, pas le bord de son cadre visuel.

Chaque symbole conserve son propre ancrage. `mainSignalId` associe un TID à
sa cible principale ; il ne crée pas implicitement de parent graphique.

## Géométrie commune au serveur et à macOS

Le repère visuel est celui du canvas : X vers la droite, Y vers le bas.
L'angle 0 pointe vers +X. Les angles positifs tournent dans le sens horaire
à l'écran. Les positions absolues existantes restent inchangées.

Le tracé commence à la position du nœud A. Il suit les segments `line` et
`cubic`, dans leur ordre, jusqu'au nœud B.

Pour un ancrage :

1. Calculer la longueur graphique totale `L` de la section.
2. Placer le point `P` à la distance `positionRatio * L` depuis A.
3. Déterminer la tangente unitaire `T = (tx, ty)` orientée de A vers B.
4. Appliquer le décalage : `Q = P + lateralOffset * (-ty, tx)`.
5. Calculer l'angle de T. Ajouter 180° si l'entrée logique du signal est B.
6. Ajouter `rotationOffsetDegrees`. Normaliser l'angle résolu dans `[0,360)`.

Un décalage positif place donc le symbole à droite du parcours A vers B.
Changer le sens logique tourne le symbole de 180°, sans le déplacer de côté.
La commande « pivoter le symbole » modifie le décalage angulaire visuel.
La commande « changer le sens logique » modifie `entryNodeId` dans la définition.

À une jonction anguleuse entre segments, la tangente sortante est utilisée.
À l'extrémité B, la tangente entrante est utilisée. Les portions de longueur
nulle sont ignorées. Une tangente instantanée nulle utilise la direction de la
portion non nulle suivante ; à la fin, celle de la portion précédente.
Un tracé entièrement dégénéré est refusé pour un signal ancré.

La méthode numérique d’intégration des courbes est libre. Les
[fixtures communes](fixtures/signal-anchor-geometry.json) vérifient les positions
à 0,01 `layout-unit` près et les angles à 0,1°
près. Le serveur utilise une intégration adaptative de longueur d’arc. Il refuse
une géométrie dont le calcul borné ne converge pas.
Il fournit les coordonnées publiées faisant autorité. Le client
peut calculer un aperçu local pendant le glisser-déposer.

Une subdivision géométriquement équivalente conserve la position. Si la forme
ou la longueur change, la fraction de longueur reste la même. La distance
absolue depuis A peut donc changer. Aucune projection vers une autre section
n'est automatique.

Permuter A et B est une modification de topologie. Pour conserver le même
ancrage physique en inversant aussi le tracé, l'éditeur transforme
`positionRatio` en `1-positionRatio` et inverse `lateralOffset`.

## Validation et suppression

Le serveur valide le document final, après application de l'édition :

- Le signal, sa section, ses extrémités et son tracé graphique existent.
- L'ancrage et le placement logique ciblent la même section.
- Le tracé possède une longueur non nulle et une tangente résoluble.
- Un signal possède au plus un symbole dans la présentation.
- Les références d'aval, d'itinéraire et de cible principale restent valides.

Une erreur annule l'enregistrement entier. Aucun détachement ou déplacement
vers une voie voisine n'est effectué pour « réparer » une référence.

Supprimer une **section logique** supprime les signaux qui y restent implantés,
leurs symboles et les indicateurs qui restent associés à ces signaux. Une
réaffectation explicite dans la même édition peut conserver un signal, si
toutes ses références finales sont valides.

La cascade concerne les sections existantes réellement supprimées. Une nouvelle
référence vers une section inexistante reste une erreur de validation. Elle
n'entraîne pas l'effacement silencieux du nouveau signal mal configuré.

La suppression ne doit pas convertir arbitrairement l'aval d'un autre signal
en limite terminale. Si un signal conservé référence un signal supprimé,
l'éditeur doit aussi modifier cet aval. Sinon, la publication est refusée.
La même règle s'applique aux itinéraires devenus invalides. Le serveur ne
supprime pas automatiquement d'autres portions du réseau pour résoudre cela.

Cette suppression logique reste une publication de configuration du circuit.
Elle ne passe pas par l'API de dessin seule. Le serveur retire les anciens
endpoints avec leurs anciens aspects de repli avant d'effacer leurs définitions.
Un échec conserve la configuration publiée. Un envoi réussi ne confirme pas
l'état physique. Plusieurs envois matériels ne sont pas une transaction : un
échec tardif peut laisser des signaux déjà ramenés au repli.

Supprimer uniquement un tracé graphique, en conservant sa section logique,
ne supprime aucun signal métier. L'édition est refusée tant qu'un ancrage
utilise ce tracé. Il faut conserver le tracé ou détacher explicitement le symbole.
Supprimer uniquement un symbole laisse le signal métier en fonctionnement.

Dans l'éditeur, l'action « supprimer le signal » doit donc retirer sa définition
et son symbole par la publication de configuration. Une éventuelle action
« masquer le symbole » doit être distincte. Une simple omission dans le PUT
graphique ne constitue pas une suppression métier.

La validation d’archive annonce les suppressions calculées, avant import,
dans un champ additif `effects.deletedSignalIds`. Elle n'envoie aucune commande.
L'import recalcule ces effets dans son propre contexte ; la validation préalable
ne réserve pas la configuration ni les ressources.

## API de dessin

### Lecture

`GET /api/v1/layout/presentation` conserve sa réponse actuelle et ajoute :

- `anchor`, objet ou `null`, dans chaque symbole de signal ;
- `topologyRevision` et `signallingRevision`, lus dans le même instantané ;
- un en-tête `ETag` fort, calculé sur la réponse canonique complète.

Les métadonnées `topologyRevision` et `signallingRevision` ne participent pas
au checksum de présentation. L'ancrage et les coordonnées résolues y participent.
Une révision de signalisation vide reste représentée par la chaîne vide.

L'ETag couvre donc les trois révisions et la présentation résolue. Il n'est pas
égal au seul champ `revision`. Le client conserve et renvoie l'ETag reçu,
sans le reconstruire. Un changement de contexte logique le rend périmé même
si le dessin n'a pas changé. Les aspects courants ne participent pas à ce jeton.

### Écriture

`PUT /api/v1/layout/presentation` est disponible avec authentification et permission
`configure` : administrateur, comme la configuration existante.

L'en-tête `If-Match: "<etag-reçu>"` est obligatoire. Il accepte un ETag fort
unique, pas `*`. Le corps contient la présentation complète. Exemple sans
signaux ni autre élément dessiné :

```json
{
  "coordinateSystem": "layout-units",
  "gridSpacing": 20,
  "nodes": [],
  "trackSections": [],
  "turnouts": [],
  "blocks": [],
  "signals": []
}
```

Toutes les collections sont requises, y compris `signals`. Chaque symbole
fourni doit déclarer `anchor`, objet ou `null`. Le champ `revision` n'est pas
autorisé dans ce corps, ni les révisions de contexte propres à la lecture.
Une collection vide la remplace par une collection vide ; ce PUT n'est pas une fusion.

Le serveur vérifie atomiquement l'ETag couvrant les trois révisions, les
références et la géométrie. Une modification concurrente ne peut pas passer entre le contrôle
et l'enregistrement. L'API conserve le dessin précédent si une validation échoue.

| Réponse | Signification |
| --- | --- |
| 200 | Présentation canonique enregistrée, avec nouvelle révision et ETag |
| 400 | JSON, champ, référence ou géométrie invalide |
| 401 / 403 | Authentification absente / permission insuffisante |
| 412 `layout_presentation_revision_conflict` | Dessin, topologie ou signalisation modifié depuis la lecture |
| 428 `layout_presentation_precondition_required` | `If-Match` absent |

Les erreurs utilisent `Problem`. Les codes 412 et 428 ont la catégorie
`conflict`. Un `If-Match` mal formé est une erreur 400. Le client recharge le
contexte en cas de conflit ; il ne rejoue pas aveuglément son ancienne édition.

Un PUT de dessin ne modifie aucune définition logique, aucun mode ni aucun
aspect. Il ne lance aucune commande DCC, réinitialisation d'occupation ou reprise
de signalisation. Cette écriture utilise une transaction de dessin distincte du cycle restrictif
de l’import complet.

Le dessin complet peut déplacer les voies et leurs signaux ensemble. Une
réaffectation à une autre section reste une modification de configuration.
Elle doit publier le nouveau placement logique et le nouveau dessin ensemble,
par le pipeline atomique du circuit. Le PUT graphique ne peut pas la réaliser.

## Événements et révisions

L’événement `layout.presentation.changed` porte le payload suivant :

```json
{
  "revision": "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
}
```

L'événement est une invalidation du cache. Le client recharge la présentation.
Il utilise l'enveloppe et la séquence WebSocket existantes. Un contenu identique
après normalisation n'émet pas d'événement et conserve la même révision.

Le snapshot conserve `layoutPresentationRevision`. Un changement de dessin
ne modifie ni `topologyRevision`, ni `signallingRevision`.

Un changement logique de sens peut modifier la rotation résolue d'un symbole
ancré. Dans ce cas, la présentation est aussi recalculée et son événement est
publié après le commit. Un import conserve son événement `layout.imported` ;
il n'émet pas en plus l'événement graphique pour la même opération.

## Archives et compatibilité

Versions d'introduction : **HTTP 1.34.0**, **Events 1.26.0** et **layout 16**.
Les minima clients restent HTTP 1.0.0 et Events 1.3.0. Les versions précédentes
HTTP 1.33.0, Events 1.25.0 et layout 15 ont introduit les règles déclaratives.

Le format layout 16 conserve `anchor` dans `layout.presentation.signals[]`.
Chaque entrée déclare ce champ, objet ou `null`. Aucun autre emplacement de
l'archive ne duplique l'ancrage. Le format matériel roulant reste 7.

Les archives 1..15 sans ancrage restent lisibles. Leurs symboles sont libres.
Un champ `anchor` sous un ancien manifeste est refusé. Un export nouveau
produit le format 16 ; il ne rétrograde pas silencieusement en coordonnées seules.

Les anciens clients peuvent afficher les coordonnées résolues et ignorer le
nouveau champ. Ils ne peuvent pas modifier des ancrages qu'ils ne comprennent
pas. Une importation d'ancien format qui écraserait des signaux ancrés est
refusée en 409 `layout_signal_anchor_upgrade_required`. Un remplacement complet
d'un circuit déjà ancré exige donc le format 16. Une fusion ancienne touchant
uniquement des ressources non ancrées reste possible.

Pour détacher un symbole, un client compatible écrit explicitement `anchor:null`
et conserve ses coordonnées libres souhaitées. Le serveur ne traite pas une
omission accidentelle comme une intention de détachement.

## Adaptations macOS identifiées

Les observations ci-dessous proviennent de la préparation du contrat.
Elles restent à revérifier dans le dépôt client. Son code avait été consulté
en lecture seule. Les adaptations nécessaires
comprennent le modèle du symbole, l'ancrage, l'aperçu géométrique, les contrôles
de révision, la publication et les diagnostics de suppression.

`LayoutArchiveBuilder.swift` reconstruit actuellement la présentation à partir
du modèle Swift et écrit un manifeste layout de version 7. Ce modèle n'inclut
pas encore les signaux. Il faudra conserver tous les champs de signalisation
et produire la version adéquate avant de publier un circuit contenant des signaux.
L'import ancien ne doit pas effacer des ancrages par cette reconstruction.

L'aperçu actuel des courbes échantillonne les Bézier en 20 portions. Ce calcul
ne suffit pas, à lui seul, à garantir les tolérances du nouveau contrat.
L'éditeur devra vérifier ses résultats sur les fixtures géométriques communes.

Les gestes et les opérations annuler/rétablir restent dans le brouillon local.
Le PUT publie un enregistrement graphique explicite. Une création, suppression
ou réaffectation métier et son dessin utilisent la publication atomique du
circuit, plutôt qu'une suite d'appels pouvant laisser une édition partielle.

## Références du contrat existant

- [Présentation et symbole de signal](../internal/model/layout_presentation.go).
- [Placement logique et configuration](../internal/model/signal.go).
- [Format des archives](ARCHIVE_FORMAT.md).
- [Politique de compatibilité](API_COMPATIBILITY.md).
- [OpenAPI actuellement disponible](../api/openapi.yaml).

## Vérification logicielle

| Domaine | Cas à vérifier |
| --- | --- |
| Géométrie | Droite, courbe, plusieurs segments, extrémités, jonction anguleuse, tangente nulle, tracé dégénéré |
| Édition | Déplacement et redessin de voie, subdivision, longueur modifiée, décalage signé, rotation, changement de sens, permutation A/B |
| Références | Section absente, divergence entre ancrage et placement, symbole en double, TID associé |
| Suppression | Section et ses signaux, réaffectation explicite, aval conservé invalide, échec de retrait matériel, tracé graphique seul |
| API | Droits avant mutation, PUT atomique, ETag manquant ou périmé, contexte modifié, deux éditeurs concurrents, absence d'effet DCC |
| Événements | Modification effective, écriture identique, reconnexion, révision du snapshot, sens logique modifié |
| Archives | Aller-retour 16, lecture 1..15, faux ancien manifeste, refus d'écrasement par un ancien client |
| macOS | Accrochage et annulation, courbe et droite, aller-retour sans perte, conflits et suppression en cascade |

Les tests serveur couvrent le calcul géométrique, la persistance après
redémarrage, les écritures concurrentes, les droits, les préconditions, les
événements et les garde-fous d’import. La suppression teste aussi un échec
simulé de l’envoi du repli. Les adaptations macOS restent à réaliser.
Aucun essai matériel n’a été réalisé.
