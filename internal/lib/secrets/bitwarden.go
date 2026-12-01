package secrets

import (
	"context"
	"fmt"

	sdk "github.com/bitwarden/sdk-go/v2"
)

// BitwardenManager handles Bitwarden Secrets Manager operations.
type BitwardenManager struct {
	client sdk.BitwardenClientInterface
	ctx    context.Context
}

// NewBitwardenManager creates a Bitwarden Secrets Manager client.
// projectID is unused. Authentication uses the same access token, config, and
// state file as the bws CLI (BWS_ACCESS_TOKEN and ~/.config/bws).
func NewBitwardenManager(ctx context.Context, projectID string) (*BitwardenManager, error) {
	creds, err := loadBWSCredentials()
	if err != nil {
		return nil, err
	}

	client, err := sdk.NewBitwardenClient(creds.apiURL, creds.identityURL)
	if err != nil {
		return nil, fmt.Errorf("failed to create Bitwarden client: %w", err)
	}

	if err := client.AccessTokenLogin(creds.accessToken, creds.stateFile); err != nil {
		client.Close()
		return nil, fmt.Errorf("failed to authenticate with Bitwarden: %w", err)
	}

	return &BitwardenManager{
		client: client,
		ctx:    ctx,
	}, nil
}

// GetSecret retrieves a single secret from Bitwarden by its ID.
// projectID is ignored because Bitwarden secrets are addressed by ID.
func (b *BitwardenManager) GetSecret(projectID, secretID string) (string, error) {
	secret, err := b.client.Secrets().Get(secretID)
	if err != nil {
		return "", fmt.Errorf("failed to get Bitwarden secret '%s': %w", secretID, err)
	}
	return secret.Value, nil
}

// GetSecrets retrieves multiple secrets from Bitwarden by their IDs.
// projectID is ignored because Bitwarden secrets are addressed by ID.
func (b *BitwardenManager) GetSecrets(projectID string, secretIDs []string) (map[string]string, error) {
	secrets := make(map[string]string)

	for _, id := range secretIDs {
		value, err := b.GetSecret(projectID, id)
		if err != nil {
			return nil, err
		}
		secrets[id] = value
	}

	return secrets, nil
}

// GetSecretsByPath is currently not supported for Bitwarden.
// Bitwarden does not organize secrets by hierarchical paths, so we return
// an error to indicate that path-based mappings are not available.
func (b *BitwardenManager) GetSecretsByPath(projectID, secretPath string) (map[string]string, error) {
	return nil, fmt.Errorf("Bitwarden provider does not support 'secret-path' mappings")
}

// Close closes the Bitwarden client and releases native resources.
func (b *BitwardenManager) Close() error {
	if b.client != nil {
		b.client.Close()
	}
	return nil
}
