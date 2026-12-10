package ws

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"github.com/stretchr/testify/require"
)

func TestRunSchemaCommandResolvesLocalInheritanceAndShapes(t *testing.T) {
	isolateSchemaHome(t)
	t.Cleanup(func() { schemaConfigFile = "" })

	dir := t.TempDir()
	configPath := filepath.Join(dir, "ws.yaml")
	configContent := `
base:
  provider: local
  env:
    PORT:
      value: "1"
      type: int
      description: from base
    SHARED:
      value: x
      type: str
prod:
  provider: local
  inherits: base
  env:
    PORT:
      value: "2"
      type: number
      description: from prod
    APP_CONFIG:
      value: '{"database":{"host":"db.internal","port":5432,"ssl":true,"replicas":[{"host":"replica-1","port":5432}]},"features":["search","analytics"],"retryDelays":[100,200],"fallback":null,"password":"super-secret-value"}'
      type: json-object
      description: Application config
dev:
  provider: local
  env:
    APP_CONFIG:
      value: '{"database":{"host":"localhost"}}'
      type: json-object
`
	require.NoError(t, os.WriteFile(configPath, []byte(configContent), 0o644))
	schemaConfigFile = configPath

	output := runSchemaStdout(t)
	require.NotContains(t, output, "super-secret-value")
	require.NotContains(t, output, "db.internal")
	require.NotContains(t, output, "replica-1")
	require.NotContains(t, output, `"dynamic"`)
	require.NotContains(t, output, "dynamicTypes")

	var doc config.SchemaDocument
	require.NoError(t, json.Unmarshal([]byte(output), &doc))

	prodPort := doc.Environments["prod"].Variables["PORT"]
	require.Equal(t, "int", prodPort.Type)
	require.Equal(t, "from prod", prodPort.Description)
	require.Equal(t, config.ShapeNumber, prodPort.Shape.Kind)

	shared := doc.Environments["prod"].Variables["SHARED"]
	require.Equal(t, "string", shared.Type)
	require.Equal(t, config.ShapeString, shared.Shape.Kind)

	app := doc.Environments["prod"].Variables["APP_CONFIG"]
	require.Equal(t, "json-object", app.Type)
	require.Equal(t, "Application config", app.Description)
	require.Equal(t, config.ShapeNumber, app.Shape.Properties["database"].Properties["port"].Kind)
	require.Equal(t, config.ShapeString, app.Shape.Properties["features"].Items.Kind)
	require.Equal(t, config.ShapeNull, app.Shape.Properties["fallback"].Kind)
	require.Equal(t, config.ShapeObject, app.Shape.Properties["database"].Properties["replicas"].Items.Kind)

	require.Equal(t, "from base", doc.Environments["base"].Variables["PORT"].Description)
	require.Equal(t, config.ShapeString, doc.Environments["dev"].Variables["APP_CONFIG"].Shape.Properties["database"].Properties["host"].Kind)
	require.NotContains(t, doc.Environments["dev"].Variables["APP_CONFIG"].Shape.Properties["database"].Properties, "port")

	again := runSchemaStdout(t)
	require.Equal(t, output, again)
}

func TestRunSchemaCommandIncludesTerraformValues(t *testing.T) {
	isolateSchemaHome(t)
	t.Cleanup(func() { schemaConfigFile = "" })

	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "main.tf"), []byte(`
resource "google_cloud_run_v2_service" "default" {
  template {
    containers {
      env {
        name  = "NODE_ENV"
        value = "production"
      }
    }
  }
}
`), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "ws.yaml"), []byte(`
default:
  provider: terraform
  path: ./main.tf
  env:
    PORT:
      value: "8080"
      type: int
`), 0o644))
	schemaConfigFile = filepath.Join(dir, "ws.yaml")

	var doc config.SchemaDocument
	require.NoError(t, json.Unmarshal([]byte(runSchemaStdout(t)), &doc))
	require.Equal(t, config.ShapeString, doc.Environments["default"].Variables["NODE_ENV"].Shape.Kind)
	require.Equal(t, "int", doc.Environments["default"].Variables["PORT"].Type)
	require.NotContains(t, runSchemaStdout(t), "production")
}

func TestRunSchemaCommandFailsClosed(t *testing.T) {
	isolateSchemaHome(t)
	t.Cleanup(func() { schemaConfigFile = "" })

	dir := t.TempDir()
	configPath := filepath.Join(dir, "ws.yaml")
	require.NoError(t, os.WriteFile(configPath, []byte(`
default:
  provider: local
  env:
    APP_CONFIG:
      value: 'not-json {"password":"super-secret-value"}'
      type: json-object
`), 0o644))
	schemaConfigFile = configPath

	stdout := captureSchema(t)
	err := runSchemaCommand(context.Background())
	written := stdout()
	require.Error(t, err)
	require.Contains(t, err.Error(), `variable "APP_CONFIG"`)
	require.NotContains(t, err.Error(), "super-secret-value")
	require.NotContains(t, err.Error(), "not-json")
	require.Empty(t, written)
}

func isolateSchemaHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, ".cache"))
}

func runSchemaStdout(t *testing.T) string {
	t.Helper()
	read := captureSchema(t)
	require.NoError(t, runSchemaCommand(context.Background()))
	return read()
}

func captureSchema(t *testing.T) func() string {
	t.Helper()
	original := os.Stdout
	reader, writer, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = writer
	t.Cleanup(func() { os.Stdout = original })
	return func() string {
		require.NoError(t, writer.Close())
		os.Stdout = original
		body, err := io.ReadAll(reader)
		require.NoError(t, err)
		require.NoError(t, reader.Close())
		return string(body)
	}
}
