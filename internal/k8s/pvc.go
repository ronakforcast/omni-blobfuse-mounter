package k8s

import (
	"context"
	"fmt"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
)

// PVCSpec describes the PersistentVolumeClaim the mounter creates for inference pods.
type PVCSpec struct {
	// Name matches the claimName in the edge InferenceService, e.g. "edge-blob-pvc".
	Name string
	// Namespace is the inference workload namespace, e.g. "production".
	Namespace string
	// StorageSize must match the PV capacity.
	StorageSize string
	// PVName is the pre-bound PV created by PVManager.
	PVName string
}

// PVCManager manages the PersistentVolumeClaim that inference pods consume.
type PVCManager interface {
	// CreateOrGet creates the PVC described by spec, or returns the existing one.
	CreateOrGet(ctx context.Context, spec PVCSpec) (*corev1.PersistentVolumeClaim, error)
	// Delete removes the PVC. Returns nil if not found.
	Delete(ctx context.Context, namespace, name string) error
	// Exists reports whether the PVC exists.
	Exists(ctx context.Context, namespace, name string) (bool, error)
	// WaitForBound polls until the PVC phase is Bound or the context/timeout expires.
	WaitForBound(ctx context.Context, namespace, name string, timeout time.Duration) error
}

// KubePVCManager is the real implementation backed by the Kubernetes API.
type KubePVCManager struct {
	client kubernetes.Interface
}

func NewKubePVCManager(client kubernetes.Interface) *KubePVCManager {
	return &KubePVCManager{client: client}
}

func (m *KubePVCManager) CreateOrGet(ctx context.Context, spec PVCSpec) (*corev1.PersistentVolumeClaim, error) {
	return nil, fmt.Errorf("not implemented")
}

func (m *KubePVCManager) Delete(ctx context.Context, namespace, name string) error {
	return fmt.Errorf("not implemented")
}

func (m *KubePVCManager) Exists(ctx context.Context, namespace, name string) (bool, error) {
	return false, fmt.Errorf("not implemented")
}

func (m *KubePVCManager) WaitForBound(ctx context.Context, namespace, name string, timeout time.Duration) error {
	return fmt.Errorf("not implemented")
}
