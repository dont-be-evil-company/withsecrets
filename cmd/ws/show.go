package ws

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/log"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/secrets"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/shell"
	"github.com/spf13/cobra"
)

var (
	showEnvironment string
	showConfigFile  string
	showSensitive   bool
	showOutput      string
)

const (
	showListEnvironmentsValue = "__LIST_ENVIRONMENTS__"
)

// typedVariable is one entry of `ws show --output typed`.
type typedVariable struct {
	Value       string `json:"value"`
	Type        string `json:"type,omitempty"`
	Description string `json:"description,omitempty"`
}

var showCmd = &cobra.Command{
	Use:   "show",
	Short: "Show environment variables from ws.yaml",
	Long: `Show environment variables from ws.yaml configuration.

This command displays environment variables in KEY=value format, similar to
'ws run --contain -- env', but only includes values from ws.yaml.

You can filter the output by providing one or more pattern arguments. Patterns
are case-insensitive and support '*' as a wildcard character.

Examples:
  ws show                    # Show all variables from default environment
  ws show db_password        # Show only DB_PASSWORD
  ws show --env staging db*  # Show all variables starting with DB from staging
  ws show db*p*              # Show variables matching DB*P* pattern
  ws show db_* gcp_*         # Show variables starting with DB_ or GCP_
  ws show --sensitive        # Show all variables with redacted values`,
	Args: cobra.ArbitraryArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		args = applyBareMergeUpwards(cmd, args)
		envFlag := cmd.Flags().Lookup("env")
		listEnvironments := envFlag != nil && envFlag.Changed && showEnvironment == showListEnvironmentsValue

		// Allow form: --env <value> (when NoOptDefVal is set) by consuming
		// the next positional argument as the environment if provided.
		if listEnvironments && len(args) > 0 && args[0] != "" {
			showEnvironment = args[0]
			args = args[1:]
			listEnvironments = false
		}

		return runShowCommand(args, listEnvironments)
	},
}

func init() {
	showCmd.Flags().StringVarP(&showEnvironment, "env", "e", "default", "Environment to use (default: default). Provide without value to list available environments.")
	showCmd.Flags().StringVarP(&showConfigFile, "config", "c", "", "Path to ws.yaml configuration file")
	showCmd.Flags().BoolVar(&showSensitive, "sensitive", false, "Redact sensitive values")
	showCmd.Flags().StringVarP(&showOutput, "output", "o", "dotenv", "Output format: dotenv (default), json, shell, typed")
	addMergeUpwardsFlag(showCmd)
	envFlag := showCmd.Flags().Lookup("env")
	if envFlag != nil {
		envFlag.NoOptDefVal = showListEnvironmentsValue
	}
	registerEnvFlagCompletion(showCmd)
	showCmd.ValidArgsFunction = completeShowVariables
	rootCmd.AddCommand(showCmd)
}

func runShowCommand(patterns []string, listEnvironments bool) error {
	logger := log.NewLogger()

	if listEnvironments && len(patterns) > 0 && patterns[0] != "" {
		showEnvironment = patterns[0]
		patterns = patterns[1:]
		listEnvironments = false
	}

	logger.Debug("Resolving merged configuration", "environment", showEnvironment, "config", showConfigFile, "merge_upwards", configMergeUpwards)
	files, err := projectFiles(showConfigFile)
	if err != nil {
		return err
	}

	if listEnvironments {
		logger.Debug("Listing available environments from configuration")
		names, err := secrets.EnvironmentNames(files)
		if err != nil {
			return err
		}
		for _, envName := range names {
			fmt.Println(envName)
		}
		return nil
	}

	merged, err := secrets.ResolveMergedEnvironment(context.Background(), secrets.NewSecretManagerFactory(), files, showEnvironment)
	if err != nil {
		return err
	}
	logger.Debug("Secrets retrieved successfully", "count", len(merged.Vars))

	secretsMap := make(map[string]string, len(merged.Vars))
	for key, variable := range merged.Vars {
		secretsMap[key] = variable.Value
	}

	// Filter secrets based on patterns
	filteredSecrets := filterSecrets(secretsMap, patterns)
	logger.Debug("Filtered secrets", "original_count", len(secretsMap), "filtered_count", len(filteredSecrets))

	// Prepare secrets for output
	displaySecrets := make(map[string]string, len(filteredSecrets))
	for key, value := range filteredSecrets {
		displayValue := value
		if showSensitive {
			displayValue = maskSecret(value)
		}
		displaySecrets[key] = displayValue
	}

	switch showOutput {
	case "dotenv":
		for _, key := range getSortedKeys(displaySecrets) {
			fmt.Printf("%s=%s\n", key, displaySecrets[key])
		}
	case "shell":
		script, err := shell.ExportAssignments(shell.Sh, displaySecrets)
		if err != nil {
			return err
		}
		_, err = fmt.Print(script)
		return err
	case "json":
		payload, err := json.MarshalIndent(displaySecrets, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to format secrets as json: %w", err)
		}
		fmt.Println(string(payload))
	case "typed":
		typed := make(map[string]typedVariable, len(displaySecrets))
		for key, value := range displaySecrets {
			variable := merged.Vars[key]
			typed[key] = typedVariable{
				Value:       value,
				Type:        variable.Type,
				Description: variable.Description,
			}
		}
		payload, err := json.MarshalIndent(typed, "", "  ")
		if err != nil {
			return fmt.Errorf("failed to format secrets as typed json: %w", err)
		}
		fmt.Println(string(payload))
	default:
		return fmt.Errorf("invalid output format '%s': must be one of: dotenv, json, shell, typed", showOutput)
	}

	return nil
}

// filterSecrets filters a map of secrets based on provided patterns
// Patterns are case-insensitive and support '*' as a wildcard
// If no patterns are provided, all secrets are returned
func filterSecrets(secrets map[string]string, patterns []string) map[string]string {
	if len(patterns) == 0 {
		return secrets
	}

	// Convert patterns to regex patterns
	regexPatterns := make([]*regexp.Regexp, 0, len(patterns))
	for _, pattern := range patterns {
		// Convert wildcard pattern to regex
		// Escape special regex characters except *
		escaped := regexp.QuoteMeta(pattern)
		// Replace escaped \* with .* for wildcard matching
		escaped = strings.ReplaceAll(escaped, "\\*", ".*")
		// Make it case-insensitive by adding (?i) prefix
		regexPattern := "(?i)^" + escaped + "$"
		re, err := regexp.Compile(regexPattern)
		if err != nil {
			// If pattern is invalid, skip it
			continue
		}
		regexPatterns = append(regexPatterns, re)
	}

	// Filter secrets
	filtered := make(map[string]string)
	for key, value := range secrets {
		// Check if key matches any pattern
		for _, re := range regexPatterns {
			if re.MatchString(key) {
				filtered[key] = value
				break // Match found, no need to check other patterns
			}
		}
	}

	return filtered
}

func getSortedKeys(values map[string]string) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}
