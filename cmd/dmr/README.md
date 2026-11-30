# dmr and llmman

`llmman` is the single binary that bundles both the inference daemon and the model management CLI, with no dependency on Docker Desktop or a running Docker Engine. Install it as described in the [top-level README](../../README.md#installation), then use the equivalents below in place of the `dmr` commands built from this directory.

| `dmr` | `llmman` |
|-------|----------|
| `dmr serve` | `llmman serve` (foreground), or `llmman serve --detach` |
| `dmr pull ai/gemma3` | `llmman pull gemma3` |
| `dmr run ai/gemma3 "Hi"` | `llmman run gemma3 "Hi"` |
| `dmr ls` | `llmman list` |
| `dmr ps` | `llmman ps` |
| `dmr rm ai/gemma3` | `llmman rm gemma3` |

A bare name such as `gemma3` is a model in the `ai/` namespace on Docker Hub. A reference with a `/`, such as `ai/gemma3`, is read as a Hugging Face repository; write `docker.io/ai/gemma3` for the Docker Hub model explicitly.

## How it fits together

- `llmman serve` runs the daemon. It listens on TCP port `17434` by default, on `127.0.0.1`; `LLMMAN_HOST` (`[scheme://][host][:port]`) changes that, and every `llmman` client in the same environment connects to it too.
- Every other `llmman` subcommand is a client of that daemon, so `pull`, `run`, `list` and the others start a local `llmman serve` when nothing answers at `LLMMAN_HOST`. Set `LLMMAN_NO_AUTOSTART` to make them fail instead, for a daemon someone else manages.
- The daemon speaks the Ollama, OpenAI and Anthropic wire formats on that one port; see [llmman's docs/api.md](https://github.com/llmmanorg/llmman/blob/main/docs/api.md).
- There is no container to manage for the daemon itself: the Docker-Engine-only runner management commands have no counterpart. `llmman serve --runtime docker` only chooses where the inference engine comes from (see [docs/backends.md](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#choosing-a-runtime)).

## Building

```
make build-dmr         # native build, output ./dmr (or dmr.exe on Windows)
make build-dmr-cross   # cross-compile every published target into dist/dmr/<os>-<arch>/
```
