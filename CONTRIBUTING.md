# Contributing

[Français](docs/fr/CONTRIBUER.md)

Issues and pull requests are welcome, in English or French.

1. For a significant change, open an issue first.
2. Go 1.27 is all you need: `make build`, then `make test`. There are no external dependencies.
3. Add a test for what you fix.
4. Run `gofmt`. Interface text is in French: short sentences, no jargon.

Without a network or a large model: `tools/faux_hub.py` mimics Hugging Face, and `tools/faux_modele.py` builds a model with random weights, and `tools/faux_images.py` a matching vision file.

Your contribution is released under the project's Apache 2.0 license.
