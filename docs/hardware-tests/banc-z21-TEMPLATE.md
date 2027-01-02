# Description du banc z21 / R-BUS — À NOMMER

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
| Campagnes concernées : R-BUS, aiguillages, signaux | À RENSEIGNER |
| Photos et schémas de référence | À RENSEIGNER |

## 2. Versions et identification des composants

Relever le modèle exact, sa référence commerciale et sa révision matérielle.
Ajouter une ligne par module. Pour un firmware non accessible, noter `INCONNU`
et le moyen de lecture essayé, sans inventer un numéro de version.

| ID local | Composant | Fabricant / modèle / référence exacte | Révision matérielle / PCB | Firmware / logiciel exact | Source du relevé |
| --- | --- | --- | --- | --- | --- |
| CS1 | Centrale | z21 start, référence à relever | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER |
| DET1 | Détecteur d'occupation R-BUS | Roco 10819, version exacte à relever | À RENSEIGNER | À RENSEIGNER ou INCONNU | À RENSEIGNER |
| ACC1 | Décodeur d'aiguillages | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER ou INCONNU | À RENSEIGNER |
| SIG1 | Décodeur de signaux, si présent | À RENSEIGNER ou SANS OBJET | À RENSEIGNER | À RENSEIGNER ou SANS OBJET | À RENSEIGNER |
| CMD1 | Commande physique ou autre client de centrale | À RENSEIGNER ou SANS OBJET | À RENSEIGNER | À RENSEIGNER ou SANS OBJET | À RENSEIGNER |
| NET1 | Routeur / point d'accès / switch utile au banc | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER ou INCONNU | À RENSEIGNER |
| LOC1 | Décodeur de locomotive de test | À RENSEIGNER | À RENSEIGNER ou INCONNU | À RENSEIGNER ou INCONNU | À RENSEIGNER |

### Centrale et module R-BUS

| Information | Valeur |
| --- | --- |
| Nom exact lu sur la centrale : z21 start, z21, Z21… | À RENSEIGNER |
| Référence et numéro de série, si utile | À RENSEIGNER |
| Version matérielle annoncée par la centrale, si accessible | À RENSEIGNER ou INCONNU |
| Version complète du firmware, telle qu'affichée | À RENSEIGNER |
| Date et outil utilisés pour relever cette version | À RENSEIGNER |
| Version de l'outil constructeur utilisé | À RENSEIGNER |
| État du déverrouillage LAN de la z21 start | À RENSEIGNER, sans code d'activation |
| Version matérielle et firmware du 10819, si accessibles | À RENSEIGNER ou INCONNU |
| Mode de retour utilisé et liaison physique : R-BUS / autre | À RENSEIGNER |
| Adresse / configuration du module de détection | À RENSEIGNER |
| Paramètres modifiés par rapport aux réglages d'origine | À RENSEIGNER |
| Captures ou photos des versions et paramètres | À RENSEIGNER, sans secrets |

## 3. Logiciels et configuration TrainPilot

| Information | Valeur réelle / fichier de référence |
| --- | --- |
| Machine et système d'exploitation, version et architecture | À RENSEIGNER |
| Version, commit et date de `dccd` (`dccd --version`) | À RENSEIGNER |
| Version, commit et date de `dccctl` (`dccctl --version`) | À RENSEIGNER |
| Client graphique éventuel : version et commit | À RENSEIGNER ou SANS OBJET |
| Autre application de commande z21 : nom et version | À RENSEIGNER ou SANS OBJET |
| `apiVersion`, `eventApiVersion` et minima, lus dans `/api/v1/system/info` | À RENSEIGNER |
| Copie de configuration utilisée, sans secrets | À RENSEIGNER |
| Base SQLite dédiée et sauvegarde de référence | À RENSEIGNER |
| Layout exporté : fichier, version du manifeste, date | À RENSEIGNER |
| `station.driver` | `z21` |
| Adresse / port de la centrale et liaison réseau | À RENSEIGNER |
| `station.offlineAfter` | À RENSEIGNER |
| `station.accessoryPulse` | À RENSEIGNER |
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
| Alimentation de la centrale et tension DCC de voie | À RENSEIGNER |
| Alimentation des décodeurs, moteurs et servos | À RENSEIGNER |
| Alimentation et raccordement du 10819 | À RENSEIGNER |
| Câble / connecteurs R-BUS et modules intermédiaires | À RENSEIGNER |
| Bornes du 10819 raccordées aux zones détectées | À RENSEIGNER |
| Rail isolé et emplacement des coupures | À RENSEIGNER |
| Alimentation du cœur de l'aiguillage, si applicable | À RENSEIGNER ou SANS OBJET |
| Segments alimentés hors détection | À RENSEIGNER |
| Photos ou schéma des borniers et des fils | À RENSEIGNER |

## 5. Chaîne d'occupation : voie → 10819 → R-BUS → z21 → TrainPilot

Les lignes A/B/C sont des repères à adapter. Pour D, choisir sa zone réelle de
rattachement : B, C ou une zone dédiée. Une association logicielle seule
n'étend pas la couverture du détecteur.

| Zone physique réellement détectée | Module / borne physique | Adresse du module | Entrée R-BUS vue par la centrale | Provider / sensorId TrainPilot | Canton TrainPilot |
| --- | --- | --- | --- | --- | --- |
| A | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER |
| B, avec ou sans D : préciser | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER |
| C, avec ou sans D : préciser | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER |

| Information complémentaire | Valeur |
| --- | --- |
| Mode de numérotation utilisé par l'outil constructeur | À RENSEIGNER |
| Provider : `required`, `freshnessRequired`, `staleAfter`, `trackPowerDependent` | À RENSEIGNER |
| Véhicule ou charge utilisé pour la détection | À RENSEIGNER |
| Portions sans détection et limites connues | À RENSEIGNER |
| D seul occupé, dans chaque position : observation et preuve | NON VÉRIFIÉ — À COMPLÉTER |

## 6. Aiguillages et décodeurs accessoires

Une ligne par appareil ; ajouter des lignes pour le circuit complet.

| ID TrainPilot / repère physique | Type : simple, triple, TJD… | Fabricant / référence / révision | Moteur ou servo : référence | Décodeur / sorties utilisées | Cantons contenant réellement l'appareil |
| --- | --- | --- | --- | --- | --- |
| D | Simple, à confirmer | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | B / C / autre : À CHOISIR |

Une ligne par sortie binaire, y compris pour un appareil composé. Garder les
adresses constructeur et TrainPilot séparées ; noter les décalages observés.

| Appareil / endpoint | Adresse affichée par le constructeur | Adresse linéaire TrainPilot | Sortie physique du décodeur | Inversion | Sens physique de position1 / position2 | Réglage d'impulsion / temporisation du décodeur |
| --- | --- | --- | --- | --- | --- | --- |
| À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER |

- Table des positions et vecteurs des appareils composés : À RENSEIGNER.
- Séquence `initializationSequence` et temporisations, si utilisée : À RENSEIGNER.
- Retour d'état disponible et moyen d'observer les lames : À RENSEIGNER.
- Application ou commande utilisée pour les changements externes : À RENSEIGNER.

## 7. Équipements complémentaires et limites

| Équipement / fonction | Présent / prévu / absent | Modèle, version, adresses et limites |
| --- | --- | --- |
| Triple | À RENSEIGNER | À RENSEIGNER |
| TJD | À RENSEIGNER | À RENSEIGNER |
| Signaux et décodeur de feux | À RENSEIGNER | À RENSEIGNER |
| Locomotive et véhicules détectables | À RENSEIGNER | À RENSEIGNER |
| Outils de capture UDP / mesure DCC / observation mécanique | À RENSEIGNER | À RENSEIGNER |

## 8. Documents associés et historique

- Recette aiguillages : [AIG-009](turnouts/README.md).
- Essais R-BUS : [compte rendu et protocole](rbus/lot-A.md).
- Signalisation : [guide du banc](signals/README.md).
- Configuration, layout et photos propres à ce banc : À RENSEIGNER.
- Comptes rendus datés et logs sans secrets : À RENSEIGNER.
- Matériel manquant / questions de câblage restantes : À RENSEIGNER.

| Date | Modification matérielle / firmware / configuration | Nouvelle révision de fiche | Essais concernés / compte rendu |
| --- | --- | --- | --- |
| À RENSEIGNER | À RENSEIGNER | À RENSEIGNER | À RENSEIGNER |
