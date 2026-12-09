package ws

import (
	"encoding/json"
	"fmt"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/log"
	"github.com/spf13/cobra"
)

var schemaConfigFile string

var schemaCmd = &cobra.Command{
	Use:   "schema",
	Short: "Print variable names, types, and descriptions from ws.yaml",
	Long: `Print the resolved variable schema for every environment.

The command reads ws.yaml or withsecrets.yaml and does not contact secret
providers. Inheritance is applied. Path mappings set "dynamic" instead of
listing expanded names. String types and empty descriptions are omitted.

Example:
  ws schema
  ws schema --config ./ws.yaml`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSchemaCommand()
	},
}

func init() {
	schemaCmd.Flags().StringVarP(&schemaConfigFile, "config", "c", "", "Path to ws.yaml configuration file")
	rootCmd.AddCommand(schemaCmd)
}

func runSchemaCommand() error {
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

	payload, err := json.MarshalIndent(config.SchemaDocument(cfg), "", "  ")
	if err != nil {
		return fmt.Errorf("failed to format schema as json: %w", err)
	}
	fmt.Println(string(payload))
	return nil
}
