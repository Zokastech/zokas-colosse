# ZOKAS COLOSSE

[![Tests](https://github.com/Zokastech/zokas-colosse/actions/workflows/ci.yml/badge.svg)](https://github.com/Zokastech/zokas-colosse/actions/workflows/ci.yml) [![Licence Apache 2.0](https://img.shields.io/badge/licence-Apache%202.0-b9461c)](../../LICENSE) · [English](../../README.md)

**Un grand modèle d'IA sur une petite machine.** COLOSSE trouve le modèle qui convient à votre mémoire et à votre disque, le télécharge, et ne lit sur le disque que les parties utiles à chaque mot.

![La bibliothèque de COLOSSE](../images/bibliotheque.png)

Mesuré sur un Mac M5 de 16 Go : Qwen4 35B (33 Go) à 17,6 jetons par seconde. Le résultat dépend surtout de la vitesse de votre disque ; COLOSSE l'estime avant de télécharger.

## Installer

Téléchargez le fichier de votre système dans [la dernière version](https://github.com/Zokastech/zokas-colosse/releases/latest).

| Système | Fichier |
|---|---|
| Mac Apple Silicon | `colosse-macos-arm64` |
| Mac Intel | `colosse-macos-intel` |
| Linux (glibc 2.38 ou plus) | `colosse-linux-x64`, `colosse-linux-arm64` |
| Windows 10 ou 11, 64 bits, pas encore essayé sur un vrai PC | `colosse-windows-x64.exe`, `colosse-windows-arm64.exe` |
| Windows 10, 32 bits : petits modèles de texte seulement, pas encore essayé sur un vrai PC | `colosse-windows-32bits.zip` (extrayez tout le dossier) |

Sur Mac :

```sh
cd ~/Downloads
xattr -d com.apple.quarantine colosse-macos-arm64   # le programme n'est pas signé par Apple
chmod +x colosse-macos-arm64
./colosse-macos-arm64
```

Avec Go 1.27 : `go install github.com/zokastech/zokas-colosse/cmd/colosse@latest`.

La page http://127.0.0.1:17900 s'ouvre. Cliquez sur **Trouver le meilleur pour moi**, puis **Télécharger**. Au premier chargement, COLOSSE installe aussi le moteur llama.cpp officiel (environ 16 Mo), après contrôle de son empreinte.

Vérifier un fichier : `gh attestation verify colosse-macos-arm64 --repo Zokastech/zokas-colosse`, ou `SHA256SUMS.txt`.

## Discuter

Page **Discuter** : choisissez un modèle et écrivez. La réponse s'affiche au fil du calcul, avec sa vitesse. Vous pouvez arrêter, refaire, continuer une réponse, modifier un message, joindre un fichier texte, donner des consignes et régler la réflexion. Quand une discussion dépasse la mémoire du modèle, les plus anciens messages ne lui sont plus envoyés ; un trait le signale.

Images : **Joindre une image** fonctionne avec les modèles qui savent les lire, comme Qwen4 35B. La première fois, COLOSSE propose de télécharger le complément nécessaire (environ 0,6 Go pour Qwen4 35B). Il n'occupe la mémoire qu'une fois une image envoyée. Les images sont réduites à 1 600 pixels, et les données de la photo, comme le lieu, sont retirées.

Formules mathématiques : le choix **Formules**, en haut de la discussion, les montre mises en forme ou en code LaTeX. **Voir le LaTeX**, sous un message, change ce message seul. COLOSSE reconnaît `$…$`, `$$…$$`, `\(…\)`, `\[…\]` et les environnements `align`, `matrix` et proches.

Les discussions sont gardées dans `discussions/` du dossier de données, non chiffrées, lisibles par votre compte seul.

Dans le terminal : `colosse chat`, ou `colosse chat NOM-DU-MODÈLE`. Ces discussions-là ne sont pas gardées.

## Créer des images et des vidéos

Page **Créer** : choisissez un modèle, décrivez la scène, puis le format, la taille et la durée. COLOSSE conseille les modèles adaptés à votre machine, les télécharge, et installe le moteur officiel stable-diffusion.cpp (environ 50 Mo) à la première création.

| Modèle | Ce qu'il fait | À télécharger sur un Mac de 16 Go | Licence |
|---|---|---|---|
| Z-Image Turbo | images | 6,7 Go | Apache 2.0 |
| FLUX.2 klein 4B | images, modifie une image créée ici | 7,1 Go | Apache 2.0 |
| FLUX.3 Image klein | images, modifie une image créée ici | 6,3 Go | FLUX Kommunity : usage professionnel sous 5 M$ de revenus par an |
| FastWan 2.2 5B | vidéos courtes sans son, 3 étapes | 7,9 Go | Apache 2.0 |
| Wan 2.2 5B | vidéos courtes sans son, 20 étapes | 7,9 Go | Apache 2.0 |
| Wan 2.2 14B | vidéos sans son de meilleure qualité, depuis un texte ou une image créée ici | 25 Go chacun | Apache 2.0 |
| LTX-2.3 22B | vidéos avec le son | 24 Go | LTX-2 Community : lisez ses conditions |

**Un modèle plus gros que la mémoire fonctionne aussi.** Le disque en prend la suite : le modèle est découpé en tranches, relues à chaque étape. Un modèle vidéo est lu une fois par étape, et non à chaque mot : quelques lectures suffisent pour toute une vidéo. Il faut une puce graphique, et macOS 26 ou plus sur Mac.

- **Taille : Brouillon** va environ quatre fois plus vite, pour essayer une idée. Après un premier essai, COLOSSE indique la durée sur votre machine.
- **Animer** et **Modifier** partent d'une image créée ici. Les photos venues d'ailleurs ne sont pas acceptées : un modèle local n'a aucun filtre, et rien ne dit si la personne photographiée est d'accord.
- Les vidéos sont au format WebM. Avec [ffmpeg](https://ffmpeg.org) installé, elles se téléchargent en MP4.
- Le fichier d'une image indique qu'elle vient d'une IA. Il ne contient jamais votre description.
- Les créations sont gardées dans `creations/` du dossier de données. Le modèle de texte quitte la mémoire pendant une création.

Les applications utilisent `POST /v1/images/generations`, avec les modèles `z-image-turbo`, `flux2-klein-4b` et `flux3-klein`.

## Avec ZOKAS ORBIT

COLOSSE est indépendant. Pour l'utiliser dans ORBIT (0.4.1 ou plus) : **Modèles d'IA**, **Ajouter un fournisseur**, type **ZOKAS COLOSSE**, puis **Tester et lister les modèles**. Il est reconnu comme local : vos documents confidentiels peuvent lui être confiés. Un modèle lent demande d'augmenter la durée maximale de l'agent, onglet Limites.

Dans **ZOKAS Automate** : **Moteur IA**, **ZOKAS COLOSSE**. L'Orchestrator le trouve seul, même dans un conteneur Podman ou Docker.

Toute autre application compatible avec OpenAI : adresse `http://127.0.0.1:17900/v1`.

Depuis une machine trop faible pour un modèle, utilisez le COLOSSE d'un autre ordinateur dans le navigateur. Sur le plus puissant, lancez-le avec `COLOSSE_ADDR=0.0.0.0:17900 COLOSSE_KEY=une-longue-clé`, puis ouvrez `http://SON-ADRESSE-IP:17900` sur l'autre. La connexion n'est pas chiffrée : à faire sur un réseau de confiance.

## Bon à savoir

- Les modèles vont dans `~/Library/Application Support/zokas-colosse/modeles`. Pour un disque externe rapide : `COLOSSE_MODELS=/Volumes/DISQUE/modeles`.
- Un seul modèle est chargé à la fois. La mémoire est libérée après 15 minutes sans demande.
- Pour libérer de la place : page **Modèles**, **Espace disque**. Chaque modèle y figure avec sa taille et un bouton **Supprimer**. Vos discussions et vos créations sont gardées.
- Un téléchargement interrompu reprend où il en était, même après un redémarrage.
- Rien ne sort de la machine, hormis les téléchargements depuis Hugging Face et GitHub.
- `colosse aide` liste les réglages ; `colosse conseil` cherche le meilleur modèle dans le terminal.
- Les PDF ne sont pas encore pris en charge : joignez le texte, ou une image de la page.

## Développer

Go 1.27. `make test`, `make dist`. Les tests du vrai moteur demandent deux variables, décrites dans le [Makefile](../../Makefile).

[Contribuer](CONTRIBUER.md) · [Sécurité](SECURITE.md) · [Versions](VERSIONS.md) · [Fonctionnement et sécurité](FONCTIONNEMENT.md) · [Composants tiers](COMPOSANTS.md)

## Licence

Gratuit et open source, pour tous et tout usage, commercial compris : licence [Apache 2.0](../../LICENSE). Aucun compte, aucune clé.

**Si vous vendez, copiez ou redistribuez COLOSSE, modifié ou non, vous devez garder la licence d'origine.** Comme la licence l'exige :

- joignez le fichier [LICENSE](../../LICENSE) et le contenu du fichier [NOTICE](../../NOTICE), qui cite ZokasTech et ce projet ;
- gardez les mentions de copyright dans les fichiers du code ;
- indiquez clairement, dans chaque fichier modifié, que vous l'avez changé.

Le nom et le logo ZOKAS COLOSSE restent ceux de ZokasTech : donnez un autre nom à une version modifiée.

© 2026 ZokasTech. COLOSSE télécharge et lance llama.cpp et stable-diffusion.cpp (MIT), sans les modifier. Formules : KaTeX (MIT), inclus. Police : Figtree et League Spartan (SIL OFL 1.1). Chaque modèle garde sa propre licence : lisez-la sur sa page avant un usage commercial.
