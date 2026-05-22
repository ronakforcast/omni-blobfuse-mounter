package k8s_test

import (
	"context"
	"testing"

	k8spkg "github.com/castai/omni-blobfuse-mounter/internal/k8s"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func validPVSpec() k8spkg.PVSpec {
	return k8spkg.PVSpec{
		Name:         "omni-blobfuse-pv-edge-node-1",
		NodeName:     "edge-node-1",
		HostPath:     "/mnt/azure-models",
		StorageSize:  "100Gi",
		PVCName:      "edge-blob-pvc",
		PVCNamespace: "production",
	}
}

// --- CreateOrGet ---

func TestCreatePV_Success_PVAppearsInCluster(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)

	pv, err := mgr.CreateOrGet(context.Background(), validPVSpec())

	require.NoError(t, err)
	assert.NotNil(t, pv)
	assert.Equal(t, "omni-blobfuse-pv-edge-node-1", pv.Name)
}

func TestCreatePV_AlreadyExists_ReturnsExistingWithoutError(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)
	spec := validPVSpec()

	pv1, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	pv2, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	assert.Equal(t, pv1.UID, pv2.UID, "second CreateOrGet must return the same PV object")
}

func TestCreatePV_NodeAffinityLockedToNode(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)
	spec := validPVSpec()
	spec.NodeName = "edge-node-42"

	pv, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	require.NotNil(t, pv.Spec.NodeAffinity, "PV must have nodeAffinity set")
	require.NotNil(t, pv.Spec.NodeAffinity.Required)
	terms := pv.Spec.NodeAffinity.Required.NodeSelectorTerms
	require.Len(t, terms, 1)
	exprs := terms[0].MatchExpressions
	require.Len(t, exprs, 1)
	assert.Equal(t, "kubernetes.io/hostname", exprs[0].Key)
	assert.Equal(t, corev1.NodeSelectorOpIn, exprs[0].Operator)
	assert.Contains(t, exprs[0].Values, "edge-node-42",
		"nodeAffinity must reference the exact edge node name")
}

func TestCreatePV_HostPathSetCorrectly(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)

	pv, err := mgr.CreateOrGet(context.Background(), validPVSpec())
	require.NoError(t, err)

	require.NotNil(t, pv.Spec.HostPath)
	assert.Equal(t, "/mnt/azure-models", pv.Spec.HostPath.Path)
}

func TestCreatePV_StorageCapacitySetCorrectly(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)

	pv, err := mgr.CreateOrGet(context.Background(), validPVSpec())
	require.NoError(t, err)

	capacity := pv.Spec.Capacity[corev1.ResourceStorage]
	assert.Equal(t, "100Gi", capacity.String())
}

func TestCreatePV_AccessModeIsReadWriteOnce(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)

	pv, err := mgr.CreateOrGet(context.Background(), validPVSpec())
	require.NoError(t, err)

	assert.Contains(t, pv.Spec.AccessModes, corev1.ReadWriteOnce)
}

func TestCreatePV_StorageClassIsOmniLocalStorage(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)

	pv, err := mgr.CreateOrGet(context.Background(), validPVSpec())
	require.NoError(t, err)

	assert.Equal(t, k8spkg.StorageClassName, pv.Spec.StorageClassName)
}

func TestCreatePV_ClaimRefBoundToCorrectPVC(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)
	spec := validPVSpec()

	pv, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	require.NotNil(t, pv.Spec.ClaimRef, "PV must have claimRef pre-bound to PVC")
	assert.Equal(t, spec.PVCName, pv.Spec.ClaimRef.Name)
	assert.Equal(t, spec.PVCNamespace, pv.Spec.ClaimRef.Namespace)
}

func TestCreatePV_ReclaimPolicyIsRetain(t *testing.T) {
	// Retain so that if the DaemonSet pod restarts, the PV is not deleted.
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)

	pv, err := mgr.CreateOrGet(context.Background(), validPVSpec())
	require.NoError(t, err)

	assert.Equal(t, corev1.PersistentVolumeReclaimRetain, pv.Spec.PersistentVolumeReclaimPolicy)
}

func TestCreatePV_NameContainsNodeName(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)
	spec := validPVSpec()
	spec.NodeName = "aws-us-west-gpu-7"
	spec.Name = k8spkg.PVName(spec.NodeName)

	pv, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	assert.Contains(t, pv.Name, "aws-us-west-gpu-7")
}

// --- Delete ---

func TestDeletePV_ExistingPV_RemovedFromCluster(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)
	spec := validPVSpec()
	_, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	require.NoError(t, mgr.Delete(context.Background(), spec.Name))

	exists, err := mgr.Exists(context.Background(), spec.Name)
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestDeletePV_NotFound_ReturnsNoError(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)
	err := mgr.Delete(context.Background(), "does-not-exist")
	assert.NoError(t, err, "deleting a non-existent PV must be a no-op")
}

// --- Exists ---

func TestPVExists_AfterCreate_ReturnsTrue(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)
	_, err := mgr.CreateOrGet(context.Background(), validPVSpec())
	require.NoError(t, err)

	exists, err := mgr.Exists(context.Background(), "omni-blobfuse-pv-edge-node-1")
	require.NoError(t, err)
	assert.True(t, exists)
}

func TestPVExists_BeforeCreate_ReturnsFalse(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)

	exists, err := mgr.Exists(context.Background(), "omni-blobfuse-pv-edge-node-1")
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestPVExists_AfterDelete_ReturnsFalse(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVManager(client)
	spec := validPVSpec()
	_, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)
	require.NoError(t, mgr.Delete(context.Background(), spec.Name))

	exists, err := mgr.Exists(context.Background(), spec.Name)
	require.NoError(t, err)
	assert.False(t, exists)
}

// --- PVName helper ---

func TestPVName_ReturnsConsistentName(t *testing.T) {
	assert.Equal(t, "omni-blobfuse-pv-my-edge-node", k8spkg.PVName("my-edge-node"))
}

func TestPVName_DifferentNodes_DifferentNames(t *testing.T) {
	a := k8spkg.PVName("node-a")
	b := k8spkg.PVName("node-b")
	assert.NotEqual(t, a, b)
}
