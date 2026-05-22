package main

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

// setEnv sets key=value pairs and returns a cleanup func that unsets them.
func setEnv(t *testing.T, pairs map[string]string) {
	t.Helper()
	for k, v := range pairs {
		t.Setenv(k, v)
	}
}

// minCfg returns the minimum env vars needed for a valid config.
func minEnv() map[string]string {
	return map[string]string{
		"STORAGE_ACCOUNT_NAME": "mymodelstorage",
		"STORAGE_ACCOUNT_KEY":  "dummykey==",
		"CONTAINER_NAME":       "model-weights",
		"NODE_NAME":            "omni-edge-node-abc123",
	}
}

// ── Config tests ──────────────────────────────────────────────────────────────

// Customer misconfigures Helm — the binary must fail loudly with the field name.
func TestLoadConfig_MissingRequired(t *testing.T) {
	for _, missing := range []string{
		"STORAGE_ACCOUNT_NAME",
		"STORAGE_ACCOUNT_KEY",
		"CONTAINER_NAME",
		"NODE_NAME",
	} {
		t.Run("missing_"+missing, func(t *testing.T) {
			env := minEnv()
			delete(env, missing)
			for k, v := range env {
				t.Setenv(k, v)
			}
			os.Unsetenv(missing)

			_, err := loadConfig()
			require.Error(t, err)
			assert.Contains(t, err.Error(), missing,
				"error must name the missing field so the customer knows what to fix")
		})
	}
}

// Customer sets all required vars — optional fields must have sensible defaults.
func TestLoadConfig_Defaults(t *testing.T) {
	setEnv(t, minEnv())

	c, err := loadConfig()
	require.NoError(t, err)

	assert.Equal(t, "/mnt/azure-models", c.mountPath, "default mount path")
	assert.Equal(t, "edge-blob-pvc", c.pvcName, "default PVC name must match InferenceService claimName")
	assert.Equal(t, "production", c.pvcNamespace, "default PVC namespace")
	assert.Equal(t, "500Gi", c.storageSize, "default storage size")
	assert.Equal(t, "omni-local-storage", c.storageClassName, "default storage class")
	assert.Equal(t, "8080", c.healthPort, "default health port")
	assert.Equal(t, 30*time.Second, c.reconcileEvery, "default reconcile interval")
}

// Relative mount path would silently break the FUSE mount — catch it early.
func TestLoadConfig_RelativeMountPath(t *testing.T) {
	env := minEnv()
	env["MOUNT_PATH"] = "relative/path"
	setEnv(t, env)

	_, err := loadConfig()
	require.Error(t, err)
	assert.Contains(t, err.Error(), "absolute")
}

// ── PV tests ──────────────────────────────────────────────────────────────────

// The PV must pin to exactly the node that holds the blobfuse2 mount.
// Wrong nodeAffinity = inference pod reads from the wrong node (or fails to schedule).
func TestEnsurePV_NodeAffinityLocksToCorrectNode(t *testing.T) {
	kube := fake.NewSimpleClientset()
	c := &cfg{
		nodeName:         "omni-edge-node-abc123",
		mountPath:        "/mnt/azure-models",
		storageSize:      "500Gi",
		storageClassName: "omni-local-storage",
		pvcName:          "edge-blob-pvc",
		pvcNamespace:     "test",
	}

	require.NoError(t, ensurePV(context.Background(), kube, c))

	pv, err := kube.CoreV1().PersistentVolumes().Get(context.Background(), pvName(c.nodeName), metav1.GetOptions{})
	require.NoError(t, err)

	terms := pv.Spec.NodeAffinity.Required.NodeSelectorTerms
	require.Len(t, terms, 1)
	expr := terms[0].MatchExpressions[0]
	assert.Equal(t, "kubernetes.io/hostname", expr.Key)
	assert.Equal(t, []string{c.nodeName}, expr.Values,
		"PV must be locked to the node where blobfuse2 is running")
}

// The PV must pre-bind to the exact PVC that the customer's InferenceService references.
func TestEnsurePV_ClaimRefMatchesPVC(t *testing.T) {
	kube := fake.NewSimpleClientset()
	c := &cfg{
		nodeName:         "node1",
		mountPath:        "/mnt/azure-models",
		storageSize:      "100Gi",
		storageClassName: "omni-local-storage",
		pvcName:          "edge-blob-pvc",
		pvcNamespace:     "test",
	}

	require.NoError(t, ensurePV(context.Background(), kube, c))

	pv, err := kube.CoreV1().PersistentVolumes().Get(context.Background(), pvName(c.nodeName), metav1.GetOptions{})
	require.NoError(t, err)

	assert.Equal(t, c.pvcName, pv.Spec.ClaimRef.Name,
		"claimRef.name must match the PVC name the customer's InferenceService uses")
	assert.Equal(t, c.pvcNamespace, pv.Spec.ClaimRef.Namespace,
		"claimRef.namespace must match the offloaded namespace")
}

// DaemonSet pod restarts (OOM, upgrade) must not fail on a pre-existing PV.
func TestEnsurePV_Idempotent(t *testing.T) {
	kube := fake.NewSimpleClientset()
	c := &cfg{
		nodeName: "node1", mountPath: "/mnt/x",
		storageSize: "100Gi", storageClassName: "sc",
		pvcName: "pvc", pvcNamespace: "ns",
	}

	require.NoError(t, ensurePV(context.Background(), kube, c), "first call")
	require.NoError(t, ensurePV(context.Background(), kube, c), "second call (pod restart)")
}

// ── PVC tests ─────────────────────────────────────────────────────────────────

// PVC must land in the namespace where the customer's inference pods run.
func TestEnsurePVC_CreatesInConfiguredNamespace(t *testing.T) {
	kube := fake.NewSimpleClientset()
	c := &cfg{
		nodeName:         "node1",
		pvcName:          "edge-blob-pvc",
		pvcNamespace:     "test",
		storageSize:      "100Gi",
		storageClassName: "omni-local-storage",
	}

	require.NoError(t, ensurePVC(context.Background(), kube, c))

	pvc, err := kube.CoreV1().PersistentVolumeClaims("test").Get(context.Background(), "edge-blob-pvc", metav1.GetOptions{})
	require.NoError(t, err)

	assert.Equal(t, "test", pvc.Namespace)
	assert.Equal(t, pvName("node1"), pvc.Spec.VolumeName,
		"PVC must be explicitly bound to this node's PV")
}

// Pod restart must not error when PVC already exists.
func TestEnsurePVC_Idempotent(t *testing.T) {
	kube := fake.NewSimpleClientset()
	c := &cfg{
		nodeName: "node1", pvcName: "edge-blob-pvc", pvcNamespace: "test",
		storageSize: "100Gi", storageClassName: "sc",
	}

	require.NoError(t, ensurePVC(context.Background(), kube, c), "first call")
	require.NoError(t, ensurePVC(context.Background(), kube, c), "second call (pod restart)")
}

// ── Reconcile / readiness gate tests ─────────────────────────────────────────

// THE CRITICAL TEST: if blobfuse2 can't connect to Azure Blob, the PVC must NOT
// be created. A missing PVC keeps the inference pod Pending — far better than
// the pod starting with no model weights and crashing silently inside vLLM.
func TestReconcile_MountFailure_BlocksPVCCreation(t *testing.T) {
	kube := fake.NewSimpleClientset()
	c := &cfg{
		nodeName: "node1", mountPath: "/mnt/azure-models",
		storageSize: "100Gi", storageClassName: "sc",
		pvcName: "edge-blob-pvc", pvcNamespace: "test",
	}

	origMounted := isMountedFn
	origMount := mountFn
	t.Cleanup(func() { isMountedFn = origMounted; mountFn = origMount })

	isMountedFn = func(string) (bool, error) { return false, nil }
	mountFn = func(context.Context, *cfg) error {
		return fmt.Errorf("auth error: invalid storage credentials")
	}

	err := reconcile(context.Background(), kube, c)
	require.Error(t, err, "reconcile must fail when mount fails")

	pvList, _ := kube.CoreV1().PersistentVolumes().List(context.Background(), metav1.ListOptions{})
	assert.Empty(t, pvList.Items, "PV must NOT be created when mount failed")

	pvcList, _ := kube.CoreV1().PersistentVolumeClaims("test").List(context.Background(), metav1.ListOptions{})
	assert.Empty(t, pvcList.Items, "PVC must NOT be created — keeps inference pod Pending rather than crashing")
}

// If already mounted (node survived a pod restart), blobfuse2 must not be called again.
// Calling mount on an already-mounted path would unmount and remount, causing I/O errors
// in any vLLM process currently reading model weights.
func TestReconcile_AlreadyMounted_SkipsMountCall(t *testing.T) {
	kube := fake.NewSimpleClientset()
	c := &cfg{
		nodeName: "node1", mountPath: "/mnt/azure-models",
		storageSize: "100Gi", storageClassName: "sc",
		pvcName: "edge-blob-pvc", pvcNamespace: "test",
	}

	origMounted := isMountedFn
	origMount := mountFn
	t.Cleanup(func() { isMountedFn = origMounted; mountFn = origMount })

	mountCalled := false
	isMountedFn = func(string) (bool, error) { return true, nil }
	mountFn = func(context.Context, *cfg) error { mountCalled = true; return nil }

	require.NoError(t, reconcile(context.Background(), kube, c))
	assert.False(t, mountCalled, "must not remount — would cause I/O errors in running inference pods")

	// PV and PVC should still be ensured
	_, err := kube.CoreV1().PersistentVolumes().Get(context.Background(), pvName("node1"), metav1.GetOptions{})
	assert.NoError(t, err, "PV must be created even when mount was already present")
}
