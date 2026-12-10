package secrets

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"github.com/stretchr/testify/require"
)

func TestStrictResolutionBuildsShapesWithoutValues(t *testing.T) {
	fake := &fakeProvider{
		secrets: map[string]string{
			"direct": `{"token":"super-secret-value"}`,
		},
		secretsByPath: map[string]map[string]string{
			"/application/config": {
				"/application/config/DATABASE": `{"host":"db.internal","port":5432}`,
				"/application/config/FEATURES": `{"search":true,"analytics":false}`,
			},
		},
		params: map[string]string{
			"/application/port": "8080",
		},
		paramsByPath: map[string]map[string]string{
			"/flags": {
				"/flags/DEBUG": "true",
			},
		},
	}
	env := &config.Environment{
		Provider: "gcp",
		Project:  "example",
		Env: map[string]config.EnvItem{
			"APP_CONFIG": {SecretKey: "direct", Type: "json-object", Description: "direct"},
			"*":          {SecretPath: []string{"/application/config"}, Type: "json-object", Description: "bulk"},
			"PORT":       {ParamKey: "/application/port", Type: "int", Description: "Listen port", Provider: "aws"},
			"FLAGS":      {ParamPath: []string{"/flags"}, Type: "bool", Description: "flags", Provider: "aws"},
			"PLAIN":      {Value: "kept", Description: "local"},
		},
	}
	factory := factoryWithFake(fake)
	factory.strict = true

	values, _, declaring, err := factory.GetSecretsForEnvironmentWithCache(context.Background(), env, "", "")
	require.NoError(t, err)
	require.Equal(t, "8080", values["PORT"])
	require.Equal(t, "*", declaring["DATABASE"])
	require.Equal(t, "PORT", declaring["PORT"])
	require.Equal(t, "FLAGS", declaring["FLAGS_DEBUG"])

	built, err := config.BuildEnvironmentSchema("default", *env, values, declaring)
	require.NoError(t, err)
	require.Equal(t, "json-object", built.Variables["DATABASE"].Type)
	require.Equal(t, "bulk", built.Variables["DATABASE"].Description)
	require.Equal(t, config.ShapeNumber, built.Variables["DATABASE"].Shape.Properties["port"].Kind)
	require.Equal(t, config.ShapeBoolean, built.Variables["FEATURES"].Shape.Properties["search"].Kind)
	require.Equal(t, "int", built.Variables["PORT"].Type)
	require.Equal(t, config.ShapeNumber, built.Variables["PORT"].Shape.Kind)
	require.Equal(t, "bool", built.Variables["FLAGS_DEBUG"].Type)
	require.Equal(t, config.ShapeBoolean, built.Variables["FLAGS_DEBUG"].Shape.Kind)
	require.Equal(t, "string", built.Variables["PLAIN"].Type)
	require.Equal(t, "json-object", built.Variables["APP_CONFIG"].Type)

	encoded, err := json.Marshal(built)
	require.NoError(t, err)
	require.NotContains(t, string(encoded), "super-secret-value")
	require.NotContains(t, string(encoded), "db.internal")
	require.NotContains(t, string(encoded), "8080")
}

func TestStrictResolutionDifferentiatesProviderOverrides(t *testing.T) {
	gcp := &fakeProvider{secrets: map[string]string{"name": "from-gcp"}}
	aws := &fakeProvider{secrets: map[string]string{"name": "from-aws"}}
	factory := &SecretManagerFactory{
		strict: true,
		createManager: func(_ context.Context, provider, _, _ string) (SecretManager, error) {
			if provider == "aws" {
				return aws, nil
			}
			return gcp, nil
		},
	}
	env := &config.Environment{
		Provider: "gcp",
		Project:  "example",
		Env: map[string]config.EnvItem{
			"LEFT":  {SecretKey: "name"},
			"RIGHT": {SecretKey: "name", Provider: "aws"},
		},
	}
	values, _, _, err := factory.GetSecretsForEnvironmentWithCache(context.Background(), env, "", "")
	require.NoError(t, err)
	require.Equal(t, "from-gcp", values["LEFT"])
	require.Equal(t, "from-aws", values["RIGHT"])
}

func TestStrictResolutionSanitizesProviderFailures(t *testing.T) {
	factory := &SecretManagerFactory{
		strict: true,
		createManager: func(context.Context, string, string, string) (SecretManager, error) {
			return nil, fmt.Errorf("auth failed token=super-secret-value")
		},
	}
	env := &config.Environment{
		Provider: "gcp",
		Project:  "example",
		Env: map[string]config.EnvItem{
			"TOKEN": {SecretKey: "token"},
		},
	}
	_, _, _, err := factory.GetSecretsForEnvironmentWithCache(context.Background(), env, "", "")
	require.Error(t, err)
	require.Contains(t, err.Error(), "gcp")
	require.NotContains(t, err.Error(), "super-secret-value")

	leaky := &fakeProvider{secretsByPath: map[string]map[string]string{}}
	leakyErr := fmt.Errorf("body super-secret-value")
	factory = &SecretManagerFactory{
		strict: true,
		createManager: func(context.Context, string, string, string) (SecretManager, error) {
			return &failingPathProvider{fakeProvider: leaky, err: leakyErr}, nil
		},
	}
	env = &config.Environment{
		Provider: "gcp",
		Project:  "example",
		Env: map[string]config.EnvItem{
			"*": {SecretPath: []string{"/application/config"}, Type: "string"},
		},
	}
	_, _, _, err = factory.GetSecretsForEnvironmentWithCache(context.Background(), env, "", "")
	require.Error(t, err)
	require.Contains(t, err.Error(), "/application/config")
	require.NotContains(t, err.Error(), "super-secret-value")
}

type failingPathProvider struct {
	*fakeProvider
	err error
}

func (f *failingPathProvider) GetSecretsByPath(_, _ string) (map[string]string, error) {
	return nil, f.err
}
