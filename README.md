# omni-blobfuse-mounter

Mount Azure Blob Storage on **Cast AI OMNI edge nodes** so KServe inference pods can read model weights at full blob bandwidth — equivalent to the Azure Blob CSI driver, which is not available on OMNI virtual nodes.

[![CI](https://github.com/castai/omni-blobfuse-mounter/actions/workflows/ci.yml/badge.svg)](https://github.com/castai/omni-blobfuse-mounter/actions/workflows/ci.yml)

---

## How it works

The Azure Blob CSI driver is not supported on OMNI edge nodes (they are Liqo virtual nodes). This chart deploys a privileged DaemonSet that:

1. Runs **blobfuse2** directly on each edge node — connecting to Azure Blob over **HTTPS, bypassing the Liqo tunnel entirely** (traffic goes directly from the edge node to Azure, not back through your AKS cluster).
2. Creates a **PersistentVolume** (hostPath-backed, node-affinity locked to this node) once the mount is live.
3. Creates a **PersistentVolumeClaim** (`edge-blob-pvc` by default) in your inference namespace.

Your KServe `InferenceService` pods reference `edge-blob-pvc`. They stay `Pending` until the DaemonSet creates that PVC — a natural readiness gate. Once bound, vLLM reads model weights from `/mnt/azure-models` at full Azure Blob bandwidth.

```
New OMNI edge node joins
        │
        ▼ (~10s)
DaemonSet pod starts → blobfuse2 mounts Azure Blob → /mnt/azure-models
        │
        ▼ (~5s)
PV created (hostPath, nodeAffinity to this node)
PVC created (edge-blob-pvc in inference namespace)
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
| Offloaded namespace | The DaemonSet namespace must have `liqo.io/scheduling-enabled=true` label (see [Critical: namespace must be offloaded](#critical-namespace-must-be-offloaded)) |
| Azure Blob Storage | Model weights stored in a blob container (e.g. `model-weights`) |
| Azure Storage credentials | Storage account name + account key (see [Credentials](#credentials)) |
| Edge node OS | Ubuntu 22.04 (Jammy) — used for the blobfuse2 package |
| Helm 3.x | `helm version` should show `v3.x` |
| kubectl access | With permissions to create ClusterRole, DaemonSet, PV, PVC |

---

## Critical: namespace must be offloaded

The DaemonSet pod must schedule on your OMNI edge node, which requires the namespace to be **offloaded** via Liqo.

**Find your offloaded namespace:**
```bash
kubectl get namespaces -l liqo.io/scheduling-enabled=true
```

Use that namespace for `--namespace` and `--set storage.pvcNamespace=` in the install command. If you install into a non-offloaded namespace, the DaemonSet pods will show `OffloadingBackOff` and never start.

---

## Quick Start

### 1. Install the chart

```bash
# Replace <OFFLOADED_NAMESPACE> with your liqo.io/scheduling-enabled=true namespace
helm install omni-blobfuse-mounter ./charts/omni-blobfuse-mounter \
  --namespace <OFFLOADED_NAMESPACE> \
  --create-namespace \
  --set azure.storageAccountName=<YOUR_STORAGE_ACCOUNT> \
  --set azure.storageAccountKey=<YOUR_ACCOUNT_KEY> \
  --set azure.containerName=<YOUR_CONTAINER_NAME> \
  --set storage.pvcNamespace=<OFFLOADED_NAMESPACE> \
  --set namespace=<OFFLOADED_NAMESPACE>
```

**Example:**
```bash
helm install omni-blobfuse-mounter ./charts/omni-blobfuse-mounter \
  --namespace production \
  --create-namespace \
  --set azure.storageAccountName=pwmodelstorage \
  --set azure.storageAccountKey=abc123== \
  --set azure.containerName=model-weights \
  --set storage.pvcNamespace=production \
  --set namespace=production
```

### 2. Update your edge InferenceService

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
  - key: scheduling.cast.ai/node-template
    operator: Exists
    effect: NoSchedule
nodeSelector:
  liqo.io/type: virtual-node
```

Point vLLM at the model subpath:
```yaml
args:
  - "--model"
  - "/mnt/models/llama-70b"    # subpath within the blob container
```

### 3. Verify

```bash
# DaemonSet pods running on edge nodes
kubectl -n <OFFLOADED_NAMESPACE> get pods -l app.kubernetes.io/name=omni-blobfuse-mounter

# PVC created and Bound (~15s after pod starts)
kubectl -n <OFFLOADED_NAMESPACE> get pvc edge-blob-pvc

# PV per edge node
kubectl get pv -l app.kubernetes.io/name=omni-blobfuse-mounter
```

---

## Credentials

### Option A — Let Helm create the Secret (quick start)

Pass `--set azure.storageAccountName=...` and `--set azure.storageAccountKey=...`. The chart creates a Kubernetes Secret automatically.

### Option B — Bring your own Secret (production)

```bash
# Create the Secret in the offloaded namespace
kubectl create secret generic my-azure-creds \
  --from-literal=STORAGE_ACCOUNT_NAME=pwmodelstorage \
  --from-literal=STORAGE_ACCOUNT_KEY=abc123== \
  --namespace production

# Reference it in the chart
helm install omni-blobfuse-mounter ./charts/omni-blobfuse-mounter \
  --namespace production \
  --set azure.existingSecret=my-azure-creds \
  --set azure.containerName=model-weights \
  --set storage.pvcNamespace=production \
  --set namespace=production
```

---

## Blob container layout

All models share **one blob container**. Each `InferenceService` uses a different `--model` subpath:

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
| `image.repository` | `ronakpatildocker/omni-blobfuse-mounter` | Container image |
| `image.tag` | `0.1.2` | Image tag |
| `azure.storageAccountName` | `""` | **Required.** Azure storage account name |
| `azure.storageAccountKey` | `""` | **Required.** Storage account key |
| `azure.containerName` | `model-weights` | Blob container holding model weight directories |
| `azure.existingSecret` | `""` | Name of a pre-created Secret (skips credential Secret creation) |
| `storage.mountPath` | `/mnt/azure-models` | Host path for the blobfuse2 mount |
| `storage.pvcName` | `edge-blob-pvc` | PVC name your InferenceService references |
| `storage.pvcNamespace` | `production` | Namespace where InferenceService pods run |
| `storage.pvStorageSize` | `500Gi` | Advertised PV capacity (does not limit blob) |
| `storage.storageClassName` | `omni-local-storage` | StorageClass created by this chart |
| `namespace` | `castai-omni` | **Must be offloaded.** Namespace for DaemonSet and supporting resources |
| `reconcileInterval` | `30s` | Mount health check interval |
| `healthPort` | `8080` | Port for `/healthz` and `/readyz` |
| `nodeSelector` | `liqo.io/type: virtual-node` | Targets OMNI edge nodes only |
| `tolerations` | OMNI taints (2) | Tolerates `virtual-node.omni.cast.ai/not-allowed` and `scheduling.cast.ai/node-template` |
| `priorityClassName` | `system-node-critical` | Ensures mounter schedules before inference pods |
| `resources.requests.cpu` | `50m` | |
| `resources.requests.memory` | `64Mi` | |
| `resources.limits.cpu` | `500m` | |
| `resources.limits.memory` | `256Mi` | |
| `serviceAccount.create` | `true` | |
| `rbac.create` | `true` | |

---

## Upgrading

```bash
helm upgrade omni-blobfuse-mounter ./charts/omni-blobfuse-mounter \
  --namespace <OFFLOADED_NAMESPACE> \
  --reuse-values \
  --set image.tag=0.2.0
```

---

## Uninstalling

```bash
helm uninstall omni-blobfuse-mounter --namespace <OFFLOADED_NAMESPACE>
```

> **Note:** Helm does not delete PVs or PVCs created at runtime by the DaemonSet. Clean these up manually:
> ```bash
> kubectl delete pvc edge-blob-pvc -n <OFFLOADED_NAMESPACE>
> kubectl delete pv -l app.kubernetes.io/name=omni-blobfuse-mounter
> kubectl delete storageclass omni-local-storage
> ```

---

## Troubleshooting

### Pod shows `OffloadingBackOff`

The namespace is not offloaded to OMNI. Run:
```bash
kubectl get namespaces -l liqo.io/scheduling-enabled=true
```
Re-install using that namespace for both `--namespace` and `--set namespace=`.

### DaemonSet shows `DESIRED: 0`

The node has an untolerated taint. Check node taints:
```bash
kubectl get node <NODE_NAME> -o jsonpath='{.spec.taints}'
```
Add any missing taints to the `tolerations` list in your values file.

### PVC stays `Pending` after pod is `Running`

Stream the mounter logs:
```bash
kubectl -n <OFFLOADED_NAMESPACE> logs -l app.kubernetes.io/name=omni-blobfuse-mounter -f
```

Common causes:
- **Auth error** — wrong storage account name or key
- **Firewall** — Azure Blob storage firewall blocking the edge node's egress IP. Add it to the allowlist or set "Allow access from: All networks"
- **Empty mount path** — blobfuse2 refuses to mount over a directory that contains files from a previous (non-blobfuse2) mount

### Verify Azure Blob is reachable directly (not via Liqo tunnel)

```bash
kubectl -n <OFFLOADED_NAMESPACE> exec -it <MOUNTER_POD> -- bash -c '
  BLOB_IP=$(getent hosts <STORAGE_ACCOUNT>.blob.core.windows.net | awk "{print \$1}" | head -1)
  echo "Blob IP: $BLOB_IP"
  # Should be a public IP (not 10.x / 172.x / 192.168.x)
  # Default route should be eth0, not a liqo/vxlan interface
  cat /proc/net/route | awk "NR>1 && \$2==\"00000000\" {print \"Default route iface: \"\$1}"
  # Confirm blobfuse2 mount (device=blobfuse2, not the host disk)
  grep azure-models /proc/mounts
'
```

### Inference pod stays `Pending` after PVC is `Bound`

The `InferenceService` is missing the OMNI taint tolerations or node selector. Add both tolerations shown in [Quick Start](#2-update-your-edge-inferenceservice).

---

## Security notes

- The DaemonSet runs **privileged** (`securityContext.privileged: true`) — required for FUSE mounts.
- Credentials are read from a Kubernetes Secret, never embedded in the DaemonSet spec.
- The account key is written to a temp file (never in CLI args or process listings) and deleted immediately after mount.
- blobfuse2 connects to `*.blob.core.windows.net` over **HTTPS port 443** — outbound directly from the edge node, not via the Liqo tunnel.
- For production, replace the static account key with **Azure AD Workload Identity** federation.

---

## Running tests

```bash
# Unit tests (no cluster needed)
make test

# Or directly
go test ./... -v
```

---

## Building the image

```bash
make docker-build IMAGE_TAG=0.2.0
make docker-push  IMAGE_TAG=0.2.0
```

---

## Roadmap

This chart is a POC bridge. Cast AI plans to ship a **native CSI driver for OMNI edge nodes** that will handle Azure Blob/Files mounting transparently, eliminating the need for this DaemonSet. When the CSI driver ships, revert your `InferenceService` PVC reference from `edge-blob-pvc` back to your original PVC and uninstall this chart.
