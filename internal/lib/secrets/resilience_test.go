package secrets

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"google.golang.org/api/iterator"
)

func TestCallProviderDefaultOffDoesNotThrottleOrRetry(t *testing.T) {
	resetResilience()
	t.Cleanup(resetResilience)

	var sleeps []time.Duration
	runtimeMu.Lock()
	runtime.sleep = func(_ context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		return nil
	}
	runtime.loadConfig = func() (*config.GlobalConfig, error) {
		return config.DefaultGlobalConfig(), nil
	}
	runtimeMu.Unlock()

	calls := 0
	_, err := callProvider(context.Background(), "gcp", func() (string, error) {
		calls++
		return "", errors.New("rate limit exceeded")
	})
	if err == nil {
		t.Fatalf("expected error")
	}
	if calls != 1 {
		t.Fatalf("expected a single attempt when backoff is off, got %d", calls)
	}
	if len(sleeps) != 0 {
		t.Fatalf("expected no sleeps when features are off, got %#v", sleeps)
	}
}

func TestCallProviderThrottleSpacesRequests(t *testing.T) {
	resetResilience()
	t.Cleanup(resetResilience)

	now := time.Unix(0, 0)
	var mu sync.Mutex
	var sleeps []time.Duration

	runtimeMu.Lock()
	runtime.now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	runtime.sleep = func(_ context.Context, d time.Duration) error {
		mu.Lock()
		defer mu.Unlock()
		sleeps = append(sleeps, d)
		now = now.Add(d)
		return nil
	}
	runtime.loadConfig = func() (*config.GlobalConfig, error) {
		return &config.GlobalConfig{
			Defaults: &config.DefaultsConfig{
				Providers: map[string]config.ProviderDefaults{
					"gcp": {
						Throttle: &config.ThrottleConfig{
							Enabled:              true,
							MaxRequestsPerSecond: 10,
						},
					},
				},
			},
		}, nil
	}
	runtimeMu.Unlock()

	for i := 0; i < 3; i++ {
		if _, err := callProvider(context.Background(), "gcp", func() (string, error) {
			return "ok", nil
		}); err != nil {
			t.Fatalf("callProvider() error: %v", err)
		}
	}

	if len(sleeps) != 2 {
		t.Fatalf("expected two throttle waits, got %#v", sleeps)
	}
	for _, d := range sleeps {
		if d < 90*time.Millisecond || d > 110*time.Millisecond {
			t.Fatalf("expected ~100ms throttle wait, got %s", d)
		}
	}
}

func TestCallProviderBackoffRetriesThenSucceeds(t *testing.T) {
	resetResilience()
	t.Cleanup(resetResilience)

	var sleeps []time.Duration
	runtimeMu.Lock()
	runtime.randFloat = func() float64 { return 0 }
	runtime.sleep = func(_ context.Context, d time.Duration) error {
		sleeps = append(sleeps, d)
		return nil
	}
	runtime.loadConfig = func() (*config.GlobalConfig, error) {
		return &config.GlobalConfig{
			Defaults: &config.DefaultsConfig{
				Providers: map[string]config.ProviderDefaults{
					"gcp": {
						Backoff: &config.BackoffConfig{
							Enabled:    true,
							MaxRetries: 5,
							MinDelay:   config.ConfigDuration(time.Second),
							MaxDelay:   config.ConfigDuration(30 * time.Second),
						},
					},
				},
			},
		}, nil
	}
	runtimeMu.Unlock()

	calls := 0
	got, err := callProvider(context.Background(), "gcp", func() (string, error) {
		calls++
		if calls < 3 {
			return "", errors.New("service unavailable")
		}
		return "ok", nil
	})
	if err != nil {
		t.Fatalf("callProvider() error: %v", err)
	}
	if got != "ok" {
		t.Fatalf("unexpected value: %q", got)
	}
	if calls != 3 {
		t.Fatalf("expected 3 attempts, got %d", calls)
	}
	if len(sleeps) != 2 {
		t.Fatalf("expected two backoff sleeps, got %#v", sleeps)
	}
}

func TestCallProviderBackoffDoesNotRetryPermanentErrors(t *testing.T) {
	resetResilience()
	t.Cleanup(resetResilience)

	runtimeMu.Lock()
	runtime.sleep = func(_ context.Context, d time.Duration) error {
		t.Fatalf("did not expect backoff sleep for permanent error")
		return nil
	}
	runtime.loadConfig = func() (*config.GlobalConfig, error) {
		return &config.GlobalConfig{
			Defaults: &config.DefaultsConfig{
				Providers: map[string]config.ProviderDefaults{
					"gcp": {
						Backoff: &config.BackoffConfig{
							Enabled:    true,
							MaxRetries: 5,
							MinDelay:   config.ConfigDuration(time.Second),
							MaxDelay:   config.ConfigDuration(30 * time.Second),
						},
					},
				},
			},
		}, nil
	}
	runtimeMu.Unlock()

	calls := 0
	_, err := callProvider(context.Background(), "gcp", func() (string, error) {
		calls++
		return "", errors.New("secret not found")
	})
	if err == nil {
		t.Fatalf("expected permanent error")
	}
	if calls != 1 {
		t.Fatalf("expected no retries for permanent error, got %d calls", calls)
	}

	calls = 0
	_, err = callProvider(context.Background(), "gcp", func() (string, error) {
		calls++
		return "", iterator.Done
	})
	if !errors.Is(err, iterator.Done) {
		t.Fatalf("expected iterator.Done, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected iterator.Done not to be retried, got %d calls", calls)
	}
}

func TestCallProviderBackoffExhaustsRetries(t *testing.T) {
	resetResilience()
	t.Cleanup(resetResilience)

	runtimeMu.Lock()
	runtime.randFloat = func() float64 { return 0 }
	runtime.sleep = func(_ context.Context, _ time.Duration) error { return nil }
	runtime.loadConfig = func() (*config.GlobalConfig, error) {
		return &config.GlobalConfig{
			Defaults: &config.DefaultsConfig{
				Providers: map[string]config.ProviderDefaults{
					"aws": {
						Backoff: &config.BackoffConfig{
							Enabled:    true,
							MaxRetries: 2,
							MinDelay:   config.ConfigDuration(time.Second),
							MaxDelay:   config.ConfigDuration(30 * time.Second),
						},
					},
				},
			},
		}, nil
	}
	runtimeMu.Unlock()

	calls := 0
	_, err := callProvider(context.Background(), "aws", func() (string, error) {
		calls++
		return "", errors.New("too many requests")
	})
	if err == nil {
		t.Fatalf("expected retries to be exhausted")
	}
	if calls != 3 {
		t.Fatalf("expected 1 attempt + 2 retries, got %d", calls)
	}
}

func TestCallProviderLoadsPolicyFromGlobalConfig(t *testing.T) {
	resetResilience()
	t.Cleanup(resetResilience)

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
        maxRetries: 1
        minDelay: 1s
        maxDelay: 1s
`)
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), content, 0644); err != nil {
		t.Fatalf("write global config: %v", err)
	}

	runtimeMu.Lock()
	runtime.sleep = func(_ context.Context, _ time.Duration) error { return nil }
	runtimeMu.Unlock()

	calls := 0
	_, err := callProvider(context.Background(), "gcp", func() (string, error) {
		calls++
		return "", errors.New("service unavailable")
	})
	if err == nil {
		t.Fatalf("expected error after retries")
	}
	if calls != 2 {
		t.Fatalf("expected config maxRetries=1 to allow 2 attempts, got %d", calls)
	}
}
