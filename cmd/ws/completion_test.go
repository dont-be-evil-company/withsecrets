package ws

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestCompleteEnvironmentsListsConfigNames(t *testing.T) {
	configPath := writeCompletionConfig(t, `
default:
  provider: local
  env:
    FOO:
      value: foo
staging_2:
  provider: local
  env:
    BAR:
      value: bar
"prod:eu_2":
  provider: local
  env:
    BAZ:
      value: baz
`)

	cmd := completionTestCmd(t, configPath, "")
	got, directive := completeEnvironments(cmd, nil, "")
	require.Equal(t, cobra.ShellCompDirectiveNoFileComp, directive)
	require.Equal(t, []string{"default", "prod:eu_2", "staging_2"}, got)

	got, directive = completeEnvironments(cmd, nil, "prod")
	require.Equal(t, cobra.ShellCompDirectiveNoFileComp, directive)
	require.Equal(t, []string{"prod:eu_2"}, got)
}

func TestCompleteEnvironmentsHonorsConfigFlag(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.yaml")
	second := filepath.Join(dir, "second.yaml")
	require.NoError(t, os.WriteFile(first, []byte(`
default:
  provider: local
  env:
    FOO:
      value: foo
alpha:
  provider: local
  env:
    A:
      value: a
`), 0o644))
	require.NoError(t, os.WriteFile(second, []byte(`
default:
  provider: local
  env:
    FOO:
      value: foo
beta:
  provider: local
  env:
    B:
      value: b
`), 0o644))

	cmd := completionTestCmd(t, first, "")
	got, _ := completeEnvironments(cmd, nil, "")
	require.Equal(t, []string{"alpha", "default"}, got)

	require.NoError(t, cmd.Flags().Set("config", second))
	got, _ = completeEnvironments(cmd, nil, "")
	require.Equal(t, []string{"beta", "default"}, got)
}

func TestCompleteShowVariablesListsSelectedEnvironment(t *testing.T) {
	configPath := writeCompletionConfig(t, `
default:
  provider: local
  env:
    FOO:
      value: foo
    SHARED:
      value: shared
staging:
  provider: gcp
  project: test
  env:
    BAR:
      secret-key: bar
    "*":
      secret-path: /ignored
`)

	cmd := completionTestCmd(t, configPath, "staging")
	got, directive := completeShowVariables(cmd, nil, "")
	require.Equal(t, cobra.ShellCompDirectiveNoFileComp, directive)
	require.Equal(t, []string{"BAR"}, got)

	require.NoError(t, cmd.Flags().Set("env", "default"))
	got, _ = completeShowVariables(cmd, nil, "F")
	require.Equal(t, []string{"FOO"}, got)

	require.NoError(t, cmd.Flags().Set("env", showListEnvironmentsValue))
	got, _ = completeShowVariables(cmd, []string{"staging"}, "")
	require.Equal(t, []string{"BAR"}, got)

	got, _ = completeShowVariables(cmd, nil, "sta")
	require.Equal(t, []string{"staging"}, got)
}

func TestCompleteShowVariablesBareMergeUpwards(t *testing.T) {
	configPath := writeCompletionConfig(t, `
default:
  provider: local
  env:
    FOO:
      value: foo
staging:
  provider: local
  env:
    BAR:
      value: bar
`)

	cmd := completionTestCmd(t, configPath, showListEnvironmentsValue)
	require.NoError(t, cmd.Flags().Set("config-merge-upwards", "infinity"))
	got, _ := completeShowVariables(cmd, []string{"0", "staging"}, "")
	require.Equal(t, []string{"BAR"}, got)
}

func TestCompleteEnvironmentsMissingConfig(t *testing.T) {
	cmd := completionTestCmd(t, filepath.Join(t.TempDir(), "missing.yaml"), "")
	got, directive := completeEnvironments(cmd, nil, "")
	require.Equal(t, cobra.ShellCompDirectiveNoFileComp, directive)
	require.Empty(t, got)

	got, directive = completeShowVariables(cmd, nil, "")
	require.Equal(t, cobra.ShellCompDirectiveNoFileComp, directive)
	require.Empty(t, got)
}

func TestEnvFlagCompletionRegistered(t *testing.T) {
	for _, cmd := range []*cobra.Command{runCmd, showCmd, sourceCmd, unsourceCmd, testCmd, convertCmd, cacheCmd, cacheListCmd} {
		fn, ok := cmd.GetFlagCompletionFunc("env")
		require.True(t, ok, "missing --env completion on %s", cmd.Name())
		require.NotNil(t, fn)
	}
	require.NotNil(t, showCmd.ValidArgsFunction)
}

func writeCompletionConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ws.yaml")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
	return path
}

func completionTestCmd(t *testing.T, configPath, envName string) *cobra.Command {
	t.Helper()
	cmd := &cobra.Command{Use: "test"}
	cmd.Flags().String("config", configPath, "")
	cmd.Flags().String("env", envName, "")
	cmd.Flags().String("config-merge-upwards", "0", "")
	if envName == showListEnvironmentsValue {
		cmd.Flags().Lookup("env").NoOptDefVal = showListEnvironmentsValue
		cmd.Flags().Lookup("env").Changed = true
	}
	return cmd
}
