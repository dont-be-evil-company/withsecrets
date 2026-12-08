//go:build !cgo

package secrets

import (
	"context"
	"fmt"
)

// BitwardenManager is the pure-Go stand-in used when cgo is disabled.
// The Bitwarden SDK links a native library, which the kulala-core release
// build excludes with CGO_ENABLED=0.
type BitwardenManager struct{}

// NewBitwardenManager reports that this binary cannot contact Bitwarden.
// Credential checks still run first so a missing token is reported as such.
func NewBitwardenManager(ctx context.Context, projectID string) (*BitwardenManager, error) {
	if _, err := loadBWSCredentials(); err != nil {
		return nil, err
	}
	return nil, fmt.Errorf("Bitwarden provider requires a cgo-enabled build")
}

func (b *BitwardenManager) GetSecret(projectID, secretID string) (string, error) {
	return "", fmt.Errorf("Bitwarden provider requires a cgo-enabled build")
}

func (b *BitwardenManager) GetSecrets(projectID string, secretIDs []string) (map[string]string, error) {
	return nil, fmt.Errorf("Bitwarden provider requires a cgo-enabled build")
}

func (b *BitwardenManager) GetSecretsByPath(projectID, secretPath string) (map[string]string, error) {
	return nil, fmt.Errorf("Bitwarden provider requires a cgo-enabled build")
}

func (b *BitwardenManager) Close() error { return nil }

// TestBitwardenAuthorization reports that this binary cannot contact Bitwarden.
func TestBitwardenAuthorization(ctx context.Context, projectID string) (*AuthorizationTestResult, error) {
	return &AuthorizationTestResult{
		Provider:        "bitwarden",
		ProjectID:       projectID,
		Authenticated:   false,
		CredentialsInfo: "Bitwarden provider requires a cgo-enabled build.",
		ErrorMessage:    "Bitwarden provider requires a cgo-enabled build",
	}, nil
}
