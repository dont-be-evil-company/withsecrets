package guiapi

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/secrets"
)

var errUnexpectedGCPManager = fmt.Errorf("unexpected gcp secret manager type")

// ListEnvironments returns the union of environment names across the project.
// Provider and project come from the closest file that defines each name.
func ListEnvironments(project Project) ([]EnvironmentSummary, error) {
	refs, err := secrets.ListEnvRefs(project.Files)
	if err != nil {
		return nil, err
	}
	closest, err := project.Closest()
	if err != nil {
		return nil, err
	}
	out := make([]EnvironmentSummary, 0, len(refs))
	for _, ref := range refs {
		out = append(out, EnvironmentSummary{
			Name:       ref.Name,
			Provider:   ref.Env.Provider,
			Project:    ref.Env.Project,
			Inherited:  !ref.DefinedInClosest,
			Source:     secrets.DisplaySource(closest, ref.File),
			SourceFile: ref.File,
		})
	}
	return out, nil
}

// ListSecrets returns secret rows for an environment with plain and masked values.
// Rows from the closest file stay as mappings. Variables that win from a parent
// are added as inherited rows.
func ListSecrets(ctx context.Context, project Project, envName string) ([]SecretRow, error) {
	closest, err := project.Closest()
	if err != nil {
		return nil, err
	}
	factory := secrets.NewSecretManagerFactory()
	merged, err := secrets.ResolveMergedEnvironment(ctx, factory, project.Files, envName)
	if err != nil {
		return nil, err
	}

	closestValues := make(map[string]string, len(merged.Vars))
	closestRefs := make(map[string]string, len(merged.Vars))
	for name, variable := range merged.Vars {
		if variable.SourceFile == closest {
			closestValues[name] = variable.Value
			closestRefs[name] = variable.ProviderKey
		}
	}

	var env *config.Environment
	if merged.DefinedInClosest {
		cfg, err := config.LoadSecretsConfig(closest)
		if err != nil {
			return nil, err
		}
		env, err = cfg.GetEnvironment(envName)
		if err != nil {
			return nil, err
		}
	}

	values := closestValues
	refs := closestRefs
	if env == nil {
		env = &config.Environment{Env: map[string]config.EnvItem{}}
	}

	items := env.GetEnvItems()
	rows := make([]SecretRow, 0, len(items))
	for _, it := range items {
		provider := it.Provider
		if provider == "" {
			provider = env.Provider
		}
		project := it.Project
		if project == "" {
			project = env.Project
		}
		region := it.Region
		if region == "" {
			region = env.Region
		}

		refKind := "value"
		ref := ""
		var paths []string
		if it.SecretKey != "" {
			refKind = "secret-key"
			ref = it.SecretKey
		} else if len(it.SecretPath) > 0 {
			refKind = "secret-path"
			paths = append([]string(nil), it.SecretPath...)
			ref = config.FormatPathRef(paths)
		} else if it.ParamKey != "" {
			refKind = "param-key"
			ref = it.ParamKey
		} else if len(it.ParamPath) > 0 {
			refKind = "param-path"
			paths = append([]string(nil), it.ParamPath...)
			ref = config.FormatPathRef(paths)
		}

		val := values[it.EnvironmentVariable]
		row := SecretRow{
			EnvVar:      it.EnvironmentVariable,
			Value:       val,
			MaskedValue: MaskValue(val),
			RefKind:     refKind,
			Ref:         ref,
			Paths:       paths,
			ProviderKey: refs[it.EnvironmentVariable],
			Provider:    provider,
			Project:     project,
			Region:      region,
			IsMapping:   true,
			SourceFile:  closest,
			Source:      secrets.DisplaySource(closest, closest),
		}
		if variable, ok := merged.Vars[it.EnvironmentVariable]; ok && variable.SourceFile == closest {
			row.Type = variable.Type
			row.Description = variable.Description
		}
		rows = append(rows, row)

		// For path / "*" bulk mappings, also surface expanded env vars
		if len(it.SecretPath) > 0 || len(it.ParamPath) > 0 {
			prefix := ""
			if it.EnvironmentVariable != "*" {
				prefix = it.EnvironmentVariable + "_"
			}
			for k, v := range values {
				include := false
				if it.EnvironmentVariable == "*" {
					if _, isMapped := env.Env[k]; !isMapped {
						include = true
					}
				} else if strings.HasPrefix(k, prefix) && k != it.EnvironmentVariable {
					include = true
				}
				if !include {
					continue
				}
				expanded := SecretRow{
					EnvVar:      k,
					Value:       v,
					MaskedValue: MaskValue(v),
					RefKind:     refKind,
					Ref:         ref,
					Paths:       paths,
					ProviderKey: refs[k],
					Provider:    provider,
					Project:     project,
					Region:      region,
					IsMapping:   false,
					SourceFile:  closest,
					Source:      secrets.DisplaySource(closest, closest),
				}
				if variable, ok := merged.Vars[k]; ok {
					expanded.Type = variable.Type
					expanded.Description = variable.Description
				}
				rows = append(rows, expanded)
			}
		}
	}

	seen := make(map[string]bool, len(rows))
	for _, row := range rows {
		seen[row.EnvVar] = true
	}
	for name, variable := range merged.Vars {
		if variable.SourceFile == closest || seen[name] {
			continue
		}
		rows = append(rows, inheritedSecretRow(closest, name, variable))
	}

	sort.Slice(rows, func(i, j int) bool { return rows[i].EnvVar < rows[j].EnvVar })
	return rows, nil
}

func inheritedSecretRow(closest, name string, variable secrets.MergedVariable) SecretRow {
	it := variable.Item
	provider := it.Provider
	project := it.Project
	region := it.Region
	refKind := "value"
	ref := ""
	var paths []string
	if it.SecretKey != "" {
		refKind = "secret-key"
		ref = it.SecretKey
	} else if len(it.SecretPath) > 0 {
		refKind = "secret-path"
		paths = append([]string(nil), it.SecretPath...)
		ref = config.FormatPathRef(paths)
	} else if it.ParamKey != "" {
		refKind = "param-key"
		ref = it.ParamKey
	} else if len(it.ParamPath) > 0 {
		refKind = "param-path"
		paths = append([]string(nil), it.ParamPath...)
		ref = config.FormatPathRef(paths)
	}
	return SecretRow{
		EnvVar:      name,
		Value:       variable.Value,
		MaskedValue: MaskValue(variable.Value),
		RefKind:     refKind,
		Ref:         ref,
		Paths:       paths,
		ProviderKey: variable.ProviderKey,
		Provider:    provider,
		Project:     project,
		Region:      region,
		IsMapping:   variable.DeclaringKey == name,
		Inherited:   true,
		SourceFile:  variable.SourceFile,
		Source:      secrets.DisplaySource(closest, variable.SourceFile),
		Type:        variable.Type,
		Description: variable.Description,
	}
}

// GetSecret returns the unmasked value for a single env var.
func GetSecret(ctx context.Context, project Project, envName, envVar string) (string, error) {
	rows, err := ListSecrets(ctx, project, envName)
	if err != nil {
		return "", err
	}
	for _, r := range rows {
		if r.EnvVar == envVar {
			return r.Value, nil
		}
	}
	return "", fmt.Errorf("secret '%s' not found in environment '%s'", envVar, envName)
}

// CreateSecret creates a provider secret and adds a ws.yaml mapping.
func CreateSecret(ctx context.Context, in CreateInput) error {
	envVar := strings.TrimSpace(in.EnvVar)
	kind := strings.TrimSpace(in.Kind)
	if kind == "" {
		kind = "secret-key"
	}

	project := in.project()
	switch kind {
	case "secret-path", "param-path":
		return createPathMapping(project, in.EnvName, envVar, kind, in.Paths)
	case "secret-key":
		// continue below
	default:
		return fmt.Errorf("unsupported mapping kind %q", kind)
	}

	secretKey := strings.TrimSpace(in.SecretKey)
	if envVar == "" || secretKey == "" {
		return fmt.Errorf("env var and secret key are required")
	}
	if envVar == "*" {
		return fmt.Errorf(`"*" is only valid with secret-path or param-path`)
	}

	closest, env, inClosest, err := environmentForWrite(project, in.EnvName)
	if err != nil {
		return err
	}

	factory := secrets.NewSecretManagerFactory()
	sm, err := factory.CreateSecretManager(ctx, env.Provider, env.Project, env.Region)
	if err != nil {
		return err
	}
	defer sm.Close()

	if env.Provider == "gcp" {
		if gcpSM, ok := sm.(*secrets.GCPSecretManager); ok {
			if in.Replication == "user-managed" && len(in.Locations) > 0 {
				gcpSM.SetCreateLocations(in.Locations)
			} else {
				gcpSM.SetCreateLocations(nil)
			}
		}
	}

	mut, err := secrets.AsMutator(sm)
	if err != nil {
		return err
	}

	desc := strings.TrimSpace(in.Description)
	if err := mut.CreateSecret(secretKey, in.Value, desc); err != nil {
		return err
	}

	if inClosest {
		if err := config.AddOrUpdateEnvSecretKeyMapping(closest, in.EnvName, envVar, secretKey); err != nil {
			return err
		}
	} else if err := config.AddSecretKeyEnsuringEnv(closest, in.EnvName, envVar, secretKey, env.Provider, env.Project, env.Region); err != nil {
		return err
	}
	cacheSetSecret(closest, in.EnvName, envVar, in.Value)
	return nil
}

func (in CreateInput) project() Project {
	if len(in.Files) > 0 {
		return Project{Files: in.Files}
	}
	return ProjectOf(in.ConfigPath)
}

// environmentForWrite returns the environment used to create a secret.
// When the closest file does not define it, the closest parent definition is used
// and inClosest is false so the caller can copy provider, project, and region.
func environmentForWrite(project Project, envName string) (closest string, env config.Environment, inClosest bool, err error) {
	closest, err = project.Closest()
	if err != nil {
		return "", config.Environment{}, false, err
	}
	cfg, err := config.LoadSecretsConfig(closest)
	if err != nil {
		return "", config.Environment{}, false, err
	}
	if got, getErr := cfg.GetEnvironment(envName); getErr == nil {
		return closest, *got, true, nil
	}
	ref, err := secrets.LookupEnv(project.Files, envName)
	if err != nil {
		return "", config.Environment{}, false, err
	}
	return closest, ref.Env, false, nil
}

func createPathMapping(project Project, envName, envVar, kind string, paths []string) error {
	if strings.TrimSpace(envVar) == "" {
		return fmt.Errorf("env var is required")
	}
	cleaned := config.NormalizePaths(paths)
	if len(cleaned) == 0 {
		return fmt.Errorf("at least one path is required")
	}

	closest, env, inClosest, err := environmentForWrite(project, envName)
	if err != nil {
		return err
	}
	if kind == "param-path" && env.Provider != "aws" {
		return fmt.Errorf("param-path is only supported with provider 'aws'")
	}
	if env.Provider == "local" {
		return fmt.Errorf("provider 'local' does not support path mappings")
	}

	if inClosest {
		if err := config.AddOrUpdateEnvPathMapping(closest, envName, envVar, kind, cleaned); err != nil {
			return err
		}
	} else if err := config.AddPathEnsuringEnv(closest, envName, envVar, kind, cleaned, env.Provider, env.Project, env.Region); err != nil {
		return err
	}
	cacheClearEnv(closest, envName)
	return nil
}

func isPathKind(kind string) bool {
	return kind == "secret-path" || kind == "param-path"
}

func mappingKind(configPath, envName, envVar string) (string, error) {
	cfg, err := config.LoadSecretsConfig(configPath)
	if err != nil {
		return "", err
	}
	env, err := cfg.GetEnvironment(envName)
	if err != nil {
		return "", err
	}
	item, ok := env.Env[envVar]
	if !ok {
		return "", fmt.Errorf("secret '%s' not found in environment '%s'", envVar, envName)
	}
	switch {
	case item.SecretKey != "":
		return "secret-key", nil
	case len(item.SecretPath) > 0:
		return "secret-path", nil
	case item.ParamKey != "":
		return "param-key", nil
	case len(item.ParamPath) > 0:
		return "param-path", nil
	case item.Value != nil:
		return "value", nil
	default:
		return "", fmt.Errorf("secret '%s' not found in environment '%s'", envVar, envName)
	}
}

// UpdateSecret updates a provider secret or parameter value.
func UpdateSecret(ctx context.Context, project Project, envName, envVar, newValue string) error {
	closest, err := project.Closest()
	if err != nil {
		return err
	}
	row, err := findSecretRow(ctx, project, envName, envVar)
	if err != nil {
		return err
	}
	if row.Inherited {
		return config.UpsertLiteralValue(closest, envName, envVar, newValue, row.Type, row.Description, "local", "", "")
	}
	if row.RefKind == "value" {
		return config.UpsertLiteralValue(closest, envName, envVar, newValue, row.Type, row.Description, "", "", "")
	}
	if row.IsMapping && isPathKind(row.RefKind) {
		return fmt.Errorf("edit paths on the %s mapping, not its value", row.RefKind)
	}
	key := row.ProviderKey
	if key == "" {
		key = row.Ref
	}
	if key == "" {
		return fmt.Errorf("cannot determine provider key for '%s'", envVar)
	}

	factory := secrets.NewSecretManagerFactory()
	sm, err := factory.CreateSecretManager(ctx, row.Provider, row.Project, row.Region)
	if err != nil {
		return err
	}
	defer sm.Close()

	if row.RefKind == "param-key" || row.RefKind == "param-path" {
		paramStore, ok := sm.(secrets.ParameterStore)
		if !ok {
			return fmt.Errorf("provider %s does not support Parameter Store updates", row.Provider)
		}
		if err := paramStore.PutParameter(row.Project, key, newValue); err != nil {
			return err
		}
		cacheSetSecret(closest, envName, envVar, newValue)
		return nil
	}

	mut, err := secrets.AsMutator(sm)
	if err != nil {
		return err
	}
	if err := mut.UpdateSecret(key, newValue); err != nil {
		return err
	}
	cacheSetSecret(closest, envName, envVar, newValue)
	return nil
}

// UpdatePathMapping replaces secret-path or param-path values in the closest ws.yaml.
func UpdatePathMapping(_ context.Context, project Project, envName, envVar string, paths []string) error {
	configPath, err := project.Closest()
	if err != nil {
		return err
	}
	kind, err := mappingKind(configPath, envName, envVar)
	if err != nil {
		return err
	}
	if !isPathKind(kind) {
		return fmt.Errorf("path update is only supported for secret-path and param-path mappings")
	}
	cleaned := config.NormalizePaths(paths)
	if len(cleaned) == 0 {
		return fmt.Errorf("at least one path is required")
	}
	if err := config.AddOrUpdateEnvPathMapping(configPath, envName, envVar, kind, cleaned); err != nil {
		return err
	}
	cacheClearEnv(configPath, envName)
	return nil
}

// DeleteSecret deletes a provider secret/parameter and, for mapping rows, the closest ws.yaml mapping.
// Inherited variables are rejected. Literal values are removed from the closest file only.
func DeleteSecret(ctx context.Context, project Project, envName, envVar string) error {
	configPath, err := project.Closest()
	if err != nil {
		return err
	}
	if kind, err := mappingKind(configPath, envName, envVar); err == nil && (isPathKind(kind) || kind == "value") {
		if err := config.RemoveEnvMapping(configPath, envName, envVar); err != nil {
			return err
		}
		if kind == "value" {
			cacheDeleteSecret(configPath, envName, envVar)
		} else {
			cacheClearEnv(configPath, envName)
		}
		return nil
	}

	row, err := findSecretRow(ctx, project, envName, envVar)
	if err != nil {
		return err
	}
	if row.Inherited {
		return fmt.Errorf("cannot delete %q; it is inherited from %s", envVar, row.Source)
	}
	if row.RefKind == "value" {
		if err := config.RemoveEnvMapping(configPath, envName, envVar); err != nil {
			return err
		}
		cacheDeleteSecret(configPath, envName, envVar)
		return nil
	}

	key := row.ProviderKey
	if key == "" {
		key = row.Ref
	}
	if key == "" {
		return fmt.Errorf("cannot determine provider key for '%s'", envVar)
	}

	factory := secrets.NewSecretManagerFactory()
	sm, err := factory.CreateSecretManager(ctx, row.Provider, row.Project, row.Region)
	if err != nil {
		return err
	}
	defer sm.Close()

	if row.RefKind == "param-key" || row.RefKind == "param-path" {
		paramStore, ok := sm.(secrets.ParameterStore)
		if !ok {
			return fmt.Errorf("provider %s does not support Parameter Store deletes", row.Provider)
		}
		if err := paramStore.DeleteParameter(row.Project, key); err != nil {
			return err
		}
	} else {
		mut, err := secrets.AsMutator(sm)
		if err != nil {
			return err
		}
		if err := mut.DeleteSecret(key, true); err != nil {
			return err
		}
	}

	if row.IsMapping {
		if err := config.RemoveEnvMapping(configPath, envName, envVar); err != nil {
			return err
		}
	}
	cacheDeleteSecret(configPath, envName, envVar)
	return nil
}

func findSecretRow(ctx context.Context, project Project, envName, envVar string) (*SecretRow, error) {
	rows, err := ListSecrets(ctx, project, envName)
	if err != nil {
		return nil, err
	}
	for i := range rows {
		if rows[i].EnvVar == envVar {
			return &rows[i], nil
		}
	}
	return nil, fmt.Errorf("secret '%s' not found in environment '%s'", envVar, envName)
}
