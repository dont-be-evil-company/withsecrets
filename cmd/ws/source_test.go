package ws

import (
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/shell"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"github.com/stretchr/testify/require"
)

func TestSourceAndUnsourceScripts(t *testing.T) {
	root := t.TempDir()
	leaf := filepath.Join(root, "app")
	require.NoError(t, os.MkdirAll(leaf, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "ws.yaml"), []byte(`
default:
  provider: local
  env:
    FROM_PARENT:
      value: parent
    SHARED:
      value: parent
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(leaf, "ws.yaml"), []byte(`
default:
  provider: local
  env:
    SHARED:
      value: child
    FROM_CHILD:
      value: child
`), 0o644))

	t.Cleanup(func() {
		sourceEnvironment = "default"
		sourceConfigFile = ""
		sourceShell = "auto"
		unsourceEnvironment = "default"
		unsourceConfigFile = ""
		unsourceShell = "auto"
		configMergeUpwards = "infinity"
		os.Unsetenv(shell.SourcedKeysVar)
	})

	sourceEnvironment = "default"
	sourceConfigFile = leaf
	sourceShell = "bash"
	configMergeUpwards = "infinity"
	os.Unsetenv(shell.SourcedKeysVar)

	first := captureStdout(t, runSource)
	require.Contains(t, first, "export FROM_PARENT='parent'\n")
	require.Contains(t, first, "export SHARED='child'\n")
	require.Contains(t, first, "export FROM_CHILD='child'\n")
	require.Contains(t, first, "export __WS_SOURCED_KEYS=")
	require.NotContains(t, first, "unset ")

	os.Setenv(shell.SourcedKeysVar, shell.EncodeKeys([]string{"FROM_PARENT", "SHARED", "FROM_CHILD", "DROPPED"}))
	require.NoError(t, os.WriteFile(filepath.Join(leaf, "ws.yaml"), []byte(`
default:
  provider: local
  env:
    SHARED:
      value: child
`), 0o644))
	second := captureStdout(t, runSource)
	require.Contains(t, second, "unset DROPPED\n")
	require.Contains(t, second, "unset FROM_CHILD\n")
	require.NotContains(t, second, "unset FROM_PARENT\n")
	require.Contains(t, second, "export FROM_PARENT='parent'\n")
	require.Contains(t, second, "export SHARED='child'\n")
	require.NotContains(t, second, "export FROM_CHILD=")

	os.Setenv(shell.SourcedKeysVar, shell.EncodeKeys([]string{"SHARED", "DROPPED"}))
	unsourceShell = "bash"
	unsourceConfigFile = leaf
	unset := captureStdout(t, runUnsource)
	require.Equal(t, "unset DROPPED\nunset SHARED\nunset __WS_SOURCED_KEYS\n", unset)

	os.Unsetenv(shell.SourcedKeysVar)
	fallback := captureStdout(t, runUnsource)
	require.Contains(t, fallback, "unset SHARED\n")
	require.Contains(t, fallback, "unset FROM_PARENT\n")
}

func TestConfigMergeUpwardsFlagWithoutValue(t *testing.T) {
	root := t.TempDir()
	leaf := filepath.Join(root, "app")
	require.NoError(t, os.MkdirAll(leaf, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "ws.yaml"), []byte(`
default:
  provider: local
  env:
    FROM_PARENT:
      value: parent
    SHARED:
      value: parent
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(leaf, "ws.yaml"), []byte(`
default:
  provider: local
  env:
    SHARED:
      value: child
    FROM_CHILD:
      value: child
`), 0o644))
	t.Cleanup(func() {
		configMergeUpwards = "infinity"
		sourceEnvironment = "default"
		sourceConfigFile = ""
		sourceShell = "auto"
		showEnvironment = "default"
		showConfigFile = ""
		showSensitive = false
		showOutput = "dotenv"
	})

	bare := runParsed(t, sourceCmd, []string{"source", "--config-merge-upwards", "--config", leaf, "--shell", "bash"}, func(cmd *cobra.Command, args []string) error {
		require.NoError(t, cmd.Args(cmd, args))
		return cmd.RunE(cmd, args)
	})
	require.Contains(t, bare, "export FROM_PARENT='parent'\n")
	require.Contains(t, bare, "export FROM_CHILD='child'\n")

	limited := runParsed(t, sourceCmd, []string{"source", "--config-merge-upwards", "0", "--config", leaf, "--shell", "bash"}, func(cmd *cobra.Command, args []string) error {
		require.NoError(t, cmd.Args(cmd, args))
		return cmd.RunE(cmd, args)
	})
	require.NotContains(t, limited, "FROM_PARENT")
	require.Contains(t, limited, "export FROM_CHILD='child'\n")

	equals := runParsed(t, sourceCmd, []string{"source", "--config-merge-upwards=0", "--config", leaf, "--shell", "bash"}, func(cmd *cobra.Command, args []string) error {
		require.NoError(t, cmd.Args(cmd, args))
		return cmd.RunE(cmd, args)
	})
	require.NotContains(t, equals, "FROM_PARENT")
	require.Contains(t, equals, "export SHARED='child'\n")

	shown := runParsed(t, showCmd, []string{"show", "--config-merge-upwards", "FROM_PARENT", "--config", leaf}, func(cmd *cobra.Command, args []string) error {
		return cmd.RunE(cmd, args)
	})
	require.Contains(t, shown, "FROM_PARENT=parent\n")
	require.NotContains(t, shown, "FROM_CHILD")
}

func runParsed(t *testing.T, cmd *cobra.Command, argv []string, run func(*cobra.Command, []string) error) string {
	t.Helper()
	originalArgs := os.Args
	t.Cleanup(func() { os.Args = originalArgs })
	os.Args = append([]string{"ws"}, argv...)
	cmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Value.String() != flag.DefValue {
			require.NoError(t, flag.Value.Set(flag.DefValue))
		}
		flag.Changed = false
	})
	require.NoError(t, cmd.ParseFlags(argv[1:]))
	return captureStdout(t, func() error {
		return run(cmd, cmd.Flags().Args())
	})
}

func captureStdout(t *testing.T, fn func() error) string {
	t.Helper()
	original := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w
	runErr := fn()
	require.NoError(t, w.Close())
	os.Stdout = original
	output, err := io.ReadAll(r)
	require.NoError(t, err)
	require.NoError(t, r.Close())
	require.NoError(t, runErr)
	return string(output)
}
