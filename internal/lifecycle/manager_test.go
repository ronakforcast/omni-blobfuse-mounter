package lifecycle_test

import (
	"context"
	"errors"
	"testing"

	"github.com/castai/omni-blobfuse-mounter/internal/config"
	"github.com/castai/omni-blobfuse-mounter/internal/lifecycle"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// --- test doubles ---

type fakeMounter struct {
	mountedPaths map[string]bool
	mountErr     error
	unmountErr   error
	mountCalls   int
}

func newFakeMounter() *fakeMounter {
	return &fakeMounter{mountedPaths: map[string]bool{}}
}

func (f *fakeMounter) Mount(_ context.Context, mountPoint, _, _, _ string) error {
	f.mountCalls++
	if f.mountErr != nil {
		return f.mountErr
	}
	f.mountedPaths[mountPoint] = true
	return nil
}

func (f *fakeMounter) Unmount(_ context.Context, mountPoint string) error {
	if f.unmountErr != nil {
		return f.unmountErr
	}
	delete(f.mountedPaths, mountPoint)
	return nil
}

func (f *fakeMounter) IsMounted(mountPoint string) (bool, error) {
	return f.mountedPaths[mountPoint], nil
}

type fakePVEnsurer struct {
	ensuredPVs map[string]bool
	err        error
	callCount  int
}

func newFakePVEnsurer() *fakePVEnsurer {
	return &fakePVEnsurer{ensuredPVs: map[string]bool{}}
}

func (f *fakePVEnsurer) Ensure(_ context.Context, pvName, _, _, _, _, _ string) error {
	f.callCount++
	if f.err != nil {
		return f.err
	}
	f.ensuredPVs[pvName] = true
	return nil
}

type fakePVCEnsurer struct {
	ensuredPVCs map[string]bool
	err         error
	callCount   int
}

func newFakePVCEnsurer() *fakePVCEnsurer {
	return &fakePVCEnsurer{ensuredPVCs: map[string]bool{}}
}

func (f *fakePVCEnsurer) Ensure(_ context.Context, name, namespace, _, _ string) error {
	f.callCount++
	if f.err != nil {
		return f.err
	}
	f.ensuredPVCs[namespace+"/"+name] = true
	return nil
}

func testConfig() *config.Config {
	return &config.Config{
		StorageAccountName: "mystorageaccount",
		StorageAccountKey:  "base64key==",
		ContainerName:      "model-weights",
		MountPath:          "/mnt/azure-models",
		NodeName:           "edge-node-1",
		PVCName:            "edge-blob-pvc",
		PVCNamespace:       "production",
		PVStorageSize:      "100Gi",
	}
}

// --- Reconcile tests ---

func TestReconcile_FirstRun_MountsThenCreatesPVThenCreatesPVC(t *testing.T) {
	mounter := newFakeMounter()
	pvs := newFakePVEnsurer()
	pvcs := newFakePVCEnsurer()
	cfg := testConfig()

	mgr := lifecycle.NewManager(cfg, mounter, pvs, pvcs)
	require.NoError(t, mgr.Reconcile(context.Background()))

	mounted, _ := mounter.IsMounted(cfg.MountPath)
	assert.True(t, mounted, "blobfuse2 must be mounted after successful reconcile")
	assert.Equal(t, 1, pvs.callCount, "PV must be ensured exactly once")
	assert.Equal(t, 1, pvcs.callCount, "PVC must be ensured exactly once")
}

func TestReconcile_MountFails_PVAndPVCNotCreated(t *testing.T) {
	mounter := newFakeMounter()
	mounter.mountErr = errors.New("blobfuse2: auth failed: 403")
	pvs := newFakePVEnsurer()
	pvcs := newFakePVCEnsurer()

	mgr := lifecycle.NewManager(testConfig(), mounter, pvs, pvcs)
	err := mgr.Reconcile(context.Background())

	assert.Error(t, err, "Reconcile must fail when mount fails")
	assert.Equal(t, 0, pvs.callCount, "PV must NOT be created when mount fails — readiness gate")
	assert.Equal(t, 0, pvcs.callCount, "PVC must NOT be created when mount fails — readiness gate")
}

func TestReconcile_AlreadyMounted_SkipsMount(t *testing.T) {
	mounter := newFakeMounter()
	mounter.mountedPaths["/mnt/azure-models"] = true // pre-mounted
	cfg := testConfig()

	mgr := lifecycle.NewManager(cfg, mounter, newFakePVEnsurer(), newFakePVCEnsurer())
	require.NoError(t, mgr.Reconcile(context.Background()))

	assert.Equal(t, 0, mounter.mountCalls, "must not call Mount if path is already mounted")
}

func TestReconcile_MountBecomesStale_Remounts(t *testing.T) {
	mounter := newFakeMounter()
	cfg := testConfig()
	mgr := lifecycle.NewManager(cfg, mounter, newFakePVEnsurer(), newFakePVCEnsurer())

	// First reconcile: mounts successfully
	require.NoError(t, mgr.Reconcile(context.Background()))
	assert.Equal(t, 1, mounter.mountCalls)

	// Simulate mount becoming stale (kernel killed FUSE process)
	delete(mounter.mountedPaths, cfg.MountPath)

	// Second reconcile: should detect stale mount and remount
	require.NoError(t, mgr.Reconcile(context.Background()))
	assert.Equal(t, 2, mounter.mountCalls, "must remount when mount becomes stale")
}

func TestReconcile_PVAlreadyExists_EnsureIsIdempotent(t *testing.T) {
	mounter := newFakeMounter()
	pvs := newFakePVEnsurer()
	pvcs := newFakePVCEnsurer()
	cfg := testConfig()
	mgr := lifecycle.NewManager(cfg, mounter, pvs, pvcs)

	require.NoError(t, mgr.Reconcile(context.Background()))
	require.NoError(t, mgr.Reconcile(context.Background()))

	// Ensure is idempotent — CreateOrGet doesn't fail on second call
	assert.Equal(t, 2, pvs.callCount, "Ensure called each reconcile but must not error")
	assert.Len(t, pvs.ensuredPVs, 1, "only one unique PV must exist")
}

func TestReconcile_PVCreationFails_PVCNotCreated_ReturnsError(t *testing.T) {
	mounter := newFakeMounter()
	pvs := newFakePVEnsurer()
	pvs.err = errors.New("k8s: forbidden: cannot create PV")
	pvcs := newFakePVCEnsurer()

	mgr := lifecycle.NewManager(testConfig(), mounter, pvs, pvcs)
	err := mgr.Reconcile(context.Background())

	assert.Error(t, err)
	assert.Equal(t, 0, pvcs.callCount, "PVC must not be created if PV creation fails")
}

func TestReconcile_PVCCreationFails_ReturnsError(t *testing.T) {
	mounter := newFakeMounter()
	pvcs := newFakePVCEnsurer()
	pvcs.err = errors.New("k8s: forbidden: cannot create PVC in production")

	mgr := lifecycle.NewManager(testConfig(), mounter, newFakePVEnsurer(), pvcs)
	err := mgr.Reconcile(context.Background())

	assert.Error(t, err)
}

func TestReconcile_PVNameContainsNodeName(t *testing.T) {
	mounter := newFakeMounter()
	pvs := newFakePVEnsurer()
	cfg := testConfig()
	cfg.NodeName = "omni-aws-us-west-2-gpu-abc"

	mgr := lifecycle.NewManager(cfg, mounter, pvs, newFakePVCEnsurer())
	require.NoError(t, mgr.Reconcile(context.Background()))

	assert.True(t, pvs.ensuredPVs["omni-blobfuse-pv-omni-aws-us-west-2-gpu-abc"],
		"PV name must embed the node name for uniqueness")
}

func TestReconcile_PVCCreatedInCorrectNamespace(t *testing.T) {
	mounter := newFakeMounter()
	pvcs := newFakePVCEnsurer()
	cfg := testConfig()
	cfg.PVCNamespace = "kserve-production"

	mgr := lifecycle.NewManager(cfg, mounter, newFakePVEnsurer(), pvcs)
	require.NoError(t, mgr.Reconcile(context.Background()))

	assert.True(t, pvcs.ensuredPVCs["kserve-production/edge-blob-pvc"],
		"PVC must be created in the configured namespace")
}

func TestReconcile_ContextCancelled_ReturnsContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	mgr := lifecycle.NewManager(testConfig(), newFakeMounter(), newFakePVEnsurer(), newFakePVCEnsurer())
	err := mgr.Reconcile(ctx)
	assert.Error(t, err)
}

// --- Start / Stop ---

func TestStart_CancelContext_ShutdownsCleanly(t *testing.T) {
	cfg := testConfig()
	mgr := lifecycle.NewManager(cfg, newFakeMounter(), newFakePVEnsurer(), newFakePVCEnsurer())
	ctx, cancel := context.WithCancel(context.Background())

	done := make(chan error, 1)
	go func() { done <- mgr.Start(ctx) }()

	cancel()
	err := <-done
	assert.NoError(t, err, "Start must return nil on clean context cancellation")
}

func TestStart_RunsAtLeastOneReconcile(t *testing.T) {
	cfg := testConfig()
	mounter := newFakeMounter()
	mgr := lifecycle.NewManager(cfg, mounter, newFakePVEnsurer(), newFakePVCEnsurer())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)
	go func() { done <- mgr.Start(ctx) }()

	// Give the loop a tick to run
	// In implementation, Start does an immediate Reconcile before the ticker fires
	cancel()
	<-done
	assert.GreaterOrEqual(t, mounter.mountCalls, 1, "Start must run at least one reconcile loop")
}
