# omni-blobfuse-mounter

Mount Azure Blob Storage on **Cast AI OMNI edge nodes** so KServe inference pods can load model weights without any wait time — equivalent to the Azure Blob CSI driver, which is not available on OMNI virtual nodes.

## How it works

The Azure Blob CSI driver is not supported on OMNI edge nodes (they are Liqo virtual nodes). This chart deploys a privileged DaemonSet that:

1. Runs `blobfuse2` directly on each edge node — connecting to Azure Blob over **HTTPS, bypassing the Liqo tunnel entirely**.
2. Creates a `PersistentVolume` (hostPath-backed, node-affinity locked) once the mount is live.
3. Creates a `PersistentVolumeClaim` (`edge-blob-pvc` by default) in your inference namespace.

Your KServe `InferenceService` pods reference `edge-blob-pvc`. They stay `Pending` until the DaemonSet creates that PVC — a natural readiness gate. Once bound, vLLM reads model weights from `/mnt/models` at full Azure Blob bandwidth, same as AKS.

```
New OMNI edge node joins
        │
        ▼ (~10s)
DaemonSet pod starts → blobfuse2 mounts Azure Blob → /mnt/azure-models
        │
        ▼ (~5s)
PV created (hostPath, nodeAffinity to this node)
PVC created (edge-blob-pvc in production namespace)
        │
        ▼ (immediate)
KServe inference pod: Pending → Scheduled → Running
vLLM reads /mnt/models/llama-70b over blobfuse2 (direct HTTPS to Azure)
```

Total time from node join to pod scheduled: **~15–20 seconds**.

---

## Prerequisites

| Requirement | Notes |
|---|---|
| Cast AI OMNI enabled | Edge nodes must have `liqo.io/type=virtual-node` label |
| Azure Blob Storage | Model weights stored in a blob container (e.g. `model-weights`) |
| Azure Storage credentials | Storage account name + account key (see [Credentials](#credentials)) |
| Edge node OS | Ubuntu 22.04 (Jammy) — required for the blobfuse2 package in the Dockerfile |
| Helm 3.x | `helm version` should show `v3.x` |
| kubectl access | With permissions to create ClusterRole, DaemonSet, PV, PVC |

---

## Quick Start

### 1. Install the chart

```bash
helm install omni-blobfuse-mounter ./charts/omni-blobfuse-mounter \
  --namespace castai-omni \
  --create-namespace \
  --set azure.storageAccountName=<YOUR_STORAGE_ACCOUNT> \
  --set azure.storageAccountKey=<YOUR_ACCOUNT_KEY> \
  --set azure.containerName=<YOUR_CONTAINER_NAME> \
  --set storage.pvcNamespace=<YOUR_INFERENCE_NAMESPACE>
```

**Example:**
```bash
helm install omni-blobfuse-mounter ./charts/omni-blobfuse-mounter \
  --namespace castai-omni \
  --create-namespace \
  --set azure.storageAccountName=pwmodelstorage \
  --set azure.storageAccountKey=abc123== \
  --set azure.containerName=model-weights \
  --set storage.pvcNamespace=production
```

### 2. Update your edge InferenceService

Change the PVC reference and add OMNI node targeting:

```yaml
# Before (AKS — uses Azure Files CSI):
volumes:
  - name: model-volume
    persistentVolumeClaim:
      claimName: azure-file-pvc-name

# After (OMNI edge — uses blobfuse2 via this chart):
volumes:
  - name: model-volume
    persistentVolumeClaim:
      claimName: edge-blob-pvc    # created by this chart
tolerations:
  - key: virtual-node.omni.cast.ai/not-allowed
    operator: Exists
    effect: NoExecute
nodeSelector:
  liqo.io/type: virtual-node
```

Point vLLM at the model subpath inside the mount:
```yaml
args:
  - "--model"
  - "/mnt/models/llama-70b"    # subpath within the blob container
```

See [deploy/edge-inference-service.yaml](deploy/edge-inference-service.yaml) for a complete example.

### 3. Verify

```bash
# DaemonSet pods running on edge nodes
kubectl -n castai-omni get pods -l app.kubernetes.io/name=omni-blobfuse-mounter

# PVC created and Bound (appears once first edge node is ready, ~15s)
kubectl -n production get pvc edge-blob-pvc

# PV per edge node
kubectl get pv | grep omni-blobfuse
```

---

## Using an existing Secret

If you manage credentials outside of Helm (recommended for production):

```bash
# Create the Secret manually
kubectl create secret generic my-azure-creds \
  --from-literal=STORAGE_ACCOUNT_NAME=pwmodelstorage \
  --from-literal=STORAGE_ACCOUNT_KEY=abc123== \
  --namespace castai-omni

# Install the chart referencing it
helm install omni-blobfuse-mounter ./charts/omni-blobfuse-mounter \
  --namespace castai-omni \
  --create-namespace \
  --set azure.existingSecret=my-azure-creds \
  --set azure.containerName=model-weights \
  --set storage.pvcNamespace=production
```

---

## Blob container layout

All model weights share **one blob container**. Each `InferenceService` uses a different `--model` subpath:

```
Azure Blob container: model-weights
├── llama-70b/          →  --model /mnt/models/llama-70b
├── mistral-7b/         →  --model /mnt/models/mistral-7b
└── phi-3-mini/         →  --model /mnt/models/phi-3-mini
```

Adding a new model requires **zero chart changes** — just a new `InferenceService` pointing at the new subpath.

---

## Configuration reference

| Parameter | Default | Description |
|---|---|---|
| `image.repository` | `castai/omni-blobfuse-mounter` | Container image |
| `image.tag` | `0.1.0` | Image tag |
| `azure.storageAccountName` | `""` | **Required.** Azure storage account name |
| `azure.storageAccountKey` | `""` | **Required.** Storage account key |
| `azure.containerName` | `model-weights` | Blob container holding model weights |
| `azure.existingSecret` | `""` | Name of a pre-created Secret (skips credential Secret creation) |
| `storage.mountPath` | `/mnt/azure-models` | Host path for the blobfuse2 mount |
| `storage.pvcName` | `edge-blob-pvc` | PVC name your InferenceService references |
| `storage.pvcNamespace` | `production` | Namespace where InferenceService pods run |
| `storage.pvStorageSize` | `500Gi` | Advertised PV capacity (does not limit blob) |
| `storage.storageClassName` | `omni-local-storage` | StorageClass created by this chart |
| `reconcileInterval` | `30s` | Mount health check interval |
| `healthPort` | `8080` | Port for `/healthz` and `/readyz` |
| `nodeSelector` | `liqo.io/type: virtual-node` | Targets OMNI edge nodes only |
| `tolerations` | OMNI taint | Tolerates `virtual-node.omni.cast.ai/not-allowed:NoExecute` |
| `priorityClassName` | `system-node-critical` | Ensures mounter schedules before inference pods |
| `resources.requests.cpu` | `50m` | |
| `resources.requests.memory` | `64Mi` | |
| `resources.limits.cpu` | `500m` | |
| `resources.limits.memory` | `256Mi` | |
| `serviceAccount.create` | `true` | Create a ServiceAccount for the DaemonSet |
| `rbac.create` | `true` | Create ClusterRole + ClusterRoleBinding |
| `namespace` | `castai-omni` | Namespace for DaemonSet and supporting resources |

---

## Upgrading

```bash
helm upgrade omni-blobfuse-mounter ./charts/omni-blobfuse-mounter \
  --namespace castai-omni \
  --reuse-values \
  --set image.tag=0.2.0
```

---

## Uninstalling

```bash
helm uninstall omni-blobfuse-mounter --namespace castai-omni
```

> **Note:** Helm does not delete PVs or PVCs created at runtime by the DaemonSet. Clean these up manually:
> ```bash
> kubectl delete pvc edge-blob-pvc -n production
> kubectl delete pv -l app.kubernetes.io/name=omni-blobfuse-mounter
> kubectl delete storageclass omni-local-storage
> ```

---

## Troubleshooting

### PVC is not created / stays Pending

```bash
# Check mounter logs on the edge node
kubectl -n castai-omni logs -l app.kubernetes.io/name=omni-blobfuse-mounter -f
```

Common causes:
- **Auth error** — wrong storage account name or key. Check `STORAGE_ACCOUNT_NAME` and `STORAGE_ACCOUNT_KEY` in the Secret.
- **Firewall block** — Azure Blob firewall may be blocking the edge node's IP. Add the node's egress IP to the storage account's firewall allowlist, or disable the firewall for the POC (`Allow access from: All networks`).
- **blobfuse2 not found** — the container image must include `blobfuse2`. Verify with `kubectl exec <pod> -- blobfuse2 --version`.

### Inference pod stays Pending after PVC is Bound

Check that the `InferenceService` has the OMNI taint toleration and node selector. Without them, the Kubernetes scheduler cannot place the pod on an edge node.

### Mount is stale / vLLM crashes after model load

The blobfuse2 FUSE process may have been killed by the kernel OOM killer. The reconcile loop (`reconcileInterval`) will detect the stale mount and re-mount. Check:

```bash
kubectl -n castai-omni describe pod <mounter-pod>
```

Increase `resources.limits.memory` if the mounter pod is being OOM-killed.

---

## Security notes

- The DaemonSet runs **privileged** (`securityContext.privileged: true`) — required for FUSE.
- Credentials are read from a Kubernetes Secret, not embedded in the DaemonSet spec.
- blobfuse2 connects to `*.blob.core.windows.net` over **HTTPS port 443** — this is outbound internet traffic from the edge node, not routed through the Liqo tunnel.
- For production, replace the static account key with **Azure AD Workload Identity** federation.

---

## Roadmap

This chart is a POC bridge. Cast AI plans to ship a **native CSI driver for OMNI edge nodes** that will handle Azure Blob/Files mounting transparently, eliminating the need for this DaemonSet. When the CSI driver ships, revert your `InferenceService` PVC reference from `edge-blob-pvc` back to `azure-file-pvc-name` and uninstall this chart.
