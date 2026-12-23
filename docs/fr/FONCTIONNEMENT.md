# Fonctionnement et sécurité

[English](../HOW_IT_WORKS.md)

| Dossier | Rôle |
|---|---|
| `internal/hw` | Mémoire, puce, disque ; mesure de lecture sans le cache du système |
| `internal/gguf` | Lit l'en-tête d'un modèle : part fixe, experts, tables lues sur le disque |
| `internal/plan` | Prévoit : en mémoire, en flux, lent ou impossible |
| `internal/hub` | Hugging Face : versions, téléchargement, reprise, empreinte |
| `internal/engine` | Installe et pilote `llama-server` |
| `internal/server` | Bibliothèque, chargement, protocole OpenAI, interface |

## Pourquoi llama.cpp plutôt qu'un moteur maison

Il calcule déjà vite sur Apple Silicon, connaît les familles récentes, et sait depuis la version b13435 garder les experts utiles et lire les autres sur le disque (`--moe-cache-fit`). Réécrire ce calcul aurait donné un moteur plus lent et moins compatible. L'apport de COLOSSE est autour : choix, prévision, téléchargement, reprise après panne, simplicité.

## Prévision

Octets lus par mot = taille des experts × (utilisés ÷ total) × part absente de la mémoire. La vitesse minimale est celle du disque divisée par ce nombre. Hypothèse prudente : tous les experts ont la même chance de servir. La vitesse mesurée remplace la prévision dès la première réponse. Le temps de calcul n'est pas compté : sur une machine au processeur lent et au disque rapide, la vitesse réelle peut donc être plus basse.

## Sécurité

- Écoute locale par défaut. Hors de la machine, `COLOSSE_KEY` est obligatoire.
- Noms d'hôte inconnus et pages web étrangères refusés.
- Moteur : empreinte publiée par GitHub exigée, archive contrôlée (chemins et liens), clé aléatoire à chaque lancement.
- Modèles : version figée, SHA-256 vérifiée avant le premier chargement.
- Discussion : le texte d'un modèle n'est jamais interprété comme du HTML, seuls les liens http(s) sont cliquables, et le terminal ne reçoit aucun caractère de contrôle.
- `HF_TOKEN` n'est ni enregistré ni affiché.
