# llmman Command Line

The `llmman` command line pulls, runs, packages and serves AI models, and launches agents against them. It talks to a local `llmman serve` daemon and starts one when nothing answers at `LLMMAN_HOST`. `llmman --help` and `llmman <command> --help` are the authoritative reference; the one-line summary of every command is in llmman's [docs/commands.md](https://github.com/llmmanorg/llmman/blob/main/docs/commands.md). Install instructions are in the [top-level README](../../README.md#installation).

## Features
- **Serve**: `llmman serve` starts an Ollama, OpenAI and Anthropic compatible endpoint on `127.0.0.1:17434`, with models loaded on demand by the upstream engine for their format (llama.cpp, ds4, vLLM, SGLang, MLX, vLLM-Omni, or llmman's own ggml diffusion code and Canary speech-to-text worker). Besides chat and embeddings, the endpoint serves speech-to-text on `/v1/audio/transcriptions` and `/v1/realtime`. GPU support is detected automatically; see [docs/backends.md](https://github.com/llmmanorg/llmman/blob/main/docs/backends.md).
- **Run Models**: Execute models with a prompt or in interactive chat mode, supporting multiline input (`"""`). The same command works against a hosted provider with `--provider`.
- **List Models**: View the models stored locally, or a hosted provider's models with `llmman list --provider`, with a Go-template `--format` for scripting.
- **Package Models**: Package model files, such as GGUF files, into a local OCI image with `llmman build`, then `llmman push` it to any OCI registry, optionally signed. `--label` adds labels to the image config.
- **Configure Models**: Set context size, keep-alive, engine arguments and other daemon settings through environment variables and `llmman.conf` (`llmman config`).
- **Logs & Status**: `llmman ps` lists the loaded models, `llmman log` shows the prompts the daemon has seen, and `llmman usage` shows tokens and cost.
- **Copy, Pull, Push, Remove, Unload, Transfer**: Full lifecycle management for model artifacts. `llmman transfer` copies directly from one location to another, for example from Hugging Face into a registry, without a copy in the local store.
- **Launch Agents**: `llmman launch` points Claude Code, OpenCode, Codex and other integrations at a local or hosted model.

## Usage
Run `llmman --help` to see all commands and options.

### Common Commands
- `llmman serve` — Start the inference server (`--detach` returns once it is listening, `--runtime` picks where the engine comes from)
- `llmman run MODEL [PROMPT]` — Run a model with a prompt or enter chat mode
- `llmman list` — List the models in the local store
- `llmman ps` — List the models currently loaded
- `llmman stop MODEL` — Unload a model
- `llmman pull REFERENCE` — Pull a model from a registry or Hugging Face
- `llmman search QUERY` — Search Docker Hub and Hugging Face
- `llmman show MODEL` — Show a model's architecture, parameters, license and template
- `llmman build -t REFERENCE [DIR]` — Package the files in a directory into a local OCI image
- `llmman push REFERENCE` — Push a local image to a registry
- `llmman cp SOURCE DESTINATION` — Copy a local image to a new reference
- `llmman rm REFERENCE...` — Remove local images
- `llmman transfer SOURCE DESTINATION` — Transfer an image directly from one location to another
- `llmman verify REFERENCE` — Check a registry model's signatures against trusted public keys
- `llmman login` / `llmman logout` — Log in to or out of a container registry, Hugging Face, or (`--provider`) a hosted provider
- `llmman config` — Read and write `llmman.conf` settings
- `llmman log` — Show the prompts the daemon has seen
- `llmman usage` — Show the tokens and cost of what the daemon has served
- `llmman providers` — List the hosted providers `--provider` can route to
- `llmman launch [INTEGRATION]` — Launch an integration, or list the available ones

## Example: Interactive Chat
```bash
llmman run gemma3 "What is the capital of France?"
```
Or enter chat mode:
```bash
llmman run gemma3
> """
Tell me a joke.
"""
```
`/bye` leaves chat mode.

## Advanced
- **Packaging:**
  `llmman build` stores each file of the directory as a layer of an OCI image (`--raw` stores each file without a tar wrapper, so the layer digest is the file's SHA-256), and `--label KEY=VALUE` embeds labels in the image config. `llmman push --sign-key` publishes a cosign-format signature beside the image.
- **Environment:**
  `LLMMAN_HOST` is where the daemon listens and where every client connects. `LLMMAN_API_KEY` is the key the CLI presents to a daemon that requires one. See [docs/configuration.md](https://github.com/llmmanorg/llmman/blob/main/docs/configuration.md) for every setting.

## Development
The Go sources in this directory build the `docker model` CLI plugin and have their own tests and generated reference documentation:
- **Run unit tests:**
  ```bash
  make unit-tests
  ```
- **Generate docs:**
  ```bash
  make docs
  ```

## License
[Apache 2.0](LICENSE)
