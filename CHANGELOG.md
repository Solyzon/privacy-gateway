# Changelog

## 0.20.0

- Les mots de passe, dates de naissance, noms de contrat, adresses complètes et numéros d'identité sont reconnus aussi en anglais, espagnol, portugais, allemand et italien.
- Le mot « mot de passe » traduit dans un fichier de langue, un simple mot rangé sous « …Token » et les adresses d'exemple de Microsoft (`contoso.com`) restent lisibles.

## 0.19.0

- Un secret ne part plus vers n'importe quel site par WebFetch ou WebSearch : il garde son repère, sauf vers le site d'une adresse que l'utilisateur a collée avec ce secret dedans. Une page piégée ne peut plus le faire envoyer ailleurs par ces deux outils.
- Le mot de passe écrit dans une adresse, avant le nom du site, est classé comme secret et non comme e-mail : un bypass ne le laisse plus passer.

## 0.18.0

- Dans un papier administratif, le nom d'une personne est masqué : « Salarié : … », « Locataire : … », « Je soussigné(e) … », « …, né(e) le … », et le destinataire au-dessus de son adresse. Le prénom doit être connu, et une personne née avant 1910 reste lisible.
- Le SIREN est reconnu après « RCS de Lyon sous le numéro », le numéro fiscal après « numéro fiscal de référence », et une plaque après « Véhicule ».

## 0.17.3

- Ce qui désigne un secret sans le porter reste lisible : `process.env.…!`, nom de constante, variable CSS, `%s` d'un modèle d'adresse, chemin de coffre, nom de jeton Proxmox.
- « SYSTEM NOTIFICATION » ou « Simple Email » ne passent plus pour une personne quand une boîte de service porte ce nom.
- Une suite de nombres n'est plus prise pour une carte, une décimale pour un téléphone, ni les minutes d'une heure pour une adresse.
- Une adresse e-mail posée par défaut (`${VAR:-adresse}`) garde le même repère que partout ailleurs.

## 0.17.2

- Une clé tirée au hasard est masquée derrière n'importe quel nom finissant par « key » (`FIELD_ENCRYPTION_LOCAL_KEY`, `ledger_key`…), et plus seulement derrière les noms courants. Une clé publique, de cache ou de fichier reste lisible.

## 0.17.1

- Une image envoyée pendant que le lecteur se chargeait partait en clair pour toute la session : elle est relue dès que le lecteur est prêt.
- Plusieurs images n'attendent plus 15 secondes chacune quand le lecteur se charge, mais 15 secondes en tout.
- Pendant une mise à jour, l'ancienne et la nouvelle passerelle ne se gênent plus pour lire les images, et le nouveau lecteur est prêt avant la bascule.

## 0.17.0

- Dans la fenêtre des images, un clic sur un passage le corrige : « Ne plus masquer » pour un passage caché à tort, « Toujours masquer » pour un oubli. La commande `privacy-gateway show` fait le premier geste depuis le terminal.
- Une personne déjà connue de la session est masquée partout, dans une phrase comme dans une image, même avec une lettre mal lue.
- Un prénom écrit au-dessus de son nom en capitales (arbre généalogique, badge, trombinoscope) est masqué, et une même famille garde le même repère.
- Dans la capture d'un tableau ou d'une base de données, les prénoms et les noms sont masqués colonne par colonne. Un titre de spectacle (« Carmen Opéra ») reste lisible.
- Un cache trop petit porte les quatre premiers chiffres de son repère au lieu d'un aplat vide.

## 0.16.0

- Sur Mac, les sessions de code ouvertes dans l'application de bureau passent par la passerelle : leurs secrets et données personnelles sont masqués comme dans le terminal.
- L'audit signale ces sessions si elles ne passent pas par la passerelle, et un proxy déjà réglé par quelqu'un d'autre n'est jamais remplacé.

## 0.15.4

- Dans une image, « Claude » suivi d'un nom de famille et les prénoms composés (« Jean-Claude ») sont masqués ; « Claude Code » ou « Claude Opus » restent lisibles.
- Un nom inconnu est masqué quand l'image le prouve : une adresse e-mail faite de ce nom, un parent du même nom, ou un nom juste au-dessus et un autre juste en dessous.
- Sur une capture floue, un nom ou un e-mail lu à une lettre près est masqué au lieu de partir en clair.

## 0.15.3

- Dans une image large, un nom écrit dans une colonne est masqué même quand la colonne voisine est proche.
- 138 prénoms étrangers courants de plus sont reconnus dans les images (Yuki, Wei, Kwame, Dmitri, Ananya).
- Une police, un lieu, une marque ou un menu (« Mona Sans », « Siam Center », « Ariane Accueil ») n'est plus pris pour un nom.

## 0.15.2

- Une coupure réseau ou DNS de moins de 5 minutes ne fait plus échouer les sessions : la requête attend, puis repart toute seule.
- Quand seul le DNS est en panne, la passerelle passe par la dernière adresse connue.
- Dans une image, les noms masqués sont listés dans l'ordre de lecture.

## 0.15.1

- Une mise à jour ne peut plus laisser la passerelle arrêtée, même sur un Mac très chargé : si la nouvelle version ne répond pas, la précédente est remise en marche toute seule.
- Une passerelle qui ne répond plus se relance d'elle-même. « Relancer » et la nouvelle commande `privacy-gateway restart` la débloquent aussi, et deux relances ne peuvent plus se gêner.
- La barre des menus affiche « Mise à jour » ou « Redémarrage » avec l'étape en cours, son panneau est plus compact et l'icône se rouvre si elle s'est fermée.
- Dans une image, un nom complet écrit seul dans sa case est masqué.
- Les images continuent d'être lues quand le lecteur de macOS s'est arrêté sur l'une d'elles.

## 0.15.0

- Le bouton « Images » de la barre des menus montre les dernières images et les derniers PDF avant et après masquage, avec un curseur pour comparer. Ils restent en mémoire, jamais sur le disque.
- `privacy-gateway doubts` liste ce qui est resté en clair faute de certitude, sans aucune valeur, et `doubts replay` vérifie qu'une correction règle ces cas, sur ce Mac ou sur un autre par ssh.
- Les noms d'une colonne « contact » sont masqués, même à plusieurs dans une case.
- Codex connecté avec un compte ChatGPT passe toujours par la bonne adresse, et l'audit ne signale plus une conversation qui passe déjà par la passerelle.
- Le premier message d'une longue session part jusqu'à quatre fois plus vite.
## 0.14.0

- Dans une image, un mot de passe annoncé par son intitulé est toujours caché, même quand la lecture hésite sur un caractère. Nom et prénom le sont dès que l'image porte aussi un e-mail ou un téléphone.
- Les noms sont reconnus dans les fiches aux intitulés longs (« Nom participant », « Last name »), les sorties MySQL et SQLite, les en-têtes d'e-mails, les carnets d'adresses, les invitations d'agenda, les virements XML et les tableaux HTML.
- Nouveaux numéros masqués : RIB, compte bancaire, INE, RPPS, allocataire, titre de séjour, avis d'impôt, IMEI, sécurité sociale américaine, digicode et phrase de récupération d'un portefeuille. Factures, commandes, contrats et montants restent lisibles.
- La barre des menus du Mac compte les images et les PDF où des informations ont été masquées.

## 0.13.0

- Sur Mac, les images et les PDF sont lus sur le poste avant de partir. E-mails, téléphones, adresses, IBAN, cartes et secrets y sont cachés ; une valeur lue avec un doute reste visible. Sur une pièce d'identité, la photo est floutée et seules les rubriques imprimées restent.
- Les noms et prénoms sont masqués dans les tableaux et les fiches qui portent des coordonnées. Montants, dates et références restent lisibles, et Claude peut toujours compter, croiser et rapprocher « DUPONT » et « Dupont ».
- Une trentaine de clés de plus sont reconnues, ainsi que les cookies de session, les secrets cachés en base64, les mots de passe donnés dans une phrase et les libellés mal écrits comme « pasword ».
- `privacy-gateway bypass` passe une session en clair pour 15 minutes, 1 heure ou jusqu'à sa fin, après confirmation dans la barre des menus. Mots de passe et clés restent masqués, et la statusline le signale.
- `privacy-gateway hide` masque toujours une valeur choisie, même dans une phrase.

## 0.12.3

- Sur Mac, la passerelle et son icône de la barre des menus sont signées par un certificat Apple Developer ID et vérifiées par Apple : macOS les ouvre sans avertissement.

## 0.12.2

- Une application qui se connecte sans passer par le proxy est signalée en une phrase, avec son nom seulement. Le détail reste dans `privacy-gateway audit`.

## 0.12.1

- Sous Linux, un poste sans `lsof` n'est plus déclaré « contourné » : les connexions sont lues dans `/proc`.

## 0.12.0

- L'icône de la barre des menus du Mac arrive avec la publication : `privacy-gateway menubar install` la pose, la vérification quotidienne la tient à jour, `menubar remove` et `uninstall` la retirent.
- L'icône lit l'état par `privacy-gateway status --json` : « Passerelle arrêtée » ne s'affiche qu'après deux réponses négatives de la passerelle.

## 0.11.0

- Chaque personne a sa passerelle : l'adresse porte un secret, et un port déjà pris par un autre compte est évité. L'ancienne adresse reste servie sept jours.
- `privacy-gateway update` pose la dernière version publiée après vérification de sa signature, et le service le fait chaque jour ; `update --auto=off` le coupe.
- `privacy-gateway status --json` donne l'état de la passerelle en une ligne.
- `privacy-gateway uninstall --purge` efface la clé, les tables, les journaux, le binaire et le dossier d'état.

## 0.10.0

- Le menu de la barre des menus est redessiné : ce qui a été masqué en pastilles, les quotas en anneaux, le trafic heure par heure, sur le verre de macOS.
- Les textes sont plus grands et plus contrastés, et le menu défile quand il dépasse l'écran.

## 0.9.0

- Chaque compte Claude a son propre journal, `usage/<compte>.db`. L'ancien `usage.db` est réparti au premier démarrage, pendant que la passerelle sert, puis gardé sous `usage-single.db`.
- Le détail de chaque requête est compressé, un journal pèse environ deux fois et demie moins.
- `journal accounts`, `summary`, `export` et `import` échangent le journal d'un compte entre deux machines, sans doublon et sans jamais mélanger deux comptes.
- Sur une machine partagée, `--per-user` sépare les valeurs masquées de chaque utilisateur, et `--listen-fd` laisse une nouvelle version prendre la place de l'ancienne sans couper une réponse.

## 0.8.0

- La barre des menus annonce, pour chaque compte, quand la limite sera atteinte au rythme moyen de la dernière heure, ou qu'elle tient jusqu'à la remise à zéro.

## 0.7.1

- La barre des menus compte chaque valeur masquée une seule fois par jour, même si elle revient dans des milliers de sessions.
- Un nom de fichier avec un `@` (image `@2x`, unité `systemd`, certificat) n'est plus pris pour une adresse e-mail.
- Les adresses, numéros de téléphone et secrets d'exemple restent lisibles (`exemple.fr`, tranches réservées aux fictions, `changeme`).
- Un mot de passe fait d'un mot courant est masqué à sa place, sans abîmer ce mot dans le reste de la conversation.

## 0.7.0

- Les SIREN, SIRET, numéros de TVA, BIC, dates de naissance et numéros de passeport sont masqués.
- La barre des menus compte ce qui a été masqué aujourd'hui, par type, et ce qui est parti en clair.
- L'audit ne prend plus une ancienne passerelle qui finit ses réponses pour un agent en direct.

## 0.6.0

- Chaque compte Claude a sa ligne dans la barre des menus : quotas et heure de remise à zéro, requêtes, sessions en cours et coût estimé.
- L'installation branche tous les dossiers de compte (`~/.claude`, `~/.claude-2`…), et l'audit signale celui qui parlerait en direct.
- L'icône de la barre est plus grande et les erreurs répétées tiennent sur une ligne.

## 0.5.0

- L'état de la passerelle est dans la barre des menus du Mac : version, requêtes, débit, tokens par seconde, sessions, erreurs, historique du jour, quotas, estimation du coût et adresses utilisées.
- Si la passerelle s'arrête, l'app de la barre la relance seule en une quinzaine de secondes.
- `privacy-gateway stats` donne les mêmes chiffres en JSON.

## 0.4.2

- Une mise à jour ne coupe plus les sessions : un relais prend les nouvelles requêtes pendant que l'ancienne passerelle finit les siennes.
- Un nouveau binaire est essayé à part avant de remplacer celui qui tourne ; s'il ne répond pas, rien ne change.
- Après un plantage, la passerelle repart en une seconde au lieu de dix.

## 0.4.1

- Les téléphones écrits `+33 (0)6`, `0033 6`, avec des points, des tirets, des barres ou des espaces insécables sont masqués, comme les numéros étrangers avec un indicatif entre parenthèses.
- Un numéro national étranger est masqué quand il suit une clé comme `phone` ou `tel`.
- Une date suivie d'une heure n'est plus prise pour un téléphone.

## 0.4.0

- Vingt formats de secrets de plus sont masqués : en-têtes `Bearer` et `Basic`, `curl -u`, options `--password=` et `--token`, variables devant une commande, clés Google, npm, SendGrid, Hugging Face et GitLab, webhooks Slack.
- Un texte qui commence par « data: » n'échappe plus au masquage.
- Une page web ne peut pas se servir de la passerelle.
- L'audit tourne chaque jour et prévient par une notification ; il ne signale plus à tort les sessions qui passent par la passerelle.
- Le masquage est jusqu'à douze fois plus rapide sur les descriptions d'outils.
- L'installation attend la fin des réponses en cours au lieu d'annoncer un échec.

## 0.3.1

- Une requête que la base refuse est gardée de côté puis enregistrée à la suivante.
- Les tokens des requêtes Codex sont enregistrés.

## 0.3.0

- Chaque requête est enregistrée dans `usage.db` : modèle, tokens, compte, quotas 5 h et 7 j, IP d'Anthropic, durées et en-têtes, sans aucun contenu.
## 0.2.0

- Les noms de personnes ne sont plus masqués, plus aucun repère `SZ_NAME_` n'est produit.
- Les secrets, adresses e-mail, téléphones, IBAN, cartes, numéros de sécurité sociale et adresses postales restent masqués.

## 0.1.0

- Première version.
