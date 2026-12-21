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

type mergedProject struct {
	closest string
	cfg     *config.SecretsConfig
	sources map[string]map[string]string
	defined map[string]string
	inClose map[string]bool
}

type resolvedEnv struct {
	env     config.Environment
	sources map[string]string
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
	project, err := loadMergedProject(files)
	if err != nil {
		return nil, err
	}
	return project.envRefs(), nil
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

// ContributingEnvironments returns the merged environment for envName.
// The merged environment includes keys inherited from parent environments
// after files are combined, so providers from those parents are included.
func ContributingEnvironments(files []string, envName string) ([]config.Environment, error) {
	if envName == "" {
		envName = "default"
	}
	project, err := loadMergedProject(files)
	if err != nil {
		return nil, err
	}
	env, err := project.cfg.GetEnvironment(envName)
	if err != nil {
		return nil, err
	}
	return []config.Environment{*env}, nil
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

// ResolveMergedEnvironment merges files, applies environment inheritance, and
// resolves envName. files are farthest-first.
func ResolveMergedEnvironment(ctx context.Context, factory *SecretManagerFactory, files []string, envName string) (MergedEnvironment, error) {
	if envName == "" {
		envName = "default"
	}
	project, err := loadMergedProject(files)
	if err != nil {
		return MergedEnvironment{}, err
	}
	return resolveMerged(ctx, factory, project, envName)
}

// ResolveAllEnvironments resolves every environment name across files.
func ResolveAllEnvironments(ctx context.Context, factory *SecretManagerFactory, files []string) (map[string]MergedEnvironment, error) {
	project, err := loadMergedProject(files)
	if err != nil {
		return nil, err
	}
	refs := project.envRefs()
	out := make(map[string]MergedEnvironment, len(refs))
	for _, ref := range refs {
		merged, err := resolveMerged(ctx, factory, project, ref.Name)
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
		cfg, err := config.LoadSecretsConfigUnresolved(path)
		if err != nil {
			return nil, fmt.Errorf("failed to load configuration %s: %w", path, err)
		}
		loaded = append(loaded, loadedConfig{path: path, cfg: cfg})
	}
	return loaded, nil
}

func loadMergedProject(files []string) (*mergedProject, error) {
	loaded, err := loadConfigs(files)
	if err != nil {
		return nil, err
	}
	return mergeLoaded(loaded)
}

func mergeLoaded(loaded []loadedConfig) (*mergedProject, error) {
	if len(loaded) == 0 {
		return nil, fmt.Errorf("no config file found (%s)", config.DefaultConfigFileName)
	}
	closest := loaded[len(loaded)-1]
	names := environmentUnion(loaded)
	resolved := make(map[string]resolvedEnv, len(names))
	resolving := make(map[string]bool)

	var resolveName func(string) (resolvedEnv, error)
	resolveName = func(name string) (resolvedEnv, error) {
		if env, ok := resolved[name]; ok {
			return env, nil
		}
		if resolving[name] {
			return resolvedEnv{}, fmt.Errorf("inheritance cycle detected involving environment '%s'", name)
		}
		resolving[name] = true

		merged := config.Environment{Env: map[string]config.EnvItem{}}
		sources := map[string]string{}
		defined := false
		for _, file := range loaded {
			base, ok := file.cfg.Environments[name]
			if !ok {
				continue
			}
			defined = true
			contrib, contribSources, err := contributeEnvironment(file, base, resolveName)
			if err != nil {
				return resolvedEnv{}, err
			}
			overlayEnvironment(&merged, sources, contrib, contribSources, file.path)
		}
		if !defined {
			return resolvedEnv{}, fmt.Errorf("inherits references unknown environment '%s'", name)
		}

		resolving[name] = false
		out := resolvedEnv{env: merged, sources: sources}
		resolved[name] = out
		return out, nil
	}

	cfg := &config.SecretsConfig{Environments: make(map[string]config.Environment, len(names))}
	sources := make(map[string]map[string]string, len(names))
	definedIn := make(map[string]string, len(names))
	inClosest := make(map[string]bool, len(names))
	for _, name := range names {
		env, err := resolveName(name)
		if err != nil {
			return nil, err
		}
		cfg.Environments[name] = env.env
		sources[name] = env.sources
		for _, file := range loaded {
			if _, ok := file.cfg.Environments[name]; ok {
				definedIn[name] = file.path
			}
		}
		_, inClosest[name] = closest.cfg.Environments[name]
	}

	if err := config.ProcessValueInterpolations(cfg); err != nil {
		return nil, err
	}
	if err := config.ValidateSecretsConfig(cfg); err != nil {
		return nil, err
	}

	return &mergedProject{
		closest: closest.path,
		cfg:     cfg,
		sources: sources,
		defined: definedIn,
		inClose: inClosest,
	}, nil
}

func contributeEnvironment(file loadedConfig, base config.Environment, resolveName func(string) (resolvedEnv, error)) (config.Environment, map[string]string, error) {
	contrib := base
	contrib.Env = map[string]config.EnvItem{}
	sources := map[string]string{}

	for _, parentName := range base.Inherits {
		parent, err := resolveName(parentName)
		if err != nil {
			return config.Environment{}, nil, err
		}
		for key, item := range parent.env.Env {
			if _, exists := contrib.Env[key]; exists {
				continue
			}
			contrib.Env[key] = item
			sources[key] = parent.sources[key]
		}
	}

	for key, item := range base.Env {
		contrib.Env[key] = stampItem(item, base)
		sources[key] = file.path
	}
	return contrib, sources, nil
}

func overlayEnvironment(merged *config.Environment, sources map[string]string, contrib config.Environment, contribSources map[string]string, path string) {
	merged.Provider = contrib.Provider
	merged.Project = contrib.Project
	merged.Region = contrib.Region
	merged.Path = contrib.Path
	merged.VarFile = contrib.VarFile
	merged.Inherits = append([]string(nil), contrib.Inherits...)
	merged.Cache = contrib.Cache
	if merged.Env == nil {
		merged.Env = map[string]config.EnvItem{}
	}
	for key, item := range contrib.Env {
		merged.Env[key] = item
		if source := contribSources[key]; source != "" {
			sources[key] = source
		} else {
			sources[key] = path
		}
	}
}

func stampItem(item config.EnvItem, env config.Environment) config.EnvItem {
	if item.Provider == "" {
		item.Provider = env.Provider
	}
	if item.Project == "" {
		item.Project = env.Project
	}
	if item.Region == "" {
		item.Region = env.Region
	}
	return item
}

func environmentUnion(loaded []loadedConfig) []string {
	found := make(map[string]struct{})
	for _, file := range loaded {
		for name := range file.cfg.Environments {
			found[name] = struct{}{}
		}
	}
	names := make([]string, 0, len(found))
	for name := range found {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (p *mergedProject) envRefs() []EnvRef {
	names := make([]string, 0, len(p.cfg.Environments))
	for name := range p.cfg.Environments {
		names = append(names, name)
	}
	sort.Strings(names)
	refs := make([]EnvRef, 0, len(names))
	for _, name := range names {
		refs = append(refs, EnvRef{
			Name:             name,
			File:             p.defined[name],
			DefinedInClosest: p.inClose[name],
			Env:              p.cfg.Environments[name],
		})
	}
	return refs
}

func resolveMerged(ctx context.Context, factory *SecretManagerFactory, project *mergedProject, envName string) (MergedEnvironment, error) {
	if factory == nil {
		factory = NewSecretManagerFactory()
	}
	env, err := project.cfg.GetEnvironment(envName)
	if err != nil {
		return MergedEnvironment{}, err
	}
	definingFile := project.defined[envName]
	merged := MergedEnvironment{
		Name:             envName,
		Provider:         env.Provider,
		Project:          env.Project,
		Region:           env.Region,
		DefiningFile:     definingFile,
		DefinedInClosest: project.inClose[envName],
		Vars:             map[string]MergedVariable{},
	}
	values, refs, declaringKeys, err := factory.GetSecretsForEnvironmentWithCache(ctx, env, definingFile, envName)
	if err != nil {
		return MergedEnvironment{}, fmt.Errorf("failed to resolve environment %q from %s: %w", envName, definingFile, err)
	}
	sources := project.sources[envName]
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
		source := definingFile
		if sources != nil {
			if tracked := sources[itemKey]; tracked != "" {
				source = tracked
			} else if tracked := sources[key]; tracked != "" {
				source = tracked
			}
		}
		merged.Vars[key] = MergedVariable{
			Value:        value,
			Type:         typ,
			Description:  description,
			SourceFile:   source,
			DeclaringKey: itemKey,
			ProviderKey:  providerKey,
			Item:         item,
		}
	}
	return merged, nil
}
