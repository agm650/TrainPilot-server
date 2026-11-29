# Installation et mise à jour

Les distributions contiennent quatre exécutables autonomes, sans dépendance
SQLite système. Linux propose **SysVinit**, **OpenRC** et **systemd**, au choix.
Les trois utilisent les mêmes fichiers et un utilisateur non privilégié `dccd`.

## Contrôler et extraire la distribution

Vérifier le manifeste SHA-512 avant extraction. Sous Linux :

```bash
sha512sum -c TrainPilot-server_VERSION_sha512-checksums.txt
tar -xzf TrainPilot-server_VERSION_linux_ARCH.tar.gz
cd TrainPilot-server_VERSION
```

Remplacer VERSION/ARCH par les valeurs du paquet. Sous macOS, utiliser
`shasum -a 512 -c` et l’archive `darwin` adaptée. `bin/dccd --version` et les
options `--version` des trois autres outils doivent annoncer la même identité.

## Linux

Choisir un seul gestionnaire. L’installateur doit être exécuté depuis
l’archive extraite, par exemple pour SysVinit :

```bash
sudo sh scripts/install-linux.sh --service sysvinit
```

Choisir `--service openrc` ou `--service systemd` pour les autres modes.
L’installateur crée l’utilisateur/groupe, installe les quatre binaires et
prépare les répertoires. Il ne démarre ni n’active le service. Une configuration et une politique de rotation
existantes sont préservées. `--root /chemin/absolu` permet une installation de
staging sans modifier les utilisateurs/services du système hôte.

| Élément | Chemin / accès |
| --- | --- |
| Exécutables | `/usr/local/bin/`, root, 0755 |
| Configuration | `/etc/dccd/config.json`, root:dccd, 0640 |
| Base SQLite | `/var/lib/dccd/dcc-control.db`, répertoire dccd:dccd, 0750 |
| Socket d’administration | `/run/dccd/admin.sock`, groupe dccd |
| Journal | `/var/log/dccd/dccd.log`, dccd:dccd, 0640 |
| Rotation | `/etc/logrotate.d/dccd`, root, 0644 |
| Gestionnaire sélectionné | `/etc/dccd/service-manager`, root:dccd, 0644 |

L’exemple d’exploitation désactive `seedDemo` et `testAPI`. Il démarre avec le
simulateur. Modifier explicitement les paramètres de centrale avant tout essai
réel ; ne pas recopier aveuglément le `config.json` de développement.
Le socket dans `/run` reste accessible hors du `/tmp` privé de systemd.
Installer le paquet `logrotate` et vérifier sa tâche cron ou son timer.
Voir la [politique de journaux et sa recette](OBSERVABILITY.md#journaux-et-rotation).

### SysVinit — Debian/Ubuntu

Le script utilise `start-stop-daemon` du paquet dpkg et les conventions LSB.

```bash
sudo update-rc.d dccd defaults
sudo service dccd start
sudo service dccd status
sudo service dccd reload
sudo service dccd stop
```

### OpenRC — Alpine/Gentoo

Le script utilise `openrc-run` et son `start-stop-daemon`.

```bash
sudo rc-update add dccd default
sudo rc-service dccd start
sudo rc-service dccd status
sudo rc-service dccd reload
sudo rc-service dccd stop
```

### systemd

```bash
sudo systemctl daemon-reload
sudo systemctl enable --now dccd
sudo systemctl status dccd
sudo systemctl reload dccd
sudo systemctl stop dccd
```

`reload`/SIGHUP rouvre uniquement les fichiers de logs. Il ne recharge pas la
configuration et ne commande aucun matériel. Les changements de configuration
exigent un redémarrage explicite. Avant de changer de gestionnaire, arrêter et
désactiver le précédent. Ne jamais démarrer deux gestionnaires sur la même instance.

## Premier administrateur

Après démarrage, créer le premier compte par le socket local :

```bash
sudo -u dccd /usr/local/bin/dccd user bootstrap \
  --socket /run/dccd/admin.sock --username admin --role administrator
```

Le mot de passe est demandé au terminal. Le bootstrap n’est disponible que si
la table utilisateurs est vide. Les opérateurs autorisés doivent avoir accès
au groupe du socket ; ne pas le rendre accessible à tous.

## Mise à jour

Arrêter le service, [sauvegarder la base et sa configuration](BACKUP_RESTORE.md), vérifier la nouvelle
archive puis relancer l’installation. Le fichier de configuration existant reste
inchangé : comparer avec le nouvel exemple et intégrer les nouveaux paramètres
voulus. Vérifier les chemins admin/logs des anciennes installations.

Après redémarrage : contrôler `/healthz`, `/api/v1/system/info`, la connexion
centrale et les occupations. Les sorties DCC-EX déclarées doivent être
réinitialisées explicitement après perte de continuité. Le retour arrière
utilise le binaire précédent et la sauvegarde préalable à la migration.

## macOS et lancement direct

Copier le contenu de l’archive dans un répertoire utilisateur. Copier et adapter
la configuration : chemins base, socket et logs doivent être accessibles à cet
utilisateur ; les chemins `/etc`, `/run` et `/var/lib` ci-dessus sont ceux de
l’installation Linux. Démarrer explicitement :

```bash
bin/dccd serve --config /chemin/absolu/config.json
```

Le lancement direct conserve stdout/stderr si `logging.file` est absent. Avec
un fichier configuré, SIGHUP le rouvre après rotation et SIGTERM arrête le serveur.
Aucun service launchd n’est installé par l’installateur Linux.

## Références des services

Les scripts suivent le [guide OpenRC](https://github.com/OpenRC/openrc/blob/master/service-script-guide.md)
et le [manuel dpkg start-stop-daemon](https://manpages.debian.org/bookworm/dpkg/start-stop-daemon.8.en.html).
Le staging et la syntaxe shell sont vérifiés localement. Les workflows snapshot
et release ajoutent démarrage, health, rotation et arrêt sous Ubuntu
(systemd et script SysVinit) et Alpine (OpenRC en conteneur). Ces jobs Linux
restent à exécuter sur la CI ; ils ne prouvent pas tous les environnements
Debian/Ubuntu/Gentoo ni une séquence de boot complète.
Les essais matériels restent séparés.
