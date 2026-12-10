# Changelog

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
