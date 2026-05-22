# omni-blobfuse-mounter

Mount Azure Blob Storage on Cast AI OMNI edge nodes so KServe inference pods can read model weights at full blob bandwidth — no Azure Blob CSI driver required.

[![CI](https://github.com/castai/omni-blobfuse-mounter/actions/workflows/ci.yml/badge.svg)](https://github.com/castai/omni-blobfuse-mounter/actions/workflows/ci.yml)

---

## What this does

Cast AI OMNI edge nodes are Liqo virtual nodes. The Azure Blob CSI driver does not run on them. This chart deploys a lightweight DaemonSet that fills the gap:

1. Runs **blobfuse2** directly on each edge node, mounting your Azure Blob container at `/mnt/azure-models`.
2. Traffic goes **directly from the edge node to Azure** over HTTPS — it does not travel back through your AKS cluster via the Liqo tunnel.
3. Once the mount is healthy, creates a **PersistentVolume + PersistentVolumeClaim** (`edge-blob-pvc`) in your inference namespace.
4. Your KServe `InferenceService` pods reference `edge-blob-pvc` and stay `Pending` until it exists — a natural readiness gate, no extra init containers needed.

```
Edge node joins cluster  (~0s)
        │
        ▼  (~10s)
DaemonSet pod starts → blobfuse2 mounts Azure Blob → /mnt/azure-models
        │
        ▼  (~5s)
PersistentVolume + PersistentVolumeClaim created
        │
        ▼  (immediate)
KServe inference pod: Pending → Running
vLLM reads model weights over blobfuse2 (direct HTTPS to Azure)
```

**Total time from node join to inference pod running: ~15–20 seconds.**

---

## Before you start

You need:

| Item | How to get it |
|---|---|
| Cast AI OMNI enabled | Edge nodes must have the label `liqo.io/type=virtual-node` |
| An offloaded namespace | Must have the label `liqo.io/scheduling-enabled=true` — see [Find your offloaded namespace](#step-1-find-your-offloaded-namespace) |
| Azure Blob Storage account | Container name + storage account name + account key |
| Edge node OS | Ubuntu 22.04 (Jammy) |
| Helm 3.x | `helm version` shows `v3.x` |
| kubectl | With permissions to create ClusterRole, DaemonSet, PV, PVC |

---

## Install

### Step 1 — Find your offloaded namespace

The DaemonSet **must run in an offloaded namespace** — a namespace that Liqo is allowed to schedule to OMNI edge nodes. If you install into the wrong namespace the pods show `OffloadingBackOff` and never start.

```bash
kubectl get namespaces -l liqo.io/scheduling-enabled=true
```

Note the namespace name. You will use it in every command below as `<NAMESPACE>`.

> If this command returns nothing, the offloaded namespace has not been set up yet. Contact your Cast AI account team or see the [Cast AI OMNI documentation](https://docs.cast.ai).

---

### Step 2 — Install the chart

```bash
helm install omni-blobfuse-mounter ./charts/omni-blobfuse-mounter \
  --namespace <NAMESPACE> \
  --create-namespace \
  --set azure.storageAccountName=<STORAGE_ACCOUNT> \
  --set azure.storageAccountKey=<ACCOUNT_KEY> \
  --set azure.containerName=<CONTAINER_NAME> \
  --set storage.pvcNamespace=<NAMESPACE> \
  --set namespace=<NAMESPACE>
```

**Example:**

```bash
helm install omni-blobfuse-mounter ./charts/omni-blobfuse-mounter \
  --namespace production \
  --create-namespace \
  --set azure.storageAccountName=mymodelstorage \
  --set azure.storageAccountKey=abc123== \
  --set azure.containerName=model-weights \
  --set storage.pvcNamespace=production \
  --set namespace=production
```

> Note: `--set namespace=` and `--namespace` must both be set to the same offloaded namespace. `--namespace` is where Helm installs the chart; `namespace=` tells the chart which namespace the DaemonSet runs in.

---

### Step 3 — Verify the installation

Wait about 15–20 seconds, then check each of these:

```bash
# DaemonSet pod is Running on the edge node
kubectl -n <NAMESPACE> get pods -l app.kubernetes.io/name=omni-blobfuse-mounter

# PVC is Bound
kubectl -n <NAMESPACE> get pvc edge-blob-pvc

# PV exists per edge node
kubectl get pv -l app.kubernetes.io/name=omni-blobfuse-mounter
```

If the pod is Running and the PVC shows `Bound`, you're done.

---

### Step 4 — Update your InferenceService

Change your edge `InferenceService` to use the PVC this chart creates and add the OMNI tolerations so it can schedule on the edge node.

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
      claimName: edge-blob-pvc        # name created by this chart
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

Point vLLM (or your model server) at the model subdirectory inside the container:

```yaml
args:
  - "--model"
  - "/mnt/models/llama-70b"    # subdirectory within your blob container
```

---

## Credentials

### Option A — Let Helm create the Secret (recommended for getting started)

Pass `storageAccountName` and `storageAccountKey` as `--set` arguments. The chart creates a Kubernetes Secret for you.

### Option B — Use an existing Secret (recommended for production)

```bash
# Create the secret in the offloaded namespace
kubectl create secret generic my-azure-creds \
  --from-literal=STORAGE_ACCOUNT_NAME=mymodelstorage \
  --from-literal=STORAGE_ACCOUNT_KEY=abc123== \
  --namespace <NAMESPACE>

# Reference it in the chart — leave storageAccountName/Key blank
helm install omni-blobfuse-mounter ./charts/omni-blobfuse-mounter \
  --namespace <NAMESPACE> \
  --set azure.existingSecret=my-azure-creds \
  --set azure.containerName=model-weights \
  --set storage.pvcNamespace=<NAMESPACE> \
  --set namespace=<NAMESPACE>
```

---

## Blob container layout

All models share one blob container. Each `InferenceService` uses a different subdirectory path:

```
Azure Blob container: model-weights
├── llama-70b/          →  --model /mnt/models/llama-70b
├── mistral-7b/         →  --model /mnt/models/mistral-7b
└── phi-3-mini/         →  --model /mnt/models/phi-3-mini
```

Adding a new model requires no chart changes — just create a new `InferenceService` pointing at the new subdirectory.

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
| `storage.pvStorageSize` | `500Gi` | Advertised PV capacity (does not limit blob storage) |
| `storage.storageClassName` | `omni-local-storage` | StorageClass created by this chart |
| `namespace` | — | **Required.** Must be your offloaded namespace (has `liqo.io/scheduling-enabled=true`) |
| `reconcileInterval` | `30s` | How often to check mount health and re-create PV/PVC if missing |
| `healthPort` | `8080` | Port for `/healthz` and `/readyz` |
| `nodeSelector` | `liqo.io/type: virtual-node` | Targets OMNI edge nodes only |
| `tolerations` | OMNI taints | Tolerates both required OMNI edge node taints |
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
  --namespace <NAMESPACE> \
  --reuse-values \
  --set image.tag=0.2.0
```

---

## Uninstalling

```bash
helm uninstall omni-blobfuse-mounter --namespace <NAMESPACE>
```

> Helm does not delete PVs or PVCs created at runtime. Clean them up manually:
> ```bash
> kubectl delete pvc edge-blob-pvc -n <NAMESPACE>
> kubectl delete pv -l app.kubernetes.io/name=omni-blobfuse-mounter
> kubectl delete storageclass omni-local-storage
> ```

---

## Troubleshooting

### Pod shows `OffloadingBackOff`

The DaemonSet namespace is not offloaded to OMNI. Find the correct namespace:

```bash
kubectl get namespaces -l liqo.io/scheduling-enabled=true
```

Reinstall using that namespace for both `--namespace` and `--set namespace=`.

---

### DaemonSet shows `DESIRED: 0`

The edge node has an untolerated taint. Check what taints the node has:

```bash
kubectl get node <NODE_NAME> -o jsonpath='{.spec.taints}'
```

Add any missing taints to `tolerations` in your values file and upgrade.

---

### PVC stays `Pending` after pod is `Running`

Stream the mounter logs to see what is happening:

```bash
kubectl -n <NAMESPACE> logs -l app.kubernetes.io/name=omni-blobfuse-mounter -f
```

Common causes:

| Symptom in logs | Fix |
|---|---|
| `authentication failed` or `auth error` | Wrong storage account name or key |
| `mount directory is not empty` | A previous non-blobfuse2 mount exists at that path — reboot the node or unmount it manually |
| No logs at all / pod keeps restarting | Check that the namespace is offloaded (`liqo.io/scheduling-enabled=true`) |
| `firewall` or connection timeout | Azure Blob storage firewall is blocking the edge node's IP — add it to the allowlist or set "Allow access from: All networks" |

---

### Verify Azure Blob traffic bypasses the Liqo tunnel

Run this inside the mounter pod to confirm traffic goes directly to Azure (not back through your AKS cluster):

```bash
kubectl -n <NAMESPACE> exec -it <MOUNTER_POD> -- bash -c '
  echo "=== Resolved IP for Azure Blob ==="
  getent hosts <STORAGE_ACCOUNT>.blob.core.windows.net | awk "{print \$1}"
  echo "(should be a public IP, not 10.x / 172.x / 192.168.x)"
  echo ""
  echo "=== Default route interface ==="
  cat /proc/net/route | awk "NR>1 && \$2==\"00000000\" {print \$1}"
  echo "(should be eth0, not a liqo/vxlan interface)"
  echo ""
  echo "=== Active blobfuse2 mount ==="
  grep blobfuse2 /proc/mounts
'
```

---

### Inference pod stays `Pending` after PVC is `Bound`

The `InferenceService` is missing the OMNI tolerations or nodeSelector. Both are required — see [Step 4](#step-4--update-your-inferenceservice).

---

## Security notes

- The DaemonSet runs **privileged** — required for FUSE mounts.
- Credentials are read from a Kubernetes Secret, never embedded in the DaemonSet spec.
- The account key is written to a temporary file (deleted immediately after mount) and never passed in CLI arguments or visible in process listings.
- blobfuse2 connects to `*.blob.core.windows.net` over **HTTPS port 443** directly from the edge node — not via the Liqo tunnel.
- For production, replace the static account key with **Azure AD Workload Identity** federation.

---

## Development

### Run tests

```bash
# Unit tests — no cluster required
make test

# Or directly
go test ./... -v
```

### Build and push the Docker image

```bash
make docker-build IMAGE_TAG=0.2.0
make docker-push  IMAGE_TAG=0.2.0
```

---

## Roadmap

This chart is a bridge until Cast AI ships a **native CSI driver for OMNI edge nodes** that handles Azure Blob/Files mounting transparently. When that ships, revert your `InferenceService` PVC reference back to your original PVC and uninstall this chart.
