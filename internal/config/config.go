package config

import "fmt"

// Config holds all runtime configuration for the mounter. Values are sourced
// from environment variables — see LoadFromEnv.
type Config struct {
	StorageAccountName string
	StorageAccountKey  string
	ContainerName      string
	MountPath          string
	PVCName            string
	PVCNamespace       string
	PVStorageSize      string
	NodeName           string
	ReconcileInterval  string
	HealthPort         int
}

// LoadFromEnv reads config from environment variables and returns a validated Config.
// Required vars: STORAGE_ACCOUNT_NAME, STORAGE_ACCOUNT_KEY, CONTAINER_NAME, NODE_NAME.
// Optional vars use defaults listed in solution.md.
func LoadFromEnv() (*Config, error) {
	return nil, fmt.Errorf("not implemented")
}

// Validate checks that all required fields are non-empty and semantically valid.
func (c *Config) Validate() error {
	return fmt.Errorf("not implemented")
}
