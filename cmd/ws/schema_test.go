package ws

import (
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRunSchemaCommandInheritance(t *testing.T) {
	t.Cleanup(func() {
		schemaConfigFile = ""
	})

	tmpFile, err := os.CreateTemp("", "ws-schema-*.yaml")
	require.NoError(t, err)
	t.Cleanup(func() { _ = os.Remove(tmpFile.Name()) })

	configContent := `
base:
  provider: gcp
  project: test
  env:
    PORT:
      value: "1"
      type: int
      description: from base
    SHARED:
      value: x
      type: str
prod:
  provider: gcp
  project: test
  inherits: base
  env:
    PORT:
      value: "2"
      type: number
      description: from prod
    "*":
      secret-path: /bulk
      type: boolean
`
	_, err = tmpFile.WriteString(configContent)
	require.NoError(t, err)
	require.NoError(t, tmpFile.Close())

	schemaConfigFile = tmpFile.Name()

	originalStdout := os.Stdout
	r, w, err := os.Pipe()
	require.NoError(t, err)
	os.Stdout = w

	runErr := runSchemaCommand()
	require.NoError(t, runErr)

	require.NoError(t, w.Close())
	os.Stdout = originalStdout

	outputBytes, err := io.ReadAll(r)
	require.NoError(t, err)
	require.NoError(t, r.Close())

	var output map[string]map[string]any
	require.NoError(t, json.Unmarshal(outputBytes, &output))

	prod := output["prod"]
	port := prod["PORT"].(map[string]any)
	require.Equal(t, "int", port["type"])
	require.Equal(t, "from prod", port["description"])

	shared := prod["SHARED"].(map[string]any)
	_, hasType := shared["type"]
	require.False(t, hasType)
	require.NotContains(t, prod, "*")
	require.Equal(t, true, prod["dynamic"])

	types := prod["dynamicTypes"].([]any)
	require.Equal(t, []any{"bool"}, types)

	basePort := output["base"]["PORT"].(map[string]any)
	require.Equal(t, "from base", basePort["description"])
	require.Equal(t, "int", basePort["type"])
	_, baseDynamic := output["base"]["dynamic"]
	require.False(t, baseDynamic)
}
