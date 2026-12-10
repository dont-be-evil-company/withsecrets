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
