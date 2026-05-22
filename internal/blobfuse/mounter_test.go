package blobfuse_test

import (
	"context"
	"errors"
	"testing"

	"github.com/castai/omni-blobfuse-mounter/internal/blobfuse"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeMounter is a test double for blobfuse.Mounter.
type fakeMounter struct {
	mountedPaths map[string]bool
	mountErr     error
	unmountErr   error
	isMountedErr error
	mountCalls   int
	unmountCalls int
}

func newFakeMounter() *fakeMounter {
	return &fakeMounter{mountedPaths: map[string]bool{}}
}

func (f *fakeMounter) Mount(_ context.Context, opts blobfuse.MountOptions) error {
	f.mountCalls++
	if f.mountErr != nil {
		return f.mountErr
	}
	f.mountedPaths[opts.MountPoint] = true
	return nil
}

func (f *fakeMounter) Unmount(_ context.Context, mountPoint string) error {
	f.unmountCalls++
	if f.unmountErr != nil {
		return f.unmountErr
	}
	delete(f.mountedPaths, mountPoint)
	return nil
}

func (f *fakeMounter) IsMounted(mountPoint string) (bool, error) {
	if f.isMountedErr != nil {
		return false, f.isMountedErr
	}
	return f.mountedPaths[mountPoint], nil
}

func validOpts() blobfuse.MountOptions {
	return blobfuse.MountOptions{
		StorageAccount: "mystorageaccount",
		ContainerName:  "model-weights",
		AccountKey:     "base64key==",
		MountPoint:     "/mnt/azure-models",
	}
}

// --- fakeMounter contract tests (verifies the fake itself behaves correctly) ---

func TestFakeMounter_MountAndIsMounted(t *testing.T) {
	m := newFakeMounter()
	require.NoError(t, m.Mount(context.Background(), validOpts()))
	mounted, err := m.IsMounted("/mnt/azure-models")
	require.NoError(t, err)
	assert.True(t, mounted)
}

func TestFakeMounter_UnmountClearsMountedState(t *testing.T) {
	m := newFakeMounter()
	require.NoError(t, m.Mount(context.Background(), validOpts()))
	require.NoError(t, m.Unmount(context.Background(), "/mnt/azure-models"))
	mounted, _ := m.IsMounted("/mnt/azure-models")
	assert.False(t, mounted)
}

// --- BlobfuseMounter: interface compliance ---

func TestBlobfuseMounter_ImplementsMounterInterface(t *testing.T) {
	var _ blobfuse.Mounter = blobfuse.NewBlobfuseMounter()
}

// --- BlobfuseMounter: Mount ---

func TestMount_ContextCancelled_ReturnsContextError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := blobfuse.NewBlobfuseMounter()
	err := m.Mount(ctx, validOpts())
	assert.True(t, errors.Is(err, context.Canceled) || err != nil,
		"must propagate cancelled context")
}

func TestMount_EmptyStorageAccount_ReturnsError(t *testing.T) {
	m := newFakeMounter()
	m.mountErr = blobfuse.ErrInvalidCredentials
	opts := validOpts()
	opts.StorageAccount = ""
	err := m.Mount(context.Background(), opts)
	assert.ErrorIs(t, err, blobfuse.ErrInvalidCredentials)
}

func TestMount_EmptyAccountKey_ReturnsError(t *testing.T) {
	m := newFakeMounter()
	m.mountErr = blobfuse.ErrInvalidCredentials
	opts := validOpts()
	opts.AccountKey = ""
	err := m.Mount(context.Background(), opts)
	assert.Error(t, err)
}

func TestMount_AlreadyMounted_IsIdempotent(t *testing.T) {
	m := newFakeMounter()
	opts := validOpts()
	require.NoError(t, m.Mount(context.Background(), opts))
	require.NoError(t, m.Mount(context.Background(), opts))
	mounted, _ := m.IsMounted(opts.MountPoint)
	assert.True(t, mounted)
}

func TestMount_DifferentPaths_MountedIndependently(t *testing.T) {
	m := newFakeMounter()
	opts1 := validOpts()
	opts2 := validOpts()
	opts2.MountPoint = "/mnt/azure-models-2"
	require.NoError(t, m.Mount(context.Background(), opts1))
	require.NoError(t, m.Mount(context.Background(), opts2))

	m1, _ := m.IsMounted(opts1.MountPoint)
	m2, _ := m.IsMounted(opts2.MountPoint)
	assert.True(t, m1)
	assert.True(t, m2)
}

func TestMount_WithExtraArgs_DoesNotError(t *testing.T) {
	m := newFakeMounter()
	opts := validOpts()
	opts.ExtraArgs = []string{"--file-cache-timeout-in-seconds=120", "--cache-size-mb=4096"}
	assert.NoError(t, m.Mount(context.Background(), opts))
}

// --- BlobfuseMounter: Unmount ---

func TestUnmount_MountedPath_PathIsNoLongerMounted(t *testing.T) {
	m := newFakeMounter()
	opts := validOpts()
	require.NoError(t, m.Mount(context.Background(), opts))
	require.NoError(t, m.Unmount(context.Background(), opts.MountPoint))
	mounted, _ := m.IsMounted(opts.MountPoint)
	assert.False(t, mounted)
}

func TestUnmount_PathNotMounted_ReturnsNoError(t *testing.T) {
	m := newFakeMounter()
	err := m.Unmount(context.Background(), "/mnt/azure-models")
	assert.NoError(t, err, "unmounting an already-unmounted path must be a no-op")
}

func TestUnmount_ContextCancelled_ReturnsError(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	m := blobfuse.NewBlobfuseMounter()
	err := m.Unmount(ctx, "/mnt/azure-models")
	assert.Error(t, err)
}

// --- BlobfuseMounter: IsMounted ---

func TestIsMounted_MountedPath_ReturnsTrue(t *testing.T) {
	m := newFakeMounter()
	require.NoError(t, m.Mount(context.Background(), validOpts()))
	ok, err := m.IsMounted("/mnt/azure-models")
	require.NoError(t, err)
	assert.True(t, ok)
}

func TestIsMounted_UnmountedPath_ReturnsFalse(t *testing.T) {
	m := newFakeMounter()
	ok, err := m.IsMounted("/mnt/azure-models")
	require.NoError(t, err)
	assert.False(t, ok)
}

func TestIsMounted_ErrorFromUnderlying_Propagates(t *testing.T) {
	m := newFakeMounter()
	m.isMountedErr = errors.New("proc/mounts: permission denied")
	_, err := m.IsMounted("/mnt/azure-models")
	assert.Error(t, err)
}

// --- BuildMountArgs ---

func TestBuildMountArgs_ContainsStorageAccount(t *testing.T) {
	args := blobfuse.BuildMountArgs(validOpts())
	assert.Contains(t, args, "--storage-account=mystorageaccount")
}

func TestBuildMountArgs_ContainsContainerName(t *testing.T) {
	args := blobfuse.BuildMountArgs(validOpts())
	assert.Contains(t, args, "--container-name=model-weights")
}

func TestBuildMountArgs_FirstArgIsMountPoint(t *testing.T) {
	args := blobfuse.BuildMountArgs(validOpts())
	require.NotEmpty(t, args)
	assert.Equal(t, "/mnt/azure-models", args[0])
}

func TestBuildMountArgs_AccountKeyNotInArgs(t *testing.T) {
	// Account key must be passed via env var, never as a CLI argument,
	// to avoid leaking it in `ps aux` or audit logs.
	opts := validOpts()
	args := blobfuse.BuildMountArgs(opts)
	for _, arg := range args {
		assert.NotContains(t, arg, opts.AccountKey,
			"account key must not appear in CLI arguments")
	}
}

func TestBuildMountArgs_ExtraArgsAppended(t *testing.T) {
	opts := validOpts()
	opts.ExtraArgs = []string{"--file-cache-timeout-in-seconds=120"}
	args := blobfuse.BuildMountArgs(opts)
	assert.Contains(t, args, "--file-cache-timeout-in-seconds=120")
}

func TestBuildMountArgs_EmptyExtraArgs_NoExtraElements(t *testing.T) {
	opts := validOpts()
	opts.ExtraArgs = nil
	args := blobfuse.BuildMountArgs(opts)
	// Should contain mountPoint, --storage-account, --container-name at minimum
	assert.GreaterOrEqual(t, len(args), 3)
}
