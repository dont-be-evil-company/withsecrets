package guiapi

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"github.com/stretchr/testify/require"
)

const testConfig = `---
default:
  provider: gcp
  project: test-project
  env:
    TEST_VAR:
      value: inline-value
    SECRET_VAR:
      secret-key: my-secret
staging:
  provider: aws
  project: aws-project
  env:
    AWS_VAR:
      secret-path: /path/to/secret
`

func writeTestConfig(t *testing.T) string {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "ws-*.yaml")
	require.NoError(t, err)
	_, err = f.WriteString(testConfig)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	return f.Name()
}

func TestListEnvironments(t *testing.T) {
	path := writeTestConfig(t)
	envs, err := ListEnvironments(ProjectOf(path))
	require.NoError(t, err)
	require.Len(t, envs, 2)
	assertEnv(t, envs[0], "default", "gcp", "test-project")
	assertEnv(t, envs[1], "staging", "aws", "aws-project")
}

func assertEnv(t *testing.T, got EnvironmentSummary, name, provider, project string) {
	t.Helper()
	if got.Name != name || got.Provider != provider || got.Project != project {
		t.Fatalf("expected name=%s provider=%s project=%s, got %+v", name, provider, project, got)
	}
}

func TestListSecretsReturnsPlainAndMaskedValues(t *testing.T) {
	path := writeTestConfig(t)
	rows, err := ListSecrets(t.Context(), ProjectOf(path), "default")
	require.NoError(t, err)
	require.Len(t, rows, 2)

	var inline SecretRow
	for _, row := range rows {
		if row.EnvVar == "TEST_VAR" {
			inline = row
			break
		}
	}
	require.Equal(t, "inline-value", inline.Value)
	require.Equal(t, MaskValue("inline-value"), inline.MaskedValue)
}

func TestUpdateSecretRewritesLiteralValue(t *testing.T) {
	path := writeTestConfig(t)
	err := UpdateSecret(t.Context(), ProjectOf(path), "default", "TEST_VAR", "new")
	require.NoError(t, err)
	cfg, err := config.LoadSecretsConfig(path)
	require.NoError(t, err)
	require.Equal(t, "new", cfg.Environments["default"].Env["TEST_VAR"].Value)
}

func TestDeleteSecretRemovesLiteralValue(t *testing.T) {
	path := writeTestConfig(t)
	err := DeleteSecret(t.Context(), ProjectOf(path), "default", "TEST_VAR")
	require.NoError(t, err)
	cfg, err := config.LoadSecretsConfig(path)
	require.NoError(t, err)
	_, exists := cfg.Environments["default"].Env["TEST_VAR"]
	require.False(t, exists)
}

func TestCreateSecretRequiresFields(t *testing.T) {
	path := writeTestConfig(t)
	err := CreateSecret(t.Context(), CreateInput{
		ConfigPath: path,
		EnvName:    "default",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "required")
}

func TestPathMappingCRUD(t *testing.T) {
	path := writeTestConfig(t)

	err := CreateSecret(t.Context(), CreateInput{
		ConfigPath: path,
		EnvName:    "staging",
		EnvVar:     "*",
		Kind:       "param-path",
		Paths:      []string{"/a", "/b"},
	})
	require.NoError(t, err)

	cfg, err := config.LoadSecretsConfig(path)
	require.NoError(t, err)
	require.Equal(t, []string{"/a", "/b"}, cfg.Environments["staging"].Env["*"].ParamPath)

	err = UpdatePathMapping(t.Context(), ProjectOf(path), "staging", "*", []string{"/c"})
	require.NoError(t, err)
	cfg, err = config.LoadSecretsConfig(path)
	require.NoError(t, err)
	require.Equal(t, []string{"/c"}, cfg.Environments["staging"].Env["*"].ParamPath)

	err = DeleteSecret(t.Context(), ProjectOf(path), "staging", "*")
	require.NoError(t, err)
	cfg, err = config.LoadSecretsConfig(path)
	require.NoError(t, err)
	_, exists := cfg.Environments["staging"].Env["*"]
	require.False(t, exists)
}

func TestCreatePathMappingRejectsEmpty(t *testing.T) {
	path := writeTestConfig(t)
	err := CreateSecret(t.Context(), CreateInput{
		ConfigPath: path,
		EnvName:    "staging",
		EnvVar:     "DB",
		Kind:       "secret-path",
	})
	require.Error(t, err)
	require.Contains(t, err.Error(), "path")
}

func TestInheritedEditWritesClosestOverride(t *testing.T) {
	root := t.TempDir()
	leaf := filepath.Join(root, "app")
	require.NoError(t, os.MkdirAll(leaf, 0o755))
	parentPath := filepath.Join(root, "ws.yaml")
	childPath := filepath.Join(leaf, "ws.yaml")
	parentBody := []byte(`default:
  provider: local
  env:
    FROM_PARENT:
      value: parent
      description: from parent
      type: int
    SHARED:
      value: parent
`)
	require.NoError(t, os.WriteFile(parentPath, parentBody, 0o644))
	require.NoError(t, os.WriteFile(childPath, []byte(`default:
  provider: local
  env:
    SHARED:
      value: child
`), 0o644))

	project := Project{Files: []string{parentPath, childPath}}
	rows, err := ListSecrets(t.Context(), project, "default")
	require.NoError(t, err)
	byName := map[string]SecretRow{}
	for _, row := range rows {
		byName[row.EnvVar] = row
	}
	require.True(t, byName["FROM_PARENT"].Inherited)
	require.Equal(t, "parent", byName["FROM_PARENT"].Value)
	require.False(t, byName["SHARED"].Inherited)
	require.Equal(t, "child", byName["SHARED"].Value)

	err = DeleteSecret(t.Context(), project, "default", "FROM_PARENT")
	require.Error(t, err)
	require.Contains(t, err.Error(), "inherited")

	require.NoError(t, UpdateSecret(t.Context(), project, "default", "FROM_PARENT", "override"))
	updatedParent, err := os.ReadFile(parentPath)
	require.NoError(t, err)
	require.Equal(t, string(parentBody), string(updatedParent))

	cfg, err := config.LoadSecretsConfig(childPath)
	require.NoError(t, err)
	item := cfg.Environments["default"].Env["FROM_PARENT"]
	require.Equal(t, "override", item.Value)
	require.Equal(t, "from parent", item.Description)
	require.Equal(t, "int", item.Type)

	require.NoError(t, DeleteSecret(t.Context(), project, "default", "FROM_PARENT"))
	rows, err = ListSecrets(t.Context(), project, "default")
	require.NoError(t, err)
	var restored SecretRow
	for _, row := range rows {
		if row.EnvVar == "FROM_PARENT" {
			restored = row
		}
	}
	require.True(t, restored.Inherited)
	require.Equal(t, "parent", restored.Value)
	updatedParent, err = os.ReadFile(parentPath)
	require.NoError(t, err)
	require.Equal(t, string(parentBody), string(updatedParent))
}

func TestUpdatePathMappingRejectsSecretKey(t *testing.T) {
	path := writeTestConfig(t)
	err := UpdatePathMapping(t.Context(), ProjectOf(path), "default", "SECRET_VAR", []string{"/a"})
	require.Error(t, err)
	require.Contains(t, err.Error(), "secret-path")
}
