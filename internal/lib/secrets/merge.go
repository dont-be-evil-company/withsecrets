package secrets

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
)

// MergedVariable is one resolved variable after parent configs are overlaid.
// The closest file that defines the name wins the value, type, and description.
type MergedVariable struct {
	Value        string
	Type         string
	Description  string
	SourceFile   string
	DeclaringKey string
	ProviderKey  string
	Item         config.EnvItem
}

// MergedEnvironment is one environment name merged across config files.
type MergedEnvironment struct {
	Name             string
	Provider         string
	Project          string
	Region           string
	DefiningFile     string
	DefinedInClosest bool
	Vars             map[string]MergedVariable
}

// EnvRef is an environment as defined by the closest file that contains it.
type EnvRef struct {
	Name             string
	File             string
	DefinedInClosest bool
	Env              config.Environment
}

type loadedConfig struct {
	path string
	cfg  *config.SecretsConfig
}

// DisplaySource renders source relative to the closest config's directory.
// The closest file itself is shown by its base name.
func DisplaySource(closest, source string) string {
	if source == "" {
		return ""
	}
	if source == closest {
		return filepath.Base(source)
	}
	rel, err := filepath.Rel(filepath.Dir(closest), source)
	if err != nil {
		return source
	}
	return rel
}

// ListEnvRefs returns every environment name in files.
// files are farthest-first. Provider and project come from the closest file that defines the name.
func ListEnvRefs(files []string) ([]EnvRef, error) {
	loaded, err := loadConfigs(files)
	if err != nil {
		return nil, err
	}
	return envRefs(loaded), nil
}

// EnvironmentNames returns the sorted union of environment names.
func EnvironmentNames(files []string) ([]string, error) {
	refs, err := ListEnvRefs(files)
	if err != nil {
		return nil, err
	}
	names := make([]string, len(refs))
	for i, ref := range refs {
		names[i] = ref.Name
	}
	sort.Strings(names)
	return names, nil
}

// ContributingEnvironments returns each file's resolved environment for envName.
// Files that do not define the name are skipped. Order is farthest-first.
func ContributingEnvironments(files []string, envName string) ([]config.Environment, error) {
	if envName == "" {
		envName = "default"
	}
	loaded, err := loadConfigs(files)
	if err != nil {
		return nil, err
	}
	out := make([]config.Environment, 0, len(loaded))
	for _, file := range loaded {
		env, err := file.cfg.GetEnvironment(envName)
		if err != nil {
			continue
		}
		out = append(out, *env)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("environment '%s' not found in configuration", envName)
	}
	return out, nil
}

// LookupEnv returns the closest definition of envName.
func LookupEnv(files []string, envName string) (EnvRef, error) {
	if envName == "" {
		envName = "default"
	}
	refs, err := ListEnvRefs(files)
	if err != nil {
		return EnvRef{}, err
	}
	for _, ref := range refs {
		if ref.Name == envName {
			return ref, nil
		}
	}
	return EnvRef{}, fmt.Errorf("environment '%s' not found in configuration", envName)
}

// ResolveMergedEnvironment resolves envName in each file and overlays the results.
// files are farthest-first. A file that does not define the environment is skipped.
func ResolveMergedEnvironment(ctx context.Context, factory *SecretManagerFactory, files []string, envName string) (MergedEnvironment, error) {
	if envName == "" {
		envName = "default"
	}
	loaded, err := loadConfigs(files)
	if err != nil {
		return MergedEnvironment{}, err
	}
	return resolveLoaded(ctx, factory, loaded, envName)
}

// ResolveAllEnvironments resolves every environment name across files.
func ResolveAllEnvironments(ctx context.Context, factory *SecretManagerFactory, files []string) (map[string]MergedEnvironment, error) {
	loaded, err := loadConfigs(files)
	if err != nil {
		return nil, err
	}
	refs := envRefs(loaded)
	out := make(map[string]MergedEnvironment, len(refs))
	for _, ref := range refs {
		merged, err := resolveLoaded(ctx, factory, loaded, ref.Name)
		if err != nil {
			return nil, err
		}
		out[ref.Name] = merged
	}
	return out, nil
}

// SchemaInputs builds the structures ws schema uses for one merged environment.
// Each resolved name carries the winning type and description.
func (m MergedEnvironment) SchemaInputs() (config.Environment, config.ResolvedEnvironment) {
	env := config.Environment{
		Provider: m.Provider,
		Project:  m.Project,
		Region:   m.Region,
		Env:      make(map[string]config.EnvItem, len(m.Vars)),
	}
	values := make(map[string]string, len(m.Vars))
	declaring := make(map[string]string, len(m.Vars))
	for key, variable := range m.Vars {
		env.Env[key] = config.EnvItem{
			Type:        variable.Type,
			Description: variable.Description,
			Value:       variable.Value,
		}
		values[key] = variable.Value
		declaring[key] = key
	}
	return env, config.ResolvedEnvironment{Values: values, DeclaringKeys: declaring}
}

func loadConfigs(files []string) ([]loadedConfig, error) {
	if len(files) == 0 {
		return nil, fmt.Errorf("no config file found (%s)", config.DefaultConfigFileName)
	}
	loaded := make([]loadedConfig, 0, len(files))
	for _, path := range files {
		cfg, err := config.LoadSecretsConfig(path)
		if err != nil {
			return nil, fmt.Errorf("failed to load configuration %s: %w", path, err)
		}
		loaded = append(loaded, loadedConfig{path: path, cfg: cfg})
	}
	return loaded, nil
}

func envRefs(loaded []loadedConfig) []EnvRef {
	if len(loaded) == 0 {
		return nil
	}
	closest := loaded[len(loaded)-1]
	type acc struct {
		file string
		env  config.Environment
	}
	found := make(map[string]acc)
	for _, file := range loaded {
		for name, env := range file.cfg.Environments {
			found[name] = acc{file: file.path, env: env}
		}
	}
	names := make([]string, 0, len(found))
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	refs := make([]EnvRef, 0, len(names))
	for _, name := range names {
		item := found[name]
		_, inClosest := closest.cfg.Environments[name]
		refs = append(refs, EnvRef{
			Name:             name,
			File:             item.file,
			DefinedInClosest: inClosest,
			Env:              item.env,
		})
	}
	return refs
}

func resolveLoaded(ctx context.Context, factory *SecretManagerFactory, loaded []loadedConfig, envName string) (MergedEnvironment, error) {
	if factory == nil {
		factory = NewSecretManagerFactory()
	}
	if len(loaded) == 0 {
		return MergedEnvironment{}, fmt.Errorf("no config file found (%s)", config.DefaultConfigFileName)
	}
	closest := loaded[len(loaded)-1]
	merged := MergedEnvironment{
		Name: envName,
		Vars: map[string]MergedVariable{},
	}
	defined := false
	for _, file := range loaded {
		env, err := file.cfg.GetEnvironment(envName)
		if err != nil {
			continue
		}
		defined = true
		merged.Provider = env.Provider
		merged.Project = env.Project
		merged.Region = env.Region
		merged.DefiningFile = file.path
		values, refs, declaringKeys, err := factory.GetSecretsForEnvironmentWithCache(ctx, env, file.path, envName)
		if err != nil {
			return MergedEnvironment{}, fmt.Errorf("failed to resolve environment %q from %s: %w", envName, file.path, err)
		}
		for key, value := range values {
			declaring := ""
			if declaringKeys != nil {
				declaring = declaringKeys[key]
			}
			typ, description := config.VariableMeta(*env, key, declaring)
			itemKey := declaring
			if itemKey == "" {
				itemKey = key
			}
			item, ok := env.Env[itemKey]
			if !ok {
				item, ok = env.Env[key]
			}
			if !ok {
				item = config.EnvItem{}
			}
			if item.Provider == "" {
				item.Provider = env.Provider
			}
			if item.Project == "" {
				item.Project = env.Project
			}
			if item.Region == "" {
				item.Region = env.Region
			}
			item.EnvironmentVariable = itemKey
			providerKey := ""
			if refs != nil {
				providerKey = refs[key]
			}
			merged.Vars[key] = MergedVariable{
				Value:        value,
				Type:         typ,
				Description:  description,
				SourceFile:   file.path,
				DeclaringKey: itemKey,
				ProviderKey:  providerKey,
				Item:         item,
			}
		}
	}
	if !defined {
		return MergedEnvironment{}, fmt.Errorf("environment '%s' not found in configuration", envName)
	}
	_, merged.DefinedInClosest = closest.cfg.Environments[envName]
	return merged, nil
}
