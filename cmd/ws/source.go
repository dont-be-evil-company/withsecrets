package ws

import (
	"context"
	"fmt"
	"os"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/secrets"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/shell"
	"github.com/spf13/cobra"
)

var (
	sourceEnvironment string
	sourceConfigFile  string
	sourceShell       string

	unsourceEnvironment string
	unsourceConfigFile  string
	unsourceShell       string
)

var sourceCmd = &cobra.Command{
	Use:   "source",
	Short: "Print shell commands that export the selected environment",
	Long: `Print a script that exports the selected environment into the current shell.

A process cannot change its parent shell, so evaluate the output:

  eval "$(ws source)"                 # bash, zsh, and sh
  ws source | source                  # fish
  Invoke-Expression (ws source | Out-String)   # PowerShell
  ws source --shell cmd > "%TEMP%\ws-source.bat" && call "%TEMP%\ws-source.bat"

ws source records the exported names in __WS_SOURCED_KEYS. Running it again
unsets names that are no longer in the merged environment. ws unsource unsets
the recorded names. It does not restore values that were set before ws source.

--shell auto detects the parent process. Closest ws.yaml files override parents.
--config-merge-upwards defaults to infinity, which stops at the filesystem root.
`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runSource()
	},
}

var unsourceCmd = &cobra.Command{
	Use:   "unsource",
	Short: "Print shell commands that unset variables exported by ws source",
	Long: `Print a script that unsets the variables exported by the last ws source.

Evaluate it the same way as ws source. When __WS_SOURCED_KEYS is missing,
unsource resolves the merged environment and unsets those names instead.

Unsource removes the variables. It does not restore earlier values.
`,
	Args: cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		return runUnsource()
	},
}

func init() {
	sourceCmd.Flags().StringVarP(&sourceEnvironment, "env", "e", "default", "Environment to use (default: default)")
	sourceCmd.Flags().StringVarP(&sourceConfigFile, "config", "c", "", "Path to ws.yaml configuration file")
	sourceCmd.Flags().StringVar(&sourceShell, "shell", "auto", "Shell dialect: auto, bash, zsh, fish, sh, powershell, or cmd")
	addMergeUpwardsFlag(sourceCmd)
	registerEnvFlagCompletion(sourceCmd)
	rootCmd.AddCommand(sourceCmd)

	unsourceCmd.Flags().StringVarP(&unsourceEnvironment, "env", "e", "default", "Environment to use when __WS_SOURCED_KEYS is unset (default: default)")
	unsourceCmd.Flags().StringVarP(&unsourceConfigFile, "config", "c", "", "Path to ws.yaml configuration file")
	unsourceCmd.Flags().StringVar(&unsourceShell, "shell", "auto", "Shell dialect: auto, bash, zsh, fish, sh, powershell, or cmd")
	addMergeUpwardsFlag(unsourceCmd)
	registerEnvFlagCompletion(unsourceCmd)
	rootCmd.AddCommand(unsourceCmd)
}

func runSource() error {
	kind, err := shell.Resolve(sourceShell)
	if err != nil {
		return err
	}
	_, merged, err := resolveMerged(context.Background(), secrets.NewSecretManagerFactory(), sourceConfigFile, sourceEnvironment)
	if err != nil {
		return err
	}
	values := make(map[string]string, len(merged.Vars))
	for key, variable := range merged.Vars {
		values[key] = variable.Value
	}
	previous, _ := shell.DecodeKeys(os.Getenv(shell.SourcedKeysVar))
	script, err := shell.ExportScript(kind, values, previous)
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(os.Stdout, script)
	return err
}

func runUnsource() error {
	kind, err := shell.Resolve(unsourceShell)
	if err != nil {
		return err
	}
	keys, ok := shell.DecodeKeys(os.Getenv(shell.SourcedKeysVar))
	if !ok {
		_, merged, err := resolveMerged(context.Background(), secrets.NewSecretManagerFactory(), unsourceConfigFile, unsourceEnvironment)
		if err != nil {
			return err
		}
		keys = make([]string, 0, len(merged.Vars))
		for key := range merged.Vars {
			keys = append(keys, key)
		}
	}
	script, err := shell.UnsetScript(kind, keys)
	if err != nil {
		return err
	}
	_, err = fmt.Fprint(os.Stdout, script)
	return err
}
