# Transfert hors ligne — REF-031

La commande remplace **la même installation** dans un répertoire vide ou absent.
SQLite → SQLite est le seul adaptateur qualifié. Elle ne démarre aucune centrale,
ne réplique pas une exploitation et ne crée aucun format d'archive supplémentaire.
Le binaire `dccd` contient toute la commande, sans Python, Ruby ou serveur SQL requis.

## Procédure

Arrêter le serveur source. Confirmer localement l'arrêt physique de l'installation
et satisfaire ses obligations STOP/OFF. L'absence de processus ne prouve pas un
arrêt matériel. Garder une seule autorité sur la centrale pendant toute l'opération.

```sh
dccd backup create --config /installation/config.json --output /sauvegardes/avant-transfert.tar.gz
dccd database transfer --config /installation/config.json --destination /installation-remplacee --dry-run
dccd database transfer --config /installation/config.json --destination /installation-remplacee
```

Le dry run exécute aussi copie, contraintes et vérification dans un staging privé,
puis le supprime. Il ne publie pas de destination. La commande réelle accepte
aussi un répertoire déjà créé s'il est vide. Elle refuse tout contenu existant.
Son rapport JSON contient les comptages par table et les politiques appliquées,
sans identifiant de connexion, hash de mot de passe ou secret.

Inspecter la configuration produite. Le chemin DB et les fichiers TLS copiés
pointent vers la destination. L'identité de centrale et les autres paramètres
de la même installation sont conservés. `seedDemo` est désactivé afin de préserver
le layout transféré. Ne jamais démarrer simultanément source et destination.

## Données et reprise

Les interfaces internes `datatransfer.Source` et `Repository` exposent description,
lecture de records, vérification de sécurité, application atomique et vérification
complète. Elles ne contiennent ni SQL ni handle de pilote. L'adaptateur SQLite
est sélectionné explicitement dans la commande. Son ouverture de staging est
réservée à la maintenance ; le démarrage normal emploie `database.Open`.

Toutes les tables du modèle courant sont transférées, avec leurs clés et références :
comptes, hashes, matériel roulant, fonctions, profils et décodeurs, signaux,
topologie, dessin et ancrages, cantons, mappings, routes, bindings DCC-EX actifs
et historiques, audit intégral, sessions et leases libérées. Le schéma source
doit être le modèle pris en charge par le binaire ; aucun schéma inconnu n'est adapté.

Les leases non libérées, y compris active/stopping ou un état inconnu, et toute
ligne d'obligation de fonction OFF provoquent un refus avant création du staging
cible. Ces données ne sont jamais effacées pour permettre le transfert.

Les sessions copiées sont révoquées. Leur présence conserve les références de
l'historique ; les anciens jetons ne fonctionnent pas sur la destination. Les
hashes de comptes sont conservés et les mots de passe restent utilisables pour
une nouvelle authentification. Une session déjà révoquée garde sa date historique.

Les réservations de route sont remises à idle. Les cibles, confirmations,
pending, qualités et résultats de commande d'aiguillage sont invalidés. Le booléen
persistant d'occupation est remis à zéro ; l'autorité d'occupation démarre UNKNOWN
jusqu'aux observations fraîches, comme lors d'une reprise normale. Le nonce de
readiness n'est pas transféré. Les autres observations/générations sont en mémoire
et ne traversent pas la copie. Aucune ancienne commande ou confirmation n'est rejouée.
La provenance des bindings natifs reste conservée ; elle ne constitue pas un
acquittement de position physique. La reprise garde les barrières restrictives.

## Atomicité et contrôles

La sauvegarde existante est réutilisée pour capturer la source. Son verrou de
maintenance est conservé jusqu'à la fin du transfert. La source SQLite n'est
jamais ouverte : seuls ses fichiers arrêtés sont lus. Les ouvertures et migrations
éventuelles concernent exclusivement la copie temporaire. Un verrou séparé protège
aussi la destination. Les locks ne patientent pas : une exploitation ou une autre
maintenance concurrente provoque un refus.

Le staging utilise un répertoire privé. DB, configuration et TLS sont protégés en
0600. Les lignes sont copiées en flux dans une transaction unique, avec contrôle
des FK à la fin de l'unité. Après commit, l'adaptateur vérifie intégrité, références,
schéma, comptes et empreinte complète des lignes ordonnées par clés. La vérification
inclut les identifiants, hashes et historiques, après les seules transformations
runtime approuvées. Un changement de contenu est détecté même avec les mêmes
comptages et clés. Les détails sensibles restent internes à ces contrôles.

Un marqueur `database.db.transfer-incomplete` interdit le démarrage d'un staging
inachevé, y compris via un symlink vers sa DB. Il est supprimé après validation.
La destination n'est publiée que par renommage final du répertoire complet.
Une erreur ou annulation laisse la destination absente/vide. Un arrêt brutal peut
laisser un staging caché marqué ; il faut le conserver pour diagnostic ou le
supprimer, jamais contourner le marqueur. L'annulation est propagée aux copies
de sauvegarde, à la restauration temporaire et aux opérations SQL.

## Retour arrière

Arrêter d'abord la destination et satisfaire ses obligations STOP/OFF. Sauvegarder
ses nouvelles données si elle a été exploitée. Ne jamais remplacer une base qui
porte encore une obligation de sécurité.

Restaurer la sauvegarde précédente dans un nouveau répertoire isolé :

```sh
dccd backup restore --input /sauvegardes/avant-transfert.tar.gz --destination /restauration-isolee
dccd database transfer --config /restauration-isolee/config.json --destination /installation-retour
```

Le second passage révoque les anciennes sessions et invalide le runtime avant
reprise. Vérifier chemins et identité, puis démarrer une seule installation avec
les observations fraîches exigées. La source et la sauvegarde initiales restent
disponibles ; aucun basculement automatique n'est exécuté.

Validation automatisée : copie et restart simulator, credentials et identités,
historique conservé, sessions révoquées, profils/topologie/mappings, refus STOP/OFF,
locks, dry run, cible non vide, erreurs et annulation pendant les records,
corruption de contenu détectée, marqueur de démarrage et restauration de sauvegarde.
Aucune recette matérielle n'est exécutée par ces tests.
