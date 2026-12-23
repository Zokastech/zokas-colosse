# How it works, and security

[Français](fr/FONCTIONNEMENT.md)

| Folder | Role |
|---|---|
| `internal/hw` | Memory, chip, disk; read speed measured without the system cache |
| `internal/gguf` | Reads a model's header: fixed part, experts, tables read from disk |
| `internal/plan` | Predicts: in memory, streamed, slow or impossible |
| `internal/hub` | Hugging Face: versions, download, resume, checksum |
| `internal/engine` | Installs and drives `llama-server` and `sd-server` |
| `internal/server` | Library, loading, OpenAI-compatible API, interface |

## Why llama.cpp rather than a custom engine

It is already fast on Apple Silicon, supports recent model families and, since build b13435, can keep the useful experts in memory and read the others from disk (`--moe-cache-fit`). Rewriting that would have produced a slower, less compatible engine. COLOSSE adds what surrounds it: choice, prediction, download, recovery and simplicity.

## Prediction

Bytes read per token = size of the experts × (used ÷ total) × share not held in memory. The minimum speed is the disk speed divided by that number. The assumption is cautious: every expert is equally likely to be used. The measured speed replaces the prediction after the first answer. Compute time is not counted, so real speed can be lower on a machine with a slow processor and a fast disk.

## Images

The vision file (`mmproj`) comes from the model's own repository and is verified like the model. A text-only request never loads it. The first request with an image reloads the model with it, which can take a minute; it then stays until the model is unloaded. The engine counts its memory, so fewer experts are kept in memory meanwhile.

## Creating images and videos

A creation model is made of several files: a text encoder, the model itself, a decoder. They take turns, so memory only has to hold the largest one plus the working space. On a Mac each file is read from disk when its turn comes, then released.

When the model itself is larger than memory, stable-diffusion.cpp runs it in slices, read again at each step. Extra reading per video = model size × number of steps. For LTX-2.3 (14 GB, 8 steps) that is 114 GB, about 20 seconds at 6 GB per second. Compute time comes on top and is usually much longer. Models that need few steps are preferred for that reason.

On Apple chips the engine decodes video very slowly with the standard decoder, so COLOSSE uses the small TAEHV decoders there, slightly less detailed. If the graphics chip returns a blank image, the image is made again with decoding on the processor, and that setting is remembered.

One engine runs at a time: an answer in progress is finished before a creation starts, and the other way round.

## Security

- Listens locally by default. Beyond this machine, `COLOSSE_KEY` is required.
- Unknown host names and foreign web pages are refused.
- Engine: the checksum published by GitHub is required, the archive is checked (paths and links), and a random key is used at each start.
- Models: pinned version, SHA-256 verified before the first load.
- Chat: model output is never interpreted as HTML, only http(s) links are clickable, and the terminal receives no control characters.
- Creations: started only from text or from an image made here. The engine's key is passed through a file readable by your account only, deleted once the engine has started.
- `HF_TOKEN` is neither stored nor displayed.
