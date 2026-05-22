package lifecycle

import (
	"context"
	"fmt"

	"github.com/castai/omni-blobfuse-mounter/internal/config"
)

// Mounter is the blobfuse2 lifecycle interface the Manager depends on.
// Matches blobfuse.Mounter but defined here to avoid import cycles.
type Mounter interface {
	Mount(ctx context.Context, mountPoint, storageAccount, container, accountKey string) error
	Unmount(ctx context.Context, mountPoint string) error
	IsMounted(mountPoint string) (bool, error)
}

// PVEnsurer creates or retrieves the PersistentVolume for this node.
type PVEnsurer interface {
	Ensure(ctx context.Context, pvName, nodeName, hostPath, storageSize, pvcName, pvcNamespace string) error
}

// PVCEnsurer creates or retrieves the PersistentVolumeClaim inference pods use.
type PVCEnsurer interface {
	Ensure(ctx context.Context, name, namespace, pvName, storageSize string) error
}

// Manager orchestrates the full lifecycle:
//  1. Verify or establish blobfuse2 mount
//  2. Create PV with node affinity (only after mount is live)
//  3. Create PVC (only after PV exists) — this is the readiness gate for inference pods
//  4. Periodic health checks; remount if stale
type Manager struct {
	cfg     *config.Config
	mounter Mounter
	pvs     PVEnsurer
	pvcs    PVCEnsurer
}

func NewManager(cfg *config.Config, mounter Mounter, pvs PVEnsurer, pvcs PVCEnsurer) *Manager {
	return &Manager{cfg: cfg, mounter: mounter, pvs: pvs, pvcs: pvcs}
}

// Reconcile runs one pass of the mount-pv-pvc cycle.
// It is idempotent: safe to call repeatedly on every health-check tick.
func (m *Manager) Reconcile(ctx context.Context) error {
	return fmt.Errorf("not implemented")
}

// Start runs the reconcile loop until ctx is cancelled.
// Returns nil on clean shutdown, non-nil on fatal error.
func (m *Manager) Start(ctx context.Context) error {
	return fmt.Errorf("not implemented")
}
