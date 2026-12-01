package secrets

import (
	"context"
	"strings"
	"testing"
)

func TestNewBitwardenManager_MissingToken(t *testing.T) {
	isolateBWSEnv(t)

	manager, err := NewBitwardenManager(context.Background(), "")
	if err == nil {
		if manager != nil {
			_ = manager.Close()
		}
		t.Fatal("expected error when BWS_ACCESS_TOKEN is missing")
	}
	if !strings.Contains(err.Error(), "BWS_ACCESS_TOKEN") {
		t.Fatalf("error = %v, want a message naming BWS_ACCESS_TOKEN", err)
	}
}

func TestNewBitwardenManager_RejectsOldTokenEnvBeforeSDK(t *testing.T) {
	isolateBWSEnv(t)
	t.Setenv("BITWARDEN_ACCESS_TOKEN", sampleBWSToken)
	t.Setenv("ACCESS_TOKEN", sampleBWSToken)
	t.Setenv("BITWARDEN_ORGANIZATION_ID", "org")
	t.Setenv("BWS_ACCESS_TOKEN", "not-a-bws-token")

	_, err := NewBitwardenManager(context.Background(), "org")
	if err == nil {
		t.Fatal("expected a token error")
	}
	if strings.Contains(err.Error(), "failed to create Bitwarden client") || strings.Contains(err.Error(), "failed to authenticate") {
		t.Fatalf("malformed token reached the SDK: %v", err)
	}
	if !strings.Contains(err.Error(), "invalid BWS_ACCESS_TOKEN") {
		t.Fatalf("error = %v, want invalid BWS_ACCESS_TOKEN", err)
	}
}
