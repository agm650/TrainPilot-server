# Modèle de sécurité

- Les mots de passe ne sont jamais stockés en clair.
- Les access tokens et refresh tokens sont aléatoires et seuls leurs condensats SHA-256 sont persistés.
- Les refresh tokens sont tournés à chaque renouvellement.
- La désactivation d’un utilisateur révoque toutes ses sessions.
- Un WebSocket ferme à l'expiration de son jeton d'ouverture ou après la révocation de sa session.
- L’administration des utilisateurs n’est pas routée sur le serveur HTTP public.
- Le socket Unix utilise les permissions du système d’exploitation comme frontière d’administration.
- Les commandes de conduite vérifient le propriétaire du lease et la session.
- Les corps HTTP sont limités à 1 Mio et les champs JSON inconnus sont refusés sur les commandes sensibles.
- Les messages WebSocket sont limités à 1 Mio.
- Le transport WebSocket vérifie l'origine lorsqu'un en-tête `Origin` est présent : seul le même hôte est accepté. Les clients natifs sans cet en-tête restent soumis à l'authentification bearer.
- Les erreurs publiques utilisent des catégories et codes stables ; les détails d'erreur interne sont masqués.

## Limitation des connexions (REF-015a)

Le serveur limite par défaut à **3 échecs par compte et par minute**, **20 par IP**
et **2 vérifications de mots de passe simultanées**. La fenêtre est glissante ;
les tentatives en cours réservent aussi une place. Les refus ne prolongent pas
la fenêtre. Une tentative réussie ne compte pas comme un échec. Les annulations
et indisponibilités de stockage ne sont pas comptées comme mauvais mot de passe.

Les paramètres optionnels suivants surchargent ces valeurs au démarrage :

```json
{"security":{"loginLimits":{"failuresPerAccountPerMinute":3,"failuresPerIPPerMinute":20,"concurrentPasswordChecks":2}}}
```

La clé de compte est normalisée en casse, les IPv4 mappées en IPv6 partagent le
même compteur et le stockage des compteurs est plafonné à 4096 entrées. Une
saturation refuse temporairement l'admission plutôt que d'évincer des compteurs
actifs. L'adresse vient de la connexion HTTP : `Forwarded` et `X-Forwarded-For`
ne sont pas des sources de confiance. Derrière un reverse proxy, son adresse
partage donc une limite ; prévoir une politique de proxy explicite avant de
modifier cette frontière de confiance.

Le refus retourne **429**, `login_rate_limited`, catégorie `authentication`,
avec `Retry-After` en secondes et un message générique. Il ne révèle ni compte
existant/désactivé, ni le compteur déclencheur. Le KDF de production reste
inchangé. Authentification bearer, refresh, WebSocket et STOP/OFF des sessions
ouvertes n'empruntent pas le limiteur de login.

L'audit regroupe aussi les refus anonymes `rate_limited` ; les métriques utilisent
ce résultat borné sans compte ni adresse IP comme label.

## Durcissements avant production

- utiliser TLS sur le LAN ;
- qualifier les seuils de connexion et l'exposition réseau de l'installation ;
- étendre le journal d’audit aux opérations critiques (REF-033) ;
- ajouter une politique de complexité et de rotation adaptée au contexte ;
- migrer vers Argon2id si une dépendance cryptographique auditée est acceptée ;
- valider les certificats et permissions de fichiers au démarrage ;
- ajouter des sauvegardes et tests de restauration SQLite ;
- exécuter le service sous un utilisateur non privilégié.
