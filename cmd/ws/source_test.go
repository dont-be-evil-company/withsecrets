package ws

import (
	"encoding/base64"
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

func TestProjectFilesFollowsFileInherits(t *testing.T) {
	root := t.TempDir()
	app := filepath.Join(root, "app")
	services := filepath.Join(root, "services")
	require.NoError(t, os.MkdirAll(app, 0o755))
	require.NoError(t, os.MkdirAll(services, 0o755))
	down := filepath.Join(services, "ws.yaml")
	parent := filepath.Join(root, "ws.yaml")
	child := filepath.Join(app, "ws.yaml")
	extra := filepath.Join(root, "extra.yaml")
	require.NoError(t, os.WriteFile(down, []byte("default:\n  provider: local\n  env:\n    FROM_DOWN:\n      value: down\n"), 0o644))
	require.NoError(t, os.WriteFile(extra, []byte("default:\n  provider: local\n  env:\n    FROM_EXTRA:\n      value: extra\n"), 0o644))
	require.NoError(t, os.WriteFile(parent, []byte("inherits:\n  - ./services/ws.yaml\ndefault:\n  provider: local\n  env:\n    FROM_PARENT:\n      value: parent\n"), 0o644))
	require.NoError(t, os.WriteFile(child, []byte("default:\n  provider: local\n  env:\n    FROM_CHILD:\n      value: child\n"), 0o644))

	t.Cleanup(func() { configMergeUpwards = "infinity" })
	configMergeUpwards = "0"
	files, err := projectFiles(child)
	require.NoError(t, err)
	require.Equal(t, []string{child}, files)

	require.NoError(t, os.WriteFile(child, []byte("inherits:\n  - ../extra.yaml\ndefault:\n  provider: local\n  env:\n    FROM_CHILD:\n      value: child\n"), 0o644))
	files, err = projectFiles(child)
	require.NoError(t, err)
	require.Equal(t, []string{extra, child}, files)

	configMergeUpwards = "infinity"
	files, err = projectFiles(child)
	require.NoError(t, err)
	require.Equal(t, child, files[len(files)-1])
	at := map[string]int{}
	for i, file := range files {
		at[file] = i
	}
	require.Less(t, at[down], at[parent])
	require.Less(t, at[parent], at[extra])
	require.Less(t, at[extra], at[child])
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

// Exercise the actual commands and assert errors never leave executable stdout.
func TestShellCommandsRejectInvalidEnvNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ws.yaml")
	writeConfig := func(name string) {
		t.Helper()
		require.NoError(t, os.WriteFile(path, []byte("default:\n  provider: local\n  env:\n    A_VALID:\n      value: ok\n    "+name+":\n      value: harmless\n"), 0o600))
	}
	t.Cleanup(func() {
		sourceEnvironment, sourceConfigFile, sourceShell = "default", "", "auto"
		unsourceEnvironment, unsourceConfigFile, unsourceShell = "default", "", "auto"
		showEnvironment, showConfigFile, showOutput = "default", "", "dotenv"
		showSensitive = false
		configMergeUpwards = "infinity"
	})
	sourceEnvironment, sourceConfigFile, sourceShell = "default", path, "bash"
	unsourceEnvironment, unsourceConfigFile, unsourceShell = "default", path, "bash"
	showEnvironment, showConfigFile, showOutput = "default", path, "shell"
	showSensitive = false
	configMergeUpwards = "0"
	t.Setenv(shell.SourcedKeysVar, "")
	check := func(run func() error) {
		t.Helper()
		var runErr error
		out := captureStdout(t, func() error {
			runErr = run()
			return nil
		})
		require.ErrorContains(t, runErr, "invalid environment variable name")
		require.Empty(t, out)
	}

	writeConfig("'X;Y'")
	check(runSource)
	check(runUnsource)
	check(func() error { return runShowCommand(nil, false) })

	// Simulate a previously stored name from an older client or tampered marker.
	writeConfig("lowerCase_123")
	t.Setenv(shell.SourcedKeysVar, "1:"+base64.RawStdEncoding.EncodeToString([]byte("A_VALID\nX;Y")))
	check(runSource)
	check(runUnsource)

	t.Setenv(shell.SourcedKeysVar, "")
	out := captureStdout(t, func() error { return runShowCommand(nil, false) })
	require.Equal(t, "export A_VALID='ok'\nexport lowerCase_123='harmless'\n", out)
}
