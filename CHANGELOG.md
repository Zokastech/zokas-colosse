# Changelog

[Français](docs/fr/VERSIONS.md)

## 0.5.2
- Mac: when macOS still holds the space of deleted files, COLOSSE shows how much and offers to get it back.
- A model that does not fit states the space needed and the space actually free.

## 0.5.1
- Disk space: a list of everything COLOSSE keeps, with sizes, and a button to delete each model.
- When a model does not fit on the disk, COLOSSE says how much to free and leads to that list.
- Windows 10, 32-bit: a dedicated package with its own text engine, and small models for old computers.
- Replaced engine versions can be deleted.

## 0.5.0
- Create images and videos: a new page, eight models, chosen and downloaded for your machine.
- Video models larger than memory: the disk takes over, slice by slice. Wan 2.2 14B and LTX-2.3 22B are offered on a 16 GB Mac.
- Animate or edit an image made here; download as PNG, WebM or MP4.
- `POST /v1/images/generations`, compatible with OpenAI.
- An image or video model entered in the text model field is recognized, and converted versions of a text model are suggested.

## 0.4.0
- Images: attach a photo or a screenshot in the chat, with a button, by drag and drop or by pasting it.
- The vision file a model needs is offered when you attach a first image, with its size, and loaded only when an image is sent.
- `GET /v1/models` reports `supports_images`; images are accepted in the OpenAI-compatible API.

## 0.3.3
- First version published on GitHub.
- Documentation in English, with a French version.
- License obligations made explicit; LICENSE and NOTICE shipped with every release.
- Font licenses included; programs built and attested by GitHub Actions.

## 0.3.1
- Apache 2.0 license.
- Reachable from a Docker or Podman container on the same machine.

## 0.3.0
- Math formulas, rendered or as LaTeX code.

## 0.2.1
- Companion files (accelerators, image projectors) are no longer mistaken for models.

## 0.2.0
- Chat directly with a model, in the web page and in the terminal.

## 0.1.0
- Model choice based on the machine, verified downloads, experts read from disk, OpenAI-compatible API.
