# Description du banc DCC-EX — À NOMMER

Fiche de description à copier et remplir. Elle ne constitue pas un résultat de recette.
Valeurs possibles : `À RENSEIGNER`, `INCONNU`, `SANS OBJET`.
Les modèles annoncés ci-dessous restent à compléter avec les références relevées.

## 1. Identification du montage

| Information | Valeur |
| --- | --- |
| Identifiant du banc / circuit | À RENSEIGNER |
| Usage : petit banc / circuit complet | À RENSEIGNER |
| Auteur / date | À RENSEIGNER |
| Révision de cette fiche | À RENSEIGNER |
| État : prévu / assemblé / câblage vérifié | À RENSEIGNER |
| Dernière modification du montage | À RENSEIGNER |
| Campagnes concernées : DEX, accessoires, signaux | À RENSEIGNER |
| Photos et schémas de référence | À RENSEIGNER |

## 2. Versions et identification des composants

Pour chaque composant, relever la référence commerciale complète et la révision
du PCB. Un nom de modèle ne remplace pas un numéro de firmware. Ajouter une ligne
par carte ou module, même si plusieurs exemplaires sont du même modèle.

| ID local | Composant | Fabricant / modèle exact | Révision matérielle / PCB | Firmware / logiciel exact | Source du relevé |
| --- | --- | --- | --- | --- | --- |
| CS1 | Carte centrale | Arduino Mega 2560, révision à relever | À RENSEIGNER | DCC-EX : À RENSEIGNER | À RENSEIGNER |
| SH1 | Shield moteur | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER ou SANS OBJET | À RENSEIGNER |
| NET1 | Interface réseau TCP, module et puce | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER ou SANS OBJET | À RENSEIGNER |
| DET1 | Détecteur de courant | OKKIE Next 4×4, référence à relever | À RENSEIGNER | À RENSEIGNER ou SANS OBJET | À RENSEIGNER |
| IO1 | Extension d'entrées, si présente | À RENSEIGNER ou SANS OBJET | À RENSEIGNER | À RENSEIGNER ou SANS OBJET | À RENSEIGNER |
| ACC1 | Décodeur d'aiguillages | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER ou INCONNU | À RENSEIGNER |
| SIG1 | Décodeur de signaux, si présent | À RENSEIGNER ou SANS OBJET | À RENSEIGNER | À RENSEIGNER ou SANS OBJET | À RENSEIGNER |
| LOC1 | Décodeur de locomotive de test | À RENSEIGNER | À RENSEIGNER ou INCONNU | À RENSEIGNER ou INCONNU | À RENSEIGNER |

### Détails du firmware DCC-EX

| Information | Valeur |
| --- | --- |
| Version exacte, y compris suffixe éventuel | À RENSEIGNER |
| Réponse d'identification complète, sans secret | À RENSEIGNER |
| Distribution officielle / compilation personnalisée | À RENSEIGNER |
| Tag, commit ou référence des sources | À RENSEIGNER ou INCONNU |
| Date de compilation / installation | À RENSEIGNER ou INCONNU |
| Outil de compilation et sa version, si connu | À RENSEIGNER ou INCONNU |
| Version du core Arduino et des bibliothèques, si compilation locale | À RENSEIGNER ou SANS OBJET |
| Profil du shield moteur sélectionné | À RENSEIGNER |
| Fichiers et options de configuration spécifiques | À RENSEIGNER, secrets retirés |
| Configuration EXRAIL / extensions d'E/S, si utilisées | À RENSEIGNER ou SANS OBJET |
| Déclarations de capteurs et d'objets conservées après redémarrage | À RENSEIGNER |

La version prise en charge pour les aiguillages déclarés est précisée dans le
[guide DCC-EX](../DCCEX_DECLARED_TURNOUTS.md). Relever la version présente,
sans la remplacer par la version attendue.

## 3. Logiciels et configuration TrainPilot

| Information | Valeur réelle / fichier de référence |
| --- | --- |
| Machine et système d'exploitation, version et architecture | À RENSEIGNER |
| Version, commit et date de `dccd` (`dccd --version`) | À RENSEIGNER |
| Version, commit et date de `dccctl` (`dccctl --version`) | À RENSEIGNER |
| Client graphique éventuel : version et commit | À RENSEIGNER ou SANS OBJET |
| `apiVersion`, `eventApiVersion` et minima, lus dans `/api/v1/system/info` | À RENSEIGNER |
| Copie de configuration utilisée, sans secrets | À RENSEIGNER |
| Base SQLite dédiée et sauvegarde de référence | À RENSEIGNER |
| Layout exporté : fichier, version du manifeste, date | À RENSEIGNER |
| `station.driver` | `dccex` |
| Adresse / port de la centrale et liaison réseau | À RENSEIGNER |
| `station.dccexTurnoutMode` : `raw` / `declared` | À RENSEIGNER |
| `station.dccexTurnoutIdentity`, si mode déclaré | À RENSEIGNER ou SANS OBJET |
| `station.offlineAfter` | À RENSEIGNER |
| `turnout.confirmationTimeout` | À RENSEIGNER |
| `signalling.safetyDispatchBudget` / `refreshInterval`, si utilisés | À RENSEIGNER ou SANS OBJET |
| Réglages des logs de feedback et emplacement des captures | À RENSEIGNER |

## 4. Circuit, alimentations et câblage

Insérer le plan réellement câblé. Nommer A, B, C et l'aiguillage D si ces repères
sont utilisés. Dessiner la branche déviée et les limites exactes de détection.

```text
À REMPLACER PAR LE PLAN DU BANC

Légende à compléter : rail isolé, coupure, alimentation, zone détectée,
aiguillage, branche déviée, connexion au décodeur.
```

| Élément | Référence / caractéristiques / raccordement réel |
| --- | --- |
| Alimentation du Mega et des interfaces | À RENSEIGNER |
| Alimentation du shield moteur et tension DCC de voie | À RENSEIGNER |
| Sorties MAIN / PROG utilisées | À RENSEIGNER |
| Alimentation des décodeurs, moteurs et servos | À RENSEIGNER |
| Groupes, communs et cavaliers de l'OKKIE | À RENSEIGNER |
| Rail isolé et emplacement des coupures | À RENSEIGNER |
| Alimentation du cœur de l'aiguillage, si applicable | À RENSEIGNER ou SANS OBJET |
| Connecteurs, masses et interfaces entre OKKIE / Mega / extension | À RENSEIGNER |
| Photos ou schéma des borniers et des fils | À RENSEIGNER |

Ne pas déduire une broche disponible du seul modèle Mega. Relever les broches
réservées par les shields et l'interface réseau avant de décrire le raccordement.
Cette fiche décrit le montage ; elle ne fournit pas un schéma électrique universel.

## 5. Chaîne d'occupation : voie → OKKIE → DCC-EX → TrainPilot

Les lignes A/B/C sont des repères à adapter. Pour D, choisir sa zone réelle de
rattachement : B, C ou une zone dédiée. Une association logicielle seule
n'étend pas la couverture du détecteur.

| Zone physique réellement détectée | Groupe / entrée OKKIE | Sortie OKKIE | Entrée Mega ou extension / VPIN | Pull-up / polarité configurée | ID capteur DCC-EX | Provider / sensorId TrainPilot | Canton TrainPilot |
| --- | --- | --- | --- | --- | --- | --- | --- |
| A | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER |
| B, avec ou sans D : préciser | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER |
| C, avec ou sans D : préciser | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER |

| Information complémentaire | Valeur |
| --- | --- |
| Déclarations de capteurs réellement installées dans DCC-EX | À RENSEIGNER |
| Provider : `required`, `freshnessRequired`, `staleAfter`, `trackPowerDependent` | À RENSEIGNER |
| Véhicule ou charge utilisé pour la détection | À RENSEIGNER |
| Portions sans détection et limites connues | À RENSEIGNER |
| D seul occupé, dans chaque position : observation et preuve | NON VÉRIFIÉ — À COMPLÉTER |

## 6. Aiguillages et décodeurs accessoires

Une ligne par appareil ; ajouter des lignes pour le circuit complet.

| ID TrainPilot / repère physique | Type : simple, triple, TJD… | Fabricant / référence / révision | Moteur ou servo : référence | Décodeur / sorties utilisées | Cantons contenant réellement l'appareil |
| --- | --- | --- | --- | --- | --- |
| D | Simple, à confirmer | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | B / C / autre : À CHOISIR |

Une ligne par sortie binaire, y compris pour un appareil composé.

| Appareil / endpoint | Adresse DCC constructeur | Adresse linéaire TrainPilot | ID objet DCC-EX, si déclaré | Installation / révision du binding, si déclarée | Inversion | Sens physique de position1 / position2 |
| --- | --- | --- | --- | --- | --- | --- |
| À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER ou SANS OBJET | À RENSEIGNER ou SANS OBJET | À RENSEIGNER | À RENSEIGNER |

- Table des positions et vecteurs des appareils composés : À RENSEIGNER.
- Séquence `initializationSequence` et temporisations, si nécessaire : À RENSEIGNER.
- Temps d'activation / de mouvement prévu par le décodeur : À RENSEIGNER.
- Objets de banc réservés et objets étrangers à préserver : À RENSEIGNER.

## 7. Équipements complémentaires et limites

| Équipement / fonction | Présent / prévu / absent | Modèle, version, adresses et limites |
| --- | --- | --- |
| Triple | À RENSEIGNER | À RENSEIGNER |
| TJD | À RENSEIGNER | À RENSEIGNER |
| Signaux et décodeur de feux | À RENSEIGNER | À RENSEIGNER |
| Locomotive et véhicules détectables | À RENSEIGNER | À RENSEIGNER |
| Outils de capture TCP / mesure DCC / observation mécanique | À RENSEIGNER | À RENSEIGNER |

## 8. Documents associés et historique

- Recette DCC-EX brut : [AIG-009](turnouts/README.md).
- Recette DCC-EX déclaré : [DEX-TURN-010](turnouts/dccex-declared-DEX-TURN-010.md).
- Configuration, layout et photos propres à ce banc : À RENSEIGNER.
- Comptes rendus datés et logs sans secrets : À RENSEIGNER.
- Matériel manquant / questions de câblage restantes : À RENSEIGNER.

| Date | Modification matérielle / firmware / configuration | Nouvelle révision de fiche | Essais concernés / compte rendu |
| --- | --- | --- | --- |
| À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER |
