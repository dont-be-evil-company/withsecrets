package secrets

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"github.com/stretchr/testify/require"
)

func TestResolveMergedEnvironmentClosestWins(t *testing.T) {
	root := t.TempDir()
	leaf := filepath.Join(root, "a", "b")
	require.NoError(t, os.MkdirAll(leaf, 0o755))

	rootFile := filepath.Join(root, "ws.yaml")
	leafFile := filepath.Join(leaf, "ws.yaml")
	require.NoError(t, os.WriteFile(rootFile, []byte(`
default:
  provider: local
  env:
    FROM_PARENT:
      value: parent
      description: from parent
    SHARED:
      value: parent-shared
      type: int
staging:
  provider: local
  env:
    ONLY_STAGING:
      value: staging
`), 0o644))
	require.NoError(t, os.WriteFile(leafFile, []byte(`
default:
  provider: local
  env:
    SHARED:
      value: child-shared
    FROM_CHILD:
      value: child
`), 0o644))

	limit, err := config.ParseMergeUpwards("infinity")
	require.NoError(t, err)
	files, err := config.FindConfigFiles(leaf, limit)
	require.NoError(t, err)
	require.GreaterOrEqual(t, len(files), 2)
	require.Equal(t, leafFile, files[len(files)-1])

	ctx := context.Background()
	factory := NewSecretManagerFactory()
	merged, err := ResolveMergedEnvironment(ctx, factory, files, "default")
	require.NoError(t, err)
	require.Equal(t, "parent", merged.Vars["FROM_PARENT"].Value)
	require.Equal(t, "from parent", merged.Vars["FROM_PARENT"].Description)
	require.Equal(t, rootFile, merged.Vars["FROM_PARENT"].SourceFile)
	require.Equal(t, "child-shared", merged.Vars["SHARED"].Value)
	require.Empty(t, merged.Vars["SHARED"].Type)
	require.Equal(t, leafFile, merged.Vars["SHARED"].SourceFile)
	require.Equal(t, "child", merged.Vars["FROM_CHILD"].Value)
	require.True(t, merged.DefinedInClosest)
	require.Equal(t, "local", merged.Provider)

	staging, err := ResolveMergedEnvironment(ctx, factory, files, "staging")
	require.NoError(t, err)
	require.Equal(t, "staging", staging.Vars["ONLY_STAGING"].Value)
	require.False(t, staging.DefinedInClosest)
	require.Equal(t, rootFile, staging.DefiningFile)

	names, err := EnvironmentNames(files)
	require.NoError(t, err)
	require.Equal(t, []string{"default", "staging"}, names)

	closestOnly, err := config.FindConfigFiles(leaf, config.MergeUpwards{})
	require.NoError(t, err)
	onlyChild, err := ResolveMergedEnvironment(ctx, factory, closestOnly, "default")
	require.NoError(t, err)
	_, parentKey := onlyChild.Vars["FROM_PARENT"]
	require.False(t, parentKey)
	require.Equal(t, "child-shared", onlyChild.Vars["SHARED"].Value)

	_, err = ResolveMergedEnvironment(ctx, factory, closestOnly, "staging")
	require.Error(t, err)
}

func TestResolveMergedEnvironmentFileInherits(t *testing.T) {
	root := t.TempDir()
	services := filepath.Join(root, "services", "api")
	app := filepath.Join(root, "app")
	require.NoError(t, os.MkdirAll(services, 0o755))
	require.NoError(t, os.MkdirAll(app, 0o755))

	down := filepath.Join(services, "ws.yaml")
	parent := filepath.Join(root, "ws.yaml")
	child := filepath.Join(app, "ws.yaml")
	require.NoError(t, os.WriteFile(down, []byte(`
base:
  provider: local
  env:
    FROM_BASE:
      value: base
default:
  provider: local
  inherits: base
  env:
    FROM_API:
      value: api
    SHARED:
      value: api
`), 0o644))
	require.NoError(t, os.WriteFile(parent, []byte(`
inherits:
  - ./services/api/ws.yaml
default:
  provider: local
  env:
    FROM_ROOT:
      value: root
    FROM_API:
      value: root-api
`), 0o644))
	require.NoError(t, os.WriteFile(child, []byte(`
default:
  provider: local
  env:
    FROM_APP:
      value: app
    SHARED:
      value: child
`), 0o644))

	files, err := config.ExpandInheritedConfigs([]string{parent, child})
	require.NoError(t, err)
	require.Equal(t, []string{down, parent, child}, files)

	merged, err := ResolveMergedEnvironment(context.Background(), NewSecretManagerFactory(), files, "default")
	require.NoError(t, err)
	require.Equal(t, "base", merged.Vars["FROM_BASE"].Value)
	require.Equal(t, down, merged.Vars["FROM_BASE"].SourceFile)
	require.Equal(t, "root-api", merged.Vars["FROM_API"].Value)
	require.Equal(t, parent, merged.Vars["FROM_API"].SourceFile)
	require.Equal(t, "root", merged.Vars["FROM_ROOT"].Value)
	require.Equal(t, "child", merged.Vars["SHARED"].Value)
	require.Equal(t, child, merged.Vars["SHARED"].SourceFile)
	require.Equal(t, "app", merged.Vars["FROM_APP"].Value)
	require.True(t, merged.DefinedInClosest)
}

func TestResolveMergedEnvironmentInheritsMergedDefault(t *testing.T) {
	root := t.TempDir()
	templateDir := filepath.Join(root, "infra", "devenv", "src")
	serviceDir := filepath.Join(root, "services", "app")
	require.NoError(t, os.MkdirAll(templateDir, 0o755))
	require.NoError(t, os.MkdirAll(serviceDir, 0o755))

	template := filepath.Join(templateDir, "ws-template.yaml")
	service := filepath.Join(serviceDir, "ws.yaml")
	require.NoError(t, os.WriteFile(template, []byte(`
default:
  provider: local
  env:
    FROM_TEMPLATE:
      value: template
    RUNTIME:
      value: template
    SHARED:
      value: template
`), 0o644))
	require.NoError(t, os.WriteFile(service, []byte(`
inherits:
  - ../../infra/devenv/src/ws-template.yaml

default:
  provider: local
  env:
    RUNTIME:
      value: local
    WORKLOAD_MODE:
      value: ALL
    SHARED:
      value: service

worker:
  provider: local
  inherits: default
  env:
    WORKLOAD_MODE:
      value: WORKER
    PORT:
      value: "3026"
    URL:
      value: http://${RUNTIME}

api:
  provider: local
  inherits: default
  env:
    WORKLOAD_MODE:
      value: API

sidecar:
  provider: local
  env:
    ONLY_SIDECAR:
      value: sidecar
`), 0o644))

	files, err := config.ExpandInheritedConfigs([]string{service})
	require.NoError(t, err)
	require.Equal(t, []string{template, service}, files)

	ctx := context.Background()
	factory := NewSecretManagerFactory()

	def, err := ResolveMergedEnvironment(ctx, factory, files, "default")
	require.NoError(t, err)
	require.Equal(t, "template", def.Vars["FROM_TEMPLATE"].Value)
	require.Equal(t, template, def.Vars["FROM_TEMPLATE"].SourceFile)
	require.Equal(t, "local", def.Vars["RUNTIME"].Value)
	require.Equal(t, "service", def.Vars["SHARED"].Value)
	require.Equal(t, "ALL", def.Vars["WORKLOAD_MODE"].Value)

	worker, err := ResolveMergedEnvironment(ctx, factory, files, "worker")
	require.NoError(t, err)
	require.Equal(t, "template", worker.Vars["FROM_TEMPLATE"].Value)
	require.Equal(t, template, worker.Vars["FROM_TEMPLATE"].SourceFile)
	require.Equal(t, "local", worker.Vars["RUNTIME"].Value)
	require.Equal(t, "service", worker.Vars["SHARED"].Value)
	require.Equal(t, "WORKER", worker.Vars["WORKLOAD_MODE"].Value)
	require.Equal(t, "3026", worker.Vars["PORT"].Value)
	require.Equal(t, "http://local", worker.Vars["URL"].Value)
	require.True(t, worker.DefinedInClosest)

	api, err := ResolveMergedEnvironment(ctx, factory, files, "api")
	require.NoError(t, err)
	require.Equal(t, "template", api.Vars["FROM_TEMPLATE"].Value)
	require.Equal(t, "API", api.Vars["WORKLOAD_MODE"].Value)
	require.Equal(t, "local", api.Vars["RUNTIME"].Value)

	sidecar, err := ResolveMergedEnvironment(ctx, factory, files, "sidecar")
	require.NoError(t, err)
	require.Equal(t, "sidecar", sidecar.Vars["ONLY_SIDECAR"].Value)
	_, hasTemplate := sidecar.Vars["FROM_TEMPLATE"]
	require.False(t, hasTemplate)
	_, hasRuntime := sidecar.Vars["RUNTIME"]
	require.False(t, hasRuntime)
}

func TestResolveMergedEnvironmentInheritsParentOnlyDefault(t *testing.T) {
	root := t.TempDir()
	template := filepath.Join(root, "ws-template.yaml")
	service := filepath.Join(root, "ws.yaml")
	require.NoError(t, os.WriteFile(template, []byte(`
default:
  provider: local
  env:
    FROM_TEMPLATE:
      value: template
`), 0o644))
	require.NoError(t, os.WriteFile(service, []byte(`
inherits:
  - ./ws-template.yaml
worker:
  provider: local
  inherits: default
  env:
    PORT:
      value: "3026"
`), 0o644))

	files, err := config.ExpandInheritedConfigs([]string{service})
	require.NoError(t, err)

	worker, err := ResolveMergedEnvironment(context.Background(), NewSecretManagerFactory(), files, "worker")
	require.NoError(t, err)
	require.Equal(t, "template", worker.Vars["FROM_TEMPLATE"].Value)
	require.Equal(t, "3026", worker.Vars["PORT"].Value)
}
