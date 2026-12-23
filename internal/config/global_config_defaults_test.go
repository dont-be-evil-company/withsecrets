package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadGlobalConfigParsesDefaultsProvidersRegions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	cfgDir := filepath.Join(home, ".config", "withsecrets")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	content := []byte(`
cache:
  enabled: true
  ttl: 1d
defaults:
  providers:
    gcp:
      regions:
        - us-central1
        - europe-west1
    aws:
      regions:
        - eu-central-1
`)
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), content, 0644); err != nil {
		t.Fatalf("write global config: %v", err)
	}

	gc, err := LoadGlobalConfig()
	if err != nil {
		t.Fatalf("LoadGlobalConfig() error: %v", err)
	}
	if gc.Defaults == nil || gc.Defaults.Providers == nil {
		t.Fatalf("expected defaults.providers to be parsed")
	}
	gcp := gc.Defaults.Providers["gcp"]
	if len(gcp.Regions) != 2 || gcp.Regions[0] != "us-central1" || gcp.Regions[1] != "europe-west1" {
		t.Fatalf("unexpected gcp regions: %#v", gcp.Regions)
	}
	aws := gc.Defaults.Providers["aws"]
	if len(aws.Regions) != 1 || aws.Regions[0] != "eu-central-1" {
		t.Fatalf("unexpected aws regions: %#v", aws.Regions)
	}
}

func TestSaveGlobalConfigPersistsDefaultsProvidersRegions(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	gc := &GlobalConfig{
		Defaults: &DefaultsConfig{
			Providers: map[string]ProviderDefaults{
				"gcp": {Regions: []string{"us-central1", "europe-west1"}},
			},
		},
	}
	if err := SaveGlobalConfig(gc); err != nil {
		t.Fatalf("SaveGlobalConfig() error: %v", err)
	}

	loaded, err := LoadGlobalConfig()
	if err != nil {
		t.Fatalf("LoadGlobalConfig() error: %v", err)
	}
	if loaded.Defaults == nil || loaded.Defaults.Providers == nil {
		t.Fatalf("expected defaults.providers after save+load")
	}
	regions := loaded.Defaults.Providers["gcp"].Regions
	if len(regions) != 2 || regions[0] != "us-central1" || regions[1] != "europe-west1" {
		t.Fatalf("unexpected loaded regions: %#v", regions)
	}
}

func TestLoadGlobalConfigParsesThrottleAndBackoff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	cfgDir := filepath.Join(home, ".config", "withsecrets")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	content := []byte(`
defaults:
  providers:
    gcp:
      regions:
        - europe-west3
      throttle:
        enabled: true
        maxRequestsPerSecond: 10
      backoff:
        enabled: true
        maxRetries: 5
        minDelay: 1s
        maxDelay: 30s
`)
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), content, 0644); err != nil {
		t.Fatalf("write global config: %v", err)
	}

	gc, err := LoadGlobalConfig()
	if err != nil {
		t.Fatalf("LoadGlobalConfig() error: %v", err)
	}
	gcp := gc.Defaults.Providers["gcp"]
	if gcp.Throttle == nil || !gcp.Throttle.Enabled || gcp.Throttle.MaxRequestsPerSecond != 10 {
		t.Fatalf("unexpected gcp throttle: %#v", gcp.Throttle)
	}
	if gcp.Backoff == nil || !gcp.Backoff.Enabled || gcp.Backoff.MaxRetries != 5 {
		t.Fatalf("unexpected gcp backoff: %#v", gcp.Backoff)
	}
	if gcp.Backoff.MinDelay.Duration() != time.Second {
		t.Fatalf("unexpected minDelay: %s", gcp.Backoff.MinDelay.Duration())
	}
	if gcp.Backoff.MaxDelay.Duration() != 30*time.Second {
		t.Fatalf("unexpected maxDelay: %s", gcp.Backoff.MaxDelay.Duration())
	}
}

func TestLoadGlobalConfigAppliesThrottleAndBackoffDefaultsWhenEnabled(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	cfgDir := filepath.Join(home, ".config", "withsecrets")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	content := []byte(`
defaults:
  providers:
    aws:
      throttle:
        enabled: true
      backoff:
        enabled: true
`)
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), content, 0644); err != nil {
		t.Fatalf("write global config: %v", err)
	}

	gc, err := LoadGlobalConfig()
	if err != nil {
		t.Fatalf("LoadGlobalConfig() error: %v", err)
	}
	aws := gc.Defaults.Providers["aws"]
	if aws.Throttle == nil || aws.Throttle.MaxRequestsPerSecond != 10 {
		t.Fatalf("expected default maxRequestsPerSecond, got %#v", aws.Throttle)
	}
	if aws.Backoff == nil || aws.Backoff.MaxRetries != 5 {
		t.Fatalf("expected default maxRetries, got %#v", aws.Backoff)
	}
	if aws.Backoff.MinDelay.Duration() != time.Second || aws.Backoff.MaxDelay.Duration() != 30*time.Second {
		t.Fatalf("expected default backoff delays, got %#v", aws.Backoff)
	}
}

func TestLoadGlobalConfigLeavesThrottleAndBackoffOffByDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	gc, err := LoadGlobalConfig()
	if err != nil {
		t.Fatalf("LoadGlobalConfig() error: %v", err)
	}
	if gc.ProviderThrottle("gcp").Enabled {
		t.Fatalf("expected throttle to be off by default")
	}
	if gc.ProviderBackoff("gcp").Enabled {
		t.Fatalf("expected backoff to be off by default")
	}
}

func TestLoadGlobalConfigRejectsInvalidBackoffDelays(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	cfgDir := filepath.Join(home, ".config", "withsecrets")
	if err := os.MkdirAll(cfgDir, 0755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	content := []byte(`
defaults:
  providers:
    gcp:
      backoff:
        enabled: true
        minDelay: 30s
        maxDelay: 1s
`)
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), content, 0644); err != nil {
		t.Fatalf("write global config: %v", err)
	}

	if _, err := LoadGlobalConfig(); err == nil {
		t.Fatalf("expected invalid backoff delays to fail")
	}
}

func TestSaveGlobalConfigPersistsThrottleAndBackoff(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)

	gc := &GlobalConfig{
		Defaults: &DefaultsConfig{
			Providers: map[string]ProviderDefaults{
				"gcp": {
					Regions: []string{"europe-west3"},
					Throttle: &ThrottleConfig{
						Enabled:              true,
						MaxRequestsPerSecond: 10,
					},
					Backoff: &BackoffConfig{
						Enabled:    true,
						MaxRetries: 5,
						MinDelay:   ConfigDuration(time.Second),
						MaxDelay:   ConfigDuration(30 * time.Second),
					},
				},
			},
		},
	}
	if err := SaveGlobalConfig(gc); err != nil {
		t.Fatalf("SaveGlobalConfig() error: %v", err)
	}

	loaded, err := LoadGlobalConfig()
	if err != nil {
		t.Fatalf("LoadGlobalConfig() error: %v", err)
	}
	gcp := loaded.Defaults.Providers["gcp"]
	if gcp.Throttle == nil || !gcp.Throttle.Enabled || gcp.Throttle.MaxRequestsPerSecond != 10 {
		t.Fatalf("unexpected loaded throttle: %#v", gcp.Throttle)
	}
	if gcp.Backoff == nil || !gcp.Backoff.Enabled || gcp.Backoff.MaxRetries != 5 {
		t.Fatalf("unexpected loaded backoff: %#v", gcp.Backoff)
	}
	if gcp.Backoff.MinDelay.Duration() != time.Second || gcp.Backoff.MaxDelay.Duration() != 30*time.Second {
		t.Fatalf("unexpected loaded backoff delays: %#v", gcp.Backoff)
	}
}
