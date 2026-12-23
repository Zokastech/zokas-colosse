# Fonctionnement et sécurité

[English](../HOW_IT_WORKS.md)

| Dossier | Rôle |
|---|---|
| `internal/hw` | Mémoire, puce, disque ; mesure de lecture sans le cache du système |
| `internal/gguf` | Lit l'en-tête d'un modèle : part fixe, experts, tables lues sur le disque |
| `internal/plan` | Prévoit : en mémoire, en flux, lent ou impossible |
| `internal/hub` | Hugging Face : versions, téléchargement, reprise, empreinte |
| `internal/engine` | Installe et pilote `llama-server` et `sd-server` |
| `internal/server` | Bibliothèque, chargement, protocole OpenAI, interface |

## Pourquoi llama.cpp plutôt qu'un moteur maison

Il calcule déjà vite sur Apple Silicon, connaît les familles récentes, et sait depuis la version b13435 garder les experts utiles et lire les autres sur le disque (`--moe-cache-fit`). Réécrire ce calcul aurait donné un moteur plus lent et moins compatible. L'apport de COLOSSE est autour : choix, prévision, téléchargement, reprise après panne, simplicité.

## Prévision

Octets lus par mot = taille des experts × (utilisés ÷ total) × part absente de la mémoire. La vitesse minimale est celle du disque divisée par ce nombre. Hypothèse prudente : tous les experts ont la même chance de servir. La vitesse mesurée remplace la prévision dès la première réponse. Le temps de calcul n'est pas compté : sur une machine au processeur lent et au disque rapide, la vitesse réelle peut donc être plus basse.

## Images

Le complément (`mmproj`) vient du dépôt du modèle et il est vérifié comme lui. Une demande sans image ne le charge jamais. La première image recharge le modèle avec son complément, ce qui peut prendre une minute ; il reste ensuite jusqu'à la libération de la mémoire. Le moteur compte sa mémoire : un peu moins d'experts y sont gardés pendant ce temps.

## Créer des images et des vidéos

Un modèle de création réunit plusieurs fichiers : lecture du texte, modèle, décodeur. Ils passent l'un après l'autre : la mémoire ne doit contenir que le plus gros, plus l'espace de calcul. Sur Mac, chaque fichier est lu sur le disque quand vient son tour, puis libéré.

Quand le modèle lui-même dépasse la mémoire, stable-diffusion.cpp le parcourt par tranches, relues à chaque étape. Lecture ajoutée par vidéo = taille du modèle × nombre d'étapes. Pour LTX-2.3 (14 Go, 8 étapes), cela fait 114 Go, environ 20 secondes à 6 Go par seconde. Le calcul s'y ajoute, et dure en général bien plus longtemps. C'est pourquoi les modèles à peu d'étapes sont préférés.

Sur une puce Apple, le moteur décode très lentement une vidéo avec le décodeur normal : COLOSSE y utilise les petits décodeurs TAEHV, un peu moins fins. Si la puce graphique rend une image vide, l'image est refaite avec un décodage sur le processeur, et ce réglage est retenu.

Un seul moteur tourne à la fois : une réponse en cours se termine avant une création, et inversement.

## Sécurité

- Écoute locale par défaut. Hors de la machine, `COLOSSE_KEY` est obligatoire.
- Noms d'hôte inconnus et pages web étrangères refusés.
- Moteur : empreinte publiée par GitHub exigée, archive contrôlée (chemins et liens), clé aléatoire à chaque lancement.
- Modèles : version figée, SHA-256 vérifiée avant le premier chargement.
- Discussion : le texte d'un modèle n'est jamais interprété comme du HTML, seuls les liens http(s) sont cliquables, et le terminal ne reçoit aucun caractère de contrôle.
- Créations : à partir d'un texte ou d'une image faite ici, seulement. La clé du moteur passe par un fichier lisible par votre compte seul, effacé dès son démarrage.
- `HF_TOKEN` n'est ni enregistré ni affiché.
