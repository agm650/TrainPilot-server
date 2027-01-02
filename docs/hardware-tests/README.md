# Description des bancs et recettes matérielles

## Modèles de description

- [Banc DCC-EX / Mega 2560 / OKKIE Next 4×4](banc-dccex-TEMPLATE.md).
- [Banc z21 / R-BUS / Roco 10819](banc-z21-TEMPLATE.md).

Copier le modèle sous un nom propre au montage, par exemple
`banc-dccex-AAAA-MM-JJ.md` ou `banc-z21-AAAA-MM-JJ.md`.
Une fiche décrit un circuit complet ou un petit banc ; conserver des fiches
distinctes si leurs équipements ou leurs câblages diffèrent.

Renseigner les révisions matérielles et les versions des firmwares réellement
relevées. Utiliser `INCONNU` pour une
information indisponible et `SANS OBJET` pour un composant sans version applicable.
Préciser la source : étiquette, outil constructeur, sortie de commande, photo
ou fichier de configuration. Ne pas inclure de secrets.

Une configuration prévue n'est pas un montage vérifié. Les résultats d'essais
restent dans des comptes rendus datés, liés à la révision exacte de la fiche.

Fiche renseignée : [banc z21 start / R-BUS / 10819](banc-z21-2027-01-02.md),
informations communiquées par l'utilisateur le 2 janvier 2027.

Le [circuit-grenier](circuit-z21-2027-01-02.md) réutilise ces mêmes équipements.
Chaque fiche conserve le plan et les correspondances de câblage de son montage.

Le banc n'est pas lié à une version figée de TrainPilot. La version, le commit
et la date des exécutables, les versions API et des clients, ainsi que
l'environnement logiciel et la configuration effectivement utilisés sont
consignés dans chaque compte rendu de campagne. La fiche du banc conserve
le matériel, les firmwares embarqués, le câblage et la configuration de référence.

## Recettes associées

- [Aiguillages z21 et DCC-EX brut — AIG-009](turnouts/README.md).
- [Aiguillages DCC-EX déclaré — DEX-TURN-010](turnouts/dccex-declared-DEX-TURN-010.md).
- [Rétrosignalisation z21 / R-BUS](rbus/lot-A.md).
- [Diagnostic et banc de signalisation](signals/README.md).

Les [versions courantes du serveur et des formats](../API_COMPATIBILITY.md#versions-courantes-de-la-préparation-200)
et les [notes de livraison](../RELEASE_NOTES_2.0.0.md) restent les références
pour la compatibilité logicielle.
