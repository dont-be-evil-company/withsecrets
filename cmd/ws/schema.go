package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/log"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/secrets"
	"github.com/spf13/cobra"
)

var schemaConfigFile string

var schemaCmd = &cobra.Command{
	Use:   "schema",
	Short: "Print the structural schema of every resolved environment",
	Long: `Print a structural schema for every environment in ws.yaml.

The command loads the configuration, applies inheritance and overrides, and
resolves secrets from the configured providers. Wildcard and path mappings are
expanded to the variables that exist now. Each variable includes its canonical
type and a recursive shape. JSON values are inferred property by property.
Primitive secret values are not included.

Generated declarations are a snapshot. Add a secret or change its structure and
run generation again. Resolving an environment requires the same credentials as
ws show. If any environment cannot be resolved, or a value does not match its
declared type, the command fails and prints no schema.

Variable names and object property names are included. Those names can be
sensitive. Review the output before committing or sharing it.

Example:
  ws schema
  ws schema --config ./ws.yaml`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		ctx := cmd.Context()
		if ctx == nil {
			ctx = context.Background()
		}
		return runSchemaCommand(ctx)
	},
}

func init() {
	schemaCmd.Flags().StringVarP(&schemaConfigFile, "config", "c", "", "Path to ws.yaml configuration file")
	rootCmd.AddCommand(schemaCmd)
}

func runSchemaCommand(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	logger := log.NewLogger()

	configFile := schemaConfigFile
	if configFile == "" {
		var err error
		logger.Debug("No config file specified, searching for ws.yaml")
		configFile, err = config.FindConfigFile()
		if err != nil {
			return fmt.Errorf("failed to find configuration file: %w", err)
		}
	}

	cfg, err := config.LoadSecretsConfig(configFile)
	if err != nil {
		return fmt.Errorf("failed to load configuration: %w", err)
	}

	doc, err := resolveSchema(ctx, cfg, configFile)
	if err != nil {
		return err
	}
	payload, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("failed to format schema as json: %w", err)
	}
	fmt.Println(string(payload))
	return nil
}

// resolveSchema resolves each environment once, infers shapes, and returns the
// document only after every environment succeeds. Resolved values stay in
// memory for inference and are not written to the document or to a file.
func resolveSchema(ctx context.Context, cfg *config.SecretsConfig, configFile string) (config.SchemaDocument, error) {
	names := make([]string, 0, len(cfg.Environments))
	for name := range cfg.Environments {
		names = append(names, name)
	}
	sort.Strings(names)

	factory := secrets.NewStrictSecretManagerFactory()
	resolved := make(map[string]config.ResolvedEnvironment, len(names))
	environments := make(map[string]config.Environment, len(names))
	for _, name := range names {
		if err := ctx.Err(); err != nil {
			return config.SchemaDocument{}, err
		}
		env, err := cfg.GetEnvironment(name)
		if err != nil {
			return config.SchemaDocument{}, fmt.Errorf("failed to resolve environment %q: %w", name, err)
		}
		values, _, declaringKeys, err := factory.GetSecretsForEnvironmentWithCache(ctx, env, configFile, name)
		if err != nil {
			return config.SchemaDocument{}, fmt.Errorf("failed to resolve environment %q: %w", name, err)
		}
		environments[name] = *env
		resolved[name] = config.ResolvedEnvironment{Values: values, DeclaringKeys: declaringKeys}
	}
	doc, err := config.BuildSchema(environments, resolved)
	if err != nil {
		return config.SchemaDocument{}, err
	}
	return doc, nil
}
