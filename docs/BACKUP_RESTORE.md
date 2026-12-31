# Sauvegarde, restauration et retour arrière

Le premier mode de sauvegarde est **à l’arrêt**. Il fonctionne avec SysVinit,
OpenRC, systemd ou un lancement direct. Aucune commande de ce guide ne doit
arrêter automatiquement le réseau pendant une circulation.

## Sauvegarder l’installation arrêtée

1. Terminer les circulations et arrêter explicitement le serveur avec son gestionnaire.
2. Conserver le binaire et le fichier de configuration de la version utilisée.
3. Créer une archive dans un répertoire protégé, hors du répertoire de données :

```bash
sudo install -d -m 0700 /var/backups/dccd
sudo /usr/local/bin/dccd backup create \
  --config /etc/dccd/config.json \
  --output /var/backups/dccd/avant-mise-a-jour.tar.gz
```

Le nom doit être nouveau : aucun fichier n’est écrasé. Renommer l’exemple pour
chaque sauvegarde. Le serveur et l’outil partagent un verrou local de base ; la
commande refuse si une instance du serveur l’utilise encore. Ne pas manipuler
la base avec un autre outil SQLite pendant la copie. Lancer la commande depuis
le même répertoire de travail que le serveur si la configuration utilise encore
un chemin de base relatif ; l’installation fournie utilise un chemin absolu.

L’archive privée (0600) contient la base, ses éventuels WAL/SHM, le JSON de
configuration et les fichiers TLS configurés. Le manifeste enregistre les tailles,
SHA-256, date et identité du binaire. Les associations DCC-EX, leur provenance,
les comptes, profils et séquences sont conservés dans SQLite. Un export layout
seul ne constitue pas une sauvegarde d’installation. Le fichier de verrou n’est
pas sauvegardé et doit rester en place sur l’installation courante.

Politique initiale : une sauvegarde avant chaque mise à jour ou modification
importante ; conserver au moins les sept dernières copies vérifiées et garder
la copie pré-migration jusqu’à validation de la nouvelle version. La purge et
la copie sur un autre support restent explicites. Aucun cron ne stoppe le serveur.

## Sauvegardes automatiques avant purge

REF-023 ajoute un mode en ligne distinct : après migration au démarrage et à
01 h 00 locale, toute purge éligible exige une sauvegarde cohérente SQLite,
puis une restauration temporaire vérifiée (intégrité, FK, schéma et readiness).
La connexion de sauvegarde est séparée du pool des commandes. Le diagnostic
sans suppression et un traitement sans candidat ne créent pas d'archive.

Les copies automatiques sont gardées **7 jours**, dans un répertoire privé
dédié à la base. Leur rotation ne touche ni les sauvegardes manuelles ni les
copies pré-migration. Elle intervient seulement après vérification d'une
nouvelle copie. Un échec préserve les données et les anciennes archives ;
l'espace disque doit rester surveillé. Ces archives contiennent des secrets.
Voir [configuration, limites et commande de purge](RETENTION.md).

Ce mode ne remplace pas la sauvegarde à l'arrêt avant mise à jour : une archive
pré-purge créée après migration ne permet pas de revenir à l'ancien schéma.

## Restaurer et vérifier
 dans un nouveau répertoire

```bash
sudo /usr/local/bin/dccd backup restore \
  --input /var/backups/dccd/avant-mise-a-jour.tar.gz \
  --destination /var/lib/dccd-restaure
```

La destination doit être absente. Les chemins arbitraires, liens, doublons,
archives modifiées et données dépassant **8 Gio décompressés** sont refusés.
La copie restaurée passe les contrôles SQLite `quick_check` et `foreign_key_check`. En cas d’échec,
la destination partielle est supprimée ; les données existantes ne sont pas
remplacées. La restauration ne démarre aucun service et ne contacte pas la centrale.

`config.original.json` conserve le JSON d’origine. Le nouveau `config.json`
pointe vers les fichiers restaurés pour la base, le socket, les logs, le répertoire de sauvegardes pré-purge et les
certificats présents. L’identité d’installation DCC-EX est conservée.
Le manifeste décrit les fichiers originaux de l’archive ; les chemins du JSON
de travail ont ensuite été adaptés à la destination.

Pour tester le démarrage de cette copie, adapter explicitement le driver vers
le simulateur, le port HTTP et les permissions. Ne pas lancer une seconde
instance contre la centrale de production. À l’ouverture, les migrations de
la version utilisée s’appliquent à cette copie, jamais à la sauvegarde.
Vérifier comptes, locomotives, profils, mappings, séquences et associations.
Les occupations et positions de sécurité doivent être réacquises ; une archive
ne rétablit pas une initialisation fiable des aiguillages.

## Appliquer la restauration à l’installation

Après validation, garder le service arrêté. Mettre de côté le répertoire de
données courant, sans mélanger ses WAL/SHM avec ceux de la restauration.
Installer le jeu restauré complet dans le répertoire de données choisi et
rétablir propriétaire `dccd:dccd` et accès privés. Adapter le JSON aux chemins
d’exploitation, dont le socket et les logs, en conservant l’identité correcte.
Les fichiers TLS et leurs permissions doivent suivre les chemins du JSON.
Le redémarrage reste une action manuelle distincte.

Cette sauvegarde restaure la même installation. Pour remplacer la centrale ou
transférer le réseau ailleurs, appliquer la procédure de nouvelle identité du
[guide DCC-EX](DCCEX_DECLARED_TURNOUTS.md), sans transférer implicitement sa propriété.

## Retour arrière après migration

Arrêter le nouveau serveur. Restaurer **la sauvegarde créée avant migration**
dans un répertoire neuf, puis utiliser le binaire et la configuration de la
version précédente. Ne pas ouvrir directement avec l’ancien binaire une base
modifiée par la nouvelle version. Conserver la copie ayant échoué pour diagnostic.

Les tests couvrent la restauration des comptes, profils, séquences et bindings,
le refus en cours d’utilisation, le non-écrasement, la modification d’une archive,
les chemins malveillants et l'adoption de la référence non versionnée de
l'application 1.2.0. Les schémas expérimentaux sont refusés sans modifier leur
contenu restauré. Voir [les migrations SQLite](SQLITE_MIGRATIONS.md).
Ces tests ne qualifient pas toutes les bases
historiques possibles ni les effets matériels d’un redémarrage.
