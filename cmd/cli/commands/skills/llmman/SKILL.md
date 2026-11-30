---
name: llmman
description: Skills for using llmman to run local LLM inference
---

# llmman

llmman is a provider-agnostic CLI and daemon that runs GGUF and safetensors models from OCI registries (Docker Hub, GHCR, quay, Harbor, self-hosted) or Hugging Face, using the upstream inference engines unmodified. This skill helps you effectively use llmman for local LLM inference in your development workflow.

## Workflow

When helping users with local LLM inference using llmman:

1. **Check if llmman is available** by running `llmman --version`. If it is not installed, see https://github.com/llmmanorg/llmman#install (for example `curl -fsSL https://llmmanorg.github.io/install.sh | sh` on Linux and macOS, or `brew install llmmanorg/tap/llmman`)

2. **List available models** with `llmman list` to see what's already pulled, and `llmman ps` for what is loaded

3. **Search for models** on Docker Hub or Hugging Face:
   - `llmman search <query>` to find models
   - A bare name is a model in the `ai/` namespace on Docker Hub. Popular models include: `gemma3`, `llama3.2`, `smollm2`, `qwen3`
   - `hf.co/<owner>/<repo>` is a Hugging Face repository

4. **Pull models** before running (running pulls them if needed): `llmman pull <model>`

5. **Run models** for inference:
   - One-time prompt: `llmman run smollm2 "Your prompt here"`
   - Interactive chat: `llmman run smollm2`
   - Keep the model loaded after the last request: `llmman run --keepalive -1 smollm2` (a duration such as `30m` also works; the default is the daemon's five minutes)

6. **Use the OpenAI-compatible API** for programmatic access:
   - Base URL: `http://127.0.0.1:17434/v1`
   - Chat completions endpoint: `http://127.0.0.1:17434/v1/chat/completions`
   - Speech-to-text (transcription) endpoint: `http://127.0.0.1:17434/v1/audio/transcriptions`, with a Canary speech model or an audio-capable GGUF model
   - This is compatible with OpenAI client libraries. The same daemon also speaks the Ollama API (`/api/chat`, `/api/generate`, `/api/embed`, ...) and the Anthropic API (`/v1/messages`)

7. **Launch an agent** on a local model: `llmman launch claude --model smollm2`. `llmman launch` with no arguments lists the supported integrations.

## API Usage

llmman exposes an OpenAI-compatible REST API:

```bash
# Chat completions
curl http://127.0.0.1:17434/v1/chat/completions \
  -H "Content-Type: application/json" \
  -d '{
    "model": "smollm2",
    "messages": [
      {"role": "system", "content": "You are a helpful assistant."},
      {"role": "user", "content": "Hello!"}
    ]
  }'
```

For Python with the OpenAI library:

```python
from openai import OpenAI

client = OpenAI(
    base_url="http://127.0.0.1:17434/v1",
    api_key="not-needed"  # no key is required by a daemon on loopback
)

response = client.chat.completions.create(
    model="smollm2",
    messages=[{"role": "user", "content": "Hello!"}]
)
```

## Key Commands

| Command | Description |
|---------|-------------|
| `llmman run <model> [prompt]` | Run a model with optional prompt |
| `llmman pull <model>` | Pull a model from a registry |
| `llmman list` | List downloaded models |
| `llmman search <query>` | Search for models |
| `llmman ps` | Show running models |
| `llmman stop <model>` | Unload a running model |
| `llmman rm <model>` | Remove a model |
| `llmman show <model>` | Show model details |
| `llmman serve` | Start the inference server (`--detach` for the background) |
| `llmman launch <integration>` | Launch an agent configured to use llmman |

## Best Practices

- Use smaller models (like `smollm2`) for faster responses during development
- Keep a model loaded with `--keepalive -1` (or `LLMMAN_KEEP_ALIVE=-1` for the daemon) for better performance in scripts
- Models unload after five idle minutes by default
- Use the OpenAI-compatible API for integration with existing tools
- Use `--provider` (see `llmman providers`) to send the same commands to a hosted model

## References

See [references/llmman-guide.md](references/llmman-guide.md) for detailed documentation.
