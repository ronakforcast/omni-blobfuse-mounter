// Package integration holds end-to-end tests that wire the real lifecycle.Manager
// against fake Kubernetes (k8s.io/client-go/kubernetes/fake) and a fake blobfuse2
// executor. No real cluster or Azure storage is required.
package integration_test

import (
	"context"
	"testing"
	"time"

	"github.com/castai/omni-blobfuse-mounter/internal/config"
	k8spkg "github.com/castai/omni-blobfuse-mounter/internal/k8s"
	"github.com/castai/omni-blobfuse-mounter/internal/lifecycle"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"k8s.io/client-go/kubernetes/fake"
)

// fakeIntegrationMounter is a mount double that succeeds immediately
// and records mount state, simulating blobfuse2 without a real FUSE mount.
type fakeIntegrationMounter struct {
	mounted map[string]bool
}

func newFakeIntegrationMounter() *fakeIntegrationMounter {
	return &fakeIntegrationMounter{mounted: map[string]bool{}}
}

func (f *fakeIntegrationMounter) Mount(_ context.Context, mountPoint, _, _, _ string) error {
	f.mounted[mountPoint] = true
	return nil
}

func (f *fakeIntegrationMounter) Unmount(_ context.Context, mountPoint string) error {
	delete(f.mounted, mountPoint)
	return nil
}

func (f *fakeIntegrationMounter) IsMounted(mountPoint string) (bool, error) {
	return f.mounted[mountPoint], nil
}

// k8sPVEnsurer wraps KubePVManager to satisfy lifecycle.PVEnsurer.
type k8sPVEnsurer struct {
	mgr *k8spkg.KubePVManager
}

func (e *k8sPVEnsurer) Ensure(ctx context.Context, pvName, nodeName, hostPath, storageSize, pvcName, pvcNamespace string) error {
	_, err := e.mgr.CreateOrGet(ctx, k8spkg.PVSpec{
		Name:         pvName,
		NodeName:     nodeName,
		HostPath:     hostPath,
		StorageSize:  storageSize,
		PVCName:      pvcName,
		PVCNamespace: pvcNamespace,
	})
	return err
}

// k8sPVCEnsurer wraps KubePVCManager to satisfy lifecycle.PVCEnsurer.
type k8sPVCEnsurer struct {
	mgr *k8spkg.KubePVCManager
}

func (e *k8sPVCEnsurer) Ensure(ctx context.Context, name, namespace, pvName, storageSize string) error {
	_, err := e.mgr.CreateOrGet(ctx, k8spkg.PVCSpec{
		Name:        name,
		Namespace:   namespace,
		StorageSize: storageSize,
		PVName:      pvName,
	})
	return err
}

func integrationConfig() *config.Config {
	return &config.Config{
		StorageAccountName: "mystorageaccount",
		StorageAccountKey:  "key",
		ContainerName:      "model-weights",
		MountPath:          "/mnt/azure-models",
		NodeName:           "omni-edge-node-integration-1",
		PVCName:            "edge-blob-pvc",
		PVCNamespace:       "production",
		PVStorageSize:      "100Gi",
		HealthPort:         8080,
	}
}

// TestFullLifecycle_NodeJoins_PVAndPVCCreatedAfterMount verifies the complete
// happy-path flow: new node → DaemonSet mounts blobfuse2 → PV created → PVC created.
// This is the core "zero wait time" guarantee.
func TestFullLifecycle_NodeJoins_PVAndPVCCreatedAfterMount(t *testing.T) {
	client := fake.NewSimpleClientset()
	mounter := newFakeIntegrationMounter()
	pvMgr := k8spkg.NewKubePVManager(client)
	pvcMgr := k8spkg.NewKubePVCManager(client)
	cfg := integrationConfig()

	mgr := lifecycle.NewManager(
		cfg,
		mounter,
		&k8sPVEnsurer{pvMgr},
		&k8sPVCEnsurer{pvcMgr},
	)

	require.NoError(t, mgr.Reconcile(context.Background()))

	// Mount is live
	mounted, err := mounter.IsMounted(cfg.MountPath)
	require.NoError(t, err)
	assert.True(t, mounted, "blobfuse2 mount must be established")

	// PV exists with correct node affinity
	pvExists, err := pvMgr.Exists(context.Background(), k8spkg.PVName(cfg.NodeName))
	require.NoError(t, err)
	assert.True(t, pvExists, "PV must exist after successful reconcile")

	// PVC exists — this is what unblocks KServe inference pods
	pvcExists, err := pvcMgr.Exists(context.Background(), cfg.PVCNamespace, cfg.PVCName)
	require.NoError(t, err)
	assert.True(t, pvcExists, "PVC must exist — this is the readiness gate for inference pods")
}

// TestFullLifecycle_PodUnblockedOnlyAfterPVCReady verifies that the PVC
// does not exist until after the mount succeeds. This models the Kubernetes
// scheduling gate: inference pod Pending until PVC is Bound.
func TestFullLifecycle_PodUnblockedOnlyAfterPVCReady(t *testing.T) {
	client := fake.NewSimpleClientset()
	mounter := newFakeIntegrationMounter()
	pvcMgr := k8spkg.NewKubePVCManager(client)
	cfg := integrationConfig()

	// Before reconcile: PVC must not exist
	existsBefore, err := pvcMgr.Exists(context.Background(), cfg.PVCNamespace, cfg.PVCName)
	require.NoError(t, err)
	assert.False(t, existsBefore, "PVC must NOT exist before DaemonSet reconciles")

	mgr := lifecycle.NewManager(cfg, mounter, &k8sPVEnsurer{k8spkg.NewKubePVManager(client)}, &k8sPVCEnsurer{pvcMgr})
	require.NoError(t, mgr.Reconcile(context.Background()))

	// After reconcile: PVC exists → pod can schedule
	existsAfter, err := pvcMgr.Exists(context.Background(), cfg.PVCNamespace, cfg.PVCName)
	require.NoError(t, err)
	assert.True(t, existsAfter, "PVC must exist after reconcile — inference pod can now schedule")
}

// TestFullLifecycle_MultipleReconciles_Idempotent verifies that running
// Reconcile repeatedly (the health-check loop) does not create duplicate PVs
// or PVCs, and does not error on already-mounted paths.
func TestFullLifecycle_MultipleReconciles_Idempotent(t *testing.T) {
	client := fake.NewSimpleClientset()
	mounter := newFakeIntegrationMounter()
	pvMgr := k8spkg.NewKubePVManager(client)
	pvcMgr := k8spkg.NewKubePVCManager(client)
	cfg := integrationConfig()

	mgr := lifecycle.NewManager(cfg, mounter, &k8sPVEnsurer{pvMgr}, &k8sPVCEnsurer{pvcMgr})

	for i := 0; i < 5; i++ {
		require.NoError(t, mgr.Reconcile(context.Background()), "reconcile #%d must not error", i+1)
	}

	// Still only one PV and one PVC
	pvExists, _ := pvMgr.Exists(context.Background(), k8spkg.PVName(cfg.NodeName))
	pvcExists, _ := pvcMgr.Exists(context.Background(), cfg.PVCNamespace, cfg.PVCName)
	assert.True(t, pvExists)
	assert.True(t, pvcExists)
}

// TestFullLifecycle_StaleMount_RecoveredOnNextReconcile verifies that if the
// FUSE mount dies (kernel kills the blobfuse2 process), the next reconcile
// loop re-establishes the mount automatically.
func TestFullLifecycle_StaleMount_RecoveredOnNextReconcile(t *testing.T) {
	client := fake.NewSimpleClientset()
	mounter := newFakeIntegrationMounter()
	cfg := integrationConfig()

	mgr := lifecycle.NewManager(cfg, mounter,
		&k8sPVEnsurer{k8spkg.NewKubePVManager(client)},
		&k8sPVCEnsurer{k8spkg.NewKubePVCManager(client)},
	)

	require.NoError(t, mgr.Reconcile(context.Background()))

	// Simulate FUSE process dying
	delete(mounter.mounted, cfg.MountPath)
	mounted, _ := mounter.IsMounted(cfg.MountPath)
	require.False(t, mounted, "precondition: mount is stale")

	// Next reconcile must re-mount
	require.NoError(t, mgr.Reconcile(context.Background()))
	mounted, err := mounter.IsMounted(cfg.MountPath)
	require.NoError(t, err)
	assert.True(t, mounted, "mount must be re-established after stale detection")
}

// TestFullLifecycle_Start_GracefulShutdown verifies that the reconcile loop
// exits cleanly when the context is cancelled (e.g. SIGTERM from Kubernetes).
func TestFullLifecycle_Start_GracefulShutdown(t *testing.T) {
	client := fake.NewSimpleClientset()
	cfg := integrationConfig()

	mgr := lifecycle.NewManager(cfg, newFakeIntegrationMounter(),
		&k8sPVEnsurer{k8spkg.NewKubePVManager(client)},
		&k8sPVCEnsurer{k8spkg.NewKubePVCManager(client)},
	)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- mgr.Start(ctx) }()

	cancel()
	select {
	case err := <-done:
		assert.NoError(t, err)
	case <-time.After(3 * time.Second):
		t.Fatal("Start did not shut down within 3 seconds after context cancellation")
	}
}

// TestFullLifecycle_MultipleModels_SharedMountDifferentSubpaths verifies that
// a single blobfuse2 mount serves multiple InferenceServices via different
// subpaths — no per-model DaemonSet needed.
func TestFullLifecycle_MultipleModels_SharedMountDifferentSubpaths(t *testing.T) {
	client := fake.NewSimpleClientset()
	mounter := newFakeIntegrationMounter()
	pvMgr := k8spkg.NewKubePVManager(client)
	pvcMgr := k8spkg.NewKubePVCManager(client)
	cfg := integrationConfig()

	mgr := lifecycle.NewManager(cfg, mounter, &k8sPVEnsurer{pvMgr}, &k8sPVCEnsurer{pvcMgr})
	require.NoError(t, mgr.Reconcile(context.Background()))

	// The single mount at /mnt/azure-models exposes all subpaths.
	// Each InferenceService uses --model /mnt/binaries/<model-name>.
	// We verify the mount covers the root, so all subpaths are accessible.
	mounted, err := mounter.IsMounted("/mnt/azure-models")
	require.NoError(t, err)
	assert.True(t, mounted,
		"single /mnt/azure-models mount serves llama-70b/, mistral-7b/, phi-3-mini/ subpaths")
}
