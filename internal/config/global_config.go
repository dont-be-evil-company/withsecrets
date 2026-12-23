package config

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/cache"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/log"
	"gopkg.in/yaml.v3"
)

const (
	defaultThrottleMaxRequestsPerSecond = 10
	defaultBackoffMaxRetries            = 5
	defaultBackoffMinDelay              = time.Second
	defaultBackoffMaxDelay              = 30 * time.Second
)

// GlobalConfig represents the global ws configuration
type GlobalConfig struct {
	Cache    cache.CacheConfig `yaml:"cache"`
	Defaults *DefaultsConfig   `yaml:"defaults,omitempty"`
}

type DefaultsConfig struct {
	Providers map[string]ProviderDefaults `yaml:"providers,omitempty"`
}

type ProviderDefaults struct {
	Regions  []string        `yaml:"regions,omitempty"`
	Throttle *ThrottleConfig `yaml:"throttle,omitempty"`
	Backoff  *BackoffConfig  `yaml:"backoff,omitempty"`
}

// ThrottleConfig limits provider request rate when enabled.
type ThrottleConfig struct {
	Enabled              bool `yaml:"enabled"`
	MaxRequestsPerSecond int  `yaml:"maxRequestsPerSecond,omitempty"`
}

// BackoffConfig retries transient provider failures when enabled.
type BackoffConfig struct {
	Enabled    bool           `yaml:"enabled"`
	MaxRetries int            `yaml:"maxRetries"`
	MinDelay   ConfigDuration `yaml:"minDelay,omitempty"`
	MaxDelay   ConfigDuration `yaml:"maxDelay,omitempty"`

	maxRetriesSet bool
}

// ConfigDuration is a YAML duration that accepts the same strings as cache TTL.
type ConfigDuration time.Duration

func (d ConfigDuration) Duration() time.Duration {
	return time.Duration(d)
}

func (d *ConfigDuration) UnmarshalYAML(value *yaml.Node) error {
	var raw interface{}
	if err := value.Decode(&raw); err != nil {
		return err
	}
	duration, _, err := cache.ParseDuration(raw)
	if err != nil {
		return err
	}
	*d = ConfigDuration(duration)
	return nil
}

func (d ConfigDuration) MarshalYAML() (interface{}, error) {
	if d == 0 {
		return nil, nil
	}
	return time.Duration(d).String(), nil
}

func (b *BackoffConfig) UnmarshalYAML(value *yaml.Node) error {
	type rawBackoff struct {
		Enabled    bool            `yaml:"enabled"`
		MaxRetries *int            `yaml:"maxRetries"`
		MinDelay   *ConfigDuration `yaml:"minDelay"`
		MaxDelay   *ConfigDuration `yaml:"maxDelay"`
	}

	var raw rawBackoff
	if err := value.Decode(&raw); err != nil {
		return err
	}

	b.Enabled = raw.Enabled
	if raw.MaxRetries != nil {
		b.MaxRetries = *raw.MaxRetries
		b.maxRetriesSet = true
	}
	if raw.MinDelay != nil {
		b.MinDelay = *raw.MinDelay
	}
	if raw.MaxDelay != nil {
		b.MaxDelay = *raw.MaxDelay
	}
	return nil
}

func (b BackoffConfig) MarshalYAML() (interface{}, error) {
	out := map[string]interface{}{
		"enabled": b.Enabled,
	}
	if b.Enabled || b.maxRetriesSet || b.MaxRetries != 0 {
		out["maxRetries"] = b.MaxRetries
	}
	if b.MinDelay != 0 {
		out["minDelay"] = b.MinDelay.Duration().String()
	}
	if b.MaxDelay != 0 {
		out["maxDelay"] = b.MaxDelay.Duration().String()
	}
	return out, nil
}

// UnmarshalYAML implements custom YAML unmarshaling for GlobalConfig
func (g *GlobalConfig) UnmarshalYAML(value *yaml.Node) error {
	// First, try to decode as a normal struct
	type rawGlobalConfig struct {
		Cache    interface{}     `yaml:"cache"`
		Defaults *DefaultsConfig `yaml:"defaults"`
	}

	var raw rawGlobalConfig
	if err := value.Decode(&raw); err != nil {
		return err
	}

	// Parse cache configuration
	if raw.Cache != nil {
		// Handle different cache formats
		switch cacheValue := raw.Cache.(type) {
		case map[string]interface{}:
			// Handle {enabled: true, ttl: "1d"} format
			if enabled, ok := cacheValue["enabled"].(bool); ok {
				g.Cache.Enabled = enabled
			}
			if ttlValue, ok := cacheValue["ttl"]; ok {
				duration, _, err := cache.ParseDuration(ttlValue)
				if err != nil {
					return fmt.Errorf("failed to parse cache TTL: %w", err)
				}
				g.Cache.TTL = duration
			}
		default:
			// Handle scalar values like "true", "1d", etc.
			duration, enabled, err := cache.ParseDuration(cacheValue)
			if err != nil {
				return fmt.Errorf("failed to parse cache configuration: %w", err)
			}
			g.Cache.Enabled = enabled
			g.Cache.TTL = duration
		}
	}

	if err := normalizeProviderDefaults(raw.Defaults); err != nil {
		return err
	}
	g.Defaults = raw.Defaults

	return nil
}

func normalizeProviderDefaults(defaults *DefaultsConfig) error {
	if defaults == nil || defaults.Providers == nil {
		return nil
	}
	for name, pd := range defaults.Providers {
		if err := normalizeProviderDefault(&pd); err != nil {
			return fmt.Errorf("defaults.providers.%s: %w", name, err)
		}
		defaults.Providers[name] = pd
	}
	return nil
}

func normalizeProviderDefault(pd *ProviderDefaults) error {
	if pd.Throttle != nil && pd.Throttle.Enabled {
		if pd.Throttle.MaxRequestsPerSecond == 0 {
			pd.Throttle.MaxRequestsPerSecond = defaultThrottleMaxRequestsPerSecond
		}
		if pd.Throttle.MaxRequestsPerSecond <= 0 {
			return fmt.Errorf("throttle.maxRequestsPerSecond must be greater than 0")
		}
	}

	if pd.Backoff != nil && pd.Backoff.Enabled {
		if !pd.Backoff.maxRetriesSet {
			pd.Backoff.MaxRetries = defaultBackoffMaxRetries
			pd.Backoff.maxRetriesSet = true
		}
		if pd.Backoff.MinDelay == 0 {
			pd.Backoff.MinDelay = ConfigDuration(defaultBackoffMinDelay)
		}
		if pd.Backoff.MaxDelay == 0 {
			pd.Backoff.MaxDelay = ConfigDuration(defaultBackoffMaxDelay)
		}
		if pd.Backoff.MaxRetries < 0 {
			return fmt.Errorf("backoff.maxRetries must be greater than or equal to 0")
		}
		if pd.Backoff.MinDelay.Duration() <= 0 {
			return fmt.Errorf("backoff.minDelay must be greater than 0")
		}
		if pd.Backoff.MaxDelay.Duration() <= 0 {
			return fmt.Errorf("backoff.maxDelay must be greater than 0")
		}
		if pd.Backoff.MinDelay.Duration() > pd.Backoff.MaxDelay.Duration() {
			return fmt.Errorf("backoff.minDelay must be less than or equal to backoff.maxDelay")
		}
	}

	return nil
}

// DefaultGlobalConfig returns the default global configuration
func DefaultGlobalConfig() *GlobalConfig {
	return &GlobalConfig{
		Cache: cache.CacheConfig{
			Enabled: false,          // Default to disabled for security
			TTL:     12 * time.Hour, // Default 12 hours when enabled
		},
	}
}

// LoadGlobalConfig loads the global configuration from .config/withsecrets/config.yaml
func LoadGlobalConfig() (*GlobalConfig, error) {
	logger := log.NewLogger()

	// Get user home directory
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return nil, fmt.Errorf("failed to get user home directory: %w", err)
	}

	configPath := filepath.Join(GlobalConfigDir(homeDir), "config.yaml")
	logger.Debug("Loading global configuration", "path", configPath)

	if _, err := os.Stat(configPath); os.IsNotExist(err) {
		logger.Debug("Global configuration file not found, using defaults")
		return DefaultGlobalConfig(), nil
	}

	// Read file
	data, err := os.ReadFile(configPath)
	if err != nil {
		logger.Debug("Failed to read global configuration file", "path", configPath, "error", err)
		return nil, fmt.Errorf("failed to read global configuration file: %w", err)
	}

	// Parse YAML
	var config GlobalConfig
	if err := yaml.Unmarshal(data, &config); err != nil {
		logger.Debug("Failed to parse global configuration YAML", "error", err)
		return nil, fmt.Errorf("failed to parse global configuration: %w", err)
	}

	// Validate and set defaults
	if config.Cache.TTL == 0 {
		config.Cache.TTL = 12 * time.Hour
	}

	logger.Debug("Global configuration loaded successfully", "cache_enabled", config.Cache.Enabled, "cache_ttl", config.Cache.TTL)
	return &config, nil
}

// SaveGlobalConfig saves the global configuration to .config/withsecrets/config.yaml
func SaveGlobalConfig(config *GlobalConfig) error {
	logger := log.NewLogger()

	// Get user home directory
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("failed to get user home directory: %w", err)
	}

	configDir := GlobalConfigDir(homeDir)
	configPath := filepath.Join(configDir, "config.yaml")

	// Create config directory if it doesn't exist
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return fmt.Errorf("failed to create config directory: %w", err)
	}

	// Marshal to YAML
	data, err := yaml.Marshal(config)
	if err != nil {
		return fmt.Errorf("failed to marshal global configuration: %w", err)
	}

	// Write file
	if err := os.WriteFile(configPath, data, 0644); err != nil {
		logger.Debug("Failed to write global configuration file", "path", configPath, "error", err)
		return fmt.Errorf("failed to write global configuration file: %w", err)
	}

	logger.Debug("Global configuration saved successfully", "path", configPath)
	return nil
}

// GetCacheDir returns the cache directory path
func GetCacheDir() (string, error) {
	homeDir, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("failed to get user home directory: %w", err)
	}

	cacheDir := CacheDir(homeDir)

	if err := os.MkdirAll(cacheDir, 0755); err != nil {
		return "", fmt.Errorf("failed to create cache directory: %w", err)
	}

	return cacheDir, nil
}

// ProviderThrottle returns the throttle settings for a provider, or a disabled config.
func (g *GlobalConfig) ProviderThrottle(provider string) ThrottleConfig {
	if g == nil || g.Defaults == nil || g.Defaults.Providers == nil {
		return ThrottleConfig{}
	}
	pd, ok := g.Defaults.Providers[provider]
	if !ok || pd.Throttle == nil {
		return ThrottleConfig{}
	}
	return *pd.Throttle
}

// ProviderBackoff returns the backoff settings for a provider, or a disabled config.
func (g *GlobalConfig) ProviderBackoff(provider string) BackoffConfig {
	if g == nil || g.Defaults == nil || g.Defaults.Providers == nil {
		return BackoffConfig{}
	}
	pd, ok := g.Defaults.Providers[provider]
	if !ok || pd.Backoff == nil {
		return BackoffConfig{}
	}
	return *pd.Backoff
}
