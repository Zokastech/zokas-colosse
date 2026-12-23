# How it works, and security

[Français](fr/FONCTIONNEMENT.md)

| Folder | Role |
|---|---|
| `internal/hw` | Memory, chip, disk; read speed measured without the system cache |
| `internal/gguf` | Reads a model's header: fixed part, experts, tables read from disk |
| `internal/plan` | Predicts: in memory, streamed, slow or impossible |
| `internal/hub` | Hugging Face: versions, download, resume, checksum |
| `internal/engine` | Installs and drives `llama-server` |
| `internal/server` | Library, loading, OpenAI-compatible API, interface |

## Why llama.cpp rather than a custom engine

It is already fast on Apple Silicon, supports recent model families and, since build b13435, can keep the useful experts in memory and read the others from disk (`--moe-cache-fit`). Rewriting that would have produced a slower, less compatible engine. COLOSSE adds what surrounds it: choice, prediction, download, recovery and simplicity.

## Prediction

Bytes read per token = size of the experts × (used ÷ total) × share not held in memory. The minimum speed is the disk speed divided by that number. The assumption is cautious: every expert is equally likely to be used. The measured speed replaces the prediction after the first answer. Compute time is not counted, so real speed can be lower on a machine with a slow processor and a fast disk.

## Security

- Listens locally by default. Beyond this machine, `COLOSSE_KEY` is required.
- Unknown host names and foreign web pages are refused.
- Engine: the checksum published by GitHub is required, the archive is checked (paths and links), and a random key is used at each start.
- Models: pinned version, SHA-256 verified before the first load.
- Chat: model output is never interpreted as HTML, only http(s) links are clickable, and the terminal receives no control characters.
- `HF_TOKEN` is neither stored nor displayed.
