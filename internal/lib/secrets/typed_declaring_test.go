package secrets

import (
	"context"
	"testing"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"github.com/stretchr/testify/require"
)

func TestPathExpansionDeclaringKeyCarriesType(t *testing.T) {
	fake := &fakeProvider{secretsByPath: map[string]map[string]string{
		"database": {"database-username": "alice"},
		"flags":    {"DEBUG": "true", "COUNT": "7"},
	}}
	env := &config.Environment{
		Provider: "gcp",
		Project:  "test",
		Env: map[string]config.EnvItem{
			"PORT":  {Value: "8080", Type: "int", Description: "Listen port"},
			"COUNT": {Value: "1", Type: "bool", Description: "overridden"},
			"*":     {SecretPath: []string{"flags"}, Type: "int", Description: "bulk"},
			"DB":    {SecretPath: []string{"database"}, Type: "float", Description: "ratios"},
		},
	}

	values, _, declaring, err := factoryWithFake(fake).GetSecretsForEnvironmentWithCache(context.Background(), env, "", "")
	require.NoError(t, err)
	require.Equal(t, "8080", values["PORT"])
	require.Equal(t, "PORT", declaring["PORT"])
	require.Equal(t, "alice", values["DB_USERNAME"])
	require.Equal(t, "DB", declaring["DB_USERNAME"])
	require.Equal(t, "true", values["DEBUG"])
	require.Equal(t, "*", declaring["DEBUG"])
	require.Equal(t, "1", values["COUNT"])
	require.Equal(t, "COUNT", declaring["COUNT"])

	typ, desc := config.VariableMeta(*env, "DB_USERNAME", declaring["DB_USERNAME"])
	require.Equal(t, "float", typ)
	require.Equal(t, "ratios", desc)

	typ, desc = config.VariableMeta(*env, "DEBUG", declaring["DEBUG"])
	require.Equal(t, "int", typ)
	require.Equal(t, "bulk", desc)

	typ, desc = config.VariableMeta(*env, "PORT", declaring["PORT"])
	require.Equal(t, "int", typ)
	require.Equal(t, "Listen port", desc)

	typ, desc = config.VariableMeta(*env, "COUNT", declaring["COUNT"])
	require.Equal(t, "bool", typ)
	require.Equal(t, "overridden", desc)
}
