package config_test

import (
	"testing"

	"github.com/castai/omni-blobfuse-mounter/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func setEnv(t *testing.T, kvs map[string]string) {
	t.Helper()
	for k, v := range kvs {
		t.Setenv(k, v)
	}
}

func validEnv() map[string]string {
	return map[string]string{
		"STORAGE_ACCOUNT_NAME": "mystorageaccount",
		"STORAGE_ACCOUNT_KEY":  "base64key==",
		"CONTAINER_NAME":       "model-weights",
		"MOUNT_PATH":           "/mnt/azure-models",
		"NODE_NAME":            "omni-edge-node-abc123",
		"PVC_NAME":             "edge-blob-pvc",
		"PVC_NAMESPACE":        "production",
		"PV_STORAGE_SIZE":      "100Gi",
	}
}

// --- LoadFromEnv ---

func TestLoadFromEnv_AllRequiredPresent_ReturnsPopulatedConfig(t *testing.T) {
	setEnv(t, validEnv())
	cfg, err := config.LoadFromEnv()
	require.NoError(t, err)
	assert.Equal(t, "mystorageaccount", cfg.StorageAccountName)
	assert.Equal(t, "base64key==", cfg.StorageAccountKey)
	assert.Equal(t, "model-weights", cfg.ContainerName)
	assert.Equal(t, "/mnt/azure-models", cfg.MountPath)
	assert.Equal(t, "omni-edge-node-abc123", cfg.NodeName)
	assert.Equal(t, "edge-blob-pvc", cfg.PVCName)
	assert.Equal(t, "production", cfg.PVCNamespace)
	assert.Equal(t, "100Gi", cfg.PVStorageSize)
}

func TestLoadFromEnv_MissingStorageAccountName_ReturnsError(t *testing.T) {
	env := validEnv()
	delete(env, "STORAGE_ACCOUNT_NAME")
	setEnv(t, env)
	_, err := config.LoadFromEnv()
	assert.ErrorContains(t, err, "STORAGE_ACCOUNT_NAME")
}

func TestLoadFromEnv_MissingStorageAccountKey_ReturnsError(t *testing.T) {
	env := validEnv()
	delete(env, "STORAGE_ACCOUNT_KEY")
	setEnv(t, env)
	_, err := config.LoadFromEnv()
	assert.ErrorContains(t, err, "STORAGE_ACCOUNT_KEY")
}

func TestLoadFromEnv_MissingContainerName_ReturnsError(t *testing.T) {
	env := validEnv()
	delete(env, "CONTAINER_NAME")
	setEnv(t, env)
	_, err := config.LoadFromEnv()
	assert.ErrorContains(t, err, "CONTAINER_NAME")
}

func TestLoadFromEnv_MissingNodeName_ReturnsError(t *testing.T) {
	env := validEnv()
	delete(env, "NODE_NAME")
	setEnv(t, env)
	_, err := config.LoadFromEnv()
	assert.ErrorContains(t, err, "NODE_NAME")
}

// --- Optional fields: defaults ---

func TestLoadFromEnv_MissingMountPath_DefaultsToStandardPath(t *testing.T) {
	env := validEnv()
	delete(env, "MOUNT_PATH")
	setEnv(t, env)
	cfg, err := config.LoadFromEnv()
	require.NoError(t, err)
	assert.Equal(t, "/mnt/azure-models", cfg.MountPath)
}

func TestLoadFromEnv_MissingPVCName_DefaultsToEdgeBlobPvc(t *testing.T) {
	env := validEnv()
	delete(env, "PVC_NAME")
	setEnv(t, env)
	cfg, err := config.LoadFromEnv()
	require.NoError(t, err)
	assert.Equal(t, "edge-blob-pvc", cfg.PVCName)
}

func TestLoadFromEnv_MissingPVCNamespace_DefaultsToProduction(t *testing.T) {
	env := validEnv()
	delete(env, "PVC_NAMESPACE")
	setEnv(t, env)
	cfg, err := config.LoadFromEnv()
	require.NoError(t, err)
	assert.Equal(t, "production", cfg.PVCNamespace)
}

func TestLoadFromEnv_MissingPVStorageSize_DefaultsTo100Gi(t *testing.T) {
	env := validEnv()
	delete(env, "PV_STORAGE_SIZE")
	setEnv(t, env)
	cfg, err := config.LoadFromEnv()
	require.NoError(t, err)
	assert.Equal(t, "100Gi", cfg.PVStorageSize)
}

func TestLoadFromEnv_MissingHealthPort_DefaultsTo8080(t *testing.T) {
	env := validEnv()
	delete(env, "HEALTH_PORT")
	setEnv(t, env)
	cfg, err := config.LoadFromEnv()
	require.NoError(t, err)
	assert.Equal(t, 8080, cfg.HealthPort)
}

func TestLoadFromEnv_CustomHealthPort_ParsedCorrectly(t *testing.T) {
	env := validEnv()
	env["HEALTH_PORT"] = "9090"
	setEnv(t, env)
	cfg, err := config.LoadFromEnv()
	require.NoError(t, err)
	assert.Equal(t, 9090, cfg.HealthPort)
}

func TestLoadFromEnv_InvalidHealthPort_ReturnsError(t *testing.T) {
	env := validEnv()
	env["HEALTH_PORT"] = "not-a-number"
	setEnv(t, env)
	_, err := config.LoadFromEnv()
	assert.Error(t, err)
}

// --- Validate ---

func TestValidate_AllFieldsValid_NoError(t *testing.T) {
	cfg := &config.Config{
		StorageAccountName: "account",
		StorageAccountKey:  "key",
		ContainerName:      "container",
		MountPath:          "/mnt/azure-models",
		NodeName:           "node-1",
		PVCName:            "edge-blob-pvc",
		PVCNamespace:       "production",
		PVStorageSize:      "100Gi",
		HealthPort:         8080,
	}
	assert.NoError(t, cfg.Validate())
}

func TestValidate_EmptyStorageAccountName_ReturnsError(t *testing.T) {
	cfg := &config.Config{
		StorageAccountKey: "key", ContainerName: "c", MountPath: "/mnt/x",
		NodeName: "n", PVCName: "p", PVCNamespace: "ns", PVStorageSize: "100Gi", HealthPort: 8080,
	}
	assert.ErrorContains(t, cfg.Validate(), "StorageAccountName")
}

func TestValidate_EmptyStorageAccountKey_ReturnsError(t *testing.T) {
	cfg := &config.Config{
		StorageAccountName: "acc", ContainerName: "c", MountPath: "/mnt/x",
		NodeName: "n", PVCName: "p", PVCNamespace: "ns", PVStorageSize: "100Gi", HealthPort: 8080,
	}
	assert.ErrorContains(t, cfg.Validate(), "StorageAccountKey")
}

func TestValidate_EmptyContainerName_ReturnsError(t *testing.T) {
	cfg := &config.Config{
		StorageAccountName: "acc", StorageAccountKey: "key", MountPath: "/mnt/x",
		NodeName: "n", PVCName: "p", PVCNamespace: "ns", PVStorageSize: "100Gi", HealthPort: 8080,
	}
	assert.ErrorContains(t, cfg.Validate(), "ContainerName")
}

func TestValidate_RelativeMountPath_ReturnsError(t *testing.T) {
	cfg := &config.Config{
		StorageAccountName: "acc", StorageAccountKey: "key", ContainerName: "c",
		MountPath: "relative/path", NodeName: "n", PVCName: "p",
		PVCNamespace: "ns", PVStorageSize: "100Gi", HealthPort: 8080,
	}
	assert.ErrorContains(t, cfg.Validate(), "MountPath")
}

func TestValidate_EmptyNodeName_ReturnsError(t *testing.T) {
	cfg := &config.Config{
		StorageAccountName: "acc", StorageAccountKey: "key", ContainerName: "c",
		MountPath: "/mnt/x", PVCName: "p", PVCNamespace: "ns",
		PVStorageSize: "100Gi", HealthPort: 8080,
	}
	assert.ErrorContains(t, cfg.Validate(), "NodeName")
}

func TestValidate_ZeroHealthPort_ReturnsError(t *testing.T) {
	cfg := &config.Config{
		StorageAccountName: "acc", StorageAccountKey: "key", ContainerName: "c",
		MountPath: "/mnt/x", NodeName: "n", PVCName: "p",
		PVCNamespace: "ns", PVStorageSize: "100Gi", HealthPort: 0,
	}
	assert.ErrorContains(t, cfg.Validate(), "HealthPort")
}
