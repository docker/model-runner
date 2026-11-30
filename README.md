# llmman

[llmman](https://github.com/llmmanorg/llmman) ([site](https://llmmanorg.github.io)) is a provider-agnostic CLI and daemon for running models. It pulls GGUF and safetensors models from OCI registries (Docker Hub, GHCR, quay, Harbor, self-hosted) or Hugging Face, serves them with the upstream inference engines unmodified, and exposes Ollama, OpenAI and Anthropic compatible APIs from one endpoint.

```sh
llmman run smollm2 "Hello, how are you?"   # pull a model and chat with it
llmman serve                               # an Ollama/OpenAI/Anthropic-compatible endpoint
llmman launch claude --model qwen3.8       # an agent on a local model
```

Models are plain OCI artifacts, so the registry, mirroring, access control and signing infrastructure you already run for container images works for models too. The commands and settings below are documented in full in the [llmman documentation](https://github.com/llmmanorg/llmman/tree/main/docs).

## Installation

**Linux, macOS:**

```sh
curl -fsSL https://llmmanorg.github.io/install.sh | sh
```

On Linux the `llmman` binary needs glibc 2.28 or newer. `--runtime bin` needs more; on an older host use `--runtime docker` (see [Choosing a runtime](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#choosing-a-runtime)).

**Windows (PowerShell):**

```powershell
irm https://llmmanorg.github.io/install.ps1 | iex
```

**Homebrew:**

```sh
brew install llmmanorg/tap/llmman
```

**Scoop:**

```powershell
scoop bucket add llmman https://github.com/llmmanorg/scoop-bucket
scoop install llmman
```

**Desktop app** (a tray icon that opens the web UI and keeps `llmman serve` running; it includes `llmman`):

- Linux: `brew install llmmanorg/tap/llmman-desktop`
- macOS (Apple Silicon): `brew install --cask llmmanorg/tap/llmman-desktop`
- Windows: install [llmman-desktop.msixbundle](https://github.com/llmmanorg/llmman/releases/latest/download/llmman-desktop.msixbundle)

**Cargo:**

```sh
cargo binstall llmman   # prebuilt binary
cargo install llmman    # build from source; needs Go 1.27.3+ (and LLVM on Windows) as well as Rust
```

**Container** (llmman in the llama.cpp server image, see [In a container](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#in-a-container)):

```sh
docker run -p 127.0.0.1:17434:17434 -e LLMMAN_API_KEYS=<key> -v llmman:/root/.local/share/llmman --entrypoint llmman ai/llmman serve
```

**Android:** `llmman-aarch64-linux-android.apk` from the [latest release](https://github.com/llmmanorg/llmman/releases/latest); see [docs/android.md](https://github.com/llmmanorg/llmman/blob/main/docs/android.md).

An upgrade leaves a running daemon alone: it keeps its build until it is restarted, and the CLI works with any version.

### Verifying your installation

```sh
# The installed version
llmman --version

# Pull a model, load it and chat with it: tests the whole setup
llmman run smollm2 "Hello"

# See what is loaded and what is stored
llmman ps
llmman list
```

`llmman run`, `pull`, `list` and the other client commands start a local `llmman serve` when nothing answers at `LLMMAN_HOST`. Set `LLMMAN_NO_AUTOSTART` to make them fail instead, for a daemon someone else manages.

### Troubleshooting

- **The first request is slow or the daemon is not up yet.** `llmman serve` fetches the engine it needs (a container image or the llama.cpp release) before it starts listening. Run `llmman serve --pull-only` once to do that fetch in the foreground with its progress, then start the daemon.
- **A model fails to load.** When the daemon runs in the background its output goes to `serve.log` next to the store (`~/.local/share/llmman/serve.log` by default on Linux and macOS). `LLMMAN_DEBUG=1` adds the engine's full command line and what the GPU probe found.
- **The wrong GPU backend is used.** `LLMMAN_LLM_LIBRARY` forces one of `cpu`, `cuda`, `cuda13`, `rocm`, `opencl`, `vulkan` or (macOS) `metal`, bypassing autodetection.
- **`llama-server` does not start on an older Linux host.** Use `--runtime docker`, or `--runtime path` with a `llama-server` of your own. See [When llama-server does not start](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#when-llama-server-does-not-start), including the Windows Smart App Control case.
- **A gated or private Hugging Face model fails to pull.** Run `llmman login hf.co`, or export `HF_TOKEN` before the daemon starts.
- **A request gets `401`.** The daemon requires an API key when it has any configured, and must have one when it binds beyond loopback unless `LLMMAN_AUTH=off`. Send it as `Authorization: Bearer <key>` or `x-api-key: <key>`; the CLI reads it from `LLMMAN_API_KEY`.
- **The port is taken.** `llmman serve` binds `127.0.0.1:17434`; `LLMMAN_HOST` changes it, and the CLI in the same environment follows.

## Running models

Models are referenced the way a container image is. A bare name such as `smollm2` or `gemma3` is a model in the `ai/` namespace on Docker Hub (or an alias from `llmman.conf`); `hf.co/owner/repo` is a Hugging Face repository; any other registry reference, such as `registry.example.com/org/model:tag`, is pulled from that registry.

```sh
llmman search gemma                        # Docker Hub and Hugging Face
llmman pull gemma3                         # fetch a model into the local store
llmman run gemma3                          # interactive chat
llmman run gemma3 "Explain Docker in one sentence"
llmman list                                # locally stored models
llmman ps                                  # models currently loaded
llmman show gemma3                         # architecture, parameters, license, template
llmman stop gemma3                         # unload a loaded model
llmman rm gemma3                           # remove it from the store
```

Models load on demand, each in its own engine process, and unload after five idle minutes (`LLMMAN_KEEP_ALIVE`, or `llmman run --keepalive`).

### Packaging and moving models

```sh
llmman build -t registry.example.com/org/mymodel:latest ./model-dir   # package files as an OCI image
llmman push registry.example.com/org/mymodel:latest                   # push it
llmman cp registry.example.com/org/mymodel:latest registry.example.com/org/mymodel:v1   # copy a local image to a new reference
llmman transfer hf.co/unsloth/Qwen3.5-0.8B-GGUF docker.io/owner/model:latest
```

`transfer` copies from any source `pull` understands straight into a registry, without a copy landing in the local store. `push` and `transfer` take `--sign-key` to publish a cosign-format signature, and `llmman verify` plus the `[verify]` trust policy check what you pull; see [docs/verification.md](https://github.com/llmmanorg/llmman/blob/main/docs/verification.md).

## Serving an API

```sh
llmman serve            # in the foreground
llmman serve --detach   # start in the background if needed, return once it is listening
```

One endpoint on `127.0.0.1:17434` speaks all three wire formats:

| API | Endpoints |
|-----|-----------|
| Ollama | `/api/chat`, `/api/generate`, `/api/embed`, `/api/tags`, `/api/ps`, `/api/pull`, ... |
| OpenAI | `/v1/chat/completions`, `/v1/completions`, `/v1/embeddings`, `/v1/models`, `/v1/responses`, `/v1/audio/transcriptions`, `/v1/audio/speech`, `/v1/images/generations`, `/v1/videos` |
| Anthropic | `/v1/messages` |

The full endpoint list is in [docs/api.md](https://github.com/llmmanorg/llmman/blob/main/docs/api.md). Any existing client works unchanged:

```sh
# OpenAI-compatible chat completion
curl http://127.0.0.1:17434/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "smollm2",
    "messages": [
      {"role": "system", "content": "You are a helpful assistant."},
      {"role": "user", "content": "Hello, how are you?"}
    ]
  }'

# Ollama-compatible chat
curl http://127.0.0.1:17434/api/chat -d '{
  "model": "smollm2",
  "messages": [{"role": "user", "content": "Hello, how are you?"}],
  "stream": false
}'

# List the models in the store
curl http://127.0.0.1:17434/api/tags

# Pull a model
curl http://127.0.0.1:17434/api/pull -d '{"model": "smollm2"}'

# Remove a model
curl -X DELETE http://127.0.0.1:17434/api/delete -d '{"model": "smollm2"}'

# An Ollama client
OLLAMA_HOST=127.0.0.1:17434 ollama run unsloth/Qwen3.5-0.8B-GGUF
```

The OpenAI response is the usual `chat.completion` object:

```json
{
  "id": "chat-12345",
  "object": "chat.completion",
  "created": 1682456789,
  "model": "smollm2",
  "choices": [
    {
      "index": 0,
      "message": {
        "role": "assistant",
        "content": "I'm doing well, thank you for asking! How can I assist you today?"
      },
      "finish_reason": "stop"
    }
  ],
  "usage": {
    "prompt_tokens": 24,
    "completion_tokens": 16,
    "total_tokens": 40
  }
}
```

From an OpenAI client library, set the base URL to `http://127.0.0.1:17434/v1`; no API key is needed on a loopback daemon.

`http://127.0.0.1:17434/` in a browser is llmman's web UI: chat with any local or hosted model, search and pull models, generate images, video and audio, and open a terminal ([docs/webui.md](https://github.com/llmmanorg/llmman/blob/main/docs/webui.md)).

### Authentication, TLS and multiple machines

A daemon the network can reach (`LLMMAN_HOST=0.0.0.0`) requires an API key on every request (`LLMMAN_API_KEYS`, or `auth.api_keys` in `llmman.conf`) unless `LLMMAN_AUTH=off`, and can terminate TLS itself with `LLMMAN_TLS_CERT` and `LLMMAN_TLS_KEY`. Several `llmman serve` daemons can also form an aggregation that looks like one endpoint; see [docs/aggregation.md](https://github.com/llmmanorg/llmman/blob/main/docs/aggregation.md).

## Launching agents and apps

`llmman launch` starts `serve` in the background if needed, preloads a local model, sets the environment the integration reads and execs it:

```sh
llmman launch                                   # list integrations and whether each is installed
llmman launch claude --model qwen3.8
llmman launch opencode --model qwen3.8
llmman launch copilot --model qwen3.8 -- -p "Explain this repository"   # arguments after -- go to the integration
```

The integrations include Claude Code, OpenCode, Codex, GitHub Copilot CLI, Factory Droid, Pi, OMP, Cline, Aider, Qwen Code, Gemini CLI, Grok Build, goose, Docker Agent, Mistral Vibe and OpenClaw. `--provider` points an integration at a hosted model instead, `--sandbox` runs it in a sandbox, and `--optimizer` makes the session cheaper; see the [llmman README](https://github.com/llmmanorg/llmman#launch-an-integration), [docs/providers.md](https://github.com/llmmanorg/llmman/blob/main/docs/providers.md) and [docs/sandbox.md](https://github.com/llmmanorg/llmman/blob/main/docs/sandbox.md).

Apps that are not integrations, such as Open WebUI or AnythingLLM, use llmman as an OpenAI-compatible provider: give them the base URL `http://127.0.0.1:17434/v1`. An app in a container needs the daemon bound to an address it can reach (`LLMMAN_HOST`), which requires an API key unless `LLMMAN_AUTH=off`; see [Authentication, TLS and multiple machines](#authentication-tls-and-multiple-machines).

## Engines and model types

llmman does not ship an inference engine. `llmman serve` picks an existing one for the model format it finds and runs it unmodified ([docs/backends.md](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md)):

| Models | Engine | Notes |
|--------|--------|-------|
| GGUF | [llama.cpp](https://github.com/ggml-org/llama.cpp) `llama-server`, at a pinned upstream release | As a container (`--runtime docker`, Linux), a downloaded prebuilt binary (`--runtime bin`) or the one on `PATH` (`--runtime path`). See [llama.cpp](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#llamacpp). |
| GGUF (DeepSeek V4 Flash and the other GGUFs ds4 publishes) | [ds4](https://github.com/antirez/ds4) `ds4-server` | From `PATH`. See [ds4](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#ds4). |
| safetensors | [vLLM](https://github.com/vllm-project/vllm) | The default for safetensors; also as a container image on Linux. See [vLLM](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#vllm). |
| safetensors | [SGLang](https://github.com/sgl-project/sglang) | With `LLMMAN_SAFETENSORS_ENGINE=sglang`; also as a container image on Linux. See [SGLang](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#sglang). |
| safetensors (macOS) | [mlx-lm](https://github.com/ml-explore/mlx-lm) | Preferred over vLLM on macOS and installed by `llmman serve`. See [MLX](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#mlx-macos). |
| Diffusers-layout safetensors (a root `model_index.json`) | [vLLM-Omni](https://github.com/vllm-project/vllm-omni) (`vllm serve --omni`) | Image and video generation. See [vLLM-Omni](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#vllm-omni-diffusers-pipelines). |
| Diffusion models: LTX-2, FLUX.2 [klein], Qwen-Image 2.1, Z-Image and Cosmos3 | llmman itself, on the ggml libraries of the llama.cpp release | Image, video and audio generation. For these models llmman is an alternative to serving them with stable-diffusion.cpp; its ggml image models for Z-Image and FLUX.2 draw their noise the way stable-diffusion.cpp's server does, so a seed gives the same image in both. See [FLUX.2 [klein]](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#flux2-klein), [Qwen-Image 2.1](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#qwen-image-21) and [Seeds](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#seeds). |
| Speech-to-text models: Canary | llmman's own speech worker, on the ggml libraries of the llama.cpp release | Transcription on `/v1/audio/transcriptions` and a live transcription session on `/v1/realtime`. The worker computes on the CPU and, under a container runtime, runs the CPU llama.cpp image, so it needs no NVIDIA Container Toolkit. Audio is PCM16 mono 16 kHz. See [Choosing a runtime](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md#choosing-a-runtime) and [docs/api.md](https://github.com/llmmanorg/llmman/blob/main/docs/api.md#openai-api-notes). |
| Speech-to-text with audio-capable GGUF models, such as Voxtral Mini | llama.cpp `llama-server` | `/v1/audio/transcriptions` is a pass-through; the model needs audio support (an `--mmproj` projector, supplied when the model image carries one). `/v1/realtime` relays llama-server's live transcription (`&intent=transcription`). See [docs/api.md](https://github.com/llmmanorg/llmman/blob/main/docs/api.md#openai-api-notes). |
| Text-to-speech models | llama.cpp `llama-server` | `/v1/audio/speech` and `/tts` for LFM3-Omni, LFM3-Audio, Soprano, Qwen3-TTS, Chatterbox, ZONOS3 and Drama 3. See [docs/api.md](https://github.com/llmmanorg/llmman/blob/main/docs/api.md#openai-api-notes). |

Tool calling, vision, structured output, embeddings (GGUF embedding models, on `/api/embed` and `/v1/embeddings`), speech-to-text (`/v1/audio/transcriptions`) and the Responses API all work. Hosted models from any provider are reached with `--provider` through the same endpoint (the provider list comes from [models.dev](https://models.dev); see `llmman providers`).

Engine settings are environment variables set before `llmman serve` starts:

| Variable | Effect |
|----------|--------|
| `LLMMAN_RUNTIME` | Where the engine comes from: `auto`, `docker`, `podman`, `bin` or `path` (same as `serve --runtime`) |
| `LLMMAN_CONTEXT_LENGTH` | Context size for llama-server, vLLM, SGLang and ds4 (default 262144 for llama-server, capped to the model's trained context) |
| `LLMMAN_SAFETENSORS_ENGINE` | `vllm` or `sglang` |
| `LLMMAN_GGUF_ENGINE` | `ds4` or `llama-server` |
| `LLMMAN_LLAMA_ARGS`, `LLMMAN_VLLM_ARGS`, `LLMMAN_SGLANG_ARGS`, `LLMMAN_DS4_ARGS` | Extra arguments appended to the engine's command line |
| `LLMMAN_KEEP_ALIVE` | How long an idle model stays loaded (default 5 minutes; `-1` never unloads) |
| `LLMMAN_MAX_LOADED_MODELS` | Caps the models kept loaded at once |

## Configuration

Settings that need a file, such as short-name aliases, provider API keys, the signature trust policy, aggregation peers, registry mirrors and launch defaults, live in `~/.config/llmman/llmman.conf` (and `/etc/llmman/llmman.conf` system-wide). `llmman config` edits it the way `git config` edits `.gitconfig`:

```sh
llmman config set aliases.gemma4 docker.io/ai/gemma4
llmman config list
```

Models are stored as an OCI Image Layout under `~/.local/share/llmman/store`; `LLMMAN_MODELS` changes it. Every setting, with its default, is in [docs/configuration.md](https://github.com/llmmanorg/llmman/blob/main/docs/configuration.md).

## Metrics

`llmman serve` exposes a Prometheus scrape endpoint at `/metrics` when started with `LLMMAN_METRICS=1`:

```sh
LLMMAN_METRICS=1 llmman serve
curl http://127.0.0.1:17434/metrics
```

See [METRICS.md](./METRICS.md).

## Kubernetes and Docker Compose

llmman ships a CSI driver, `llmman-csi`, that mounts a model artifact into a pod read-only, so vLLM, SGLang or llama.cpp can read it from a path, and example manifests that serve a mounted model with `llmman serve`. See [Kubernetes](charts/docker-model-runner/README.md). For Docker Compose, llmman has an example that runs `llmman serve` behind a Caddy gateway: [docs/compose.md](https://github.com/llmmanorg/llmman/blob/main/docs/compose.md).

## Developing in this repository

### Prerequisites

- **Go 1.25+**
- **Git**
- **Make**
- **Docker** (optional), for the Docker targets
- **CGO dependencies**, required for the server's GPU support:
  - On macOS: Xcode Command Line Tools (`xcode-select --install`)
  - On Linux: gcc/g++ and development headers
  - On Windows: MinGW-w64 or Visual Studio Build Tools

### Using the Makefile

A single `make` builds the server, the CLI and the convenience wrapper. Run `make help` for the full list; the key targets are:

- `build` - Build the Go application
- `build-cli` - Build the CLI (`docker-model` plugin)
- `install-cli` - Build and install the CLI as a Docker plugin
- `docs` - Generate CLI documentation
- `run` - Run the application locally
- `clean` - Clean build artifacts
- `test` - Run tests
- `validate-all` - **Run all CI validations locally** (lint, test, shellcheck, go mod tidy)
- `lint` - Run Go linting with golangci-lint
- `validate` - Run shellcheck validation on shell scripts
- `integration-tests` - Run integration tests (requires Docker)
- `docker-build` - Build the Docker image for current platform
- `docker-run` - Run the application in a Docker container with TCP port access and mounted model storage
- `help` - Show all available targets and configuration options

> NOTE: The [`.versions`](.versions) file is the single source of truth for all version variables (Go, vLLM, SGLang, llama-server, etc.).

## Community

For discussions about llmman, use [GitHub Issues](https://github.com/llmmanorg/llmman/issues) and pull requests on the [llmman repository](https://github.com/llmmanorg/llmman). For issues and pull requests about the code in this repository, use this repository's issue tracker.
