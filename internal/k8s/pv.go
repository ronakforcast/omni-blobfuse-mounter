package k8s

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
)

// PVSpec describes the PersistentVolume the mounter should create on this node.
type PVSpec struct {
	// Name is the PV name, conventionally "omni-blobfuse-pv-{nodeName}".
	Name string
	// NodeName is used to set the nodeAffinity so only this node can use the PV.
	NodeName string
	// HostPath is the absolute path on the host where blobfuse2 is mounted.
	HostPath string
	// StorageSize is the capacity string, e.g. "100Gi".
	StorageSize string
	// PVCName and PVCNamespace are set as claimRef so the PV pre-binds to our PVC.
	PVCName      string
	PVCNamespace string
}

// PVManager manages PersistentVolumes for the local blobfuse2 mount.
type PVManager interface {
	// CreateOrGet creates the PV described by spec, or returns the existing one.
	CreateOrGet(ctx context.Context, spec PVSpec) (*corev1.PersistentVolume, error)
	// Delete removes the PV. Returns nil if not found.
	Delete(ctx context.Context, name string) error
	// Exists reports whether a PV with the given name exists.
	Exists(ctx context.Context, name string) (bool, error)
}

// KubePVManager is the real implementation backed by the Kubernetes API.
type KubePVManager struct {
	client kubernetes.Interface
}

func NewKubePVManager(client kubernetes.Interface) *KubePVManager {
	return &KubePVManager{client: client}
}

func (m *KubePVManager) CreateOrGet(ctx context.Context, spec PVSpec) (*corev1.PersistentVolume, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *KubePVManager) Delete(ctx context.Context, name string) error {
	return fmt.Errorf("not implemented")
}

func (m *KubePVManager) Exists(ctx context.Context, name string) (bool, error) {
	return false, fmt.Errorf("not implemented")
}

// PVName returns the deterministic PV name for a given node.
func PVName(nodeName string) string {
	return "omni-blobfuse-pv-" + nodeName
}

// StorageClassName is the StorageClass all omni blobfuse PVs reference.
const StorageClassName = "omni-local-storage"
