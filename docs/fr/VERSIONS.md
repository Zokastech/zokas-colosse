# Versions

[English](../../CHANGELOG.md)

## 0.5.2
- Mac : quand macOS retient encore la place de fichiers supprimés, COLOSSE l'indique et propose de la récupérer.
- Un modèle qui ne tient pas indique la place nécessaire et la place réellement libre.

## 0.5.1
- Espace disque : la liste de tout ce que COLOSSE garde, avec sa taille, et un bouton pour supprimer chaque modèle.
- Quand un modèle ne tient pas sur le disque, COLOSSE dit combien libérer et mène à cette liste.
- Windows 10 en 32 bits : un paquet dédié avec son moteur de texte, et de petits modèles pour les vieux ordinateurs.
- Les versions remplacées des moteurs peuvent être supprimées.

## 0.5.0
- Créer des images et des vidéos : une nouvelle page et huit modèles, choisis et téléchargés selon votre machine.
- Modèles vidéo plus gros que la mémoire : le disque en prend la suite, tranche par tranche. Wan 2.2 14B et LTX-2.3 22B sont proposés sur un Mac de 16 Go.
- Animer ou modifier une image créée ici ; télécharger en PNG, WebM ou MP4.
- `POST /v1/images/generations`, compatible avec OpenAI.
- Un modèle d'images ou de vidéos saisi parmi les modèles de texte est reconnu, et les versions converties d'un modèle de texte sont proposées.

## 0.4.0
- Images : joignez une photo ou une capture d'écran à la discussion, avec un bouton, en la glissant ou en la collant.
- Le complément dont le modèle a besoin est proposé à la première image, avec sa taille, et chargé seulement quand une image est envoyée.
- `GET /v1/models` indique `supports_images` ; l'API compatible OpenAI accepte les images.

## 0.3.3
- Première version publiée sur GitHub.
- Documentation en anglais, avec sa version française.
- Obligations de la licence expliquées ; LICENSE et NOTICE joints à chaque version.
- Licences des polices incluses ; programmes construits et attestés par GitHub Actions.

## 0.3.1
- Licence Apache 2.0.
- Accès possible depuis un conteneur Docker ou Podman de la même machine.

## 0.3.0
- Formules mathématiques, mises en forme ou en code LaTeX.

## 0.2.1
- Les fichiers d'appoint (accélérateurs, projecteurs d'images) ne sont plus pris pour des modèles.

## 0.2.0
- Discussion directe avec un modèle, dans la page web et dans le terminal.

## 0.1.0
- Choix du modèle selon la machine, téléchargement vérifié, lecture des experts sur le disque, protocole d'OpenAI.
