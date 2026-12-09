// Package env loads withsecrets project environments without the ws CLI.
package env

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/secrets"
)

// configNames matches kulala's discovery order, including the legacy kuba.yaml name.
var configNames = []string{"ws.yaml", "withsecrets.yaml", "kuba.yaml"}

// Find walks upward from dir and returns the first withsecrets config file.
func Find(dir string) (string, error) {
	if dir == "" {
		dir = "."
	}
	current := dir
	for {
		for _, name := range configNames {
			path := filepath.Join(current, name)
			if _, err := os.Stat(path); err == nil {
				return path, nil
			}
		}
		parent := filepath.Dir(current)
		if parent == current {
			return "", fmt.Errorf("no config file found (%s)", joinNames())
		}
		current = parent
	}
}

// List returns environment names from the config file above dir.
// A missing config file returns no names and no error. A provider failure
// does not affect the list; names come from the file itself.
func List(dir string) ([]string, error) {
	path, err := Find(dir)
	if err != nil {
		return nil, nil
	}
	cfg, err := config.LoadSecretsConfig(path)
	if err != nil {
		return nil, err
	}
	names := make([]string, 0, len(cfg.Environments))
	for name := range cfg.Environments {
		if name != "" {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names, nil
}

// Show returns the flat environment variables for name, matching
// `ws show --env name --output json`. name defaults to "default".
func Show(dir, name string) (map[string]string, error) {
	path, err := Find(dir)
	if err != nil {
		return nil, err
	}
	cfg, err := config.LoadSecretsConfig(path)
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = "default"
	}
	environment, err := cfg.GetEnvironment(name)
	if err != nil {
		return nil, err
	}
	values, _, _, err := secrets.NewSecretManagerFactory().GetSecretsForEnvironmentWithCache(
		context.Background(),
		environment,
		path,
		name,
	)
	if err != nil {
		return nil, err
	}
	if values == nil {
		values = map[string]string{}
	}
	return values, nil
}

func joinNames() string {
	return "ws.yaml, withsecrets.yaml, or kuba.yaml"
}
