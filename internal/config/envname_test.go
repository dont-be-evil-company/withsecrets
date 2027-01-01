package config

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestLoadSecretsConfigEnvNames(t *testing.T) {
	for _, name := range []string{"", "1BAD", "-OPTION", "BAD-NAME", "X;Y", "X\nY", "X\rY", "X Y", "X=Y", "X$Y", "X[0]", "X'Y", "X\"Y", "X\\Y", "X\x00Y", "é"} {
		t.Run(strconv.Quote(name), func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "ws.yaml")
			data := "default:\n  provider: local\n  env:\n    " + strconv.Quote(name) + ":\n      value: harmless\n"
			require.NoError(t, os.WriteFile(path, []byte(data), 0o600))
			_, err := LoadSecretsConfig(path)
			require.ErrorContains(t, err, "invalid environment variable name")
		})
	}

	path := filepath.Join(t.TempDir(), "ws.yaml")
	require.NoError(t, os.WriteFile(path, []byte("default:\n  provider: local\n  env:\n    _:\n      value: ok\n    lowerCase_123:\n      value: ok\n    UPPER:\n      value: ok\n"), 0o600))
	_, err := LoadSecretsConfig(path)
	require.NoError(t, err)
}

func TestValidateConfigEnvNameBulkWildcard(t *testing.T) {
	cfg := &SecretsConfig{Environments: map[string]Environment{
		"default": {
			Provider: "gcp",
			Project:  "test-project",
			Env:      map[string]EnvItem{"*": {SecretPath: []string{"path/"}}},
		},
	}}
	require.NoError(t, validateConfig(cfg))
	cfg.Environments["default"].Env["*"] = EnvItem{Value: "not a path"}
	require.Error(t, validateConfig(cfg))
}
