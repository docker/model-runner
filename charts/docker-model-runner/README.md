# llmman on Kubernetes

llmman has two Kubernetes pieces, both in the [llmman repository](https://github.com/llmmanorg/llmman):

- `llmman-csi`, a [CSI](https://kubernetes-csi.github.io/docs/) node driver that mounts a [ModelPack](https://github.com/modelpack/model-spec) model artifact into a pod, read-only, as the complete model directory. vLLM, SGLang, llama.cpp and anything else that reads a model from a directory can point straight at it. It installs from the Helm chart in `deploy/helm/llmman-csi`.
- Example manifests in `deploy/examples` that run vLLM, SGLang or llama.cpp against a mounted model, and that serve a mounted model with `llmman serve` (the Ollama, OpenAI and Anthropic compatible API, API keys and model list in front of vLLM).

The driver name, `model.csi.modelpack.org`, and the volume attribute, `model.csi.modelpack.org/reference`, are the same as [modelpack/model-csi-driver](https://github.com/modelpack/model-csi-driver)'s, so a pod written for that driver runs unchanged. The reference is any reference `llmman pull` understands, including `hf.co/...`.

```yaml
volumes:
  - name: model-volume
    csi:
      driver: model.csi.modelpack.org
      volumeAttributes:
        model.csi.modelpack.org/reference: "registry.example.com/models/qwen3-0.6b:latest"
```

## Requirements

- Kubernetes 1.25 or later, on Linux nodes with overlayfs.
- A release namespace that allows privileged pods, because the driver bind-mounts under the kubelet's pod directories. With Pod Security admission:

  ```
  kubectl label namespace llmman-csi pod-security.kubernetes.io/enforce=privileged
  ```
- A node directory with room for the models (`storage.hostPath`, default `/var/lib/llmman-csi`).

## Quickstart

From a checkout of the llmman repository, install the driver:

```
helm upgrade --install llmman-csi deploy/helm/llmman-csi \
    --namespace llmman-csi --create-namespace \
    --set image.tag=<release version>
kubectl -n llmman-csi get pods
kubectl get csinodes -o custom-columns=NODE:.metadata.name,DRIVERS:.spec.drivers[*].name
```

Every node that should mount models appears in `get csinodes` once its driver pod is running.

### Serve a mounted model with `llmman serve`

[`deploy/examples/llmman-serve-vllm.yaml`](https://github.com/llmmanorg/llmman/blob/main/deploy/examples/llmman-serve-vllm.yaml) is a Deployment and a Service for a safetensors model served by vLLM through `llmman serve`. A pod binds every address, so the daemon refuses to start without API keys; create the Secret the file names first:

```
kubectl create secret generic llmman-api-keys --from-literal=keys="$(openssl rand -hex 24)"
kubectl apply -f deploy/examples/llmman-serve-vllm.yaml
kubectl wait --for=condition=Available deployment/llmman-serve --timeout=1h
```

The Service listens on port `17434`. Reach it and ask for the model the example serves:

```
kubectl port-forward service/llmman-serve 17434:17434
curl http://127.0.0.1:17434/v1/chat/completions \
  -H "Authorization: Bearer <key>" -H "Content-Type: application/json" \
  -d '{"model": "qwen3.8:27b-nvfp4", "messages": [{"role": "user", "content": "Hello"}]}'
```

The model loads on the first request and can take many minutes. Before using the example, edit `LLMMAN_MODEL_DIRS` and the volume's `reference`, pin the init container's image to a `docker.io/ai/llmman:server-<version>` release that has `LLMMAN_MODEL_DIRS`, and choose the vLLM image you want. A GGUF volume is served the same way by an image that has `llama-server`, such as an `ai/llmman:server-*` image: drop the init container and set `command: ["llmman", "serve"]`. A Diffusers pipeline or a speech model is refused for a mounted directory; those run from the store.

### Run an engine directly against the volume

The same artifact runs under different servers (only the llama.cpp one has been run, see [What has been verified](https://github.com/llmmanorg/llmman/blob/main/docs/kubernetes.md#what-has-been-verified)):

- [`vllm-pod.yaml`](https://github.com/llmmanorg/llmman/blob/main/deploy/examples/vllm-pod.yaml)
- [`sglang-pod.yaml`](https://github.com/llmmanorg/llmman/blob/main/deploy/examples/sglang-pod.yaml)
- [`llama-cpp-pod.yaml`](https://github.com/llmmanorg/llmman/blob/main/deploy/examples/llama-cpp-pod.yaml)
- [`persistent-volume.yaml`](https://github.com/llmmanorg/llmman/blob/main/deploy/examples/persistent-volume.yaml), for a pre-provisioned PersistentVolume instead of an inline volume. There is no dynamic provisioning.

## Helm Configuration

The values are documented in `deploy/helm/llmman-csi/values.yaml`. The ones you are most likely to set:

| Parameter | Description | Default |
|-----------|-------------|---------|
| `image.tag` | The release to run | chart `appVersion` |
| `driverName` | Name of the driver and of the `CSIDriver` | `model.csi.modelpack.org` |
| `kubeletDir` | The kubelet's `--root-dir`; change it only if it is not the default | `/var/lib/kubelet` |
| `storage.hostPath` | Where each node keeps pulled models | `/var/lib/llmman-csi` |
| `registryAuth` | Credentials for private registries | none |
| `llmman.config`, `llmman.keys` | `llmman.conf` and public keys, for the signature policy | none |
| `env` | Extra environment, such as `HF_TOKEN` | none |
| `pullTimeout` | Longest one pull and unpack may take | `1h` |
| `hostNetwork` | Run on the node's network, for a registry on the node's loopback | `false` |

### Model pulling

There is no list of models to pre-pull. A model is pulled and unpacked once per node when the first pod that names it starts, however many pods name it; a pod stays in `ContainerCreating` meanwhile. Each node keeps what it has pulled in `storage.hostPath`: llmman's OCI store in `store/` and the model directories in `cache/`. Nothing prunes the directory, so size the disk for the models you run. To remove a model from a node, when no pod mounts it:

```
kubectl -n llmman-csi exec ds/llmman-csi -c llmman-csi -- llmman rm registry.example.com/models/qwen3-0.6b:latest
```

### Registry credentials

llmman reads registry credentials in Docker's `config.json` format. Either let the chart create the Secret:

```yaml
# values.yaml
registryAuth:
  dockerConfigJson: |
    {"auths": {"registry.example.com": {"auth": "<base64 of user:password>"}}}
```

or name a Secret of type `kubernetes.io/dockerconfigjson` in the release namespace with `--set registryAuth.existingSecret=<name>`. For `hf.co/...` references set `HF_TOKEN` through `env`.

### Signature policy

The driver applies llmman's `[verify]` policy to every volume, including one whose model is already on the node. Put the policy and the public keys in `llmman.config` and `llmman.keys`; they are mounted at `/etc/llmman`. Under `enforce` an unsigned model leaves the pod in `ContainerCreating` with `... is not signed by a trusted key` in its events. See [docs/verification.md](https://github.com/llmmanorg/llmman/blob/main/docs/verification.md).

### GPU scheduling

GPU requests are part of the pod you write: the example sets `nvidia.com/gpu: 1` in the container's `resources.limits`, and notes that the `rocm/vllm` image needs `amd.com/gpu` instead. vLLM also needs `/dev/shm` larger than a pod's default 64 MiB; the example mounts a memory-backed `emptyDir` there.

## Using with Open WebUI

Open WebUI connects to any OpenAI-compatible endpoint. With the example above, install the Open WebUI Helm chart pointed at the Service:

```bash
# Add the Open WebUI Helm repository
helm repo add open-webui https://helm.openwebui.com/
helm repo update

# Install Open WebUI with auth disabled
# See the open-webui Helm chart for
# connecting to your auth provider.
helm upgrade --install --wait open-webui open-webui/open-webui \
  --set ollama.enabled=false \
  --set pipelines.enabled=false \
  --set extraEnvVars[0].name="WEBUI_AUTH" \
  --set-string extraEnvVars[0].value=false \
  --set openaiBaseApiUrl="http://llmman-serve:17434/v1"
```

`llmman-serve` requires an API key, so give Open WebUI the same key as the connection's API key. Access Open WebUI:

```bash
kubectl port-forward service/open-webui 8080:80
```

Then visit http://localhost:8080 in your browser.

## Troubleshooting

### Pod Fails to Start

```bash
kubectl logs -f deployment/llmman-serve
```

Without a writable `$HOME`, `llmman serve` exits at start with only `Permission denied` or `Read-only file system`; set `LLMMAN_MODELS` to a writable directory (the example uses an `emptyDir`). It also refuses to start on a non-loopback bind without `LLMMAN_API_KEYS` or `LLMMAN_AUTH=off`.

### Model Pull Issues

A pod stays in `ContainerCreating` while its model is pulled. The kubelet gives up on a call after about two minutes and calls again; the driver keeps the pull going and the retry joins it. `kubectl describe pod` shows the failure if the pull fails (an unknown reference, bad credentials, a signature the policy refuses), with llmman's own message. The driver's log:

```bash
kubectl -n llmman-csi logs ds/llmman-csi -c llmman-csi
```

The kubelet mounts volumes before it starts init containers, so a first start of the `llmman-serve` example waits in `Init:0/1` for the model pull. The example raises the Deployment's progress deadline for that.

### GPU Not Available

Your cluster must use [a GPU scheduling plugin](https://kubernetes.io/docs/tasks/manage-gpus/scheduling-gpus/).

Ensure your cluster has GPU support and the appropriate device plugin installed:

- For NVIDIA GPUs: Install the [NVIDIA device plugin](https://github.com/NVIDIA/k8s-device-plugin)
- For AMD GPUs: Install the [AMD device plugin](https://github.com/ROCm/k8s-device-plugin#deployment)

## Further reading

- [docs/kubernetes.md](https://github.com/llmmanorg/llmman/blob/main/docs/kubernetes.md) in the llmman repository: how the driver works, the read-only guarantee, ModelPack compatibility and what has been verified.
- [docs/compose.md](https://github.com/llmmanorg/llmman/blob/main/docs/compose.md) for Docker Compose.
