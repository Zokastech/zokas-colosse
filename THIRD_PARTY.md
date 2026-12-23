# Third-party components

[Français](docs/fr/COMPOSANTS.md)

Included: KaTeX (MIT, license in `internal/server/web/katex/LICENSE`), the Figtree and League Spartan fonts (SIL OFL 1.1, licenses in `internal/server/web/licences`), and the Go standard library (BSD-3).

The Windows 32-bit package also includes llama.cpp (MIT), built unmodified by `tools/win32/paquet.sh`.

Downloaded on first use, neither included nor modified: llama.cpp (MIT) and stable-diffusion.cpp (MIT). Used if already installed: ffmpeg. Each model keeps its own license.
