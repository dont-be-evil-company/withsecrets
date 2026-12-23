//go:build cgo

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

	if err := callProviderErr(ctx, "bitwarden", func() error {
		return client.AccessTokenLogin(creds.accessToken, creds.stateFile)
	}); err != nil {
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
	secret, err := callProvider(b.ctx, "bitwarden", func() (*sdk.SecretResponse, error) {
		return b.client.Secrets().Get(secretID)
	})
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

// TestBitwardenAuthorization tests Bitwarden connection and permissions.
// Login uses the same BWS_ACCESS_TOKEN, config, and state file as the bws CLI.
// projectID, when set, is the organization id passed to Secrets().List.
func TestBitwardenAuthorization(ctx context.Context, projectID string) (*AuthorizationTestResult, error) {
	result := &AuthorizationTestResult{
		Provider:  "bitwarden",
		ProjectID: projectID,
	}

	creds, err := loadBWSCredentials()
	if err != nil {
		result.Authenticated = false
		result.ErrorMessage = err.Error()
		result.CredentialsInfo = "Missing or invalid Bitwarden credentials."
		return result, nil
	}

	client, err := sdk.NewBitwardenClient(creds.apiURL, creds.identityURL)
	if err != nil {
		result.Authenticated = false
		result.ErrorMessage = fmt.Sprintf("Failed to create Bitwarden client: %v", err)
		result.CredentialsInfo = "Unable to initialize Bitwarden SDK client."
		return result, nil
	}
	defer client.Close()

	if err := callProviderErr(ctx, "bitwarden", func() error {
		return client.AccessTokenLogin(creds.accessToken, creds.stateFile)
	}); err != nil {
		result.Authenticated = false
		result.ErrorMessage = fmt.Sprintf("Failed to authenticate with Bitwarden: %v", err)
		result.CredentialsInfo = "Access token login failed."
		return result, nil
	}

	result.Authenticated = true
	result.HasPermissions = true
	result.CredentialsInfo = "Successfully authenticated with Bitwarden using BWS_ACCESS_TOKEN."

	if projectID == "" {
		return result, nil
	}

	secrets, err := callProvider(ctx, "bitwarden", func() (*sdk.SecretIdentifiersResponse, error) {
		return client.Secrets().List(projectID)
	})
	if err != nil {
		result.HasPermissions = false
		result.ErrorMessage = fmt.Sprintf("Authenticated, but could not list Bitwarden secrets: %v", err)
		return result, nil
	}

	if secrets != nil && len(secrets.Data) > 0 {
		result.ExampleSecret = secrets.Data[0].Key
		result.CredentialsInfo += fmt.Sprintf(" Example secret found: %s", secrets.Data[0].Key)
	} else {
		result.CredentialsInfo += " Successfully listed Bitwarden secrets (no secrets found)."
	}

	return result, nil
}
