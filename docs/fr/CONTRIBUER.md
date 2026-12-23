# Contribuer

[English](../../CONTRIBUTING.md)

Les tickets et les propositions de code sont bienvenus, en français ou en anglais.

1. Pour un changement important, ouvrez d'abord un ticket.
2. Go 1.27 suffit : `make build`, puis `make test`. Aucune dépendance externe.
3. Ajoutez un test pour ce que vous corrigez.
4. `gofmt` sur le code ; dans l'interface, des phrases courtes et sans jargon.

Sans réseau ni gros modèle : `tools/faux_hub.py` imite Hugging Face et `tools/faux_modele.py` fabrique un modèle aux poids aléatoires, et `tools/faux_images.py` le complément d'images qui va avec.

Votre contribution est placée sous la licence Apache 2.0 du projet.
