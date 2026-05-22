package blobfuse

import (
	"context"
	"errors"
	"fmt"
)

// Sentinel errors returned by Mounter implementations.
var (
	ErrInvalidCredentials = errors.New("blobfuse: invalid storage credentials")
	ErrAlreadyMounted     = errors.New("blobfuse: path is already mounted")
	ErrNotMounted         = errors.New("blobfuse: path is not mounted")
	ErrBlobfuseNotFound   = errors.New("blobfuse: blobfuse2 binary not found on PATH")
)

// MountOptions carries the parameters needed to invoke blobfuse2.
type MountOptions struct {
	StorageAccount string
	ContainerName  string
	AccountKey     string
	MountPoint     string
	// ExtraArgs are appended verbatim to the blobfuse2 command line.
	// e.g. []string{"--file-cache-timeout-in-seconds=120", "--cache-size-mb=4096"}
	ExtraArgs []string
}

// Mounter abstracts the blobfuse2 lifecycle on a single host path.
// Implementations must be safe for concurrent use.
type Mounter interface {
	Mount(ctx context.Context, opts MountOptions) error
	Unmount(ctx context.Context, mountPoint string) error
	IsMounted(mountPoint string) (bool, error)
}

// BuildMountArgs constructs the blobfuse2 CLI argument slice from opts.
// The account key is intentionally NOT included in args — it is passed via
// the AZURE_STORAGE_ACCOUNT_KEY env var to avoid leaking it in process listings.
func BuildMountArgs(opts MountOptions) []string {
	return nil // not implemented
}

// BlobfuseMounter is the real implementation that shells out to blobfuse2.
type BlobfuseMounter struct{}

func NewBlobfuseMounter() *BlobfuseMounter {
	return &BlobfuseMounter{}
}

func (m *BlobfuseMounter) Mount(ctx context.Context, opts MountOptions) error {
	return fmt.Errorf("not implemented")
}

func (m *BlobfuseMounter) Unmount(ctx context.Context, mountPoint string) error {
	return fmt.Errorf("not implemented")
}

func (m *BlobfuseMounter) IsMounted(mountPoint string) (bool, error) {
	return false, fmt.Errorf("not implemented")
}
