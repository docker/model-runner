# llmman Complete Guide

## Overview

llmman is a CLI and daemon (`llmman serve`) that runs models from OCI registries or Hugging Face with the upstream inference engines, and exposes Ollama, OpenAI and Anthropic compatible APIs from one endpoint, `127.0.0.1:17434` by default. The full documentation is at https://github.com/llmmanorg/llmman/tree/main/docs.

## Installation

### Linux and macOS
```bash
curl -fsSL https://llmmanorg.github.io/install.sh | sh
```

### Windows (PowerShell)
```powershell
irm https://llmmanorg.github.io/install.ps1 | iex
```

### Homebrew, Scoop and Cargo
```bash
brew install llmmanorg/tap/llmman
scoop bucket add llmman https://github.com/llmmanorg/scoop-bucket && scoop install llmman
cargo binstall llmman
```

The desktop app (`brew install llmmanorg/tap/llmman-desktop` on Linux, `brew install --cask llmmanorg/tap/llmman-desktop` on macOS, an `.msixbundle` on Windows) and a container image (`docker run ... --entrypoint llmman ai/llmman serve`) include `llmman` too.

### Verify Installation
```bash
llmman --version
llmman run smollm2 "Hello"
```

## CLI Commands

### Model Management

```bash
# Pull a model
llmman pull gemma3

# List local models
llmman list

# Remove a model
llmman rm gemma3

# Show model details
llmman show gemma3

# Copy a local model to a new reference
llmman cp registry.example.com/org/gemma3:latest registry.example.com/org/gemma3:v1
```

### Running Models

```bash
# Interactive chat mode
llmman run smollm2

# Single prompt
llmman run smollm2 "Explain Docker in one sentence"

# Keep the model loaded after the last request (a negative value never unloads it)
llmman run --keepalive -1 smollm2

# Unload a model right away
llmman stop smollm2

# With debug logging in the daemon's engine launch
LLMMAN_DEBUG=1 llmman serve
```

### Model Discovery

```bash
# Search Docker Hub and Hugging Face
llmman search llama

# Search one registry only
llmman search --registry hf bartowski
llmman search --registry docker llama
```

### Status and Monitoring

```bash
# Show loaded models
llmman ps

# The prompts the daemon has seen, newest first
llmman log

# Tokens and cost per model
llmman usage --since yesterday
```

### Daemon Management

```bash
# Start in the foreground
llmman serve

# Start in the background if needed, return once it is listening
llmman serve --detach

# Fetch the engine now, with progress, then exit
llmman serve --pull-only
```

Client commands start a daemon when nothing answers at `LLMMAN_HOST`. A running daemon keeps the options it started with.

### Agents

```bash
# List supported integrations and whether each is installed
llmman launch

# Start an agent on a local model
llmman launch claude --model qwen3.8
```

## OpenAI-Compatible API

llmman exposes an OpenAI-compatible API on port 17434, next to the Ollama API (`/api/...`) and the Anthropic API (`/v1/messages`).

### Endpoints

- `POST /v1/chat/completions` - Chat completions
- `POST /v1/completions` - Text completions
- `POST /v1/embeddings` - Embeddings
- `POST /v1/responses` - Responses API
- `GET /v1/models` - List available models
- `POST /v1/audio/transcriptions`, `POST /v1/audio/speech` - Speech to text, text to speech
- `POST /v1/images/generations`, `POST /v1/videos` - Image and video generation with a diffusion model
- `GET /api/tags` - List the models in the store (Ollama API)
- `POST /api/pull` - Pull a model (Ollama API)
- `DELETE /api/delete` - Delete a model (Ollama API)

The full list is in https://github.com/llmmanorg/llmman/blob/main/docs/api.md.

### Chat Completions

```bash
curl http://127.0.0.1:17434/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "smollm2",
    "messages": [
      {"role": "system", "content": "You are a helpful assistant."},
      {"role": "user", "content": "What is Docker?"}
    ],
    "temperature": 0.7,
    "max_tokens": 500
  }'
```

### Streaming Responses

```bash
curl http://127.0.0.1:17434/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "smollm2",
    "messages": [{"role": "user", "content": "Tell me a story"}],
    "stream": true
  }'
```

### Speech-to-Text

Pull a speech model first (`llmman pull <model>`), then post the audio as `multipart/form-data`:

```bash
curl http://127.0.0.1:17434/v1/audio/transcriptions \
  -F file=@audio.wav \
  -F model=<speech-model>
```

A Canary speech model takes the fields `file`, `model`, `language` (default `en`) and `response_format` (only `json`), and needs a PCM16 mono 16 kHz WAV file. `/v1/realtime?model=<model>` is the WebSocket for live transcription; a Canary model takes base64 PCM16 at 16000 Hz there. See https://github.com/llmmanorg/llmman/blob/main/docs/api.md.

### Authentication

A daemon bound to loopback needs no key. One that is reachable from the network (`LLMMAN_HOST=0.0.0.0`) requires one of `LLMMAN_API_KEYS` on every request, as `Authorization: Bearer <key>` or `x-api-key: <key>`, unless `LLMMAN_AUTH=off`.

## Language SDK Examples

### Python (OpenAI Library)

```python
from openai import OpenAI

client = OpenAI(
    base_url="http://127.0.0.1:17434/v1",
    api_key="not-needed"
)

# Chat completion
response = client.chat.completions.create(
    model="smollm2",
    messages=[
        {"role": "system", "content": "You are a helpful assistant."},
        {"role": "user", "content": "Hello!"}
    ]
)
print(response.choices[0].message.content)

# Streaming
stream = client.chat.completions.create(
    model="smollm2",
    messages=[{"role": "user", "content": "Tell me a joke"}],
    stream=True
)
for chunk in stream:
    if chunk.choices[0].delta.content:
        print(chunk.choices[0].delta.content, end="")
```

### JavaScript/TypeScript

```javascript
import OpenAI from 'openai';

const client = new OpenAI({
  baseURL: 'http://127.0.0.1:17434/v1',
  apiKey: 'not-needed'
});

const response = await client.chat.completions.create({
  model: 'smollm2',
  messages: [{ role: 'user', content: 'Hello!' }]
});

console.log(response.choices[0].message.content);
```

### Go

```go
package main

import (
    "context"
    "fmt"
    "github.com/sashabaranov/go-openai"
)

func main() {
    config := openai.DefaultConfig("not-needed")
    config.BaseURL = "http://127.0.0.1:17434/v1"
    client := openai.NewClientWithConfig(config)

    resp, err := client.CreateChatCompletion(
        context.Background(),
        openai.ChatCompletionRequest{
            Model: "smollm2",
            Messages: []openai.ChatCompletionMessage{
                {Role: "user", Content: "Hello!"},
            },
        },
    )
    if err != nil {
        panic(err)
    }
    fmt.Println(resp.Choices[0].Message.Content)
}
```

## Popular Models

A bare name is a model in the `ai/` namespace on Docker Hub; `llmman search` finds more, and `hf.co/<owner>/<repo>` pulls from Hugging Face.

| Model | Description |
|-------|-------------|
| `smollm2` | Fast, small model for quick tasks |
| `gemma3` | Google's Gemma 3 model |
| `llama3.2` | Meta's Llama 3.2 |
| `qwen3` | Alibaba's Qwen 3 |
| `phi4` | Microsoft's Phi-4 |
| `mistral` | Mistral AI's base model |

## Engines and Model Types

`llmman serve` picks an existing engine for the model format it finds and runs it unmodified (https://github.com/llmmanorg/llmman/blob/main/docs/backends.md):

- GGUF: llama.cpp's `llama-server` at a pinned release (container, downloaded binary, or `PATH`), or ds4's `ds4-server` for DeepSeek V4 Flash and the other GGUFs ds4 publishes
- safetensors: vLLM, SGLang (`LLMMAN_SAFETENSORS_ENGINE=sglang`), or mlx-lm on macOS
- Diffusers-layout safetensors: vLLM-Omni (`vllm serve --omni`)
- Diffusion models served by llmman itself on ggml: LTX-2 (image, video and audio), FLUX.2 [klein], Qwen-Image 2.1, Z-Image and Cosmos3. For these models llmman is an alternative to serving them with stable-diffusion.cpp
- Speech-to-text: Canary speech models, which llmman runs in its own worker on ggml (on the CPU, with PCM16 mono 16 kHz WAV input), and audio-capable GGUF models served by llama.cpp (the model needs an `--mmproj` projector), such as Voxtral Mini. Endpoints: `/v1/audio/transcriptions` and `/v1/realtime`
- Text-to-speech: llama.cpp's text-to-speech models on `/v1/audio/speech`
- Embeddings: GGUF embedding models on `/api/embed` and `/v1/embeddings`

```bash
llmman run unsloth/LTX-2.3-GGUF "Draw a cat"        # saves an image
llmman run qwen-image-2.1 "A manatee in a sunlit lagoon"
LLMMAN_SAFETENSORS_ENGINE=sglang llmman serve        # safetensors through SGLang
```

## Configuration

### Environment Variables

Set these before `llmman serve` starts:

- `LLMMAN_HOST` - Where the daemon listens and the clients connect (default `127.0.0.1:17434`)
- `LLMMAN_MODELS` - Local store directory (default `~/.local/share/llmman/store`)
- `LLMMAN_CONTEXT_LENGTH` - Context size for llama-server, vLLM, SGLang and ds4
- `LLMMAN_KEEP_ALIVE` - How long an idle model stays loaded (default 5 minutes)
- `LLMMAN_RUNTIME` - Where the engine comes from: `auto`, `docker`, `podman`, `bin` or `path`
- `LLMMAN_API_KEYS` - Keys every request must present

### Model Configuration

Context size is the daemon's `LLMMAN_CONTEXT_LENGTH`, or `options.num_ctx` on a single `/api/chat` or `/api/generate` request for a llama-server model. Extra engine arguments go in `LLMMAN_LLAMA_ARGS`, `LLMMAN_VLLM_ARGS`, `LLMMAN_SGLANG_ARGS` or `LLMMAN_DS4_ARGS`. Persistent settings (aliases, provider keys, trust policy, launch defaults) are in `llmman.conf`, edited with `llmman config`:

```bash
llmman config set aliases.gemma4 docker.io/ai/gemma4
llmman show gemma3
```

## Troubleshooting

### llmman Not Found
```bash
# Re-run the installer, or install with Homebrew
curl -fsSL https://llmmanorg.github.io/install.sh | sh
brew install llmmanorg/tap/llmman
```

### Model Loading Issues
```bash
# See what the GPU probe found and the engine's command line
LLMMAN_DEBUG=1 llmman serve

# What is loaded
llmman ps

# Fetch the engine ahead of time, with progress
llmman serve --pull-only
```

When the daemon runs in the background its output is in `serve.log` next to the store (`~/.local/share/llmman/serve.log` by default on Linux and macOS).

### Performance Tips

1. **Use smaller models** for development and testing
2. **Keep models loaded** with `--keepalive -1` or `LLMMAN_KEEP_ALIVE=-1` before heavy usage
3. **Monitor memory** - larger models require more RAM; `llmman search` shows how much of this machine's model memory each default download takes (the FIT column)
4. **GPU acceleration** is detected automatically; `LLMMAN_LLM_LIBRARY` overrides the choice

## Resources

- [llmman documentation](https://github.com/llmmanorg/llmman/tree/main/docs)
- [llmman site](https://llmmanorg.github.io)
- [Model Specification](https://github.com/docker/model-spec/blob/main/spec.md)
