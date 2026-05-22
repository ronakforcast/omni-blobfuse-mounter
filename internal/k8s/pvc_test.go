package k8s_test

import (
	"context"
	"testing"
	"time"

	k8spkg "github.com/castai/omni-blobfuse-mounter/internal/k8s"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func validPVCSpec() k8spkg.PVCSpec {
	return k8spkg.PVCSpec{
		Name:        "edge-blob-pvc",
		Namespace:   "production",
		StorageSize: "100Gi",
		PVName:      "omni-blobfuse-pv-edge-node-1",
	}
}

// --- CreateOrGet ---

func TestCreatePVC_Success_PVCAppearsInNamespace(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)

	pvc, err := mgr.CreateOrGet(context.Background(), validPVCSpec())

	require.NoError(t, err)
	assert.NotNil(t, pvc)
	assert.Equal(t, "edge-blob-pvc", pvc.Name)
	assert.Equal(t, "production", pvc.Namespace)
}

func TestCreatePVC_AlreadyExists_ReturnsExistingWithoutError(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)
	spec := validPVCSpec()

	pvc1, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	pvc2, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	assert.Equal(t, pvc1.UID, pvc2.UID, "second CreateOrGet must return the same PVC")
}

func TestCreatePVC_VolumeNameBoundToCorrectPV(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)
	spec := validPVCSpec()

	pvc, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	assert.Equal(t, spec.PVName, pvc.Spec.VolumeName,
		"PVC must reference the pre-created PV by name")
}

func TestCreatePVC_StorageRequestMatchesSpec(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)

	pvc, err := mgr.CreateOrGet(context.Background(), validPVCSpec())
	require.NoError(t, err)

	storage := pvc.Spec.Resources.Requests[corev1.ResourceStorage]
	assert.Equal(t, "100Gi", storage.String())
}

func TestCreatePVC_AccessModeIsReadWriteOnce(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)

	pvc, err := mgr.CreateOrGet(context.Background(), validPVCSpec())
	require.NoError(t, err)

	assert.Contains(t, pvc.Spec.AccessModes, corev1.ReadWriteOnce)
}

func TestCreatePVC_StorageClassIsOmniLocalStorage(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)

	pvc, err := mgr.CreateOrGet(context.Background(), validPVCSpec())
	require.NoError(t, err)

	require.NotNil(t, pvc.Spec.StorageClassName)
	assert.Equal(t, k8spkg.StorageClassName, *pvc.Spec.StorageClassName)
}

func TestCreatePVC_NamespaceIsRespected(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)
	spec := validPVCSpec()
	spec.Namespace = "kserve-inference"

	pvc, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	assert.Equal(t, "kserve-inference", pvc.Namespace)
}

func TestCreatePVC_TwoDifferentNamespaces_CreatedIndependently(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)

	spec1 := validPVCSpec()
	spec1.Namespace = "production"
	spec2 := validPVCSpec()
	spec2.Namespace = "staging"

	_, err := mgr.CreateOrGet(context.Background(), spec1)
	require.NoError(t, err)
	_, err = mgr.CreateOrGet(context.Background(), spec2)
	require.NoError(t, err)

	existsProd, _ := mgr.Exists(context.Background(), "production", "edge-blob-pvc")
	existsStaging, _ := mgr.Exists(context.Background(), "staging", "edge-blob-pvc")
	assert.True(t, existsProd)
	assert.True(t, existsStaging)
}

// --- Delete ---

func TestDeletePVC_ExistingPVC_RemovedFromNamespace(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)
	spec := validPVCSpec()
	_, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	require.NoError(t, mgr.Delete(context.Background(), spec.Namespace, spec.Name))

	exists, err := mgr.Exists(context.Background(), spec.Namespace, spec.Name)
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestDeletePVC_NotFound_ReturnsNoError(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)
	err := mgr.Delete(context.Background(), "production", "does-not-exist")
	assert.NoError(t, err, "deleting a non-existent PVC must be a no-op")
}

// --- Exists ---

func TestPVCExists_AfterCreate_ReturnsTrue(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)
	_, err := mgr.CreateOrGet(context.Background(), validPVCSpec())
	require.NoError(t, err)

	exists, err := mgr.Exists(context.Background(), "production", "edge-blob-pvc")
	require.NoError(t, err)
	assert.True(t, exists)
}

func TestPVCExists_BeforeCreate_ReturnsFalse(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)

	exists, err := mgr.Exists(context.Background(), "production", "edge-blob-pvc")
	require.NoError(t, err)
	assert.False(t, exists)
}

func TestPVCExists_WrongNamespace_ReturnsFalse(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)
	spec := validPVCSpec()
	spec.Namespace = "production"
	_, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	exists, err := mgr.Exists(context.Background(), "staging", "edge-blob-pvc")
	require.NoError(t, err)
	assert.False(t, exists, "PVC in 'production' must not be visible in 'staging'")
}

// --- WaitForBound ---

func TestWaitForBound_PVCNeverBound_TimesOut(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)
	spec := validPVCSpec()
	_, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	err = mgr.WaitForBound(context.Background(), spec.Namespace, spec.Name, 100*time.Millisecond)
	assert.Error(t, err, "WaitForBound must time out when no PV binds the PVC")
}

func TestWaitForBound_ContextCancelled_ReturnsContextError(t *testing.T) {
	client := fake.NewSimpleClientset()
	mgr := k8spkg.NewKubePVCManager(client)
	spec := validPVCSpec()
	_, err := mgr.CreateOrGet(context.Background(), spec)
	require.NoError(t, err)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err = mgr.WaitForBound(ctx, spec.Namespace, spec.Name, 5*time.Second)
	assert.ErrorIs(t, err, context.Canceled)
}
