package secrets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sampleBWSToken = "0.48c78342-1635-48a6-accd-afbe01336365.C0tMmQqHnAp1h0gL8bngprlPOYutt0:B3h5D+YgLvFiQhWkIq6Bow=="
const sampleBWSTokenID = "48c78342-1635-48a6-accd-afbe01336365"

func isolateBWSEnv(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("BWS_ACCESS_TOKEN", "")
	t.Setenv("BWS_CONFIG_FILE", "")
	t.Setenv("BWS_PROFILE", "")
	t.Setenv("BWS_SERVER_URL", "")
	return home
}

func writeBWSConfig(t *testing.T, home, body string) string {
	t.Helper()
	path := filepath.Join(home, ".config", "bws", "config")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadBWSCredentials_MissingToken(t *testing.T) {
	isolateBWSEnv(t)

	_, err := loadBWSCredentials()
	if err == nil || !strings.Contains(err.Error(), "BWS_ACCESS_TOKEN") {
		t.Fatalf("error = %v, want a message naming BWS_ACCESS_TOKEN", err)
	}
}

func TestLoadBWSCredentials_MalformedToken(t *testing.T) {
	isolateBWSEnv(t)
	t.Setenv("BWS_ACCESS_TOKEN", "test-token")
	t.Setenv("BITWARDEN_ACCESS_TOKEN", sampleBWSToken)
	t.Setenv("ACCESS_TOKEN", sampleBWSToken)

	_, err := loadBWSCredentials()
	if err == nil || !strings.Contains(err.Error(), "invalid BWS_ACCESS_TOKEN") {
		t.Fatalf("error = %v, want an invalid token error that ignores the old env vars", err)
	}
}

func TestLoadBWSCredentials_CloudDefaults(t *testing.T) {
	home := isolateBWSEnv(t)
	t.Setenv("BWS_ACCESS_TOKEN", sampleBWSToken)

	creds, err := loadBWSCredentials()
	if err != nil {
		t.Fatalf("loadBWSCredentials: %v", err)
	}
	if creds.accessToken != sampleBWSToken {
		t.Fatalf("access token = %q", creds.accessToken)
	}
	if creds.apiURL != nil || creds.identityURL != nil {
		t.Fatalf("cloud defaults should leave URLs unset, got api=%v identity=%v", creds.apiURL, creds.identityURL)
	}
	wantState := filepath.Join(home, ".config", "bws", "state", sampleBWSTokenID)
	if creds.stateFile == nil || *creds.stateFile != wantState {
		t.Fatalf("state file = %v, want %s", creds.stateFile, wantState)
	}
	if info, err := os.Stat(filepath.Dir(wantState)); err != nil || !info.IsDir() {
		t.Fatalf("state directory was not created: %v", err)
	}
}

func TestLoadBWSCredentials_ProfileFallback(t *testing.T) {
	home := isolateBWSEnv(t)
	t.Setenv("BWS_ACCESS_TOKEN", sampleBWSToken)
	writeBWSConfig(t, home, `
[profiles.default]
server_base = "https://vault.bitwarden.eu////"
state_dir = "`+filepath.ToSlash(filepath.Join(home, "custom-state"))+`"
`)

	creds, err := loadBWSCredentials()
	if err != nil {
		t.Fatalf("loadBWSCredentials: %v", err)
	}
	if got := stringValue(creds.apiURL); got != "https://vault.bitwarden.eu/api" {
		t.Fatalf("api url = %q, want default profile server_base", got)
	}
	if got := stringValue(creds.identityURL); got != "https://vault.bitwarden.eu/identity" {
		t.Fatalf("identity url = %q, want default profile server_base", got)
	}
	wantState := filepath.Join(home, "custom-state", sampleBWSTokenID)
	if creds.stateFile == nil || *creds.stateFile != wantState {
		t.Fatalf("state file = %v, want %s", creds.stateFile, wantState)
	}
}

func TestLoadBWSCredentials_TokenIDProfileWins(t *testing.T) {
	home := isolateBWSEnv(t)
	t.Setenv("BWS_ACCESS_TOKEN", sampleBWSToken)
	writeBWSConfig(t, home, `
[profiles.default]
server_base = "https://default.example"

[profiles.48c78342-1635-48a6-accd-afbe01336365]
server_api = "https://api.example/"
server_identity = "https://identity.example/"
`)

	creds, err := loadBWSCredentials()
	if err != nil {
		t.Fatalf("loadBWSCredentials: %v", err)
	}
	if got := stringValue(creds.apiURL); got != "https://api.example" {
		t.Fatalf("api url = %q, want the token id profile", got)
	}
	if got := stringValue(creds.identityURL); got != "https://identity.example" {
		t.Fatalf("identity url = %q, want the token id profile", got)
	}
}

func TestLoadBWSCredentials_ExplicitProfile(t *testing.T) {
	home := isolateBWSEnv(t)
	t.Setenv("BWS_ACCESS_TOKEN", sampleBWSToken)
	t.Setenv("BWS_PROFILE", "eu")
	writeBWSConfig(t, home, `
[profiles.default]
server_base = "https://default.example"

[profiles.eu]
server_base = "https://vault.bitwarden.eu"
`)

	creds, err := loadBWSCredentials()
	if err != nil {
		t.Fatalf("loadBWSCredentials: %v", err)
	}
	if got := stringValue(creds.apiURL); got != "https://vault.bitwarden.eu/api" {
		t.Fatalf("api url = %q, want the eu profile", got)
	}

	t.Setenv("BWS_PROFILE", "missing")
	_, err = loadBWSCredentials()
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("error = %v, want a missing profile error", err)
	}
}

func TestLoadBWSCredentials_ServerURLOverridesProfile(t *testing.T) {
	home := isolateBWSEnv(t)
	t.Setenv("BWS_ACCESS_TOKEN", sampleBWSToken)
	t.Setenv("BWS_SERVER_URL", "https://override.example/")
	writeBWSConfig(t, home, `
[profiles.default]
server_base = "https://from-file.example"
state_opt_out = "true"
`)

	creds, err := loadBWSCredentials()
	if err != nil {
		t.Fatalf("loadBWSCredentials: %v", err)
	}
	if got := stringValue(creds.apiURL); got != "https://override.example/api" {
		t.Fatalf("api url = %q, want BWS_SERVER_URL", got)
	}
	if got := stringValue(creds.identityURL); got != "https://override.example/identity" {
		t.Fatalf("identity url = %q, want BWS_SERVER_URL", got)
	}
	wantState := filepath.Join(home, ".config", "bws", "state", sampleBWSTokenID)
	if creds.stateFile == nil || *creds.stateFile != wantState {
		t.Fatalf("state file = %v, want default state path %s", creds.stateFile, wantState)
	}

	t.Setenv("BWS_SERVER_URL", "vault.example")
	_, err = loadBWSCredentials()
	if err == nil || !strings.Contains(err.Error(), "BWS_SERVER_URL") {
		t.Fatalf("error = %v, want an invalid server URL error", err)
	}
}

func TestLoadBWSCredentials_StateOptOut(t *testing.T) {
	home := isolateBWSEnv(t)
	t.Setenv("BWS_ACCESS_TOKEN", sampleBWSToken)
	stateDir := filepath.Join(home, "opt-out-state")

	for _, optOut := range []string{`"true"`, `"1"`, `true`, `1`} {
		t.Run(optOut, func(t *testing.T) {
			writeBWSConfig(t, home, `
[profiles.default]
state_dir = "`+filepath.ToSlash(stateDir)+`"
state_opt_out = `+optOut+`
`)
			creds, err := loadBWSCredentials()
			if err != nil {
				t.Fatalf("loadBWSCredentials: %v", err)
			}
			if creds.stateFile != nil {
				t.Fatalf("state file = %s, want none when state_opt_out is set", *creds.stateFile)
			}
			if _, err := os.Stat(stateDir); !os.IsNotExist(err) {
				t.Fatalf("state directory should not be created, stat err = %v", err)
			}
		})
	}
}

func TestLoadBWSCredentials_ConfigFileEnv(t *testing.T) {
	home := isolateBWSEnv(t)
	t.Setenv("BWS_ACCESS_TOKEN", sampleBWSToken)
	path := filepath.Join(home, "alt-config")
	if err := os.WriteFile(path, []byte(`
[profiles.default]
server_base = "https://from-alt.example"
`), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	t.Setenv("BWS_CONFIG_FILE", path)

	creds, err := loadBWSCredentials()
	if err != nil {
		t.Fatalf("loadBWSCredentials: %v", err)
	}
	if got := stringValue(creds.apiURL); got != "https://from-alt.example/api" {
		t.Fatalf("api url = %q, want BWS_CONFIG_FILE", got)
	}

	t.Setenv("BWS_CONFIG_FILE", filepath.Join(home, "missing-config"))
	_, err = loadBWSCredentials()
	if err == nil || !strings.Contains(err.Error(), "does not exist") {
		t.Fatalf("error = %v, want a missing config file error", err)
	}
}

func stringValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
