package ws

import (
	"context"
	"fmt"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/log"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/secrets"
	"github.com/spf13/cobra"
)

var (
	testEnvironment string
	testConfigFile  string
)

var testCmd = &cobra.Command{
	Use:   "test",
	Short: "Test secret retrieval for an environment",
	Long: `Test authorization and retrieve all mapped values for the selected environment.

This command will:
1. Locate and load the ws.yaml configuration
2. Resolve the selected environment
3. Test authorization for each provider used in the environment
4. Attempt to fetch all mapped values (secrets, paths, and literals)

It provides clear feedback about authentication status and permissions for each provider.`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runTest()
	},
}

func init() {
	testCmd.Flags().StringVarP(&testEnvironment, "env", "e", "default", "Environment to use (default: default)")
	testCmd.Flags().StringVarP(&testConfigFile, "config", "c", "", "Path to ws.yaml configuration file")
	addMergeUpwardsFlag(testCmd)
	registerEnvFlagCompletion(testCmd)
	rootCmd.AddCommand(testCmd)
}

func runTest() error {
	logger := log.NewLogger()

	logger.Debug("Resolving merged configuration", "environment", testEnvironment, "config", testConfigFile, "merge_upwards", configMergeUpwards)
	files, err := projectFiles(testConfigFile)
	if err != nil {
		return err
	}

	fmt.Printf("\nMerged %d config file", len(files))
	if len(files) != 1 {
		fmt.Print("s")
	}
	fmt.Print(":\n")
	for _, path := range files {
		fmt.Printf("  %s\n", path)
	}
	fmt.Println()

	envName := testEnvironment
	if envName == "" {
		envName = "default"
	}
	contributing, err := secrets.ContributingEnvironments(files, envName)
	if err != nil {
		return err
	}

	// Collect unique providers from every file that defines this environment.
	providers := make(map[string]string) // provider -> projectID
	for _, env := range contributing {
		providers[env.Provider] = env.Project
		for _, item := range env.GetEnvItems() {
			if item.Provider == "" {
				continue
			}
			project := item.Project
			if project == "" {
				project = env.Project
			}
			providers[item.Provider] = project
		}
	}

	factory := secrets.NewSecretManagerFactory()
	ctx := context.Background()

	// Step 1: Test authorization for all providers used in this environment
	fmt.Printf("=== Testing Authorization ===\n\n")

	// Test authorization for each provider
	authResults := make(map[string]*secrets.AuthorizationTestResult)
	allAuthPassed := true

	for provider, projectID := range providers {
		fmt.Printf("Testing %s provider", provider)
		if projectID != "" {
			fmt.Printf(" (project: %s)", projectID)
		}
		fmt.Printf("...\n")

		result, err := factory.TestAuthorization(ctx, provider, projectID)
		if err != nil {
			fmt.Printf("  ❌ Error testing authorization: %v\n\n", err)
			allAuthPassed = false
			continue
		}

		authResults[provider] = result

		// Print results
		if !result.Authenticated {
			fmt.Printf("  ❌ Authentication failed\n")
			fmt.Printf("     %s\n", result.CredentialsInfo)
			if result.ErrorMessage != "" {
				fmt.Printf("     Error: %s\n", result.ErrorMessage)
			}
			allAuthPassed = false
		} else if !result.HasPermissions {
			fmt.Printf("  ⚠️  Authenticated but lacks permissions\n")
			fmt.Printf("     %s\n", result.CredentialsInfo)
			if result.ErrorMessage != "" {
				fmt.Printf("     Error: %s\n", result.ErrorMessage)
			}
			allAuthPassed = false
		} else {
			fmt.Printf("  ✅ Successfully authenticated and authorized\n")
			fmt.Printf("     %s\n", result.CredentialsInfo)
		}
		fmt.Printf("\n")
	}

	// If authorization failed, provide helpful message but continue to test retrieval
	if !allAuthPassed {
		fmt.Printf("⚠️  Some authorization tests failed. Attempting secret retrieval anyway...\n\n")
	}

	// Step 2: Attempt to retrieve secrets
	fmt.Printf("=== Testing Secret Retrieval ===\n\n")
	logger.Debug("Fetching secrets and values for environment")
	merged, err := secrets.ResolveMergedEnvironment(ctx, factory, files, envName)
	if err != nil {
		return fmt.Errorf("failed to retrieve values: %w", err)
	}

	// Success summary
	fmt.Printf("✅ Successfully retrieved %d values for environment '%s'\n", len(merged.Vars), envName)

	// If authorization failed, remind user
	if !allAuthPassed {
		fmt.Printf("\n⚠️  Note: Some authorization tests failed. Please check your credentials and permissions.\n")
	}

	return nil
}
