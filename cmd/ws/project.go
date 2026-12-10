package ws

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/dont-be-evil-company/withsecrets/v2/internal/config"
	"github.com/dont-be-evil-company/withsecrets/v2/internal/lib/secrets"
	"github.com/spf13/cobra"
)

// configMergeUpwards is shared by every command that loads a project config.
// The flag default is infinity. Tests and direct calls use that same default.
var configMergeUpwards = "infinity"

func addMergeUpwardsFlag(cmd *cobra.Command) {
	cmd.Flags().StringVar(&configMergeUpwards, "config-merge-upwards", "infinity", "Parent directories to merge. A non-negative integer, or infinity to stop at the filesystem root. Passing the flag with no value means infinity. 0 uses only the closest file. Closer files override parents.")
	if flag := cmd.Flags().Lookup("config-merge-upwards"); flag != nil {
		flag.NoOptDefVal = "infinity"
	}
	previous := cmd.Args
	cmd.Args = func(c *cobra.Command, args []string) error {
		args = applyBareMergeUpwards(c, args)
		if previous == nil {
			return nil
		}
		return previous(c, args)
	}
}

// applyBareMergeUpwards turns a following limit into the flag value.
// NoOptDefVal keeps `--config-merge-upwards` valid with no value, and that
// form no longer consumes the next argument. A following infinity or
// non-negative integer is still the limit. `--config-merge-upwards=0` is unchanged.
func applyBareMergeUpwards(cmd *cobra.Command, args []string) []string {
	flag := cmd.Flags().Lookup("config-merge-upwards")
	if flag == nil || !flag.Changed || !mergeUpwardsFlagIsBare(os.Args) {
		return args
	}
	if len(args) == 0 || !mergeUpwardsToken(args[0]) {
		return args
	}
	configMergeUpwards = args[0]
	return args[1:]
}

func mergeUpwardsFlagIsBare(argv []string) bool {
	bare := false
	for _, arg := range argv {
		if arg == "--" {
			break
		}
		switch {
		case arg == "--config-merge-upwards":
			bare = true
		case strings.HasPrefix(arg, "--config-merge-upwards="):
			bare = false
		}
	}
	return bare
}

func mergeUpwardsToken(raw string) bool {
	_, err := config.ParseMergeUpwards(raw)
	return err == nil
}

func projectFiles(configPath string) ([]string, error) {
	limit, err := config.ParseMergeUpwards(configMergeUpwards)
	if err != nil {
		return nil, err
	}
	files, err := config.FindConfigFiles(configPath, limit)
	if err != nil {
		return nil, fmt.Errorf("failed to find configuration file: %w", err)
	}
	return files, nil
}

func resolveMerged(ctx context.Context, factory *secrets.SecretManagerFactory, configPath, envName string) ([]string, secrets.MergedEnvironment, error) {
	files, err := projectFiles(configPath)
	if err != nil {
		return nil, secrets.MergedEnvironment{}, err
	}
	if ctx == nil {
		ctx = context.Background()
	}
	merged, err := secrets.ResolveMergedEnvironment(ctx, factory, files, envName)
	if err != nil {
		return nil, secrets.MergedEnvironment{}, err
	}
	return files, merged, nil
}
