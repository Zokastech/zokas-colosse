# ZOKAS COLOSSE

[![Tests](https://github.com/Zokastech/zokas-colosse/actions/workflows/ci.yml/badge.svg)](https://github.com/Zokastech/zokas-colosse/actions/workflows/ci.yml) [![License: Apache 2.0](https://img.shields.io/badge/license-Apache%202.0-b9461c)](LICENSE) · [Français](docs/fr/README.md)

**Run a large AI model on a small machine.** COLOSSE finds a model that fits your memory and disk, downloads it, and reads from disk only the parts each token needs.

![The COLOSSE model library](docs/images/bibliotheque.png)

Measured on a 16 GB M5 Mac: Qwen4 35B (33 GB) at 17.6 tokens per second. Results depend mostly on your disk speed, and COLOSSE estimates the speed before you download anything.

> The app interface is in French. Button names below are given in French, with a translation.

## Install

Get the file for your system from the [latest release](https://github.com/Zokastech/zokas-colosse/releases/latest).

| System | File |
|---|---|
| Apple Silicon Mac | `colosse-macos-arm64` |
| Intel Mac | `colosse-macos-intel` |
| Linux (glibc 2.38 or later) | `colosse-linux-x64`, `colosse-linux-arm64` |
| Windows, not yet verified | `colosse-windows-x64.exe`, `colosse-windows-arm64.exe` |

On a Mac:

```sh
cd ~/Downloads
xattr -d com.apple.quarantine colosse-macos-arm64   # the program is not signed by Apple
chmod +x colosse-macos-arm64
./colosse-macos-arm64
```

With Go 1.27: `go install github.com/zokastech/zokas-colosse/cmd/colosse@latest`.

The page http://127.0.0.1:17900 opens. Click **Trouver le meilleur pour moi** (find the best one for me), then **Télécharger** (download). On first load, COLOSSE also installs the official llama.cpp engine (about 16 MB) after verifying its checksum.

To verify a file: `gh attestation verify colosse-macos-arm64 --repo Zokastech/zokas-colosse`, or use `SHA256SUMS.txt`.

## Chat

On the **Discuter** (chat) page, choose a model and write. The answer appears as it is computed, along with its speed. You can stop, retry or continue an answer, edit a message, attach a text file, give instructions and adjust reasoning. When a chat outgrows the model's context, the oldest messages are no longer sent; a line marks where.

Math: the **Formules** setting at the top of the chat shows formulas rendered or as LaTeX code. **Voir le LaTeX** (show LaTeX), under a message, switches that message only. COLOSSE recognizes `$…$`, `$$…$$`, `\(…\)`, `\[…\]` and environments such as `align` and `matrix`.

Chats are stored in `discussions/` in the data folder, unencrypted and readable by your account only.

In the terminal: `colosse chat`, or `colosse chat MODEL-NAME`. Those chats are not saved.

## Use it from other apps

Any OpenAI-compatible app can use `http://127.0.0.1:17900/v1`. No key is needed on your own machine.

In **ZOKAS ORBIT** (0.4.1 or later): **Modèles d'IA** (AI models), **Ajouter un fournisseur** (add a provider), type **ZOKAS COLOSSE**, then **Tester et lister les modèles** (test and list models). In **ZOKAS Automate**: **Moteur IA** (AI engine), **ZOKAS COLOSSE**.

## Good to know

- On a Mac, models are stored in `~/Library/Application Support/zokas-colosse/modeles`. For a fast external drive: `COLOSSE_MODELS=/Volumes/DRIVE/models`.
- One model is loaded at a time. Memory is freed after 15 idle minutes.
- An interrupted download resumes where it stopped, even after a restart.
- Nothing leaves your machine except downloads from Hugging Face and GitHub.
- `colosse aide` lists the settings; `colosse conseil` finds the best model from the terminal.
- A **dense** model larger than your memory stays very slow, because it is read in full for every token. Mixture-of-experts models are what makes this work.
- Images are not supported yet, only text.

## Develop

Go 1.27, `make test`, `make dist`. Tests against the real engine need two variables, described in the [Makefile](Makefile).

[Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [Changelog](CHANGELOG.md) · [How it works](docs/HOW_IT_WORKS.md) · [Third-party components](THIRD_PARTY.md)

## License

Free and open source for any use, including commercial: [Apache 2.0](LICENSE). No account, no key.

**If you sell, copy or redistribute COLOSSE, modified or not, you must keep the original license.** As the license requires:

- include the [LICENSE](LICENSE) and the content of the [NOTICE](NOTICE) file, which credits ZokasTech and this project;
- keep the copyright notices in the source files;
- state clearly in each file you changed that you changed it.

The ZOKAS COLOSSE name and logo remain those of ZokasTech: give a modified version another name.

© 2026 ZokasTech. COLOSSE downloads and runs llama.cpp (MIT) unmodified. Each model keeps its own license: read it on the model's page before commercial use.
